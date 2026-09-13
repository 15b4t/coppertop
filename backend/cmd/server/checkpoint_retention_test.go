package main

// ISS-03 retained-checkpoint tests (see
// docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning"):
// promotion, thinning, pruning, and the reconstructRevision base-switch, all
// against a real Postgres and real object store -- no mocks, matching this
// project's own established testing culture (CLAUDE.md "Definition of
// done"). Skipped, like every other test in this package, unless
// DATABASE_URL is set.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

func TestPromotionFiresOnByteThreshold(t *testing.T) {
	// A tiny byte threshold so a single real MOVE_COMPONENT's params_json
	// (well under 100 bytes) still crosses it once there's a retained floor
	// to measure "accumulated bytes since" against.
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 10, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID

	conn := dialAndDrainBoardLoad(t, srv, token, upload)
	moveAndAwaitAck(t, conn, 1, 0, 1, 1)
	n1 := doSaveHTTP(t, srv, token, upload)

	rs := store.NewRevisionStore(pool)
	rev1, found, err := rs.Get(context.Background(), upload, n1)
	if err != nil || !found {
		t.Fatalf("Get revision %d: found=%v err=%v", n1, found, err)
	}
	if !rev1.Retained {
		t.Fatalf("revision %d Retained = false, want true (bootstrap: a project's first checkpoint is always retained)", n1)
	}

	// A second move logs a new session_commands row after the floor
	// (revision 1's own CommandID) -- its params_json bytes alone should
	// exceed the 10-byte threshold.
	moveAndAwaitAck(t, conn, 2, 1, 2, 2)
	n2 := doSaveHTTP(t, srv, token, upload)

	rev2, found, err := rs.Get(context.Background(), upload, n2)
	if err != nil || !found {
		t.Fatalf("Get revision %d: found=%v err=%v", n2, found, err)
	}
	if !rev2.Retained {
		t.Errorf("revision %d Retained = false, want true -- accumulated command bytes since the floor should have crossed the 10-byte threshold", n2)
	}
}

func TestPromotionFiresOnEngineVersionChange(t *testing.T) {
	// A huge byte threshold that a single small save can never cross, so the
	// only thing that can force promotion here is the engine-version-change
	// trigger (see docs/architecture/storage-and-revisions.md's "Replay
	// purity").
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1 << 30, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID

	// Seed a synthetic retained checkpoint (revision 1) whose engine_versions
	// records an OLD zonefill version that will never match
	// currentEngineVersions()'s real, current one -- this is the
	// lower-level injection the task spec calls for (there is no public
	// seam to fake zonefill.FillAlgorithmVersion itself from cmd/server, so
	// this simulates "a checkpoint produced under an older engine version"
	// directly at the store layer, exactly the shape a real one would have).
	rs := store.NewRevisionStore(pool)
	if err := rs.Insert(context.Background(), upload, 1, "blobs/synthetic-old-checkpoint", 0, 10, "synthetic-old-checkpoint-hash",
		true, 0, map[string]string{"zonefill": "an-old-version-that-will-never-match-current"}); err != nil {
		t.Fatalf("seeding synthetic revision 1: %v", err)
	}

	// A plain save with no WS mutation at all: NextRevisionNumber sees
	// revision 1 already exists and assigns 2.
	n := doSaveHTTP(t, srv, token, upload)
	if n != 2 {
		t.Fatalf("save produced revision %d, want 2 (revision 1 was seeded synthetically)", n)
	}

	rev2, found, err := rs.Get(context.Background(), upload, n)
	if err != nil || !found {
		t.Fatalf("Get revision %d: found=%v err=%v", n, found, err)
	}
	if !rev2.Retained {
		t.Error("revision 2 Retained = false, want true -- engine_versions differs from the seeded checkpoint's, which must force promotion even with zero accumulated bytes and a huge byte threshold")
	}
}

