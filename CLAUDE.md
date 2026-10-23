# CLAUDE.md

Instructions for AI agents working in this repository. Read this fully before making changes.

## What this is

A browser-based PCB **placement editor**. A Go backend parses `.kicad_pcb` files into a lossless
syntax tree, streams a flat view model over WebSockets, and a pure-TypeScript PixiJS engine renders
it at 60fps and lets the user move, rotate and flip footprints. Edits are applied as coordinate
patches to the tree and written to a new file revision.

Authoritative specs: start at `docs/ROADMAP.md`. `docs/architecture.md` is the single current-state
architecture overview (not phase-organized), with topical subdocs under `docs/architecture/*.md` for
depth on one area (kicad format/parsing, session/protocol, storage/revisions, schematic editor,
manufacturing/batch tooling, frontend rendering/UI); `docs/architecture/archive/phase_0N.md` is the
old, superseded per-phase mechanism doc set — frozen, historical, never cite as current.
`docs/plan/phase_0N.md` (self-contained: goals, requirements, success criteria, open questions) is
per phase, 1 through 8. These are the contract; if this file disagrees with them, they win and this
file needs fixing.

**Current implementation phase (rewritten 2026-09-09 as part of a full docs restructure — the old
phase sequence had drifted badly from reality, see `docs/ROADMAP.md`'s restructure note; verify
against that file's phase table directly if this paragraph is ever in doubt again rather than trusting
it blindly): Phases 1-5 done** (Ingestion & Placement MVP; Platform Foundations & PCB Core Editor,
including cross-platform/EasyEDA import; Schematic Editor, own usability exit gate never formally run;
UI/UX Redesign "coppertop"; Manufacturing Output) **— Phases 6-8 planned, not started** (AI-Assisted
Design; Live DRC & Tier-2 Routing; Sourcing & Distributor Integration). Phase 6 is one of the
product's two main pitches (alongside cross-platform import, already substantially shipped in Phase
2); it was originally sequenced ahead of Phases 7-8 for that reason, but **as of 2026-09-16, Product
has reordered this: Phase 7 (Live DRC & Tier-2 Routing) is now built before Phase 6.** This is a
sequencing decision, not a discovery of a technical dependency — verify against `docs/ROADMAP.md`'s
phase table and Sequencing rationale section for the current order rather than trusting this
paragraph blindly.

