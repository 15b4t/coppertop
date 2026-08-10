#!/usr/bin/env node
import { existsSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, resolve } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const boardsDir = resolve(here, "../../backend/testdata/boards");

const boards = existsSync(boardsDir)
  ? readdirSync(boardsDir).filter((f) => f.endsWith(".kicad_pcb"))
  : [];

if (boards.length === 0) {
  console.log(
    "SKIPPED: no benchmark corpus in backend/testdata/boards (see its README).",
  );
  console.log(
    "The §4.6 performance gates cannot run until real boards are sourced and pinned.",
  );
  process.exit(0);
}

console.error(`TODO: implement §4.6 performance gates against: ${boards.join(", ")}`);
process.exit(1);