func TestNoPromotionBelowThresholdDemotesPreviousNormally(t *testing.T) {
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1 << 30, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	moveAndAwaitAck(t, conn, 1, 0, 1, 1)
	n1 := doSaveHTTP(t, srv, token, upload) // bootstrap: always retained

	moveAndAwaitAck(t, conn, 2, 1, 2, 2)
	n2 := doSaveHTTP(t, srv, token, upload) // small: should NOT promote

	moveAndAwaitAck(t, conn, 3, 2, 3, 3)
	n3 := doSaveHTTP(t, srv, token, upload) // small: should NOT promote; supersedes n2

	rs := store.NewRevisionStore(pool)
	rev1, _, _ := rs.Get(context.Background(), upload, n1)
	rev2, _, _ := rs.Get(context.Background(), upload, n2)
	rev3, _, _ := rs.Get(context.Background(), upload, n3)

	if rev2.Retained {
		t.Errorf("revision %d Retained = true, want false -- well under the 1GiB threshold with no engine change", n2)
	}
	if rev3.Retained {
		t.Errorf("revision %d Retained = true, want false", n3)
	}
	if rev1.URI == "" {
		t.Errorf("revision %d (bootstrap) URI is empty, want non-empty -- must never be demoted", n1)
	}
	if rev2.URI != "" {
		t.Errorf("revision %d URI = %q, want empty -- it should have been demoted by revision %d's save (it was never retained)", n2, rev2.URI, n3)
	}
	if rev3.URI == "" {
		t.Errorf("revision %d (current) URI is empty, want non-empty", n3)
	}

	checkpoint, found, err := rs.CurrentCheckpoint(context.Background(), upload)
	if err != nil || !found || checkpoint.N != n3 {
		t.Fatalf("CurrentCheckpoint = %+v,%v, want revision %d", checkpoint, found, n3)
	}
}

func TestRetainedCheckpointQuotaChargeSurvivesSupersession(t *testing.T) {
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1 << 30, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	accountID := accountIDForToken(t, pool, token)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	quota := store.NewQuotaStore(pool)
	rs := store.NewRevisionStore(pool)

	moveAndAwaitAck(t, conn, 1, 0, 1, 1)
	n1 := doSaveHTTP(t, srv, token, upload)
	rev1, _, _ := rs.Get(context.Background(), upload, n1)
	if !rev1.Retained {
		t.Fatalf("revision %d not retained (bootstrap expected)", n1)
	}
	usageAfter1, err := quota.GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	if usageAfter1.StorageBytesUsed < int64(rev1.Bytes) {
		t.Fatalf("usage after save 1 = %d, want at least revision 1's own %d bytes", usageAfter1.StorageBytesUsed, rev1.Bytes)
	}

	// Two more small (non-promoting) saves -- neither should ever touch
	// revision 1's charge, even though the SECOND one demotes revision 2
	// (which was never retained).
	for i, seq := range []int{2, 3} {
		moveAndAwaitAck(t, conn, seq, seq-1, float64(seq), float64(seq))
		doSaveHTTP(t, srv, token, upload)
		usage, err := quota.GetUsage(context.Background(), accountID)
		if err != nil {
			t.Fatalf("GetUsage (after save %d): %v", i+2, err)
		}
		if usage.StorageBytesUsed < int64(rev1.Bytes) {
			t.Errorf("usage after save %d = %d, want at least revision 1's retained %d bytes -- its charge must survive every later save", i+2, usage.StorageBytesUsed, rev1.Bytes)
		}
	}

	rev1Again, found, err := rs.Get(context.Background(), upload, n1)
	if err != nil || !found {
		t.Fatalf("Get revision %d again: found=%v err=%v", n1, found, err)
	}
	if rev1Again.URI != rev1.URI {
		t.Errorf("revision %d URI changed from %q to %q -- a retained checkpoint's blob reference must never change once set", n1, rev1.URI, rev1Again.URI)
	}
}

