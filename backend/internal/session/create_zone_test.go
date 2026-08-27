package session

import (
	"testing"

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
	err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
		HatchEdge: 0.5, Priority: 0,
	})
	if err != nil {
		t.Fatalf("CreateZone: %v", err)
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
	if err := s.CreateZone(id, CreateZoneParams{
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

func TestCreateZoneThenUndoRemovesItAndRoundTrips(t *testing.T) {
	src := zoneTestBoard()
	s := newTestSession(t, src)
	original := kicad.Serialize(s.Doc)

	id := kicad.NewUUID()
	if err := s.CreateZone(id, CreateZoneParams{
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
	if err := s.CreateZone(id, params); err != nil {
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
	err := s.CreateZone(kicad.NewUUID(), CreateZoneParams{
		Layer: "F.Cu", Net: 1, Outline: []ZonePoint{{X: 0, Y: 0}, {X: 1, Y: 1}},
	})
	if err != ErrInvalidZoneOutline {
		t.Errorf("CreateZone with 2-point outline: err = %v, want ErrInvalidZoneOutline", err)
	}
	if s.DocVersion != 0 {
		t.Errorf("DocVersion = %d, want 0 (rejected before any mutation)", s.DocVersion)
	}
}
