// Schematic file endpoints (Phase 3 slice 1, the original planning notes
// "render-only schematic viewer"). A project's .kicad_sch is a second,
// independent file on the same row (sch_uri/sch_bytes/sch_kicad_version/
// sch_generator, migrations/0006_project_kicad_sch.sql), following the
// .kicad_pro column-pair precedent (netclasses.go's loadProjectPro/
// saveProjectPro) rather than source_uri's WS/revision-backed path -- this
// slice is read-only (no editing, no undo, no multi-client sync), so a
// plain reserve->put->update->release-old sequence on an ordinary HTTP
// request is the whole write path, and a plain HTTP GET returning JSON is
// the whole read path. No WS/session protocol surface is touched here.
package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schview"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

type schematicResponse struct {
	HasSchematic bool               `json:"has_schematic"`
	KicadVersion string             `json:"kicad_version,omitempty"`
	Generator    string             `json:"generator,omitempty"`
	WriteAccess  bool               `json:"write_access"`
	Schematic    *schview.Schematic `json:"schematic,omitempty"`
}

// loadProjectSchematic loads projectID's associated .kicad_sch, or reports
// hadFile=false if it has none yet -- mirrors loadProjectPro's discipline
// in netclasses.go: a mere GET never materializes anything, and a project
// with no schematic is a normal, expected state, not an error.
func loadProjectSchematic(ctx context.Context, pool *pgxpool.Pool, blobStore *store.BlobStore, projectID string) (sch *schview.Schematic, kicadVersion, generator string, hadFile bool, err error) {
	var schURI, ver, gen *string
	if err := pool.QueryRow(ctx, `SELECT sch_uri, sch_kicad_version, sch_generator FROM projects WHERE id = $1`, projectID).
		Scan(&schURI, &ver, &gen); err != nil {
		return nil, "", "", false, err
	}
	if schURI == nil || *schURI == "" {
		return nil, "", "", false, nil
	}
	if ver != nil {
		kicadVersion = *ver
	}
	if gen != nil {
		generator = *gen
	}

	hash, ok := store.ParseBlobKey(*schURI)
	if !ok {
		return nil, "", "", false, errors.New("schematic: malformed sch_uri")
	}
	data, err := blobStore.Get(ctx, hash)
	if err != nil {
		return nil, "", "", false, err
	}
	doc, err := schview.ParseSource(ctx, string(data))
	if err != nil {
		return nil, "", "", false, err
	}
	sch, err = schview.Extract(doc)
	if err != nil {
		return nil, "", "", false, err
	}
	return sch, kicadVersion, generator, true, nil
}

// handleGetSchematic is read-only and never writes a blob: a project that
// has no .kicad_sch yet is reported as such (has_schematic: false, no
// Schematic payload), not silently materialized on a mere GET -- same rule
// as handleGetNetClasses in netclasses.go.
func handleGetSchematic(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service) http.HandlerFunc {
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

		sch, kicadVersion, generator, hadFile, err := loadProjectSchematic(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("get schematic: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, schematicResponse{
			HasSchematic: hadFile,
			KicadVersion: kicadVersion,
			Generator:    generator,
			WriteAccess:  hadFile && kicad.IsSupportedSchematicVersion(kicadVersion),
			Schematic:    sch,
		})
	}
}

type uploadSchematicResponse struct {
	KicadVersion string `json:"kicad_version"`
	Generator    string `json:"generator"`
	WriteAccess  bool   `json:"write_access"`
}