// TestThinningDropsPredictedCheckpoints drives 8 real, always-promoting
// saves (PromotionBytes=1 so any real command's bytes cross it every time)
// under a shallow retention depth, tracking in lockstep what
// store.RetainedCheckpointsToKeep predicts the retained set should be after
// each promotion, then confirms the real DB state matches -- and that
// whatever got thinned out along the way is actually demoted (uri null,
// blob released, quota released).
func TestThinningDropsPredictedCheckpoints(t *testing.T) {
	const depth = 3
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1, RetentionDepth: depth})
	token := signupAndLogin(t, authSvc)
	accountID := accountIDForToken(t, pool, token)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	rs := store.NewRevisionStore(pool)
	quota := store.NewQuotaStore(pool)

	var predicted []int
	revisionNs := make([]int, 0, 8)
	for i := 1; i <= 8; i++ {
		moveAndAwaitAck(t, conn, i, i-1, float64(i), float64(i))
		n := doSaveHTTP(t, srv, token, upload)
		revisionNs = append(revisionNs, n)

		rev, found, err := rs.Get(context.Background(), upload, n)
		if err != nil || !found {
			t.Fatalf("Get revision %d: found=%v err=%v", n, found, err)
		}
		if !rev.Retained {
			t.Fatalf("revision %d Retained = false, want true (PromotionBytes=1 should promote every save)", n)
		}

		keep := store.RetainedCheckpointsToKeep(predicted, n, depth)
		predicted = predicted[:0]
		for kept := range keep {
			predicted = append(predicted, kept)
		}
		// Sort ascending before feeding back as next round's
		// existingRetainedNs -- matching what the real production code
		// actually passes (revisions.RetainedCheckpointNumbers is `ORDER BY
		// n ASC`, a deterministic SQL order). Without this, Go's randomized
		// map iteration order here would make tie-breaking inside
		// RetainedCheckpointsToKeep's "first encountered minimum" logic
		// nondeterministic ACROSS TEST RUNS, purely as an artifact of this
		// oracle simulation -- not a real bug in production, which never
		// sees unsorted input.
		sort.Ints(predicted)
	}

	predictedSet := map[int]bool{}
	for _, n := range predicted {
		predictedSet[n] = true
	}

	var actualRetained []int
	for _, n := range revisionNs {
		rev, found, err := rs.Get(context.Background(), upload, n)
		if err != nil || !found {
			t.Fatalf("Get revision %d: found=%v err=%v", n, found, err)
		}
		if rev.Retained != predictedSet[n] {
			t.Errorf("revision %d Retained = %v, want %v (per RetainedCheckpointsToKeep's prediction)", n, rev.Retained, predictedSet[n])
		}
		if predictedSet[n] {
			actualRetained = append(actualRetained, n)
			if rev.URI == "" {
				t.Errorf("revision %d is predicted-retained but has an empty URI", n)
			}
		} else {
			if rev.URI != "" {
				t.Errorf("revision %d is predicted-thinned but still has URI %q, want empty", n, rev.URI)
			}
		}
	}
	t.Logf("after 8 promoting saves with depth=%d: retained=%v (of %v)", depth, actualRetained, revisionNs)

	// Sanity: thinning must have actually dropped something -- otherwise
	// this test isn't exercising the thinning pass at all.
	if len(actualRetained) >= len(revisionNs) {
		t.Errorf("retained count = %d, total saves = %d -- thinning should have dropped at least one checkpoint by now", len(actualRetained), len(revisionNs))
	}

	// Quota bound: usage should reflect roughly (retained + current) blobs'
	// worth of revision bytes, not all 8 -- a loose upper bound proving
	// thinning actually released storage rather than merely flipping a flag
	// with no corresponding cleanup.
	usage, err := quota.GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatalf("GetUsage: %v", err)
	}
	var liveSum int64
	for _, n := range revisionNs {
		rev, _, _ := rs.Get(context.Background(), upload, n)
		if rev.URI != "" {
			liveSum += int64(rev.Bytes)
		}
	}
	// usage also includes the original upload's source bytes -- allow
	// generous headroom above liveSum rather than computing that exactly.
	if usage.StorageBytesUsed > liveSum*2+10_000 {
		t.Errorf("usage.StorageBytesUsed = %d, live checkpoint bytes sum = %d -- looks like a thinned checkpoint's storage was never actually released", usage.StorageBytesUsed, liveSum)
	}
}

