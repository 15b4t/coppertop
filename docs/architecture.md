# Architecture — Browser-Based EDA with Overlay Editing, AI Proposals, and Optional Collaboration

**Project:** AI-Native PCB Engineering Platform

**Document:** Whole-of-system architecture reference — the cross-phase synthesis. Describes the
system as one coherent design spanning what is built and what this project is building toward,
clearly marked where that line falls.

**Version:** v0.2.0 (rewritten 2026-09-01 against the current codebase, alongside a pass that
corrected several phase documents that had gone stale — see "Relationship to existing docs" below)

**Status:** Mixed, honestly, and stated precisely so a reader doesn't have to guess which parts to
trust as fact. Parts I and VI describe **what is built**, verified against the real codebase as of
2026-09-01 (commit `109dbb3`), not carried forward unchecked from an earlier draft. Parts III, IV and
VIII describe a **proposed refactor and extension** that has not been started. Part V describes an
option the design deliberately preserves but does **not** commit to. Part IX gates everything
downstream of Part III.

**Relationship to existing docs:** this supersedes `tmp/planning/architecture_full_draft.md` (an
uncommitted, user-authored working draft this document was built from) as the checked-in reference.
It does **not** supersede `docs/architecture/phase_01.md` through `phase_05.md`, which remain the
authoritative per-phase mechanism record with real file/function citations — this document is the
cross-phase synthesis, they are the detailed ledger. **Where this document and those disagree about
what exists, the phase documents are correct; report the discrepancy rather than trusting whichever
is more convenient.** As of this writing they agree — this document was written in the same session
as a pass that corrected `docs/ROADMAP.md`, `docs/plan/phase_02.md`–`phase_05.md`, and
`docs/architecture/phase_02.md`–`phase_04.md`, all of which had drifted from the real, shipped state
(see `docs/ROADMAP.md`'s "Work built outside the documented phase sequence" section for exactly what
that pass found, and Part XI below for why that drift happened and what stops it from being a
one-time cleanup).

---

## 0. How to read this

The single most important framing, and the one earlier drafts of this design got backwards:

> **The overlay model is the AI substrate. Collaboration is a later option it happens to preserve.**

Earlier versions treated overlays as an on-ramp to multiplayer, with AI as a beneficiary. That
framing pushed the whole thing into a "future arc" and made it compete with a dated MVP. It is the
wrong way round. The AI-as-writer capability — fork, propose, verify, review a diff, merge — needs
overlays and nothing else. No CRDT library, no merge UX, no concurrent-editing product risk.

That distinction is what makes Parts III and IV near-term work and Part V evidence-gated.

**Non-negotiables carried forward unchanged.** Byte-exact round-trip remains a *structural*
guarantee, not a tested property. Generated content remains indistinguishable from KiCad-authored
content. Real KiCad remains the authority for DRC/ERC. Nothing in this document trades any of these
away — an earlier draft did, and that was the error this revision exists to correct.

---

# Part I — What exists today

Recorded honestly, because the written plans and the real state have drifted apart before (see Part
XI) and a newcomer reading only the plans could be misled again if this section isn't kept current.

## 1.1 Built and working

**Core PCB editing.** Place components, draw traces and vias, create zones, graphics and board text,
edit object fields, delete, undo/redo, save, reopen. Full object lifecycle protocol
(`CREATE_TRACE`/`CREATE_VIA`/`CREATE_FOOTPRINT`/`CREATE_ZONE`/`CREATE_GRAPHIC`/`CREATE_TEXT`/
`DELETE_OBJECT`/`EDIT_OBJECT`) with undo across creation and crash-recovery replay.

**Schematic editor.** Complete enough to be a real second editor, not a stub: symbol placement and
search, wiring/junctions/labels/no-connect flags (no bus wires — a disclosed gap, §1.4), auto/manual
reference annotation, real ERC, real netlist generation delegated to `kicad-cli`, and
schematic→PCB sync that generates a real board layout (forward-instantiation only — see §1.4).
`docs/plan/phase_03.md`/`docs/architecture/phase_03.md` now describe this accurately as of
2026-09-01; for nearly two days after this editor shipped, they did not (Part XI).

