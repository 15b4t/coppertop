package kicad

import (
	"context"
	"math"
	"testing"
)

func parseFootprint(t *testing.T, src string) Node {
	t.Helper()
	doc, err := ParseAsPCB(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseAsPCB: %v", err)
	}
	fp := doc.Root().Child("footprint")
	if fp.IsNil() {
		t.Fatal("no (footprint ...) node found")
	}
	return fp
}

func TestBuildIndex(t *testing.T) {
	doc, err := ParseAsPCB(context.Background(), `(kicad_pcb
  (footprint "R1" (uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001") (at 1 2))
  (footprint "R2" (uuid bare-uuid-value) (at 3 4))
)`)
	if err != nil {
		t.Fatal(err)
	}
	idx := BuildIndex(doc.Root())
	if len(idx) != 2 {
		t.Fatalf("len(idx) = %d, want 2", len(idx))
	}
	if idx["8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001"].IsNil() {
		t.Error("missing quoted-uuid footprint in index")
	}
	if idx["bare-uuid-value"].IsNil() {
		t.Error("missing bare-uuid footprint in index")
	}
}

// TestBuildIndexFallsBackToTstamp covers the real KiCad 7 format (verified
// against backend/testdata/boards/medium.kicad_pcb): no (uuid ...) node at
// all, identity is (tstamp ...) instead.
func TestBuildIndexFallsBackToTstamp(t *testing.T) {
	doc, err := ParseAsPCB(context.Background(), `(kicad_pcb
  (footprint "R_0402" (tstamp 00000000-0000-0000-0000-00005fb219fb) (at 1 2))
)`)
	if err != nil {
		t.Fatal(err)
	}
	idx := BuildIndex(doc.Root())
	if idx["00000000-0000-0000-0000-00005fb219fb"].IsNil() {
		t.Error("missing tstamp-identified footprint in index")
	}
}

func TestSetPositionAndRestore(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1" (at 10 20 90)))`)

	prevX, prevY, err := SetPosition(fp, 15.5, 25.25)
	if err != nil {
		t.Fatal(err)
	}
	if prevX != "10" || prevY != "20" {
		t.Errorf("prevX,prevY = %q,%q, want 10,20", prevX, prevY)
	}
	x, y, angle, err := AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if x != 15.5 || y != 25.25 || angle != 90 {
		t.Errorf("AtPosition = %v,%v,%v, want 15.5,25.25,90", x, y, angle)
	}

	if err := RestorePosition(fp, prevX, prevY); err != nil {
		t.Fatal(err)
	}
	x, y, _, err = AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if x != 10 || y != 20 {
		t.Errorf("after restore: x,y = %v,%v, want 10,20", x, y)
	}
}

func TestSetAngleAppendsWhenElided(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1" (at 10 20)))`)

	_, hadAngle, err := SetAngle(fp, 180)
	if err != nil {
		t.Fatal(err)
	}
	if hadAngle {
		t.Error("hadAngle = true, want false (angle was elided)")
	}
	_, _, angle, err := AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if angle != 180 {
		t.Errorf("angle = %v, want 180", angle)
	}
}

func TestSetAngleZeroStaysElided(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1" (at 10 20)))`)

	_, hadAngle, err := SetAngle(fp, 0)
	if err != nil {
		t.Fatal(err)
	}
	if hadAngle {
		t.Error("hadAngle = true, want false")
	}
	at := fp.Child("at")
	if at.NumChildren() != 3 { // head + x + y, no angle appended
		t.Errorf("at.NumChildren() = %d, want 3 (angle should stay elided)", at.NumChildren())
	}
}

