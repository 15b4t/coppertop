# Architecture — Current System, and the Proposed AI/Overlay Design

**Project:** AI-Native PCB Engineering Platform

**Document:** The single whole-system architecture reference. Part I is what exists today, described
once by system area rather than as a set of phase deltas. Parts II onward are a proposed design for
Phase 6 (AI-Assisted Design) of `docs/ROADMAP.md` — real, reviewed, and not yet built.

**Version:** v0.3.0 (2026-09-09 restructure — see below)

**Status:** Part I describes what is built, verified against the real codebase as of 2026-09-09, not
carried forward unchecked from the previous version of this document (several claims below were
re-checked by direct grep during this rewrite and turned out to be stale — see §1.9). Parts II-XI
describe a proposed design for Phase 6 that has not been started.

**2026-09-09 restructure note:** this document, `docs/ROADMAP.md`, and every `docs/plan/phase_0N.md`
were rewritten together in one pass, for the same reason: the original phase-numbered planning had
drifted badly from what was actually built, and patching it again would just relocate the drift. The
old `docs/architecture/phase_01.md` through `phase_05.md` — previously the authoritative per-phase
mechanism ledger this document deferred to on any disagreement — are now frozen historical record in
`docs/architecture/archive/`, not cited as current by anything below. In their place: this document
covers the whole system's current architecture in one pass, organized by area, each area's full
mechanism detail pushed out to a topical subdoc (`docs/architecture/*.md`) — `kicad-format-and-
parsing.md`, `session-and-protocol.md`, `storage-and-revisions.md`, `schematic-editor.md`,
`manufacturing-and-batch-tooling.md`, `frontend-rendering-and-ui.md`. Read this document for the
whole-system picture; read a topical subdoc for depth on one area. Where this document and a topical
subdoc disagree about what's built, the topical subdoc wins — it's the deeper, more specific record.
`docs/ROADMAP.md`'s phase table is authoritative for phase status/sequencing.

---

## 0. How to read this

The single most important framing, unchanged from earlier versions of this document:

> **The overlay model is the AI substrate. Collaboration is a later option it happens to preserve.**

The AI-as-writer capability — fork, propose, verify, review a diff, merge — needs overlays and
nothing else. No CRDT library, no merge UX, no concurrent-editing product risk. That distinction is
what makes Parts III and IV realistic near-term work (Phase 6) and Part V evidence-gated with no
phase number at all.

**Non-negotiables carried forward unchanged.** Byte-exact round-trip remains a *structural*
guarantee, not a tested property. Generated content remains indistinguishable from KiCad-authored
content. Real KiCad remains the authority for DRC/ERC. Nothing in the proposed design below trades
any of these away.

---

# Part I — What the system is today

Recorded by system area. Each area gets a short summary here — readable on its own — plus a pointer
to its topical subdoc for full mechanism detail (data structures, algorithms, real file/function
citations). This section does not duplicate that detail; if a number or a code path matters to you,
follow the pointer.

## 1.1 Data & file model

The whole parsed tree is one `[]nodeRec` slice, six integers per node, zero pointers, so the GC skips
the entire structure (142 MB for a 5.9M-node board versus 531 MB for a naive pointer design). Text is
offset pairs into the original file plus an append-only pool for text that isn't in the file — reading
text is a zero-copy view into bytes already in memory. Every byte of original whitespace is captured
on some node's `Leading` or a list's `Trailing`, which is why **byte-exact round-trip holds by
construction**: for anything untouched, the bytes written out are the same bytes read in.

Full derivation, the parser's adversarial-input hardening, and the version-capability matrix:
**`docs/architecture/kicad-format-and-parsing.md`**.

## 1.2 Session, protocol & storage

Every mutation is validated, its inverse captured, applied, `doc_version` incremented, appended to an
event log, then ACKed — never the reverse order. The object lifecycle protocol
(`CREATE_TRACE`/`CREATE_VIA`/`CREATE_FOOTPRINT`/`CREATE_ZONE`/`CREATE_GRAPHIC`/`CREATE_TEXT`/
`DELETE_OBJECT`/`EDIT_OBJECT`) supports undo across creation and crash-recovery replay. Storage is
content-addressed, deduplicated, with refcounting; revisions are event-sourced and reconstructed via a
retained-checkpoint mechanism (promotion, logarithmic thinning, nearest-checkpoint base-switch) so
`Reconstruct` stays correct and bounded-cost regardless of how long a project's history is. A
project's in-memory session (parsed AST, undo stacks, net table) is cached per-process behind a
generic `Registry[T]` shared by both the PCB and schematic editors, with idle-timeout eviction and a
resident-count backstop — env-configurable, never evicting a session with an active connection.

Full protocol/session detail: **`docs/architecture/session-and-protocol.md`**. Full storage,
checkpoint, and eviction/topology detail: **`docs/architecture/storage-and-revisions.md`**.

**Why single-instance, not multi-instance sticky routing:** nothing in `docs/ROADMAP.md` or any
`docs/plan/phase_0N.md` states a target concurrent-user or concurrent-project count, or any
multi-instance deployment need — checked directly, not assumed. Running two backend instances behind
a load balancer today would let two viewers of the same project each hold a valid-looking Postgres
write lease, each mutate their own independent in-memory copy, and never see each other's edits —
worse than no lease at all. If a real multi-instance need shows up, this should be revisited as its
own decision, not grown into by patching around single-instance assumptions.

