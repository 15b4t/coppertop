# Phase 2 Plan — Platform Foundations & PCB Core Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 2 Plan (the *what* and *why*) — as-built record

**Version:** v1.0.0 (rewritten 2026-09-09 as part of the docs restructure, see `docs/history/ROADMAP.md`'s
restructure note)

**Status:** Done. This document's primary content is now what this phase actually is, as shipped —
not the original pre-build plan with a reconciliation bolted on. Original intent survives only where
it still matches reality, or as brief historical color.

**Depends on:** Phase 1 (`docs/history/plan/phase_01.md`), complete.

**For mechanism depth**, this phase's work is described across four topical docs rather than one
phase-delta doc: `docs/architecture/session-and-protocol.md` (object lifecycle protocol),
`docs/architecture/storage-and-revisions.md` (content-addressed storage, revisions, and the
retained-checkpoint mechanism that landed after this phase originally shipped), `docs/architecture/manufacturing-and-batch-tooling.md`
(the `kicad-cli` sandbox), and `docs/architecture/frontend-rendering-and-ui.md` (ratsnest, DRC panel).
The old phase-delta doc this content used to live in is frozen at
`docs/history/architecture/phase_02.md` — treat it as historical, not current.

---

## 1. What this phase actually is

Phase 1 proved the platform could hold a `.kicad_pcb` in a browser without corrupting it, for a fixed
set of three mutations. Phase 2 turned that into a real, multi-tenant product: real accounts instead
of one anonymous upload, arbitrary PCB object creation/deletion instead of three fixed mutations, and
a `kicad-cli` sandbox that every later phase depends on. It shipped 2026-08-13/14, and picked up one
real capability afterward that was never part of its original plan (cross-platform PCB import,
2026-09-01) — see §5.

The positioning this phase serves (`docs/history/ROADMAP.md`): an experienced PCB designer can open an
existing KiCad project, meaningfully edit the PCB side of it, run a real DRC pass, and get a file
back that desktop KiCad opens without complaint. That flow is real and works today.

## 2. What was built

### 2.1 Platform foundations

