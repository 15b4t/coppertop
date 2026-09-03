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

// TestRetainedCheckpointsToKeepDropsAncientCheckpointWhenCloserOnesExist is
// the corrected semantics' key behavior change from an earlier, incorrect
// version of this function: "pin the oldest" is a FALLBACK guaranteeing a
// floor exists, not a permanent pin on whatever was oldest at some point in
// the past. Here revision 1 is far enough behind head (1000) that it is not
// the best match for ANY power-of-two target slot once closer existing
// checkpoints (500, 998, 999) are available -- so it correctly falls OUT of
// the keep set. This is exactly the mechanism that lets the effective prune
// floor advance over a project's lifetime instead of staying pinned at
// revision 1 forever (see TestRetainedFloorAdvancesOverManyPromotions for
// the same mechanism demonstrated over a long promotion sequence).
func TestRetainedCheckpointsToKeepDropsAncientCheckpointWhenCloserOnesExist(t *testing.T) {
	existing := []int{1, 500, 998, 999}
	keep := RetainedCheckpointsToKeep(existing, 1000, 10)
	want := map[int]bool{500: true, 998: true, 999: true, 1000: true}
	if !reflect.DeepEqual(keep, want) {
		t.Errorf("keep = %v, want %v (revision 1 should have been dropped -- 500/998/999 are all closer matches for every target slot)", keep, want)
	}
	if keep[1] {
		t.Error("revision 1 (ancient, far outside any target slot's reach) is still kept -- the fallback floor rule should only fire when NO existing checkpoint is kept at all, not unconditionally")
	}
}

// TestRetainedCheckpointsToKeepFallbackFloorWhenNothingElseMatches is the
// other half of the corrected rule 3: when EVERY existing retained
// checkpoint is unreachably far from head (farther than any power-of-two
// target can match, so rule 2 alone would keep nothing from
// existingRetainedNs at all), the single oldest one must still be force-kept
// so pruning never loses its only floor entirely (guardrail 1, §3.4).
func TestRetainedCheckpointsToKeepFallbackFloorWhenNothingElseMatches(t *testing.T) {
	existing := []int{1}
	head := 1_000_000
	depth := 3 // targets {1,2,4} -- revision 1 is nowhere near any of them
	keep := RetainedCheckpointsToKeep(existing, head, depth)
	want := map[int]bool{1: true, head: true}
	if !reflect.DeepEqual(keep, want) {
		t.Errorf("keep = %v, want %v -- with no existing checkpoint close enough to match any target, the fallback must force-keep the oldest one", keep, want)
	}
}

func TestRetainedCheckpointsToKeepPicksNearestPowerOfTwoDistance(t *testing.T) {
	// Candidates evenly spaced 1..999 by 1 -- every target distance has an
	// exact match, so the result should be exactly {head} ∪ {head-target for
	// each target}. Revision 1 is NOT expected here: with depth=10 the
	// largest target only reaches 512 back from head, so exact matches like
	// 488 (=1000-512) satisfy the fallback-floor check (they're already
	// members of existingRetainedNs) and revision 1 is correctly never
	// force-kept.
	existing := make([]int, 0, 999)
	for n := 1; n <= 999; n++ {
		existing = append(existing, n)
	}
	head := 1000
	depth := 10
	keep := RetainedCheckpointsToKeep(existing, head, depth)

	want := map[int]bool{head: true}
	for target := 1; target < (1 << depth); target *= 2 {
		want[head-target] = true
	}
	if !reflect.DeepEqual(keep, want) {
		t.Errorf("keep = %v, want %v", keep, want)
	}
	if keep[1] {
		t.Error("revision 1 unexpectedly kept -- it's far outside every target's reach and other existing checkpoints already satisfy the fallback-floor check")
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

	// The count staying bounded is necessary but not sufficient: it would
	// also be true of a (wrong) design that pins the SAME oldest checkpoint
	// forever and just caps how many OTHER checkpoints accumulate around it.
	// TestRetainedFloorAdvancesOverManyPromotions below is the test that
	// actually distinguishes those two cases.
	if retained[0] == 1 {
		t.Error("the minimum retained revision is still 1 after 1000 promotions -- the floor should have advanced past the bootstrap checkpoint by now (see TestRetainedFloorAdvancesOverManyPromotions)")
	}
}

// TestRetainedFloorAdvancesOverManyPromotions is the property the earlier,
// incorrect version of RetainedCheckpointsToKeep did NOT have: pinning "the
// oldest retained checkpoint" is a fallback that guarantees *a* floor
// exists, not a permanent pin on the SAME checkpoint (revision 1) forever.
// This drives several thousand sequential promotions -- far more than any
// single power-of-two target's reach (2^(depth-1) = 512 for depth=10) --
// and confirms the minimum retained revision number (the effective prune
// floor CommandLog.PruneBelow would use) genuinely increases over the
// course of the simulation, proving old history actually becomes prunable
// over a project's lifetime instead of session_commands growing unbounded
// forever behind a permanently-pinned revision 1.
func TestRetainedFloorAdvancesOverManyPromotions(t *testing.T) {
	depth := 10
	var retained []int
	minAt := map[int]int{} // headN checkpoint -> min(retained) at that point, for the log/assertions below

	const totalPromotions = 5000
	checkpoints := []int{50, 500, 1000, 2000, 5000}
	nextCheckpoint := 0

	for headN := 1; headN <= totalPromotions; headN++ {
		keep := RetainedCheckpointsToKeep(retained, headN, depth)
		retained = retained[:0]
		for n := range keep {
			retained = append(retained, n)
		}
		sort.Ints(retained)

		if nextCheckpoint < len(checkpoints) && headN == checkpoints[nextCheckpoint] {
			minAt[headN] = retained[0]
			nextCheckpoint++
		}
	}

	for _, cp := range checkpoints {
		t.Logf("min(retained) at headN=%d: %d", cp, minAt[cp])
	}

	if minAt[50] != 1 {
		t.Errorf("min(retained) at headN=50 = %d, want 1 -- this early, revision 1 (the bootstrap checkpoint) should still be the floor", minAt[50])
	}
	if minAt[totalPromotions] == 1 {
		t.Errorf("min(retained) at headN=%d is still 1 -- the floor never advanced past the bootstrap checkpoint over %d promotions, which is exactly the bug being fixed", totalPromotions, totalPromotions)
	}
	if minAt[totalPromotions] <= minAt[50] {
		t.Errorf("min(retained) did not increase from headN=50 (%d) to headN=%d (%d) -- the floor should have advanced", minAt[50], totalPromotions, minAt[totalPromotions])
	}

	// Sanity: the floor should also keep advancing further out, not jump
	// once and then stall (a weaker, but still real, form of "still
	// unbounded" if the second-ever floor were itself then pinned forever).
	if minAt[2000] >= minAt[5000] {
		t.Errorf("min(retained) at headN=2000 (%d) is not smaller than at headN=5000 (%d) -- the floor should keep advancing across widely-separated checkpoints, not stall after its first advance", minAt[2000], minAt[5000])
	}
}
