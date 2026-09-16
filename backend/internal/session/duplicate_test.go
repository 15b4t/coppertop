package session

import (
	"errors"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestDuplicateSegmentOffsetsAndGetsFreshIdentity(t *testing.T) {
	s := newTestSession(t, `(kicad_pcb (net 0 "") (segment (start 0 0) (end 10 0) (width 0.25) (layer "F.Cu") (net 0)
		(uuid "`+testUUID+`")))`)

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 5, 5); err != nil {
		t.Fatal(err)
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}
	clone, ok := s.Index[newID]
	if !ok {
		t.Fatal("clone not indexed")
	}
	startX, startY, endX, endY, width, _, _, err := kicad.SegmentFields(clone, nil)
	if err != nil {
		t.Fatal(err)
	}
	if startX != 5 || startY != 5 || endX != 15 || endY != 5 {
		t.Errorf("clone position = (%v,%v)-(%v,%v), want (5,5)-(15,5)", startX, startY, endX, endY)
	}
	if width != 0.25 {
		t.Errorf("clone width = %v, want 0.25 (unchanged)", width)
	}

	// The source itself must be completely untouched.
	src := s.Index[testUUID]
	sStartX, sStartY, sEndX, sEndY, _, _, _, err := kicad.SegmentFields(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sStartX != 0 || sStartY != 0 || sEndX != 10 || sEndY != 0 {
		t.Errorf("source position changed: (%v,%v)-(%v,%v)", sStartX, sStartY, sEndX, sEndY)
	}
}

func TestDuplicateViaOffsets(t *testing.T) {
	s := newTestSession(t, `(kicad_pcb (net 0 "") (via (at 5 5) (size 0.6) (drill 0.3) (layers "F.Cu" "B.Cu") (net 0)
		(uuid "`+testUUID+`")))`)

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 2, -3); err != nil {
		t.Fatal(err)
	}
	clone := s.Index[newID]
	x, y, size, drill, _, _, _, err := kicad.ViaFields(clone, nil)
	if err != nil {
		t.Fatal(err)
	}
	if x != 7 || y != 2 {
		t.Errorf("clone position = (%v, %v), want (7, 2)", x, y)
	}
	if size != 0.6 || drill != 0.3 {
		t.Errorf("clone size/drill changed: %v/%v", size, drill)
	}
}

func TestDuplicateGrLineOffsets(t *testing.T) {
	s := newTestSession(t, `(kicad_pcb (net 0 "")
		(gr_line (start -5 -5) (end 25 -5) (stroke (width 0.1) (type solid)) (layer "Edge.Cuts") (uuid "`+testUUID+`")))`)

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 1, 1); err != nil {
		t.Fatal(err)
	}
	clone := s.Index[newID]
	startX, startY, endX, endY, _, _, err := kicad.GraphicFields(clone)
	if err != nil {
		t.Fatal(err)
	}
	if startX != -4 || startY != -4 || endX != 26 || endY != -4 {
		t.Errorf("clone position = (%v,%v)-(%v,%v), want (-4,-4)-(26,-4)", startX, startY, endX, endY)
	}
}

func TestDuplicateGrTextOffsets(t *testing.T) {
	s := newTestSession(t, `(kicad_pcb (net 0 "")
		(gr_text "High Voltage" (at 73.406 73.406 0) (layer "F.SilkS") (uuid "`+testUUID+`")
			(effects (font (size 1.5 1.5) (thickness 0.2)))))`)

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 2, 2); err != nil {
		t.Fatal(err)
	}
	clone := s.Index[newID]
	text, x, y, _, _, height, thickness, err := kicad.TextFields(clone)
	if err != nil {
		t.Fatal(err)
	}
	if x != 75.406 || y != 75.406 {
		t.Errorf("clone position = (%v, %v), want (75.406, 75.406)", x, y)
	}
	if text != "High Voltage" {
		t.Errorf("clone text = %q, want unchanged", text)
	}
	if height != 1.5 || thickness != 0.2 {
		t.Errorf("clone height/thickness changed: %v/%v", height, thickness)
	}
}

