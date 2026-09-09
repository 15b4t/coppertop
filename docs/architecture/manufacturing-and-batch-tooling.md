# Manufacturing Output and Batch Tooling

**Part of the `docs/architecture.md` topical set.** Covers `backend/internal/batch` (the `kicad-cli`
sandbox) and `backend/cmd/server/manufacturing_export.go` / `manufacturing_readiness.go`. Checked
against real code on 2026-09-09 — the pre-flight readiness gate count in particular is corrected here
(6, not 5) against what earlier docs said.

## Why this is allowed to exist at all

CLAUDE.md's Non-negotiable #1 is "no Rust, no WASM, no C++ bindings, no cgo" — pure Go backend. That
does **not** prohibit invoking `kicad-cli` as an arm's-length OS subprocess: `exec.CommandContext`,
argv in, files/stdout/exit-code out, process exits. It prohibits *linking* a C++ library into the Go
binary or compiling anything to WASM. Every manufacturing feature in this codebase goes through this
one subprocess boundary — `internal/batch` — never a direct C/C++ call.

## The sandbox: two KiCad builds, not one

`internal/batch.Sandbox` (`batch.go`) is a fixed-size worker pool (`NewSandbox(builds []KiCadBuild,
workDir string, poolSize int, timeout time.Duration, memoryLimitKB int)`) that execs `kicad-cli`
inside a scratch directory per job, wiped between jobs, never touching a canonical stored file
directly (the caller always passes serialized-in-memory bytes as `Input`).

**Two registered `KiCadBuild`s, not one, because they can't be the same build:**

- A **bare-process build (KiCad 7.0.11)**, installed at the OS package level, process-isolated only
  (`ulimit`-style limits, no container). Handles the plain export operations:
  `OpPCBExportSVG`, `OpPCBExportGerbers`, `OpPCBExportDrill`, `OpPCBExportPosition`,
  `OpPCBExportFabDrawing`.
- A **Docker-backed build (`kicad/kicad:9.0`, the official image)**, run via `docker run --rm -v
  <scratch>:/work -w /work kicad/kicad:9.0 kicad-cli ...` (`KiCadBuild.DockerImage`). This exists
  because **KiCad 7.0.11's `kicad-cli` has no `drc` or `erc` subcommand at all** — not a
  version-skew nuance, a missing feature, found by running the real tool (`kicad-cli pcb --help` /
  `sch --help` against a real 7.0.11 install lists only `pcb export {...}` / `sch export {...}`).
  The 9.0 Docker build handles `OpDRC`, `OpERC`, `OpSchExportNetlist`, `OpSchExportBOM` — real
  container-level isolation (namespace/cgroup, no network, read-only base filesystem outside the
  mounted scratch directory, non-root user), a genuine improvement over the bare-process build's
  weaker isolation.

**A real, load-bearing side effect of this split**: KiCad 7.0.11 also can't even *open*
`small.kicad_pcb` or `large.kicad_pcb` (both real KiCad 9.0-format files — it refuses with "created
with a more recent version"). Only `medium.kicad_pcb` is KiCad-7-era. So two of the corpus's three
tiers depend on the Docker build being available regardless of which operation is requested. This
does not conflict with the parser's own version-pinning discipline (`internal/kicad`'s
`IsSupportedVersion` governs what this platform's *own writer* will risk upgrading in place) — that's
a different, unrelated concern from which `kicad-cli` build can *read* a file for a read-only batch
operation against an ephemeral copy.

**Process-IPC correctness, verified against the real tool, not assumed:**

- `kicad-cli pcb drc` exits `0` regardless of whether violations were found — a clean board and a
  1,760-violation board (`medium.kicad_pcb`, real corpus run) both exit `0`. Only a genuine failure
  (bad input, exits `3`) is non-zero. Every DRC/ERC caller in this codebase (`gateRunDRC`, `gateRunERC`
  in `manufacturing_readiness.go`) treats exit code as crashed-vs-ran only, and reads the JSON body's
  `violations`/`unconnected_items` arrays as the only source of truth for cleanliness.
- The DRC JSON report's per-item entries carry a real `uuid` field, matching this platform's
  UUID-is-identity convention directly — no secondary matching scheme needed to map a violation to an
  on-canvas marker.
- stdout/stderr are drained concurrently (`exec.Cmd.Output()`/`CombinedOutput()`-style handling), not
  sequentially, to avoid a pipe-buffer deadlock on a large DRC report.
- A timeout kills the whole process group, not just the direct child, in case `kicad-cli` spawns its
  own subprocesses.
- There is no progress-streaming API from `kicad-cli` — the whole result arrives at once on process
  exit. Any progress UI can only ever show queued/running/done, never a real percentage.

## Rate limiting

Batch tooling is its own, separate, more expensive rate-limit tier from ordinary WS mutations or
HTTP save/upload requests — `Limits.allowBatch(accountID)`, checked before every DRC/ERC/export/
readiness call. It is deliberately set below the worker pool's total capacity, so a single account
issuing many batch requests can't starve every other account's DRC/export requests. This is a
different cost profile from the per-connection WS mutation limit (cheap, per-gesture) and needs its
own accounting for exactly that reason.

## Manufacturing export — real outputs, real handlers

`backend/cmd/server/manufacturing_export.go`, real exported handlers (verified by reading the file,
not inferred from feature names):

| Output | Handler | Notes |
| --- | --- | --- |
| Gerbers | `handleExportGerbers` | |
| Drill (PTH/NPTH) | `handleExportDrill` | |
| Pick-and-place | `handleExportPosition` | KiCad calls this "position" internally (`pos`) — the handler name reflects that, not the user-facing label. |
| Fabrication-drawing PDF | `handleExportFabDrawing` | |
| BOM | `handleExportBOM` | Derived from schematic symbol fields, requires the `SchematicRegistry`, not the PCB one. |
| Combined package | `handleGenerateManufacturingPackage` | Zips the above together — "Generate package" in the UI. |

Internally, `runDirectoryExport` and `runSingleFilePCBExport` are the shared plumbing these handlers
call into — new export types are new call sites on this existing boundary, not new subprocess-handling
code each time.

**Version-capability routing**: exports route to the version-appropriate build automatically via
`internal/batch`'s registered-operation map (an operation like `OpPCBExportGerbers` is simply absent
from a build's map if that build can't do it, rather than present-but-failing). Worth stating plainly
rather than assuming it generalizes further: export was **originally verified against KiCad 7.0.11 and
the `medium` board only** — the Docker 9.0 build's DRC/ERC/netlist paths have been verified against all
three corpus tiers, but that doesn't automatically mean every export operation has been re-verified at
that same breadth. Treat "verified" claims per-operation, not as a blanket statement.

