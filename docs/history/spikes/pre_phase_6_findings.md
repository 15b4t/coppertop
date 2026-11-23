# Pre-Phase-6 findings (2026-10-24)

Housekeeping pass run before Phase 6 (AI-assisted design) starts on `feat/ai-assistant`. Everything here was
checked against the repo or measured on this machine on 2026-10-24; nothing is carried over from another doc
without saying so. Machine: AMD Ryzen 5 PRO 7540U, 12 threads, 14GB RAM, Docker 29.1.3, no GPU.

## pre6-5 — real `kicad-cli` DRC runs locally

`kicad/kicad:9.0` and `kicad/kicad:10.0` are present locally. `TestDRCAgainstRealBoardViaDocker` and
`TestDRCOpensKiCad9FormatBoardViaDocker` both pass (the second takes ~42s because it runs the `large` board).
The earlier note that the backend step of `make verify` fails here for lack of the KiCad 9 image is stale.

## pre6-6 — DRC latency (measured)

Method: `batch.Sandbox` with the real `kicad/kicad:9.0` Docker build, pool size 2, one `OpDRC` per run, each
board run 3 times (the `large` board twice), `FileFormatVersion: 20241229` for every board.

| Board | Size | Wall time per run |
| --- | --- | --- |
| `small` | 326 KB | 1.86 - 2.18 s |
| `qron0b` | 358 KB | 1.73 - 1.93 s |
| `openbook_c1` | 1.3 MB | 2.00 - 2.85 s |
| `medium` | 2.3 MB | 2.01 - 2.16 s |
| `teensy_cv_frontpanel` | 2.6 MB | 0.83 - 0.87 s (see caveat) |
| `large` | 56 MB | 41.0 s, 41.8 s |

- Container start plus `kicad-cli --version` alone: 0.34 - 0.42 s. So with the image already pulled, Docker start is
  not the dominant cost for ordinary boards; "cold start" in the sense of a first-ever image pull is unmeasured and
  not relevant once the image is resident.
- Concurrency: 6 simultaneous `medium` DRC runs on a pool of 2 finished in 4.93 s total, individual runs between
  1.69 s and 4.93 s. The pool queues as designed; throughput is about 2 runs per ~2 s.
- **Caveat on `teensy_cv_frontpanel`:** it is a pre-KiCad-6 file (`(version 20171130)`). Its 0.85 s is faster than
  its size suggests and I did not inspect the report, so treat that row as "may not have loaded". Exit code was 0,
  which `kicad-cli` returns whether or not violations (or load problems) occurred. I did not verify the other rows'
  reports either; they are timings only.
- Takeaway for Phase 6: ordinary boards cost ~2 s per DRC run, `large` costs ~41 s. A multi-iteration agent loop on
  ordinary boards is affordable (5 iterations is ~10 s of DRC); on `large` it is not (5 iterations is ~3.5 min of a
  pooled worker). This supports keeping real DRC as a once-per-candidate gate and bounding iterations.

## pre6-8 / pre6-9 — identity and addressing audit

New test: `internal/kicad/identity_audit_test.go` (`TestIdentityAuditAcrossCorpus`), asserting on all 72 on-disk
corpus boards that every top-level node of an indexed kind (footprint, segment, via, zone, gr_line, gr_text) maps to
exactly one distinct key (no aliasing, no omission) and that keys round-trip through both lookup directions.
Result: **72 boards, 192,180 addressable nodes: 146,168 with a native uuid/tstamp, 46,012 (24%) with a derived-path
key.** No aliasing or omission anywhere. The earlier claim (OQ-10) that nodes lacking identity are now addressable
is confirmed.

### New finding: derived-path keys were not stable across deletes (FOUND 2026-10-24, FIXED the same day)

**Fix:** `session.Session` now owns node ids: assigned once at `New` and carried across `Compact` (`carryIdentitiesLocked`, old and re-parsed roots correspond child-for-child), exposed as `Session.NodeIdentities()`. `ws.SessionRouter.sendBoardLoad` sends those ids via `view.ProjectIdentified`/`TracesIdentified`/`ViasIdentified` instead of re-deriving from the live document. Tests: `internal/session/identity_drift_test.go` (ids stable across delete, restored by undo, stable across Compact), `internal/view` `TestProjectIdentifiedUsesSuppliedIDs`, and `internal/kicad` `TestDerivedIdentityStabilityUnderDelete` (pins that the pure function stays positional). The description below is the original finding.

