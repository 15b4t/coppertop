package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/zonefill"
)

// RetentionConfig holds ISS-03's checkpoint promotion/retention policy (see
// docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning"): both numbers are
// env-configurable (CHECKPOINT_PROMOTION_BYTES, CHECKPOINT_RETENTION_DEPTH
// -- see main.go's retentionConfigFromEnv) rather than hardcoded, so an
// operator can retune them without a redeploy.
//
// Deliberately NOT implemented: making
// retention depth a plan attribute. This codebase has no billing/plan/tier
// concept anywhere (no accounts.plan column, no subscription system), and
// inventing one to support only this feature would be scope this task's own
// CLAUDE.md "Scope guard" rules out -- RetentionDepth is one global,
// env-configurable value for every account, which is the correct scope
// here.
type RetentionConfig struct {
	PromotionBytes int64
	RetentionDepth int
}

// currentEngineVersions returns the version tag of every versioned-behavior
// engine a checkpoint's content depends on (see
// docs/architecture/storage-and-revisions.md's "Replay purity")
// -- currently just zonefill's (ISS-05, internal/session/replay.go's
// replay-purity fix). Structured as a map from the start, rather than a
// single string, so a second versioned engine can be added later without
// changing any caller's shape.
func currentEngineVersions() map[string]string {
	return map[string]string{"zonefill": zonefill.FillAlgorithmVersion}
}

type uploadResponse struct {
	ID           string `json:"id"`
	KicadVersion string `json:"kicad_version"`
	Generator    string `json:"generator"`
	WriteAccess  bool   `json:"write_access"`
}

