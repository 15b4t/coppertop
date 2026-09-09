# Storage and Revisions

**Part of the `docs/architecture.md` topical set** — see that file for the whole-system overview
this zooms in on. Covers `backend/internal/store` and the save/download/checkpoint paths in
`backend/cmd/server`. Everything below was checked against real code and real migrations on
2026-09-09, not carried forward from older docs without verification — several claims below turned
out to still be true (content-addressing, the deliberate per-account double-charge), and the
checkpoint/retention mechanism described is materially newer than what the archived Phase 2
architecture doc (`docs/architecture/archive/phase_02.md` Δ2) originally proposed.

## The core model: content-addressed blobs + event-sourced revisions

A project's files are never stored as "the current bytes at `projects/{id}/source.kicad_pcb`."
Instead:

- **`internal/store.BlobStore`** (`blobstore.go`) is content-addressed storage layered over a plain
  `ObjectStore`: `Put` hashes the content with SHA-256, and a `blob_refs` table
  (`sha256, ref_count, bytes`) is upserted via `INSERT ... ON CONFLICT (sha256) DO UPDATE SET
  ref_count = blob_refs.ref_count + 1`. Two projects — or two revisions of the same project — with
  byte-identical content share one physical blob. `BlobKey(hash)` returns the `"blobs/<hash>"`
  object-store key; `ParseBlobKey` recognizes that shape versus a legacy pre-content-addressing key
  (`"projects/{id}/source.kicad_pcb"`), which exists for projects uploaded before this scheme and is
  deliberately never treated as reference-counted.
- **`session_commands`** (and its schematic counterpart) is the append-only patch log Phase 1 already
  had; `internal/session.Reconstruct` replays it from a source or checkpoint to rebuild any historical
  state — the same mechanism used for crash recovery. A "revision" is mostly a **marker**
  (`project_id, revision, doc_version, file_role, sha256, created_at`), not a second full copy of the
  file — `revisions.uri` is only non-null for an actual stored checkpoint blob.

**Why this exists**: a real 2026-08-14 check of this project's own dev data found 88 stored
"projects" backed by only 6 distinct file contents (46 copies of one file, 29 of another, from
repeated test uploads with no deduplication), plus every explicit save writing a full new copy of the
whole file even though a mutation typically touches a few lines. Content-addressing fixes the first
problem; event-sourced revisions (reconstruct-and-checkpoint instead of snapshot-every-save) fix the
second.

## Retained checkpoints, promotion, thinning, pruning

Reconstructing a long-lived project by replaying its *entire* command history on every download would
get slower without bound. The fix, `internal/store/retention.go` (migration
`0012_retained_checkpoints.sql`), gives `revisions` three more columns:

- **`retained`** — exempt from the demotion an ordinary save otherwise performs unconditionally on
  the previous checkpoint.
- **`command_id`** — this checkpoint's own `session_commands` high-water mark at save time.
- **`engine_versions`** — a `jsonb` tag (currently `{"zonefill": zonefill.FillAlgorithmVersion}`) for
  which versioned-algorithm build produced this checkpoint's content — see "Replay purity" below for
  why this matters.

**Promotion** (`store.ShouldPromote`, called from `handleSave` before inserting a revision row): a
save becomes a retained checkpoint when there is no retained checkpoint yet for the project
(bootstrap — the first checkpoint of a project's life is always retained, so pruning always has a
floor), when accumulated `session_commands.params_json` bytes since the last retained checkpoint
reach `CHECKPOINT_PROMOTION_BYTES` (env-configurable, default **3 MiB / 3145728 bytes** per
`backend/.env.example`), or when the current build's `engine_versions` differ from the last retained
checkpoint's. A non-promoting save behaves as before: the previous checkpoint (if not itself retained)
is demoted and its storage released.

**Logarithmic thinning** (`store.RetainedCheckpointsToKeep`, a pure function run only on a promoting
save): keeps the new head plus whichever existing checkpoint is nearest each power-of-two distance
back from head (1, 2, 4, ... 2^(depth-1) saves back — `CHECKPOINT_RETENTION_DEPTH`, default **10**).
A real, fixed bug is worth recording here since it changes what "the prune floor" means: an earlier
version of this function pinned the *global oldest* checkpoint unconditionally as a fallback, which
meant the prune floor could never advance past a project's very first checkpoint — pruning would
silently never reclaim anything for a long-lived project. The corrected rule (commit `c2ab0c8`, "pin
the oldest" is a **no-floor fallback**, only triggered when the power-of-two matching kept none of the
prior checkpoints at all, not a permanent pin) genuinely advances the floor over a project's lifetime —
`TestRetainedFloorAdvancesOverManyPromotions` (`internal/store/retention_test.go`) simulates 5000
sequential promotions at depth 10 and shows the retained floor moving from revision 1 (through
head≈500) to 385 (head 1000) to 4609 (head 5000).

**Pruning's guardrail**: before `CommandLog.PruneBelow` runs, the new prune floor's own blob is
re-read and run through a T-1-style self-consistency check (parse → serialize → compare byte-for-byte
against itself). A floor that fails this is never trusted as a replay base — pruning is skipped for
that save (loudly logged), without failing the save request itself.

**`reconstructRevision`'s base-switch** (`cmd/server/handlers.go`) is what makes pruning *safe*, not
just an optimization: it finds the nearest checkpoint with a real stored blob at or before the target
`doc_version` and replays only the delta between that checkpoint and the target, instead of always
starting from the original upload. `session.Reconstruct` takes a `baseDocVersion` parameter for this.
Without it, an old-style "always replay from source" reconstruction would silently produce wrong
content (or fail its own doc_version check) for any revision at or after a pruned floor —
`TestReconstructionAfterPruningUsesNearestCheckpoint` reproduces this failure mode directly against
the old code path to prove the fix is load-bearing.