- **Accounts and sessions** (`internal/auth`): email/password signup, verification, password reset,
  session management. Single-user-per-account only — no team accounts (Phase-8-and-beyond scope at
  earliest; not currently on any roadmap phase, see `docs/history/ROADMAP.md`'s deferred list).
- **Outbound mail** (`internal/mail`): a real SMTP sender exists and is switchable via
  `MAIL_PROVIDER=smtp`; the shipped default is `MAIL_PROVIDER=dev`, which logs the message and
  records it in memory rather than sending — loud startup warning, not a silent gap.
- **Per-account storage quotas and two-tier rate limiting** (`internal/store.QuotaStore`,
  `internal/ratelimit`): a storage-bytes-used counter checked *before* accepting an upload or save,
  a project-count limit, and separate rate-limit tiers for WS mutations (cheap, per-connection) vs.
  batch tooling (expensive, per-account, sized below pool capacity so one account cannot starve the
  `kicad-cli` worker pool).
- **Project CRUD**: create, list, rename, archive, delete, duplicate, import, export. A project is a
  real KiCad project directory (`.kicad_pro`/`.kicad_sch`/`.kicad_pcb`/local libs), not a single file.
- **Content-addressed, deduplicated storage with event-sourced revision reconstruction.** Two
  projects, or two revisions of the same project, with identical bytes share one stored blob.
  Real, disclosed evolution after this phase shipped: retained-checkpoint promotion/thinning/pruning
  landed later (originally an architecture review finding, tracked as ISS-03) to bound how much
  command-log replay a revision reconstruction needs — see `docs/architecture/storage-and-revisions.md`.
- **A lossless `.kicad_pro` JSON reader/writer** (`internal/kicadpro`) driving net-class and
  design-rule editing via `GET/POST/PATCH/DELETE /api/projects/{id}/net-classes[/{name}]`,
  `/net-class-patterns[/{index}]`, `/design-rule-presets`. **This is the rules model only** — it
  lets a user define and edit net classes and design rules, and it's what Phase 7's live enforcement
  will eventually check moving geometry against. It does not itself check anything live yet.
- **`kicad-cli` batch-tooling sandbox with a version-capability model** (`internal/batch`): a real
  KiCad 7.0.11 build for export operations, plus a Docker-backed KiCad 9.0 build specifically for
  real DRC/ERC (7.0.11 has no `drc`/`erc` subcommand and cannot even open the KiCad-9-format corpus
  boards — a real, confirmed hard blocker this phase resolved, not a hypothetical version-skew
  worry). Every invocation runs against a copy in an ephemeral sandbox — no network, read-only base
  filesystem, ephemeral writable scratch, memory/CPU limits, wall-clock timeout, non-root user.

### 2.2 PCB core editor

- **The object lifecycle protocol** (architecture Δ1, now `docs/architecture/session-and-protocol.md`):
  `CREATE_TRACE`/`CREATE_VIA`/`CREATE_FOOTPRINT`/`CREATE_ZONE`/`CREATE_GRAPHIC`/`CREATE_TEXT`/
  `DELETE_OBJECT`/`EDIT_OBJECT`, with server-assigned identity and correct undo across creation. This
  is the largest single change from Phase 1's three-fixed-mutation model, and every later phase's
  editing surface (schematic, manufacturing readiness checks, AI proposals once Phase 6 exists) sits
  on this same protocol rather than a separate one.
- **In-house zone-fill algorithm** (`internal/zonefill`), resolving the original OQ-3 in favor of
  building it rather than delegating per-fill to `kicad-cli`. Real, verified capabilities: clearance,
  thermal relief (`internal/zonefill/thermal.go`), and island removal (`internal/zonefill/islands.go`)
  are all implemented, not stubs.
- **Hosted footprint library** (`internal/footprintlib`), seeded from KiCad's standard libraries,
  versioned and pinned, with search.
- **Real DRC panel** wired to on-canvas jump-to-violation, backed by the `kicad-cli` sandbox above —
  each violation's UUID from the DRC JSON report maps directly to the existing UUID→node index, no
  secondary matching needed.
- **Ratsnest** for existing net assignments, updated live on move (later made connectivity-aware as
  part of Phase 4's UI work).
- Full undo/redo across creation, deletion, and edits, surviving reconnect.

### 2.3 Cross-platform PCB import — landed inside this phase, never part of its original plan

**EasyEDA PCB import** (`internal/convert`, `POST /api/projects/import`): real, Docker/`pcbnew`-based
conversion, verified end-to-end against a real sourced EasyEDA fixture with a fidelity report.
Shipped 2026-09-01, as part of this phase's actual build window, with no phase document ever having
scoped it — its own code comments cite an uncommitted planning file, not `docs/history/plan/`, as its actual
origin.

**This directly and openly contradicts `docs/history/ROADMAP.md`'s "deferred beyond this arc" list**, which
names multi-EDA import as explicitly out of scope for the whole arc. This document does not resolve
that conflict unilaterally. Two honest readings exist, and Product needs to pick one:

1. The original deferred-list entry was wrong or too broad, and should be narrowed (e.g. to
   schematic import specifically, which genuinely was not built) now that PCB import from EasyEDA is
   real, verified, working software.
2. This was scope creep against a real, deliberate prior boundary, and it happened to land well —
   which doesn't retroactively make it an approved decision.

**Owner: Product.** Until decided, this phase's status line records the capability as real and built,
not as evidence the boundary was wrong.

### 2.4 Two end-of-phase spikes, both reported

- **Schematic format spike** (`docs/history/spikes/phase02_kicad_sch_spike.md`): rendered a real, exported
  `.kicad_sch` file faithfully using the Phase 1 lexer/lossless-tree machinery. Directly sized Phase
  3's estimate.
- **Tier-2 latency spike** (`docs/history/spikes/phase02_tier2_latency_spike.md`): measured real
  clearance-query latency against the `large` corpus board and answered "client-side or
  server-side" in Candidate A's (client-side) favor, with roughly three to four orders of magnitude
  of headroom against the ≤8ms p99 budget. This is the finding Phase 7 (Live DRC & Tier-2 Routing)
  is built from — see that phase's plan doc.

## 3. Real, disclosed gaps — not blocking, not hidden

- CSRF protection — blocked on a cookie-based auth flow existing first.
- The multi-file `project_revisions` manifest — `.kicad_pro` is a single current-state blob today,
  not revisioned the way `.kicad_pcb` saves are.
- R-LIB-3, a per-project local footprint library.
- Layer stack configuration (still fixed at the Phase 1 2-layer model).
- Curved board-level graphics (`gr_arc`/`gr_rect`/`gr_circle`).
- Zone canvas hit-test/selection for an existing zone.
- `CREATE_ZONE`'s fill clears same-layer vias/segments only, not footprint pads — mitigated by the
  DRC panel catching the resulting violations after the fact, not prevented at fill time.
- A real bug, found and fixed 2026-09-01: a footprint's sub-element UUIDs were non-deterministic on
  replay, silently breaking revision-download reconstruction for any board containing a
  session-created footprint. Recorded here as evidence this phase was actually stress-tested against
  its own revision-reconstruction guarantee, not just built and left alone.

## 4. Decisions taken during this phase (kept for citation continuity)

| ID | Decision | Rationale |
| --- | --- | --- |
| D-1 | Routing ships in two tiers. Tier 1 (plain trace drawing, this phase) is a shippable milestone on its own; tier 2 (live clearance/walkaround) is Phase 7, a gate for calling the routing story of the arc complete, not optional. | Tier 1 alone is a visible regression against Flux, which has real-time DRC today. |
| D-4 | Libraries are platform-hosted first; footprint libraries only (symbol libraries are Phase 3's concern). User-uploaded and git-backed libraries are deferred beyond this arc. | Removes the first-run empty-library problem without taking on library-resolution complexity before it's needed. |
| D-6 | The no-Rust/WASM/C++-bindings ban holds; `kicad-cli` runs as an arm's-length OS subprocess, never linked into the Go binary. **Flagged for real legal review** (GPLv3 aggregation/network-interaction clauses under a SaaS model), not yet obtained — engineering proceeded on this rationale, but real sign-off must land before public launch, not before writing code. | Keeping the ban costs nothing here; the only thing it would buy (push-and-shove routing) is out anyway on the same licensing grounds, permanently (Phase 7's D-2). |
| D-7 | Single-writer model is retained even though real-time collaboration has no phase number at all in this roadmap. | Two browser tabs on one project is the default accident, not an edge case. |

## 5. Exit gate — met

An account signs up, creates a project, uploads a real KiCad project directory, opens the placement
editor, places a new footprint from the hosted library, deletes an existing trace, moves a component,
saves a revision, downloads the project, and opens it in desktop KiCad with no repair prompt. Both
spikes reported in writing with cited evidence. Cross-account access and over-quota/over-limit
attempts were verified against real attempts, not just code review.

**One caveat carried forward honestly**: no single automated test exercises this entire flow as one
end-to-end run — each sub-criterion is covered by real, cited tests individually. That gap has not
been closed as of this rewrite.

## 6. Explicit Non-Goals (this phase)

- ❌ Schematic editing of any kind (Phase 3, done).
- ❌ Live/tier-2 DRC, routing obstacle avoidance (Phase 7, not started).
- ❌ Manufacturing export, BOM, sourcing (Phase 5 shipped export ahead of schedule; sourcing is
  Phase 8, not started).
- ❌ Team accounts, org management, permissions.
- ❌ Real-time collaborative editing (D-7).
- ❌ User-uploaded or git-backed libraries (deferred beyond this arc).