**Phase 2**, backend: real accounts/sessions/password reset (`internal/auth`, dev-stub email via
`internal/mail`), per-account storage quotas and two-tier rate limiting
(`internal/store.QuotaStore`, `internal/ratelimit`, S2-7), content-addressed storage with
event-sourced revision reconstruction (`internal/store.BlobStore`, architecture Δ2), project CRUD
(list/rename/archive/delete/duplicate), a lossless `.kicad_pro` JSON reader/writer
(`internal/kicadpro`, resolving OQ-11) driving **net-class/design-rules editing**
(`GET/POST/PATCH/DELETE /api/projects/{id}/net-classes[/{name}]`, `/net-class-patterns[/{index}]`,
`/design-rule-presets` — the rules *model* only; live enforcement is Phase 7), a `kicad-cli`
batch-tooling sandbox with a version-capability model (`internal/batch`, architecture Δ3 — real KiCad
7.0.11 export operations plus a Docker-backed KiCad 9.0 build for real DRC/ERC), the object lifecycle
protocol (architecture Δ1 — `CREATE_TRACE`/`CREATE_VIA`/`CREATE_FOOTPRINT`/`CREATE_ZONE`/
`CREATE_GRAPHIC`/`CREATE_TEXT`/`DELETE_OBJECT`/`EDIT_OBJECT` with server-assigned identity and undo
across creation, `internal/session`), an in-house zone-fill algorithm (`internal/zonefill`,
resolving OQ-3), and a hosted footprint library (`internal/footprintlib`, R-LIB-1/2/4). Both
end-of-phase spikes have reported (`docs/spikes/phase02_kicad_sch_spike.md`,
`docs/spikes/phase02_tier2_latency_spike.md` — the latter resolved Phase 7's Δ1 obstacle-index
question in Candidate A's favor). Frontend has a browser tool for every object type the protocol
supports (trace/via, zone drawing, footprint search-and-place F.Cu-only, board-outline/silkscreen-text,
net-class/design-rules editor panel) and a real DRC panel wired to on-canvas jump-to-location. A real
bug (footprint sub-element UUIDs non-deterministic on replay, breaking revision-download
reconstruction) was found and fixed 2026-09-01. **Disclosed gaps, not blocking**: CSRF, the
multi-file `project_revisions` manifest, R-LIB-3 (per-project local footprint library), layer stack
configuration, curved board-level graphics (`gr_arc`/`gr_rect`/`gr_circle`), zone canvas
hit-test/selection, and `CREATE_ZONE`'s fill not yet treating footprint pads as obstacles (mitigated
by the DRC panel). The Track 1 overlay-formatting spike (`docs/spikes/track1_overlay_formatting_spike.md`)
originally found `NewVia`/`NewSegment`/`NewGraphic`/`NewText`/`NewZone` (`internal/kicad/create.go`)
always emitting the pre-8.0 single-line node shape, reading as machine-authored on any real KiCad
8.0+-format board — **this has since been fixed** (commits `538ea07`, `0ee0e99`; verify
`create.go`'s current branching before citing this either way again, per this project's own
verify-don't-guess rule). **Also added to this phase, later than its original scope: cross-platform
(EasyEDA) PCB import** (`internal/convert`, `POST /api/projects/import`, real Docker/`pcbnew`-based,
verified against a real sourced fixture) — this directly contradicts `docs/ROADMAP.md`'s own
"multi-EDA import deferred beyond this arc" line, flagged there as an open Product question, not
resolved by folding it into this phase. See `docs/plan/phase_02.md` and `docs/architecture/
storage-and-revisions.md`/`manufacturing-and-batch-tooling.md`/`session-and-protocol.md` for the
fully cited version of all of the above.

**Phase 3** (built 2026-08-30 through 2026-09-01 — a real schematic editor exists and is wired end
to end; do not repeat the earlier mistake of assuming it's unstarted): a second, independent WS
session type (`internal/schsession`) with `CREATE_SYMBOL`/`CREATE_WIRE`/`CREATE_JUNCTION`/
`CREATE_LABEL`/`CREATE_NO_CONNECT` + `MOVE`/`ROTATE`/`MIRROR`/`EDIT_OBJECT`/`UNDO`/`REDO`, a hosted
schematic symbol library (`internal/symbollib`, embedded-`lib_symbols`-cache resolution only, no live
`sym-lib-table` lookup), real netlist generation and ERC delegated to `kicad-cli`
(`internal/netlist`), update-PCB-from-schematic (`cmd/server/syncpcb.go`, **forward-instantiation
only** — adds new footprints, does **not** update net assignments on already-placed pads or flag
removed parts), a full authoring frontend (symbol/wire/junction/label/no-connect placement,
undo/redo), and real KiCad 9/10 schematic format support. **Disclosed gaps, real and not yet
closed**: no `CREATE_BUS` (bus wires unsupported), R-SCH-8/multi-sheet hierarchy not built (and never
formally decided as a recorded product call — implementation just assumed single-sheet), R-LIB-8
(per-project local symbol library) not built, and S3-3's byte-exact round-trip is tested piecemeal
but not wired into a blocking T-1-style gate for `.kicad_sch`. **S3-5 (the 5-user timed usability
check) has never been run** — see `docs/plan/phase_03.md`'s status line and exit gate before treating
this phase as closed.

**Phase 4** (UI/UX Redesign, "coppertop," shipped 2026-09-01 — this phase had no plan document at all
until the 2026-09-09 restructure gave it one retroactively, `docs/plan/phase_04.md`): design tokens,
a theme toggle, restyled auth/dashboard/PCB-editor/schematic-editor screens, a global command palette
(`frontend/src/ui/CommandPalette.tsx`, real `implemented: boolean` per command with an honest
"not implemented" toast for stubs — every currently-registered command is genuinely wired, not a
mockup), connectivity-aware ratsnest, adaptive grid spacing. **Two real bugs found during this work,
still open, explicitly out of that phase's own scope**: a `this.app.screen` TypeError race in the
schematic engine, and a 10+ second pan-gesture stall on the `large` corpus board. **Checked directly,
not assumed**: object-level multi-select, lock, copy/paste/duplicate, and an alignment tool do **not**
exist anywhere in the frontend, despite reading as basic editor table-stakes.

**Phase 5** (Manufacturing Output, shipped 2026-09-01 through 09-02, ahead of Phase 3 formally
closing and well ahead of Phase 7 — manufacturing export needs a finished board, not live routing,
`docs/plan/phase_05.md`): Gerbers, drill, pick-and-place, BOM, fabrication-drawing PDF, a real
**6**-gate pre-flight readiness check (`manufacturing_readiness.go`'s actual struct: DRC clean, ERC
clean, footprints assigned, zones filled, zones **not degraded**, schematic-PCB in sync — not 5 gates
as some earlier drafts of this file said), and a "Generate package" combined download, each verified
against real kicad-cli output and real-browser-tested end to end. **S5-1, this phase's own exit
gate — a real board fabricated by a real vendor and confirmed working — has never been run.** Sourcing
(distributor pricing/stock/BOM part numbers) was split out to Phase 8, blocked on an open legal/ToS
question, not engineering.

Do not treat a later phase's plan document as already built, or as not yet started, without checking
its own status line — that mistake (in both directions) is exactly what made this paragraph wrong
before this update. The project's central risk remains silently corrupting a user's board file.
Correctness beats features, always, in every phase.

**The real competitor is Flux.ai, not KiCad or EasyEDA** (see `docs/ROADMAP.md`'s Positioning
section). KiCad feature parity is explicitly not the goal in any phase; do not add scope on that
basis alone.

## Non-negotiables

Violating any of these should fail review regardless of how well the code works.

1. **No Rust, no WASM, no C++ bindings, no cgo.** Pure Go backend, pure TS/React frontend. This
   does **not** prohibit invoking `kicad-cli` as an arm's-length OS subprocess (Phase 2 onward,
   `docs/architecture/manufacturing-and-batch-tooling.md`) — exec-and-wait is not a binding or a cgo
   link. It does
   prohibit linking any C++ library into the Go binary, or compiling anything to WASM for either
   side.
2. **Never overwrite the uploaded source file.** Saving writes `rev_{n}.kicad_pcb` via
   temp-file + fsync + rename, then re-parses and verifies. Source storage is read-only.
3. **UUID is identity. `ref` is a label.** Reference designators are not unique (`REF**`,
   duplicates are legal). Never key a map, target a mutation, or track selection by `ref`.
4. **Byte-exact round-trip is a blocking test.** `parse → serialize` must be byte-identical on the
   whole corpus (T-1). If your change breaks T-1, the change is wrong.
5. **Atoms are raw source strings.** Only parse a number to `float64` for nodes you actually
   mutate. Do not normalize, reformat, or round-trip untouched numbers — it produces a whole-file
   diff on every save.
6. **Every WS message carries the envelope** (`seq`, `doc_version`). No bare command frames.
7. **No React re-render inside the render loop.** The engine owns the canvas; React owns the DOM
   shell; they talk via the event bus at ≤10Hz.
8. **Phase 1's implemented scope is four commands:** `MOVE_COMPONENT`, `ROTATE_COMPONENT`,
   `FLIP_COMPONENT`, `UNDO`/`REDO`. This is closed and done. Later phases added real scope on top of
   it — object creation/deletion and schematic editing (both done, Phases 2-3), a UI redesign (done,
   Phase 4), manufacturing export (done, Phase 5), and AI-assisted design/live DRC/sourcing (planned,
   Phases 6-8, `docs/ROADMAP.md`) — "scope is four commands" describes what was *originally* built,
   not a permanent ceiling. See "Scope guard" below for what that means for any given task.

## Layout

```
/backend
  cmd/server/            entrypoint
  internal/kicad/        lexer, parser, serializer, versions.go  <- highest-risk package
  internal/session/      Session, AST index, doc_version, undo stacks, write lease
  internal/ws/           hub, read-pump, write-pump, envelope codec
  internal/view/         AST -> flat view model / binary buffer encoding
  internal/store/        Postgres (projects, revisions, session_commands), object storage
  testdata/boards/       benchmark corpus, pinned by SHA-256
/frontend
  src/engine/            PURE TypeScript + PixiJS. No React imports, ever.
    bake.ts              layer batching
    lift.ts              drag lift / re-bake
    hittest.ts           spatial grid
    zones.ts             chunked earcut
    protocol.ts          envelope, ACK/NACK/RESYNC handling
  src/ui/                React + Tailwind shell. No PixiJS imports.
  src/shared/            protocol types shared by both
/docs
  ROADMAP.md                    8-phase index; start here (rewritten 2026-09-09, see its own
                                 restructure note)
  architecture.md                single current-state whole-system overview; not phase-organized.
                                 Includes the proposed AI/overlay design (Phase 6), clearly marked
                                 as proposed, not built
  architecture/<topic>.md        topical depth docs: kicad-format-and-parsing, session-and-protocol,
                                 storage-and-revisions, schematic-editor, manufacturing-and-batch-
                                 tooling, frontend-rendering-and-ui
  architecture/archive/phase_0N.md   old per-phase mechanism docs, superseded 2026-09-09. Frozen;
                                 never cite as current
  plan/phase_0N.md              goals/requirements/open-questions, one per phase, 1 through 8,
                                 self-contained. Done phases (1-5) are as-built records, not
                                 original-intent snapshots
/tmp/                        scratch/temporary files (gitignored). Use this for anything
                              transient during work on this project -- notes, one-off scripts,
                              downloaded artifacts -- rather than the OS temp dir or the repo root.
```

`src/engine/` importing React, or `src/ui/` importing PixiJS, is a lint error. Keep it that way.

## Commands

```bash
# backend
cd backend
go test ./...                       # includes T-1..T-3 round-trip gates
go test ./internal/kicad -run Fuzz -fuzz=Fuzz -fuzztime=60s
go test ./... -bench=. -benchmem    # parse + serialize throughput
golangci-lint run

# frontend
cd frontend
pnpm test
pnpm bench                          # docs/plan/phase_01.md §10.3 performance gates against testdata/boards
pnpm lint && pnpm typecheck

# full gate — run before claiming any task is done
make verify
```

## Git conventions

- Commit messages are **one line**, no body, no trailing blank-line footers.
- Never append a Claude/AI attribution banner (e.g. "Generated with Claude Code",
  "Co-Authored-By: Claude") to commit messages in this repository.
- **Interim workflow (current, supersedes CONTRIBUTING.md's PR requirement until stated
  otherwise): short-lived branch, then merge to `main` via rebase, no PR.** Branch off `main`
  (`<type>/<short-description>`, per CONTRIBUTING.md's naming convention), run `make verify` on the
  branch, rebase it onto latest `main`, then fast-forward `main` to the rebased branch tip (`git
  merge --ff-only`) — not squash-and-merge, not a PR. Delete the branch after merging. `main` must
  always pass `make verify` at every commit, same as before.

## Backend conventions

- **Parser:** hand-written recursive descent. Enforce max depth 128, max size 64MB, token cap,
  10s parse timeout with `context` cancellation. Adversarial input must not panic or OOM (T-9).
- **First token must be `kicad_pcb`.** Extension and content-type checks are advisory only.
- **`(version …)` / `(generator …)` are preserved verbatim.** Never rewrite them to claim the file
  was produced by KiCad. Unknown version → load read-only with a warning, never write.
- **Node lookup is O(1)** via the UUID→node index built during the ingest walk. Do not add tree
  walks on the mutation path.
- **Mutation order is fixed:** validate → capture inverse → patch → `doc_version++` → append to
  `session_commands` → *then* ACK. Never ACK before the log write; that's how work gets lost.
- **One write-pump goroutine per connection.** `gorilla/websocket` panics on concurrent writes.
  All senders push to the buffered outbound channel; overflow closes with 1013.
- **Authorize before upgrade,** not after. Set `CheckOrigin` explicitly — the default is permissive.
- Patched numbers use KiCad's formatting (mm, trailing zeros trimmed, ≤6 decimals) so a patched
  line is indistinguishable from a KiCad-authored one.
- **Comment why and how, not what** — good naming should already say what the code does. The
  exception is types/DTOs/schemas (`Node`, `Document`, wire-protocol structs, ...), which do need a
  clear statement of what they are, alongside why they're shaped that way. Don't narrate a value's
  edit history (specific corpus board names, one-time measured numbers, "raised from X to Y") in the
  comment itself — keep the durable invariant and its rationale there, and let the commit message or
  an architecture doc carry the measurement/provenance trail.

## Frontend conventions

- **Steady state is baked:** one `Graphics` per layer holding all traces/vias/pads/silk in world
  coordinates. Zones are `Mesh` per layer. **No per-footprint display object exists at rest.**
- **Drag is a lift:** remove the footprint's geometry from the layer buffers, re-emit into
  `HotContainer` in local coords, transform only, re-bake on ACK. Never recompute geometry during
  a drag.
- **One mutation per gesture,** emitted on `pointerup`. Never per `pointermove`.
- **Geometry buffers are float32 — display precision only.** Never feed a float32 render value back
  into a mutation. Mutation coordinates come from authoritative state, snapped in float64.
- **`eventMode = 'none'` on children.** Hit testing goes through the spatial grid in `hittest.ts`.
- **Back-side footprints are not mirrored again at render time.** KiCad stores a flipped footprint's
  pad/graphic coordinates already flipped (`flip.go`), so `pos + R(angle) * local` is the world
  position; file angles are CCW on screen (Y down) and pad/text angles are absolute board
  orientations. Only text carries a mirror flag (`(justify mirror)`). Verified against `kicad-cli`
  drill/SVG output on real corpus boards (`transform.ts`) -- an earlier `scale.x = -1` rule here was
  wrong. Getting this wrong draws half of any two-sided board incorrectly (T-10).
- **Through-hole pads** (`drill_d > 0`, THT layer bit) render on both copper layers (T-11).
- `earcut` runs client-side at hydrate, chunked at ≤4ms so first paint isn't blocked.
- Y axis is **down**, matching the file format. No axis flip anywhere.

## Protocol changes

Adding or changing a message type requires, in one commit: the Go encoder, the TS decoder, the
shared type in `src/shared/protocol.ts`, a `docs/` update, and a test. Partial protocol changes are
the fastest way to desync the canvas from the AST.

`NACK` reasons are a closed set: `no_write_lease`, `stale_version`, `unknown_target`,
`invalid_params`, `rate_limited`, `locked`. Every one must have a defined client-side rollback.

## Scope guard

Phases 1-5 (placement editing, object creation/`kicad-cli`/DRC, schematic editing, the UI redesign,
manufacturing export) are **implemented** — check `docs/ROADMAP.md`'s phase table for current status
rather than assuming otherwise. Phases 6-8 (AI-assisted design, live tier-2 routing, sourcing) remain
**planned but not yet implemented** — a plan document existing is not the same as a green light to
start building unimplemented scope against `main`. Sourcing (Phase 8) specifically is blocked on an
open legal question (which distributor API, ToS/caching terms), not an engineering one. If a task
implies scope from an unimplemented phase (or scope no phase document describes at all — see
`docs/plan/phase_02.md`'s section on cross-platform import for a real example of scope that shipped
without ever being planned, and the unresolved Product question it left behind):

1. Check whether it's covered by an existing phase plan (`docs/plan/phase_0N.md`). If not, **stop
   and say so** rather than improvising scope no document describes.
2. If it is covered, check whether the phases it depends on are actually done (`docs/ROADMAP.md`'s
   table) — e.g. don't start Phase 7 routing work before Phase 2's object lifecycle protocol and
   tier-2 latency spike exist. If a prerequisite phase isn't done, **stop and say so.**
3. Real multi-user collaboration (CRDTs, concurrent editing) stays out of scope through every
   currently-planned phase (D-7, `docs/plan/phase_02.md`; D-8, `docs/plan/phase_06.md`) — this one
   has no phase number at all, unlike the others above, and is gated on evidence of real demand, not
   a date (`docs/architecture.md` Part V).

Each phase's own Non-Goals section (its plan document's final numbered section) is the authoritative
list for that phase. "It's only a small addition" is how a placement editor becomes an unfinished
PCB editor — this applies within a phase too, not just across the Phase-1 boundary.

## Do not guess file-format facts

`docs/plan/phase_01.md` §11 lists Phase 1's open questions (mostly resolved now, numbering preserved
from the original for citation continuity). Done phases' plan docs (2-5) were rewritten as as-built
records in the 2026-09-09 restructure and use fresh section numbers per doc — their open items now
live under a "Real, disclosed gaps" section instead (e.g. `docs/plan/phase_02.md` §3); planned phases'
docs (6-8) keep a dedicated Risks/Open-Questions section. Check each doc's own table of contents
rather than assuming a section number carries across phases. Unresolved KiCad file-format details
(version integers, zone fill hole representation, whitespace determinism, corpus files, node-insertion
order on creation, `.kicad_sch` schema facts) follow the same rule below regardless of which phase's
document they live in.

