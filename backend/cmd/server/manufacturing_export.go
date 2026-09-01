package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

// zipFiles packages a batch job's directory-shaped OutputFiles (Gerbers,
// drill -- multiple real files, unlike SVG's single one) into one .zip byte
// slice. Sorted by name first so the same job produces byte-identical zip
// output on repeat calls -- Go map iteration order is randomized, and
// otherwise two runs of the same export would differ for no reason a user
// could explain.
func zipFiles(files map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		fw, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// runDirectoryExport is the shared shape behind handleExportGerbers and
// handleExportDrill: both are OutputIsDirectory operations (internal/batch/
// args.go) whose real argv shapes and multi-file output were already
// verified against a real board (batch_test.go's
// TestPCBExportGerbersAgainstRealBoard/TestPCBExportDrillAgainstRealBoard)
// well before either had an HTTP endpoint -- this wires that already-tested
// mechanism, the same "follow the identical shape" deferral
// handleExportSVG's own doc comment named for exactly this (Phase 5's
// R-MFG-1, MVP v2 §4.1's Phase A checklist).
func runDirectoryExport(
	w http.ResponseWriter, r *http.Request,
	sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits,
	op batch.Operation, logLabel, zipFilename string,
) {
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
	if sandbox == nil {
		writeError(w, http.StatusServiceUnavailable, "BATCH_TOOLING_UNAVAILABLE")
		return
	}
	if !limits.allowBatch(accountID) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}

	var kicadVersionStr string
	if err := pool.QueryRow(r.Context(),
		`SELECT kicad_version FROM projects WHERE id = $1`, projectID,
	).Scan(&kicadVersionStr); err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	fileFormatVersion, err := strconv.Atoi(kicadVersionStr)
	if err != nil {
		log.Printf("%s: parsing kicad_version %q: %v", logLabel, kicadVersionStr, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	router, err := reg.routerFor(r.Context(), projectID)
	if err != nil {
		log.Printf("%s: loading project %s: %v", logLabel, projectID, err)
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	serialized, _ := router.Session().Snapshot()

	result, err := sandbox.Run(r.Context(), batch.Request{
		Operation:         op,
		InputFilename:     "board.kicad_pcb",
		Input:             []byte(serialized),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		switch {
		case errors.Is(err, batch.ErrFileVersionTooNew):
			writeError(w, http.StatusUnprocessableEntity, "KICAD_VERSION_TOO_NEW_FOR_SANDBOX")
		case errors.Is(err, batch.ErrUnsupportedOperation):
			writeError(w, http.StatusNotImplemented, "OPERATION_NOT_SUPPORTED")
		default:
			log.Printf("%s: Run: %v", logLabel, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
		}
		return
	}
	if result.TimedOut {
		writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
		return
	}
	if result.ExitCode != 0 {
		log.Printf("%s: kicad-cli exited %d: %s", logLabel, result.ExitCode, result.Stderr)
		writeError(w, http.StatusBadGateway, "BATCH_FAILED")
		return
	}
	if len(result.OutputFiles) == 0 {
		log.Printf("%s: no output files produced", logLabel)
		writeError(w, http.StatusBadGateway, "BATCH_FAILED")
		return
	}

	zipped, err := zipFiles(result.OutputFiles)
	if err != nil {
		log.Printf("%s: zipping output: %v", logLabel, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+zipFilename+`"`)
	_, _ = w.Write(zipped)
}

// handleExportGerbers runs OpPCBExportGerbers against a project's current
// live state and returns every produced layer file zipped together.
func handleExportGerbers(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runDirectoryExport(w, r, sandbox, pool, reg, authSvc, limits, batch.OpPCBExportGerbers, "export gerbers", "gerbers.zip")
	}
}

// handleExportDrill runs OpPCBExportDrill against a project's current live
// state and returns every produced drill file zipped together.
func handleExportDrill(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runDirectoryExport(w, r, sandbox, pool, reg, authSvc, limits, batch.OpPCBExportDrill, "export drill", "drill.zip")
	}
}

// runSingleFilePCBExport is runDirectoryExport's single-output-file
// counterpart (Track 2.1/2.3, tmp/planning/
// architecture_and_ai_feature_build_checklist.md): both new PCB exports
// (position, fab drawing) produce exactly one real file, the same shape
// handleExportSVG already established inline before Gerbers/Drill's shared
// helper existed -- factored out here since this is now the third call site
// of that same shape, not the first.
func runSingleFilePCBExport(
	w http.ResponseWriter, r *http.Request,
	sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits,
	op batch.Operation, logLabel, outputFilename, contentType string,
) {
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
	if sandbox == nil {
		writeError(w, http.StatusServiceUnavailable, "BATCH_TOOLING_UNAVAILABLE")
		return
	}
	if !limits.allowBatch(accountID) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
		return
	}

	var kicadVersionStr string
	if err := pool.QueryRow(r.Context(),
		`SELECT kicad_version FROM projects WHERE id = $1`, projectID,
	).Scan(&kicadVersionStr); err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	fileFormatVersion, err := strconv.Atoi(kicadVersionStr)
	if err != nil {
		log.Printf("%s: parsing kicad_version %q: %v", logLabel, kicadVersionStr, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	router, err := reg.routerFor(r.Context(), projectID)
	if err != nil {
		log.Printf("%s: loading project %s: %v", logLabel, projectID, err)
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	serialized, _ := router.Session().Snapshot()

	result, err := sandbox.Run(r.Context(), batch.Request{
		Operation:         op,
		InputFilename:     "board.kicad_pcb",
		Input:             []byte(serialized),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		writeBatchRunError(w, logLabel, err)
		return
	}
	if result.TimedOut {
		writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
		return
	}
	if result.ExitCode != 0 {
		log.Printf("%s: kicad-cli exited %d: %s", logLabel, result.ExitCode, result.Stderr)
		writeError(w, http.StatusBadGateway, "BATCH_FAILED")
		return
	}
	file, ok := result.OutputFiles["board"+filepath.Ext(outputFilename)]
	if !ok {
		log.Printf("%s: no board%s in output files (%d files returned)", logLabel, filepath.Ext(outputFilename), len(result.OutputFiles))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+outputFilename+`"`)
	_, _ = w.Write(file)
}

// handleExportPosition runs OpPCBExportPosition (pick-and-place) against a
// project's current live state and returns the real CSV file.
func handleExportPosition(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runSingleFilePCBExport(w, r, sandbox, pool, reg, authSvc, limits, batch.OpPCBExportPosition, "export position", "position.csv", "text/csv")
	}
}

// handleExportFabDrawing runs OpPCBExportFabDrawing against a project's
// current live state and returns the real PDF file.
func handleExportFabDrawing(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		runSingleFilePCBExport(w, r, sandbox, pool, reg, authSvc, limits, batch.OpPCBExportFabDrawing, "export fab drawing", "fab-drawing.pdf", "application/pdf")
	}
}

// handleExportBOM runs OpSchExportBOM against a project's current live
// schematic session (schRegistry, not the PCB registry -- a BOM is a
// schematic-side artifact, same "reads from the schematic" precedent
// handleNetlist/handleERC already established) and returns the real CSV
// file. A project with no schematic yet gets an honest NO_SCHEMATIC error
// (schematicFileFormatVersion, netlist.go), never a silent empty file.
func handleExportBOM(sandbox *batch.Sandbox, pool *pgxpool.Pool, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
		if sandbox == nil {
			writeError(w, http.StatusServiceUnavailable, "BATCH_TOOLING_UNAVAILABLE")
			return
		}
		if !limits.allowBatch(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		fileFormatVersion, ok := schematicFileFormatVersion(w, r, pool, projectID)
		if !ok {
			return
		}

		router, err := schRegistry.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("export bom: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serialized, _ := router.Session().Snapshot()

		result, err := sandbox.Run(r.Context(), batch.Request{
			Operation:         batch.OpSchExportBOM,
			InputFilename:     "schematic.kicad_sch",
			Input:             []byte(serialized),
			FileFormatVersion: fileFormatVersion,
		})
		if err != nil {
			writeBatchRunError(w, "export bom", err)
			return
		}
		if result.TimedOut {
			writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
			return
		}
		if result.ExitCode != 0 {
			log.Printf("export bom: kicad-cli exited %d: %s", result.ExitCode, result.Stderr)
			writeError(w, http.StatusBadGateway, "BATCH_FAILED")
			return
		}
		bom, ok := result.OutputFiles["schematic.csv"]
		if !ok {
			log.Printf("export bom: no schematic.csv in output files (%d files returned)", len(result.OutputFiles))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", `attachment; filename="bom.csv"`)
		_, _ = w.Write(bom)
	}
}