**Verification.** Real `kicad-cli` DRC and ERC via a sandboxed KiCad 9.0 container, with violations
mapped back to on-canvas positions by UUID.

**Editing aids.** Ratsnest from live net assignments, adaptive grid snap, spatial-grid hit-testing,
layer visibility, a global command palette wired to real Save/Undo/Redo/DRC/ERC/netlist actions.

**Import.** EasyEDA project import (`internal/convert`, Docker/`pcbnew`-based), shipped and tested
against a real sourced fixture, with a fidelity report stating what was and was not preserved. **This
scope is not described in any phase's plan document, and directly contradicts
`docs/ROADMAP.md`'s own "multi-EDA import is deferred beyond this arc" line** — recorded there as a
real, unresolved scope conflict for Product to decide, not smoothed over here.

**Manufacturing export, partial.** Gerber and drill export are real, via the existing `kicad-cli`
batch-tooling boundary, wired to real frontend downloads — shipped ahead of the phase that formally
owns this scope (Phase 5, not started). Pick-and-place, BOM, and distributor pricing/stock
integration are not built.

**Platform.** Accounts, sessions, tenant isolation, content-addressed deduplicated blob storage with
refcounting, event-sourced revisions, per-account storage and project quotas, two-tier rate limiting.

## 1.2 Placeholders, honestly labelled

Present in the UI, explicitly non-functional: the AI assistant panel, additional rival-tool importers
beyond EasyEDA (Eagle, Altium, and others `internal/convert`'s plugin map lists but has never verified
against a real fixture), pick-and-place/BOM/distributor-pricing manufacturing outputs, auto-save, and
focus ("Zen") mode. These render a "not implemented" state rather than a broken feature.

## 1.3 The representation, in brief

Full derivation lives in the arena document; the summary that matters here:

- The whole tree is one `[]nodeRec` slice. Six integers per node, **zero pointers**, so the GC skips
  the entire structure. 142 MB for a 5.9M-node board versus 531 MB for the naive pointer design.
- Text is offset pairs into the original file, plus an append-only pool for text that isn't in the
  file. Reading text is free — a view into bytes already in memory.
- Children form a **ring**; the parent stores only `tail`, from which `first` is recoverable. O(1)
  append with one link field.
- `tail` doubles as the kind discriminator (`-2` = atom), avoiding a seventh field worth +23 MB.
- Every byte of original whitespace is captured on some node's `Leading` or a list's `Trailing`.

The last point is the load-bearing one for everything downstream: **byte-exact round-trip holds by
construction**, because for anything untouched, the bytes written out are the same bytes read in,
addressed by offset the whole way.

## 1.4 Known gaps, disclosed

Real, current, and corrected against the actual codebase — not carried forward unchecked from an
earlier version of this document, one entry of which (below) turned out to already be fixed:

- `fp_arc` not transformed on flip.
- Copper trace arc flattening implemented against the format contract but unverified — no corpus
  board contains one.
- `gr_circle`/`gr_rect` on Edge.Cuts unimplemented (straight-segment outlines only).
- Zone fill does not yet treat footprint pads as obstacles (mitigated by running real DRC after zone
  creation, not silently left uncorrected).
- `.kicad_pro` is not revisioned — a single current-state blob, not a per-revision history the way
  `.kicad_pcb` saves are.
- CSRF not yet added (no cookie-based session flow exists yet to make it a live concern).
- No canvas hit-test/selection for an existing zone — creatable, not yet selectable/editable/
  deletable from the browser.
- **No `CREATE_BUS`** — bus wires are not a supported schematic object at all, despite R-SCH-2's
  original scope naming them.
- **Schematic→PCB sync only ever adds new footprints** — it never reassigns net connections on
  already-placed pads, and never flags a part removed from the schematic.