## 1.3 Schematic editor

A second, independent editor for `.kicad_sch`: symbol placement and search from a hosted library
(including real power symbols), wiring/junctions/net-labels/no-connect flags, move/rotate/mirror,
undo/redo, real netlist generation and ERC delegated to `kicad-cli`, and schematic→PCB sync that
generates a real board layout. **Forward-instantiation only** — sync adds new footprints for new
symbols but does not reassign net connections on already-placed pads or flag a part removed from the
schematic. No bus wires, no schematic-side text/graphics primitives, no multi-sheet hierarchy (never
formally decided as in/out of scope — implementation just assumed single-sheet).

Full detail: **`docs/architecture/schematic-editor.md`**.

## 1.4 Manufacturing & batch tooling

A sandboxed `kicad-cli` worker pool (fixed size, per-job scratch directory, wall-clock timeout,
memory/CPU limits, no network, non-root) runs real DRC, ERC, and export. Two registered KiCad builds
(7.0.11 and 9.0) cover the version-capability split across the corpus; routing is explicit by file
version, never assumed version-agnostic. Manufacturing export — Gerbers, drill, pick-and-place, BOM,
fabrication-drawing PDF — and a 6-gate pre-flight readiness check (DRC clean, ERC clean, footprints
assigned, zones filled, zones not degraded, schematic-PCB in sync) are real and wired to a combined
"Generate package" download.

Full detail: **`docs/architecture/manufacturing-and-batch-tooling.md`**.

## 1.5 Frontend rendering & UI

PixiJS/WebGL rendering: one `Graphics` per layer baked in world coordinates, drag-as-lift into a
`HotContainer`, own spatial-grid hit-testing, chunked `earcut` for zone fills. On top of that, a full
visual redesign ("coppertop": design tokens, theme toggle, restyled screens, a global command palette
wired to real Save/Undo/Redo/DRC/ERC/netlist actions, connectivity-aware ratsnest, adaptive grid
spacing) — real, shipped work with no architecture document of its own until now.

Full detail: **`docs/architecture/frontend-rendering-and-ui.md`**.

## 1.6 Platform

Accounts with hashed sessions; tenant isolation checked in every handler and on WS upgrade. Storage
and project quotas checked *before* accepting bytes, tracked as a counter, never by scanning. Three
rate-limit tiers with genuinely different cost profiles: WS mutations (cheap, per-connection), batch
tooling (expensive, per-account, capped below pool capacity so one account cannot starve the pool),
external APIs (metered elsewhere, needs platform-wide backpressure — relevant the moment Phase 8's
distributor integration exists). **CSRF is not yet added** — no cookie-based session flow exists yet
to make it a live concern.

## 1.7 Cross-platform import

Real EasyEDA project import (`internal/convert`, Docker/`pcbnew`-based), verified against a real
sourced fixture, with a fidelity report stating what was and wasn't preserved. **This directly
contradicts `docs/ROADMAP.md`'s own "additional EDA import is deferred beyond this arc" line** —
recorded as a genuinely unresolved scope conflict for Product to decide (see `docs/plan/phase_02.md`),
not smoothed over here.

## 1.8 Known gaps, disclosed

Cross-cutting or not yet homed in a single topical subdoc:

- `.kicad_pro` is not revisioned — a single current-state blob, not a per-revision history the way
  `.kicad_pcb`/`.kicad_sch` saves are.
- No canvas hit-test/selection for an existing zone — creatable, not yet selectable/editable/
  deletable from the browser.
- No per-project local symbol or footprint library — a project is portable only via the hosted
  libraries it references.
- Object-level multi-select, lock, copy/paste/duplicate, and alignment tools do not exist anywhere in
  the frontend — checked directly (grep, not inference) during the 2026-09-09 restructure. These read
  as "obviously basic," and their absence is worth stating plainly rather than assuming.
- The schematic editor's own usability check (a timed session with real KiCad users, S3-5) has never
  been run.
- A real board designed in this tool has never been fabricated by a real vendor (Phase 5's S5-1
  equivalent — see `docs/plan/phase_05.md`).

See each topical subdoc for area-specific gaps (e.g. `fp_arc` not transformed on flip, lives in
`kicad-format-and-parsing.md`; forward-instantiation-only sync, lives in `schematic-editor.md`).

## 1.9 Placeholders, honestly labelled

An earlier pass of this restructure grepped for these four claims, found nothing for three of them,
and left all four as an open question rather than guess. That grep was wrong on two counts — a second,
more targeted check (correct file locations, not just keyword grep) resolved all four:

- **AI assistant panel: real, present, honestly labelled.**
  `frontend/src/ui/panels/AiAssistantPanel.tsx` exists, is shared between the PCB and schematic right
  sidebars, and every control (the suggestion buttons, the input box) routes to a `notImplemented()`
  toast rather than faking a response — its own doc comment states plainly that no AI backend exists
  yet. This is exactly the honestly-labelled placeholder the original claim described; it was missed
  the first time because the earlier check searched for generic terms ("assistant panel") rather than
  the actual component name and location.
