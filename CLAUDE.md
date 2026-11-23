# CLAUDE.md

Instructions for AI agents working in this repository. Read this fully before making changes.

## What this is

A browser-based PCB editor. A Go backend parses `.kicad_pcb` and `.kicad_sch` files into a lossless syntax
tree, streams a flat view model over WebSockets, and a TypeScript PixiJS engine renders it and lets the user
edit. Edits are applied as coordinate patches to the tree and written as a new file revision. An experimental
AI assistant proposes DRC fixes as reviewable overlays.

The project is no longer developed as a product. Read `docs/architecture.md` for the system, `docs/status.md`
for what works and what does not, and `README.md` for setup. `docs/history/` holds the original planning
documents: context only, possibly stale. If this file disagrees with `docs/architecture.md`, fix whichever is
wrong.

The central risk is silently corrupting a user's board file. Correctness beats features.

## Rules that do not bend

1. **Pure Go backend, pure TS frontend.** No Rust, no WASM, no C++ bindings, no cgo. Running `kicad-cli` as a
   separate OS process is allowed; linking any C++ library is not.
2. **Never overwrite the uploaded source file.** Saving writes `rev_{n}.kicad_pcb` via temp file, fsync and
   rename, then re-parses and verifies.
3. **UUID is identity; `ref` is a label.** Reference designators are not unique. Never key a map, target a
   mutation or track a selection by `ref`.
4. **Byte-exact round-trip.** `parse -> serialize` must reproduce the file exactly. If a change breaks the
   round-trip test on the boards you have, the change is wrong.
5. **Atoms are raw source strings.** Parse a number to `float64` only for nodes you mutate. Do not normalize or
   reformat untouched numbers: it produces a whole-file diff on every save.
6. **Every WebSocket message carries the envelope** (`seq`, `doc_version`). No bare command frames.
7. **No React re-render inside the render loop.** The engine owns the canvas, React owns the DOM shell, and
   they talk over the event bus at 10 Hz or less.
8. **Do not guess file-format facts.** Check a real KiCad file, or leave a clearly marked open question. A
   plausible-looking value in a system whose promise is data preservation is how that promise breaks.

NACK reasons are a closed set (`no_write_lease`, `stale_version`, `unknown_target`, `invalid_params`,
`rate_limited`, `locked`), each with a defined client rollback. Adding or changing a message type needs, in one
commit: the Go encoder, the TS decoder, the shared type in `frontend/src/shared/protocol.ts`, a docs update and
a test.

## AI assistant rules

1. **No privileged write path.** The assistant produces proposals (an overlay over the frozen base). Applying
   one replays ordinary commands through validate, capture inverse, patch, version bump, log, ACK, and is
   undoable with the normal undo stack.
2. **Real `kicad-cli` DRC is the authority.** A proposal is presented only after real DRC on its exact
   serialized fork clears at least one target and adds no error. Never mock DRC in an eval or a demo.
3. **Address objects by UUID, never by `ref`.** Ambiguous or unaddressable nodes are not targetable.
4. **Closed typed operation vocabulary** with per-operation permissions. No raw field writes, no board outline,
   no locked items.
5. **Query context, do not dump it.** Connectivity comes from DRC, not the client ratsnest, which ignores zone
   fills.
6. **No LLM call inside a session lock or on the WebSocket path.** Ceilings are enforced, and the key stays
   server-side.
7. **Report AI quality only from the eval harness** (real model, real DRC, seeded, dated). No cherry-picked
   demos.
8. The assistant is off by default (`ASSISTANT_ENABLED`, `VITE_ENABLE_AI_ASSISTANT`). With both off, behavior
   must be identical to a build without it.

## Commands

```bash
make verify                       # full gate: backend build/vet/test/lint, frontend lint/typecheck/test/bench
make test-boards                  # download open-source boards so board-dependent tests run instead of skipping
make fuzz                         # parser fuzzing
make build / make dist            # binaries and release archives
cd backend && go test ./...
cd frontend && pnpm test && pnpm lint && pnpm typecheck
```

Tests that need real boards skip when `backend/testdata/boards/` is empty. A skipped round-trip test proves
nothing: run `make test-boards` (or use a larger local corpus) before trusting a change to the parser or
serializer, and say which boards you ran.

## Git

- Commit messages are one line, no body, no trailing footers.
- Never add an AI attribution line ("Generated with...", "Co-Authored-By: ...") to commits or PR text.
- Run `make verify` before claiming a task is done, and state which tests ran. Do not report success from code
  reading alone.
- No pull requests are being accepted; issues only.

## Scope

Do not add scope the docs do not describe. "It's only a small addition" is how an editor becomes an
unfinished everything-tool. KiCad feature parity is not a goal. Real-time multi-user collaboration is out of
scope.

Backend conventions are in `backend/CLAUDE.md` and frontend conventions in `frontend/CLAUDE.md`.
