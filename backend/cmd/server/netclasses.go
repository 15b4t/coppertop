// Net-class / design-rules "model" editing (docs/history/plan/phase_02.md §2.1,
// the first real use of a project's associated .kicad_pro -- see
// docs/architecture/storage-and-revisions.md's multi-file project-directory
// model, narrowly scoped here to what
// unblocks this one feature; see migrations/0005_project_kicad_pro.sql for
// the disclosed scope this leaves out). Deliberately NOT part of the
// session/WS object-lifecycle protocol or its undo/redo stack: a
// project's .kicad_pro is a separate file with its own package
// (internal/kicadpro), edited here as a plain, immediately-persisted HTTP
// resource, the same way project rename/archive already are -- not an AST
// mutation inside an open PCB editing session.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicadpro"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

type netClassesResponse struct {
	HasProjectFile    bool                       `json:"has_project_file"`
	Classes           []kicadpro.NetClass        `json:"classes"`
	Patterns          []kicadpro.NetClassPattern `json:"patterns"`
	TrackWidthPresets []float64                  `json:"track_width_presets"`
	ViaPresets        []kicadpro.ViaPreset       `json:"via_presets"`
}

func buildNetClassesResponse(doc *kicadpro.Document, hadFile bool) (netClassesResponse, error) {
	rawClasses, err := kicadpro.NetClasses(doc)
	if err != nil {
		return netClassesResponse{}, err
	}
	classes := make([]kicadpro.NetClass, len(rawClasses))
	for i, c := range rawClasses {
		classes[i] = kicadpro.ToNetClass(c)
	}

	rawPatterns, err := kicadpro.NetClassPatterns(doc)
	if err != nil {
		return netClassesResponse{}, err
	}
	patterns := make([]kicadpro.NetClassPattern, len(rawPatterns))
	for i, p := range rawPatterns {
		patterns[i] = kicadpro.ToNetClassPattern(p)
	}

	widths, err := kicadpro.TrackWidthPresets(doc)
	if err != nil {
		return netClassesResponse{}, err
	}
	vias, err := kicadpro.ViaPresets(doc)
	if err != nil {
		return netClassesResponse{}, err
	}

	return netClassesResponse{
		HasProjectFile:    hadFile,
		Classes:           classes,
		Patterns:          patterns,
		TrackWidthPresets: widths,
		ViaPresets:        vias,
	}, nil
}

// loadProjectPro loads projectID's associated .kicad_pro, or a fresh blank
// one (kicadpro.NewBlankProject) if it has none yet -- hadFile reports
// which, so callers that only read (GET) can avoid ever writing a blob for
// a project that has never had one.
func loadProjectPro(ctx context.Context, pool *pgxpool.Pool, blobStore *store.BlobStore, projectID string) (doc *kicadpro.Document, hadFile bool, err error) {
	var name string
	var proURI *string
	if err := pool.QueryRow(ctx, `SELECT name, pro_uri FROM projects WHERE id = $1`, projectID).Scan(&name, &proURI); err != nil {
		return nil, false, err
	}
	if proURI == nil || *proURI == "" {
		doc, err := kicadpro.NewBlankProject(name + ".kicad_pro")
		return doc, false, err
	}
	hash, ok := store.ParseBlobKey(*proURI)
	if !ok {
		return nil, false, errors.New("netclasses: malformed pro_uri")
	}
	data, err := blobStore.Get(ctx, hash)
	if err != nil {
		return nil, false, err
	}
	doc, err = kicadpro.Parse(data)
	if err != nil {
		return nil, false, err
	}
	return doc, true, nil
}