- **Rival-importer plugin surface: real, but narrower than "a plugin map" implies.**
  `internal/convert.pluginNames` is a real `map[Format]string`, but it has exactly **one** populated
  entry (`FormatEasyEDA`). Its own comment names the formats the underlying `pcbnew.PCB_IO_MGR`
  binding actually supports — Altium, Eagle, PCAD, Cadstar, SolidWorks, IPC-2581, ODB++ — and states
  deliberately that none of them belong in the map "yet because none has been verified against a real
  source file." So there is no user-facing or API-facing choice of importer beyond EasyEDA today
  (`IsSupportedFormat` accepts exactly one value); what exists is a private extensibility point with
  room for more, not a placeholder UI surface. Calling it a "plugin map placeholder" overstates it in
  one direction (nothing is exposed to a user) and understates it in another (the hook is real
  engineering, not a stub).
- **Autosave: the mechanism does not exist, but an honest-stub UI toggle for it does — corrected
  2026-09-10, a second time.** The prior correction below (grepping for `autosave`/`autoSave`/
  `auto_save`) genuinely found zero hits, but the grep itself was the problem: `SettingsScreen.tsx`
  has a real "Auto-save" toggle (capital A, hyphen, space — none of those three patterns match it),
  wired to `notImplemented("Auto-save")` like every other honest stub in this codebase (the AI panel,
  the Eagle/Altium/Fusion-360 importer cards). The substantive claim — no periodic or debounce-driven
  save trigger exists anywhere, only the explicit `"Save"` command — is still correct and re-verified;
  what was wrong was "no UI trace of it either," which this restructure asserted without checking
  `SettingsScreen.tsx` directly. An earlier draft before that stated the opposite extreme ("autosave
  is real and built"), also wrong; both wrong claims are recorded here rather than silently replaced,
  per this document's own §1.10/Part XI point about documentation drift compounding when corrections
  aren't kept visible.
- **Focus/"Zen" mode: exists as a real, honest-stub UI toggle — corrected 2026-09-10, reversing the
  "not found" claim below.** `SettingsScreen.tsx` has a "Zen mode (hide panels)" toggle, wired to
  `notImplemented("Zen mode")` exactly like Auto-save above — not a working feature, but a real,
  present control the two prior greps missed (they searched for generic terms/routes rather than the
  actual component). Restated as a caution about this document's own method, not just this one claim:
  "two independent greps found nothing" is only as strong as what was actually searched for, and this
  is the second time in this file that a keyword grep produced a false negative that a direct file
  read would have caught (see the AI-panel and rival-importer corrections above, and Part XI's
  documentation-drift discussion).

## 1.10 The largest unhedged risk

**The corpus is 76 real files, not three boards** — corrected 2026-09-09 by directly listing
`backend/testdata/`, after an earlier draft of this section (and `docs/ROADMAP.md`'s RK-8) stated "the
corpus is three boards" without re-checking it: 34 real `.kicad_pcb` (`small`/`medium`/`large`/
`small_v10`, plus 30 more from a 2026-09-01 "Track 0" sourcing pass, commit `dcb101d`), 29 real
`.kicad_sch`, and real EasyEDA + Altium (schematic/PCB) import fixtures. This is real progress, but
still nowhere near Phase 6's "a few hundred" target (S6-1), and several disclosed gaps elsewhere in
this document are still justified by "absent from the small original 3-tier set" — those bets are
somewhat less bad than "your three" now, but the underlying risk (real user boards will not resemble
whatever the corpus happens to contain) doesn't go away until the corpus is genuinely large and
diverse. This is also Phase 6's own first prerequisite (Part VIII step 1 below, `docs/plan/
phase_06.md`'s R-AI-1) — in progress as of 2026-09-09, not "hasn't happened."

---

**Proposed design, not yet built — this is Phase 6 (AI-Assisted Design) of `docs/ROADMAP.md`.**
Everything from here to Part XI is a real, reviewed design for how AI assistance and (optionally,
later) real-time collaboration would be built on top of Part I's system — none of it exists yet,
including its own first prerequisite step (corpus expansion, immediately above).

# Part II — The core insight

## 2.1 The apparent conflict, and why it dissolves

Byte-exactness and concurrent editing look fundamentally opposed. If the serialization is the truth,
there is one writer, so there is no collaboration.

The reasoning that produced that conclusion was: two clients converging on the same logical tree can
serialize to different bytes. **That is false if the whitespace spans are themselves part of the
converged state.** Convergence on a lossless tree *is* convergence on bytes.

The real obstacle is different and narrower: putting 5.9M nodes × 6 fields into a document CRDT is
hopeless on memory grounds — per-item metadata over ~35M items runs to gigabytes. That is a memory
wall, not a semantic one, and it has a standard answer.

## 2.2 The answer

**You do not need the document in the CRDT. You need the edits in it.**

- The **base** — the original parsed file — is immutable, content-addressed, and identical across
  every client and every proposal. It never enters a merge, so it costs nothing to merge.
- The **overlay** — field patches, tombstones, created subtrees — is the only mutable state.

The consequence that answers the whole question:

> **A node nobody touched is not in the overlay, so it emits its original bytes, because that is a
> slice of the source buffer. There is no code path that can alter it.**

Byte-exactness stays a structural invariant. It cannot regress silently, which is precisely the
property a semantic exporter would have downgraded to a test suite.

## 2.3 Why this is a generalization, not a replacement

**The system already has this shape.** `session_commands` replayed over an immutable source *is* an
overlay model — it just has a total order instead of a merge function, and the write lease exists to
enforce that total order.

So the change is: loosen one constraint on a structure already in place. That is a materially better
risk profile than replacing the core data model.

## 2.4 Two free side effects

**The arena's monotonic-growth problem disappears.** Under base+overlay, the arena holds only
immutable base; creates and deletes live in the overlay. The growth problem is gone without touching
the undo mechanism.

**Proposal branching becomes free.** A fork is an empty overlay over a shared base. No document copy.
This is Part IV.

---

# Part III — The overlay model

## 3.1 Base

Immutable parsed source. No field writes, no creates, no deletes. Content-addressed, shared by every
session and every proposal branch. Loaded once, cached, evictable — the same eviction mechanism
described in §1.2 already exists for exactly this purpose.

## 3.2 Overlay

Three entry kinds:

| Kind | Keyed by | Semantics |
|---|---|---|
| Field patch | `(node identity, field path)` | Last-writer-wins per field |
| Tombstone | node identity | Deletion mark against base or created node |
| Created subtree | server-assigned UUID | Ordered by a sequence structure |

Serialization walks the base and applies the overlay. Untouched node → original bytes,
unconditionally.

## 3.3 Node identity

Field patches key on identity, so base nodes need something stable beyond arena index.

- **UUID** where one exists (`footprint`, `segment`, `via`, `zone`, `gr_line`, `gr_text` — the set
  `BuildFullIndex` already covers).
- **Derived path** — the child-index chain from root — where no UUID exists. The base is immutable,
  so paths are stable by construction.

**Resolved, 2026-09-02 — no, not universally** (corrected 2026-09-09; this section previously called
it an open corpus query still waiting on §1.10's expansion, but it had already been answered a week
before this restructure). `internal/overlay`'s own `TestNodeIdentityCoverageAcrossCorpus` found
`filmscanner.kicad_pcb` (real, MIT-licensed, on the write allowlist) has real `footprint` and
`gr_text` nodes carrying **neither** a `(uuid ...)` nor a `(tstamp ...)`, and `NodeIdentity` has no
derived-path fallback for this case. This is not new breakage from the overlay work — the
already-shipped `MOVE_COMPONENT`/`DELETE_OBJECT`/`EDIT_OBJECT` can't target such a node either
(`kicad.BuildFullIndex` simply omits it) — but it means the overlay's field-patch keying inherits a
real, pre-existing gap rather than starting from a clean identity model. Flagged as necessary,
not-yet-scoped follow-up for whoever finishes R-AI-3 or next touches this corner of Phase 1/2.

**Fixed, 2026-09-14 — and the gap was bigger than the single-file citation above suggested.** A fresh
corpus-wide scan (not just `filmscanner.kicad_pcb`) found **21 of 72 boards have at least one
indexed-kind node with no native identity at all (45,835 nodes total)**, and **6 of 72 have a real
collision** (177 nodes total — `blemoisture.kicad_pcb`'s three zones sharing `(tstamp 0)` is one
instance, not the only one). The missing-identity boards are overwhelmingly real pre-KiCad-6 exports
(`(version 20171130)` or older): `boatcontrol.kicad_pcb` (7,350 missing) and
`teensy_cv_frontpanel.kicad_pcb` (29,658 missing) confirm individual `segment`/`via`/`gr_line`/
`gr_text` primitives — not footprints — simply never carried a tstamp at all in that era.
`filmscanner.kicad_pcb` itself, despite being on a modern write-allowlisted version (`20221018`),
turned out to be the anomaly on inspection: its real, pinned GitHub source has footprints with no
pads, no reference/value text, and `;;`-style comments no real `pcbnew` save ever emits — next to
`small.kicad_pcb` (KiCad 9) and `medium.kicad_pcb` (KiCad 7), where every footprint carries its
`uuid`/`tstamp`. Real `pcbnew` output was never observed missing identity on a footprint in this
pass; the genuine gap is board-level primitives on old-format boards.

The fix: `kicad.ResolveTopLevelIdentities` gives every indexed-kind top-level node a derived-path
key — its ordinal position among root's children — whenever its native value is empty or shared with
a sibling, stable for the life of a parsed document since root's children are only ever appended to
(§3.5), never reordered or spliced, and a faithful structural copy (`kicad.Document.CopyFrom`, used
to snapshot `overlay.Base`) preserves that order for the same reason byte-exact serialization
requires it to. `BuildIndex`/`BuildFullIndex`/`BuildSchematicIndex` and `internal/view` all resolve
through it now, so these nodes are addressable end to end — a client actually receives and can send
back the same id a server-side lookup resolves. `internal/session/overlay_base.go`'s
`findAmbiguousIdentities` now also treats "no native identity" as ambiguous, giving it the same safe
rebase-not-trust handling the collision case already had, rather than inventing a second key scheme
inside `internal/overlay`'s own (higher-risk, byte-exact-critical) `Serialize` walk. One more real,
pre-existing bug surfaced along the way, now fixed: `recordAppearLocked` had no ambiguity check, so
undoing the delete of such a node was silently recorded as a brand-new, end-appended
`CreatedSubtree` instead of reappearing at its real position — caught by
`TestDualWriteFidelityAcrossCorpus` against `blemoisture.kicad_pcb` once these nodes became
addressable (and therefore deletable-and-undoable) for the first time.

## 3.4 The load-bearing problem: generated formatting must be deterministic

A created node needs `Leading` whitespace. Today it is copied from the previous sibling at creation
time. Under concurrent creation, the previous sibling is not known until after merge.

> **Rule: whitespace for created nodes is derived at serialization time from converged position,
> never stored at creation time.**

Indentation from depth, separators from a fixed rule, number formatting from KiCad's own convention.
Same converged state → same bytes, regardless of the order updates arrived.

This is the single assumption the design rests on. Part IX is the spike that validates or kills it.

## 3.5 Insert order

A sequence structure gives deterministic convergence. This platform's own top-level insertion order
(append every new top-level node to the end) is already deterministic-but-arbitrary, established
empirically during Phase 2 — sufficient, since KiCad's own insertion order was found not to be
semantically meaningful either.

## 3.6 What degrades, stated plainly

**This section applies to Part V only.** Under a total order (Parts III and IV, i.e. Phase 6), none
of it applies — which is the strongest available argument for the build order in Part VIII.

**Server-side pre-validation weakens.** Today every mutation is gated before apply: lease held,
target exists, not locked, version current, params in range, `NACK` otherwise. Concurrent overlay
edits apply locally first. The server can refuse to relay an invalid update, but the originating
client has already applied it and must roll back.

- `locked` becomes advisory — detected and reconciled rather than rejected. Acceptable: it is user
  intent, not a security boundary.
- Param range checks move to serialization-time validation plus DRC.
- **Anything that is a security boundary does not live in this layer at all.** Tenant isolation,
  permissions and quotas stay in the HTTP/WS auth path, unchanged.

**Rollback is its own workstream, not a footnote.** A locally-applied edit that gets silently
reverted is a product design problem — flicker, toast, whether the next edit compounds on the wrong
base.

**Undo becomes per-actor** rather than a global stack. Correct for multiplayer, but a behavioral
change; the exact-inverse mechanism is replaced by tombstone un-deletion.

---

# Part IV — The AI layer

## 4.1 Agents are branch writers

**A proposal is a second overlay over the same base.** The agent applies operations to its overlay,
DRC runs against the serialized result, and the human reviews a diff. Merging is an overlay merge.

The agent is not a privileged code path. It gets no lock, races no human, and touches nothing
unreviewed.

What this buys, with no extra mechanism: nothing lands unreviewed; failed proposals cost nothing;
multiple proposals can run in parallel and be compared; every agent edit lands in the same log with
the same undo as a human's.

## 4.2 This does not need collaboration

Under the existing write lease, a proposal is simply a second overlay that the single writer chooses
to apply. No CRDT library, no merge-conflict UX, no concurrent-editing product risk.

This is why Parts III and IV are Phase 6 and Part V is not a phase at all.

## 4.3 Typed operation API

The agent does not write fields. It calls operations: `place_footprint`, `route_net`,
`set_net_class`, `add_via`, `create_zone`, `move_component` — the same vocabulary as the existing
action enum (`docs/architecture/session-and-protocol.md`).

This gives validated parameters, per-operation permissions (an agent may route but not edit the board
outline), and a surface that matches how an engineer describes work, which makes it a natural tool
interface for a model.

## 4.4 Context is queryable, not dumped

Boards vastly exceed any context window. The agent gets a query interface: netlist, current DRC
violations, board dimensions and stackup, component list with values and footprints, a described
region of interest — plus retrieval over the component library.

## 4.5 The verification loop is the product

```
propose → serialize fork → real KiCad DRC → violations feed back → iterate → human reviews diff
```

Real DRC as the signal is what makes this trustworthy rather than plausible.

**Start with DRC violation triage and fix proposals.** Bounded, objective success criterion, small
reviewable diffs, immediately useful. Autorouting and auto-placement are the obvious ambitions and
much harder; same substrate, later. This ordering is `docs/plan/phase_06.md`'s own recommended first
milestone.

## 4.6 Rate limiting

LLM calls are a third cost profile, distinct from both WS mutations and `kicad-cli` invocations —
externally metered, so they need platform-wide backpressure, not only per-account fairness.

---

# Part V — Collaboration (option, not a phase)

## 5.1 What the swap is

Replace the overlay's total order with a CRDT (Yjs or Automerge; Yjs leans ahead on maturity, but
that is a preference, not a finding). Base is untouched. Serialization is untouched. Everything in
Part III §3.6 comes due at this point and only at this point.

## 5.2 Sync layer

One room server per active project holding base plus live overlay, WebSocket fanout, sharded by
project ID. Rehydration is source blob plus overlay log, so eviction is cheap — §1.2's existing
eviction mechanism already does the hard part; nothing new needs inventing here, only triggering at
the right layer.

**Awareness channel**, ephemeral and never persisted: cursors, selections, "user X is routing GND."
In practice this prevents collisions more than merge semantics do. Geometric conflicts — two traces
through the same space — are correctly *not* the merge function's problem. They merge fine and DRC
catches them, because that is a design conflict, not a data conflict.

## 5.3 The gate

**Trigger for building this: evidence that single-writer is blocking real adoption. Not a date.**

Nobody has used the tool at scale yet. The write lease is a ceiling for *teams*; it is not a ceiling
for one engineer laying out a board, which is who tries a new EDA first. If the first complaints are
about import fidelity, speed, or missing features, this section stays unbuilt and the byte-exact
guarantee turns out to have been the right trade all along. This is why real-time collaboration has
**no phase number** in `docs/ROADMAP.md` — assigning one now would misrepresent it as scheduled work.

---

# Part VI — Verification and the KiCad boundary

Unchanged from what is built (§1.4 above; full detail in `docs/architecture/manufacturing-and-
batch-tooling.md`). Restated here because Phase 6's verification loop (§4.5) depends on it directly.

## 6.1 Sandbox

Fixed-size worker pool. Each job: copy serialized state to scratch, exec `kicad-cli` under
`exec.CommandContext` with wall-clock timeout, memory/CPU limits, no network, read-only base
filesystem outside scratch, non-root user; wipe scratch unconditionally.

Correctness requirements learned empirically and not to be re-derived:

- **Drain stdout/stderr concurrently** — `Output()`/`CombinedOutput()`, never a hand-rolled
  `StdoutPipe` reader, which deadlocks on a large DRC report.
- **Kill the whole process group** on timeout; `CommandContext`'s default signal reaches only the
  immediate child.
- **Exit code signals crashed-vs-ran only.** `pcb drc` exits `0` whether it found 0 or 2,087
  violations. The JSON body's arrays are the only source of truth. A real failure exits `3`.
- **Pin the binary version in the image**, upgraded deliberately with the matrix re-tested.
- **No progress streaming exists.** Any progress UI can show queued/running/done, nothing finer.

## 6.2 Version capability

Two registered builds. KiCad 7.0.11 lacks `drc` and `erc` entirely and cannot open KiCad-9-format
files — two of three corpus tiers. `kicad/kicad:9.0` has both and opens all three.

**This surface does not shrink.** KiCad 7/9/10 have already diverged on net representation, subcommand
availability, and openable-format ceilings, and KiCad keeps shipping. Route by file version
explicitly; never assume the boundary is version-agnostic. This is a genuine advantage of the
base+overlay design over a semantic exporter: it stays an import-side and sandbox-side problem rather
than becoming a permanent per-version *writer* maintenance burden.

## 6.3 Latency and shape

Measured: `medium` ~1.4s, `large` ~42s. Synchronous is defensible for medium-and-below; 42s of pinned
worker is a capacity problem, not just latency, since a handful of concurrent large-board users
saturates the pool. **The wire protocol stays job-shaped regardless**, so switching to async later is
not a protocol change.

Separately, a real tier-2-routing latency spike (`docs/spikes/phase02_tier2_latency_spike.md`,
2026-08-13) measured a client-side obstacle-index query at p99 ≈0.001-0.002ms versus a same-machine
server-round-trip floor of p99 ≈0.9-1.2ms, against Phase 7's ≤8ms budget — confirming a client-side
obstacle index (not this section's server-side batch-tooling boundary) is the right shape for that
different, higher-frequency query. This section's own latency numbers are about batch DRC/export, a
fundamentally different request shape and rate than Phase 7's live routing work.

## 6.4 Import codecs

One interface per format, a pure translator between foreign format and this platform's tree. No
knowledge of overlays, rendering or sessions. EasyEDA is the one format actually built and verified
(§1.7); the interface is designed to add more, but only EasyEDA has a real fixture behind it.

**Every codec emits a fidelity report, and an unrecognized construct produces a warning entry, never
silence.**

---

# Part VII — Live DRC (proposed design, Phase 7)

Client-side, incremental, in a Web Worker: clearance, shorts, minimum width, self-intersection,
dangling endpoints, annular ring. All spatially local, so a spatial index makes them cheap per
pointer-move.

Server-side, on demand, authoritative: everything needing global state or fab-specific rules —
pours, thermals, length matching, impedance, ERC.

**One rule set, two scopes.** Define the rules once as data and evaluate the same specification on
both sides. Two independent implementations will drift, and the drift shows up as "client said clean,
manufacturing rejected it." Client DRC is advisory and never gates an export.

This design belongs to `docs/plan/phase_07.md` (Live DRC & Tier-2 Routing) — nothing in this section
is built. Rendering, platform, and export mechanics that **are** built live in Part I (§1.5, §1.4,
§1.6) with pointers to their topical subdocs, not here.

**Open, carried from an earlier version of this document:** BOM is derived from schematic symbol
fields, keyed by symbol UUID. Under multi-sheet hierarchy, whether that means the definition-level
symbol or the instance path gives different, both plausible-looking, silently wrong quantities. Moot
today (no hierarchy exists — §1.3), live the moment R-SCH-8 is built (tracked in Part X).

---

# Part VIII — Build order (Phase 6)

| # | Step | Depends on | Notes |
|---|---|---|---|
| 1 | **Corpus** | — | Few hundred real KiCad boards, real EasyEDA projects. Prerequisite for 2, 3, and the fidelity report. **In progress**: 148 real files as of 2026-09-09, up from 3 at this doc's original writing — still short of the target. |
| 2 | **Formatting spike** | 1 | Part IX. Validates or kills the design in about a day. **Done — ran 2026-09-02, verdict PASS** (corrected 2026-09-09; this row previously said "Not started," wrongly — see `docs/spikes/track1_overlay_formatting_spike.md`). |
| 3 | **Overlay refactor** | 2 | `session_commands` → base+overlay. Same total order, same lease, no user-visible change. This is the step that buys optionality. **Dual-write step done, corpus-verified 2026-09-10**: `internal/overlay` (base+overlay merge, nested-path field patches, tombstone deletion) exists and is corpus-tested (commit `694f385`), promoted from the Track 1 spike. The obvious naive wiring — re-serialize+re-parse after every mutation — was benchmarked and rejected (~373ms/482MB per mutation on `large`, `tmp/planning/track4_2_rematerialize_benchmark.md`). Dual-write (keep the live arena mutation, additionally record equivalent overlay entries via a new `Session.baseSnap`/accumulator, exposed as `Session.OverlaySnapshot()`) is now built and wired into every mutation path (`Apply`, `EditObject`, every `Create*`, `DeleteObject`, undo/redo, `Compact`) — verified against all 72 real corpus boards via a 500-random-mutation property test, zero mismatches. Found and fixed along the way: two real, structurally-unaddressable-via-`FieldPatch` cases (FLIP, a direct-atom patch like `gr_text`'s text, a footprint's first non-zero rotate) handled by rebasing instead; a real CRLF-handling bug in `internal/overlay`'s own indent detection (fixed in the shipped package); and real, confirmed-in-the-wild duplicate-identity nodes (`blemoisture.kicad_pcb`'s three zones sharing `tstamp 0`) requiring an ambiguity check before trusting identity-keyed Tombstone/FieldPatch operations. Real measured costs: a field patch is ~750ns/op regardless of board size; a created subtree is ~12-75µs; building a fresh `Base` costs 20ms (medium) to 365ms (large); **holding one `Base` alongside the live document costs +200MB retained on the `large` board (~3.6× its 56MB source size)** — a real, now-measured (not estimated) memory cost, see `docs/plan/phase_06.md`'s R-AI-3 entry for the full write-up. Not built here, correctly out of scope: the R-AI-4 consumer (an AI proposal holding its own overlay against the same frozen Base). |
| 4 | **AI as branch writer** | 3 | Works on single-writer overlays. Serves the AI pillar directly. Not started. |
| 5 | **CRDT swap** | 4, evidence | Only when single-writer demonstrably blocks adoption (Part V). Has no phase number. Not started. |

Steps 3 and 4 are the point of Phase 6. They are useful immediately, they do not require multiplayer,
and they turn step 5 from a rewrite into a swap if it's ever needed.

---

# Part IX — The spike

Gates everything downstream. Cheap. Should be run before step 3 is scheduled.

**Status: done. Ran 2026-09-02, verdict PASS** — `docs/spikes/track1_overlay_formatting_spike.md`.
Corrected 2026-09-09: this section previously read as a pending spec with no stated result, which
readers could easily mistake for "not yet run." Step 3 (overlay refactor) is not blocked by anything
this spike found.

## 9.1 Two success criteria, both required

A formatting function that always emits four spaces and never a trailing zero is perfectly
deterministic and would pass a naive check, while producing files that read as machine-generated to
anyone diffing them — a direct violation of a standing non-negotiable. Both criteria below are
required for exactly this reason.

**Criterion 1 — order independence.** Two clients apply the same set of concurrent edits over one
base in different orders. Both serialize. Output must be byte-identical.

**Criterion 2 — indistinguishability.** Every generated line must be indistinguishable from one real
KiCad authored. Checked **against real corpus lines of the same node kind**, not against a rule
inferred from memory. Deterministic garbage is still garbage.

Criterion 2 is why the spike depends on step 1. Without a corpus there is nothing to check against.

## 9.2 Coverage

The spike must cover at minimum: a created node at each nesting depth; a created node as first,
middle and last child; number formatting across integers, decimals and trailing-zero cases; quoted
string atoms with escapes; and concurrent creation of siblings by two actors. Whichever node kinds
the corpus shows are most commonly hand-edited should be prioritized over exotic ones.

## 9.3 Outcome

**Actual outcome: PASS (2026-09-02).** Order independence holds cleanly; indistinguishability holds
for the mechanism the spike introduces (base-derived indentation), correct for both real format
families the corpus spans, with one real pre-existing gap surfaced and separately tracked (§4.3 of
the spike report — since fixed, commits `538ea07`/`0ee0e99`). Step 3 (overlay refactor) is not
blocked, and its dual-write step is **done, corpus-verified 2026-09-10** — see §3.3's correction above
and Part VIII's own row 3 for the full detail.

(Had it failed, the fallback would have been the existing total order with AI proposals still
reachable via single-writer overlays, since Part IV never depended on concurrency — recorded here for
completeness, not because it happened.)

---

# Part X — Open questions

| Question | Blocks | Status |
|---|---|---|
| Can generated whitespace be a pure function of converged state, meeting both criteria? | The whole Phase 6 design | **Resolved: PASS, 2026-09-02** (Part IX) |
| Does every editable base node kind have stable identity? | Field patch keying | **Fixed for addressability 2026-09-14; derived keys drifted after deletes, fixed 2026-10-24 by session-owned ids (`docs/spikes/pre_phase_6_findings.md`) — `kicad.ResolveTopLevelIdentities`'s derived-path fallback** (§3.3), closing a gap corpus-measured at 21/72 boards missing identity and 6/72 with a real collision, not just the one file this row originally cited |
| Multi-sheet instance-path identity | Schematic↔PCB sync under hierarchy | Open since Phase 3; R-SCH-8 not built, and whether it's even required was never formally decided (`docs/plan/phase_03.md`) |
| BOM identity under hierarchy: definition or instance? | Quantity correctness | Open, currently moot (no hierarchy exists) |
| Yjs performance for edit-set-shaped data at real volumes | The (unphased) CRDT swap library choice | Unmeasured |
| Is single-writer blocking adoption? | Trigger for the (unphased) CRDT swap | **No users at scale yet** |
| Export/DRC version routing per corpus tier | Correctness on 2 of 3 tiers | Verify, don't assume |
| Are hosted footprint/symbol libraries redistributable under a commercial SaaS? | Public launch, both library types | **Open, legal — engineering proceeded ahead of sign-off** (`docs/plan/phase_02.md`, `docs/plan/phase_03.md`) |
| Whether a frontend focus/"Zen" mode exists at all | §1.9's corrected placeholder claim | **Resolved, reversed 2026-09-10: it exists, as an honest `notImplemented()` stub in `SettingsScreen.tsx`** — the "not found" verdict here was itself wrong, see §1.9 |

---

# Part XI — Risks and honest caveats

**The corpus is 76 real files, growing toward "a few hundred," not three boards.** Stated in §1.10 and
repeated here because it is still the top risk in the system even after the 2026-09-01 Track 0
sourcing pass — 76 is real progress, not a finished job.

**Reasoning from architecture, not from having built an overlay CRDT.** It is a less standard shape
than document-CRDT, so more is modeled by hand, and library performance for this data shape is
unverified. The core claim — untouched bytes never enter the merge, so byte-exactness holds
structurally — is independent of library choice and is exactly what Part IX tests.

**The fidelity report is unbacked.** Every other verify-don't-guess win in this project came from
running the real tool against real files. The EasyEDA importer has no reference implementation behind
it. Loud failure on unrecognized constructs is the only real mitigation.

**Multiplayer's value is unvalidated.** Part V is gated on evidence for exactly this reason.

**Cross-platform import contradicts this project's own stated scope, and that contradiction is
unresolved.** `docs/ROADMAP.md` names additional EDA import as explicitly deferred beyond this entire
arc; EasyEDA import was built and shipped anyway (§1.7), justified by an uncommitted planning file
rather than any `docs/plan/` document. This is either a roadmap line that should be corrected, or
real scope creep — recorded as genuinely undecided, not resolved unilaterally by this document.

**Documentation drift is a live risk to the method itself, and it has now materialized three times in
one restructure.** The first time: an earlier version of this document, and `docs/plan/phase_03.md`/
`docs/architecture/phase_03.md` (now archived), stated the schematic editor as "not started"/"planned"
for nearly two full days after it had actually shipped, and no phase document anywhere mentioned the
EasyEDA importer or the Gerber/drill export at all until 2026-09-01. The second time: this document's
§1.9 originally listed the AI assistant panel, a rival-importer plugin surface, autosave, and a
focus/"Zen" mode as present-but-non-functional placeholders. The third time was this restructure
itself getting it wrong in the other direction: a first-pass keyword grep during this very rewrite
found no trace of any of the four and, rather than investigate further, guessed that autosave "must
have shipped" without re-checking — exactly the kind of unverified claim this project's own discipline
exists to prevent. A second, more careful pass (real file paths, not just keywords) found the AI panel
and the importer hook are both real (§1.9), and that the autosave guess was simply wrong — it doesn't
exist. Nothing dishonest happened any of the three times — every gap was a real, disclosed choice, and
the wrong guess was caught before it shipped in this document rather than after — but this project's
core asset is that its written record is trustworthy enough to build the next verification on, and
that asset erodes exactly this way: quietly, one unverified claim at a time, until a reviewer can no
longer tell what's real without re-deriving it from git history or a grep. **A per-phase status
update in the same commit — or at latest the same day — as the feature it describes is the actual
fix, not a periodic restructure like this one**, which will itself go stale the same way if it isn't
kept current.

---

## Appendix — Decisions and reasons

| Decision | Reason |
|---|---|
| Base immutable, only edits collaborative | Untouched bytes never enter a merge, so byte-exactness stays structural |
| Overlay instead of entity graph | Preserves the guarantee a semantic exporter would downgrade to a test |
| Overlay as a `session_commands` refactor | Loosens one constraint on an existing structure rather than replacing the core |
| Generated whitespace derived at serialize time | Only way concurrent creation converges to identical bytes |
| AI proposals as overlays, not a privileged path | Same validation, same log, same undo; forking is free |
| AI (Phase 6) sequenced ahead of routing/sourcing (Phases 7-8), not after | It's one of the product's two main pitches (`docs/ROADMAP.md` Positioning) and has no technical dependency on either |
| Collaboration is evidence-gated with no phase number | Multiplayer's value is unvalidated and single-writer is not a ceiling for the first users |
| KiCad remains the DRC/ERC authority | Checks are the engine professionals trust, not a reimplementation |
| Client DRC advisory only | One rule set, two scopes; drift shows up as a rejected manufacturing order |
| Corpus before everything | Every "verified" claim and the spike's second criterion depend on it |
| Single-instance topology, not multi-instance sticky routing (§1.2) | No doc anywhere states a multi-instance need; sticky routing solves a problem with no stated evidence |
| Session eviction by idle timeout + resident-count backstop, not resident bytes (§1.2) | No live per-session byte-size hook exists yet; count is a safe, buildable approximation, env-configurable pending real usage data |
| This document, ROADMAP.md, and every phase plan doc rewritten together (2026-09-09) | A whole-system architecture doc citing per-phase docs that are themselves stale just relocates the drift problem (Part XI), not fixes it |
