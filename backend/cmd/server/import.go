package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/convert"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
)

// importInputFilenames gives internal/convert.Sandbox.Convert a real
// extension per format (pcbnew's plugin type is passed explicitly, so this
// isn't load-bearing for correctness, verified during manual testing --
// it's here so a Docker-side error message naming the file looks like a
// real one of that format, not "board.json" for an Altium upload).
// Populated only for formats convert.IsSupportedFormat actually accepts.
var importInputFilenames = map[convert.Format]string{
	convert.FormatEasyEDA: "board.json",
}

// fidelityReport is what an import actually verified, built from the
// converted board's own real structure (internal/view.Project's counts and
// ingest Warnings) -- not a list of per-item pcbnew plugin warnings, which
// this pipeline has no way to obtain (internal/convert's own doc comment:
// PCB_IO_MGR.Load's Python binding exposes no textual-reporter parameter).
// Disclosed as such in Notes rather than fabricating detail this pipeline
// cannot actually provide.
type fidelityReport struct {
	ConvertingKicadVersion string         `json:"converting_kicad_version"`
	Footprints             int            `json:"footprints"`
	Traces                 int            `json:"traces"`
	Arcs                   int            `json:"arcs"`
	Vias                   int            `json:"vias"`
	Zones                  int            `json:"zones"`
	Nets                   int            `json:"nets"`
	Warnings               []view.Warning `json:"warnings"`
	Notes                  []string       `json:"notes"`
}

// buildFidelityReport takes root/nt separately from meta because
// view.Project does not populate board-level trace/via/arc/zone counts
// itself -- verified directly (its own doc comment: the zone_fill buffers
// "are built by the caller"; a real check against the converted board's
// 358 real (segment ...) nodes confirmed meta.Buffers comes back empty).
// Those instead come from view.Traces/Vias/Arcs/ZoneFills (buffers.go),
// the same functions ws/router.go itself calls to build BOARD_LOAD's
// binary frames.
func buildFidelityReport(convertingKicadVersion string, root kicad.Node, nt *kicad.NetTable, meta view.BoardLoadMeta) fidelityReport {
	traces, _ := view.Traces(root, nt)
	vias, _ := view.Vias(root, nt)
	report := fidelityReport{
		ConvertingKicadVersion: convertingKicadVersion,
		Footprints:             len(meta.Footprints),
		Nets:                   len(meta.Nets),
		Traces:                 len(traces) / 7,              // stride 7, view.RoleTraces
		Arcs:                   len(view.Arcs(root, nt)) / 8, // stride 8, view.RoleArcs
		Vias:                   len(vias) / 6,                // stride 6, view.RoleVias
		Zones:                  len(view.ZoneFills(root, nt)),
		Warnings:               meta.Warnings,
		Notes: []string{
			"Per-item conversion warnings from KiCad's own importer are not available through this pipeline -- verify the board visually and re-run DRC before manufacturing.",
		},
	}
	if report.Warnings == nil {
		report.Warnings = []view.Warning{}
	}
	return report
}

type importResponse struct {
	ID             string         `json:"id"`
	KicadVersion   string         `json:"kicad_version"`
	Generator      string         `json:"generator"`
	WriteAccess    bool           `json:"write_access"`
	ImportFormat   string         `json:"import_format"`
	FidelityReport fidelityReport `json:"fidelity_report"`
}