- **No multi-sheet schematic hierarchy** — and whether it's even required was never formally decided
  as a recorded product call; implementation just assumed single-sheet is enough.
- **No per-project local symbol or footprint library** — a project is portable only via the hosted
  libraries it references, not a self-contained local copy.
- `.kicad_sch`'s byte-exact round-trip guarantee is tested piecemeal (corpus round-trip tests,
  per-object create/delete round-trip tests) but not wired into one blocking gate the way T-1 enforces
  the PCB-side guarantee.
- The schematic editor's own usability check (a timed session with real KiCad users) has never been
  run.

**Fixed, since an earlier version of this document flagged it as an unresolved, interacting risk**: a
footprint's sub-element (pad/text) identities used to regenerate randomly on every replay instead of
being derived deterministically. This silently broke the event-sourced save path's byte-for-byte
revision-download verification for any project containing a session-created footprint — replay
produced different pad UUIDs than the in-memory AST, so the hash comparison failed on a board that
was never actually wrong. Fixed by deriving each sub-element's identity from the footprint's own
server-assigned UUID plus its fixed walk position (`kicad.NewDeterministicUUID`), so replay reproduces
the exact same identities the original live call produced. **The general lesson outlives this
specific fix**: an event-sourced save path makes replay byte-significant in a way a direct-
serialization save path never was — any future "not yet observable" justification for a similar gap
should be checked against replay specifically, not just against the live/happy path. This is directly
relevant to Part III below, since the overlay refactor makes replay even more central, not less.

## 1.5 The largest unhedged risk

**The corpus is three boards.** Nearly every "verified against real data" claim in this project rests
on `small`, `medium`, and `large`. Several disclosed gaps above are justified by "absent from both
corpus boards." Those are bets that real user boards resemble your three, and they will not. The
first arc-routed RF board hits several at once.

This is also a hard prerequisite for Parts III, IV and IX. It is the highest-leverage work available
and it is not architecture work, which is probably why it hasn't happened.

## 1.6 Process topology and session residency

**Decision: single-instance, with an eviction policy, not multi-instance sticky routing.**

`ProjectRegistry`/`SchematicRegistry` (`cmd/server/registry.go`) cache one in-process, in-memory
session per project — the parsed AST, undo/redo stacks, and net table — the first time anyone opens
it. Before this section's fix landed, that cache never shrank except on project deletion: "open" meant
"opened once since process start," not "someone is editing." Two consequences, independent of each
other:

- **Unbounded memory.** A large open project costs real, measured memory — see
  `backend/bench_results/README.md`: median ~1.3MB across the corpus, but up to ~286MB on the largest
  real board on hand (`jetson-agx-thor-baseboard.kicad_pcb`, 11.6M nodes). A project opened once,
  years ago, by a user who never came back, still holds that memory today.
- **No multi-instance safety.** A project's session exists in exactly one process's heap. Nothing
  routes that project's connections to that specific process, and patch fanout doesn't cross
  processes. Running two backend instances behind a load balancer would let two viewers of the same
  project each hold a valid-looking Postgres write lease, each mutate their own independent in-memory
  copy, and never see each other's edits — worse than no lease at all, since the Postgres lease makes
  this look safe when it isn't.

**Why single-instance, not sticky routing:** nothing in `docs/ROADMAP.md` or any `docs/plan/phase_0N.md`
states a target concurrent-user or concurrent-project count, or any multi-instance deployment need —
checked directly before this decision was made, not assumed. Sticky routing (consistent hashing or a
project→instance table at the load balancer, lease enforcement moved to the process layer) is a
materially larger build that would be solving a scaling problem this project has no stated evidence
for yet. If that changes — a real multi-instance deployment becomes necessary — this decision should
be revisited as its own decision, not organically grown into by patching around single-instance
assumptions.

**What single-instance means in practice, as built:**

- Every WS connect, message, and close is tracked per cached router (`connCount`, `lastActive`) —
  bookkeeping the generic `Registry[T]` shell does itself, so it applies identically to both the PCB
  and schematic registries without either concrete router type needing to know about eviction.
