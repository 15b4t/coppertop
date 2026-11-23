# Contributing

**Pull requests are not being accepted yet.** Issues are welcome: bug reports, questions, and ideas. Please
open one before writing code, and expect that it may not be acted on, since the project is maintained by one
person and is no longer developed toward a product.

When reporting a bug, include the KiCad version that produced the file, what you did, and what you expected.
If a board triggers it, say whether it can be shared. Do not attach files you do not have the right to share.
Report security problems privately as described in [SECURITY.md](SECURITY.md), not in an issue.

The rest of this page describes how the code is written, for your own use of the repository or for when pull
requests open.

## Coding standards

### Go (`/backend`)

- **Formatting is not negotiable.** `gofmt` output is the standard; `golangci-lint run` must report
  zero issues before you commit. Both are part of `make verify`.
- **Every exported identifier gets a doc comment**, enforced by `revive` via golangci-lint. Write
  it to explain *why*, not restate the signature — `// Session is the authoritative per-project
  state...` not `// Session is a struct`.
- **Errors are wrapped, not swallowed.** Use `fmt.Errorf("doing X: %w", err)` at package
  boundaries so callers can `errors.Is`/`errors.As`. Don't `panic` outside the parser's own
  documented adversarial-input guards () — a malformed request is a `NACK`/`ERROR` reply, not
  a crash.
- **Naming is idiomatic Go**: short receiver names (`s *Session`, not `session *Session`),
  `MixedCaps` (no underscores), package names are short lowercase nouns matching their directory.
- **Tests live beside their source** (`foo.go` → `foo_test.go`), table-driven where the cases are
  genuinely tabular. Tests that need a real Postgres are gated behind `DATABASE_URL` (see
  `internal/store/lease_test.go` for the pattern) so `go test ./...` degrades to a clean `SKIP`
  without one, but CI always sets it and must actually run them.
- **New third-party dependencies need a real reason.** Prefer the standard library. If you add
  one, pin it via `go.sum` as normal and say why in the commit/PR — "it's convenient" isn't a
  reason, "hand-rolling this WS framing is how the last project got a concurrent-write panic" is.

### TypeScript / React (`/frontend`)

- **`eslint` and `tsc --noEmit` must both be clean** — no `// eslint-disable` to silence a real
  finding. The `src/engine` ↔ `src/ui` import boundary is enforced by lint; if you're tempted to
  cross it, the design is telling you something belongs in `src/shared` instead.
- **Naming**: React components are `PascalCase.tsx`; plain modules/utilities are `camelCase.ts`.
  One default export per component file, named exports for utilities.
- **Pure logic is separated from PixiJS/DOM calls wherever possible** — see `bake.ts`'s
  `parseTraces`/`parseVias` (pure, directly testable) versus `bakeTraces`/`bakeVias` (thin
  wrappers that just call PixiJS). This is what makes the engine testable under `vitest` without a
  real browser.
- **Tests are co-located** (`foo.ts` → `foo.test.ts`), run via `pnpm test` (vitest). Prefer testing
  the pure function over the PixiJS side-effect; a "smoke test" that just checks a `Graphics`
  object was constructed without throwing is fine for the thin wrapper layer.
- **New dependencies** follow the same bar as Go: a real reason, and prefer what's already a
  dependency (e.g. don't add a second date/geometry library if one's already in `package.json`).

### Both

- **Comments explain the non-obvious**, not the code. If removing a comment wouldn't confuse a
  future reader, don't write it. No restating what a well-named function already says.
- **No half-finished implementations, no speculative abstraction.** A bug fix doesn't need a
  refactor bundled in; a one-shot script doesn't need a config system. 
- **Don't guess file-format facts.** This is a CLAUDE.md non-negotiable and applies to humans too:
  if you don't know how KiCad actually represents something, check a real file in
  a real board (`docs/test-boards.md`), don't write a plausible-looking value.

## Commit messages

One line, no body, imperative mood, describing the why where there is room: `Fix uuid/tstamp footprint
identity fallback for KiCad 7` beats `Update index.go`.

## Checks

`make verify` runs backend build, vet, test and lint and frontend lint, typecheck, test and bench. CI
(`.github/workflows/ci.yml`) runs the same command against a real Postgres service container. Tests that need
real boards skip themselves unless you run `make test-boards` first.

## Layout

- `backend/internal/kicad`: the lossless parser and serializer, the highest-risk package.
- `backend/internal/session`, `overlay`, `view`: edit sessions, proposal overlays, the flat view model.
- `backend/internal/batch`: the `kicad-cli` sandbox.
- `backend/internal/assistant`: the AI assistant (operations, proposals, DRC gate, solver, eval).
- `backend/cmd/server`: HTTP and WebSocket handlers. `backend/cmd/aieval`: the AI evaluation tool.
- `frontend/src/engine` (PixiJS, never imports React) and `frontend/src/ui` (React, never imports PixiJS).
- `docs/`: architecture and status. `docs/history/`: original planning documents.
