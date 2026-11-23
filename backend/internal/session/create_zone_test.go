package session

import (
	"os"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// zoneTestBoard is testBoard() plus one via and one segment on F.Cu, net 1
// -- real obstacles for CreateZone's fill to actually clear, not a bare
// footprint-only fixture.
func zoneTestBoard() string {
	return `(kicad_pcb
	(footprint "R1" (uuid "` + testUUID + `") (at 10 20 90))
	(via (at 5 5) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 1) (uuid "11111111-1111-4111-8111-111111111111"))
	(segment (start 0 0) (end 0 10) (width 0.25) (layer "F.Cu") (net 2) (uuid "22222222-2222-4222-8222-222222222222"))
)`
}

func squareOutline() []ZonePoint {
	return []ZonePoint{{X: 0, Y: 0}, {X: 10, Y: 0}, {X: 10, Y: 10}, {X: 0, Y: 10}}
}

func TestCreateZoneAssignsIdentityAndIndexesIt(t *testing.T) {
	s := newTestSession(t, zoneTestBoard())

	id := kicad.NewUUID()
	degraded, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
		HatchEdge: 0.5, Priority: 0,
	})
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if degraded {
		t.Error("plain single-obstacle-free zone should not report degraded")
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	node, ok := s.Index[id]
	if !ok {
		t.Fatal("created zone is not indexed by its identity")
	}
	if node.Head() != "zone" {
		t.Errorf("indexed node Head() = %q, want zone", node.Head())
	}
	if node.Child("filled_polygon").IsNil() {
		t.Error("created zone has no filled_polygon -- fill did not run or produced nothing")
	}
}

// TestCreateZoneClearsRealViaObstacle confirms the via on F.Cu/net 1 (a
// DIFFERENT net from the zone's own net 2 here, so ConnectNone) actually
// produces a hole in the fill -- not just that a filled_polygon exists at
// all.
func TestCreateZoneClearsRealViaObstacle(t *testing.T) {
	s := newTestSession(t, zoneTestBoard())

	id := kicad.NewUUID()
	// Zone net 2 (matches the segment, different from the via's net 1) so
	// the via is excluded as ConnectNone and the segment is same-net.
	if _, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 2, NetName: "SIG", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
	}); err != nil {
		t.Fatalf("CreateZone: %v", err)
	}

	node := s.Index[id]
	fp := node.Child("filled_polygon")
	if fp.IsNil() {
		t.Fatal("no filled_polygon")
	}
	pts := fp.Child("pts")
	if pts.IsNil() {
		t.Fatal("filled_polygon has no pts")
	}
	// A rectangle with one real via hole stitched in via a keyhole slit has
	// strictly more vertices than the plain 4-corner outline (4 outline
	// points + however many the via's clearance circle tessellates to,
	// visited twice each at the slit) -- a cheap, real structural signal
	// that a hole was actually cut, not just a copy of the outline.
	if pts.NumChildren() <= len(squareOutline()) {
		t.Errorf("filled_polygon has %d points, want more than the %d-point outline (expected a stitched via hole)", pts.NumChildren(), len(squareOutline()))
	}
}

// TestCreateZoneOverSmallSameNetViaSucceedsWithSolidFallback is a real bug
// this project's own frontend defaults could hit on any board with small
// vias (verified against testdata/boards/medium.kicad_pcb's real 0.45mm-
// size vias, common on any dense/HDI-style design, via a real WS session
// before this fix -- not a synthetic edge case): a same-net via too small
// for the zone panel's own default thermal_bridge_width (0.4mm) to fit 4
// spokes around without overlapping used to abort CreateZone entirely with
// NACK{invalid_params}, turning "draw a copper pour" into an unconditional
// failure the instant it touched such a via. zonefill.Fill now degrades
// that one obstacle to a plain solid clearance ring instead (fill.go's own
// doc comment) -- CreateZone must succeed, not merely "not panic."
func TestCreateZoneOverSmallSameNetViaSucceedsWithSolidFallback(t *testing.T) {
	board := `(kicad_pcb
	(footprint "R1" (uuid "` + testUUID + `") (at 30 30 90))
	(via (at 5 5) (size 0.45) (drill 0.2) (layers "F.Cu" "B.Cu") (net 1) (uuid "11111111-1111-4111-8111-111111111111"))
)`
	s := newTestSession(t, board)

	id := kicad.NewUUID()
	// Same net as the via (1) and the frontend's own real ZonePanel
	// defaults (thermal_bridge_width 0.4, thermal_gap 0.2) -- exactly the
	// combination that geometrically cannot fit 4 spokes around a
	// 0.225mm-radius via without them overlapping.
	degraded, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.15, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
		HatchEdge: 0.5, Priority: 0,
	})
	if err != nil {
		t.Fatalf("CreateZone: %v, want success (must degrade to a solid ring for this one via, not fail the whole zone)", err)
	}
	if node := s.Index[id]; node.Child("filled_polygon").IsNil() {
		t.Error("created zone has no filled_polygon -- fill did not run or produced nothing")
	}
	if !degraded {
		t.Error("CreateZone should report degraded=true when zonefill.Fill had to fall back for an obstacle")
	}
}

