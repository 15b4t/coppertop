# Corpus benchmark results

`corpus_bench.ndjson` is an append-only log produced by
`go run ./cmd/corpusbench` (run from `backend/`). Each line is one JSON
object: one metric, for one corpus board, at one git commit.

This directory is git-tracked even though `testdata/boards/` (the corpus
that produces these numbers) is not — see `testdata/boards/README.md` and
`docs/ROADMAP.md`'s RK-8. The point is to keep real, repeatable measurement
history across commits, not to re-derive it from a doc every time a
decision needs a number.

## Why this exists

Several real architectural decisions in this project were made from numbers
that were measured once, by hand, against one or two boards, then
transcribed into a prose doc and never re-run:

- ISS-04's "~198MB steady-state per open session... a floor, not a ceiling"
- ISS-03's "184ms at 50k commands" (justified the retention-depth=10 choice)
- ISS-06's "373ms/483MB" per-mutation rematerialize cost
  (`tmp/planning/track4_2_rematerialize_benchmark.md`)
- ISS-20's "plausibly 350-450MB" UUID-index estimate — this one turned out
  to be wrong by roughly two orders of magnitude once actually measured
  (see below); it was reasoning from `map[string]Node`'s per-entry overhead
  times the arena's total node count, but `BuildFullIndex` only indexes six
  top-level kinds (footprint/segment/via/zone/gr_line/gr_text), not every
  node in the tree — real entry counts are in the tens of thousands, not
  millions.

None of those were wrong to measure by hand once — but a single sample on
one board, never re-run, can't be trusted as the corpus grows or the code
changes. `corpusbench` sweeps every board in `testdata/boards/` (34 as of
2026-09, 3.3KB to 84.8MB) instead of the 1-3 hand-picked files the existing
`go test -bench` suite covers.

## What's measured (v1, backend-only)

| Metric | What it answers |
|---|---|
| `parse_time_ns` / `parse_bytes_per_sec` | Parser throughput, corpus-wide (existing `BenchmarkParse{Small,Medium,Large}` only covers 3 boards) |
| `serialize_time_ns` / `serialize_bytes_per_sec` | Serializer throughput, corpus-wide |
| `node_count` | Real arena size per board, for normalizing the metrics above |
| `parse_resident_bytes` | Heap growth from `kicad.Parse` alone |
| `index_resident_bytes` | Heap growth from `kicad.BuildFullIndex` alone — isolates ISS-20's specific claim |
| `nettable_resident_bytes` | Heap growth from `kicad.BuildNetTable` alone |
| `session_resident_bytes_total` | The three above, summed — what a real `session.New` costs, i.e. ISS-04's per-project RAM floor |
| `session_resident_bytes_per_source_byte` | Same ratio `TestCorpusMemoryFootprint` (`internal/kicad/arena_test.go`) already pins for 3 boards, extended corpus-wide |
| `compact_time_ns` / `compact_nodes_reclaimed` | `Session.Compact()` cost after 2000 create/delete cycles, corpus-wide — existing `BenchmarkCompactOnLargeBoard` only covers `large.kicad_pcb` |

**Deliberately not in v1** (needs Docker and/or a real Postgres, out of
scope for this pass): DRC/ERC container latency (ISS-16), command-log
replay/`Reconstruct` latency by depth (ISS-03/05), Postgres row-size and
compression numbers (`tmp/reviews/storage_design_proposal.md` §9), and
zonefill timing/degradation-rate across the corpus (ISS-02/22 — needs
per-zone obstacle extraction, currently only exercised by hand for one
zone in `internal/zonefill/fill_corpus_test.go`). Frontend render/rebake
cost (ISS-11/13) is also not attempted here, though note for the record:
Playwright + headless Chromium **are** actually available in this sandbox
(contrary to `frontend/scripts/bench.mjs`'s standing disclaimer, which was
written against an earlier, real limitation) — a real browser-based rebake
benchmark is possible as a follow-up, just not built in this pass.

## Running it

```
cd backend
go run ./cmd/corpusbench
```

Takes well under a minute for the full 34-board corpus (measured: ~12s).
Not part of `make verify` — see `cmd/corpusbench/main.go`'s package doc for
why. `make bench-corpus` from the repo root runs it with default paths.

## Reading it

Each line: `{"timestamp","git_commit","metric","board","board_bytes","value","unit","n","note"}`.
Filter/aggregate with `jq` or any NDJSON tool, e.g.:

```
jq -s 'map(select(.metric=="session_resident_bytes_total")) | sort_by(.board_bytes)' bench_results/corpus_bench.ndjson
```