// handleImport creates a new project from a foreign-CAD-format file (MVP v2
// Pillar 2, cross-platform import): converts it to a real .kicad_pcb via
// internal/convert, then follows handleUpload's own storage shape exactly
// with one addition -- the original foreign file is also stored, read-only,
// separately from source_uri (migration 0008's import_source_uri), never
// touched again after this handler returns, the same "never overwrite the
// uploaded source file" guarantee source_uri itself gets (CLAUDE.md
// non-negotiable #2) extended to cover the pre-conversion original too.
// Once created, this project is indistinguishable from any other to every
// other endpoint (routerFor, save, DRC, export all read source_uri, which
// is always a real, parseable .kicad_pcb by the time this handler commits).
func handleImport(pool *pgxpool.Pool, blobStore *store.BlobStore, convertSandbox *convert.Sandbox, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if convertSandbox == nil {
			writeError(w, http.StatusServiceUnavailable, "IMPORT_UNAVAILABLE")
			return
		}
		if !limits.allowUpload(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		format := convert.Format(r.URL.Query().Get("format"))
		inputFilename, ok := importInputFilenames[format]
		if !ok {
			writeError(w, http.StatusBadRequest, "UNSUPPORTED_IMPORT_FORMAT")
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, kicad.MaxSourceBytes)
		originalBody, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "UPLOAD_TOO_LARGE", http.StatusRequestEntityTooLarge)
			return
		}

		convertCtx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		converted, err := convertSandbox.Convert(convertCtx, format, inputFilename, originalBody)
		if err != nil {
			log.Printf("import: Convert: %v", err)
			writeError(w, http.StatusUnprocessableEntity, "IMPORT_CONVERSION_FAILED")
			return
		}

		parseCtx, parseCancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer parseCancel()
		doc, err := kicad.ParseAsPCB(parseCtx, string(converted))
		if err != nil {
			// A converted file that our own parser rejects is this
			// pipeline's bug, not the user's -- pcbnew's Save(KICAD_SEXP)
			// is supposed to always produce something internal/kicad can
			// read.
			log.Printf("import: converted output failed to parse: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		kicadVersion, generator := sourceMeta(doc)
		nt := kicad.BuildNetTable(doc.Root())
		meta, _ := view.Project(doc, nt)
		report := buildFidelityReport(generator+" "+kicadVersion, doc.Root(), nt, meta)

		if err := limits.Quota.ReserveProjectSlot(r.Context(), accountID); err != nil {
			if errors.Is(err, store.ErrProjectCountExceeded) {
				writeError(w, http.StatusForbidden, "PROJECT_COUNT_LIMIT_EXCEEDED")
				return
			}
			log.Printf("import: reserve project slot: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseProjectSlot := func() { _ = limits.Quota.ReleaseProjectSlot(context.Background(), accountID) }

		totalBytes := int64(len(originalBody) + len(converted))
		if err := limits.Quota.ReserveStorage(r.Context(), accountID, totalBytes); err != nil {
			releaseProjectSlot()
			if errors.Is(err, store.ErrStorageQuotaExceeded) {
				writeError(w, http.StatusRequestEntityTooLarge, "STORAGE_QUOTA_EXCEEDED")
				return
			}
			log.Printf("import: reserve storage: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		releaseReservations := func() {
			releaseProjectSlot()
			_ = limits.Quota.ReleaseStorage(context.Background(), accountID, totalBytes)
		}

		reportBytes, err := json.Marshal(report)
		if err != nil {
			releaseReservations()
			log.Printf("import: marshaling fidelity report: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		var projectID string
		err = pool.QueryRow(r.Context(), `
			INSERT INTO projects (
				name, source_uri, kicad_version, generator, account_id, source_bytes,
				import_format, import_source_bytes, import_fidelity_report
			)
			VALUES ($1, '', $2, $3, $4, $5, $6, $7, $8)
			RETURNING id
		`, projectNameOr(r, "imported-board"), kicadVersion, generator, accountID, len(converted),
			string(format), len(originalBody), json.RawMessage(reportBytes)).Scan(&projectID)
		if err != nil {
			releaseReservations()
			log.Printf("import: insert project: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		convertedHash, err := blobStore.Put(r.Context(), converted)
		if err != nil {
			releaseReservations()
			log.Printf("import: store converted board: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		originalHash, err := blobStore.Put(r.Context(), originalBody)
		if err != nil {
			releaseReservations()
			_ = blobStore.Release(context.Background(), convertedHash)
			log.Printf("import: store original file: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		if _, err := pool.Exec(r.Context(),
			`UPDATE projects SET source_uri = $1, import_source_uri = $2 WHERE id = $3`,
			store.BlobKey(convertedHash), store.BlobKey(originalHash), projectID,
		); err != nil {
			releaseReservations()
			_ = blobStore.Release(context.Background(), convertedHash)
			_ = blobStore.Release(context.Background(), originalHash)
			log.Printf("import: update source_uri/import_source_uri: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		writeJSON(w, http.StatusCreated, importResponse{
			ID:             projectID,
			KicadVersion:   kicadVersion,
			Generator:      generator,
			WriteAccess:    kicad.IsSupportedVersion(kicadVersion),
			ImportFormat:   string(format),
			FidelityReport: report,
		})
	}
}
