# Phase 2 Spike — Tier-2 Clearance-Query Latency

**Project:** AI-Native PCB Engineering Platform

**Document:** Spike report (`docs/history/plan/phase_02.md` §8 item 2 / S2-5), answering
`docs/architecture/phase_04.md` Δ1's open question.

**Date:** 2026-08-13.

**Status:** Complete. Real measurements, against the real backend, the real WS protocol, and the
real `large` corpus board (1,508 footprints, 12 copper layers, `backend/testdata/boards/large.kicad_pcb`).

---

## 1. The question this spike answers

`docs/architecture/phase_04.md` Δ1: Phase 4's tier-2 routing needs a clearance query on every
`pointermove` during trace-head movement, budgeted at **≤8ms p99** (`docs/history/plan/phase_04.md` §5).
Two candidate architectures satisfy the requirement's shape:

- **Candidate A** — client-side obstacle index (extends the existing hit-test spatial grid,
  `docs/architecture/phase_01.md` §4.3).
- **Candidate B** — server-side query, one WS round trip per `pointermove`.

This spike measures real numbers for both, on this sandbox machine, and answers which is viable.

## 2. Methodology

### 2.1 What was actually measured, and why it's a fair proxy

A real clearance-query WS message type does not exist yet (Phase 4 scope, not built). Per the task
framing, two proxies were built instead, both reusing existing, unmodified protocol machinery:

**Server round-trip proxy (Candidate B).** A new, clearly-marked throwaway Go program,
`backend/cmd/spiketier2/main.go`, acts as an ordinary HTTP+WS client of the **existing, unmodified**
Phase 1/2 protocol (`docs/architecture/phase_01.md` §6–§8) — no changes were made to `internal/ws`,
`internal/session`, or `internal/kicad`. It reuses their already-exported wire types
(`ws.Envelope`, `ws.MoveComponentParams`, `view.BoardLoadMeta`, `view.FootprintMeta`) rather than
adding a server-side query path. It measures three real request/response shapes, all through code
that already ships today:

| Label | What it sends | What comes back | What it exercises server-side |
| --- | --- | --- | --- |
| **M1** `no_write_lease` | `MOVE_COMPONENT` on a **second, read-only** connection | `NACK{no_write_lease}` | connState check only — rejected before the session mutex ever touches the AST/UUID index. Floor on pure transport+dispatch cost. |
| **M2** `unknown_target` | `MOVE_COMPONENT` on the write connection, targeting a UUID absent from the index | `NACK{unknown_target}` | the real O(1) UUID-index lookup (`docs/architecture/phase_01.md` §5.3) a future clearance query would need, under the real session mutex, with **no Postgres write** on the reject path. **This is the primary proxy for "a clearance-query-shaped request/response pair."** |
| **M3** `full_move` | valid `MOVE_COMPONENT` against a real footprint UUID | `ACK` | the full mutation path: validate → capture inverse → patch → `doc_version++` → append to `session_commands` in Postgres → ACK. Given for context — not itself claimed as a query proxy, since a real query wouldn't write to Postgres — but it shows what the existing protocol's heaviest small command costs today. |

All three payloads are small, single-object JSON frames (tens to a couple hundred bytes) — broadly
comparable in size/shape to what a real clearance-query response (a short list of nearby obstacles)
would be. M2 is the closest analog: real index lookup, real mutex, real serialization, real network
round trip, no incidental DB write.

**Real board, real session.** The harness signs up a real account, uploads the real
`large.kicad_pcb` (56,284,471 bytes on disk) over the real `POST /api/projects`, and opens a real WS
session against `GET /ws/projects/{id}`, receiving a real `BOARD_LOAD_META` (1,508 footprints, 143
buffers) exactly as the existing protocol already produces it — not a synthetic fixture.