// handleUpload implements the upload path (see
// docs/architecture/kicad-format-and-parsing.md's "Adversarial-input
// hardening" and "Version support: a real, cited allowlist, not a guess"):
// size/depth/token
// guards via kicad.ParseAsPCB, then an explicit version-allowlist check that
// only affects write_access, never rejects the upload outright -- an
// unsupported version still loads, read-only. The source is stored
// content-addressed (see docs/architecture/storage-and-revisions.md's "The
// core model: content-addressed blobs + event-sourced revisions"): two uploads with byte-identical
// content share one stored blob instead of each getting its own copy --
// exactly the duplication this project's own dev environment measured
// informally (46 copies of one file, 29 of another, from repeated test
// uploads).
//
// Quota/rate-limit ordering (S2-7): the rate limit is checked first (cheap,
// no DB round trip), then both the project-count and storage-quota
// reservations happen *before* the project row is inserted or anything is
// written to the blob store -- a rejection at either point leaves nothing
// behind to clean up. Once both reservations succeed, any later failure in
// this handler releases them via the deferred rollback below.
func handleUpload(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if !limits.allowUpload(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, kicad.MaxSourceBytes) // rejected before buffering
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "UPLOAD_TOO_LARGE", http.StatusRequestEntityTooLarge)
			return
		}

		parseCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		doc, err := kicad.ParseAsPCB(parseCtx, string(body))
		if err != nil {
			http.Error(w, "UNSUPPORTED_FILE: "+err.Error(), http.StatusBadRequest)
			return
		}

		kicadVersion, generator := sourceMeta(doc)

		if err := limits.Quota.ReserveProjectSlot(r.Context(), accountID); err != nil {
			if errors.Is(err, store.ErrProjectCountExceeded) {
				writeError(w, http.StatusForbidden, "PROJECT_COUNT_LIMIT_EXCEEDED")
				return
			}
			log.Printf("reserve project slot: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseProjectSlot := func() { _ = limits.Quota.ReleaseProjectSlot(context.Background(), accountID) }

		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(body))); err != nil {
			releaseProjectSlot()
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("reserve storage: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseReservations := func() {
			releaseProjectSlot()
			_ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(body)))
		}

		var projectID string
		err = pool.QueryRow(r.Context(), `
			INSERT INTO projects (name, source_uri, kicad_version, generator, account_id, source_bytes)
			VALUES ($1, '', $2, $3, $4, $5)
			RETURNING id
		`, projectNameOr(r, "uploaded-board"), kicadVersion, generator, accountID, len(body)).Scan(&projectID)
		if err != nil {
			releaseReservations()
			log.Printf("insert project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		hash, err := blobStore.Put(r.Context(), body)
		if err != nil {
			releaseReservations()
			log.Printf("store source: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if _, err := pool.Exec(r.Context(), `UPDATE projects SET source_uri = $1 WHERE id = $2`, store.BlobKey(hash), projectID); err != nil {
			releaseReservations()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("update source_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		writeJSON(w, http.StatusCreated, uploadResponse{
			ID:           projectID,
			KicadVersion: kicadVersion,
			Generator:    generator,
			WriteAccess:  kicad.IsSupportedVersion(kicadVersion),
		})
	}
}

func sourceMeta(doc *kicad.Document) (kicadVersion, generator string) {
	if v := doc.Root().Child("version"); !v.IsNil() && v.NumChildren() >= 2 {
		kicadVersion = v.ChildAt(1).Raw()
	}
	if g := doc.Root().Child("generator"); !g.IsNil() && g.NumChildren() >= 2 {
		generator = kicad.AtomValue(g.ChildAt(1))
	}
	return kicadVersion, generator
}

// handleSave triggers the non-destructive save path for a project's
// live in-memory session and records a revision marker on success (see
// docs/architecture/storage-and-revisions.md's "The core model:
// content-addressed blobs + event-sourced revisions"): the newly-saved state becomes
// the project's one checkpoint (a real content-addressed blob, so a
// download or sandbox-copy of the current state never needs a replay), and
// the previous checkpoint (if any) is demoted to an ordinary marker,
// reconstructible on demand by replaying session_commands from the source.
func handleSave(pool *pgxpool.Pool, blobStore *store.BlobStore, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits, retentionCfg RetentionConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		projectID := r.PathValue("id")
		if !authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !limits.allowSave(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		router, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("save: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		sess := router.Session()
		serialized, docVersion := sess.Snapshot()
		data := []byte(serialized)

		// Reserve quota before any write (S2-7).
		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(data))); err != nil {
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("reserve storage: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseNewReservation := func() { _ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data))) }

		hash, err := blobStore.Put(r.Context(), data)
		if err != nil {
			releaseNewReservation()
			log.Printf("store revision blob: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if verifyErr := verifyBlob(r.Context(), blobStore, hash, serialized); verifyErr != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("save verify failed: %v", verifyErr)
			writeJSON(w, http.StatusConflict, map[string]any{
				"type": "ERROR", "code": "SAVE_VERIFY_FAILED", "fatal": false,
			})
			return
		}

		revisions := store.NewRevisionStore(pool)
		n, err := revisions.NextRevisionNumber(r.Context(), projectID)
		if err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("NextRevisionNumber: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		prevCheckpoint, hadPrev, err := revisions.CurrentCheckpoint(r.Context(), projectID)
		if err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("CurrentCheckpoint: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		// ISS-03 promotion decision (see
		// docs/architecture/storage-and-revisions.md's "Retained
		// checkpoints, promotion, thinning, pruning"):
		// this new revision becomes a retained checkpoint -- permanently kept,
		// exempt from the demotion below -- when there is no retained floor
		// yet (bootstrap), when accumulated command-log bytes since the last
		// retained checkpoint have crossed retentionCfg.PromotionBytes, or
		// when the set of versioned-behavior engines that would produce this
		// content has changed since that checkpoint (see "Replay purity"'s
		// correctness
		// trigger). All of this must be computed before Insert, since
		// Insert's own retained/command_id/engine_versions columns depend on
		// it -- a failure at any step here is therefore treated the same as
		// this function's other pre-Insert errors above (reject the save with
		// 500, release what was reserved), not swallowed as best-effort.
		engineVersions := currentEngineVersions()
		commandLog := store.NewCommandLog(pool)

		lastRetained, hasFloor, err := revisions.LastRetainedCheckpoint(r.Context(), projectID)
		if err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("LastRetainedCheckpoint: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		maxCmdID, err := commandLog.MaxCommandID(r.Context(), projectID)
		if err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("MaxCommandID: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		var sinceID uint64
		var prevEngineVersions map[string]string
		if hasFloor {
			sinceID = lastRetained.CommandID
			prevEngineVersions = lastRetained.EngineVersions
		}
		accumulatedBytes, err := commandLog.SumParamsBytesSince(r.Context(), projectID, sinceID)
		if err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("SumParamsBytesSince: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		promote := store.ShouldPromote(accumulatedBytes, retentionCfg.PromotionBytes, hasFloor, prevEngineVersions, engineVersions)

		if err := revisions.Insert(r.Context(), projectID, n, store.BlobKey(hash), docVersion, len(data), hash, promote, maxCmdID, engineVersions); err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("Insert revision: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if hadPrev && !prevCheckpoint.Retained {
			// ISS-03: a retained previous checkpoint is deliberately exempt
			// from this whole demotion block -- its blob stays live, its
			// quota charge stays intact, exactly as if this "if" were still
			// the old unconditional "if hadPrev" but for a project whose
			// previous checkpoint happens to also be a permanently-kept one.
			//
			// Demote the old checkpoint and release the storage it held --
			// it's now just a marker, reconstructible by replay, and the
			// account should no longer be charged for a full copy of it
			// (storage tracking reflects unique bytes
			// actually held, not a naive sum of every save ever made).
			//
			// ISS-08: this step is two plain DB writes (ClearCheckpoint's
			// UPDATE and Quota.ReleaseStorage's UPDATE) plus one external
			// side effect (blobStore.Release, which itself does a DB
			// refcount decrement *and*, at refcount zero, an object-store
			// delete -- not a plain DB write, and not safe to run inside a
			// transaction that might still roll back after the delete has
			// already happened). The two plain DB writes run in one
			// transaction so a crash between them can never leave the
			// checkpoint demoted with the quota not yet given back, or vice
			// versa -- either both apply or neither does. blobStore.Release
			// runs after that transaction commits, deliberately outside it:
			//
			//   - Commit succeeds, then the process dies before Release
			//     runs (or Release itself fails): the old blob's ref count
			//     stays one higher than reality. Harmless and self-correcting
			//     -- it costs one extra blob's worth of storage until the
			//     next save of this project demotes another checkpoint (this
			//     window doesn't grow unbounded), or a future GC sweep for
			//     over-retained blobs reclaims it. It is never served as
			//     live data, and no data is lost.
			//   - The transaction fails/rolls back: Release is never called
			//     (it's only reached after a successful commit below), so
			//     the old checkpoint stays exactly as it was -- still a
			//     live checkpoint, quota still charged for it. Also
			//     harmless: the new revision this save
			//     just inserted is already durable and correct; only the
			//     bookkeeping cleanup for the *previous* one didn't happen
			//     yet, and it will on the next successful save.
			//
			// This matches the two failure windows this project already
			// analyzed and accepted as recoverable: "crashing between 1 and 2
			// orphans a blob -- recoverable by GC" and "crashing between 2
			// and 3 leaves two live checkpoints -- harmless, self-corrects
			// on the next save." What changes here is that the checkpoint
			// demote and its quota release -- both real DB rows -- can no
			// longer land in a half-applied state relative to *each other*;
			// only the external, non-transactional blob release can still
			// trail behind, which was already the accepted, documented risk.
			tx, err := pool.Begin(r.Context())
			if err != nil {
				log.Printf("ClearCheckpoint (revision %d superseded but not demoted): begin tx: %v", prevCheckpoint.N, err)
			} else if err := revisions.WithTx(tx).ClearCheckpoint(r.Context(), projectID, prevCheckpoint.N); err != nil {
				_ = tx.Rollback(r.Context())
				log.Printf("ClearCheckpoint (revision %d superseded but not demoted): %v", prevCheckpoint.N, err)
			} else if err := limits.Quota.WithTx(tx).ReleaseStorage(r.Context(), accountID, int64(prevCheckpoint.Bytes)); err != nil {
				_ = tx.Rollback(r.Context())
				log.Printf("ReleaseStorage for superseded checkpoint %d (checkpoint demoted, quota not released -- rolled back, will retry as if not demoted): %v", prevCheckpoint.N, err)
			} else if err := tx.Commit(r.Context()); err != nil {
				log.Printf("ClearCheckpoint (revision %d superseded but not demoted): commit: %v", prevCheckpoint.N, err)
			} else {
				_ = blobStore.Release(r.Context(), prevCheckpoint.SHA256Hex)
			}
		}

		// ISS-03 logarithmic thinning + pruning (see
		// docs/architecture/storage-and-revisions.md's "Retained
		// checkpoints, promotion, thinning, pruning"): only runs on a promoting save -- the retained set and
		// the prune floor never change on an ordinary, non-promoting save.
		// Everything from here on is best-effort cleanup, not part of what
		// the client is waiting on: the save itself already succeeded and is
		// already durable (the Insert above committed), so an error in any
		// step below is logged loudly and skipped rather than failing this
		// response.
		if promote {
			existingRetainedNs, err := revisions.RetainedCheckpointNumbers(r.Context(), projectID)
			if err != nil {
				log.Printf("ISS-03: RetainedCheckpointNumbers for project %s: %v (skipping thinning pass this save)", projectID, err)
			} else {
				// n (the revision just inserted above) is already retained in
				// the DB by this point, so filter it out of the "existing"
				// pool before handing it to RetainedCheckpointsToKeep, which
				// expects existingRetainedNs to exclude the new head and adds
				// it back itself -- passing it in twice would not change the
				// resulting *set* (map keys dedupe), but filtering it out
				// keeps this call site matching the function's documented
				// contract exactly.
				filtered := existingRetainedNs[:0]
				for _, existingN := range existingRetainedNs {
					if existingN != n {
						filtered = append(filtered, existingN)
					}
				}
				keep := store.RetainedCheckpointsToKeep(filtered, n, retentionCfg.RetentionDepth)
				for _, oldN := range filtered {
					if keep[oldN] {
						continue
					}
					oldRev, found, err := revisions.Get(r.Context(), projectID, oldN)
					if err != nil || !found {
						log.Printf("ISS-03: thinning: fetching revision %d for project %s: found=%v err=%v", oldN, projectID, found, err)
						continue
					}
					tx, err := pool.Begin(r.Context())
					if err != nil {
						log.Printf("ISS-03: thinning: begin tx for revision %d: %v", oldN, err)
						continue
					}
					if err := revisions.WithTx(tx).Demote(r.Context(), projectID, oldN); err != nil {
						_ = tx.Rollback(r.Context())
						log.Printf("ISS-03: thinning: Demote revision %d: %v", oldN, err)
						continue
					}
					if err := limits.Quota.WithTx(tx).ReleaseStorage(r.Context(), accountID, int64(oldRev.Bytes)); err != nil {
						_ = tx.Rollback(r.Context())
						log.Printf("ISS-03: thinning: ReleaseStorage for revision %d: %v", oldN, err)
						continue
					}
					if err := tx.Commit(r.Context()); err != nil {
						log.Printf("ISS-03: thinning: commit for revision %d: %v", oldN, err)
						continue
					}
					_ = blobStore.Release(r.Context(), oldRev.SHA256Hex)
				}
			}

			// Prune floor: after thinning, the oldest retained checkpoint is
			// the new floor session_commands can safely be pruned below.
			// Guardrail 2 (see docs/architecture/storage-and-revisions.md's
			// "Retained checkpoints, promotion, thinning, pruning"): verify
			// the floor blob actually round-trips
			// parse->serialize on itself before trusting it as a replay base
			// for everything being deleted -- a checkpoint that fails this
			// check cannot safely stand in for the rows behind it, so pruning
			// is skipped entirely this round rather than risk deleting a
			// command log that's still the only path back to some revision.
			floor, hasFloorNow, err := revisions.OldestRetainedCheckpoint(r.Context(), projectID)
			if err != nil {
				log.Printf("ISS-03: OldestRetainedCheckpoint for project %s: %v (skipping prune this save)", projectID, err)
			} else if hasFloorNow {
				floorBytes, err := blobStore.Get(r.Context(), floor.SHA256Hex)
				if err != nil {
					log.Printf("ISS-03 PRUNE-FLOOR VERIFICATION FAILED: reading floor checkpoint (revision %d, project %s): %v -- skipping prune this save", floor.N, projectID, err)
				} else if verifyErr := verifyCheckpointSelfConsistent(r.Context(), floorBytes); verifyErr != nil {
					log.Printf("ISS-03 PRUNE-FLOOR VERIFICATION FAILED: floor checkpoint (revision %d, project %s) does not round-trip parse->serialize: %v -- REFUSING TO PRUNE session_commands this save; this checkpoint cannot safely stand in as a replay base until this is investigated", floor.N, projectID, verifyErr)
				} else {
					deleted, err := commandLog.PruneBelow(r.Context(), projectID, floor.CommandID, 5000)
					if err != nil {
						log.Printf("ISS-03: PruneBelow for project %s below command_id %d: %v", projectID, floor.CommandID, err)
					} else {
						log.Printf("ISS-03: pruned %d session_commands row(s) for project %s below floor checkpoint revision %d (command_id < %d)", deleted, projectID, floor.N, floor.CommandID)
					}
				}
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"type": "SAVED", "revision": n, "doc_version": docVersion,
		})
	}
}

// verifyCheckpointSelfConsistent is the ISS-03 prune-floor guardrail (see
// docs/architecture/storage-and-revisions.md's "Retained checkpoints,
// promotion, thinning, pruning", guardrail 2): a T-1-style self-consistency
// check confirming a checkpoint blob parses and re-serializes back to
// exactly itself. A retained checkpoint that fails this can never safely
// stand in as pruning's replay base, since the whole scheme depends on being
// able to re-derive later revisions from it byte-for-byte.
func verifyCheckpointSelfConsistent(ctx context.Context, blobBytes []byte) error {
	doc, err := kicad.ParseAsPCB(ctx, string(blobBytes))
	if err != nil {
		return fmt.Errorf("parsing: %w", err)
	}
	reserialized := kicad.Serialize(doc)
	if reserialized != string(blobBytes) {
		return fmt.Errorf("parse->serialize is not byte-identical to the stored blob (%d bytes stored, %d bytes reserialized)", len(blobBytes), len(reserialized))
	}
	return nil
}

// verifyBlob mirrors Session.Save's original verify step (see
// docs/architecture/storage-and-revisions.md's "The core model:
// content-addressed blobs + event-sourced revisions"):
// read back exactly what was written and confirm it matches byte-for-byte
// and re-parses cleanly, so a corrupted write is caught before it's ever
// acknowledged to the client.
func verifyBlob(ctx context.Context, blobStore *store.BlobStore, hash, expected string) error {
	written, err := blobStore.Get(ctx, hash)
	if err != nil {
		return fmt.Errorf("reading back: %w", err)
	}
	if string(written) != expected {
		return session.ErrSaveVerifyFailed
	}
	if _, err := kicad.ParseAsPCB(ctx, string(written)); err != nil {
		return fmt.Errorf("%w: %v", session.ErrSaveVerifyFailed, err)
	}
	return nil
}

// handleDownload streams the bytes of a saved revision: served directly
// from its checkpoint blob if it still has one, otherwise reconstructed on
// demand by replaying session_commands from the source and re-verified
// against the recorded sha256 before being served.
func handleDownload(pool *pgxpool.Pool, objStore store.ObjectStore, authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		projectID := r.PathValue("id")
		if !authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil {
			http.Error(w, "invalid revision number", http.StatusBadRequest)
			return
		}

		revisions := store.NewRevisionStore(pool)
		rev, found, err := revisions.Get(r.Context(), projectID, n)
		if err != nil {
			log.Printf("download: revisions.Get: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if !found {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		var data []byte
		if rev.URI != "" {
			rc, err := objStore.Get(r.Context(), rev.URI)
			if err != nil {
				log.Printf("download: reading checkpoint blob: %v", err)
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			data, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				log.Printf("download: reading checkpoint blob body: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		} else {
			reconstructed, err := reconstructRevision(r.Context(), pool, objStore, projectID, rev)
			if err != nil {
				log.Printf("download: reconstructing revision %d: %v", n, err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			data = reconstructed
		}

		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="rev_%d.kicad_pcb"`, n))
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(data)
	}
}

// reconstructRevision rebuilds a superseded (non-checkpoint) revision's
// exact bytes by replaying session_commands from the immutable source up to
// its doc_version, then re-verifies the result against the sha256 recorded
// at save time before returning it.
func reconstructRevision(ctx context.Context, pool *pgxpool.Pool, objStore store.ObjectStore, projectID string, rev store.Revision) ([]byte, error) {
	revisions := store.NewRevisionStore(pool)
	base, hasBase, err := revisions.NearestCheckpointAtOrBefore(ctx, projectID, rev.DocVersion)
	if err != nil {
		return nil, fmt.Errorf("finding nearest checkpoint: %w", err)
	}

	// ISS-03's correctness fix: replay from the nearest retained checkpoint
	// (or the current one, if it's older than the target) instead of always
	// from the original source. This is not an optimization -- once pruning
	// deletes session_commands rows below a retained checkpoint's floor
	// (handleSave), FetchUpTo(ctx, projectID, rev.DocVersion) from doc_version
	// 0 would silently return an incomplete command set for any revision at
	// or after that floor, because the rows needed to replay from the
	// original source no longer exist. hasBase is false only for a project
	// whose history predates this change and has no retained checkpoint at
	// all yet (should be rare/impossible after migration 0012's backfill,
	// but not guaranteed for e.g. a project with zero saves ever) -- that
	// case falls back to exactly today's original-source behavior.
	var source []byte
	var baseDocVersion uint64
	if hasBase {
		source, err = readAll(ctx, objStore, base.URI)
		if err != nil {
			return nil, fmt.Errorf("reading base checkpoint: %w", err)
		}
		baseDocVersion = base.DocVersion
	} else {
		var sourceURI string
		if err := pool.QueryRow(ctx, `SELECT source_uri FROM projects WHERE id = $1`, projectID).Scan(&sourceURI); err != nil {
			return nil, fmt.Errorf("loading project source_uri: %w", err)
		}
		source, err = readAll(ctx, objStore, sourceURI)
		if err != nil {
			return nil, fmt.Errorf("reading source: %w", err)
		}
	}

	logged, err := store.NewCommandLog(pool).FetchBetween(ctx, projectID, baseDocVersion, rev.DocVersion)
	if err != nil {
		return nil, fmt.Errorf("fetching command log: %w", err)
	}
	entries := make([]session.ReplayEntry, len(logged))
	for i, lc := range logged {
		entries[i] = session.ReplayEntry{Action: lc.Action, TargetUUID: lc.TargetUUID, Params: lc.Params}
	}

	reconstructed, gotDocVersion, err := session.Reconstruct(ctx, source, baseDocVersion, entries)
	if err != nil {
		return nil, fmt.Errorf("replaying from doc_version %d to %d: %w", baseDocVersion, rev.DocVersion, err)
	}
	if gotDocVersion != rev.DocVersion {
		return nil, fmt.Errorf("reconstructed doc_version %d does not match recorded %d", gotDocVersion, rev.DocVersion)
	}
	if got := session.SHA256Hex([]byte(reconstructed)); got != rev.SHA256Hex {
		return nil, fmt.Errorf("reconstructed sha256 %s does not match recorded %s", got, rev.SHA256Hex)
	}
	return []byte(reconstructed), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// projectNameOr reads an optional ?name= query param off an upload/import
// request (QA-8: the frontend now offers a name field before either
// commits, since the request body is the raw file itself with nowhere else
// to carry one), trimmed, falling back to def if absent or blank -- def
// preserves the previous hardcoded behavior for any caller that omits it
// (e.g. a direct API call), rather than a request ever failing or silently
// storing a blank name.
func projectNameOr(r *http.Request, def string) string {
	if name := strings.TrimSpace(r.URL.Query().Get("name")); name != "" {
		return name
	}
	return def
}
