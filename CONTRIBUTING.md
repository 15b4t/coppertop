# Contributing

This project is currently maintained solo (plus AI coding agents working under `CLAUDE.md`'s
instructions). This document exists so that stays true even as more work — human or
AI-assisted — lands over time: a consistent style and a real review checkpoint before anything
reaches `main`.

`CLAUDE.md` is the operating manual for AI agents and covers the architecture-level rules (parser
invariants, mutation order, protocol contracts, scope boundaries). This file covers everything
else: how code should look, and how changes get from a branch into `main`.

## Coding standards

### Go (`/backend`)

- **Formatting is not negotiable.** `gofmt` output is the standard; `golangci-lint run` must report
  zero issues before a PR is opened. Both are part of `make verify`.
- **Every exported identifier gets a doc comment**, enforced by `revive` via golangci-lint. Write
  it to explain *why*, not restate the signature — `// Session is the authoritative per-project
  state...` not `// Session is a struct`.
- **Errors are wrapped, not swallowed.** Use `fmt.Errorf("doing X: %w", err)` at package
  boundaries so callers can `errors.Is`/`errors.As`. Don't `panic` outside the parser's own
  documented adversarial-input guards (§7.1) — a malformed request is a `NACK`/`ERROR` reply, not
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
  refactor bundled in; a one-shot script doesn't need a config system. See CLAUDE.md's
  "Mistakes already made once" for the specific ways this has gone wrong before in this project.
- **Don't guess file-format facts.** This is a CLAUDE.md non-negotiable and applies to humans too:
  if you don't know how KiCad actually represents something, check a real file in
  `testdata/boards/`, don't write a plausible-looking value.

## Commit messages

- **One line.** No body, no trailing footer.
- **No AI attribution banners** ("Generated with...", "Co-Authored-By: Claude", etc.), from anyone
  or anything committing to this repo.
- Imperative mood, describes the *why* over the *what* where there's room: `Fix uuid/tstamp
  footprint identity fallback for KiCad 7` beats `Update index.go`.

This applies per-commit on a branch; see below for how a branch's commits become a single entry
on `main`.

## Branching and PRs (GitHub Flow)

`main` is the trunk and is expected to always pass `make verify`. All work — a one-line typo fix
or a multi-day feature, human or AI-agent-driven — goes through a short-lived branch and a PR, not
a direct push to `main`.

1. **Branch off `main`.** Name it `<type>/<short-description>`, e.g. `feat/zone-fill-extraction`,
   `fix/uuid-tstamp-fallback`, `chore/ci-setup`, `docs/contributing-guide`, `test/t12-perf-gate`.
   Keep it short-lived — days, not weeks. If it's drifted far behind `main`, rebase before opening
   or merging the PR.
2. **Commit as you go**, following the commit message rules above. Run `make verify` locally
   before pushing — CI will catch it either way, but don't rely on CI to find a `gofmt` diff.
3. **Open a PR into `main`.** Describe *why*, not just what changed — link the spec section or
   the relevant phase's `docs/plan/phase_0N.md` OQ it resolves if relevant. State which tests you ran, per
   CLAUDE.md's "Definition of done" — a PR description that just says "should work" isn't enough
   for this project's own stated standard.
4. **CI must be green.** The `verify` GitHub Actions workflow runs the same `make verify` as
   local dev (backend build/vet/test/lint against a real Postgres service container, frontend
   lint/typecheck/test/build) on every PR and on every push to `main`.
5. **Merge via squash-and-merge.** One PR becomes one commit on `main`, in the same one-line style
   as any other commit — this keeps `main`'s history exactly as clean as an individual commit is
   meant to be, regardless of how many WIP commits happened on the branch. Delete the branch after
   merging.
6. **No force-pushes to `main`, ever**, and treat force-pushing a shared branch (one someone else,
   or another agent, might already be building on) the same way — rebase-and-force-push your own
   solo branch freely, don't do it to one you don't own alone.

### Recommended GitHub branch protection (not auto-applied)

These aren't set automatically — apply them yourself in **Settings → Branches** for `main` if you
want the workflow above actually enforced rather than just documented:

- Require a pull request before merging (no direct pushes, including from repo admins, if you
  want it airtight)
- Require the `verify` status check to pass before merging
- Require branches to be up to date with `main` before merging
- Do not allow force pushes; do not allow deletion of `main`

## CI

`.github/workflows/verify.yml` runs `make verify` on every PR into `main` and every push to
`main`, against a real `postgres:16-alpine` service container — the same gate as local dev, not a
lighter CI-only substitute. If it's red, the PR isn't done regardless of what local testing showed.