// saveProjectPro serializes doc and makes it projectID's new current
// .kicad_pro blob, mirroring handleSave's checkpoint-replace discipline:
// reserve the new size before writing, release the old blob/quota (if any)
// only after the new one is safely recorded.
func saveProjectPro(ctx context.Context, pool *pgxpool.Pool, blobStore *store.BlobStore, limits *Limits, accountID, projectID string, doc *kicadpro.Document) error {
	out, err := kicadpro.Serialize(doc)
	if err != nil {
		return err
	}

	if err := limits.Quota.ReserveStorage(ctx, accountID, int64(len(out))); err != nil {
		return err
	}
	releaseNew := func() { _ = limits.Quota.ReleaseStorage(context.Background(), accountID, int64(len(out))) }

	hash, err := blobStore.Put(ctx, out)
	if err != nil {
		releaseNew()
		return err
	}

	var prevURI *string
	var prevBytes int64
	if err := pool.QueryRow(ctx, `SELECT pro_uri, pro_bytes FROM projects WHERE id = $1`, projectID).Scan(&prevURI, &prevBytes); err != nil {
		releaseNew()
		_ = blobStore.Release(context.Background(), hash)
		return err
	}

	if _, err := pool.Exec(ctx, `UPDATE projects SET pro_uri = $1, pro_bytes = $2 WHERE id = $3`,
		store.BlobKey(hash), len(out), projectID); err != nil {
		releaseNew()
		_ = blobStore.Release(context.Background(), hash)
		return err
	}

	if prevURI != nil && *prevURI != "" {
		if prevHash, ok := store.ParseBlobKey(*prevURI); ok {
			_ = blobStore.Release(ctx, prevHash)
		}
		_ = limits.Quota.ReleaseStorage(ctx, accountID, prevBytes)
	}
	return nil
}

// handleGetNetClasses is read-only and never writes a blob: a project that
// has no .kicad_pro yet is reported as such (has_project_file: false) with
// empty lists, not silently materialized on a mere GET.
func handleGetNetClasses(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service) http.HandlerFunc {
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

		doc, hadFile, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("get net classes: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		resp, err := buildNetClassesResponse(doc, hadFile)
		if err != nil {
			log.Printf("get net classes: building response for %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

type createNetClassRequest struct {
	Name   string             `json:"name"`
	Fields map[string]float64 `json:"fields"`
}

func handleCreateNetClass(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		var req createNetClassRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
			return
		}

		doc, _, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("create net class: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := kicadpro.AddNetClass(doc, req.Name, req.Fields); err != nil {
			respondNetClassError(w, err)
			return
		}
		finishNetClassWrite(w, r, pool, blobStore, limits, accountID, projectID, doc)
	}
}

type editNetClassRequest struct {
	Clearance        *float64 `json:"clearance,omitempty"`
	TrackWidth       *float64 `json:"track_width,omitempty"`
	ViaDiameter      *float64 `json:"via_diameter,omitempty"`
	ViaDrill         *float64 `json:"via_drill,omitempty"`
	MicroviaDiameter *float64 `json:"microvia_diameter,omitempty"`
	MicroviaDrill    *float64 `json:"microvia_drill,omitempty"`
	DiffPairWidth    *float64 `json:"diff_pair_width,omitempty"`
	DiffPairGap      *float64 `json:"diff_pair_gap,omitempty"`
	DiffPairViaGap   *float64 `json:"diff_pair_via_gap,omitempty"`
	BusWidth         *float64 `json:"bus_width,omitempty"`
	WireWidth        *float64 `json:"wire_width,omitempty"`
}

// asFields flattens the request's provided (non-nil) pointers into the
// path->value pairs kicadpro.SetNetClassField expects, one call per
// provided field so every unset field is left completely untouched.
func (r editNetClassRequest) asFields() map[string]float64 {
	out := map[string]float64{}
	set := func(name string, v *float64) {
		if v != nil {
			out[name] = *v
		}
	}
	set("clearance", r.Clearance)
	set("track_width", r.TrackWidth)
	set("via_diameter", r.ViaDiameter)
	set("via_drill", r.ViaDrill)
	set("microvia_diameter", r.MicroviaDiameter)
	set("microvia_drill", r.MicroviaDrill)
	set("diff_pair_width", r.DiffPairWidth)
	set("diff_pair_gap", r.DiffPairGap)
	set("diff_pair_via_gap", r.DiffPairViaGap)
	set("bus_width", r.BusWidth)
	set("wire_width", r.WireWidth)
	return out
}

func handleEditNetClass(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
		name := r.PathValue("name")

		var req editNetClassRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
			return
		}

		doc, _, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("edit net class: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		for field, value := range req.asFields() {
			if err := kicadpro.SetNetClassField(doc, name, field, value); err != nil {
				respondNetClassError(w, err)
				return
			}
		}
		finishNetClassWrite(w, r, pool, blobStore, limits, accountID, projectID, doc)
	}
}

