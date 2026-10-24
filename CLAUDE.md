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

**Current implementation phase** (condensed 2026-10-24; the per-phase narrative that used to live here
drifted from reality more than once, so it now lives only in `docs/ROADMAP.md`'s phase table and each
`docs/plan/phase_0N.md` status line — read those, do not trust any summary here): **Phases 1-5 done**
(Ingestion & Placement MVP; Platform Foundations & PCB Core Editor incl. EasyEDA import; Schematic
Editor; UI/UX Redesign "coppertop"; Manufacturing Output). **Phase 6 (AI-Assisted Design) is in
progress on the long-lived branch `feat/ai-assistant`, not on `main`** (R-AI-1..3 partly/fully done; R-AI-4/5 not
started; see "Phase 6 branch rules" below). **Phase 7 (Live DRC & Tier-2 Routing) is in progress, not exit-gated**
(snap-to-pad and live clearance shipped); **Phase 8 (Sourcing) is planned, not started**. As of 2026-09-16 Product
reordered so Phase 7 is built before Phase 6 — a sequencing decision, not a technical dependency; Phase 6 now
proceeds on its own branch in parallel. Verify against `docs/ROADMAP.md` and each plan's status line.

Do not treat a later phase's plan as built, or as unstarted, without checking its own status line.
Known open exit gates and bugs (verify in the plan docs before citing): Phase 3's S3-5 usability check and
Phase 5's S5-1 real-fabrication check have never been run; the schematic engine `this.app.screen` race and the
10+ second pan stall on the `large` board are real, unfixed, and out of scope unless a task targets them.
The project's central risk remains silently corrupting a user's board file. Correctness beats features, always.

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

## Phase 6 branch rules (AI integration)

Phase 6 work lives on **`feat/ai-assistant`**, a deliberately **long-lived** branch. It is **not** merged to
`main` until the merge gate in `tmp/planning/phase_06_ai_integration_plan.md` §11 is met; "short-lived branch,
no PR" above does not apply to it. Rules:

- Everything for the AI goes to this branch (sub-branches `ai/<topic>` rebase-merge into it). Fixes that are not
  AI-specific (docs truth, env, bug fixes) go to `main` via a normal short branch first, then `feat/ai-assistant`
  is rebased onto `main`. Rebase onto `main` at least weekly; no merge commits.
- `make verify` must pass at every commit on `feat/ai-assistant`, same as `main`. Same one-line commit and
  no-attribution rules.
- AI surfaces are off by default: backend `ASSISTANT_ENABLED`, frontend `VITE_ENABLE_AI_ASSISTANT`. With both off,
  behavior must be identical to `main` (S6-3).
- Keep AI code in new packages (`backend/internal/assistant/...`) where possible to limit rebase conflicts.
- Update `docs/plan/phase_06.md` / `docs/architecture.md` in the same commit as the feature, not later.

AI rules that are non-negotiable (violating any fails review, same weight as the list above):

1. **The agent has no privileged write path.** It produces proposals (an overlay over the frozen base); applying
   one replays ordinary commands through validate → capture-inverse → patch → `doc_version++` → log → ACK, and is
   undoable by the normal undo stack. Never write a looser AI-only mutation path.
2. **Real `kicad-cli` DRC is the authority.** A proposal is only presented after it passes real DRC on its
   serialized fork. A client/Go inner check may prune attempts but must never false-positive vs `kicad-cli`
   and never uses hardcoded stand-ins for unmodeled rules. Never mock DRC in an eval or a demo.
3. **Agents address objects by UUID (or the derived-path identity), never by `ref`.** Ambiguous/unaddressable
   nodes are non-targetable.
4. **Closed typed operation vocabulary with per-operation permissions;** no raw field writes, no board outline,
   no locked items.
5. **Context is queried, never dumped.** Connectivity/"unrouted" comes from DRC/netlist, not the client ratsnest
   (it ignores zone fills).
6. **LLM calls never run inside a session lock or on the WS hot path;** per-proposal cost/iteration ceilings are
   enforced, not just monitored; the LLM key is server-side only.
7. **No customer designs in training; board data goes to the LLM provider only under the decided data policy**
   (RK-7). Do not ship real-user exposure before that decision exists.
8. **Report AI quality only from the eval harness** (real model, real DRC, seeded, dated). No cherry-picked demos.

## Protocol changes

Adding or changing a message type requires, in one commit: the Go encoder, the TS decoder, the
shared type in `src/shared/protocol.ts`, a `docs/` update, and a test. Partial protocol changes are
the fastest way to desync the canvas from the AST.

`NACK` reasons are a closed set: `no_write_lease`, `stale_version`, `unknown_target`,
`invalid_params`, `rate_limited`, `locked`. Every one must have a defined client-side rollback.

## Scope guard

Phases 1-5 (placement editing, object creation/`kicad-cli`/DRC, schematic editing, the UI redesign,
manufacturing export) are **implemented** — check `docs/ROADMAP.md`'s phase table for current status
rather than assuming otherwise. Phases 6-8 (AI-assisted design, live tier-2 routing, sourcing) are **not complete**
(Phase 6 is being built on `feat/ai-assistant` only; Phase 7 is partly built; Phase 8 is not started) — a plan
document existing is not the same as a green light to start building unimplemented scope against `main`.
Phase 6 code on `feat/ai-assistant` is authorized; Phase 6 code on `main` is not until the branch's merge gate passes. Sourcing (Phase 8) specifically is blocked on an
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