// Netlist + ERC endpoints (Phase 3 slice 4, R-SCH-5/R-SCH-6). Both delegate
// entirely to kicad-cli (architecture/phase_03.md Δ3's decided "delegate,
// don't implement" -- connectivity computation is kicad-cli's own,
// verified by construction rather than by testing an in-house
// implementation against it), mirroring handleDRC's exact shape
// (drc.go) against the schematic's own live session instead of the
// board's.
package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/netlist"
)

// netlistResponse is what handleNetlist returns: the parsed netlist plus
// which KiCad build produced it, same "distinguish unavailable from empty"
// rationale as drcResponse.
type netlistResponse struct {
	BuildUsed  string              `json:"build_used"`
	Components []netlist.Component `json:"components"`
	Nets       []netlist.Net       `json:"nets"`
}

// handleNetlist runs OpSchExportNetlist against a project's current live
// schematic session (the same in-memory snapshot handleSaveSchematic
// reads) and returns the parsed result.
func handleNetlist(sandbox *batch.Sandbox, pool *pgxpool.Pool, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
			log.Printf("netlist: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serialized, _ := router.Session().Snapshot()

		result, err := sandbox.Run(r.Context(), batch.Request{
			Operation:         batch.OpSchExportNetlist,
			InputFilename:     "schematic.kicad_sch",
			Input:             []byte(serialized),
			FileFormatVersion: fileFormatVersion,
		})
		if err != nil {
			writeBatchRunError(w, "netlist", err)
			return
		}
		if result.TimedOut {
			writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
			return
		}
		if result.ExitCode != 0 {
			log.Printf("netlist: kicad-cli exited %d: %s", result.ExitCode, result.Stderr)
			writeError(w, http.StatusBadGateway, "BATCH_FAILED")
			return
		}

		netBytes, ok := result.OutputFiles["schematic.net"]
		if !ok {
			log.Printf("netlist: no schematic.net in output files (%d files returned)", len(result.OutputFiles))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		doc, err := netlist.ParseSource(r.Context(), string(netBytes))
		if err != nil {
			log.Printf("netlist: parsing kicad-cli output: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		nl, err := netlist.Extract(doc)
		if err != nil {
			log.Printf("netlist: extracting: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		writeJSON(w, http.StatusOK, netlistResponse{
			BuildUsed:  result.BuildUsed,
			Components: nl.Components,
			Nets:       nl.Nets,
		})
	}
}

// ercViolationItem/ercViolation/ercRawReport/ercResponse mirror
// drcViolationItem/drcViolation/drcRawReport/drcResponse (drc.go) against
// ERC's own real, differently-shaped report: violations nest per sheet
// (`sheets[].violations`, each sheet carrying its own `uuid_path`) rather
// than one flat top-level array -- verified against a real invocation
// (internal/batch/args.go's own OpERC doc comment), not assumed to match
// DRC's shape just because both are kicad-cli JSON reports.
type ercViolationItem struct {
	Description string `json:"description"`
	UUID        string `json:"uuid"`
	OnCanvas    bool   `json:"on_canvas"`
	Pos         struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"pos"`
}

type ercViolation struct {
	Description string             `json:"description"`
	Severity    string             `json:"severity"`
	Type        string             `json:"type"`
	Items       []ercViolationItem `json:"items"`
}

type ercSheet struct {
	Path       string         `json:"path"`
	UUIDPath   string         `json:"uuid_path"`
	Violations []ercViolation `json:"violations"`
}

type ercRawReport struct {
	KiCadVersion string     `json:"kicad_version"`
	Sheets       []ercSheet `json:"sheets"`
}

type ercResponse struct {
	BuildUsed    string     `json:"build_used"`
	KiCadVersion string     `json:"kicad_version"`
	Sheets       []ercSheet `json:"sheets"`
}

// handleERC runs OpERC against a project's current live schematic session,
// annotating every violation item's on_canvas field against the session's
// live UUID index -- same S2-3-equivalent rationale as handleDRC.
func handleERC(sandbox *batch.Sandbox, pool *pgxpool.Pool, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
			log.Printf("erc: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serialized, _ := router.Session().Snapshot()

		result, err := sandbox.Run(r.Context(), batch.Request{
			Operation:         batch.OpERC,
			InputFilename:     "schematic.kicad_sch",
			Input:             []byte(serialized),
			FileFormatVersion: fileFormatVersion,
		})
		if err != nil {
			writeBatchRunError(w, "erc", err)
			return
		}
		if result.TimedOut {
			writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
			return
		}
		if result.ExitCode != 0 {
			log.Printf("erc: kicad-cli exited %d: %s", result.ExitCode, result.Stderr)
			writeError(w, http.StatusBadGateway, "BATCH_FAILED")
			return
		}

		reportBytes, ok := result.OutputFiles["schematic.json"]
		if !ok {
			log.Printf("erc: no schematic.json in output files (%d files returned)", len(result.OutputFiles))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		var raw ercRawReport
		if err := json.Unmarshal(reportBytes, &raw); err != nil {
			log.Printf("erc: unmarshaling report: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		index := router.Session().Index
		for si := range raw.Sheets {
			for vi := range raw.Sheets[si].Violations {
				for ii := range raw.Sheets[si].Violations[vi].Items {
					item := &raw.Sheets[si].Violations[vi].Items[ii]
					_, item.OnCanvas = index[item.UUID]
				}
			}
		}

		writeJSON(w, http.StatusOK, ercResponse{
			BuildUsed:    result.BuildUsed,
			KiCadVersion: raw.KiCadVersion,
			Sheets:       raw.Sheets,
		})
	}
}

// schematicFileFormatVersion reads and parses a project's sch_kicad_version
// column, writing an appropriate HTTP error and returning ok=false if it's
// missing or malformed (a project with no schematic uploaded yet has
// nothing for netlist/ERC to run against).
func schematicFileFormatVersion(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool, projectID string) (version int, ok bool) {
	var kicadVersionStr *string
	if err := pool.QueryRow(r.Context(),
		`SELECT sch_kicad_version FROM projects WHERE id = $1`, projectID,
	).Scan(&kicadVersionStr); err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return 0, false
	}
	if kicadVersionStr == nil || *kicadVersionStr == "" {
		writeError(w, http.StatusNotFound, "NO_SCHEMATIC")
		return 0, false
	}
	v, err := strconv.Atoi(*kicadVersionStr)
	if err != nil {
		log.Printf("schematicFileFormatVersion: parsing %q: %v", *kicadVersionStr, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return 0, false
	}
	return v, true
}

// writeBatchRunError maps a Sandbox.Run error to the same HTTP responses
// handleDRC's own inline switch already establishes.
func writeBatchRunError(w http.ResponseWriter, op string, err error) {
	switch {
	case errors.Is(err, batch.ErrFileVersionTooNew):
		writeError(w, http.StatusUnprocessableEntity, "KICAD_VERSION_TOO_NEW_FOR_SANDBOX")
	case errors.Is(err, batch.ErrUnsupportedOperation):
		writeError(w, http.StatusNotImplemented, "OPERATION_NOT_SUPPORTED")
	default:
		log.Printf("%s: Run: %v", op, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}
