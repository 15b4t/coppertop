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
	liveDoc, err := kicad.ParseAsPCB(context.Background(), src)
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
	recoveredDoc, err := kicad.ParseAsPCB(context.Background(), src)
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

// zoneTestBoardWithExtraVia is zoneTestBoard() (internal/session/create_zone_test.go)
// plus one additional same-net via inside squareOutline()'s bounds --
// standing in for "the document this project's own Reconstruct would
// re-parse from source has drifted from what the original live CREATE_ZONE
// call actually saw" (in real use this would be earlier commands in the
// same session_commands log; here a second obstacle already present in the
// source is a simpler, equally real way to make a recompute produce
// different geometry than what was originally stored).
func zoneTestBoardWithExtraVia() string {
	return `(kicad_pcb
	(footprint "R1" (uuid "` + testUUID + `") (at 10 20 90))
	(via (at 5 5) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 1) (uuid "11111111-1111-4111-8111-111111111111"))
	(segment (start 0 0) (end 0 10) (width 0.25) (layer "F.Cu") (net 2) (uuid "22222222-2222-4222-8222-222222222222"))
	(via (at 8 8) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 2) (uuid "33333333-3333-4333-8333-333333333333"))
)`
}

// mergeZoneFillForTest returns paramsJSON with a "zone_fill" field added --
// the shape internal/ws/router.go's applyLocked actually persists into a
// CREATE_ZONE log row (session.ZoneFillLogExtension merged in via
// mergeJSONField), reproduced by hand here since this test lives in
// internal/session, which has no dependency on internal/ws.
func mergeZoneFillForTest(t *testing.T, paramsJSON []byte, fill StoredZoneFill) json.RawMessage {
	t.Helper()
	m := map[string]json.RawMessage{}
	if err := json.Unmarshal(paramsJSON, &m); err != nil {
		t.Fatal(err)
	}
	fillJSON, err := json.Marshal(fill)
	if err != nil {
		t.Fatal(err)
	}
	m["zone_fill"] = fillJSON
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestReplayCreateZoneUsesStoredGeometryOnVersionMismatch is ISS-05's
// regression test: a CREATE_ZONE row logged under one
// zonefill.FillAlgorithmVersion must replay to the ORIGINALLY COMPUTED
// geometry, never a fresh recompute, once that version no longer matches
// what's current -- otherwise reconstructing an old revision (or replaying
// past it toward a newer one) would silently show the user different
// copper than what their board actually contained. There is no second real
// Fill algorithm version to bump for a test, so this uses
// currentFillAlgorithmVersion (replay.go), a package-level test-only seam
// that replayOne compares a logged row's stored version against instead of
// zonefill.FillAlgorithmVersion directly -- production code never assigns
// to it.
func TestReplayCreateZoneUsesStoredGeometryOnVersionMismatch(t *testing.T) {
	// "Live" call: the original CREATE_ZONE, against the ORIGINAL board
	// (zoneTestBoard(), one via + one segment). This is what a real user's
	// session actually saved.
	live := newTestSession(t, zoneTestBoard())
	id := kicad.NewUUID()
	params := CreateZoneParams{
		Layer: "F.Cu", Net: 2, NetName: "SIG", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
	}
	originalResult, err := live.CreateZoneWithFillResult(id, params)
	if err != nil {
		t.Fatalf("CreateZoneWithFillResult: %v", err)
	}
	originalSerialized := kicad.Serialize(live.Doc)

	paramsJSON, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	// The log row internal/ws/router.go's applyLocked would actually have
	// persisted for this live call: the client's params plus the fill
	// this build's real zonefill.FillAlgorithmVersion computed.
	loggedParams := mergeZoneFillForTest(t, paramsJSON, ZoneFillLogExtension(originalResult))
	entries := []ReplayEntry{{Action: ActionCreateZone, TargetUUID: id, Params: loggedParams}}

	// mutatedSrc is what Reconstruct would actually re-parse from source in
	// this test -- it has one MORE same-net obstacle than the board the
	// original live call saw, so a recompute (ignoring stored geometry)
	// provably produces a different fill than what was originally stored.
	mutatedSrc := zoneTestBoardWithExtraVia()

	t.Run("version matches: recomputes, diverging from the original (sanity check on the fixture)", func(t *testing.T) {
		doc, err := kicad.ParseAsPCB(context.Background(), mutatedSrc)
		if err != nil {
			t.Fatal(err)
		}
		sess := New("recovered-match", "p1", doc)
		if err := Replay(sess, entries); err != nil {
			t.Fatalf("Replay: %v", err)
		}
		if got := kicad.Serialize(sess.Doc); got == originalSerialized {
			t.Fatal("recomputed geometry against a board with an extra obstacle unexpectedly matches the original -- fixture isn't exercising a real obstacle difference, this test proves nothing")
		}
	})

	t.Run("version mismatch: reconstructs from stored geometry, ignoring the mutated board's obstacles", func(t *testing.T) {
		previous := currentFillAlgorithmVersion
		currentFillAlgorithmVersion = "simulated-future-algorithm-version"
		t.Cleanup(func() { currentFillAlgorithmVersion = previous })

		doc, err := kicad.ParseAsPCB(context.Background(), mutatedSrc)
		if err != nil {
			t.Fatal(err)
		}
		sess := New("recovered-mismatch", "p1", doc)
		if err := Replay(sess, entries); err != nil {
			t.Fatalf("Replay: %v", err)
		}
		node, ok := sess.Index[id]
		if !ok {
			t.Fatal("zone not indexed after replay")
		}
		gotFilledPolygon := node.Child("filled_polygon")
		wantFilledPolygon := live.Index[id].Child("filled_polygon")
		if gotFilledPolygon.IsNil() || wantFilledPolygon.IsNil() {
			t.Fatal("filled_polygon missing on one side of the comparison")
		}
		got, want := kicad.SerializeNode(gotFilledPolygon), kicad.SerializeNode(wantFilledPolygon)
		if got != want {
			t.Errorf("version-mismatch replay's filled_polygon =\n  %s\nwant the ORIGINAL stored geometry (unaffected by the mutated board's extra obstacle):\n  %s", got, want)
		}
	})
}
