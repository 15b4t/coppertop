package zonefill

import (
	"math"
	"testing"
)

// TestThermalReliefHolesFragmentCount checks the core, corpus-verified fact
// this function exists to reproduce: a thermally-relieved pad's exclusion
// is not one ring with holes, it is N separate disjoint fragments (one per
// gap between spokes) -- see the real 47-fragment GND pour cited in the
// function's own doc comment and in fill_corpus_test.go -- plus the pad's
// own always-excluded footprint disc, so spokeCount+1 rings in total.
// Dimensions here are a plausible THT pad/via (1.5mm outer diameter) with
// a modest gap and spoke width, not pulled from the corpus -- see
// ThermalReliefHoles' own doc comment for why no real file exercises this
// exact shape end to end.
func TestThermalReliefHolesFragmentCount(t *testing.T) {
	holes, err := ThermalReliefHoles(Point{0, 0}, 0.75, 0.25, 0.3, 4, 45, 32)
	if err != nil {
		t.Fatalf("ThermalReliefHoles: %v", err)
	}
	if len(holes) != 5 {
		t.Fatalf("got %d holes, want 5 (the pad disc + one per spoke gap)", len(holes))
	}
	for i, h := range holes {
		if h.AbsArea() <= 0 {
			t.Errorf("hole %d has non-positive area", i)
		}
	}
}

// TestThermalReliefHolesAreaAccounting verifies the area identity that
// actually defines correctness here: total excluded area = the pad disc
// (pi*padRadius^2) plus spokeCount annulus sectors of radii
// [padRadius, padRadius+gap] and angular width
// (2*pi/spokeCount - 2*halfAngle) each — an exact closed-form target, up
// to the polygon's own arc-tessellation error (the same finite-segment-
// vs-true-arc gap TestExpandMatchesMinkowskiSumArea already quantifies for
// Expand).
func TestThermalReliefHolesAreaAccounting(t *testing.T) {
	padRadius, gap, spokeWidth := 0.75, 0.25, 0.3
	spokeCount := 4
	outerRadius := padRadius + gap
	arcSegments := 128

	holes, err := ThermalReliefHoles(Point{1, 2}, padRadius, gap, spokeWidth, spokeCount, 45, arcSegments)
	if err != nil {
		t.Fatalf("ThermalReliefHoles: %v", err)
	}
	if len(holes) != spokeCount+1 {
		t.Fatalf("got %d holes, want %d", len(holes), spokeCount+1)
	}

	totalHoleArea := 0.0
	for _, h := range holes {
		totalHoleArea += h.AbsArea()
	}

	halfAngle := math.Asin((spokeWidth / 2) / padRadius)
	sectorAngle := 2*math.Pi/float64(spokeCount) - 2*halfAngle
	annulusSectorArea := 0.5 * (outerRadius*outerRadius - padRadius*padRadius) * sectorAngle
	wantArea := math.Pi*padRadius*padRadius + float64(spokeCount)*annulusSectorArea

	tol := wantArea * 0.01 // arc tessellation error, same order as the Expand test's
	if math.Abs(totalHoleArea-wantArea) > tol {
		t.Fatalf("total hole area = %v, want %v (exact sector-area identity), diff %v exceeds tol %v",
			totalHoleArea, wantArea, totalHoleArea-wantArea, tol)
	}
}

func TestThermalReliefHolesRejectSpokesThatDontFit(t *testing.T) {
	// A spoke width comparable to the pad diameter can't leave room for 4
	// non-overlapping spokes.
	_, err := ThermalReliefHoles(Point{}, 0.2, 0.2, 1.5, 4, 45, 16)
	if err == nil {
		t.Fatal("expected an error for spokes that don't fit, got nil")
	}
}

func TestThermalReliefHolesRejectsBadInputs(t *testing.T) {
	if _, err := ThermalReliefHoles(Point{}, 0.2, 0.2, 0.1, 0, 45, 16); err == nil {
		t.Fatal("expected error for spokeCount < 1")
	}
	if _, err := ThermalReliefHoles(Point{}, 0, 0.2, 0.1, 4, 45, 16); err == nil {
		t.Fatal("expected error for padRadius <= 0")
	}
	if _, err := ThermalReliefHoles(Point{}, 0.2, 0, 0.1, 4, 45, 16); err == nil {
		t.Fatal("expected error for gap <= 0")
	}
}

// TestThermalReliefHolesWedgesDontOverlap checks that consecutive wedges
// don't intersect each other -- i.e. the spoke gaps really are disjoint,
// matching the real disjoint-fragment character of a KiCad thermal pour.
// The pad disc (holes[0]) legitimately touches every wedge flush along
// their shared inner arc, so only wedge-vs-wedge pairs (holes[1:]) are
// checked here.
func TestThermalReliefHolesWedgesDontOverlap(t *testing.T) {
	holes, err := ThermalReliefHoles(Point{5, 5}, 0.75, 0.25, 0.25, 6, 0, 32)
	if err != nil {
		t.Fatalf("ThermalReliefHoles: %v", err)
	}
	if len(holes) != 7 {
		t.Fatalf("got %d holes, want 7 (pad disc + 6 wedges)", len(holes))
	}
	wedges := holes[1:]
	for i := range wedges {
		for j := range wedges {
			if i == j {
				continue
			}
			if wedges[i].IntersectsRing(wedges[j]) {
				t.Errorf("wedge %d intersects wedge %d, expected disjoint spoke gaps", i, j)
			}
		}
	}
}
