package main

// Phase 6 Track D/E backend: the write-capable assistant mode. A proposal is authored on a fork of the live
// session (internal/assistant/proposal), is only ever presented after real kicad-cli DRC of its exact
// serialized fork, and reaches the live board only through merge, which replays ordinary commands through the
// router's own pipeline (logged, versioned, broadcast, undoable). Separate switch from analysis:
// ASSISTANT_PROPOSALS_ENABLED=true.

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/agent"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/proposal"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

const (
	maxOpenProposalsPerProject = 2
	proposalTTL                = 30 * time.Minute
	maxTargetsPerRun           = 5
	diffMaxLines               = 400
)

type storedProposal struct {
	projectID string
	accountID string
	result    agent.ProposalResult
	created   time.Time
}

// proposalStore keeps open proposals in memory (they pin forked copies of a board, so they are capped per
// project and expire). A restart drops them: proposals are cheap to regenerate and never authoritative.
type proposalStore struct {
	mu       sync.Mutex
	managers map[string]*projectMgr
	items    map[string]*storedProposal
}

type projectMgr struct {
	live *session.Session
	mgr  *proposal.Manager
}

func newProposalStore() *proposalStore {
	return &proposalStore{managers: map[string]*projectMgr{}, items: map[string]*storedProposal{}}
}

// managerFor returns the project's proposal manager for the given live session. If the session object was
// replaced (evicted and reloaded), old proposals are rejected: they pinned a different in-memory board.
func (ps *proposalStore) managerFor(projectID string, live *session.Session) *proposal.Manager {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.expireLocked()
	if pm := ps.managers[projectID]; pm != nil && pm.live == live {
		return pm.mgr
	}
	for id, it := range ps.items {
		if it.projectID == projectID && it.result.Proposal != nil {
			_ = it.result.Proposal.Reject()
			delete(ps.items, id)
		}
	}
	pm := &projectMgr{live: live, mgr: proposal.NewManager(live, ops.Default(), maxOpenProposalsPerProject)}
	ps.managers[projectID] = pm
	return pm.mgr
}

func (ps *proposalStore) expireLocked() {
	for id, it := range ps.items {
		if time.Since(it.created) > proposalTTL {
			if it.result.Proposal != nil {
				_ = it.result.Proposal.Reject()
			}
			delete(ps.items, id)
		}
	}
}

func (ps *proposalStore) put(it *storedProposal) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.items[it.result.ProposalID] = it
}

func (ps *proposalStore) get(projectID, accountID, id string) (*storedProposal, bool) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.expireLocked()
	it, ok := ps.items[id]
	if !ok || it.projectID != projectID || it.accountID != accountID {
		return nil, false
	}
	return it, true
}

func (ps *proposalStore) drop(id string) {
	ps.mu.Lock()
	delete(ps.items, id)
	ps.mu.Unlock()
}

// routerTarget adapts the project's SessionRouter as a proposal.Target. Merge always runs inside WithLock, so
// no WS command can interleave with it.
type routerTarget struct {
	r   *ws.SessionRouter
	ctx context.Context
	ops ws.ServerOps
}

func (t *routerTarget) WithLock(fn func() error) error {
	return t.r.WithServerBatch(t.ctx, func(o ws.ServerOps) error {
		t.ops = o
		defer func() { t.ops = ws.ServerOps{} }()
		return fn()
	})
}
func (t *routerTarget) DocVersion() uint64                { return t.ops.DocVersion() }
func (t *routerTarget) Apply(e session.ReplayEntry) error { return t.ops.Apply(e) }
func (t *routerTarget) Undo() error                       { return t.ops.Undo() }

type proposeRequest struct {
	// ViolationIDs from a prior DRC (as listed by the assistant); empty means "the largest auto-fixable group".
	ViolationIDs []string `json:"violation_ids"`
}