## Replay purity (why this all has to be argued, not assumed)

The whole reconstruction model assumes replaying a logged command reproduces the *exact* state the
original live call produced. That assumption isn't automatically true and one command already broke
it silently: `CREATE_ZONE`'s replay case called the real `internal/zonefill.Fill` algorithm again
against whatever geometry existed at replay time, rather than replaying the original computed result.
That's fine only as long as `zonefill.Fill` never changes behavior across a code change — and this
project already shipped two behavior changes to it without anything catching the risk (a thermal-relief
fallback fix, then boundary-clipping/tessellation work). The fix: `CREATE_ZONE`'s logged row now
carries the computed `zone_fill` geometry plus the `zonefill.FillAlgorithmVersion` that produced it;
replay recomputes only if the row's stored version still matches the running build's version,
otherwise it reconstructs directly from the stored geometry. The general rule this establishes for any
future non-deterministic-across-code-change command: either version-gate the recompute, or store the
computed result outright and never recompute at replay time at all. This also matters for
`UNDO`/`REDO` specifically — replay's undo-stack rebuild is only correct if every forward action
replayed so far was itself deterministic, so an incorrectly-replayed create would silently corrupt a
subsequent replayed undo, not just misrender a fill.

## Session eviction (ISS-04) — not a storage mechanism, but shares the same lock discipline

Not part of persistent storage, but documented here because it's the other half of "how long does a
project's state live somewhere": `cmd/server/registry.go`'s `Registry[T]` (shared by both
`ProjectRegistry` and `SchematicRegistry`) evicts a cached in-memory session once it's idle
(`EVICTION_IDLE_TIMEOUT`, default 20m) and has zero active WebSocket connections, plus a
resident-count backstop (`EVICTION_MAX_RESIDENT`, default 200) that evicts oldest-idle sessions first
if the cache grows past that many concurrently-resident projects. A session with any active connection
is never evicted regardless of either knob — evicting one would silently drop messages for a live
connection, since `HandleMessage`/`HandleClose` no-op on a cache miss. See
`docs/architecture.md`'s process-topology section for the single-instance-vs-sticky-routing decision
this implements, and note two disclosed, deliberate scope cuts: eviction does not force a checkpoint
first (a performance tradeoff, not a correctness gap — the model above is already correct regardless
of when a session is evicted), and the backstop counts resident *sessions*, not resident *bytes*, since
no live per-session byte-size hook exists (`backend/bench_results/README.md`'s offline `corpusbench`
tool is the closest thing that exists today, and it's not wired to anything live).

## Per-account storage accounting is a deliberate over-count, not a bug

`internal/store.QuotaStore.ReserveStorage(ctx, accountID, n)` is called with the **full byte length of
whatever was just uploaded or saved** (`cmd/server/handlers.go:114` and `:211`), regardless of whether
`BlobStore.Put` actually wrote new bytes or just incremented an existing blob's `ref_count`. This means
an account is billed in full for every blob it references, even ones that are byte-identical to
something another account (or the same account's own earlier revision) already stored — the sum of
every account's `storage_bytes_used` counter can genuinely exceed the platform's real physical storage.
This was a deliberate design call (not rediscovered as a defect here — see the original architecture
delta's own explicit reasoning), and it's the right billing choice: it is public catalog-style
reasoning applied to storage — an account shouldn't get free capacity just because someone else
uploaded the same board first. Reservation is atomic and check-then-increment in one conditional
`UPDATE ... WHERE storage_bytes_used + $2 <= storage_quota_bytes`, so concurrent requests from the same
account can't both pass a check and double-spend the quota, and a request that would exceed quota never
increments the counter at all. `ReleaseStorage` gives a reservation back when a write that reserved
space never actually completes.

Two-tier rate limiting sits alongside this: a per-connection WebSocket mutation limit (cheap, existed
since Phase 1) and a separate, tighter per-account limit on HTTP-surface operations — uploads, saves,
and (most expensive) batch-tooling requests, deliberately capped below the batch worker pool's total
capacity so one account can't starve every other account's DRC/export requests (see
`architecture/manufacturing-and-batch-tooling.md`).

## What's real and shipped vs. still open

- ✅ Content-addressed blobs with refcounting, event-sourced revisions, retained-checkpoint
  promotion/thinning/pruning, replay-purity version-gating — all real, all tested
  (`internal/store/*_test.go`), all merged as of commit `c2ab0c8`.
- ⏳ The multi-file `project_revisions` manifest (one project "save" event tying together per-file
  revision rows for `.kicad_pcb`/`.kicad_pro`/`.kicad_sch`) is **not built**. `revisions.file_role`
  exists as a column (`pcb`/`pro`/`sch`) but there is no manifest tying rows together into one
  project-level save event yet — a project's `.kicad_pro` association (`pro_uri`/`pro_bytes` on
  `projects`) is a narrower, non-revisioned single-current-value field, not part of this history model.
- ⏳ `.kicad_pro`'s own byte-exact round-trip guarantee is unresolved as a format-writer question
  (JSON, not S-expression — `internal/kicad` has no reader/writer for it; `internal/kicadpro` is a
  separate, narrower JSON reader/writer built just for net-class editing, not verified against R-DAT-2
  the way `.kicad_pcb`/`.kicad_sch` are).
- ⛔ Per-account retention-depth-as-a-plan-attribute (an idea from an earlier internal proposal) was
  deliberately not built — this codebase has no billing/plan/tier concept anywhere, and
  `CHECKPOINT_RETENTION_DEPTH` is one global, env-configurable value for every account.
