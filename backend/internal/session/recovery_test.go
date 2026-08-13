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
// (§6.4 T-6, §5.6): simulate a crash mid-session by discarding the live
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
	// before advancing -- mirroring the fixed order (§5.5): patch, then
	// append to session_commands, then (in production) ACK.
	liveDoc, err := kicad.Parse(ctx, src)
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
		if err := log.Append(ctx, projectID, seq, c.action, c.target, c.params, live.DocVersion); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	// Simulate the crash: no reference to `live` survives past this
	// point in a real recovery path. Recover from source + log only.
	recoveredDoc, err := kicad.Parse(ctx, src)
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