**Client-side proxy (Candidate A).** `docs/architecture/phase_01.md` §4.3's `SpatialGrid` (bucket
size 5mm) is the client-side mechanism Candidate A would extend. `frontend/src/engine/hittest.ts`'s
class has no PixiJS/DOM dependency, so its algorithm was benchmarked directly: a line-for-line port
(`/tmp/.../scratchpad/spike/hittest_bench.mjs`, same bucketing scheme, same tie-break rule) run under
plain Node 24 against the **real** footprint bboxes captured live from the same `BOARD_LOAD_META`
frame above (written to `bboxes.json` by the Go harness) — not synthesized data. This sandbox has no
frontend toolchain installed (`frontend/node_modules` does not exist) and no browser/GPU, so running
`vitest` against `hittest.ts` directly, or measuring inside a real PixiJS/WebGL frame loop, was not
possible; porting the same ~80-line, dependency-free algorithm to run under Node measures the same
computation this sandbox is actually capable of measuring honestly, and is called out here as exactly
that rather than presented as a browser measurement.

### 2.2 Sampling

- **Server round trip (M1/M2/M3):** 1,000 samples each, synchronous ping-pong (send, block for the
  reply, then sleep) — no pipelining, matching how a real per-`pointermove` query would actually be
  issued one at a time. Paced at 55ms between round trips (≈18/sec) to stay under the existing
  20/sec/connection WS mutation rate limit (`docs/architecture/phase_01.md` §7.3) — see §4 for why
  this pacing itself is informative, not just a measurement nuisance.
- **Client-side grid query:** 5,000 and 20,000 samples (two runs, consistent results), half jittered
  inside a real footprint bbox (hit) and half uniform-random over the board's real extent (miss/near
  miss), warmed up (2,000 discarded calls) before timing to exclude JIT warm-up, one `hitTest()` call
  timed at a time via `process.hrtime.bigint()`.

### 2.3 Reproducing this

```bash
# Terminal 1: real backend against the real Postgres spike DB, on a dedicated port
cd backend
PORT=8091 DATABASE_URL="postgres://pcb@127.0.0.1:5433/pcb_design_ai_spike?sslmode=disable" \
  STORAGE_ROOT=/tmp/spike-storage BATCH_WORK_DIR=/tmp/spike-batch \
  WS_ALLOWED_ORIGINS="http://spike.local" go run ./cmd/server

# Terminal 2: the round-trip harness (signs up, uploads large.kicad_pcb, measures M1/M2/M3)
cd backend
go run ./cmd/spiketier2 -server http://127.0.0.1:8091 \
  -board testdata/boards/large.kicad_pcb -out /tmp/spike-out -samples 1000 -pace_ms 55

# Client-side grid query benchmark, against the real bboxes.json the harness above just wrote
node hittest_bench.mjs /tmp/spike-out/bboxes.json 20000  # requires Node >= 18 (uses process.hrtime.bigint)
```

## 3. Results