**Do not write a plausible-looking value into the code or spec for any of these.** Verify against a
real file in `testdata/boards/`, cite what you checked, or leave a `// OQ-N:` marker and raise it.
Guessing a format detail into a system whose headline promise is data preservation is precisely how
that promise gets broken.

## Mistakes already made once

These were all in v1.0.0 of the spec. Don't reintroduce them.

- Keying footprints by `ref` instead of UUID.
- `useRef` for the engine, then passing `engineRef.current` as a prop — mutating a ref schedules no
  re-render, so the sidebar receives `null` forever. Use state, and null the ref on cleanup so
  StrictMode's double-mount doesn't leave a destroyed engine in scope.
- Specifying both "one Graphics per layer" and "every footprint is a Container" — contradictory.
- Claiming "100% data preservation" with no round-trip test.
- Asserting "60fps" with no board size, vertex count, or reference hardware.
- Shipping traces-only geometry: no board outline, no arcs, no text, no drills, no back-side
  mirroring. All five make the board unrenderable or unusable.
- Concurrent writes to a `gorilla/websocket` connection.
- Overwriting the source file on save, non-atomically.

## Definition of done

A task is not done until: `make verify` passes; blocking tests T-1..T-3 and T-5..T-13 pass; the
performance gates (`docs/plan/phase_01.md` §10.3) hold on the `large` board if the change touches
the render path; and any new protocol surface is documented on both sides. State which tests you
ran. Do not report success on the basis of code reading alone. This applies to every phase, not
just Phase 1 — each phase's plan document's own success criteria and exit gate are the equivalent
bar for that phase's work.