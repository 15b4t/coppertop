package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

type projectSummary struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	KicadVersion   string     `json:"kicad_version"`
	Generator      string     `json:"generator"`
	WriteAccess    bool       `json:"write_access"`
	CreatedAt      time.Time  `json:"created_at"`
	ArchivedAt     *time.Time `json:"archived_at,omitempty"`
	LatestRevision int        `json:"latest_revision"`
}

// handleListProjects returns every project the authenticated account owns,
// most recently opened first, falling back to most recently created for a
// project never opened since it was made (QA-2: featuring the
// most-recently-*created* project regardless of use meant an old, actively
// worked-on project stayed buried behind a five-minute-old throwaway one).
// Archived projects are excluded unless ?include_archived=true -- R-ACC-2's
// "archive" is meant to declutter the default view, not hide data that
// still needs to be reachable.
func handleListProjects(pool *pgxpool.Pool, authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		query := `
			SELECT p.id, p.name, p.kicad_version, p.generator, p.created_at, p.archived_at,
				COALESCE((SELECT max(n) FROM revisions WHERE project_id = p.id), 0)
			FROM projects p
			WHERE p.account_id = $1`
		if r.URL.Query().Get("include_archived") != "true" {
			query += ` AND p.archived_at IS NULL`
		}
		query += ` ORDER BY COALESCE(p.last_opened_at, p.created_at) DESC`

		rows, err := pool.Query(r.Context(), query, accountID)
		if err != nil {
			log.Printf("list projects: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		projects := []projectSummary{}
		for rows.Next() {
			var p projectSummary
			if err := rows.Scan(&p.ID, &p.Name, &p.KicadVersion, &p.Generator, &p.CreatedAt, &p.ArchivedAt, &p.LatestRevision); err != nil {
				log.Printf("list projects scan: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			p.WriteAccess = kicad.IsSupportedVersion(p.KicadVersion)
			projects = append(projects, p)
		}
		if err := rows.Err(); err != nil {
			log.Printf("list projects rows: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		writeJSON(w, http.StatusOK, projects)
	}
}

type renameProjectRequest struct {
	Name string `json:"name"`
}

// handleRenameProject implements R-ACC-2's rename.
func handleRenameProject(pool *pgxpool.Pool, authSvc *auth.Service) http.HandlerFunc {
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

		var req renameProjectRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			http.Error(w, "name must not be empty", http.StatusBadRequest)
			return
		}

		if _, err := pool.Exec(r.Context(), `UPDATE projects SET name = $1 WHERE id = $2`, name, projectID); err != nil {
			log.Printf("rename project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleSetArchived implements R-ACC-2's archive/unarchive as one handler
// parameterized by the target state, since the two are otherwise identical.
func handleSetArchived(pool *pgxpool.Pool, authSvc *auth.Service, archived bool) http.HandlerFunc {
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

		var err error
		if archived {
			_, err = pool.Exec(r.Context(), `UPDATE projects SET archived_at = now() WHERE id = $1`, projectID)
		} else {
			_, err = pool.Exec(r.Context(), `UPDATE projects SET archived_at = NULL WHERE id = $1`, projectID)
		}
		if err != nil {
			log.Printf("set archived: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleDeleteProject removes a project and releases everything it held:
// the account's project-count slot, the storage quota charged for its
// source and (if any) current checkpoint, and the underlying content-
// addressed blobs themselves (only if they were ever reference-counted --
// store.ParseBlobKey reports false for a legacy, pre-Δ2 literal key, which
// is simply left alone). The DB row is deleted first (cascading revisions
// and session_commands via their existing FKs); releases only happen after
// that succeeds, so a failed delete never leaks a release against a project
// that's still actually there.
func handleDeleteProject(pool *pgxpool.Pool, blobStore *store.BlobStore, limits *Limits, authSvc *auth.Service, reg *ProjectRegistry) http.HandlerFunc {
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

		var sourceURI string
		var sourceBytes int64
		var proURI *string
		var proBytes int64
		if err := pool.QueryRow(r.Context(),
			`SELECT source_uri, source_bytes, pro_uri, pro_bytes FROM projects WHERE id = $1`, projectID,
		).Scan(&sourceURI, &sourceBytes, &proURI, &proBytes); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		revisions := store.NewRevisionStore(pool)
		checkpoint, hadCheckpoint, err := revisions.CurrentCheckpoint(r.Context(), projectID)
		if err != nil {
			log.Printf("delete project: CurrentCheckpoint: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if _, err := pool.Exec(r.Context(), `DELETE FROM projects WHERE id = $1`, projectID); err != nil {
			log.Printf("delete project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		bg := context.Background()
		if hash, ok := store.ParseBlobKey(sourceURI); ok {
			_ = blobStore.Release(bg, hash)
		}
		if hadCheckpoint {
			if hash, ok := store.ParseBlobKey(checkpoint.URI); ok {
				_ = blobStore.Release(bg, hash)
			}
			_ = limits.Quota.ReleaseStorage(bg, accountID, int64(checkpoint.Bytes))
		}
		_ = limits.Quota.ReleaseStorage(bg, accountID, sourceBytes)
		if proURI != nil {
			if hash, ok := store.ParseBlobKey(*proURI); ok {
				_ = blobStore.Release(bg, hash)
			}
			_ = limits.Quota.ReleaseStorage(bg, accountID, proBytes)
		}
		_ = limits.Quota.ReleaseProjectSlot(bg, accountID)
		reg.evict(projectID)

		w.WriteHeader(http.StatusNoContent)
	}
}

// handleDuplicateProject creates a new, independent project seeded from the
// source project's *current* live state (its in-memory session, the same
// state a save right now would produce) -- a fresh copy with its own
// history, not a shared-log branch. Quota/rate-limit discipline mirrors
// handleUpload exactly (S2-7): both reservations happen before the new
// project row or any blob write.
func handleDuplicateProject(pool *pgxpool.Pool, blobStore *store.BlobStore, limits *Limits, authSvc *auth.Service, reg *ProjectRegistry, schReg *SchematicRegistry) http.HandlerFunc {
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
		projectID := r.PathValue("id")
		if !authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}

		var name, kicadVersion, generator string
		if err := pool.QueryRow(r.Context(),
			`SELECT name, kicad_version, generator FROM projects WHERE id = $1`, projectID,
		).Scan(&name, &kicadVersion, &generator); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		router, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("duplicate project: loading source %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serialized, _ := router.Session().Snapshot()
		data := []byte(serialized)

		if err := limits.Quota.ReserveProjectSlot(r.Context(), accountID); err != nil {
			if err == store.ErrProjectCountExceeded {
				writeError(w, http.StatusForbidden, "PROJECT_COUNT_LIMIT_EXCEEDED")
				return
			}
			log.Printf("duplicate: reserve project slot: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseProjectSlot := func() { _ = limits.Quota.ReleaseProjectSlot(context.Background(), accountID) }

		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(data))); err != nil {
			releaseProjectSlot()
			if err == store.ErrStorageQuotaExceeded {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("duplicate: reserve storage: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseReservations := func() {
			releaseProjectSlot()
			_ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data)))
		}

		taken, err := accountProjectNames(r.Context(), pool, accountID)
		if err != nil {
			releaseReservations()
			log.Printf("duplicate: listing names: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		var newProjectID string
		err = pool.QueryRow(r.Context(), `
			INSERT INTO projects (name, source_uri, kicad_version, generator, account_id, source_bytes)
			VALUES ($1, '', $2, $3, $4, $5)
			RETURNING id
		`, uniqueName(taken, copyName(name)), kicadVersion, generator, accountID, len(data)).Scan(&newProjectID)
		if err != nil {
			releaseReservations()
			log.Printf("duplicate: insert project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		hash, err := blobStore.Put(r.Context(), data)
		if err != nil {
			releaseReservations()
			log.Printf("duplicate: store blob: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if _, err := pool.Exec(r.Context(), `UPDATE projects SET source_uri = $1 WHERE id = $2`, store.BlobKey(hash), newProjectID); err != nil {
			releaseReservations()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("duplicate: update source_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		// The project's other two files travel with it: a duplicate that
		// silently lost its schematic or net classes would look like data
		// loss to the user. A failure here leaves the PCB copy in place --
		// the copy is still a valid project -- and is logged.
		if err := duplicateSchematic(r.Context(), pool, blobStore, limits, schReg, accountID, projectID, newProjectID); err != nil {
			log.Printf("duplicate: copying schematic %s -> %s: %v", projectID, newProjectID, err)
		}
		if err := duplicateProFile(r.Context(), pool, blobStore, limits, accountID, projectID, newProjectID); err != nil {
			log.Printf("duplicate: copying .kicad_pro %s -> %s: %v", projectID, newProjectID, err)
		}

		writeJSON(w, http.StatusCreated, uploadResponse{
			ID:           newProjectID,
			KicadVersion: kicadVersion,
			Generator:    generator,
			WriteAccess:  kicad.IsSupportedVersion(kicadVersion),
		})
	}
}

// duplicateSchematic seeds dstID's schematic from srcID's current state
// (live session snapshot, so unsaved edits come along, exactly as the PCB
// side does). A source with no schematic is a no-op.
func duplicateSchematic(ctx context.Context, pool *pgxpool.Pool, blobStore *store.BlobStore, limits *Limits, schReg *SchematicRegistry, accountID, srcID, dstID string) error {
	var schURI, ver, gen *string
	if err := pool.QueryRow(ctx, `SELECT sch_uri, sch_kicad_version, sch_generator FROM projects WHERE id = $1`, srcID).
		Scan(&schURI, &ver, &gen); err != nil {
		return err
	}
	if schURI == nil || *schURI == "" {
		return nil
	}
	router, err := schReg.routerFor(ctx, srcID)
	if err != nil {
		return err
	}
	serialized, _ := router.Session().Snapshot()
	data := []byte(serialized)

	if err := limits.Quota.ReserveStorage(ctx, accountID, int64(len(data))); err != nil {
		return err
	}
	hash, err := blobStore.Put(ctx, data)
	if err != nil {
		_ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data)))
		return err
	}
	if _, err := pool.Exec(ctx,
		`UPDATE projects SET sch_uri = $1, sch_bytes = $2, sch_kicad_version = $3, sch_generator = $4 WHERE id = $5`,
		store.BlobKey(hash), len(data), ver, gen, dstID); err != nil {
		_ = blobStore.Release(context.Background(), hash)
		_ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data)))
		return err
	}
	return nil
}

// duplicateProFile copies srcID's .kicad_pro (net classes / design rules)
// byte-for-byte to dstID. A source with none is a no-op.
func duplicateProFile(ctx context.Context, pool *pgxpool.Pool, blobStore *store.BlobStore, limits *Limits, accountID, srcID, dstID string) error {
	var proURI *string
	if err := pool.QueryRow(ctx, `SELECT pro_uri FROM projects WHERE id = $1`, srcID).Scan(&proURI); err != nil {
		return err
	}
	if proURI == nil || *proURI == "" {
		return nil
	}
	srcHash, ok := store.ParseBlobKey(*proURI)
	if !ok {
		return errors.New("malformed pro_uri")
	}
	data, err := blobStore.Get(ctx, srcHash)
	if err != nil {
		return err
	}
	if err := limits.Quota.ReserveStorage(ctx, accountID, int64(len(data))); err != nil {
		return err
	}
	hash, err := blobStore.Put(ctx, data)
	if err != nil {
		_ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data)))
		return err
	}
	if _, err := pool.Exec(ctx, `UPDATE projects SET pro_uri = $1, pro_bytes = $2 WHERE id = $3`,
		store.BlobKey(hash), len(data), dstID); err != nil {
		_ = blobStore.Release(context.Background(), hash)
		_ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data)))
		return err
	}
	return nil
}

type createBlankProjectRequest struct {
	Name string `json:"name"`
}

// defaultBlankProjectName is shared by both the PCB-first and
// schematic-first blank-creation paths (QA-9: neither is the product's
// default, so the fallback name shouldn't read as PCB-specific either).
const defaultBlankProjectName = "Untitled Project"

// handleCreateBlankProject creates a project with no uploaded file: a
// minimal, empty, valid .kicad_pcb (internal/kicad.NewBlankBoard --
// version/generator/general/paper/layers/setup/net-0, zero footprints,
// zero everything else) is what gets stored and parsed, so it goes through
// exactly the same round-trip/quota/write-lease machinery a real upload
// would, never a special-cased "empty project" code path elsewhere in the
// stack. Quota/rate-limit discipline mirrors handleUpload/
// handleDuplicateProject exactly (S2-7): both reservations happen before
// the new project row or any blob write, with a deferred release on every
// failure path afterward.
func handleCreateBlankProject(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		var req createBlankProjectRequest
		if r.ContentLength != 0 {
			_ = json.NewDecoder(r.Body).Decode(&req) // malformed/absent body just falls back to the default name below
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = defaultBlankProjectName
		}
		if name == defaultBlankProjectName {
			// Only the auto-generated name is made unique (like a new
			// folder); a name the user typed themselves is theirs to repeat.
			taken, err := accountProjectNames(r.Context(), pool, accountID)
			if err != nil {
				log.Printf("create blank project: listing names: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
			name = uniqueName(taken, numberedName(name))
		}

		doc, err := kicad.NewBlankBoard(r.Context())
		if err != nil {
			log.Printf("create blank project: NewBlankBoard: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		body := []byte(kicad.Serialize(doc))
		kicadVersion, generator := sourceMeta(doc)

		if err := limits.Quota.ReserveProjectSlot(r.Context(), accountID); err != nil {
			if err == store.ErrProjectCountExceeded {
				writeError(w, http.StatusForbidden, "PROJECT_COUNT_LIMIT_EXCEEDED")
				return
			}
			log.Printf("create blank project: reserve project slot: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseProjectSlot := func() { _ = limits.Quota.ReleaseProjectSlot(context.Background(), accountID) }

		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(body))); err != nil {
			releaseProjectSlot()
			if err == store.ErrStorageQuotaExceeded {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("create blank project: reserve storage: %v", err)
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
		`, name, kicadVersion, generator, accountID, len(body)).Scan(&projectID)
		if err != nil {
			releaseReservations()
			log.Printf("create blank project: insert project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		hash, err := blobStore.Put(r.Context(), body)
		if err != nil {
			releaseReservations()
			log.Printf("create blank project: store blob: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if _, err := pool.Exec(r.Context(), `UPDATE projects SET source_uri = $1 WHERE id = $2`, store.BlobKey(hash), projectID); err != nil {
			releaseReservations()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("create blank project: update source_uri: %v", err)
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