// handleUploadSchematic parses and stores a project's .kicad_sch, mirroring
// handleUpload's guards (size cap via kicad.MaxSourceBytes, parse timeout,
// version allowlist affects only write_access, never rejects ingest
// outright per docs/architecture/kicad-format-and-parsing.md's version-support
// rule extended to schematics) but saveProjectPro's
// reserve->put->update->release-old sequence (this is an existing
// project's second file, not a new project, so there is no project-slot
// reservation here). A schematic that cannot be serialized back
// byte-for-byte is rejected outright -- T-1's discipline
// (docs/architecture/kicad-format-and-parsing.md's "The core guarantee:
// byte-exact round-trip"), extended to .kicad_sch, is a precondition
// for ever storing one, not just a later test.
//
// schRegistry.evict is called on success (Phase 3 slice 2): a re-upload
// while a live authoring WS session for the old file is cached would
// otherwise leave that session's in-memory doc silently stale against the
// new sch_uri this call just wrote -- the next WS connect must re-load
// from the freshly uploaded blob, not resume the old cached session.
func handleUploadSchematic(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits, schRegistry *SchematicRegistry) http.HandlerFunc {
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
		if !limits.allowUpload(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, kicad.MaxSourceBytes)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "UPLOAD_TOO_LARGE", http.StatusRequestEntityTooLarge)
			return
		}

		parseCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		doc, err := schview.ParseSource(parseCtx, string(body))
		if err != nil {
			http.Error(w, "UNSUPPORTED_FILE: "+err.Error(), http.StatusBadRequest)
			return
		}
		if out := kicad.Serialize(doc); out != string(body) {
			http.Error(w, "UNSUPPORTED_FILE: round-trip mismatch", http.StatusBadRequest)
			return
		}
		// Fails loudly rather than storing an unreadable schematic: a file
		// this package cannot even extract symbols/wires from must not
		// become the project's new current blob.
		if _, err := schview.Extract(doc); err != nil {
			http.Error(w, "UNSUPPORTED_FILE: "+err.Error(), http.StatusBadRequest)
			return
		}

		kicadVersion, generator := sourceMeta(doc)

		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(body))); err != nil {
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("reserve storage (schematic): %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseNew := func() { _ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(body))) }

		hash, err := blobStore.Put(r.Context(), body)
		if err != nil {
			releaseNew()
			log.Printf("store schematic: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		var prevURI *string
		var prevBytes int64
		if err := pool.QueryRow(r.Context(), `SELECT sch_uri, sch_bytes FROM projects WHERE id = $1`, projectID).
			Scan(&prevURI, &prevBytes); err != nil {
			releaseNew()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("read prior schematic: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if _, err := pool.Exec(r.Context(),
			`UPDATE projects SET sch_uri = $1, sch_bytes = $2, sch_kicad_version = $3, sch_generator = $4 WHERE id = $5`,
			store.BlobKey(hash), len(body), kicadVersion, generator, projectID); err != nil {
			releaseNew()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("update sch_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if prevURI != nil && *prevURI != "" {
			if prevHash, ok := store.ParseBlobKey(*prevURI); ok {
				_ = blobStore.Release(r.Context(), prevHash)
			}
			_ = limits.Quota.ReleaseStorage(r.Context(), accountID, prevBytes)
		}
		schRegistry.evict(projectID)

		writeJSON(w, http.StatusCreated, uploadSchematicResponse{
			KicadVersion: kicadVersion,
			Generator:    generator,
			WriteAccess:  kicad.IsSupportedSchematicVersion(kicadVersion),
		})
	}
}

// handleCreateBlankSchematic is handleUploadSchematic's "start from
// nothing" counterpart (mirroring handleCreateBlankProject's own relation
// to handleUpload on the PCB side): an existing project with no .kicad_sch
// yet gets one generated from kicad.NewBlankSchematic instead of an
// uploaded file, going through the identical reserve->put->update storage
// sequence handleUploadSchematic already uses. Fails (409) if the project
// already has a schematic -- this endpoint is only for the empty-state "no
// schematic yet" case SchematicViewer.tsx shows; overwriting an existing
// schematic, blank or not, is what re-upload is for, and doing it silently
// here would be a real data-loss risk this project's own non-negotiables
// (never overwrite without the user's own explicit act) are built to
// prevent.
func handleCreateBlankSchematic(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits, schRegistry *SchematicRegistry) http.HandlerFunc {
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
		if !limits.allowUpload(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		var existingURI *string
		if err := pool.QueryRow(r.Context(), `SELECT sch_uri FROM projects WHERE id = $1`, projectID).Scan(&existingURI); err != nil {
			log.Printf("create blank schematic: reading existing sch_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if existingURI != nil && *existingURI != "" {
			writeError(w, http.StatusConflict, "SCHEMATIC_ALREADY_EXISTS")
			return
		}

		doc, err := kicad.NewBlankSchematic(r.Context())
		if err != nil {
			log.Printf("create blank schematic: NewBlankSchematic: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		body := []byte(kicad.Serialize(doc))
		kicadVersion, generator := sourceMeta(doc)

		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(body))); err != nil {
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("create blank schematic: reserve storage: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseNew := func() { _ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(body))) }

		hash, err := blobStore.Put(r.Context(), body)
		if err != nil {
			releaseNew()
			log.Printf("store blank schematic: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if _, err := pool.Exec(r.Context(),
			`UPDATE projects SET sch_uri = $1, sch_bytes = $2, sch_kicad_version = $3, sch_generator = $4 WHERE id = $5`,
			store.BlobKey(hash), len(body), kicadVersion, generator, projectID); err != nil {
			releaseNew()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("update sch_uri (blank): %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		schRegistry.evict(projectID)

		writeJSON(w, http.StatusCreated, uploadSchematicResponse{
			KicadVersion: kicadVersion,
			Generator:    generator,
			WriteAccess:  kicad.IsSupportedSchematicVersion(kicadVersion),
		})
	}
}

// handleSaveSchematic triggers a non-destructive save of a project's live
// in-memory schematic authoring session (Phase 3 slice 2), the schematic
// counterpart of handleSave: reserve quota -> put a new content-addressed
// blob -> verify by reading it back and re-parsing -> update sch_uri/
// sch_bytes -> release the old blob. Unlike handleSave, there is no
// separate revisions table (this slice's own disclosed, narrower scope --
// see migration 0007_schematic_session.sql's own comment): the project row
// itself IS the one current checkpoint, same model the original upload
// path (handleUploadSchematic) already established.
//
// Requires a live schsession.Session to already exist for this project
// (SchematicRegistry.routerFor, itself requiring a schematic to have been
// uploaded at least once) -- a project that has never had a schematic
// connected over WS at least once returns 404, the same "nothing to save
// yet" signal handleSave's own routerFor failure path gives on the board
// side.
func handleSaveSchematic(pool *pgxpool.Pool, blobStore *store.BlobStore, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		router, err := schRegistry.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("save schematic: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		sess := router.Session()
		serialized, docVersion := sess.Snapshot()
		data := []byte(serialized)

		if err := limits.Quota.ReserveStorage(r.Context(), accountID, int64(len(data))); err != nil {
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("reserve storage (schematic save): %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseNewReservation := func() { _ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(data))) }

		hash, err := blobStore.Put(r.Context(), data)
		if err != nil {
			releaseNewReservation()
			log.Printf("store schematic revision blob: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		written, err := blobStore.Get(r.Context(), hash)
		if err != nil || string(written) != serialized {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("schematic save verify failed (read-back mismatch): %v", err)
			writeJSON(w, http.StatusConflict, map[string]any{"type": "ERROR", "code": "SAVE_VERIFY_FAILED", "fatal": false})
			return
		}
		if _, err := schview.ParseSource(r.Context(), string(written)); err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("schematic save verify failed (re-parse): %v", err)
			writeJSON(w, http.StatusConflict, map[string]any{"type": "ERROR", "code": "SAVE_VERIFY_FAILED", "fatal": false})
			return
		}

		var prevURI *string
		var prevBytes int64
		if err := pool.QueryRow(r.Context(), `SELECT sch_uri, sch_bytes FROM projects WHERE id = $1`, projectID).
			Scan(&prevURI, &prevBytes); err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("read prior schematic (save): %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if _, err := pool.Exec(r.Context(),
			`UPDATE projects SET sch_uri = $1, sch_bytes = $2 WHERE id = $3`,
			store.BlobKey(hash), len(data), projectID); err != nil {
			_ = blobStore.Release(context.Background(), hash)
			releaseNewReservation()
			log.Printf("update sch_uri (save): %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if prevURI != nil && *prevURI != "" {
			if prevHash, ok := store.ParseBlobKey(*prevURI); ok {
				_ = blobStore.Release(r.Context(), prevHash)
			}
			_ = limits.Quota.ReleaseStorage(r.Context(), accountID, prevBytes)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"type": "SAVED", "uri": store.BlobKey(hash), "doc_version": docVersion,
		})
	}
}
