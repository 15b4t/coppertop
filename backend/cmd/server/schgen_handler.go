// POST /api/projects/{id}/schematic/generate-from-pcb: a one-time
// reverse-netlist bootstrap (internal/schgen) for a project that has a PCB
// but no schematic yet -- the dashboard's "New project" flow always
// creates both together now (frontend/src/ui/ProjectDashboard.tsx's
// "Start with schematic" option), but a project created PCB-first (a bare
// upload, or internal/convert's cross-platform import) has real footprint/
// net data with no schematic representation of it at all until this
// endpoint runs. Mirrors handleCreateBlankSchematic's exact
// reserve->put->update->release-old->evict sequence -- this is a variant
// of "create a schematic for a project that doesn't have one yet," not a
// new persistence shape.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/schgen"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// generateSchematicResponse is uploadSchematicResponse's shape plus
// schgen's own fidelity-report equivalent -- what was resolved to a real
// symbol vs. left as a generic placeholder, per footprint, so nothing
// about the generated result is silently uncertain (same discipline as
// cmd/server/import.go's fidelityReport for cross-platform PCB import).
type generateSchematicResponse struct {
	KicadVersion string        `json:"kicad_version"`
	Generator    string        `json:"generator"`
	WriteAccess  bool          `json:"write_access"`
	Report       schgen.Report `json:"report"`
}

func handleGenerateSchematicFromPCB(pool *pgxpool.Pool, blobStore *store.BlobStore, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits, schRegistry *SchematicRegistry) http.HandlerFunc {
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
			log.Printf("generate schematic from pcb: reading existing sch_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if existingURI != nil && *existingURI != "" {
			writeError(w, http.StatusConflict, "SCHEMATIC_ALREADY_EXISTS")
			return
		}

		pcbRouter, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("generate schematic from pcb: loading board for project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		doc, report, err := schgen.Generate(r.Context(), pcbRouter.Session().Doc.Root(), projectID)
		if err != nil {
			log.Printf("generate schematic from pcb: schgen.Generate: %v", err)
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
			log.Printf("generate schematic from pcb: reserve storage: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseNew := func() { _ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(body))) }

		hash, err := blobStore.Put(r.Context(), body)
		if err != nil {
			releaseNew()
			log.Printf("generate schematic from pcb: store: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		if _, err := pool.Exec(r.Context(),
			`UPDATE projects SET sch_uri = $1, sch_bytes = $2, sch_kicad_version = $3, sch_generator = $4 WHERE id = $5`,
			store.BlobKey(hash), len(body), kicadVersion, generator, projectID); err != nil {
			releaseNew()
			_ = blobStore.Release(context.Background(), hash)
			log.Printf("generate schematic from pcb: update sch_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		schRegistry.evict(projectID)

		writeJSON(w, http.StatusCreated, generateSchematicResponse{
			KicadVersion: kicadVersion,
			Generator:    generator,
			WriteAccess:  kicad.IsSupportedSchematicVersion(kicadVersion),
			Report:       report,
		})
	}
}