func handleAssistantPropose(ad *assistantDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := ad.authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		projectID := r.PathValue("id")
		if !ad.authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if ad.sandbox == nil {
			writeError(w, http.StatusServiceUnavailable, "BATCH_TOOLING_UNAVAILABLE")
			return
		}
		var req proposeRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil || len(req.ViolationIDs) > 50 {
			writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
			return
		}
		if !ad.admit(w, r, accountID) {
			return
		}
		settled := false
		defer func() {
			if !settled {
				ad.gate.Settle(accountID, ad.model.ID(), ad.estTokens, assistant.Usage{})
			}
		}()

		var kicadVersionStr string
		if err := ad.pool.QueryRow(r.Context(), `SELECT kicad_version FROM projects WHERE id = $1`, projectID).Scan(&kicadVersionStr); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		formatVersion, err := strconv.Atoi(kicadVersionStr)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		router, err := ad.registry.routerFor(r.Context(), projectID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if !ad.limits.allowBatch(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		fl, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		sse := &sseWriter{w: w, f: fl}

		sess := router.Session()
		snapText, docVersion := sess.Snapshot()
		runner := drc.SandboxRunner{Sandbox: ad.sandbox}
		sse.send("status", map[string]string{"stage": "running DRC"})
		base, err := runner.Run(r.Context(), snapText, formatVersion)
		if err != nil {
			log.Printf("assistant: propose base drc: %v", err)
			sse.send("error", map[string]string{"code": "DRC_UNAVAILABLE"})
			return
		}

		targets := req.ViolationIDs
		if len(targets) == 0 {
			groups, _ := agent.Triage(base)
			for _, g := range groups {
				if g.Fixability == agent.FixAuto {
					targets = g.Violations
					break
				}
			}
		}
		if len(targets) > maxTargetsPerRun {
			targets = targets[:maxTargetsPerRun]
		}

		reg := ops.Default()
		pr := &agent.Proposer{
			Model: ad.model, Ceilings: ad.ceilings, Registry: reg, Manager: ad.proposals.managerFor(projectID, sess),
			DRC: runner, FormatVersion: formatVersion,
			OnEvent: func(kind, detail string) { sse.send(kind, map[string]string{"name": detail}) },
		}
		sse.send("status", map[string]string{"stage": "proposing"})
		started := time.Now()
		res := pr.Propose(r.Context(), base, docVersion, targets)
		res.DRCRuns++ // the base report above
		ad.gate.Settle(accountID, ad.model.ID(), ad.estTokens, res.Usage)
		settled = true

		if res.Proposal != nil {
			ad.proposals.put(&storedProposal{projectID: projectID, accountID: accountID, result: res, created: time.Now()})
		}
		var cost *float64
		if c, ok := ad.prices.Cost(ad.model.ID(), res.Usage); ok {
			cost = &c
		}
		base64 := int64(docVersion)
		before, cleared, introduced := res.ErrorsBefore, res.Cleared, res.IntroducedErrors
		if _, err := ad.runs.Insert(r.Context(), store.AssistantRun{
			AccountID: accountID, ProjectID: projectID, Kind: "proposal", Model: res.Model, StartedAt: started,
			WallMS: res.Wall.Milliseconds(), TokensIn: res.Usage.TokensIn, TokensOut: res.Usage.TokensOut, TokensCached: res.Usage.CachedIn,
			ToolCalls: res.ToolCalls, Iterations: res.Iterations, DRCRuns: res.DRCRuns, CostUSD: cost,
			Outcome: string(res.Outcome), StopReason: res.StopReason, BaseDocVersion: &base64,
			ViolationsBefore: &before, ViolationsCleared: &cleared, ViolationsIntroduced: &introduced,
		}); err != nil {
			log.Printf("assistant: recording run: %v", err)
		}
		sse.send("proposal", res)
	}
}

type proposalView struct {
	agent.ProposalResult
	DiffText      string `json:"diff_text"`
	DiffTruncated bool   `json:"diff_truncated"`
	Status        string `json:"status"`
}

func handleAssistantProposal(ad *assistantDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := ad.authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		it, ok := ad.proposals.get(r.PathValue("id"), accountID, r.PathValue("pid"))
		if !ok || !ad.authSvc.Owns(r.Context(), accountID, r.PathValue("id")) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		p := it.result.Proposal
		d, trunc := proposal.UnifiedDiff(p.BaseText(), p.Serialize(), 2, diffMaxLines)
		writeJSON(w, http.StatusOK, proposalView{ProposalResult: it.result, DiffText: d, DiffTruncated: trunc, Status: string(p.Status())})
	}
}

func handleAssistantMerge(ad *assistantDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := ad.authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		projectID := r.PathValue("id")
		it, ok := ad.proposals.get(projectID, accountID, r.PathValue("pid"))
		if !ok || !ad.authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		router, err := ad.registry.routerFor(r.Context(), projectID)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		err = it.result.Proposal.Merge(&routerTarget{r: router, ctx: r.Context()})
		var stale *proposal.StaleError
		switch {
		case err == nil:
			ad.proposals.drop(it.result.ProposalID)
			writeJSON(w, http.StatusOK, map[string]any{"merged": true, "doc_version": router.Session().CurrentDocVersion(), "ops": len(it.result.Ops)})
		case errors.As(err, &stale):
			writeJSON(w, http.StatusConflict, map[string]any{"code": "STALE_PROPOSAL", "base_doc_version": stale.BaseDocVersion, "live_doc_version": stale.LiveDocVersion})
		case errors.Is(err, proposal.ErrNotOpen):
			writeError(w, http.StatusConflict, "PROPOSAL_NOT_OPEN")
		default:
			log.Printf("assistant: merge: %v", err)
			writeError(w, http.StatusConflict, "MERGE_FAILED")
		}
	}
}

func handleAssistantReject(ad *assistantDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := ad.authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		projectID := r.PathValue("id")
		it, ok := ad.proposals.get(projectID, accountID, r.PathValue("pid"))
		if !ok || !ad.authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		_ = it.result.Proposal.Reject()
		ad.proposals.drop(it.result.ProposalID)
		w.WriteHeader(http.StatusNoContent)
	}
}