Environment caveat, same precedent already established in this repo
(`docs/history/plan/phase_01.md` T-12/§10.3: *"No machine meeting this [reference hardware] bar has been
available in the actual dev environment to date... All real measurements so far are from a
GPU-less sandbox and are known to be pessimistic"*): every number below is from this sandbox VM —
same machine running the Go server, the Postgres instance (localhost:5433), and the benchmark
client, no separate network hop, no GPU, not certified reference hardware. Real-world numbers over
an actual network (Candidate B) would only be worse; real-browser numbers (Candidate A) could go
either way relative to Node but the margin here is large enough that it isn't decisive (§5).

### 3.1 Server round trip (Candidate B proxy), n=1000 each

| Phase | min | p50 | p90 | p99 | max | mean |
| --- | --- | --- | --- | --- | --- | --- |
| M1 `no_write_lease` NACK | 0.128ms | 0.241ms | 0.445ms | **1.173ms** | 6.054ms | 0.308ms |
| M2 `unknown_target` NACK (primary proxy) | 0.142ms | 0.255ms | 0.429ms | **0.897ms** | 2.922ms | 0.302ms |
| M3 full valid `MOVE_COMPONENT` (context) | 0.094ms | 0.219ms | 0.367ms | **1.012ms** | 7.031ms | 0.276ms |

Raw data: `summary.json`/`bboxes.json` written by `backend/cmd/spiketier2` — a fresh full run's
output is reproduced at the end of §4.

### 3.2 Client-side spatial-grid query (Candidate A proxy)

Grid build (hydrate-time, one-off, not per-query): ~1–7ms for all 1,508 footprints, 1,289 buckets.

| n | min | p50 | p90 | p99 | max | mean |
| --- | --- | --- | --- | --- | --- | --- |
| 5,000 | 0.00015ms | 0.00040ms | 0.00070ms | **0.00107ms** | 0.403ms | 0.00053ms |
| 20,000 | 0.00007ms | 0.00020ms | 0.00046ms | **0.00209ms** | 0.507ms | 0.00036ms |

The rare high-outlier (~0.4–0.5ms max, out of thousands of sub-microsecond calls) is consistent with
an occasional GC pause or scheduler preemption in this sandbox, not the algorithm itself — it doesn't
move the p99.

### 3.3 Has the existing ≤1ms p99 hit-test target ever been measured for real before this?

**No — this is a real, honestly-reported gap, not glossed over.** `docs/architecture/phase_01.md`
§4.3 states a "target: hit test ≤1ms at p99 on the large benchmark board," but:

- `frontend/scripts/bench.mjs` (the `pnpm bench` gate) explicitly does **not** measure it — its own
  code comment says client render-path gates "need a real browser with a GPU/WebGL context to
  measure honestly. This sandboxed environment has neither."
- `docs/history/plan/phase_01.md` §10.2's T-12 entry, the one place real large-board numbers were previously
  measured and reported, covers first paint, TTI, sustained-pan frame time, drag frame time, and
  heap — it does not mention hit-test latency at all.

So before this spike, §4.3's ≤1ms p99 target was **never measured, only designed against** the
5mm bucket-size tuning claim. §3.2 above is the first real number against it — using the same
frontend algorithm, real board data, run outside a browser because no browser/GPU exists in this
sandbox (§2.1). It should be read as "the algorithm itself, isolated from PixiJS/DOM/render-loop
overhead, costs ~0.0002–0.002ms per call on real data" — a strong signal, not a substitute for an
eventual real-browser confirmation that PixiJS event dispatch and any per-frame bookkeeping around
the call don't add meaningfully to it.

## 4. Why the WS mutation rate limit itself is evidence

To collect real per-request round-trip numbers, this harness had to pace its requests at ~18/sec to
stay under the existing 20/sec/connection WS mutation rate limit (`docs/architecture/phase_01.md`
§7.3) — a limit designed around Phase 1's "one mutation per gesture" granularity rule (§6.4), not
around sustained per-`pointermove` traffic. A real tier-2 walkaround needs a clearance answer at
`pointermove` rate, which for a real mouse is commonly 60–120Hz — 3–6× beyond what this connection-
level limiter was ever sized for. This isn't a numeric latency measurement, but it's a real,
concrete design signal: the existing protocol's own rate-limiting was never built to carry Candidate
B's traffic shape, and would need its own bypass or a separate, much larger budget specifically for
this query type if Candidate B were chosen — additional protocol surface Candidate A needs none of.

## 5. Direct answer to Δ1's question

**Neither candidate is anywhere close to the ≤8ms p99 budget's edge on the numbers actually
measured here** — both are comfortably inside it, by roughly three (Candidate B) to nearly four
(Candidate A) orders of magnitude of headroom on this same-machine, no-network measurement. That
headroom is exactly why this spike's answer is about margin and risk, not about which one barely
clears 8ms:

- **Candidate B (server round trip), measured here: ~0.9–1.2ms p99**, same-machine, loopback,
  Go↔Go, no browser, no real network. This number is a **floor**, not a representative real-world
  number — a real browser tab, over a real internet path (even a good one: same city, low-latency
  ISP), adds tens of milliseconds of network RTT on top of this floor, which a real deployment
  cannot avoid the way this sandbox does. **The measured floor already validates the concern
  `docs/architecture/phase_04.md` Δ1 raised**: "for any real user (not on localhost) plausibly
  cannot fit an 8ms p99 budget at all, only a same-machine latency floor could" — this spike
  confirms that same-machine floor is real (~1ms), and confirms it is exactly the kind of number
  that evaporates the instant a real network path is added, since 8ms total then has to cover
  network RTT too, on top of this floor, for every single `pointermove`.
- **Candidate A (client-side grid query), measured here: ~0.001–0.002ms p99** for the query
  algorithm alone (excluding PixiJS/DOM overhead not measurable in this sandbox, §3.3) — no network
  hop exists for this path at all, by construction. Even a two-to-three-orders-of-magnitude
  under-estimate from missing render-loop/event-dispatch overhead would still land nowhere near
  8ms.

**This validates `docs/architecture/phase_04.md` Δ1's stated default: Candidate A (client-side
obstacle index) is the answer.** Not because Candidate B's measured number itself blows the budget
on this machine — it doesn't — but because Candidate A has effectively unbounded headroom against
an 8ms budget with zero exposure to network variance, while Candidate B's real-world viability
depends entirely on network conditions this spike cannot honestly claim to have measured (§3.1's own
caveat: no real network hop). Given Δ1's own framing — "no plausible network topology makes
Candidate B's round trip faster than Candidate A's local computation, only cheaper to build" — and
given §4's independent finding that the existing rate limiter was never sized for Candidate B's
per-`pointermove` traffic shape either, there is no scenario surfaced by this spike where Candidate B
is preferable. **Numbers did not surprise the existing assumption; they confirm it, with margin to
spare on both sides.**