- **Idle eviction**: a cached router with zero active connections, idle past `EVICTION_IDLE_TIMEOUT`
  (default 20 minutes), is dropped from the cache. Piggybacked on every `routerFor` call (every new
  connect, and every one-shot HTTP handler that touches a project) rather than a background ticker —
  this codebase has no periodic-goroutine pattern anywhere else, and connects/requests are frequent
  enough to sweep promptly. Runs under the same lock as the cache lookup it piggybacks on, so a sweep
  can never race a connect for the same project.
- **Resident-count backstop**: if the registry grows past `EVICTION_MAX_RESIDENT` (default 200) even
  with connections open elsewhere, the oldest-idle entries are evicted first, down toward the cap.
  This is a project-count cap, not a byte cap — the review's original framing wanted a "total resident
  bytes" LRU, but nothing in this codebase exposes a live per-session byte-size hook today (the
  `bench_results` measurement above is an offline, one-shot tool, not a running gauge). Approximating
  with count instead of bytes was a deliberate scope cut for this pass, not an oversight.
- **A resident project is never evicted while it has an active connection**, regardless of how idle it
  looks or how far over the cap the registry is — this is a hard invariant, not a heuristic: evicting
  a router a live `*ws.Conn` is still attached to would silently drop every message that connection
  sends afterward, since `HandleMessage`/`HandleClose` look the router up by project ID and do nothing
  on a cache miss.
- Both knobs are env-configurable (`EVICTION_IDLE_TIMEOUT`, `EVICTION_MAX_RESIDENT`), not hardcoded,
  following the same pattern ISS-03's `CHECKPOINT_PROMOTION_BYTES`/`CHECKPOINT_RETENTION_DEPTH`
  established — because, as above, nothing in this project's own docs states the deployment scale a
  hardcoded number would need to be correct for. The defaults are reasoned placeholders, not measured
  facts; retune them once a real RAM ceiling and usage pattern exist to measure against.

**Disclosed, deliberate scope cut: eviction does not force a checkpoint first.** The original review
wanted eviction to "ensure a checkpoint exists" before dropping a session, so the next re-open replays
from a recent checkpoint rather than from the original upload. This is a *performance* concern, not a
*correctness* one — ISS-03's retained-checkpoint mechanism already makes `Reconstruct` correct from
whatever checkpoint exists (or the original source, if none does) regardless of when or why a session
was evicted; no data is ever at risk. Wiring a forced checkpoint into the eviction path safely means
reusing `handleSave`'s checkpoint-promotion logic (`cmd/server/handlers.go`), which is deeply coupled
to the save-request flow (new blob write, `revisions` insert, demotion/thinning) — extracting a
safely-reusable subset of that path is real, separate work, not a small addition to this one. Left as
a known follow-up rather than rushed: the cost of not having it is bounded (a replay from the nearest
existing checkpoint or, in the worst case, the original upload — both already-supported, already-
correct paths), not unbounded or unsafe.

**Not built in this pass, and why:** multi-instance sticky routing (no stated need, see above); a
true resident-*bytes* LRU (no live per-session byte-size hook exists to measure against, see above).

---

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

**You already have this shape.** `session_commands` replayed over an immutable source *is* an
overlay model — it just has a total order instead of a merge function, and the write lease exists to
enforce that total order.

So the change is: loosen one constraint on a structure already in place. That is a materially better
risk profile than replacing the core data model, and it is why this design survives objections the
earlier entity-graph proposal did not.

## 2.4 Two free side effects

**The arena's monotonic-growth problem disappears.** The arena has no free list — deliberately, since
removal-only-rewrites-links is what makes remove/re-insert an exact inverse and therefore the undo
mechanism. Under Phase 1 that was fine because nothing was created after parse. Object lifecycle
changed that, and routing is churn-heavy over hours-long sessions. Under base+overlay, the arena
holds only immutable base. Creates and deletes live in the overlay. The growth problem is gone
without touching the undo mechanism.