func handleDeleteNetClass(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
		name := r.PathValue("name")

		doc, _, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("delete net class: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := kicadpro.RemoveNetClass(doc, name); err != nil {
			respondNetClassError(w, err)
			return
		}
		finishNetClassWrite(w, r, pool, blobStore, limits, accountID, projectID, doc)
	}
}

type createPatternRequest struct {
	NetClass string `json:"netclass"`
	Pattern  string `json:"pattern"`
}

func handleCreateNetClassPattern(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		var req createPatternRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
			return
		}

		doc, _, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("create net class pattern: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := kicadpro.AddNetClassPattern(doc, req.NetClass, req.Pattern); err != nil {
			respondNetClassError(w, err)
			return
		}
		finishNetClassWrite(w, r, pool, blobStore, limits, accountID, projectID, doc)
	}
}

func handleDeleteNetClassPattern(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
		index, err := strconv.Atoi(r.PathValue("index"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
			return
		}

		doc, _, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("delete net class pattern: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if err := kicadpro.RemoveNetClassPatternAt(doc, index); err != nil {
			respondNetClassError(w, err)
			return
		}
		finishNetClassWrite(w, r, pool, blobStore, limits, accountID, projectID, doc)
	}
}

type setPresetsRequest struct {
	TrackWidths []float64            `json:"track_widths,omitempty"`
	ViaPresets  []kicadpro.ViaPreset `json:"via_presets,omitempty"`
}

// handleSetDesignRulePresets replaces the track-width and/or via-size
// preset lists wholesale (kicadpro.SetTrackWidthPresets/SetViaPresets) --
// these are anonymous, positional lists with no per-entry identity to
// preserve, matching how KiCad's own Board Setup dialog saves this grid as
// one unit. Either list is optional per request so the client can update
// just one without resending the other.
func handleSetDesignRulePresets(pool *pgxpool.Pool, blobStore *store.BlobStore, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		var req setPresetsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
			return
		}

		doc, _, err := loadProjectPro(r.Context(), pool, blobStore, projectID)
		if err != nil {
			log.Printf("set design rule presets: loading %s: %v", projectID, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if req.TrackWidths != nil {
			if err := kicadpro.SetTrackWidthPresets(doc, req.TrackWidths); err != nil {
				log.Printf("set track width presets: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		}
		if req.ViaPresets != nil {
			if err := kicadpro.SetViaPresets(doc, req.ViaPresets); err != nil {
				log.Printf("set via presets: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
				return
			}
		}
		finishNetClassWrite(w, r, pool, blobStore, limits, accountID, projectID, doc)
	}
}

// finishNetClassWrite is the common tail of every mutating handler above:
// persist doc as the project's new .kicad_pro and respond with the
// resulting full current state.
func finishNetClassWrite(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, blobStore *store.BlobStore, limits *Limits, accountID, projectID string, doc *kicadpro.Document) {
	if err := saveProjectPro(r.Context(), pool, blobStore, limits, accountID, projectID, doc); err != nil {
		if errors.Is(err, store.ErrStorageQuotaExceeded) {
			writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
			return
		}
		log.Printf("net classes: saving .kicad_pro for %s: %v", projectID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	resp, err := buildNetClassesResponse(doc, true)
	if err != nil {
		log.Printf("net classes: building response for %s: %v", projectID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func respondNetClassError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, kicadpro.ErrNetClassNotFound):
		writeError(w, http.StatusNotFound, "NET_CLASS_NOT_FOUND")
	case errors.Is(err, kicadpro.ErrNetClassExists):
		writeError(w, http.StatusConflict, "NET_CLASS_EXISTS")
	case errors.Is(err, kicadpro.ErrPatternIndexOutOfRange):
		writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
	case errors.Is(err, kicadpro.ErrNetClassFieldUnknown):
		writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
	default:
		writeError(w, http.StatusBadRequest, "INVALID_PARAMS")
	}
}
