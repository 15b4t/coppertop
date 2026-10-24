// Package proposal is Phase 6 Track A2: an agent's candidate change to a board, authored on a fork of the
// live session and bound to the doc_version it forked from. Nothing here writes to the live session until
// Merge, and Merge replays ordinary commands through a Target (the router's validated, logged, undoable
// path in production) -- there is no privileged write path (CLAUDE.md AI non-negotiable 1).
package proposal

import (
	"errors"
	"fmt"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/boardctx"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

// Status of a proposal.
type Status string

// Proposal lifecycle states.
const (
	StatusOpen     Status = "open"
	StatusMerged   Status = "merged"
	StatusRejected Status = "rejected"
)

// Errors returned by the manager and proposals.
var (
	ErrTooManyOpen = errors.New("proposal: too many open proposals for this project")
	ErrNotOpen     = errors.New("proposal: not open")
	ErrEmpty       = errors.New("proposal: no ops to merge")
)

// StaleError is returned by Merge when the live board moved on after the fork. The proposal is left open and
// untouched; call Rebase to replay it against the current board and see which ops no longer apply.
type StaleError struct{ BaseDocVersion, LiveDocVersion uint64 }

func (e *StaleError) Error() string {
	return fmt.Sprintf("proposal: stale (forked at doc_version %d, live is %d)", e.BaseDocVersion, e.LiveDocVersion)
}

// Target is the live session as a merge destination. In production it wraps the router's command path so
// every merged op is logged, versioned and undoable; tests use SessionTarget.
type Target interface {
	DocVersion() uint64
	Apply(session.ReplayEntry) error
	// Undo reverts the most recent Apply (used to roll back a half-merged proposal).
	Undo() error
}

// Atomic is an optional Target extension: WithLock runs fn while no other writer can touch the target, so a
// merge cannot interleave with a human's edit. Merge uses it when present.
type Atomic interface {
	WithLock(fn func() error) error
}

// Conflict is one op that no longer applies to the current board.
type Conflict struct {
	Index  int
	Op     ops.Op
	Reason string
}

// Diff is the structured change a proposal makes, derived from its ops (the only possible writers).
type Diff struct {
	Created  []string `json:"created"` // server-assigned ids of created objects
	Deleted  []string `json:"deleted"`
	Modified []string `json:"modified"` // targets of move/rotate/flip/edit, deduplicated, excluding created/deleted ids
	Ops      int      `json:"ops"`
}

// Proposal is one candidate change set.
type Proposal struct {
	ID             string
	BaseDocVersion uint64

	mu      sync.Mutex
	status  Status
	fork    *session.Session
	reg     *ops.Registry
	ops     []ops.Op
	entries []session.ReplayEntry
	base    string // serialized live board at fork time, for the byte-exact text diff
	m       *Manager
}

// Manager creates proposals over one live session and caps how many are open at once (each pins a forked
// copy of the board; +~200MB on `large`, so the default cap is small).
type Manager struct {
	live    *session.Session
	reg     *ops.Registry
	maxOpen int

	mu   sync.Mutex
	open int
	next int
}

// NewManager returns a Manager. maxOpen < 1 is treated as 1.
func NewManager(live *session.Session, reg *ops.Registry, maxOpen int) *Manager {
	if maxOpen < 1 {
		maxOpen = 1
	}
	return &Manager{live: live, reg: reg, maxOpen: maxOpen}
}

// New forks the live board into an empty proposal.
func (m *Manager) New() (*Proposal, error) {
	m.mu.Lock()
	if m.open >= m.maxOpen {
		m.mu.Unlock()
		return nil, ErrTooManyOpen
	}
	m.open++
	m.next++
	id := fmt.Sprintf("prop-%d", m.next)
	m.mu.Unlock()

	fork := m.live.Fork()
	base, _ := fork.Snapshot()
	return &Proposal{ID: id, BaseDocVersion: fork.DocVersion, status: StatusOpen, fork: fork, reg: m.reg, base: base, m: m}, nil
}

func (m *Manager) release() {
	m.mu.Lock()
	m.open--
	m.mu.Unlock()
}

// Open returns the number of open proposals.
func (m *Manager) Open() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.open
}

// Status returns the proposal's status.
func (p *Proposal) Status() Status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// Add validates op against the fork, applies it there, and records it. On any refusal the fork is unchanged.
func (p *Proposal) Add(op ops.Op) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status != StatusOpen {
		return ErrNotOpen
	}
	e, err := p.reg.Validate(p.fork, op)
	if err != nil {
		return err
	}
	if err := session.Replay(p.fork, []session.ReplayEntry{e}); err != nil {
		return fmt.Errorf("proposal: op %q did not apply: %w", op.Name, err)
	}
	p.ops = append(p.ops, op)
	p.entries = append(p.entries, e)
	return nil
}

// Ops returns a copy of the ops added so far.
func (p *Proposal) Ops() []ops.Op {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]ops.Op(nil), p.ops...)
}

// Serialize returns the forked board as .kicad_pcb text -- the input to real kicad-cli DRC -- without
// touching the live session.
func (p *Proposal) Serialize() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, _ := p.fork.Snapshot()
	return s
}

// BaseText returns the serialized board the proposal forked from.
func (p *Proposal) BaseText() string { return p.base }