func TestPruningNeverFiresWithoutRetainedFloor(t *testing.T) {
	srv, authSvc, pool, _ := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1 << 30, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	// Apply real commands but never call /save -- this project has zero
	// revisions, hence zero retained checkpoints, hence no floor at all.
	moveAndAwaitAck(t, conn, 1, 0, 1, 1)
	moveAndAwaitAck(t, conn, 2, 1, 2, 2)

	rs := store.NewRevisionStore(pool)
	_, hasFloor, err := rs.OldestRetainedCheckpoint(context.Background(), upload)
	if err != nil {
		t.Fatalf("OldestRetainedCheckpoint: %v", err)
	}
	if hasFloor {
		t.Fatal("OldestRetainedCheckpoint found a floor for a project that has never been saved")
	}

	cl := store.NewCommandLog(pool)
	logged, err := cl.Fetch(context.Background(), upload)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(logged) != 2 {
		t.Errorf("session_commands row count = %d, want 2 -- nothing should ever be pruned for a project with no retained floor", len(logged))
	}
}

// TestVerifyBeforeDeleteBlocksPruningOnCorruptFloor deliberately corrupts
// the oldest retained checkpoint's stored blob content (in this test's own
// scratch object store, not touching real infra) and confirms the guardrail
// (see docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning", guardrail 2) refuses to prune
// session_commands that save, observable as the row count staying exactly
// unchanged.
func TestVerifyBeforeDeleteBlocksPruningOnCorruptFloor(t *testing.T) {
	srv, authSvc, pool, objStore := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	moveAndAwaitAck(t, conn, 1, 0, 1, 1)
	n1 := doSaveHTTP(t, srv, token, upload) // bootstrap: retained, becomes the floor

	rs := store.NewRevisionStore(pool)
	rev1, found, err := rs.Get(context.Background(), upload, n1)
	if err != nil || !found {
		t.Fatalf("Get revision %d: found=%v err=%v", n1, found, err)
	}

	// Corrupt the floor's stored blob in place: valid bytes at that key
	// become something that will fail kicad.ParseAsPCB outright, which
	// verifyCheckpointSelfConsistent treats as "does not round-trip."
	if _, err := objStore.Put(context.Background(), rev1.URI, strings.NewReader("this is not a kicad_pcb file at all")); err != nil {
		t.Fatalf("corrupting floor blob: %v", err)
	}

	cl := store.NewCommandLog(pool)
	before, err := cl.Fetch(context.Background(), upload)
	if err != nil {
		t.Fatalf("Fetch (before): %v", err)
	}

	// Another promoting save (PromotionBytes=1): this reaches the
	// verify-before-delete step against the now-corrupt floor.
	moveAndAwaitAck(t, conn, 2, 1, 2, 2)
	n2 := doSaveHTTP(t, srv, token, upload)
	if n2 != 2 {
		t.Fatalf("save produced revision %d, want 2", n2)
	}

	after, err := cl.Fetch(context.Background(), upload)
	if err != nil {
		t.Fatalf("Fetch (after): %v", err)
	}
	// Exactly one new row (the second move) should have been added, and
	// nothing should have been deleted -- if pruning had incorrectly run
	// against the corrupt floor, this count would be lower than
	// len(before)+1.
	if len(after) != len(before)+1 {
		t.Errorf("session_commands row count after corrupt-floor save = %d, want %d (before=%d +1 new command, nothing pruned)", len(after), len(before)+1, len(before))
	}
}

