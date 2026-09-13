package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/convert"
)

const (
	// batchTimeout is one Sandbox-wide wall-clock limit covering every
	// operation, including DRC: a real DRC run against the large corpus
	// board has been measured (see
	// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
	// two KiCad builds, not one", 2026-08-14)
	// at ~42s, so 30s would have clipped it -- 90s is real, measured
	// evidence plus margin, not a guessed number.
	batchTimeout       = 90 * time.Second
	batchPoolSize      = 2
	batchMemoryLimitKB = 2_000_000 // 2GB, a placeholder pending real tuning against production hardware
)

// newBatchSandbox detects the real installed kicad-cli 7.0.11 (exports) and,
// if Docker is available, the kicad/kicad:9.0 image (DRC/ERC -- 7.0.11 has
// no such subcommand at all, and refuses to open a file whose format
// version exceeds medium.kicad_pcb's -- see
// docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox: two
// KiCad builds, not one", resolved 2026-08-14). Both facts confirmed by hand, never guessed. Either
// build being absent degrades gracefully: a deployment with only 7.0.11
// still serves exports with DRC reporting unavailable, and vice versa --
// selectBuild's own per-operation matching (internal/batch) already handles
// "no configured build supports this op" without any caller-side branching
// here.
func newBatchSandbox(workDir string) *batch.Sandbox {
	var builds []batch.KiCadBuild
	if path, err := exec.LookPath("kicad-cli"); err == nil {
		builds = append(builds, batch.KiCadBuild{
			Name:       "kicad-7.0.11",
			BinaryPath: path,
			Supports: map[batch.Operation]bool{
				batch.OpPCBExportSVG:        true,
				batch.OpPCBExportGerbers:    true,
				batch.OpPCBExportDrill:      true,
				batch.OpPCBExportPosition:   true,
				batch.OpPCBExportFabDrawing: true,
			},
			MaxOpenableFormatVersion: 20221018,
		})
	} else {
		log.Printf("kicad-cli not found on PATH; export endpoints will report unavailable")
	}
	if dockerKiCad9Available() {
		builds = append(builds, batch.KiCadBuild{
			Name:        "kicad-9.0-docker",
			DockerImage: "kicad/kicad:9.0",
			Supports: map[batch.Operation]bool{
				batch.OpDRC:              true,
				batch.OpERC:              true,
				batch.OpSchExportNetlist: true,
				// sch export bom is a KiCad 9.0+ subcommand -- 7.0.11's own
				// "sch export" subcommand list has no "bom" at all (see
				// internal/batch's OpSchExportBOM doc comment), so unlike
				// pos/fab-drawing this one cannot be registered under the
				// 7.0.11 build above at any format version.
				batch.OpSchExportBOM: true,
			},
			MaxOpenableFormatVersion: 20241229,
		})
	} else {
		log.Printf("docker / kicad/kicad:9.0 image not available; DRC/ERC endpoints will report unavailable")
	}
	if path := kicad10CLIPath(); path != "" {
		// Verified 2026-08-31: this build's own real drc/erc/export/upgrade
		// subcommands were exercised directly (not assumed from the version
		// number) while adding KiCad-10 support to internal/kicad's own
		// parser -- see internal/kicad/versions.go's "20260206" entry and
		// internal/session's/internal/schsession's kicad10_write_verify_test.go.
		// Registered ahead of the Docker 9.0 build in this list only for
		// readability; selectBuild's own priority (highest
		// MaxOpenableFormatVersion wins among candidates that support the
		// op) means this build is preferred over kicad-9.0-docker for every
		// operation both support, once present, matching this package's own
		// stated intent ("once a newer build is registered, it's chosen
		// over an older one"). MaxOpenableFormatVersion uses the
		// schematic-side version (20260306), the higher of this build's two
		// real openable ceilings (pcb: 20260206) -- the same single-ceiling
		// simplification OpSchExportNetlist's own doc comment already
		// discloses for the 7.0.11 build, not a new gap.
		builds = append(builds, batch.KiCadBuild{
			Name:       "kicad-10.0.6-local",
			BinaryPath: path,
			Supports: map[batch.Operation]bool{
				batch.OpPCBExportSVG:        true,
				batch.OpPCBExportGerbers:    true,
				batch.OpPCBExportDrill:      true,
				batch.OpPCBExportPosition:   true,
				batch.OpPCBExportFabDrawing: true,
				batch.OpDRC:                 true,
				batch.OpERC:                 true,
				batch.OpSchExportNetlist:    true,
				batch.OpSchExportBOM:        true,
			},
			MaxOpenableFormatVersion: 20260306,
		})
	}
	if len(builds) == 0 {
		return nil
	}
	return batch.NewSandbox(builds, workDir, batchPoolSize, batchTimeout, batchMemoryLimitKB)
}