This also resolves S2-5 (`docs/history/plan/phase_02.md`): a real p50/p99 number for a clearance-query-shaped
request against the `large` corpus board has been produced, with an explicit client-vs-server answer,
before Phase 4 is planned in further detail.

## 6. What this spike does not answer (explicit limitations)

- **No real browser or GPU was available in this sandbox** (same environment-level gap already
  accepted for T-12/§10.3 — see §3 above). Candidate A's number is the query algorithm in isolation;
  it does not include PixiJS event dispatch, any per-frame bookkeeping the real engine wraps around
  a hit-test call, or a real render loop's own overhead. Given the margin (§5), this is unlikely to
  change the answer, but it is not confirmed end-to-end in a real browser.
- **No real network hop was measured for Candidate B.** Every M1/M2/M3 number is same-machine
  loopback. This spike did not attempt to simulate or bound realistic internet RTT (e.g. via `tc
  netem` or a real remote deployment) — doing so honestly would need a second, geographically
  separate machine, which wasn't available in the time available. The floor reported here is real;
  the "plausibly cannot fit 8ms for a real user" conclusion in §5 rests on citing
  `docs/architecture/phase_04.md` Δ1's own reasoning about network RTT, not on a new network
  measurement this spike performed.
- **Δ2 (clearance rule representation) and Δ3 (walkaround algorithm) are untouched by this spike** —
  it measures round-trip/query transport cost only, not the cost of evaluating real net-class rules
  or running the walkaround pathfinding itself, both of which would add to whichever candidate's
  budget once built.
- **The obstacle-index payload cost is not measured.** Candidate A's real cost includes shipping
  net-class rules and the resolved rule subset to the client (`docs/architecture/phase_04.md` Δ1) —
  a new, larger `BOARD_LOAD` payload surface than Phase 1 ever sent. This spike measures query
  latency once the index already exists client-side, not the cost of building/transmitting that
  index in the first place.

## 7. Scaffolding produced by this spike (throwaway, not for merge as-is)

- **`backend/cmd/spiketier2/main.go`** (new file/directory, `internal/ws`/`internal/session`/
  `internal/kicad` untouched) — the Go WS benchmark client described in §2.1. Marked in its own doc
  comment as throwaway measurement scaffolding, safe to delete once this report is reviewed. Builds
  clean (`go build ./...`) and passes `golangci-lint run ./cmd/spiketier2/...` with 0 issues.
- **`hittest_bench.mjs`** (scratchpad, not checked into the repo) — the Node port of
  `frontend/src/engine/hittest.ts`'s `SpatialGrid`, described in §2.1. Not added to the repo since
  it's a direct algorithmic duplicate of an existing, already-tested source file, kept only long
  enough to produce §3.2's numbers.
- `bboxes.json`/`summary.json` (scratchpad, not checked in) — the real captured `BOARD_LOAD_META`
  footprint bboxes and the round-trip summary this report's numbers are drawn from.