**Export caching** is architecturally intended to be keyed on `(doc_version, export_type)` — re-running
a 42-second `large`-board export for an unchanged board is exactly the redundancy content-addressed
storage exists to avoid — but whether this is actually wired up as of 2026-09-09 was not independently
re-verified while writing this document; check `manufacturing_export.go` directly before relying on
that claim being implemented rather than just architecturally desirable.

## Pre-flight readiness: 6 gates, not 5

`handleManufacturingReadiness` (`manufacturing_readiness.go`) runs every gate in one response rather
than failing the whole request when one gate can't run (e.g. no schematic uploaded yet). The real
struct, read directly from source:

```go
type readinessResponse struct {
    DRCClean           gateResult `json:"drc_clean"`
    ERCClean           gateResult `json:"erc_clean"`
    FootprintsAssigned gateResult `json:"footprints_assigned"`
    ZonesFilled        gateResult `json:"zones_filled"`
    ZonesDegraded      gateResult `json:"zones_degraded"`
    SchematicPCBInSync gateResult `json:"schematic_pcb_in_sync"`
}
```

That's **six** gates. Some earlier project docs (including this restructure's own source material)
say "5-gate" — that's stale; correct it wherever it's repeated. Each `gateResult` is `"pass"`,
`"fail"`, or `"unknown"` — `"unknown"` covers both "batch tooling unavailable" and "this needs a
schematic that doesn't exist yet," and the response is designed to never silently report "pass" when a
check genuinely couldn't run. Notable design choices inside individual gates:

- `gateZonesFilled` needs no batch invocation at all — it reads `view.ZoneFills` directly off the
  session's already-parsed AST, the same extraction the live WS load path already computes.
- `gateDegradedZones` (ISS-02's Fix 4) reports whether any live copper zone's `CREATE_ZONE` command
  was logged with a `degraded=true` flag (a real, disclosed precision compromise in
  `internal/zonefill`'s fill for that zone — a skipped non-convex hole, or a thermal-relief request
  that fell back to solid/plain-clearance instead of spoked). A zone that predates this tracking (in
  the originally-uploaded file, or created before the fix shipped) can't be classified — rather than
  silently treating "can't tell" as "pass," the *whole gate* reports `"unknown"` the moment any live
  zone is unclassifiable.
- `gateSyncStatus` reuses the same `computeSyncDiff` the schematic↔PCB sync-preview endpoint already
  uses — this is the same forward-instantiation-only sync mechanism described in
  `architecture/schematic-editor.md`, so this gate inherits that limitation: it detects additions and
  unresolved parts, but the underlying sync mechanism itself still can't detect a schematic deletion
  that should remove a board footprint.

## What's genuinely unclosed

**The actual exit gate for this whole area of work has never been run.** Per `docs/plan/phase_05.md`'s
original success criteria (S5-1/S5-2/S5-3, carried forward into the new Phase 5 plan doc as the
as-built record's own open item): a board designed entirely in this tool has not been fabricated by a
real vendor and confirmed working; the Gerber/drill/pick-and-place/BOM output has not been checked
against a real fab's DFM checker or viewer; and the pre-flight check has not been validated against a
real, deliberately-planted defect (a missing drill file, an unrouted net) to confirm it actually catches
what it's supposed to. Every export operation is verified against real `kicad-cli` output and
real-browser-tested end to end — that is real, substantial verification — but "opens cleanly and looks
right" is not the same claim as "a fab accepted it and the board came back working." Treat this as a
genuinely open, unclosed gap, not a formality still pending sign-off.
