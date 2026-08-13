package main

import (
	"errors"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
)

const (
	batchTimeout       = 30 * time.Second
	batchPoolSize      = 2
	batchMemoryLimitKB = 2_000_000 // 2GB, a placeholder pending real tuning against production hardware
)

// newBatchSandbox detects the real installed kicad-cli and describes
// exactly what this project has verified 7.0.11 can do
// (docs/architecture/phase_02.md Δ3, OQ-15): no drc/erc subcommand at all,
// and it refuses to open a file whose format version exceeds
// medium.kicad_pcb's (20221018) -- confirmed by hand, not guessed. Returns
// nil if no kicad-cli is found on PATH, so a deployment without it degrades
// to "batch tooling unavailable" rather than failing to start; installing a
// second, newer build (for DRC/ERC, docs/plan/phase_02.md OQ-15) means
// adding a second batch.KiCadBuild entry here, no interface change.
func newBatchSandbox(workDir string) *batch.Sandbox {
	path, err := exec.LookPath("kicad-cli")
	if err != nil {
		log.Printf("kicad-cli not found on PATH; batch-tooling endpoints will report unavailable")
		return nil
	}
	build := batch.KiCadBuild{
		Name:       "kicad-7.0.11",
		BinaryPath: path,
		Supports: map[batch.Operation]bool{
			batch.OpPCBExportSVG:     true,
			batch.OpPCBExportGerbers: true,
			batch.OpPCBExportDrill:   true,
		},
		MaxOpenableFormatVersion: 20221018,
	}
	return batch.NewSandbox([]batch.KiCadBuild{build}, workDir, batchPoolSize, batchTimeout, batchMemoryLimitKB)
}

// handleExportSVG runs OpPCBExportSVG against a project's current live
// state and returns the resulting SVG directly. The first real,
// end-to-end-wired batch-tooling endpoint (Δ3) -- proves the sandbox is
// actually reachable from the API, not just unit-tested in isolation.
// Gerbers/drill follow the identical shape and are deferred to whichever
// phase actually needs them wired to an endpoint (Phase 5's manufacturing
// export, R-MFG-1) rather than added speculatively now.
func handleExportSVG(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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
			log.Printf("export svg: parsing kicad_version %q: %v", kicadVersionStr, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		router, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("export svg: loading project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		serialized, _ := router.Session().Snapshot()

		// --layers is only passed when explicitly requested: this
		// package has only verified its behavior with a real, non-empty
		// layer list (batch_test.go), not what an explicit empty string
		// does versus omitting the flag entirely, so omitting is the safe
		// default rather than guessing they're equivalent.
		var extraArgs []string
		if layers := r.URL.Query().Get("layers"); layers != "" {
			extraArgs = []string{"--layers", layers}
		}

		result, err := sandbox.Run(r.Context(), batch.Request{
			Operation:         batch.OpPCBExportSVG,
			InputFilename:     "board.kicad_pcb",
			Input:             []byte(serialized),
			FileFormatVersion: fileFormatVersion,
			ExtraArgs:         extraArgs,
		})
		if err != nil {
			switch {
			case errors.Is(err, batch.ErrFileVersionTooNew):
				writeError(w, http.StatusUnprocessableEntity, "KICAD_VERSION_TOO_NEW_FOR_SANDBOX")
			case errors.Is(err, batch.ErrUnsupportedOperation):
				writeError(w, http.StatusNotImplemented, "OPERATION_NOT_SUPPORTED")
			default:
				log.Printf("export svg: Run: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
			return
		}
		if result.TimedOut {
			writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
			return
		}
		if result.ExitCode != 0 {
			log.Printf("export svg: kicad-cli exited %d: %s", result.ExitCode, result.Stderr)
			writeError(w, http.StatusBadGateway, "BATCH_FAILED")
			return
		}
		svg, ok := result.OutputFiles["board.svg"]
		if !ok {
			log.Printf("export svg: no board.svg in output files (%d files returned)", len(result.OutputFiles))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write(svg)
	}
}