**Proposal branching becomes free.** A fork is an empty overlay over a shared base. No document copy.
This is Part IV.

---

# Part III — The overlay model

## 3.1 Base

Immutable parsed source. No field writes, no creates, no deletes. Content-addressed, shared by every
session and every proposal branch. Loaded once, cached, evictable.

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

**Open:** whether every node kind anyone can edit has one or the other. This is a corpus query, not a
design decision, and it answers itself once Part I §1.5 lands.

## 3.4 The load-bearing problem: generated formatting must be deterministic

A created node needs `Leading` whitespace. Today it is copied from the previous sibling at creation
time. Under concurrent creation, the previous sibling is not known until after merge.

> **Rule: whitespace for created nodes is derived at serialization time from converged position,
> never stored at creation time.**

Indentation from depth, separators from a fixed rule, number formatting from KiCad's own convention.
Same converged state → same bytes, regardless of the order updates arrived.

This is the single assumption the design rests on. Part IX is the spike that validates or kills it.

## 3.5 Insert order

A sequence structure gives deterministic convergence. Phase 2 already established empirically that
KiCad's own top-level insertion order is neither obvious nor semantically meaningful, and that this
platform appends every new top-level node to the end — so deterministic-but-arbitrary is sufficient.

## 3.6 What degrades, stated plainly

**This section applies to Part V only.** Under a total order (Parts III and IV), none of it applies —
which is the strongest available argument for the build order in Part VIII.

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
base. This is the part of collaborative-editing systems that mature product teams spend years on.
Size it accordingly when it is actually built.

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

This is why Parts III and IV are near-term and Part V is not.

## 4.3 Typed operation API

The agent does not write fields. It calls operations: `place_footprint`, `route_net`,
`set_net_class`, `add_via`, `create_zone`, `move_component` — the same vocabulary as the existing
action enum.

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

Real DRC as the signal is what makes this trustworthy rather than plausible. It is the project's own
verify-don't-guess discipline applied to model output.

**Start with DRC violation triage and fix proposals.** Bounded, objective success criterion, small
reviewable diffs, immediately useful. Autorouting and auto-placement are the obvious ambitions and
much harder; same substrate, later.

## 4.6 Rate limiting

LLM calls are a third cost profile, distinct from both WS mutations and `kicad-cli` invocations —
externally metered, so they need platform-wide backpressure, not only per-account fairness.

---

# Part V — Collaboration (option, not commitment)

## 5.1 What the swap is

Replace the overlay's total order with a CRDT (Yjs or Automerge; Yjs leans ahead on maturity, but
that is a preference, not a finding). Base is untouched. Serialization is untouched. Everything in
Part III §3.6 comes due at this point and only at this point.

## 5.2 Sync layer

One room server per active project holding base plus live overlay, WebSocket fanout, sharded by
project ID. Rehydration is source blob plus overlay log, so eviction is cheap.

**Design the eviction policy up front.** Each active session currently holds a full parsed AST —
142 MB of arena alone for the large board, before index, undo stacks and render buffers — and
sessions run for hours. That is a hard per-server ceiling on concurrent open boards and it does not
improve with more servers unless sessions can be evicted and rehydrated. The mechanism already
exists; nothing triggers it.

**Awareness channel**, ephemeral and never persisted: cursors, selections, "user X is routing GND."
In practice this prevents collisions more than merge semantics do. Geometric conflicts — two traces
through the same space — are correctly *not* the merge function's problem. They merge fine and DRC
catches them, because that is a design conflict, not a data conflict.

## 5.3 The gate

**Trigger for building this: evidence that single-writer is blocking real adoption. Not a date.**

Nobody has used the tool yet. The write lease is a ceiling for *teams*; it is not a ceiling for one
engineer laying out a board, which is who tries a new EDA first. If the first complaints are about
import fidelity, speed, or missing features, this section stays unbuilt and the byte-exact guarantee
turns out to have been the right trade all along.

---

# Part VI — Verification and the KiCad boundary

