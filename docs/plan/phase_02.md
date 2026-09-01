# Phase 2 Plan — Platform Foundations & PCB Core Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 2 Plan (the *what* and *why*)

**Version:** v0.1.0 (draft for review)

**Status:** Implemented. Platform Foundations (§4.1, 2026-08-13) and the PCB Editor scope (§4.2,
2026-08-14) are both built and tested: the object lifecycle protocol (Δ1 —
`CREATE_TRACE`/`CREATE_VIA`/`CREATE_FOOTPRINT`/`CREATE_ZONE`/`CREATE_GRAPHIC`/`CREATE_TEXT`/
`DELETE_OBJECT`/`EDIT_OBJECT`), the `kicad-cli` sandbox (Δ3 — a bare KiCad 7.0.11 build for export,
plus a Docker-backed KiCad 9.0 build for real DRC/ERC), the hosted footprint library (R-LIB-1/2/4),
ratsnest (Δ4), and both end-of-phase spikes (§8) have all reported — see
`docs/architecture/phase_02.md`'s own Δ1-Δ5 status notes for exactly what's built and cited. A real,
previously-undisclosed bug (a footprint's sub-element UUIDs weren't deterministic on replay, silently
breaking revision-download reconstruction for any board containing a session-created footprint) was
found and fixed 2026-09-01 — see architecture Δ1's own note.

**Disclosed gaps — real, but not blocking this phase's exit**: CSRF protection (architecture Δ5), the
multi-file `project_revisions` manifest (architecture Δ2 — `.kicad_pro` is a single current-state
blob today, not revisioned the way `.kicad_pcb` saves are), R-LIB-3 (per-project local footprint
library), layer stack configuration, curved board-level graphics
(`gr_arc`/`gr_rect`/`gr_circle`), and canvas hit-test/selection for an existing zone. `CREATE_ZONE`'s
fill clears same-layer vias/segments only, not footprint pads (architecture Δ1's own disclosed-gap
note, mitigated by the real DRC panel). **The exit gate (§9) has not been re-run as one literal
end-to-end test since these gaps were catalogued** — its individual sub-criteria (S2-1..S2-7) are
each covered by real, cited tests, but no single test exercises the whole S2-1 user flow in one run.

**Depends on:** Phase 1 (`docs/plan/phase_01.md`), complete.

---

## 1. Purpose

Phase 1 proved the platform can hold a `.kicad_pcb` in a browser without corrupting it, for a fixed
set of three mutations. Phase 2 turns that into a real editor and a real product: accounts and
projects instead of one anonymous upload, arbitrary object creation/deletion instead of three fixed
mutations, and a `kicad-cli` sandbox that every later phase depends on.

