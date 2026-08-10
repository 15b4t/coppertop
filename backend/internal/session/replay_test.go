package session

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestReplayReproducesLiveSessionState(t *testing.T) {
	src := `(kicad_pcb (footprint "R1" (uuid "` + testUUID + `") (at 10 20)))`

	// "Live" session: apply commands directly, recording what was applied.
	liveDoc, err := kicad.Parse(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	live := New("live", "p1", liveDoc)

	entries := []ReplayEntry{
		{Action: ActionMoveComponent, TargetUUID: testUUID, Params: mustJSON(t, map[string]float64{"x": 15, "y": 25})},
		{Action: ActionRotateComponent, TargetUUID: testUUID, Params: mustJSON(t, map[string]float64{"angle": 90})},
		{Action: ActionMoveComponent, TargetUUID: testUUID, Params: mustJSON(t, map[string]float64{"x": 99, "y": 88})},
		{Action: ActionUndo, Params: json.RawMessage("{}")},
	}

	for _, e := range entries {
		if err := replayOne(live, e); err != nil {
			t.Fatalf("applying %s live: %v", e.Action, err)
		}
	}

	// "Recovered" session: re-parse the same original source and replay
	// the same logged entries via the public Replay function.
	recoveredDoc, err := kicad.Parse(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	recovered := New("recovered", "p1", recoveredDoc)
	if err := Replay(recovered, entries); err != nil {
		t.Fatalf("Replay: %v", err)
	}

	if recovered.DocVersion != live.DocVersion {
		t.Errorf("DocVersion = %d, want %d (live)", recovered.DocVersion, live.DocVersion)
	}
	gotSerialized := kicad.Serialize(recovered.Doc)
	wantSerialized := kicad.Serialize(live.Doc)
	if gotSerialized != wantSerialized {
		t.Errorf("recovered AST differs from live AST:\n  want: %q\n  got:  %q", wantSerialized, gotSerialized)
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
