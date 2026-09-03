package store

import (
	"reflect"
	"sort"
	"testing"
)

func TestShouldPromoteBootstrapNoFloor(t *testing.T) {
	if !ShouldPromote(0, 3<<20, false, nil, map[string]string{"zonefill": "v1"}) {
		t.Error("ShouldPromote = false, want true when there is no retained floor yet (bootstrap)")
	}
}

func TestShouldPromoteBelowThresholdNoChange(t *testing.T) {
	versions := map[string]string{"zonefill": "v1"}
	if ShouldPromote(100, 3<<20, true, versions, versions) {
		t.Error("ShouldPromote = true, want false: below threshold, floor exists, engine versions unchanged")
	}
}

func TestShouldPromoteAtOrAboveThreshold(t *testing.T) {
	versions := map[string]string{"zonefill": "v1"}
	threshold := int64(3 << 20)
	if !ShouldPromote(threshold, threshold, true, versions, versions) {
		t.Error("ShouldPromote = false, want true when accumulatedBytes == threshold")
	}
	if !ShouldPromote(threshold+1, threshold, true, versions, versions) {
		t.Error("ShouldPromote = false, want true when accumulatedBytes > threshold")
	}
}

func TestShouldPromoteOnEngineVersionChange(t *testing.T) {
	prev := map[string]string{"zonefill": "v1"}
	cur := map[string]string{"zonefill": "v2"}
	if !ShouldPromote(0, 3<<20, true, prev, cur) {
		t.Error("ShouldPromote = false, want true when engine_versions differ, even under the byte threshold")
	}
}

func TestShouldPromoteEngineVersionMapAdditionCounts(t *testing.T) {
	prev := map[string]string{"zonefill": "v1"}
	cur := map[string]string{"zonefill": "v1", "router": "v1"}
	if !ShouldPromote(0, 3<<20, true, prev, cur) {
		t.Error("ShouldPromote = false, want true when a new engine key appears")
	}
}

func TestRetainedCheckpointsToKeepHeadAlwaysKept(t *testing.T) {
	keep := RetainedCheckpointsToKeep(nil, 42, 10)
	if !keep[42] {
		t.Error("head (42) not kept with an empty existing set")
	}
	if len(keep) != 1 {
		t.Errorf("keep = %v, want exactly {42} for an empty existing set", keep)
	}
}

func TestRetainedCheckpointsToKeepOldestAlwaysKept(t *testing.T) {
	existing := []int{1, 500, 998, 999}
	keep := RetainedCheckpointsToKeep(existing, 1000, 10)
	if !keep[1] {
		t.Errorf("oldest (1) not kept: keep = %v", keep)
	}
	if !keep[1000] {
		t.Errorf("head (1000) not kept: keep = %v", keep)
	}
}

func TestRetainedCheckpointsToKeepPicksNearestPowerOfTwoDistance(t *testing.T) {
	// Candidates evenly spaced 1..1000 by 1 -- every target distance has an
	// exact match, so the result should be exactly {head} ∪ {head-target for
	// each target} ∪ {oldest}.
	existing := make([]int, 0, 999)
	for n := 1; n <= 999; n++ {
		existing = append(existing, n)
	}
	head := 1000
	depth := 10
	keep := RetainedCheckpointsToKeep(existing, head, depth)

	want := map[int]bool{head: true, 1: true} // head + oldest
	for target := 1; target < (1 << depth); target *= 2 {
		want[head-target] = true
	}
	if !reflect.DeepEqual(keep, want) {
		t.Errorf("keep = %v, want %v", keep, want)
	}
}

func TestRetainedCheckpointsToKeepIsIdempotent(t *testing.T) {
	existing := []int{1, 3, 7, 15, 31, 63, 127, 255, 511}
	head := 1000
	depth := 10

	first := RetainedCheckpointsToKeep(existing, head, depth)
	var firstList []int
	for n := range first {
		if n != head {
			firstList = append(firstList, n)
		}
	}
	sort.Ints(firstList)

	second := RetainedCheckpointsToKeep(firstList, head, depth)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("second run = %v, want identical to first run %v", second, first)
	}
}

// TestRetentionStaysBoundedOverManyPromotions is the proposal's own claim
// (storage_design_proposal.md §3.3: "A project with a thousand saves retains
// about ten") -- simulate 1000 sequential promotions, thinning after each
// one exactly as handleSave's step 8 does, and confirm the retained set
// never grows past a small bound instead of growing linearly with the
// number of promotions.
func TestRetentionStaysBoundedOverManyPromotions(t *testing.T) {
	depth := 10
	var retained []int
	maxSeen := 0

	for headN := 1; headN <= 1000; headN++ {
		keep := RetainedCheckpointsToKeep(retained, headN, depth)
		retained = retained[:0]
		for n := range keep {
			retained = append(retained, n)
		}
		sort.Ints(retained)
		if len(retained) > maxSeen {
			maxSeen = len(retained)
		}
	}

	// Expect roughly depth (+ head, + oldest, which can coincide with a
	// target pick) -- generously bound at depth+2 per RetainedCheckpointsToKeep's
	// own doc comment, and require it does NOT grow anywhere close to
	// linearly with the 1000 promotions simulated.
	if maxSeen > depth+2 {
		t.Errorf("retained set grew to %d checkpoints (bound depth+2=%d) after 1000 promotions -- thinning is not keeping it bounded", maxSeen, depth+2)
	}
	if len(retained) < 2 {
		t.Errorf("final retained count = %d, want at least a few (head + oldest + some targets)", len(retained))
	}
	t.Logf("final retained set after 1000 promotions: %v (count=%d, max seen=%d)", retained, len(retained), maxSeen)
}