func TestCreateZoneThenUndoRemovesItAndRoundTrips(t *testing.T) {
	src := zoneTestBoard()
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if _, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
	}); err != nil {
		t.Fatalf("CreateZone: %v", err)
	}

	targetUUID, action, params, err := s.Undo()
	if err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if targetUUID != id {
		t.Errorf("Undo targetUUID = %q, want %q", targetUUID, id)
	}
	if action != ActionDeleteObject {
		t.Errorf("Undo action = %q, want %q", action, ActionDeleteObject)
	}
	if string(params) != "{}" {
		t.Errorf("Undo params = %s, want {}", params)
	}
	if _, ok := s.Index[id]; ok {
		t.Error("zone still indexed after undo of its creation")
	}
	if got := kicad.Serialize(s.Doc); got != original {
		t.Error("create-then-undo did not round-trip to the original board")
	}
}

func TestCreateZoneUndoThenRedoRestoresIt(t *testing.T) {
	s := newTestSession(t, zoneTestBoard())
	id := kicad.NewUUID()
	params := CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
		HatchEdge: 0.5, Priority: 3, ConnectPadsSolid: true,
	}
	if _, err := s.CreateZone(id, params); err != nil {
		t.Fatalf("CreateZone: %v", err)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}

	targetUUID, action, _, err := s.Redo()
	if err != nil {
		t.Fatalf("Redo: %v", err)
	}
	if targetUUID != id {
		t.Errorf("Redo targetUUID = %q, want %q", targetUUID, id)
	}
	if action != ActionCreateZone {
		t.Errorf("Redo action = %q, want %q", action, ActionCreateZone)
	}
	node, ok := s.Index[id]
	if !ok {
		t.Fatal("zone not indexed after redo")
	}
	// Redo re-ran CreateZone with the fields read back via zoneFields --
	// confirm the real settings (not zeroed defaults) survived the round
	// trip through the node, not just net/layer/outline.
	connectNode := node.Child("connect_pads")
	if connectNode.IsNil() {
		t.Fatal("redone zone has no connect_pads node")
	}
	hasYes := false
	for c := range connectNode.ChildrenFrom(1) {
		if c.Kind() == kicad.KindAtom && c.Raw() == "yes" {
			hasYes = true
		}
	}
	if !hasYes {
		t.Error("redone zone lost ConnectPadsSolid=true (connect_pads has no \"yes\")")
	}
	if prioNode := node.Child("priority"); prioNode.IsNil() || prioNode.ChildAt(1).Raw() != "3" {
		t.Error("redone zone lost its priority=3")
	}
}

func TestCreateZoneRejectsDegenerateOutline(t *testing.T) {
	s := newTestSession(t, zoneTestBoard())
	_, err := s.CreateZone(kicad.NewUUID(), CreateZoneParams{
		Layer: "F.Cu", Net: 1, Outline: []ZonePoint{{X: 0, Y: 0}, {X: 1, Y: 1}},
	})
	if err != ErrInvalidZoneOutline {
		t.Errorf("CreateZone with 2-point outline: err = %v, want ErrInvalidZoneOutline", err)
	}
	if s.DocVersion != 0 {
		t.Errorf("DocVersion = %d, want 0 (rejected before any mutation)", s.DocVersion)
	}
}

// TestCreateZoneOverRealisticBoardIsFast is a real performance regression
// guard for two real, verified bugs (stitchKeyholes' own doc comment,
// splitIntoRegions' own doc comment in internal/zonefill/islands.go): a
// full-board-sized zone over testdata/boards/medium.kicad_pcb's own
// ~2,500 same-layer via/segment obstacles used to take 15+ real seconds
// (measured via CPU profiling before the fix) -- while holding this
// session's own mutex, blocking every other connection to the same
// project for the whole duration. This exact scenario -- a same-net
// ground/power pour spanning most of a real board -- is one of the most
// common real actions a PCB designer takes, not a synthetic edge case; a
// regression back to quadratic behavior here would silently reintroduce a
// multi-second (or worse, on a larger board) stall on ordinary use. The
// bound (2s) is generous versus the ~150ms this takes today, to avoid
// flaking on a loaded CI machine, while still catching a return to the
// old algorithm's very different order of magnitude.
func TestCreateZoneOverRealisticBoardIsFast(t *testing.T) {
	src, err := os.ReadFile("../../testdata/boards/medium.kicad_pcb")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading medium.kicad_pcb: %v", err)
	}
	s := newTestSession(t, string(src))

	start := time.Now()
	_, err = s.CreateZone(kicad.NewUUID(), CreateZoneParams{
		Layer: "F.Cu", Net: 73, NetName: "",
		Outline: []ZonePoint{
			{X: -20.9, Y: -0.5}, {X: 146, Y: -0.5}, {X: 146, Y: 125.1}, {X: -20.9, Y: 125.1},
		},
		ConnectPadsSolid: false, Clearance: 0.2, MinThickness: 0.15,
		ThermalGap: 0.2, ThermalBridgeWidth: 0.4, HatchEdge: 0.5,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("CreateZone over a realistic full-board outline took %v, want well under 2s (this is real session.mu-held time other connections wait behind)", elapsed)
	}
	t.Logf("CreateZone over medium.kicad_pcb's full extent: %v", elapsed)
}
