package store

import "reflect"

// ShouldPromote decides whether a save should become a retained checkpoint
// (ISS-03, see docs/architecture/storage-and-revisions.md's "Retained
// checkpoints, promotion, thinning, pruning"). Promotion fires when any
// of:
//
//   - hasRetainedFloor is false: this project has no retained checkpoint at
//     all yet, so this save -- whatever its size -- becomes the bootstrap
//     floor. Without this, a project could go its entire life never crossing
//     the byte threshold and pruning would never have anything to prune
//     against (the pruning guardrail: "never prune without at least one
//     retained checkpoint").
//   - accumulatedBytes (session_commands params_json bytes logged since the
//     last retained checkpoint, CommandLog.SumParamsBytesSince) has reached
//     threshold (CHECKPOINT_PROMOTION_BYTES).
//   - the current build's versioned-engine set (currentEngineVersions,
//     e.g. {"zonefill": zonefill.FillAlgorithmVersion}) differs from the one
//     that produced the last retained checkpoint's content -- the
//     correctness trigger (see docs/architecture/storage-and-revisions.md's
//     "Replay purity (why this all has to be argued, not assumed)"): a
//     replay crossing this boundary from an
//     older base would silently reproduce different output than what the
//     user's board actually contained, so a fresh checkpoint must exist
//     right at the boundary.
//
// prevEngineVersions is nil-safe: pass nil (or an empty map) when
// hasRetainedFloor is false, since there is no prior checkpoint to compare
// against -- reflect.DeepEqual(nil, currentEngineVersions) is false whenever
// currentEngineVersions is non-empty, which is harmless here because
// !hasRetainedFloor already forces promotion on its own in that case.
func ShouldPromote(accumulatedBytes, threshold int64, hasRetainedFloor bool, prevEngineVersions, currentEngineVersions map[string]string) bool {
	if !hasRetainedFloor {
		return true
	}
	if accumulatedBytes >= threshold {
		return true
	}
	if !reflect.DeepEqual(prevEngineVersions, currentEngineVersions) {
		return true
	}
	return false
}

// RetainedCheckpointsToKeep implements the logarithmic thinning pass
// (ISS-03, see docs/architecture/storage-and-revisions.md's "Retained
// checkpoints, promotion, thinning, pruning"): given the revision numbers
// currently marked retained (existingRetainedNs, NOT including the brand-new
// head -- the caller adds headN to the candidate pool itself) and a
// retention depth (the number of "saves back from head" target distances to
// keep, R in the proposal's own R≈10 example), returns the set of revision
// numbers that should remain retained after this promotion.
//
// Rules, in order:
//
//  1. headN is always kept -- the caller is about to promote it.
//  2. For each target distance in {1, 2, 4, 8, ..., 2^(depth-1)} "saves back
//     from head" (headN - n), pick from the full candidate pool
//     (existingRetainedNs ∪ {headN}) whichever n minimizes
//     |(headN - n) - target|, and keep it. Ties and repeated winners dedup
//     naturally since the result is a set.
//  3. Fallback floor: if step 2 didn't happen to retain ANY member of
//     existingRetainedNs (every target's best match resolved to headN
//     itself -- which only happens when every existing retained checkpoint
//     is farther back than roughly 2^depth saves, a pathological/rare case
//     that would otherwise leave pruning with no floor at all), force-keep
//     the single oldest of existingRetainedNs. This is a fallback
//     guaranteeing *a* floor always exists (the same pruning guardrail:
//     "never prune without at least one retained checkpoint") -- it is
//     deliberately NOT
//     an unconditional, permanent pin on whatever checkpoint happened to be
//     oldest at some point in the past. An earlier version of this function
//     did pin the global-minimum n forever, which meant the prune floor
//     could never advance past a project's very first checkpoint -- exactly
//     the unbounded-log-growth problem ISS-03 exists to fix, not a harmless
//     simplification of it. Under this corrected rule, in the normal/
//     steady-state case rule 2 alone already keeps whichever existing
//     checkpoint best matches the largest target (2^(depth-1)); as headN
//     keeps growing across many more promotions, a newer checkpoint
//     eventually becomes the better match for that slot than an ancient
//     one, and the ancient one falls out of the keep set on its own --
//     which is what lets the effective floor genuinely advance over a
//     project's lifetime (TestRetainedFloorAdvancesOverManyPromotions).
//  4. Everything else in existingRetainedNs not selected by 1-3 is excluded
//     from the returned set -- the caller un-retains those.
//
// This is pure and deterministic: given the same inputs it always returns
// the same set, and running it again on its own output (as the new,
// unchanged "existingRetainedNs" for the same headN) changes nothing further
// -- idempotent, since every kept n was already the closest match for some
// target distance (including n itself, distance 0, which is closer to every
// target than any other already-excluded candidate could be) and no new
// candidates appear, and the fallback-floor check is likewise stable on a
// repeated call with the same (now-kept) inputs.
func RetainedCheckpointsToKeep(existingRetainedNs []int, headN, depth int) map[int]bool {
	keep := map[int]bool{headN: true}
	if len(existingRetainedNs) == 0 {
		return keep
	}

	// Rule 2: candidate pool is every existing retained checkpoint plus the
	// new head itself (headN may itself be the closest match for some target
	// distance, trivially target=0).
	candidates := make([]int, 0, len(existingRetainedNs)+1)
	candidates = append(candidates, existingRetainedNs...)
	candidates = append(candidates, headN)

	for target := 1; target < (1 << depth); target *= 2 {
		best := candidates[0]
		bestDist := abs(headN - best - target)
		for _, n := range candidates[1:] {
			d := abs(headN - n - target)
			if d < bestDist {
				best, bestDist = n, d
			}
		}
		keep[best] = true
	}

	// Rule 3: fallback floor, only if rule 2 kept none of the existing
	// retained checkpoints at all.
	hasFloor := false
	for _, n := range existingRetainedNs {
		if keep[n] {
			hasFloor = true
			break
		}
	}
	if !hasFloor {
		oldest := existingRetainedNs[0]
		for _, n := range existingRetainedNs {
			if n < oldest {
				oldest = n
			}
		}
		keep[oldest] = true
	}

	return keep
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