// newConvertSandbox mirrors newBatchSandbox's own graceful-degradation
// stance: cross-platform import (MVP v2 Pillar 2) needs pcbnew's Python
// PCB_IO_MGR, verified present only in the kicad/kicad:9.0 Docker image,
// not the locally installed bare kicad-cli 7.0.11 (internal/convert's own
// doc comment) -- so this is Docker-only, and returns nil (import endpoint
// reports unavailable, same shape as batch tooling's own nil-sandbox path)
// when Docker or the image isn't present, rather than failing startup.
func newConvertSandbox(workDir string) *convert.Sandbox {
	if !dockerKiCad9Available() {
		log.Printf("docker / kicad/kicad:9.0 image not available; cross-platform import will report unavailable")
		return nil
	}
	return convert.NewSandbox("kicad/kicad:9.0", workDir, batchPoolSize, batchTimeout, batchMemoryLimitKB)
}

// kicad10CLIPath looks for the real KiCad 10 kicad-cli this dev
// environment's own v10-compatibility work extracted to tmp/kicad10/ (see
// backend/testdata/boards/SOURCES.md's small_v10.kicad_pcb entry) -- not a
// system package, so not on exec.LookPath's PATH, and gitignored, so this
// is an optional local-dev convenience, not a deployment dependency:
// absent, this build is simply not registered, the same graceful
// degradation dockerKiCad9Available's absence already gets. Checked
// relative to this process's CWD at up to two levels up, so it resolves
// the same way whether the caller's CWD is the repo root, backend/ (how
// `cd backend && go run ./cmd/server` is actually invoked), or
// backend/cmd/server/ (`go test`'s own CWD for this package).
func kicad10CLIPath() string {
	for _, rel := range []string{
		"tmp/kicad10/squashfs-root/usr/bin/kicad-cli",
		"../tmp/kicad10/squashfs-root/usr/bin/kicad-cli",
		"../../tmp/kicad10/squashfs-root/usr/bin/kicad-cli",
		"../../../tmp/kicad10/squashfs-root/usr/bin/kicad-cli",
	} {
		if abs, err := filepath.Abs(rel); err == nil {
			if _, statErr := os.Stat(abs); statErr == nil {
				return abs
			}
		}
	}
	return ""
}

// dockerKiCad9Available checks, by real invocation (never assumed), that
// both Docker itself and the kicad/kicad:9.0 image are actually usable in
// this environment -- the same "verify, don't guess" discipline
// internal/batch's own tests already follow.
func dockerKiCad9Available() bool {
	if _, err := exec.LookPath("docker"); err != nil {
		return false
	}
	return exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run() == nil
}

// handleExportSVG runs OpPCBExportSVG against a project's current live
// state and returns the resulting SVG directly. The first real,
// end-to-end-wired batch-tooling endpoint (Δ3) -- proves the sandbox is
// actually reachable from the API, not just unit-tested in isolation.
// Gerbers/drill follow the identical shape and are now wired too
// (manufacturing_export.go's handleExportGerbers/handleExportDrill, Phase
// 5's R-MFG-1) -- both zipped rather than returned as a single file, since
// both are OutputIsDirectory operations producing many real files.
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
