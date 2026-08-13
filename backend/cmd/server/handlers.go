package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

type uploadResponse struct {
	ID           string `json:"id"`
	KicadVersion string `json:"kicad_version"`
	Generator    string `json:"generator"`
	WriteAccess  bool   `json:"write_access"`
}

// handleUpload implements the upload path (§7.1, §7.2): size/depth/token
// guards via kicad.Parse, then an explicit version-allowlist check that
// only affects write_access, never rejects the upload outright -- an
// unsupported version still loads, read-only (§7.2).
//
// Quota/rate-limit ordering (S2-7): the rate limit is checked first (cheap,
// no DB round trip), then both the project-count and storage-quota
// reservations happen *before* the project row is inserted or anything is
// written to the object store -- a rejection at either point leaves nothing
// behind to clean up. Once both reservations succeed, any later failure in
// this handler releases them via the deferred rollback below.
func handleUpload(pool *pgxpool.Pool, objStore store.ObjectStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		r.Body = http.MaxBytesReader(w, r.Body, kicad.MaxSourceBytes) // rejected before buffering, §7.1
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "UPLOAD_TOO_LARGE", http.StatusRequestEntityTooLarge)
			return
		}

		parseCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		doc, err := kicad.Parse(parseCtx, string(body))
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
			INSERT INTO projects (name, source_uri, kicad_version, generator, account_id)
			VALUES ($1, '', $2, $3, $4)
			RETURNING id
		`, "uploaded-board", kicadVersion, generator, accountID).Scan(&projectID)
		if err != nil {
			releaseReservations()
			log.Printf("insert project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		key := sourceKey(projectID)
		if _, err := objStore.Put(r.Context(), key, bytes.NewReader(body)); err != nil {
			releaseReservations()
			log.Printf("store source: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if _, err := pool.Exec(r.Context(), `UPDATE projects SET source_uri = $1 WHERE id = $2`, key, projectID); err != nil {
			releaseReservations()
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
	if v := doc.Root.Child("version"); v != nil && len(v.Children) >= 2 {
		kicadVersion = v.Children[1].Raw
	}
	if g := doc.Root.Child("generator"); g != nil && len(g.Children) >= 2 {
		generator = kicad.AtomValue(g.Children[1])
	}
	return kicadVersion, generator
}

func sourceKey(projectID string) string {
	return fmt.Sprintf("projects/%s/source.kicad_pcb", projectID)
}

func revisionKey(projectID string, n int) string {
	return fmt.Sprintf("projects/%s/rev_%d.kicad_pcb", projectID, n)
}

// handleSave triggers the non-destructive save path (§7.4) for a project's
// live in-memory session and records the revisions row on success.
func handleSave(pool *pgxpool.Pool, objStore store.ObjectStore, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		revisions := store.NewRevisionStore(pool)
		n, err := revisions.NextRevisionNumber(r.Context(), projectID)
		if err != nil {
			log.Printf("NextRevisionNumber: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		key := revisionKey(projectID, n)

		// reserveSaveQuota is Save's pre-write hook (S2-7): called with the
		// serialized size in bytes strictly before any write happens.
		// reservedBytes is captured so a later verify failure (which
		// returns a zero-value SaveResult, not the size actually reserved)
		// can still release the right amount.
		var reservedBytes int64
		reserveSaveQuota := func(ctx context.Context, n int) error {
			if err := limits.Quota.ReserveStorage(ctx, accountID, int64(n)); err != nil {
				return err
			}
			reservedBytes = int64(n)
			return nil
		}

		result, err := sess.Save(r.Context(), objStore, key, reserveSaveQuota)
		if err != nil {
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			if errors.Is(err, session.ErrSaveVerifyFailed) {
				// The reservation already succeeded (it runs before the
				// write that just failed verification) -- give it back,
				// since no bytes actually ended up durably stored.
				_ = limits.Quota.ReleaseStorage(context.Background(), accountID, reservedBytes)
				writeJSON(w, http.StatusConflict, map[string]any{
					"type": "ERROR", "code": "SAVE_VERIFY_FAILED", "fatal": false,
				})
				return
			}
			log.Printf("Save: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if err := revisions.Insert(r.Context(), projectID, n, key, result.DocVersion, result.Bytes, result.SHA256Hex); err != nil {
			log.Printf("Insert revision: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"type": "SAVED", "revision": n, "uri": key, "doc_version": result.DocVersion,
		})
	}
}

// handleDownload streams the exact stored bytes of a saved revision.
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

		var key string
		err = pool.QueryRow(r.Context(),
			`SELECT uri FROM revisions WHERE project_id = $1 AND n = $2`, projectID, n,
		).Scan(&key)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		rc, err := objStore.Get(r.Context(), key)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		defer func() { _ = rc.Close() }()

		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="rev_%d.kicad_pcb"`, n))
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.Copy(w, rc)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
