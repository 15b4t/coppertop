package proposal

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

const board = "../../../testdata/boards/small.kicad_pcb"

func live(t *testing.T) *session.Session {
	t.Helper()
	src, err := os.ReadFile(board)
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	return session.New("p", "p", doc)
}

func find(t *testing.T, s *session.Session, head string) string {
	t.Helper()
	for id := range s.Index {
		if h, l, ok := s.NodeInfo(id); ok && h == head && !l {
			return id
		}
	}
	t.Skipf("no %s on board", head)
	return ""
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestProposalLeavesLiveUntouchedUntilMerge(t *testing.T) {
	l := live(t)
	m := NewManager(l, ops.Default(), 2)
	before, v0 := l.Snapshot()
	fp := find(t, l, "footprint")

	p, err := m.New()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Add(ops.Op{Name: "move_component", Target: fp, Params: raw(`{"x":77,"y":88}`)}); err != nil {
		t.Fatal(err)
	}
	if err := p.Add(ops.Op{Name: "create_via", Params: raw(`{"x":3,"y":3,"size":0.8,"drill":0.4,"layer1":"F.Cu","layer2":"B.Cu","net":0}`)}); err != nil {
		t.Fatal(err)
	}
	if after, v := l.Snapshot(); after != before || v != v0 {
		t.Fatal("live session changed while the proposal was only a fork")
	}
	if p.Serialize() == before || p.BaseText() != before {
		t.Fatal("fork must differ from base, and BaseText must equal the live board at fork time")
	}
	if _, err := kicad.ParseAsPCB(context.Background(), p.Serialize()); err != nil {
		t.Fatalf("serialized proposal must re-parse (it feeds DRC): %v", err)
	}

	forkText := p.Serialize()
	if err := p.Merge(SessionTarget{l}); err != nil {
		t.Fatal(err)
	}
	if got, _ := l.Snapshot(); got != forkText {
		t.Fatal("after merge the live board must equal the fork the DRC saw, byte for byte")
	}
	if l.CurrentDocVersion() != v0+2 {
		t.Fatalf("doc_version %d, want %d", l.CurrentDocVersion(), v0+2)
	}
	// Merged ops are ordinary commands: undoable one by one back to the original bytes.
	for i := 0; i < 2; i++ {
		if _, _, _, err := l.Undo(); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := l.Snapshot(); got != before {
		t.Fatal("undoing the merged ops must restore the original board byte-exactly (G6)")
	}
	if m.Open() != 0 || p.Status() != StatusMerged {
		t.Fatalf("open=%d status=%s", m.Open(), p.Status())
	}
}

func TestRejectDropsAndFreesSlot(t *testing.T) {
	l := live(t)
	m := NewManager(l, ops.Default(), 1)
	p, _ := m.New()
	if _, err := m.New(); !errors.Is(err, ErrTooManyOpen) {
		t.Fatalf("cap not enforced: %v", err)
	}
	before, _ := l.Snapshot()
	if err := p.Reject(); err != nil {
		t.Fatal(err)
	}
	if after, _ := l.Snapshot(); after != before {
		t.Fatal("reject touched live")
	}
	if err := p.Add(ops.Op{Name: "flip_component", Target: find(t, l, "footprint")}); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("add after reject: %v", err)
	}
	if _, err := m.New(); err != nil {
		t.Fatalf("slot not freed: %v", err)
	}
}

func TestRefusedOpLeavesForkUnchanged(t *testing.T) {
	l := live(t)
	p, _ := NewManager(l, ops.Default(), 1).New()
	before := p.Serialize()
	if err := p.Add(ops.Op{Name: "move_component", Target: "R1", Params: raw(`{"x":1,"y":1}`)}); err == nil {
		t.Fatal("ref target must be refused")
	}
	if p.Serialize() != before || len(p.Ops()) != 0 {
		t.Fatal("refused op changed the fork")
	}
}

func TestStaleMergeRefusedThenRebaseReportsConflicts(t *testing.T) {
	l := live(t)
	m := NewManager(l, ops.Default(), 2)
	seg := find(t, l, "segment")
	fp := find(t, l, "footprint")

	p, _ := m.New()
	if err := p.Add(ops.Op{Name: "delete_object", Target: seg}); err != nil {
		t.Fatal(err)
	}
	if err := p.Add(ops.Op{Name: "move_component", Target: fp, Params: raw(`{"x":5,"y":5}`)}); err != nil {
		t.Fatal(err)
	}

	// The human deletes the same segment first.
	if err := l.DeleteObject(seg); err != nil {
		t.Fatal(err)
	}
	before, _ := l.Snapshot()
	var se *StaleError
	if err := p.Merge(SessionTarget{l}); !errors.As(err, &se) {
		t.Fatalf("want StaleError, got %v", err)
	}
	if after, _ := l.Snapshot(); after != before {
		t.Fatal("a refused stale merge must not touch live")
	}

	np, conflicts, err := p.Rebase()
	if err != nil {
		t.Fatal(err)
	}
	if len(conflicts) != 1 || conflicts[0].Index != 0 || conflicts[0].Op.Name != "delete_object" {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	if len(np.Ops()) != 1 || np.BaseDocVersion != l.CurrentDocVersion() {
		t.Fatalf("rebased proposal wrong: ops=%d base=%d", len(np.Ops()), np.BaseDocVersion)
	}
	if p.Status() != StatusRejected {
		t.Fatal("old proposal must be rejected after rebase")
	}
	if err := np.Merge(SessionTarget{l}); err != nil {
		t.Fatalf("rebased proposal should merge: %v", err)
	}
}

type failingTarget struct {
	SessionTarget
	failAt, n int
	undos     int
}

func (f *failingTarget) Apply(e session.ReplayEntry) error {
	if f.n == f.failAt {
		return errors.New("boom")
	}
	f.n++
	return f.SessionTarget.Apply(e)
}
func (f *failingTarget) Undo() error { f.undos++; return f.SessionTarget.Undo() }

func TestMergeIsAllOrNothing(t *testing.T) {
	l := live(t)
	fp := find(t, l, "footprint")
	p, _ := NewManager(l, ops.Default(), 1).New()
	for _, x := range []string{"1", "2", "3"} {
		if err := p.Add(ops.Op{Name: "move_component", Target: fp, Params: raw(`{"x":` + x + `,"y":0}`)}); err != nil {
			t.Fatal(err)
		}
	}
	before, v := l.Snapshot()
	ft := &failingTarget{SessionTarget: SessionTarget{l}, failAt: 2}
	if err := p.Merge(ft); err == nil {
		t.Fatal("expected failure")
	}
	// Undo is itself a versioned mutation, so doc_version moves forward (never back); the bytes must not.
	after, v2 := l.Snapshot()
	if after != before {
		t.Fatal("partial merge not rolled back byte-exactly")
	}
	if v2 < v {
		t.Fatal("doc_version must never go backwards")
	}
	if p.Status() != StatusOpen {
		t.Fatal("failed merge must leave the proposal open")
	}
}

func TestDiff(t *testing.T) {
	l := live(t)
	fp := find(t, l, "footprint")
	seg := find(t, l, "segment")
	p, _ := NewManager(l, ops.Default(), 1).New()
	add := func(op ops.Op) {
		t.Helper()
		if err := p.Add(op); err != nil {
			t.Fatal(err)
		}
	}
	add(ops.Op{Name: "move_component", Target: fp, Params: raw(`{"x":1,"y":1}`)})
	add(ops.Op{Name: "rotate_component", Target: fp, Params: raw(`{"angle":90}`)})
	add(ops.Op{Name: "delete_object", Target: seg})
	add(ops.Op{Name: "create_via", Params: raw(`{"x":3,"y":3,"size":0.8,"drill":0.4,"layer1":"F.Cu","layer2":"B.Cu","net":0}`)})
	d := p.Diff()
	if d.Ops != 4 || len(d.Modified) != 1 || d.Modified[0] != fp || len(d.Deleted) != 1 || d.Deleted[0] != seg || len(d.Created) != 1 {
		t.Fatalf("diff = %+v", d)
	}
}

func TestForkIsByteIdenticalAndIndependent(t *testing.T) {
	l := live(t)
	f := l.Fork()
	a, va := l.Snapshot()
	b, vb := f.Snapshot()
	if a != b || va != vb {
		t.Fatal("a fresh fork must serialize byte-identically at the same doc_version")
	}
	if len(f.Index) != len(l.Index) {
		t.Fatalf("fork index %d, live %d", len(f.Index), len(l.Index))
	}
}
