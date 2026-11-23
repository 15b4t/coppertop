# Phase 6 Plan — AI-Assisted Design

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 6 Plan (the *what* and *why*)

**Version:** v0.1.0 (new, written 2026-09-09 as part of the whole-roadmap restructure —
`docs/history/ROADMAP.md`, `docs/architecture.md`, and every `docs/history/plan/phase_0N.md` were rewritten together)

**Status (2026-10-24):** developed on the long-lived branch `feat/ai-assistant`, not on `main`; merge gate in
`tmp/planning/phase_06_ai_integration_plan.md` §11. Pre-Phase-6 findings: `docs/history/spikes/pre_phase_6_findings.md`
(notably: derived-path identity keys are **not** stable across `DELETE_OBJECT` — see OQ-10 below).

Earlier status text:
Planned, but not "not started" — **R-AI-2 already ran and passed on 2026-09-02**, a week
before this doc was first written (2026-09-09), and this doc's original draft wrongly stated it
hadn't happened. Corrected 2026-09-09 after finding `docs/history/spikes/track1_overlay_formatting_spike.md`
directly — a real instance of this same restructure introducing the kind of drift it was meant to
fix. R-AI-1 (corpus) is genuinely in progress, not done (76 → 148 real files as of this writing, still
short of "a few hundred"). **R-AI-3's dual-write step is done, corpus-verified 2026-09-10** across all
72 real boards (`internal/session/overlay_fidelity_test.go`'s `TestDualWriteFidelityAcrossCorpus`) —
see §4's R-AI-3 entry below for the full detail, including four real bugs found and fixed along the
way and real, measured per-mutation and memory costs. R-AI-4 and R-AI-5 are genuinely not started.
This phase never had a
plan document before this restructure — `docs/architecture.md` had a fully worked technical design
(its Parts II-XI) but deliberately left it unnumbered, since assigning it a phase number was treated
as a real Product decision, not something an architecture document should make unilaterally. That
decision has now been made explicitly: this is Phase 6, sequenced ahead of Phase 7 (Live DRC & Tier-2
Routing) and Phase 8 (Sourcing), not after them.

**Depends on:** Phase 2 (`docs/history/plan/phase_02.md`), complete — specifically its object lifecycle
protocol (the typed operation vocabulary this phase's agents call) and real `kicad-cli` DRC (the
verification signal this phase's whole loop is built around). **Explicitly does not depend on Phase 7
or Phase 8** — nothing in this phase's build order (§4) touches live/interactive routing or
distributor sourcing, and both of those depend on things (a real obstacle index, a distributor
contract) this phase has no stake in either.

---

## 1. Purpose

This is one of the two things this product is actually being sold on. Per the 2026-08-27 MVP scoping
(`docs/history/ROADMAP.md`'s Positioning section): **AI assistance and cross-platform interoperability
outrank raw editor feature breadth.** Cross-platform import is already substantially shipped (Phase 2,
EasyEDA). AI assistance is not — this phase is that other pillar, and it is sequenced early precisely
because it's a headline claim, not a nice-to-have layered on once the "real" EDA work is finished.

The framing that makes this phase tractable, from `docs/architecture.md` §0: **the overlay model is
the AI substrate; real-time human collaboration is a later option it happens to preserve, not a
prerequisite for it.** An AI proposal is just a second overlay over the same immutable base that the
existing single write-lease already assumes — no CRDT, no merge-conflict UX, no concurrent-editing
product risk. That is what makes this phase realistic near-term work instead of a research project.

## 2. Success Criteria

| ID | Criterion |
| --- | --- |
| **S6-1** | The corpus (`docs/architecture.md` §1.10) is expanded from its current 76 real files (34 `.kicad_pcb`, 29 `.kicad_sch`, plus EasyEDA/Altium import fixtures — a 2026-09-01 "Track 0" sourcing pass, commit `dcb101d`, corrected here 2026-09-09 after this row previously undercounted it as "3 boards") to a few hundred real KiCad and EasyEDA projects. "In CI" does **not** mean full-corpus round-trip on every push — the corpus is deliberately gitignored (size) and `internal/kicad/roundtrip_test.go`/schview's round-trip test already skip explicitly when `CI=true`; a dev's local `make verify` exercises the full on-disk corpus today, and no dedicated periodic/cron job exists beyond that by explicit choice (2026-09-09). This is not a supporting task — it's this phase's own first deliverable, and every later criterion below is only as trustworthy as this one. |
| **S6-2** | **Met, 2026-09-02** (corrected 2026-09-09 — this row previously wrongly claimed it hadn't run). The formatting-determinism spike (`docs/architecture.md` Part IX) ran and reported PASS on both required criteria against the real corpus — see `docs/history/spikes/track1_overlay_formatting_spike.md`. |
| **S6-3** | The `session_commands` overlay refactor ships with **zero user-visible change** and the full existing test suite (T-1 through T-13 and everything else `make verify` runs) still passes — this is a structural refactor, not a feature, and any visible behavior change is a sign something went wrong. **Dual-write step: met, 2026-09-10.** `go build`/`go vet`/`golangci-lint`/the full existing `internal/session`, `internal/overlay`, `internal/kicad` test suites all pass unchanged; zero frontend files touched. The overlay-wiring step (dual-write into `internal/session`) is complete; the criterion isn't fully closed until R-AI-4/R-AI-5 land too. |
| **S6-4** | The first real AI capability — DRC-violation triage and fix proposals — ships end to end: an agent proposes an overlay, it's serialized to a fork, real `kicad-cli` DRC runs against that fork (not a mock), violations feed back for iteration, and a human reviews the result as a diff before it can merge. |
| **S6-5** | At least one real proposal produced by S6-4's loop is exercised on a real board from the expanded corpus and either merged or rejected by a human reviewer — the loop is demonstrated working, not just unit-tested in isolation. |

## 3. Decisions Already Taken

These come from `docs/architecture.md` Parts II-IV, already reviewed design, not invented for this
plan doc:

| ID | Decision | Rationale |
| --- | --- | --- |
| **D-7** | **Agents are branch writers, not a privileged code path.** A proposal is a second overlay over the same base the human's session already uses. The agent gets no lock, races no human, and touches nothing unreviewed. | Nothing lands unreviewed; failed proposals cost nothing; multiple proposals can run in parallel and be compared; every agent edit lands in the same log with the same undo as a human's — no new mechanism needed beyond the overlay refactor itself. |
| **D-8** | **This phase does not need real-time collaboration.** Under the existing single write lease, a proposal is simply a second overlay the human chooses to apply or not. | No CRDT library, no merge-conflict UX, no concurrent-editing product risk — this is exactly why Phase 6 is near-term and the CRDT swap (`docs/architecture.md` Part V) is not a phase at all. |
| **D-9** | **Agents call the same typed operation API a human's frontend calls** (`place_footprint`, `route_net`, `set_net_class`, `add_via`, `create_zone`, `move_component` — the existing action vocabulary, `docs/architecture/session-and-protocol.md`), never raw field writes. | Validated parameters, per-operation permissions (an agent may route but not edit the board outline), and a surface that already matches how an engineer describes work — a natural tool interface for a model, not a new one invented for it. |
| **D-10** | **Context is queryable, not dumped.** The agent gets a query interface — netlist, current DRC violations, board dimensions and stackup, component list with values/footprints, a described region of interest, plus retrieval over the component library. | Boards vastly exceed any context window; dumping is not an option regardless of model context size. |
| **D-11** | **The verification loop is the product**: propose → serialize fork → real KiCad DRC → violations feed back → iterate → human reviews diff. | Real DRC as the signal is what makes a proposal trustworthy rather than plausible — this project's own verify-don't-guess discipline applied to model output, not a new principle invented for AI. |
| **D-12** | **LLM calls are a third rate-limit cost profile**, distinct from WS mutations (cheap, per-connection) and `kicad-cli` invocations (expensive, per-account, pool-capacity-bounded). | Externally metered, so they need platform-wide backpressure, not only per-account fairness — the same reasoning that already split WS/batch into two tiers in Phase 2. |

## 4. Functional Requirements

Sequenced as `docs/architecture.md` Part VIII's build order — each step depends on the one before it:

- **R-AI-1 (build order step 1): Corpus expansion.** A few hundred real KiCad boards and real
  EasyEDA projects, growing the corpus past its current 76 real files (see S6-1). Correctness checks
  against the corpus (T-1, the schematic round-trip test) already run locally via `make verify` and
  are deliberately CI-skipped (the corpus is gitignored for size) — this requirement is about growing
  the corpus's size and diversity, not about wiring push-blocking CI against it, which was never the
  intent despite this row's own earlier "in CI" phrasing. `docs/history/ROADMAP.md`'s RK-8 names growing this
  further as "the cheapest top risk in the system to fix" and this phase is where that gets paid down
  — not a prerequisite floating outside the phase, but its literal first line item.
- **R-AI-2 (step 2): Formatting-determinism spike.** Validates or kills the one assumption the whole
  overlay model rests on: that generated whitespace for a created node is a pure function of converged
  position, never stored at creation time. Two required criteria (`docs/architecture.md` Part IX):
  order independence (two clients apply the same concurrent edits in different orders, output must be
  byte-identical) and indistinguishability (every generated line checked against real corpus lines of
  the same node kind — a deterministic-but-obviously-machine-generated formatter fails this even if it
  passes the first criterion). **Done — ran 2026-09-02, verdict PASS**, corrected here 2026-09-09
  after this row previously claimed (wrongly) that it hadn't run. See
  `docs/history/spikes/track1_overlay_formatting_spike.md` for the full report: order independence holds
  cleanly; indistinguishability holds for the mechanism the spike introduces (base-derived
  indentation, correct for both real format families the corpus spans); it also surfaced a real,
  pre-existing, separately-scoped gap (`NewVia`/`NewSegment`/`NewGraphic`/`NewText`/`NewZone` always
  emitting the pre-8.0 single-line node shape) — since fixed (commits `538ea07`, `0ee0e99`). **R-AI-3
  is not blocked by anything this spike found.**
- **R-AI-3 (step 3): Overlay refactor.** Generalize `session_commands`'s total order into base+overlay
  (`docs/architecture.md` Part III) — same total order, same write lease, no user-visible change. This
  is the step that buys optionality: it's what makes step 4 possible without also requiring
  concurrency. **Step 1 (dual-write) done, 2026-09-10** (this row previously described dual-write as
  undesigned; it's now built, wired, and corpus-verified). `internal/overlay` (base+overlay merge,
  nested-path field patches via the same descend-and-set addressing `EDIT_OBJECT` already uses,
  tombstone deletion with no positional bookkeeping needed) was already built and corpus-tested,
  promoted from the Track 1 spike (commit `694f385`). What's new: `Session` now keeps an independent
  `Base` snapshot (`baseSnap`, built via `kicad.Document.CopyFrom`, not a second text parse) plus a
  map-keyed accumulator (`overlay_accumulator.go`) alongside every existing live-arena mutation
  (`Apply`, `EditObject`, every `Create*`, `DeleteObject`, and their undo/redo), exposed via
  `Session.OverlaySnapshot() (overlay.Base, overlay.Overlay)`. Verified for real, not asserted: a
  property test (`overlay_fidelity_test.go`'s `TestDualWriteFidelityAcrossCorpus`) runs 500 random
  weighted mutations against every one of the corpus's 72 real boards, asserting
  `overlay.Serialize(base, overlay) == kicad.Serialize(s.Doc)` after every single one — **all 72 pass**,
  including the three largest (`large.kicad_pcb`, `jetson-agx-thor-baseboard.kicad_pcb`,
  `vme-wren.kicad_pcb`, each 55-85MB).
  - Its own corpus test also resolved Part III §3.3's open node-identity question: **no**, not every
    node has stable identity — `filmscanner.kicad_pcb` has real `footprint`/`gr_text` nodes with neither
    `uuid` nor `tstamp`, a pre-existing gap the already-shipped `MOVE_COMPONENT`/`DELETE_OBJECT`/
    `EDIT_OBJECT` share, not one this work introduces.
  - **Four more real, previously-unknown gaps were found and fixed while building and verifying this**,
    each caught by the property test above, not by inspection: (1) `overlay.FieldPatch` can only patch
    an argument nested inside a named child list, never a node's own direct atom child — silently a
    no-op otherwise, affecting `gr_text`'s own text field; worked around by rebasing instead of
    patching. (2) FLIP and a footprint's first-ever non-zero rotate (which appends a new `(at ...)`
    argument) are structurally unaddressable via `FieldPatch` for the same reason — same rebase
    fallback, precisely characterized for rotate's steady-state case so only the genuine transition
    pays the cost. (3) `internal/overlay`'s own `detectIndentUnit` (a real, pre-existing bug in
    already-shipped code, not introduced here) didn't handle CRLF line endings — confirmed against a
    real corpus board (`ergotravel.kicad_pcb`) that uses them exclusively; fixed directly in
    `internal/overlay/serialize.go`, corpus-reverified. (4) Real, confirmed-in-the-wild identity
    collisions exist: `blemoisture.kicad_pcb` has three separate real `(zone ...)` nodes sharing the
    literal `(tstamp 0)` — already a latent gap in `s.Index` (which silently aliases them to one), but
    a real correctness risk for identity-keyed `Tombstone`/`FieldPatch`; fixed by detecting ambiguous
    identities per rebase and falling back to a rebase rather than trusting them.
  - **2026-09-14 follow-up, closing OQ-10 properly**: the fix above only made the collision case safe
    for the AI-overlay path (rebase instead of trusting a shared key) — it left the *other* real case,
    a node with no native identity at all, both unindexed (`s.Index` silently omitted it, so
    `MOVE_COMPONENT`/`DELETE_OBJECT`/`EDIT_OBJECT` could never target it) and invisible to
    `internal/view` (an empty UUID sent to the client, so it could never be selected in the first
    place). A corpus-wide measurement (not just the single `filmscanner.kicad_pcb` anecdote §3.3 used
    to cite) found this is common, not rare: **21 of 72 boards have at least one such node, 45,835
    nodes total** — almost all of them `segment`/`via`/`gr_line`/`gr_text` primitives on real
    pre-KiCad-6 boards (`(version 20171130)` or older), where individual board-level primitives never
    carried a tstamp at all — confirmed directly against `boatcontrol.kicad_pcb` (7,350 missing) and
    `teensy_cv_frontpanel.kicad_pcb` (29,658 missing), both real `20171130` exports. Separately, **6 of
    72 boards have a real collision**, 177 nodes total (blemoisture.kicad_pcb's three zones are one
    instance, not the only one). `filmscanner.kicad_pcb` itself — on a modern, write-allowlisted
    version (`20221018`) — turned out to be the anomaly, not the pattern: fetching its real pinned
    GitHub source directly and reading it shows no pads, no reference/value text, and `;;`-style
    comments no real `pcbnew` save ever emits, next to two real corpus files (`small.kicad_pcb`, KiCad
    9; `medium.kicad_pcb`, KiCad 7) where every single footprint has its `uuid`/`tstamp` — real
    `pcbnew` output was never observed to omit identity from a footprint in this pass; the gap is real
    for board-level primitives on old-format boards, not for footprints generally. Both cases are now
    fixed uniformly: `kicad.ResolveTopLevelIdentities` gives every top-level indexed-kind node a
    derived-path key (its ordinal position among root's children, stable for the life of a parsed
    document) whenever its native value is empty or shared with a sibling, and
    `BuildIndex`/`BuildFullIndex`/`BuildSchematicIndex`/`internal/view` all resolve through it — closing
    the addressability gap, not just papering over the AI-overlay path's exposure to it.
    `internal/session/overlay_base.go`'s `findAmbiguousIdentities` now also treats "no native identity"
    as ambiguous, the same safe rebase-not-trust treatment the collision case already had. Making
    these nodes addressable at all surfaced one more real, pre-existing bug along the way:
    `recordAppearLocked` had no ambiguity check, so undoing the delete of such a node was silently
    recorded as a brand-new, end-appended `CreatedSubtree` instead of reappearing at its real position
    — caught by `TestDualWriteFidelityAcrossCorpus` against `blemoisture.kicad_pcb`, fixed the same way
    its sibling hooks already handle ambiguity (rebase).
  - **Real, measured costs** (`dualwrite_bench_test.go`, AMD Ryzen 5 PRO 7540U): a field-patch edit
    costs ~740-783ns/op (4-8 allocs) regardless of board size — negligible. A created-subtree costs
    ~11.6µs (medium) to ~75.5µs (large) — small, and independent of document size (cost scales with the
    created node, not the document, since `CopyFrom` only copies the one new subtree). Building a fresh
    `Base` costs 20.2ms/57MB (medium) to 365ms/1.06GB (large) in allocation traffic — this is what a
    rebase (FLIP, first rotate, gr_text edit, `Compact`) costs, not a per-ordinary-mutation cost.
    **Real, disclosed risk, now measured rather than estimated**: holding one `Base` snapshot alongside
    the live `s.Doc` for the `large` board costs **+200MB retained** (measured via `runtime.MemStats`,
    `TestNewBaseFromMemoryFootprint`) — about 3.6× the 56MB source file, not a "naive 2×" estimate. A
    session on a large board holding both could push per-session memory close to double what it is
    today; `Compact`'s existing `compactionNodeGrowthThreshold` (1,000,000 nodes) was tuned only for the
    arena's own dead-node growth and may need revisiting now that it also implicitly bounds how often
    this cost is paid.
  - **Not built, correctly out of scope for this step**: the R-AI-4 consumer (an AI proposal holding its
    own independent overlay against the same frozen `Base`) — `OverlaySnapshot()` is the seam that work
    will call.
- **R-AI-4 (step 4): AI as branch writer.** Implement the typed operation API (D-9) and context-query
  interface (D-10) for agents, and wire the verification loop (D-11) end to end.
- **R-AI-5: First real capability — DRC-violation triage and fix proposals.** `docs/architecture.md`
  §4.5 names this explicitly as the correct bounded starting point: an objective success criterion
  (does the proposed fix actually clear the violation per real DRC), small reviewable diffs, and
  immediately useful even before any placement or routing capability exists. **Autorouting and
  auto-placement suggestions are not this phase's starting scope** — same substrate, explicitly later.

## 4a. Track A status: agent contract and foundations (in progress, `feat/ai-assistant`)

**Built so far (2026-10-24):**
- `internal/assistant`: provider-agnostic `Model` interface (generate with tools, usage report, closed `ErrorClass` set) plus a scripted `FakeModel` for CI. Gemini is the first adapter (only API access available); no core logic may rely on one vendor's caching, thinking modes or strict schemas, and tool args are always re-validated server-side.
- `internal/assistant/ops`: the closed agent vocabulary (`move/rotate/flip_component`, `create_trace/via/footprint/zone/graphic/text`, `delete_object`, `edit_object`). Deliberately absent: `SET_LOCKED`, `DUPLICATE_OBJECT`, `UNDO`/`REDO`. Schemas are reflected from the `session.*Params` structs; decoding is strict (unknown/missing/mistyped fields, trailing data refused) and params are re-marshalled before reaching the command log. Targets must be an existing UUID/derived-path identity (a `ref` never resolves); locked footprints, `gr_line` (possible outline) and `Edge.Cuts` creation are refused. `Registry.Validate` yields a `session.ReplayEntry`, so applying an op is the ordinary session command path.
- `session.NodeInfo` lets the validator check a target without exposing the tree.

**Contract rules** (tracked in `tmp/planning/phase_06_ai_integration_plan.md` §3): no privileged write path; real `kicad-cli` DRC is the authority; context is queried not dumped; connectivity comes from DRC/netlist not the client ratsnest; hard per-proposal ceilings; LLM calls never inside a session lock; API key server-side only.

- `internal/assistant/proposal` (A2): a proposal is a `session.Fork()` (independent copy, same ids, same `doc_version`) plus the ops added to it, bound to its `BaseDocVersion`. Ops replay on the fork through ordinary session commands, so `Serialize()` yields the exact bytes real DRC will see, and merging replays the same entries on a `Target` (router path in production), which makes the live board byte-equal to the checked fork. Merge is all-or-nothing (rollback by undo), refuses with `StaleError` if the live board moved, and `Rebase()` replays against the current board returning per-op conflicts. A cap limits open proposals per project. **Deviation from the plan:** the fork is an O(document) arena copy, not the O(1) overlay-over-Base fork; revisit if fork cost on `large` matters. Undo of a rolled-back merge advances `doc_version` (monotonic) even though bytes are restored.

- `internal/assistant/drc` (A3/A4): parses real `kicad-cli` DRC reports (via the existing `batch.Sandbox`, version-routed like user DRC) into violations with a per-run id, a cross-run fingerprint (type + sorted item uuids), and a category. Only types seen in real reports are categorized (`clearance`, `hole_clearance` -> clearance; `shorting_items` -> short; `unconnected_items` -> unrouted); everything else, including `track_width`/`annular_width` which no corpus board produced, is `other` rather than guessed. `Compare` gives cleared/introduced/unchanged by fingerprint multiset. **Finding (2026-10-24, from the end-to-end proposal test):** the first fingerprint used the uuid pair of every violation, and real DRC of a board that was perturbed and then exactly undone reported its missing connections with a *different pad pairing*, so the oracle fix looked like it "introduced" a violation and the regression gate (correctly, given its input) refused to present it. Unrouted violations are now fingerprinted by the net named in their item descriptions (`[/NET]`, observed format) with counts compared as a multiset, so the same gap with a different pairing is unchanged while a genuinely new gap on that net still counts as introduced. "Clean" = zero errors (warnings shown, not counted).
- `internal/assistant/boardctx` (A3): `Take(session)` copies board facts out in one short read-locked call (`Session.Read`), so queries and any LLM call built on them never run in a session lock. Queries: `board_summary`, `list_nets`, `net_detail`, `list_components`, `component_detail`, `objects_in_region`, `drc_violations`, `violation_detail` (with the objects within 3 mm), `stackup_and_rules`. Every response is paginated (default 50, max 200), deterministically ordered, capped at 24 KB, and uses ids, never refs. DRC queries error when no report is attached; connectivity is never inferred from geometry.
- `internal/assistant/budget` (A4): per-run `Meter` enforcing tokens / tool calls / iterations (default 12; 5 proved too few for a model that makes one tool call per round trip) / DRC runs / wall clock (refuses the charge that would cross a ceiling), and a pre-run `Gate`: global kill switch, per-account and platform token-per-minute backpressure, per-account and platform daily USD caps. Prices are configuration; an unpriced model has unknown cost and a spend cap with no price refuses runs rather than silently not applying. `assistant_runs` (migration 0014, `store.AssistantRunStore`) records counts, cost, outcome and DRC delta per run, and no prompt text or board data.

- `internal/assistant/gemini`: first `Model` adapter over `generateContent` REST (net/http, no SDK). Model turns are echoed back verbatim via `Message.ProviderData` (Gemini needs thought signatures returned; `MISSING_THOUGHT_SIGNATURE` is a documented finish reason). Schemas are converted to Gemini's subset (upper-case types, `additionalProperties` dropped; server-side validation stays strict). **Status: tested against a local fake server only; no API key was available, so it has never talked to the live API.** `TestLive` runs when `GEMINI_API_KEY` and `GEMINI_MODEL` are set.
- `internal/assistant/agent` (Track B): the analyst loop. Read-only tools only (test asserts none look like writes), ceilings from the `Meter`, one retry-with-backoff pair for retryable provider errors only, tool errors returned to the model as data. Answers cite `[id:...]`/`[v:...]`; each cited id is checked against the snapshot and DRC report, hallucinated ids are counted, and an answer with no valid citation is flagged `unsourced`.
- `POST /api/projects/{id}/assistant/ask` (`cmd/server/assistant.go`): SSE (status/tool/answer events; SSE chosen over a WS message type so the board protocol is untouched). Auth + ownership like every endpoint, then kill switch / rate / spend admission (DB-backed daily account cap so a restart cannot reset it), real DRC on the project's serialized board (opt out with `skip_drc`), net-class rules from `.kicad_pro`, the run, settlement, and an `assistant_runs` row. Route exists only when `ASSISTANT_ENABLED=true` and fully configured (fail closed); see `backend/.env.example`. Not streamed token-by-token: `Model` has no streaming yet.

- Frontend (`VITE_ENABLE_AI_ASSISTANT`): `AiAssistantPanel` is now real on the PCB right sidebar (removed from the schematic sidebar; PCB-only in v1). It streams the SSE endpoint via `askAssistant` (fetch + `SseParser`, since the request needs the bearer token), shows progress, and renders each answer with clickable verified citations (`engine.focusFootprint` selects and centres a cited component), struck-through unverifiable ids, an "unsourced" warning, and a "stopped early" notice on ceilings. Traces/vias are cited but cannot yet be jumped to.

**Track V decision (2026-10-24):** v1 verifies with the real `kicad-cli` outer gate only; there is no inner structural check. Basis: measured DRC latency (`docs/history/spikes/pre_phase_6_findings.md`) is ~2 s on ordinary boards (a 3-run cap costs ~6 s) and ~41 s on `large`, so the loop is bounded by a hard DRC-run ceiling (default 3) and large boards are out of scope for proposals in v1. What was NOT measured: how many bad attempts a Go clearance pre-check would have pruned. If the Track X eval shows the DRC-run ceiling, not model quality, limits the solved fraction, that is the trigger to finish Phase 7's live-DRC subset and port it for pruning (it may only prune; it may never present, and must never false-positive vs `kicad-cli`).

- `internal/assistant/agent` proposer (Track D) + `Triage` (D1): `Triage` groups error violations by category and marks each `auto_fixable` (clearance, short) or `needs_human` (unrouted, width/annular, other) with a reason; the needs-human groups are the first-class "not attempted, and why" list. `Proposer` runs a bounded loop on a proposal fork with the read tools, one tool per allowed op, and `check_drc` (real DRC of the exact serialized fork, charged to the DRC ceiling). Presentation gate: a proposal is returned only when a real DRC report of its exact serialized bytes shows **zero new errors and at least one target cleared**; if the model edited after its last check, one final check is attempted, and with no budget left nothing is presented. Outcomes: `cleared | partial | no_fix_found | regressed | stopped_ceiling | model_error | unsafe_skipped`. New warnings are reported but do not block. Read tools during a run describe the board before edits (the base DRC report); only `check_drc` reflects the edits.
- Merge goes through the router's own pipeline: `ws.SessionRouter.WithServerBatch` + `ServerOps.Apply/Undo` run the same `applyLocked` a WS command takes (validate, inverse, patch, `doc_version++`, `session_commands` row, quota counter) under the router lock and broadcast the PATCH to attached editors. Create ops honor the proposal's pre-assigned identity (`forcedIdentity`), so the merged bytes equal the fork DRC checked. Merge is atomic against human edits (router lock held for the whole batch), refuses with 409 `STALE_PROPOSAL` if `doc_version` moved, and rolls back by undo on a mid-merge failure. Tested end to end with real DRC: merged board byte-equals the checked fork, one logged command per op, undo restores the original bytes exactly (G6), non-owner gets 404. Covered create actions in the server-apply test: trace, via, graphic, text, zone (footprint creation needs a library id and is not yet covered).
- Endpoints (separate switch `ASSISTANT_PROPOSALS_ENABLED`, off by default, also needs `ASSISTANT_ENABLED`): `POST .../assistant/propose` (SSE; runs real base DRC, triages, proposes for up to 5 target violations), `GET .../proposals/{pid}` (result, DRC delta table, Myers line diff of the actual `.kicad_pcb` text, capped at 400 lines), `POST .../merge`, `POST .../reject`. Open proposals are held in memory (max 2 per project, 30 min TTL, dropped on restart or session eviction); a stale proposal must be re-proposed (a `Proposal.Rebase` exists with per-op conflicts but is not exposed over HTTP because a rebased proposal needs fresh DRC to be presentable).
- G5: `internal/assistant/nowritepath_test.go` statically fails the build if any assistant package calls a session mutation outside a reviewed allowlist, or imports the WS router or the store.
- Track X: `internal/assistant/eval` seeded `nudge_footprint` perturbation, labelled by real DRC (a seed is kept only if real DRC shows a new error), with the exact inverse as the human-known fix; `RunCase`, `Aggregate` (solved fraction, presented-with-new-errors, hallucinated ids, tokens, DRC runs, wall time, cost, cost per solved violation) and a dated `Report`. `ScriptedModel` validates the harness and gates deterministically in CI; it is not an AI and results from it must never be reported as AI quality. `make ai-eval` (`cmd/aieval`) runs the real model and real DRC and writes `tmp/ai_eval_<date>_<model>.json`; it needs `GEMINI_API_KEY` and `ASSISTANT_MODEL`. **No real-model eval has been run: no API key was available.** Only one perturbation kind exists; the merge gate needs more kinds and a larger case set (plan section 8).

- Track E frontend (`VITE_ENABLE_AI_ASSISTANT` + `VITE_ENABLE_AI_PROPOSALS`): "Propose fixes for DRC errors" in the assistant tab streams the propose endpoint; `AiProposalCard` shows the outcome, the real-DRC error counts and cleared/introduced/unchanged delta table, the edit summary (with "Select modified parts" using `engine.selectFootprints`), the `.kicad_pcb` text diff, the reasoning summary with verified citations (unverifiable ids struck through), the "not attempted, and why" list, and Merge / Reject. Merge is never offered for an outcome that was not presented; a stale merge is reported, not claimed; there is no auto-apply. Component tests cover each of those. **Gaps:** the canvas does not yet draw a before/after overlay (only selecting modified footprints; created/deleted traces and vias are listed, not drawn), proposals are not grouped by root cause with per-op accept/reject, and nothing here has been exercised in a real browser by a human (S6-5).
- `assistant.WithRetry` (`internal/assistant/retry.go`): provider-agnostic wrapper applied in `provider.ModelFromEnv`. Retries only `rate_limited`/`overloaded` with jittered exponential backoff (4 retries, 4s base, 32s cap); every other error class returns immediately. Backoff sleeps honor the caller's context, so the run's wall-clock ceiling still bounds total time. Motivated by real-model eval cases being lost to HTTP 429 on a free-tier key.
- Deterministic solver, copper narrowing (`agent/solver.go`, `Proposer.Solve`): for a clearance violation naming a track or via, `edit_object` shrinks that object by twice the parsed shortfall plus a 0.01 mm margin, capped at `DefaultMaxCopperReduction` (25% of its width/diameter; a design-judgment limit, not a fabrication rule: real DRC still decides legality and the review card shows every edit). Pass 1 tries only narrowing on every target; pass 2 spends the remaining DRC budget on blind footprint moves; violations an accepted edit already cleared are skipped. Measured on suzyqboard's own baseline (real DRC, no perturbation): 13 of 32 clearance errors cleared, 0 introduced, with an 80 DRC-run ceiling (`TestSolverClearsRealClearanceErrorsByNarrowingCopper`). Not yet decided: which nets (power, differential pairs) may be narrowed at all.
- Deterministic solver, via sizing and board-edge narrowing (`agent/solver.go`, `drc/category.go`, `agent/triage.go`): `annular_width` and `via_diameter` (one `annular` category) and `copper_edge_clearance` (`edge` category) are now `auto_fixable`. `boardctx.SizeRuleOf` parses the real description (`min annular width X mm; actual Y mm`, `min diameter X mm; actual Y mm`); the solver's first pass enlarges the named via (`size`, plus a smaller `drill` for an annular ring) or, for an edge error, narrows the named track or via with the existing narrowing code. Footprint moves are tried only for clearance and short violations. Every edit is gated by real DRC like any other. Real-board results (own baseline errors, no perturbation): `megadesk` 42/108 via-size errors cleared with 0 introduced (29 edits); edge errors across `minuet_light`, `pmw3610`, `mumo`, `ds4typec` 10/94, mostly limited by pad offenders and shortfalls beyond the narrowing cap. Courtyard overlap is not attempted: separating footprints needs real courtyard geometry, which the board context does not carry.
- Track M (MCP server) is deliberately not built: the plan gates it on Track D's permission model being proven against a real model, which has not happened.

**Merge-gate status (2026-10-24; gate text in `tmp/planning/phase_06_ai_integration_plan.md` section 11).** The branch must stay out of `main`.

| # | Gate | Status |
| --- | --- | --- |
| 1 | `make verify` green, flags off = no user-visible change | Green. Flags off: no assistant route exists (tested), UI tabs hidden; migration 0014 adds an unused table. |
| 2 | G5 no write path / G6 agent edits undoable | Met and tested (`nowritepath_test.go`; merge undo restores bytes exactly, end to end). |
| 3 | Real `kicad-cli` DRC gates every presented proposal | Met in code and tests (real DRC, version-routed by the project's format). Never mocked. |
| 4 | Eval: ~0 introduced violations among presented, documented solved fraction, cost per solved violation | **Not met: no real-model run exists** (no API key). Harness validated with a scripted oracle only; one perturbation kind. |
| 5 | Ceilings, backpressure, kill switch, `assistant_runs` before exposure | Built and tested. Limits are single-process in memory (daily account spend also checked in the DB). |
| 6 | Review surface complete (items 1-6) and exercised by a human on 3 real boards | **Not met**: no canvas diff overlay, no grouping/per-op accept, no human trial. |
| 7 | Data policy decided and visible in UI copy | **Not met** (deferred by Product until before real-user exposure). |
| 8 | Docs updated with code | This file; `docs/architecture.md` Part IV and ROADMAP row still to update at merge time. |
| 9 | Flags default off | Yes. |

**Not yet built / not yet true:** real-model eval numbers, per-op accept/reject and root-cause grouping, canvas diff overlay, MCP, human review on 3 real boards, data policy, corpus growth.

## 5. Non-Functional Requirements

| Metric | Target |
| --- | --- |
| Corpus size (R-AI-1) | A few hundred real projects, not a fixed number picked in advance — "enough that Part IX's indistinguishability criterion and every future 'verified against real data' claim in this codebase stop resting on" the current 76 real files. |
| Overlay refactor regression | Zero — full existing test suite (`make verify`, T-1 through T-13) passes unchanged, per S6-3. |
| AI proposal verification | Every proposal is checked against real `kicad-cli` DRC before a human ever sees it as reviewable — never a mocked or simulated DRC result standing in for the real sandbox. |
| LLM rate limiting | Platform-wide backpressure exists before this phase's capability is exposed to real users, not added reactively after a cost incident. |

## 6. Risks and Open Questions

| ID | Item | Why it matters | Status |
| --- | --- | --- | --- |
| RK-8 (carried from `docs/history/ROADMAP.md`) | **The corpus is 76 real files, not the "three boards" this row previously claimed** (corrected 2026-09-09; see `docs/history/ROADMAP.md`'s RK-8 for the full correction). | An AI proposal "verified" against a corpus that's still two orders of magnitude short of "a few hundred" is not verified against enough real variety yet — this is this phase's single largest risk, and it's also its own first deliverable (R-AI-1), not an external blocker. | **Open, partially addressed.** 76 real files sourced (2026-09-01, Track 0); growing further is in progress. |
| OQ-9 | Can generated whitespace actually be a pure function of converged state, meeting both of Part IX's criteria? | This is the single assumption the entire overlay refactor (R-AI-3) rests on. | **Resolved, 2026-09-02 — PASS.** Corrected 2026-09-09 (this row previously said unresolved). See `docs/history/spikes/track1_overlay_formatting_spike.md`. R-AI-3 is not blocked. |
| OQ-10 | Does every editable base node kind have stable identity (UUID or derived path) for field-patch keying? | Determines whether the overlay model's node-identity scheme (`docs/architecture.md` §3.3) actually covers everything an agent might need to touch. | **Fixed 2026-09-14 (addressability) and 2026-10-24 (stability).** Pre-Phase-6 audit (`docs/history/spikes/pre_phase_6_findings.md`): all 192,180 indexed nodes across 72 boards are addressable (46,012 via derived path). Derived keys used to shift when an earlier sibling was deleted (a re-derived client id could resolve to a different node); the session now owns ids, assigned once and carried across `Compact`. Original 2026-09-14 text: `kicad.ResolveTopLevelIdentities` implements the derived-path fallback (a node's ordinal position among root's children) `BuildIndex`/`BuildFullIndex`/`BuildSchematicIndex` and `internal/view` now all use — see §3.3 for the full write-up, including a corpus-wide measurement (21/72 boards, not one) and a related latent bug (`recordAppearLocked`) this fix surfaced and closed in the same pass. |
| — | Are hosted footprint/symbol libraries redistributable under a commercial SaaS, in a context where an agent may now be retrieving over them programmatically? | Legal, not engineering — but this phase's context-query interface (D-10) explicitly includes library retrieval. | **Open, legal — carried from Phase 2/3, not resolved by this phase.** |

## 7. Explicit Non-Goals (this phase)

- ❌ **Autonomous full-board design.** `docs/architecture.md` §4.5 names this as the wrong first
  target — "much harder," explicitly deferred behind DRC-triage on the same substrate, not a goal of
  this phase's initial milestone.
- ❌ **AI-generated arbitrary or unvalidated geometry.** The design's central constraint, restated
  here as a hard non-goal: the AI is never the source of truth for electrical correctness. Every
  proposal goes through the exact same validated typed-operation API and real DRC as a human edit —
  there is no separate, looser AI-only mutation path, and building one is explicitly out of scope.
- ❌ **Real-time multi-user collaboration.** Not this phase's dependency and not its output — see D-8.
  The CRDT swap (`docs/architecture.md` Part V) has no phase number and is gated on adoption evidence
  this phase does not produce.
- ❌ **Autorouting / auto-placement suggestions.** Explicitly later, same substrate (§4).

## 8. Exit Gate

S6-1 through S6-5 all pass. In particular: the corpus is genuinely expanded (not a token addition of a
handful of boards), the formatting-determinism spike has actually run and reported a real pass/fail
(not been skipped or assumed), the overlay refactor is invisible to every existing test and user, and
the first AI capability produces at least one real, human-reviewed proposal against a real board,
verified against real `kicad-cli` DRC output end to end. If R-AI-2's spike fails, this gate is not
"phase blocked" — per OQ-9 above, the fallback path (single-writer overlays, no concurrent merge) is
explicitly still sufficient for R-AI-4/R-AI-5, and the exit gate should be re-evaluated against that
fallback rather than treated as an automatic phase failure.
