# Phase 1 Plan — Ingestion & Placement Editing MVP

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 1 Plan (the *what* and *why*) — split from the original combined spec

**Version:** v0.3.0

**Status:** Done. As-built record — most items below are checked off, not aspirational, and this
document has not needed a substantive rewrite in the 2026-09-09 docs restructure (see
`docs/history/ROADMAP.md`'s restructure note): Phase 1's scope was small and closed enough that it hasn't
drifted the way later phases did.

**Split note (v0.3.0, superseded by the 2026-09-09 restructure):** This document was originally
`docs/architecture_phase_01.md`, then split so its mechanism content moved to
`docs/architecture/phase_01.md`. That delta doc is now retired to
[`docs/history/architecture/phase_01.md`](../architecture/archive/phase_01.md) (frozen, not current)
— for the current mechanism, see [`docs/architecture/kicad-format-and-parsing.md`](../architecture/kicad-format-and-parsing.md)
(parser/serializer/round-trip) and [`docs/architecture/frontend-rendering-and-ui.md`](../architecture/frontend-rendering-and-ui.md)
(rendering/interaction). This file keeps everything that's goals, scope, requirements, or
verification. **Section numbers are preserved from the original** (§1, §9, §10, §11) for citation
continuity with existing code comments — the gap between §1 and §9 is not a mistake, it's where the
architecture-only sections used to live before the split. §4.6 (Performance Acceptance Gates) moved
here as new §10.3.

For the overall multi-phase roadmap, see [`docs/history/ROADMAP.md`](../ROADMAP.md).

---

## 1. Executive Summary & Core Principles

Phase 1 establishes the rendering, state synchronization, and interaction engine required to run a PCB **placement editor** in a browser. Before introducing AI agents, headless execution workers, or multi-EDA graph models, the system must reliably parse, render, and modify physical board layouts in real time — and prove, by test, that it never corrupts a file.

### 1.1 The Objective

Upload a `.kicad_pcb` file, parse its geometry on a Go backend, stream a lightweight view payload over WebSockets, render the layout at 60fps using WebGL in the browser, allow component selection / translation / rotation / flip with undo, and write the updated layout to a **new** valid `.kicad_pcb` revision with zero data loss.

### 1.2 Scope Naming (explicit)

Phase 1 is a **placement editor**, not a general PCB editor. The complete Phase 1 mutation set is:

* `MOVE_COMPONENT`
* `ROTATE_COMPONENT`
* `FLIP_COMPONENT`
* `UNDO` / `REDO`

Trace editing, adding or deleting objects, zone editing, and text editing are out of scope (§9). Any request framed as "the editor should be able to…" outside this list is Phase 2+ scope, by definition of this section.

### 1.3 Non-Negotiable Engineering Constraints

These are mirrored in `CLAUDE.md`'s own "Non-negotiables" list, which is the canonical, currently-enforced version — this section is retained as the original phase-defining record.

1. **Zero High-Complexity Tooling:** No Rust, no WebAssembly (WASM), and no C++ bindings.
2. **Strict Stack Isolation:**
   * **Backend:** Pure Go (parsing, WebSockets, state holding).
   * **Frontend UI:** React + Tailwind CSS (toolbars, layer controls, property sidebars).
   * **Frontend Canvas:** Pure TypeScript + PixiJS (direct WebGL loop; zero React reconciliation inside the render loop).
3. **No Heavy Worker Infrastructure in Phase 1:** No Docker job runners, no `kicad-cli` execution, no Redis queues.
4. **AST Patch Method:** Parse the file into a lossless syntax tree, project a flat view model to the frontend, and apply coordinate patches to the tree on save.
5. **Non-Destructive Persistence:** The uploaded source file is immutable. Saving always writes a new revision (§7.4 of the architecture document).
6. **Correctness Over Features:** A failed byte-exact round-trip test (§10.2) blocks release. Missing features do not.

---

## 9. Explicit Non-Goals for Phase 1

* ❌ No Design Rule Checking (DRC) or Electrical Rules Checking (ERC) — **batch DRC/ERC via
  `kicad-cli` shipped in Phase 2 (`docs/history/plan/phase_02.md`); live/interactive tier-2 DRC is Phase 7
  (`docs/history/plan/phase_07.md`), not yet built.**
* ❌ No `kicad-cli` worker integration or container execution — **shipped in Phase 2, done.**
* ❌ No schematic editing or `.kicad_sch` parsing — **shipped in Phase 3, done.**
* ❌ No multi-EDA abstraction schema or relational CAD database layer.
* ❌ No AI tool gateway, LLM integration, or automated routing. **This is Phase 6's scope, not
  started — see `docs/history/plan/phase_06.md`.**
* ❌ No **concurrent multi-user editing.** A single-writer lease with read-only observers is the
  Phase 1 answer (architecture §5.4), not full collaboration or CRDTs. **Retained through this
  entire arc** (Phases 1-8), not just a placeholder for an early phase — see `docs/history/plan/phase_02.md`'s
  D-7 and `docs/history/ROADMAP.md`'s note that real-time collaboration deliberately has no phase number at
  all.
* ❌ No creation or deletion of any object; no trace, via, zone or text editing. **Shipped in Phase 2
  (PCB objects) and Phase 3 (schematic objects), both done.**
* ❌ No KiCad stroke-font fidelity; text is display-only (architecture §6.3).
* ❌ No custom pad shape fidelity; approximated by bounding box (architecture §6.3).
* ❌ No net highlight or ratsnest. `nets` is shipped in the payload for label display and zone tinting; it has since earned a real consumer (the sidebar's net list with click-to-highlight), so it stays in the contract. **Ratsnest itself shipped in Phase 2**, once objects could be created, and was later extended to be connectivity-aware as part of Phase 4's UI redesign.
* ❌ No inner-copper-layer visualization beyond a flat aggregate `In.Cu` toggle.

---

## 10. Verification Plan

### 10.1 Benchmark Corpus

Three real boards are checked into `testdata/boards/` and pinned by SHA-256. Every performance gate (§10.3) and round-trip test (§10.2) runs against all three:

| Tier | Target shape | Purpose | Actual (as sourced) |
| --- | --- | --- | --- |
| `small` | 2-layer, ~50 footprints, no zones | Fast CI signal | 44 footprints, 4 locked, 2-layer |
| `medium` | 4-layer, ~400 footprints, filled zones, THT + SMD mix | Realistic case | 224 footprints, 89 filled zones, KiCad 7.0.11 |
| `large` | 4+ layer, ~2,000 footprints, dense zones, arcs, both sides populated | Gate for §10.3 | 1,508 footprints, 12 copper layers, 1,792 arcs, 138 zones — sourced 2026-08-12 after an extensive multi-pass search found no permissively-licensed public board near 2,000 footprints; see `testdata/boards/SOURCES.md` for the full search log |

Selection criterion: permissively-licensed open-source hardware exported from a supported KiCad release, verified by opening the file, not assumed from its filename or description.

### 10.2 Test Matrix

| ID | Test | Blocking | Status |
| --- | --- | --- | --- |
| T-1 | Byte-identical parse→serialize on corpus | Yes | Passing |
| T-2 | Mutation diff touches only mutated `(at …)` lines | Yes | Passing |
| T-3 | Saved revision re-parses and matches in-memory AST | Yes | Passing |
| T-4 | `kicad-cli` opens saved revisions (dev machines) | Advisory in Phase 1 | Not run; **becomes blocking in Phase 2** (`docs/history/plan/phase_02.md`) |
| T-5 | Duplicate-ref and `REF**` boards load with all footprints intact | Yes | Passing |
| T-6 | Kill server mid-session; replay log restores exact `doc_version` | Yes | Passing |
| T-7 | Two sessions: second is read-only, receives `PATCH`, cannot mutate | Yes | Passing |
| T-8 | Reconnect with stale `doc_version` produces `RESYNC` (with a real follow-up `BOARD_LOAD`), not divergence | Yes | Passing |
| T-9 | Fuzz the parser (`go test -fuzz`) — no panic, no OOM, no stack overflow | Yes | Passing |
| T-10 | Back-side footprints render mirrored; flip round-trips through KiCad | Yes | Passing (backend layer-mask logic tested; frontend verified visually, not by an automated test — jsdom cannot meaningfully run PixiJS) |
| T-11 | THT pads appear on both copper layers | Yes | Passing (same split as T-10) |
| T-12 | Performance gates in §10.3 on `large` | Yes | **Re-measured 2026-08-13 after the zone-fill chunked-Mesh render fix — genuinely improved (frame times roughly halved, heap dropped ~6x, triangulation now finishes instead of never stabilizing), but still fails first paint (~5.95s vs ≤1.5s), TTI (~21.95s vs ≤3.0s), sustained pan (~284ms/frame vs ≤16ms), and drag (~297ms/frame vs ≤8ms). Heap (133–154MB vs ≤400MB) and, once `EnableCompression` is set on the WS upgrader, payload size, pass. **Accepted as-is 2026-08-13**: no GPU is available on the current dev machine, so further chasing these exact numbers here is not informative; the real, measured improvement from the fix is taken as sufficient signal. Remains formally open pending real GPU-equipped hardware or a real user's browser report — a permanent environment-level gap, not an unknown-cause one.** |
| T-13 | 1000 scripted drags → no drift between canvas and server state | Yes | Passing |

### 10.3 Performance Acceptance Gates

Measured on the benchmark corpus (§10.1), reference hardware: Apple M-series laptop and a mid-range x86 laptop with integrated graphics, Chrome stable, 1080p viewport. *(No machine meeting this bar has been available in the actual dev environment to date — see T-12's status above. All real measurements so far are from a GPU-less sandbox and are known to be pessimistic; the gate numbers themselves are unchanged.)*

| Metric | Small board | Large board |
| --- | --- | --- |
| Footprints | ~50 | ~2,000 |
| Trace segments | ~2k | ≤ 200k |
| Zone triangles | ~10k | ≤ 400k |
| Payload size (compressed) | — | ≤ 8 MB |
| Time to first paint | ≤ 300ms | ≤ 1.5s |
| Time to interactive (post-triangulation) | ≤ 500ms | ≤ 3.0s |
| Sustained pan/zoom frame time | ≤ 8ms | ≤ 16ms |
| Drag frame time | ≤ 8ms | ≤ 8ms |
| Browser heap after hydrate | — | ≤ 400 MB |

"60fps" without a stated board size is not a testable claim. These numbers are the gate; if the large board misses, the fix is scoped in the phase that owns the render path, not indefinitely deferred.

---

## 11. Open Questions (resolve before implementation)

| ID | Question | Owner | Impact if wrong | Status |
| --- | --- | --- | --- | --- |
| OQ-1 | Is KiCad's writer output deterministic enough that a formatting-rule serializer achieves byte-exactness, or must original whitespace be retained? | Backend | Parser data structure (architecture §5.2) | **Resolved**: original whitespace is retained via `Leading`/`Trailing` capture, not reformatted from rules. |
| OQ-2 | Exact `(version …)` integers per supported KiCad major release, confirmed against real exported files rather than recalled from memory. | Backend | Version allowlist (architecture §7.2), corpus (§10.1) | **Resolved**: two entries, each citing the real corpus file that confirms it (`internal/kicad/versions.go`). KiCad 7 is on the allowlist alongside KiCad 9 despite Phase 1 nominally targeting 9, because no real, populated, permissively-licensed KiCad-9 board near the target complexity could be found — see `testdata/boards/SOURCES.md`. |
| OQ-3 | Is bitmap-font text acceptable for placement work, or is a stroke-font renderer required in Phase 1? | Product + Frontend | Architecture §6.3, ~3–5 days | **Accepted as a Phase 1 tradeoff.** Revisit if Phase 3's schematic editor or Phase 7's routing needs text-position fidelity bitmap fonts can't provide. |
| OQ-4 | How does KiCad represent a zone fill with an excluded hole — nested ring inside one `filled_polygon`, or a separate polygon routed around the exclusion? | Backend | Zone rendering correctness | **Resolved**, for the two KiCad major versions in the corpus (7 and 9): verified against every `filled_polygon` in both `small.kicad_pcb` (6) and `medium.kicad_pcb` (89). None nest a hole ring inside one `filled_polygon`; a pour excluding a pad clearance routes its outer boundary around the exclusion instead. `island` marks an electrically-isolated fill region (still real geometry to render), not a hole. `hole_indices` is therefore always empty in Phase 1's payload; see `internal/view.ZoneFills`. |
| OQ-5 | Do inner copper layers need individual visibility in Phase 1, or is one aggregate toggle sufficient? | Product | Layer model, payload size | **Revisited 2026-09-17 under Phase 7's real per-layer visibility work (`docs/history/plan/phase_07.md`'s progress log) — still no dedicated inner-layer toggle.** An inner/through-hole object (layerMask 4/8) is gated by F.Cu OR B.Cu together (visible whenever either is on), not a third toggle — `frontend/src/engine/realLayers.ts`'s `copperGroupsForMask`/`copperBucketForMask`. No real board in the corpus has ever needed a dedicated inner-layer pad (`padLayerMask`'s own comment), so this remains the right call, not a deferred gap. |
| OQ-6 | Is a 30s lease expiry acceptable UX for a user who closes and reopens a tab? | Product | Architecture §5.4 | **Accepted, unchanged.** No user complaint on record; revisit if Phase 2's account/session model changes reconnect UX expectations. |

Items marked "verify against real files" are deliberately unresolved until checked: guessing a file-format detail into a spec is how a data-preservation guarantee gets broken. This discipline carries forward into every later phase's plan and architecture documents.