func TestSetAngleThenRestoreRemovesAppended(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1" (at 10 20)))`)

	prevRaw, hadAngle, err := SetAngle(fp, 45)
	if err != nil {
		t.Fatal(err)
	}
	if err := RestoreAngle(fp, prevRaw, hadAngle); err != nil {
		t.Fatal(err)
	}
	at := fp.Child("at")
	if at.NumChildren() != 3 {
		t.Errorf("at.NumChildren() = %d, want 3 after restore", at.NumChildren())
	}
	_, _, angle, err := AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if angle != 0 {
		t.Errorf("angle = %v, want 0 after restore", angle)
	}
}

// TestSetAngleExistingThenSetZero pins SetAngle's OQ-1 case (see mutate.go):
// rotating a footprint that already carries an explicit angle back to 0
// keeps the 3rd (at ...) argument as a literal "0" rather than truncating
// to a 2-argument (at x y). This locks in the current, unverified-against-
// real-KiCad behavior so a future change to it is deliberate, not
// accidental -- it is NOT an assertion that this is the correct behavior.
func TestSetAngleExistingThenSetZero(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1" (at 10 20 90)))`)

	prevRaw, hadAngle, err := SetAngle(fp, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !hadAngle || prevRaw != "90" {
		t.Errorf("hadAngle=%v prevRaw=%q, want true,90", hadAngle, prevRaw)
	}
	at := fp.Child("at")
	if at.NumChildren() != 4 { // head + x + y + angle: NOT truncated to 3
		t.Errorf("at.NumChildren() = %d, want 4 (3rd argument kept as literal \"0\")", at.NumChildren())
	}
	if got := at.ChildAt(3).Raw(); got != "0" {
		t.Errorf("angle atom raw = %q, want %q", got, "0")
	}
}

func TestSetAngleExistingThenRestore(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1" (at 10 20 90)))`)

	prevRaw, hadAngle, err := SetAngle(fp, 270)
	if err != nil {
		t.Fatal(err)
	}
	if !hadAngle || prevRaw != "90" {
		t.Errorf("hadAngle=%v prevRaw=%q, want true,90", hadAngle, prevRaw)
	}
	if err := RestoreAngle(fp, prevRaw, hadAngle); err != nil {
		t.Fatal(err)
	}
	_, _, angle, err := AtPosition(fp)
	if err != nil {
		t.Fatal(err)
	}
	if angle != 90 {
		t.Errorf("angle = %v, want 90 after restore", angle)
	}
}

func TestFormatNumberTrimsTrailingZeros(t *testing.T) {
	cases := map[float64]string{
		10:        "10",
		10.5:      "10.5",
		0:         "0",
		1.23456:   "1.23456",
		1.2345678: "1.234568", // rounded to 6 decimals
		-20.1:     "-20.1",
	}
	for in, want := range cases {
		if got := formatNumber(in); got != want {
			t.Errorf("formatNumber(%v) = %q, want %q", in, got, want)
		}
	}
	if got := formatNumber(math.Copysign(0, -1)); got != "0" {
		t.Errorf("formatNumber(-0.0) = %q, want %q", got, "0")
	}
}

// TestSetPositionOnlyMutatesTargetedAtoms is a sanity check standing in for
// T-2's "diff touches only the mutated (at ...) lines" requirement: the
// surrounding Leading/Trailing formatting of the (at ...) node itself must
// be untouched by SetPosition, since it only rewrites the x/y atoms' Raw.
func TestSetPositionOnlyMutatesTargetedAtoms(t *testing.T) {
	fp := parseFootprint(t, `(kicad_pcb (footprint "R1"
    (at 10 20 90)
  ))`)
	at := fp.Child("at")
	wantLeading, wantTrailing := at.Leading(), at.Trailing()

	if _, _, err := SetPosition(fp, 99, 88); err != nil {
		t.Fatal(err)
	}
	if at.Leading() != wantLeading || at.Trailing() != wantTrailing {
		t.Errorf("SetPosition mutated (at ...) node's own formatting: leading %q->%q trailing %q->%q",
			wantLeading, at.Leading(), wantTrailing, at.Trailing())
	}
}