func TestDuplicateFootprintOffsetsAndRekeysSubIdentities(t *testing.T) {
	const subUUID = "11111111-1111-1111-1111-111111111111"
	s := newTestSession(t, `(kicad_pcb (net 0 "") (footprint "R1" (uuid "`+testUUID+`") (at 10 20 90)
		(fp_text reference "R1" (at 0 0) (layer "F.SilkS") (uuid "`+subUUID+`"))))`)

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 3, 4); err != nil {
		t.Fatal(err)
	}
	clone := s.Index[newID]

	// Regression check for a real bug caught by a real-browser check, not
	// this suite: restyleSubElementIdentities (called below the fold, for
	// the nested fp_text check) walks footprintlib.IdentityNodes, which
	// includes the footprint's OWN top-level (uuid ...) node, not just
	// nested descendants -- calling it after overwriteTopLevelIdentity
	// silently clobbered the clone's own top-level identity with a
	// deterministic derivative, so s.Index[newID] pointed at a node whose
	// own uuid text did NOT equal newID. A fresh reload (view.Project's
	// own identity resolution, kicad.ResolveTopLevelIdentities) then
	// couldn't find the duplicated footprint at all under the uuid the ACK
	// had reported.
	if got := kicad.NodeIdentity(clone); got != newID {
		t.Errorf("clone's own top-level identity = %q, want %q", got, newID)
	}

	x, y, angle, err := kicad.AtPosition(clone)
	if err != nil {
		t.Fatal(err)
	}
	if x != 13 || y != 24 {
		t.Errorf("clone position = (%v, %v), want (13, 24)", x, y)
	}
	if angle != 90 {
		t.Errorf("clone angle = %v, want unchanged 90", angle)
	}

	// The nested fp_text's own uuid must have been rekeyed -- not left
	// identical to the source's sub-element uuid (a real collision risk
	// once both footprints share a board).
	var cloneSubUUID string
	for c := range clone.Children() {
		if c.Kind() == kicad.KindList && c.Head() == "fp_text" {
			if id := c.Child("uuid"); !id.IsNil() && id.NumChildren() >= 2 {
				cloneSubUUID = kicad.AtomValue(id.ChildAt(1))
			}
		}
	}
	if cloneSubUUID == "" {
		t.Fatal("clone's fp_text has no uuid")
	}
	if cloneSubUUID == subUUID {
		t.Error("clone's fp_text uuid was not rekeyed -- collides with the source's")
	}

	// The source's own sub-element uuid must be untouched.
	src := s.Index[testUUID]
	var srcSubUUID string
	for c := range src.Children() {
		if c.Kind() == kicad.KindList && c.Head() == "fp_text" {
			if id := c.Child("uuid"); !id.IsNil() && id.NumChildren() >= 2 {
				srcSubUUID = kicad.AtomValue(id.ChildAt(1))
			}
		}
	}
	if srcSubUUID != subUUID {
		t.Errorf("source's own fp_text uuid changed: got %q, want %q", srcSubUUID, subUUID)
	}
}

func TestDuplicateAllowsAnAlreadyLockedFootprint(t *testing.T) {
	s := newTestSession(t, testBoard())
	if err := s.SetLocked(testUUID, true); err != nil {
		t.Fatal(err)
	}

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 1, 1); err != nil {
		t.Fatalf("DuplicateObject on a locked footprint should succeed: %v", err)
	}
	// The copy is a new, independent, unlocked object by design (see
	// DuplicateObject's own doc comment) -- the source's lock state must
	// not carry over.
	if kicad.FootprintLocked(s.Index[newID]) {
		t.Error("expected the duplicate to NOT be locked")
	}
	if !kicad.FootprintLocked(s.Index[testUUID]) {
		t.Error("expected the source to remain locked")
	}
}

func TestDuplicateRejectsZone(t *testing.T) {
	s := newTestSession(t, zoneTestBoard())
	id := kicad.NewUUID()
	if _, err := s.CreateZone(id, CreateZoneParams{
		Layer: "F.Cu", Net: 1, NetName: "GND", Outline: squareOutline(),
		Clearance: 0.2, MinThickness: 0.1, ThermalGap: 0.2, ThermalBridgeWidth: 0.4,
		HatchEdge: 0.5, Priority: 0,
	}); err != nil {
		t.Fatal(err)
	}

	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, id, 1, 1); err == nil {
		t.Error("expected DuplicateObject on a zone to be rejected, got nil error")
	}
}

func TestDuplicateRejectsUnknownTarget(t *testing.T) {
	s := newTestSession(t, testBoard())
	if _, _, err := s.DuplicateObject(kicad.NewUUID(), "not-a-real-uuid", 0, 0); !errors.Is(err, ErrUnknownTarget) {
		t.Errorf("DuplicateObject(unknown source) = %v, want ErrUnknownTarget", err)
	}
}

func TestDuplicateUndoRemovesTheClone(t *testing.T) {
	s := newTestSession(t, testBoard())
	newID := kicad.NewUUID()
	if _, _, err := s.DuplicateObject(newID, testUUID, 1, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Index[newID]; ok {
		t.Error("expected the clone to be gone after undo")
	}
	if _, ok := s.Index[testUUID]; !ok {
		t.Error("the original must still exist after undoing its duplicate")
	}
}