// TestReconstructionAfterPruningUsesNearestCheckpoint is the single most
// important correctness test in this task: it proves reconstructRevision's
// base-switch (replay from the nearest retained checkpoint, not always from
// the original source) is what makes pruning session_commands safe, by
// concretely reproducing the failure mode the base-switch exists to
// prevent. Flow: two commands are applied and logged BEFORE the project is
// ever saved; the first save (bootstrap, always retained) immediately
// prunes the first of those two rows (its own recorded command_id is the
// second one, so anything strictly before that is safely below the new
// floor). A further command and two more small (non-promoting) saves follow,
// demoting the second-to-last revision -- which must still download
// correctly via reconstruction, using the checkpoint as its replay base.
// Finally, this test independently proves the OLD, pre-ISS-03 approach
// (fetch everything up to the target doc_version and replay from the
// original source) would now silently or loudly fail against the very same
// pruned log, by calling it directly and observing the doc_version mismatch
// reconstructRevision's own verification would have caught.
func TestReconstructionAfterPruningUsesNearestCheckpoint(t *testing.T) {
	srv, authSvc, pool, objStore := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1 << 30, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	// Two commands BEFORE the first save -- these become prunable the
	// moment the first checkpoint exists.
	moveAndAwaitAck(t, conn, 1, 0, 11, 11)
	moveAndAwaitAck(t, conn, 2, 1, 22, 22)

	rs := store.NewRevisionStore(pool)
	cl := store.NewCommandLog(pool)

	n1 := doSaveHTTP(t, srv, token, upload) // bootstrap: retained; floor = this save's own command_id (the 2nd move)
	rev1, found, err := rs.Get(context.Background(), upload, n1)
	if err != nil || !found {
		t.Fatalf("Get revision %d: found=%v err=%v", n1, found, err)
	}
	if !rev1.Retained {
		t.Fatalf("revision %d not retained (bootstrap expected)", n1)
	}

	// Confirm the pre-save junk (the first move) was actually pruned by
	// this very save.
	afterSave1, err := cl.Fetch(context.Background(), upload)
	if err != nil {
		t.Fatalf("Fetch after save 1: %v", err)
	}
	for _, lc := range afterSave1 {
		if lc.CommandID < rev1.CommandID {
			t.Errorf("found session_commands row with command_id %d < floor %d after save 1 -- it should have been pruned", lc.CommandID, rev1.CommandID)
		}
	}
	if len(afterSave1) != 1 {
		t.Fatalf("session_commands row count after save 1 = %d, want 1 (only the second move should survive)", len(afterSave1))
	}

	// A third move, then two more small (non-promoting) saves: the second
	// of these demotes the revision produced by the first.
	moveAndAwaitAck(t, conn, 3, 2, 33, 33)
	n2 := doSaveHTTP(t, srv, token, upload) // small: not retained

	moveAndAwaitAck(t, conn, 4, 3, 44, 44)
	n3 := doSaveHTTP(t, srv, token, upload) // small: not retained; supersedes n2

	rev2, found, err := rs.Get(context.Background(), upload, n2)
	if err != nil || !found {
		t.Fatalf("Get revision %d: found=%v err=%v", n2, found, err)
	}
	if rev2.URI != "" {
		t.Fatalf("revision %d URI = %q, want empty -- it should have been demoted by revision %d's save", n2, rev2.URI, n3)
	}
	if rev2.Retained {
		t.Fatalf("revision %d Retained = true, want false", n2)
	}

	// The real thing being proven: downloading revision 2 (demoted, no
	// stored blob of its own) via the actual HTTP path still byte-exactly
	// reconstructs, using revision 1's checkpoint as the replay base plus
	// only the delta (move 3) since it -- entirely independent of the
	// pruned first move, which reconstructing revision 2 never needed.
	download2 := downloadRevision(t, srv, token, upload, n2)
	if got := session.SHA256Hex([]byte(download2)); got != rev2.SHA256Hex {
		t.Fatalf("downloaded revision %d sha256 = %s, want recorded %s -- reconstruction after pruning produced wrong content", n2, got, rev2.SHA256Hex)
	}

	// Now prove the OLD approach would have broken: fetch source_uri
	// directly, replay strictly from doc_version 0 using ONLY whatever
	// session_commands rows remain (the pruned set), and confirm the
	// resulting doc_version does NOT match revision 2's recorded one --
	// exactly the mismatch reconstructRevision's own verification would
	// have caught, proving the base-switch is load-bearing, not cosmetic.
	var sourceURI string
	if err := pool.QueryRow(context.Background(), `SELECT source_uri FROM projects WHERE id = $1`, upload).Scan(&sourceURI); err != nil {
		t.Fatalf("loading source_uri: %v", err)
	}
	rc, err := objStore.Get(context.Background(), sourceURI)
	if err != nil {
		t.Fatalf("reading source: %v", err)
	}
	sourceBytes := mustReadAll(t, rc)

	oldStyleLogged, err := cl.FetchUpTo(context.Background(), upload, rev2.DocVersion)
	if err != nil {
		t.Fatalf("FetchUpTo (old-style): %v", err)
	}
	oldStyleEntries := make([]session.ReplayEntry, len(oldStyleLogged))
	for i, lc := range oldStyleLogged {
		oldStyleEntries[i] = session.ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}
	_, gotOldDocVersion, err := session.Reconstruct(context.Background(), sourceBytes, 0, oldStyleEntries)
	if err != nil {
		t.Fatalf("old-style Reconstruct: %v", err)
	}
	if gotOldDocVersion == rev2.DocVersion {
		t.Errorf("old-style (replay-from-source, no base-switch) reconstruction of revision %d produced the CORRECT doc_version %d despite pruning -- this test no longer demonstrates the regression the base-switch fixes; the pruned command must have been load-bearing for this comparison to be meaningful", n2, gotOldDocVersion)
	} else {
		t.Logf("confirmed: old-style replay-from-source against the pruned log produced doc_version %d, want %d -- exactly the failure ISS-03's base-switch in reconstructRevision prevents", gotOldDocVersion, rev2.DocVersion)
	}
}

