#!/usr/bin/env node
import { existsSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const boardsDir = resolve(here, "../../backend/testdata/boards");

// Skipped explicitly in CI: the corpus is gitignored (docs/history/ROADMAP.md RK-8),
// so a fresh CI checkout has no boards at all. Deliberate, not the same as
// the "corpus not sourced yet" skip below.
if (process.env.CI) {
  console.log("SKIPPED in CI: corpus is gitignored, not present -- see docs/history/ROADMAP.md RK-8.");
  process.exit(0);
}

const boards = existsSync(boardsDir)
  ? readdirSync(boardsDir).filter((f) => f.endsWith(".kicad_pcb"))
  : [];

if (boards.length === 0) {
  console.log(
    "SKIPPED: no benchmark corpus in backend/testdata/boards (see its README).",
  );
  console.log(
    "The docs/history/plan/phase_01.md §10.3 performance gates cannot run until real boards are sourced and pinned.",
  );
  process.exit(0);
}

// PARTIAL, not a full docs/history/plan/phase_01.md §10.3 pass: the client render-path gates in that
// table (time to first paint, sustained frame time, drag frame time,
// browser heap) need a real browser with a GPU/WebGL context to measure
// honestly. This sandboxed environment has neither, and simulating those
// numbers would be exactly the kind of unverifiable claim CLAUDE.md's
// "Definition of done" warns against ("State which tests you ran. Do not
// report success on the basis of code reading alone.").
//
// What IS measured here and now: backend parse/serialize throughput,
// via `go test ./internal/kicad -bench=. -benchmem` against this same
// corpus (backend/internal/kicad/bench_test.go) -- run that for real
// numbers. This script exists so `make verify` has something to run
// against the corpus without silently skipping now that boards are
// sourced, and so the gap is visible rather than papered over.
console.log(`PARTIAL: corpus present (${boards.join(", ")}).`);
console.log("Backend parse/serialize throughput: see `go test ./internal/kicad -bench=. -benchmem`.");
console.log(
  "Client render-path gates (docs/history/plan/phase_01.md §10.3 first paint / frame time / heap) are NOT measured -- " +
    "no browser/GPU available in this environment. Verify manually with a real browser " +
    "before relying on this as a docs/history/plan/phase_01.md §10.3 pass.",
);
process.exit(0);
