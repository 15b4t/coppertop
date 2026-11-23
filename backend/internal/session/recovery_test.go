package session

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// TestT6RecoveryReplayRestoresDocVersion is the blocking recovery test
// (T-6, docs/history/plan/phase_01.md §10.2; see also
// docs/architecture/storage-and-revisions.md's "Replay purity"): simulate a crash mid-session by discarding the live
// in-memory Session and rebuilding a new one from the same immutable
// source, then replaying the real session_commands log from Postgres. The
// recovered doc_version and AST must exactly match what the live session
// had reached. Skipped unless DATABASE_URL points at a real Postgres (see
// lease_test.go's testPool for the same pattern).
func TestT6RecoveryReplayRestoresDocVersion(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed recovery test")
	}
	ctx := context.Background()

	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('t6-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	log := store.NewCommandLog(pool)
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	// "Live" session: apply commands, appending each to the real log
	// before advancing -- mirroring the fixed order
	// (docs/architecture/session-and-protocol.md's "Mutation order is
	// fixed, and the order matters"): patch, then
	// append to session_commands, then (in production) ACK.
	liveDoc, err := kicad.ParseAsPCB(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	live := New("live", projectID, liveDoc)

	type applied struct {
		action, target string
		params         json.RawMessage
	}
	commands := []applied{
		{ActionMoveComponent, testUUID, mustJSON(t, map[string]float64{"x": 15, "y": 25})},
		{ActionRotateComponent, testUUID, mustJSON(t, map[string]float64{"angle": 90})},
		{ActionMoveComponent, testUUID, mustJSON(t, map[string]float64{"x": 99, "y": 88})},
	}

	var seq uint64
	for _, c := range commands {
		var cmd Command
		switch c.action {
		case ActionMoveComponent:
			var p struct{ X, Y float64 }
			if err := json.Unmarshal(c.params, &p); err != nil {
				t.Fatal(err)
			}
			cmd = MoveCommand{X: p.X, Y: p.Y}
		case ActionRotateComponent:
			var p struct{ Angle float64 }
			if err := json.Unmarshal(c.params, &p); err != nil {
				t.Fatal(err)
			}
			cmd = RotateCommand{Angle: p.Angle}
		}
		if err := live.Apply(c.target, cmd); err != nil {
			t.Fatalf("Apply %s: %v", c.action, err)
		}
		seq++
		if _, err := log.Append(ctx, projectID, seq, c.action, c.target, c.params, live.DocVersion); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	// Simulate the crash: no reference to `live` survives past this
	// point in a real recovery path. Recover from source + log only.
	recoveredDoc, err := kicad.ParseAsPCB(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	recovered := New("recovered", projectID, recoveredDoc)

	logged, err := log.Fetch(ctx, projectID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(logged) != len(commands) {
		t.Fatalf("Fetch returned %d entries, want %d", len(logged), len(commands))
	}

	entries := make([]ReplayEntry, len(logged))
	for i, lc := range logged {
		entries[i] = ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}
	if err := Replay(recovered, entries); err != nil {
		t.Fatalf("Replay: %v", err)
	}

	if recovered.DocVersion != live.DocVersion {
		t.Errorf("recovered DocVersion = %d, want %d (live)", recovered.DocVersion, live.DocVersion)
	}
	if got, want := kicad.Serialize(recovered.Doc), kicad.Serialize(live.Doc); got != want {
		t.Errorf("recovered AST differs from live AST:\n  want: %q\n  got:  %q", want, got)
	}
}

// TestT6RecoveryReplayRestoresCreateAndDelete extends T-6 to architecture
// Δ1's object lifecycle protocol: the server-assigned UUID a CREATE_TRACE
// produces must be exactly reconstructed on replay (from the target_uuid
// column, not re-generated), and an UNDO of a create must replay back to
// "the node is gone" correctly too.
func TestT6RecoveryReplayRestoresCreateAndDelete(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed recovery test")
	}
	ctx := context.Background()

	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('t6-lifecycle-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	log := store.NewCommandLog(pool)
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	liveDoc, err := kicad.ParseAsPCB(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	live := New("live", projectID, liveDoc)

	var seq uint64
	appendLog := func(action, target string, params json.RawMessage) {
		t.Helper()
		seq++
		if _, err := log.Append(ctx, projectID, seq, action, target, params, live.DocVersion); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	segID := kicad.NewUUID()
	segParams := mustJSON(t, CreateSegmentParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.25, Layer: "F.Cu", Net: 1})
	if err := live.CreateSegment(segID, CreateSegmentParams{StartX: 1, StartY: 2, EndX: 3, EndY: 4, Width: 0.25, Layer: "F.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	appendLog(ActionCreateTrace, segID, segParams)

	viaID := kicad.NewUUID()
	viaParams := mustJSON(t, CreateViaParams{X: 5, Y: 6, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1})
	if err := live.CreateVia(viaID, CreateViaParams{X: 5, Y: 6, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1}); err != nil {
		t.Fatalf("CreateVia: %v", err)
	}
	appendLog(ActionCreateVia, viaID, viaParams)

	if err := live.DeleteObject(segID); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	appendLog(ActionDeleteObject, segID, json.RawMessage("{}"))

	// UNDO the delete (segment comes back), logged the same way the real
	// router logs UNDO: original action name, no target_uuid, no params --
	// replay must reconstruct the segment's re-insertion via the session's
	// own undo stack, not from anything stored in this log entry.
	if _, _, _, err := live.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	appendLog(ActionUndo, "", json.RawMessage("{}"))

	recoveredDoc, err := kicad.ParseAsPCB(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	recovered := New("recovered", projectID, recoveredDoc)

	logged, err := log.Fetch(ctx, projectID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	entries := make([]ReplayEntry, len(logged))
	for i, lc := range logged {
		entries[i] = ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}
	if err := Replay(recovered, entries); err != nil {
		t.Fatalf("Replay: %v", err)
	}

	if recovered.DocVersion != live.DocVersion {
		t.Errorf("recovered DocVersion = %d, want %d (live)", recovered.DocVersion, live.DocVersion)
	}
	if _, ok := recovered.Index[segID]; !ok {
		t.Error("recovered session does not have the segment re-inserted by undo")
	}
	if _, ok := recovered.Index[viaID]; !ok {
		t.Error("recovered session does not have the via")
	}
	if got, want := kicad.Serialize(recovered.Doc), kicad.Serialize(live.Doc); got != want {
		t.Errorf("recovered AST differs from live AST:\n  want: %q\n  got:  %q", want, got)
	}
}

// TestT6RecoveryReplayRestoresFootprintTopLevelUUID extends T-6 to
// CREATE_FOOTPRINT specifically. Deliberately narrower than
// TestT6RecoveryReplayRestoresCreateAndDelete's full byte-exact AST
// comparison: replay.go documents a real, accepted gap for this action --
// CreateFootprint generates fresh sub-element (pad/fp_text) identities on
// every call, including during replay, since footprintlib.Instantiate
// never persists the ones a live call happened to assign, so they were
// never recorded in session_commands to reconstruct exactly. This test
// asserts what IS guaranteed (the footprint's own top-level identity, the
// one thing session_commands' target_uuid column actually records,
// reconstructs exactly) and does not assert full-document byte-exactness,
// which would fail for this known, documented reason rather than a real
// bug.
func TestT6RecoveryReplayRestoresFootprintTopLevelUUID(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed recovery test")
	}
	ctx := context.Background()

	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('t6-footprint-test', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	log := store.NewCommandLog(pool)
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	liveDoc, err := kicad.ParseAsPCB(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	live := New("live", projectID, liveDoc)

	fpID := kicad.NewUUID()
	fpParams := mustJSON(t, CreateFootprintParams{FootprintID: testFootprintID, X: 30, Y: 40})
	if err := live.CreateFootprint(fpID, CreateFootprintParams{FootprintID: testFootprintID, X: 30, Y: 40}); err != nil {
		t.Fatalf("CreateFootprint: %v", err)
	}
	if _, err := log.Append(ctx, projectID, 1, ActionCreateFootprint, fpID, fpParams, live.DocVersion); err != nil {
		t.Fatalf("Append: %v", err)
	}

	recoveredDoc, err := kicad.ParseAsPCB(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	recovered := New("recovered", projectID, recoveredDoc)

	logged, err := log.Fetch(ctx, projectID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	entries := make([]ReplayEntry, len(logged))
	for i, lc := range logged {
		entries[i] = ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}
	if err := Replay(recovered, entries); err != nil {
		t.Fatalf("Replay: %v", err)
	}

	if recovered.DocVersion != live.DocVersion {
		t.Errorf("recovered DocVersion = %d, want %d (live)", recovered.DocVersion, live.DocVersion)
	}
	node, ok := recovered.Index[fpID]
	if !ok {
		t.Fatal("recovered session does not have the footprint under its original identity")
	}
	x, y, _, err := kicad.AtPosition(node)
	if err != nil {
		t.Fatalf("AtPosition: %v", err)
	}
	if x != 30 || y != 40 {
		t.Errorf("recovered footprint position = %v,%v, want 30,40", x, y)
	}
}