Phase 2 deliberately does **not** touch the schematic format or live routing — see §3 for why. It
retires the single largest architectural risk in the whole multi-phase arc (a generic object
lifecycle protocol, replacing Phase 1's three fixed mutations) on the file format the codebase
already understands, and it produces two spikes — real data on `.kicad_sch` and on tier-2 routing
latency — that Phases 3 and 4 are sized from, not guessed.

The positioning this phase serves (see `docs/ROADMAP.md`): an experienced PCB designer should be
able to open an existing KiCad project, meaningfully edit the PCB side of it, run a real DRC pass,
and get a file back that desktop KiCad opens without complaint.

## 2. Success Criteria

Falsifiable gates. Features not on this list do not block this phase's exit.

| ID | Criterion |
| --- | --- |
| **S2-1** | A user signs up, creates a project, uploads a real KiCad project directory, opens the placement editor, places a new footprint from the hosted library, deletes an existing trace, moves a component, saves a revision, downloads the project, and opens it in desktop KiCad with no repair prompt. |
| **S2-2** | Byte-exact round-trip (Phase 1's T-1/T-2/T-3) holds for every new PCB object type this phase introduces — traces, vias, zones, text, graphics, board outline — not just the three Phase 1 mutation types. |
| **S2-3** | `kicad-cli` runs DRC against a real board inside the sandbox and returns a parsed report with at least one violation mapped back to a real on-canvas UUID, on a board seeded with at least one intentional violation. |
| **S2-4** | The `.kicad_sch` spike (§8) produces a real render of a real exported schematic file and a written estimate for Phase 3, with cited evidence, not intuition. |
| **S2-5** | The tier-2 latency spike (§8) produces a real p50/p99 number for a clearance query against the `large` corpus board, with an explicit answer to "client-side or server-side," before Phase 4 is planned in detail. |
| **S2-6** | An account can only ever reach its own projects — verified by a real cross-account access attempt, not just code review. |
| **S2-7** | An upload or save that would exceed an account's storage quota is rejected, with a specific error, *before* any bytes are written or any counter incremented — not after. A batch-tooling request beyond the per-account rate limit gets a defined, distinguishable response, not a generic failure or a silent queue. |

## 3. Decisions Already Taken

Recorded so they are not relitigated by accident. Each can be reopened, but deliberately. IDs are
global across all phase documents — later phases reference these by ID rather than redefining them.

| ID | Decision | Rationale |
| --- | --- | --- |
| **D-1** | **Routing ships in two tiers.** Tier 1 (plain trace drawing, this phase) is a shippable milestone on its own. Tier 2 (live clearance / walkaround, Phase 4) is a **gate** for calling the overall arc complete, not an optional extra. | Tier 1 alone is a visible regression against Flux, which has real-time DRC today — it is a stepping stone, not the destination. |
| **D-4** | **Libraries: platform-hosted first.** This phase ships hosted, versioned, pinned footprint libraries only (symbol libraries are Phase 3's concern, once schematic exists). User-uploaded and git-backed libraries are deferred past this whole arc (`docs/ROADMAP.md`). | Hosted-only removes the first-run empty-library problem without taking on library-resolution complexity (RK-2) before it's needed. |
| **D-6** | **The no-Rust/WASM/C++-bindings ban holds in the browser.** `kicad-cli` runs server-side as a separate OS process, invoked and waited on, never linked into the Go binary — this does not violate CLAUDE.md's non-negotiable #1, and is the mechanism this phase's sandbox uses (architecture §5). | Keeping the ban costs nothing here; the only thing it would buy (tier-3 push-and-shove) is out anyway on licensing grounds (Phase 4's D-2). **Flagged for explicit legal review, not just engineering sign-off**: KiCad is GPLv3, and while arm's-length subprocess invocation is the standard interpretation that avoids triggering GPL's linking/derivative-work provisions, GPLv3's aggregation and network-interaction clauses are a real enough question — especially under a SaaS distribution model — that this should get the same "Legal" ownership as OQ-7 (Phase 3's library redistribution question), not be treated as settled by an engineering rationale alone. **Sequencing decision, 2026-08-14: proceed with engineering/development work now on this rationale; real legal sign-off must land before any public launch or S5-1 (real fabricated board shipped to an external user), not before writing code.** |
| **D-7** | **Single-writer model is retained** even though real-time collaboration is out of scope for this entire arc. | Two browser tabs on one project is the default accident, not an edge case — true in Phase 1, still true once accounts exist. |

## 4. Sub-Scope

Ordered by dependency and risk retirement, not by visible-progress order. Everything here is one
phase; these are groupings within it, not gated sub-phases with their own exit criteria — Phase 2
has one exit gate (§9).

### 4.1 Platform Foundations

**Build and land this subsection's first three items before the object lifecycle protocol below,
not after.** They are what makes it safe to expose any of the rest of this phase to real,
non-dev-stub traffic — without them, every upload is anonymous, unattributable, and unbounded,
which is exactly the storage-growth problem this project's own dev environment already
demonstrates informally (architecture §Δ2, §Δ5). "Real auth fast" is a sequencing decision, not
just a feature to fit in somewhere.

- **Authentication, accounts, sessions, password reset.** Single-user-per-account only (no team
  accounts — see Non-Goals, §10).
- **Per-account storage quotas and rate limiting**, enforced from day one, not added once abuse is
  observed: a storage-bytes-used counter checked *before* accepting an upload or save (S2-7), a
  project-count limit, and a two-tier rate limit (per-connection, already true since Phase 1, plus a
  new per-account limit on uploads/saves/batch-tooling — architecture §Δ5).
- Project management: create, list, rename, delete, duplicate, import, export, archive. A project
  is a KiCad **project directory** (`.kicad_pro` / `.kicad_sch` / `.kicad_pcb` / local libs), not a
  single file — a real change from Phase 1's single-upload model, touching storage, revisions, and
  the whole persistence model (architecture §Δ2, which also fixes two real storage-efficiency
  problems found in Phase 1's current implementation: no deduplication and no delta-based
  revisioning — see that section for the measured evidence).
- Containerized deployment; `kicad-cli` available server-side in a warm worker pool
  (architecture §Δ3).
- **Object lifecycle protocol.** Phase 1 has three mutations that each target an existing object by
  UUID. This phase needs create, delete, and edit for arbitrary object types, with server-assigned
  identity and correct undo across creation. This is the largest single change to the Phase 1
  design and everything else in this phase, and every later phase, sits on it (architecture §Δ1).

### 4.2 PCB Editor

- Tier-1 routing: trace drawing with 45°/90° modes, width from net class, via placement, layer
  switching, segment editing and deletion.
- Object creation and deletion: footprints (from the hosted library), traces, vias, zones, text,
  graphics.
- Board outline editing on `Edge.Cuts`.
- Layer stack configuration; net classes and design rules editing (the rules *model* — the live
  *enforcement* of those rules against a moving trace head is Phase 4).
- Zone drawing and refill — see OQ-3 (§6): resolve delegate-vs-implement before this work starts,
  not during it.
- Batch DRC via `kicad-cli`, with violations mapped back to on-canvas markers by UUID (contingent
  on OQ-4, §6).
- Full undo/redo across all of the above, surviving reconnect.
- Ratsnest display for existing net assignments, updated live on move.

### 4.3 Spikes (see §8)

Two timeboxed spikes, run near the end of this phase once the foundations above exist to spike
against, specifically so Phases 3 and 4 are estimated from real evidence:

- Render one real `.kicad_sch` file faithfully, reusing the Phase 1 lexer/lossless-tree machinery.
- Measure real clearance-query latency against the `large` corpus board, and answer where that
  query should run.

## 5. Functional Requirements

### 5.1 Data Ownership and Fidelity (R-DAT)

- **R-DAT-1** Every project is a valid KiCad project directory at rest. No proprietary intermediate format is the source of truth.
- **R-DAT-2** Byte-exact round-trip (Phase 1 T-1) extends to every new PCB object type this phase introduces, **and to `.kicad_pro`** (OQ-11, resolved 2026-08-14: preservation required, not regeneration — a preserving JSON writer is in scope for this phase). Blocking test.
- **R-DAT-3** Any mutation produces a diff touching only the affected nodes. Blocking test, per object type.
- **R-DAT-4** Non-destructive save is retained: uploads are immutable, saves write new revisions, every revision is re-parsed and verified before it is acknowledged (Phase 1 architecture §7.4).
- **R-DAT-5** Full project export at any revision, as a zip of the real project directory.
- **R-DAT-6** **`kicad-cli` never touches a canonical file.** It rewrites files it operates on. All invocations run against a copy in an ephemeral sandbox; results are parsed and mapped back by UUID. Violating this silently destroys R-DAT-2.
- **R-DAT-7** **Version skew is refused, not resolved.** If the sandbox's KiCad is older than the project's format version, operations are refused rather than allowed to downgrade. If newer, any operation that would upgrade the file in place is refused unless the user explicitly opts in and a revision is written first.
- **R-DAT-8** **Storage is content-addressed and deduplicated.** Two projects, or two revisions of
  the same project, with identical bytes share one stored blob (architecture §Δ2). Per-account
  storage accounting (R-ACC-5) reflects unique bytes actually attributable to the account, not
  naive sum-of-uploads.

### 5.2 Engine Adapter (R-ADP)

The goal is retaining the option to swap the design engine later, without pretending that means more than it does.

- **R-ADP-1** The adapter guarantees a swappable **serialization format and batch toolchain**. It does **not** guarantee a swappable domain model — layers, nets, net classes, footprints and pads are KiCad's concepts and are exposed to the user as such. A generic cross-EDA domain model would produce a lowest-common-denominator abstraction that defeats the native-feel goal, and multi-EDA import is an explicit non-goal (§10) — there is no scenario this would actually serve.
- **R-ADP-2** All KiCad file parsing and serialization lives behind one package boundary (`internal/kicad`, unchanged from Phase 1). No KiCad-specific type crosses into the protocol layer or the frontend.
- **R-ADP-3** All `kicad-cli` invocation lives behind a single batch-tooling interface with a defined operation set (DRC, export — ERC and netlist generation are added in Phase 3).
- **R-ADP-4** Both boundaries are enforced by an automated dependency check in CI, not by convention.

### 5.3 PCB Editing (R-PCB)

- **R-PCB-1** Create, edit, delete: traces, vias, footprints, zones, text, graphics, board outline.
- **R-PCB-2** Trace drawing with 45°/90°/free modes, per-net-class width, mid-draw layer switching with automatic via.
- **R-PCB-3** Selection: single, box, net-wide, same-footprint. Filter by object type.
- **R-PCB-4** Undo/redo across every mutation, surviving reconnect.
- **R-PCB-5** Locked objects are respected for every object type, not just footprints (Phase 1 already respects this for footprints — architecture §5.5).
- **R-PCB-6** Ratsnest display for existing net assignments, updated live on move.
- **R-PCB-7** Net highlight and net-based selection. *(Already satisfied by Phase 1's sidebar net list with click-to-highlight — carries forward unchanged, not new work.)*
- **R-PCB-8** Batch DRC with violations as clickable on-canvas markers.
- **R-PCB-9** Keyboard shortcuts default to KiCad's bindings where a browser does not reserve them. Deviations are documented and remappable.

*(R-PCB-10 onward are reserved for Phase 4's tier-2 routing requirements.)*

### 5.4 Libraries (R-LIB), footprint scope only

- **R-LIB-1** Platform-hosted footprint libraries, seeded from KiCad's standard libraries, versioned and pinned.
- **R-LIB-2** Search across footprints by name, keyword, and field.
- **R-LIB-3** Per-project local footprint library, so a project remains self-contained and portable.
- **R-LIB-4** Missing-footprint state is handled visibly and non-destructively — the project still opens, the gap is shown, nothing is silently substituted.

*(R-LIB-5 onward are reserved for Phase 3's symbol-library requirements.)*

### 5.5 Projects, Accounts, Auth (R-ACC)

- **R-ACC-1** Email/password signup with verification; password reset; session management.
- **R-ACC-2** Project CRUD, plus duplicate, archive, import (KiCad project zip), export.
- **R-ACC-3** Revision history browsing, with diff summary and restore-to-revision.
- **R-ACC-4** Hard tenant isolation: a user can only ever reach their own projects and files. Enforced at the storage layer, not only in handlers.
- **R-ACC-5** Storage quota per account, checked *before* accepting an upload or save (not after),
  and surfaced proactively in the UI rather than only discovered on a rejected upload (S2-7).
- **R-ACC-6** Account deletion with full data removal.
- **R-ACC-7** Single-writer lease retained (D-7), with a clear "open in another tab" UI rather than a confusing read-only state.
- **R-ACC-8** **Two-tier rate limiting**: Phase 1's existing per-connection WS mutation limit
  (20/sec) is unchanged; a new per-account limit covers uploads, saves, and batch-tooling requests,
  with batch-tooling given the tightest limit of the three given its real cost (architecture §Δ3,
  §Δ5) — sized so no single account can exhaust the `kicad-cli` worker pool's capacity.
- **R-ACC-9** Per-account project-count limit, same enforcement shape as R-ACC-5.

## 6. Risks and Open Questions

| ID | Item | Why it matters | Mitigation / Status |
| --- | --- | --- | --- |
| RK-4 | **Zone filling is a real algorithm hiding behind what looks like a checkbox** (clearance, thermal reliefs, island removal). | Implementing it in-house is real algorithmic work; delegating to `kicad-cli` per-fill is far cheaper but makes pours feel slow and modal, which cuts against the "fast" positioning claim. | **Resolved 2026-08-14 (OQ-3): implement in-house.** Accepted as real algorithmic work worth the investment, prioritized over the cheaper delegate path, for the "fast, native-feeling" positioning claim. |
| RK-5 | **`kicad-cli` version coupling.** The sandbox pins one KiCad version; user files span several. | A silent version mismatch on batch DRC/export is exactly the kind of surprise the data-safety principle exists to prevent. | **Confirmed concretely, 2026-08-14, and worse than originally worried**: a real KiCad 7.0.11 install cannot even *open* `small.kicad_pcb` or `large.kicad_pcb` (both KiCad 9.0 format) — outright refuses, not a subtle behavioral difference — and 7.0.11 has no `drc`/`erc` subcommand at all regardless of file version. See OQ-15; R-DAT-7 governs *write* operations only, this risk is now understood to be about which version the batch-tooling sandbox runs, decoupled from `internal/kicad`'s own parser allowlist. |
| OQ-3 | Zone filling: implement in-house, or delegate to `kicad-cli` as a non-interactive operation? | Blocks the zone drawing/refill work in §4.2. | **Resolved 2026-08-14: implement in-house.** |
| OQ-4 | Does `kicad-cli`'s DRC JSON report carry object UUIDs? If not, mapping violations to canvas markers needs another mechanism. | Blocks R-PCB-8. | **Resolved 2026-08-14, via OQ-15's `kicad/kicad:9.0` Docker image.** Yes: each violation's `items[]` entry carries a real `uuid` (plus `description` and `pos`), verified against a real 1,760-violation DRC run on `medium.kicad_pcb`. Direct UUID lookup against the existing `Index`, no secondary matching needed. |
| OQ-9 *(new)* | What does "a copy in an ephemeral sandbox" (R-DAT-6) cost in latency for a batch DRC call on the `large` board? Does it change the ≤10s batch-DRC-to-markers gate (§7)? | Determines whether R-PCB-8 needs async job UX (spinner, poll) or can be a synchronous request. | **Unblocked by OQ-15's resolution** (large.kicad_pcb now openable via `kicad/kicad:9.0`) but latency itself still needs a real timed measurement against this specific Docker invocation path — not yet measured as of this note. |
| OQ-10 *(new, surfaced while designing the object lifecycle protocol — see `docs/architecture/phase_02.md` Δ1)* | Where does KiCad's own editor insert a newly-created node (footprint/trace/zone/etc.) in file order when it saves? | Blocks R-DAT-3 for every new object type — a wrong guess here means every creation's diff touches more than the intended nodes. | **Resolved 2026-08-14, empirically, via `pcbnew`'s headless Python scripting against real KiCad 7.0.11** (no GUI needed — a cheaper verification path than assumed when this was first raised). The naive "appends at the end" assumption was **wrong**: a duplicated footprint and a bare new track both landed *first*, not last, in two independent tests. More importantly, **this turned out not to block R-DAT-3 at all** — R-DAT-3 only needs *this platform's own* consecutive-revision diffs to be minimal, which holds under this platform's own consistent convention (append at the end of that object type's run) regardless of what KiCad's own internal ordering does. See `docs/architecture/phase_02.md` Δ1 for the full reasoning, including a validating side-finding: KiCad's own native save is not minimal-diff either (confirmed: an unrelated, untouched zone-fill polygon got reformatted in both independent test saves). |
| OQ-11 *(new, surfaced while designing the project-directory storage model — see `docs/architecture/phase_02.md` Δ2)* | Does R-DAT-2's byte-exact round-trip guarantee need to extend to `.kicad_pro` (JSON, not S-expression — `internal/kicad` has no reader for it today), or is regenerating that file acceptable? | Determines whether a preserving JSON writer needs to be built at all, and scopes R-DAT-2 precisely. | **Resolved and built, 2026-08-13.** Byte-exact preservation required, applied literally and consistently with R-DAT-2's letter and the "your file is yours" positioning. Built as `internal/kicadpro`, and it turned out **not** to need a hand-rolled lossless tree mirroring `node.go`'s `Leading`/`Trailing` capture: verified empirically against all 34 real `.kicad_pro` files shipped by this dev machine's installed KiCad (`kicad-demos`+`kicad-templates`) that `encoding/json` with `Decoder.UseNumber()` (preserves exact numeric literal text) plus `Encoder.SetIndent`/`SetEscapeHTML(false)` already achieves byte-exact round-trip on every one of them, including full key ordering at every nesting level — KiCad's own writer always emits object keys alphabetically sorted, which is exactly what `encoding/json` does for a `map[string]interface{}`. See `internal/kicadpro/testdata/SOURCES.md` for the verification method. Real, net-new work turned out smaller than the original framing assumed, once checked against real files instead of guessed. |
| OQ-14 *(new, surfaced while designing the `kicad-cli` IPC contract — see `docs/architecture/phase_02.md` Δ3)* | Does `kicad-cli` return a non-zero exit code for "ran fine, found violations," distinct from "crashed"? | If conflated, a naive "non-zero = error" check would silently discard valid DRC reports. Blocks Δ3's result-handling and, practically, should be checked *before* OQ-4 (whether the JSON carries UUIDs), since there's no point parsing a report that got discarded by a wrong exit-code assumption. | **Resolved 2026-08-14, via OQ-15's `kicad/kicad:9.0` Docker image, and the answer is the opposite of what was worried about**: exit code is `0` in *both* the clean and violating case (verified: 0 on a 1,760-violation run and a 2,087-violation run alike). A real failure (bad input file) exits `3` with no JSON produced. Exit code only ever signals crashed-vs-ran; violation state lives exclusively in the JSON body's `violations`/`unconnected_items` arrays. |
| OQ-15 *(new, 2026-08-14, surfaced directly by attempting to close OQ-4/OQ-14/OQ-10 for real — see `docs/architecture/phase_02.md` Δ3)* | Which KiCad version does the batch-tooling sandbox actually run? 7.0.11 (matching `medium.kicad_pcb`'s corpus version) has no `drc`/`erc` subcommand at all and cannot open `small.kicad_pcb`/`large.kicad_pcb` (both KiCad 9.0 format) — a real, confirmed hard blocker, not a hypothetical version-skew concern. | **This is now the load-bearing open question for the entire `kicad-cli` sandbox (Δ3), superseding OQ-4/OQ-9/OQ-14 as the thing to resolve first.** Blocks R-PCB-8, S2-3, and OQ-9's latency measurement (can't measure against `large` with a version that can't open it). | **Resolved 2026-08-14.** No newer KiCad is available via this distro's own package repo (`apt-cache policy/madison kicad` shows only `7.0.11+dfsg-1build4`), but **Docker turned out to be available in this dev sandbox after all** (an earlier session's environment note was wrong — verified directly, `docker run --rm hello-world` succeeds, no root/sudo needed). `docker pull kicad/kicad:9.0` (official image) provides real KiCad 9.0.9 with working `drc`/`erc` subcommands, and opens all three corpus tiers including the two 7.0.11 refuses. The batch-tooling sandbox now runs a second, Docker-backed `KiCadBuild` registered alongside the existing bare-process 7.0.11 build, used specifically for DRC/ERC. `pcb export`/`sch export netlist`/`sch export python-bom` continue to work on 7.0.11 against the corpus tier it opens, useful evidence for Phase 3 (OQ-13) and Phase 5 (R-MFG-1/R-MFG-3) regardless. |

## 7. Non-Functional Requirements

### 7.1 Performance Gates (extends Phase 1 §10.3)

| Metric | Target |
| --- | --- |
| Object creation (place footprint, draw trace segment): pointer action to rendered result | ≤ 16ms |
| Batch DRC on medium board, dispatch to markers | ≤ 10s |
| Undo/redo round trip | ≤ 100ms |
| Project directory upload → placement editor interactive, large board | Phase 1's existing gates (`docs/plan/phase_01.md` §10.3) — must not regress now that project-directory upload replaces single-file upload |

### 7.2 Data Safety

- No user action results in data loss without an undo path.
- Every save is verified by re-parse before acknowledgement (Phase 1 architecture §7.4), for every
  object type this phase adds.
- Sandbox failures never leave a project in a partial state.
- Revision history is append-only.

### 7.3 Security

- `kicad-cli` parses untrusted user files in a C++ binary, server-side. It runs with no network, a read-only base filesystem, an ephemeral writable scratch, memory and CPU limits, a wall-clock timeout, and a non-root user. Treat every invocation as hostile input.
- Upload hardening from Phase 1 architecture §7.1 extends to every file type accepted (a KiCad project directory has several).
- Standard web hardening: CSRF, secure session cookies, no direct object references to storage paths. Rate limiting itself is R-ACC-8/architecture §Δ5's two-tier design, not generic middleware — batch-tooling requests specifically need a tighter limit than uploads/saves given their real cost.

## 8. Spikes (deliverables of this phase, not later ones)

Both are timeboxed investigations with a written, cited answer as the deliverable — not a feature.

1. **Schematic format spike.** Render one real, exported `.kicad_sch` file faithfully (symbols,
   wires, at minimum) using the Phase 1 lexer/lossless-tree. Produces: a real estimate for Phase 3,
   built from measured evidence, and a list of schema surprises (symbol library referencing,
   hierarchical sheet UUID-paths) found along the way — following this project's existing rule of
   never guessing a file-format fact (`docs/plan/phase_01.md` §11's framing, carried forward). This
   *gates* Phase 3's estimate; Phase 3 is not estimated in detail until this spike reports.
2. **Tier-2 latency spike.** Measure real clearance-query latency against the `large` corpus board.
   Specifically answers: can a ≤8ms p99 clearance-query-plus-walkaround budget survive a
   client-server round trip at all, or does the obstacle index need to live client-side? This spike
   result directly determines Phase 4's architecture (`docs/architecture/phase_04.md`'s open
   question on obstacle-index location) and, if the answer is "not achievable as scoped even
   client-side," revisits D-1 before Phase 4 is planned in detail rather than after it's built.

## 9. Exit Gate

An account signs up, creates a project, uploads a real KiCad project directory, opens the placement
editor against it, **places a new footprint from the hosted library and deletes an existing trace**
(not just moves a component — that would only re-test Phase 1's existing behavior, not prove the
new object-lifecycle protocol actually works), saves a revision, downloads the project, and opens
it in desktop KiCad with no repair prompt. Round-trip tests pass for every new object type.
`kicad-cli` runs DRC on a copy in the sandbox and returns a parsed report with at least one
violation correctly mapped to a real UUID. Both spikes (§8) have reported, in writing, with cited
evidence. **S2-7 passes**: a quota-exceeding upload/save is rejected before any bytes are written,
and a rate-limited account's batch-tooling request gets a defined response, both verified against
a real over-quota / over-limit attempt, not just code review (same discipline as S2-6).

## 10. Explicit Non-Goals (this phase)

- ❌ Schematic editing of any kind (Phase 3) — the format spike (§8) is investigation, not a feature.
- ❌ Live/tier-2 DRC, routing obstacle avoidance (Phase 4).
- ❌ Manufacturing export, BOM, sourcing (Phase 5).
- ❌ Team accounts, org management, permissions.
- ❌ Real-time collaborative editing (D-7).
- ❌ User-uploaded or git-backed libraries (deferred beyond this arc, `docs/ROADMAP.md`).
