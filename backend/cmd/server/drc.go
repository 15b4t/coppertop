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
)

// drcViolationItem is one object a DRC violation names, as kicad-cli's own
// real JSON report shapes it (verified 2026-08-14 against kicad/kicad:9.0,
// see docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
// two KiCad builds, not one") -- description, pos,
// and, critically, a real uuid matching this platform's own UUID-is-identity
// convention (docs/architecture/session-and-protocol.md's "The object
// model: UUID is identity, `ref` is a label").
type drcViolationItem struct {
	Description string `json:"description"`
	UUID        string `json:"uuid"`
	OnCanvas    bool   `json:"on_canvas"`
	Pos         struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"pos"`
}

type drcViolation struct {
	Description string             `json:"description"`
	Severity    string             `json:"severity"`
	Type        string             `json:"type"`
	Items       []drcViolationItem `json:"items"`
}

// drcRawReport mirrors kicad-cli's real `pcb drc --format json` output
// shape closely enough to re-marshal it with on_canvas annotations added --
// deliberately not the full schema (there are fields this platform doesn't
// use, e.g. $schema/coordinate_units/date), only what's actually consumed.
type drcRawReport struct {
	KiCadVersion     string         `json:"kicad_version"`
	Violations       []drcViolation `json:"violations"`
	UnconnectedItems []drcViolation `json:"unconnected_items"`
}

// drcResponse is what this endpoint actually returns: the parsed report
// plus which KiCad build produced it, so a client can distinguish "clean
// board" from "DRC unavailable" unambiguously.
type drcResponse struct {
	BuildUsed        string         `json:"build_used"`
	KiCadVersion     string         `json:"kicad_version"`
	Violations       []drcViolation `json:"violations"`
	UnconnectedItems []drcViolation `json:"unconnected_items"`
}

// handleDRC runs OpDRC against a project's current live state (the same
// in-memory snapshot handleExportSVG already uses) and returns a parsed
// report with every violation's items mapped back to this project's live
// UUID index (S2-3's requirement) -- each
// item's on_canvas field is true only if its uuid is still a real node in
// the session's Index right now, so a client can tell a genuine on-canvas
// marker from a report artifact.
//
// OQ-14 (resolved 2026-08-14): kicad-cli's own exit code is 0 whether or
// not violations were found -- it is deliberately NOT used here to decide
// "clean vs. violations found." Only a nonzero exit (a real crash / failed
// load) is treated as failure; violation state comes exclusively from the
// JSON body.
func handleDRC(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		var kicadVersionStr string
		if err := pool.QueryRow(r.Context(),
			`SELECT kicad_version FROM projects WHERE id = $1`, projectID,
		).Scan(&kicadVersionStr); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		fileFormatVersion, err := strconv.Atoi(kicadVersionStr)
		if err != nil {
			log.Printf("drc: parsing kicad_version %q: %v", kicadVersionStr, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		router, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("drc: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serialized, _ := router.Session().Snapshot()

		result, err := sandbox.Run(r.Context(), batch.Request{
			Operation:         batch.OpDRC,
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
				log.Printf("drc: Run: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
			return
		}
		if result.TimedOut {
			writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
			return
		}
		if result.ExitCode != 0 {
			log.Printf("drc: kicad-cli exited %d: %s", result.ExitCode, result.Stderr)
			writeError(w, http.StatusBadGateway, "BATCH_FAILED")
			return
		}

		reportBytes, ok := result.OutputFiles["board.json"]
		if !ok {
			log.Printf("drc: no board.json in output files (%d files returned)", len(result.OutputFiles))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		var raw drcRawReport
		if err := json.Unmarshal(reportBytes, &raw); err != nil {
			log.Printf("drc: unmarshaling report: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		index := router.Session().Index
		annotate := func(violations []drcViolation) {
			for vi := range violations {
				for ii := range violations[vi].Items {
					item := &violations[vi].Items[ii]
					_, item.OnCanvas = index[item.UUID]
				}
			}
		}
		annotate(raw.Violations)
		annotate(raw.UnconnectedItems)

		writeJSON(w, http.StatusOK, drcResponse{
			BuildUsed:        result.BuildUsed,
			KiCadVersion:     raw.KiCadVersion,
			Violations:       raw.Violations,
			UnconnectedItems: raw.UnconnectedItems,
		})
	}
}