// TestReconstructFallsBackToSourceWithNoRetainedCheckpoint confirms
// reconstructRevision's !hasBase branch: a project that has never been
// saved (zero revisions, hence zero retained checkpoints) still correctly
// falls back to the original source exactly as it did before ISS-03.
func TestReconstructFallsBackToSourceWithNoRetainedCheckpoint(t *testing.T) {
	srv, authSvc, pool, objStore := newTestServerWithRetentionConfig(t, RetentionConfig{PromotionBytes: 1 << 30, RetentionDepth: 10})
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token).ID
	conn := dialAndDrainBoardLoad(t, srv, token, upload)

	moveAndAwaitAck(t, conn, 1, 0, 5, 5)

	var sourceURI string
	if err := pool.QueryRow(context.Background(), `SELECT source_uri FROM projects WHERE id = $1`, upload).Scan(&sourceURI); err != nil {
		t.Fatalf("loading source_uri: %v", err)
	}
	rc, err := objStore.Get(context.Background(), sourceURI)
	if err != nil {
		t.Fatalf("reading source: %v", err)
	}
	sourceBytes := mustReadAll(t, rc)

	cl := store.NewCommandLog(pool)
	logged, err := cl.FetchUpTo(context.Background(), upload, 1)
	if err != nil {
		t.Fatalf("FetchUpTo: %v", err)
	}
	entries := make([]session.ReplayEntry, len(logged))
	for i, lc := range logged {
		entries[i] = session.ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}
	wantSerialized, wantDocVersion, err := session.Reconstruct(context.Background(), sourceBytes, 0, entries)
	if err != nil {
		t.Fatalf("computing expected reconstruction: %v", err)
	}
	wantSHA := session.SHA256Hex([]byte(wantSerialized))

	got, err := reconstructRevision(context.Background(), pool, objStore, upload, store.Revision{
		N: 1, DocVersion: wantDocVersion, SHA256Hex: wantSHA,
	})
	if err != nil {
		t.Fatalf("reconstructRevision (no retained checkpoint yet): %v", err)
	}
	if string(got) != wantSerialized {
		t.Errorf("reconstructRevision with no retained checkpoint = %q, want %q", got, wantSerialized)
	}
}

// --- shared helpers ---------------------------------------------------
//
// uploadTestProject (projectID-returning form used throughout this file) is
// already defined in projects_test.go, returning the full uploadResponse;
// this file's tests only need the ID, via uploadTestProject(...).ID.

// doSaveHTTP calls the real save endpoint and returns the new revision
// number.
func doSaveHTTP(t *testing.T, srv *httptest.Server, token, projectID string) int {
	t.Helper()
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+projectID+"/save", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("save status = %d, body = %s", resp.StatusCode, body)
	}
	var saved map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil {
		t.Fatal(err)
	}
	return int(saved["revision"].(float64))
}

func mustReadAll(t *testing.T, rc io.ReadCloser) []byte {
	t.Helper()
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