Unchanged from what is built. This is the strongest decision in the project.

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
files — two of three corpus tiers. `kicad/kicad:9.0` has both and opens all three. Real KiCad 9/10
schematic and board format support has also been verified directly against real files, extending this
beyond the original 7/9 split.

**This surface does not shrink.** KiCad 7/9/10 have already diverged on net representation, subcommand
availability, and openable-format ceilings, and KiCad keeps shipping. Route by file version
explicitly; never assume the boundary is version-agnostic. Note this is a genuine advantage of the
base+overlay design over a semantic exporter: it stays an import-side and sandbox-side problem rather
than becoming a permanent per-version *writer* maintenance burden.

## 6.3 Latency and shape

Measured: `medium` ~1.4s, `large` ~42s. Synchronous is defensible for medium-and-below; 42s of pinned
worker is a capacity problem, not just latency, since a handful of concurrent large-board users
saturates the pool. **The wire protocol stays job-shaped regardless**, so switching to async later is
not a protocol change.

Separately, a real tier-2-routing latency spike (`docs/spikes/phase02_tier2_latency_spike.md`,
2026-08-13) measured a client-side obstacle-index query at p99 ≈0.001-0.002ms versus a same-machine
server-round-trip floor of p99 ≈0.9-1.2ms, against Phase 4's ≤8ms budget — confirming a client-side
obstacle index (not this section's server-side batch-tooling boundary) is the right shape for that
different, higher-frequency query. This section's own latency numbers are about batch DRC/export, a
fundamentally different request shape and rate.

## 6.4 Import codecs

One interface per format, a pure translator between foreign format and this platform's tree. No
knowledge of overlays, rendering or sessions. EasyEDA is the one format actually built and verified
(Part I §1.1); the interface is designed to add more, but only EasyEDA has a real fixture behind it.

**Every codec emits a fidelity report, and an unrecognized construct produces a warning entry, never
silence.** Silent drops are the failure mode that scales worst as foreign formats drift, and
EasyEDA's format is proprietary with no reference implementation to check against — the fidelity
report is doing far heavier lifting there than any other mitigation in the system, with nothing
behind it.

---

# Part VII — Client and platform

## 7.1 Rendering

Unchanged and correct. PixiJS/WebGL; one `Graphics` per layer baked in world coordinates; drag lifts
the selected footprint into a `HotContainer` and transforms only; re-bake on commit. Own hit-testing
over a spatial grid recomputed from live geometry on every rebake. Chunked `earcut` for zone fills so
first paint is not blocked. Client-side grid snap. Binary float32 geometry buffers for display;
anything authoritative is float64 from server state.

Back-side rendering (`scale.x = -1`, inverted rotation sense, mirrored text) is an acceptance item,
not polish.

## 7.2 Live DRC

Client-side, incremental, in a Web Worker: clearance, shorts, minimum width, self-intersection,
dangling endpoints, annular ring. All spatially local, so a spatial index makes them cheap per
pointer-move.

Server-side, on demand, authoritative: everything needing global state or fab-specific rules —
pours, thermals, length matching, impedance, ERC.

**One rule set, two scopes.** Define the rules once as data and evaluate the same specification on
both sides. Two independent implementations will drift, and the drift shows up as "client said clean,
manufacturing rejected it." Client DRC is advisory and never gates an export.

## 7.3 Platform

Accounts with hashed sessions; CSRF once a cookie flow exists. Tenant isolation checked in every
handler and on WS upgrade. Storage and project quotas checked *before* accepting bytes, tracked as a
counter, never by scanning.

Content-addressed blobs with refcounting. Note that per-account `storage_bytes_used` charges each
account fully for shared blobs, so the sum of counters deliberately exceeds physical storage. That is
the right billing choice; write it down before someone "fixes" it.

Three rate-limit tiers with genuinely different cost profiles: WS mutations (cheap, per-connection),
batch tooling (expensive, per-account, set below pool capacity so one account cannot starve the
pool), external APIs (metered elsewhere, needs platform-wide backpressure).

Distributor pricing and stock cached **platform-wide keyed by part number**, not per account — it is
public catalog data, and per-account caching multiplies external cost for no benefit. TTL respects
the distributor's actual terms, which is a contract constraint, not a tuning knob.

## 7.4 Export and manufacturing

New call sites on the existing batch boundary, plus zip packaging — the pattern Gerber/drill export
(Part I §1.1) already validates in production. Route to the version-appropriate build (§6.2) — export
was originally verified against 7.0.11 and `medium` only. Cache exports keyed on
`(doc_version, export_type)`; re-running a 42-second job for an unchanged board is exactly the
redundancy content-addressing was built to avoid.

BOM is derived from schematic symbol fields, keyed by symbol UUID. **Open:** under hierarchy, whether
that means the definition-level symbol or the instance path — those give different, both
plausible-looking, silently wrong quantities. Moot today (no multi-sheet hierarchy exists — Part I
§1.4), live the moment R-SCH-8 is built.

---

# Part VIII — Build order

| # | Step | Depends on | Notes |
|---|---|---|---|
| 1 | **Corpus** | — | Few hundred real KiCad boards, real EasyEDA projects, in CI. Prerequisite for 2, 3, and the fidelity report. Useful under every path. Not started. |
| 2 | **Formatting spike** | 1 | Part IX. Validates or kills the design in about a day. Not started. |
| 3 | **Overlay refactor** | 2 | `session_commands` → base+overlay. Same total order, same lease, no user-visible change. This is the step that buys optionality. Not started. |
| 4 | **AI as branch writer** | 3 | Works on single-writer overlays. Serves the AI pillar directly. Not started. |
| 5 | **CRDT swap** | 4, evidence | Only when single-writer demonstrably blocks adoption. Not started. |

Steps 3 and 4 are the point. They are useful immediately, they do not require multiplayer, and they
turn step 5 from a rewrite into a swap.

**The replay/save interaction gap flagged in an earlier version of this document (Part I §1.4) — the
concrete prerequisite this row used to name for step 3 — is now fixed.** It no longer blocks
scheduling step 3; the general lesson it left behind (replay is byte-significant under an
event-sourced save path) still applies and is worth re-checking once the overlay refactor makes
replay even more central.

---

# Part IX — The spike

Gates everything downstream. Cheap. Should be run before step 3 is scheduled.

## 9.1 Two success criteria, both required

An earlier draft of this design specified only the first. That was an error that would have produced
a false green light: a formatting function that always emits four spaces and never a trailing zero is
perfectly deterministic and would have passed, while producing files that read as machine-generated
to anyone diffing them — a direct violation of a standing non-negotiable.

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

Pass → step 3 is scheduled. Fail → the design is unsound, and the fallback is the existing total
order with AI proposals still reachable via single-writer overlays, since Part IV never depended on
concurrency.

---

# Part X — Open questions

| Question | Blocks | Status |
|---|---|---|
| Can generated whitespace be a pure function of converged state, meeting both criteria? | The whole design | **Spike first** (Part IX) |
| Does every editable base node kind have stable identity? | Field patch keying | Corpus query |
| Multi-sheet instance-path identity | Schematic↔PCB sync under hierarchy | Open since Phase 3; R-SCH-8 not built, and whether it's even required was never formally decided (`docs/plan/phase_03.md` §6, OQ-2) |
| BOM identity under hierarchy: definition or instance? | Quantity correctness | Open, currently moot (no hierarchy exists) |
| Yjs performance for edit-set-shaped data at real volumes | Step 5 library choice | Unmeasured |
| Is single-writer blocking adoption? | Trigger for step 5 | **No users yet** |
| Export/DRC version routing per corpus tier | Correctness on 2 of 3 tiers | Verify, don't assume |
| Are hosted footprint/symbol libraries redistributable under a commercial SaaS? | Public launch, both library types | **Open, legal — engineering proceeded ahead of sign-off** (`docs/plan/phase_02.md` D-6, `docs/plan/phase_03.md` OQ-7) |

---

# Part XI — Risks and honest caveats

**The corpus is three boards.** Stated in Part I and repeated here because it is the top risk in the
system and the cheapest to fix.

**I am reasoning from architecture, not from having built an overlay CRDT.** It is a less standard
shape than document-CRDT, so more is modeled by hand, and library performance for this data shape is
unverified. The core claim — untouched bytes never enter the merge, so byte-exactness holds
structurally — is independent of library choice and is exactly what Part IX tests.

**The fidelity report is unbacked.** Every other verify-don't-guess win in this project came from
running the real tool against real files. The EasyEDA importer has no reference implementation behind
it. Loud failure on unrecognized constructs is the only real mitigation.

**Multiplayer's value is unvalidated.** Part V is gated on evidence for exactly this reason.

**Cross-platform import contradicts this project's own stated scope, and that contradiction is
unresolved.** `docs/ROADMAP.md` names multi-EDA import as explicitly deferred beyond this entire arc;
EasyEDA import was built and shipped anyway (Part I §1.1), justified by an uncommitted planning file
rather than any `docs/plan/` document. This is either a roadmap line that should be corrected, or
real scope creep — recorded here as genuinely undecided, not resolved unilaterally by this document.

**Documentation drift is a live risk to the method itself — and it materialized once already.** An
earlier version of this document, and this project's own `docs/plan/phase_03.md`/
`docs/architecture/phase_03.md`, stated the schematic editor as "not started"/"planned" for nearly two
full days after it had actually shipped, and no phase document anywhere mentioned the EasyEDA importer
or the Gerber/drill export at all until 2026-09-01. Fixed in the same pass that produced this document
— but the fact that it happened, silently, for real shipped work, is itself the finding. Nothing
dishonest happened (every gap was a real, disclosed choice in code comments), but this project's core
asset is that its written record is trustworthy enough to build the next verification on, and that
asset erodes exactly this way: quietly, one shipped feature at a time, until a reviewer can no longer
tell what's real without re-deriving it from git history. **A per-phase status header updated in the
same commit — or at latest the same day — as the feature it describes is the actual fix, not a
one-time cleanup pass like this one**, which will itself go stale the same way if it isn't kept
current.

---

## Appendix — Decisions and reasons

| Decision | Reason |
|---|---|
| Base immutable, only edits collaborative | Untouched bytes never enter a merge, so byte-exactness stays structural |
| Overlay instead of entity graph | Preserves the guarantee a semantic exporter would downgrade to a test |
| Overlay as a `session_commands` refactor | Loosens one constraint on an existing structure rather than replacing the core |
| Generated whitespace derived at serialize time | Only way concurrent creation converges to identical bytes |
| AI proposals as overlays, not a privileged path | Same validation, same log, same undo; forking is free |
| AI before collaboration | Proposals need overlays, not concurrency; avoids all of §3.6's cost |
| CRDT swap evidence-gated | Multiplayer's value is unvalidated and single-writer is not a ceiling for the first users |
| KiCad remains the DRC/ERC authority | Checks are the engine professionals trust, not a reimplementation |
| Client DRC advisory only | One rule set, two scopes; drift shows up as a rejected manufacturing order |
| Corpus before everything | Every "verified" claim and the spike's second criterion depend on it |
| This document rewritten alongside a phase-doc correction pass, not in isolation | A whole-system architecture doc citing per-phase docs that are themselves stale would just relocate the drift problem (Part XI), not fix it |
| Single-instance topology, not multi-instance sticky routing (§1.6, ISS-04) | No doc anywhere states a multi-instance need; sticky routing solves a problem with no stated evidence |
| Session eviction by idle timeout + resident-count backstop, not resident bytes (§1.6, ISS-04) | No live per-session byte-size hook exists yet; count is a safe, buildable approximation, env-configurable pending real usage data |
| Eviction does not force a checkpoint first (§1.6, ISS-04) | Bounded, already-safe replay-cost tradeoff, not a correctness gap; forcing one safely means reusing save's promotion logic, which is separate work |