A derived key is the node's ordinal position among root's children. The doc comment on
`ResolveTopLevelIdentities` says children are never spliced. `DELETE_OBJECT` unlinks a child
(`RemoveChild`), so every later no-identity sibling's *freshly derived* key shifts down by one.

- `TestDerivedIdentityStabilityUnderDelete` (`internal/kicad`): on all 19 corpus boards that have a derived-key node
  after a natively identified one, deleting that earlier node shifts the derived key (19 of 19).
- `TestKnownGapDerivedKeyDriftAfterDelete` (`internal/session`, `teensy_cv_frontpanel`): after a single
  `DeleteObject`, **29,681 of 29,681** derived-key nodes have a freshly derived id that no longer matches `s.Index`,
  and in the case I printed the stale id resolved server-side to a *different* node.
- Why it matters: `s.Index` is built once at load (and on `Compact`), while `internal/view` re-derives ids from the
  live document. A client that re-derives ids after a delete (reconnect, `RESYNC`, a second tab) can send a mutation
  whose id maps to the wrong node. For a human this is a wrong-target edit risk on old-format boards (the 21/72
  boards without per-object uuids); for an agent it is the exact failure survey §5.2 warned about.
- Resolved by the fix above (option (a) of the original decision). Both original probe tests were converted to assertions.
- Related, separate, still open: undoing the delete of a `gr_line` on `teensy_cv_frontpanel.kicad_pcb` returns
  `kicad: gr_line missing a required field` (found while writing the test; not investigated).

### Agent-facing address format (pre6-9)

See "Object addressing for non-UI clients" in `docs/architecture/session-and-protocol.md`.

## pre6-10 — ratsnest does not consult zone fills

Confirmed at `frontend/src/engine/ratsnest.ts:83-90` (disclosed in the code). A net joined only through a pour shows
as incomplete. Rule for Phase 6: the agent's notion of "unrouted"/"unconnected" comes from real DRC
(`unconnected_items`) or the netlist, never the client ratsnest.

## pre6-11 — in-house pour fill does not treat pads as obstacles

Confirmed (the survey's claim was right): `session.gatherZoneObstacles` (`internal/session/create_zone.go`)
collects only same-layer `via` and `segment` nodes; the `CreateZoneParams` doc comment states pad clearance is
deliberately not computed (needs verified footprint transform/mirror handling) and that real DRC is the mitigation.
Rule for Phase 6: an in-house fill must never be used as an agent's inner-loop signal for pad clearance; only real
DRC covers it.

## pre6-12 — compaction vs undo vs open proposals

- `Session.Compact` serializes and re-parses the document, replaces `s.Doc`, rebuilds `s.Index`, and
  **unconditionally clears undo/redo** (`internal/session/compact.go`).
- It is triggered from `applyLocked` only after the arena has grown by 1,000,000 nodes
  (`compactionNodeGrowthThreshold`), synchronously and inside the session lock. It is rare, but an agent merge that
  replays many ops could cross the threshold mid-merge.
- Compact calls `rebaseOverlayLocked`, which rebuilds the `Base` snapshot. A proposal pinned to the old `Base` would
  still reference the old snapshot (safe) but its identities were computed against it, not the new document.
- Holding a `Base` costs about +200MB retained on `large` (figure from `docs/history/plan/phase_06.md`, not re-measured).
- Design rule adopted for Phase 6 (to be confirmed in the plan): a proposal is bound to a `BaseDocVersion`; merge
  replays it by identity against the live session and reports ops that no longer apply; compaction invalidates
  (never silently corrupts) open proposals; concurrent proposals per project are capped.

## BUG-001 status (supports pre6-3)

The log-append rollback exists (`internal/ws/router.go` around line 804 calls `Session.RollbackLastMutation`; added
in commit `bfaafcd`, 2026-08-30). **No test exercises it**: no test in the repo references
`RollbackLastMutation` or fails a log append. The old "not fixed" notes in `tmp/` were stale on the fix but right
about the missing test.

## Decisions needed

1. ~~Derived-key drift fix~~ — decided and done (session-owned stable ids).
2. **"DRC clean" definition** (pre6-7) — decided 2026-10-24: **errors only; warnings are still shown** (not counted toward "clean"). Today's export gate still counts both; changing it is a follow-up (not part of this pass).