// Diff summarizes what the proposal changes.
func (p *Proposal) Diff() Diff {
	p.mu.Lock()
	defer p.mu.Unlock()
	d := Diff{Ops: len(p.entries)}
	created := map[string]bool{}
	deleted := map[string]bool{}
	for _, e := range p.entries {
		switch e.Action {
		case session.ActionDeleteObject:
			if created[e.TargetUUID] {
				delete(created, e.TargetUUID) // created then deleted inside the proposal: no net change
			} else {
				deleted[e.TargetUUID] = true
			}
		case session.ActionCreateTrace, session.ActionCreateVia, session.ActionCreateFootprint, session.ActionCreateZone,
			session.ActionCreateGraphic, session.ActionCreateText:
			created[e.TargetUUID] = true
		}
	}
	seen := map[string]bool{}
	for _, e := range p.entries {
		id := e.TargetUUID
		switch e.Action {
		case session.ActionMoveComponent, session.ActionRotateComponent, session.ActionFlipComponent, session.ActionEditObject:
			if !created[id] && !deleted[id] && !seen[id] {
				seen[id] = true
				d.Modified = append(d.Modified, id)
			}
		}
	}
	for _, e := range p.entries {
		if created[e.TargetUUID] && isCreate(e.Action) {
			d.Created = append(d.Created, e.TargetUUID)
		}
		if deleted[e.TargetUUID] && e.Action == session.ActionDeleteObject {
			d.Deleted = append(d.Deleted, e.TargetUUID)
		}
	}
	return d
}

func isCreate(a string) bool {
	switch a {
	case session.ActionCreateTrace, session.ActionCreateVia, session.ActionCreateFootprint, session.ActionCreateZone,
		session.ActionCreateGraphic, session.ActionCreateText:
		return true
	}
	return false
}

// Reject drops the proposal. The live session is never involved.
func (p *Proposal) Reject() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status != StatusOpen {
		return ErrNotOpen
	}
	p.status = StatusRejected
	p.fork = nil
	p.m.release()
	return nil
}

// Merge replays the proposal's ops on t as ordinary commands. It refuses (StaleError) if t has moved past the
// doc_version the proposal forked from. It is all-or-nothing: if any op fails, the ops already applied are
// undone and the proposal stays open.
func (p *Proposal) Merge(t Target) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status != StatusOpen {
		return ErrNotOpen
	}
	if len(p.entries) == 0 {
		return ErrEmpty
	}
	run := func() error {
		if live := t.DocVersion(); live != p.BaseDocVersion {
			return &StaleError{BaseDocVersion: p.BaseDocVersion, LiveDocVersion: live}
		}
		for i, e := range p.entries {
			if err := t.Apply(e); err != nil {
				for j := 0; j < i; j++ {
					if uerr := t.Undo(); uerr != nil {
						return fmt.Errorf("proposal: op %d failed (%v) and rollback failed: %w", i, err, uerr)
					}
				}
				return fmt.Errorf("proposal: op %d (%s) failed on merge, rolled back: %w", i, e.Action, err)
			}
		}
		return nil
	}
	var err error
	if a, ok := t.(Atomic); ok {
		err = a.WithLock(run)
	} else {
		err = run()
	}
	if err != nil {
		return err
	}
	p.status = StatusMerged
	p.fork = nil
	p.m.release()
	return nil
}

// Rebase replays this proposal's ops against the current live board in a fresh proposal. Ops whose targets
// vanished, locked, or otherwise no longer apply are returned as conflicts and left out. The old proposal is
// rejected. The new proposal has not been DRC-checked and must be re-verified before presentation.
func (p *Proposal) Rebase() (*Proposal, []Conflict, error) {
	p.mu.Lock()
	if p.status != StatusOpen {
		p.mu.Unlock()
		return nil, nil, ErrNotOpen
	}
	old := append([]ops.Op(nil), p.ops...)
	p.status = StatusRejected
	p.fork = nil
	p.m.release()
	p.mu.Unlock()

	np, err := p.m.New()
	if err != nil {
		return nil, nil, err
	}
	var conflicts []Conflict
	for i, op := range old {
		if err := np.Add(op); err != nil {
			conflicts = append(conflicts, Conflict{Index: i, Op: op, Reason: err.Error()})
		}
	}
	return np, conflicts, nil
}

// SessionTarget adapts a *session.Session as a Target for tests and offline tools. Production merges must
// instead go through the router so they are logged to session_commands.
type SessionTarget struct{ S *session.Session }

// DocVersion implements Target.
func (t SessionTarget) DocVersion() uint64 { return t.S.CurrentDocVersion() }

// Apply implements Target.
func (t SessionTarget) Apply(e session.ReplayEntry) error {
	return session.Replay(t.S, []session.ReplayEntry{e})
}

// Undo implements Target.
func (t SessionTarget) Undo() error { _, _, _, err := t.S.Undo(); return err }

// Snapshot returns a read-only snapshot of the forked board's current state (for the agent's context
// queries). The fork itself is never exposed: ops added through Add are its only writers, so Diff and the
// serialized bytes always agree with the recorded op list.
func (p *Proposal) Snapshot() *boardctx.Snapshot {
	p.mu.Lock()
	f := p.fork
	p.mu.Unlock()
	if f == nil {
		return nil
	}
	return boardctx.Take(f)
}
