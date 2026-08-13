# Phase 2 Architecture — Platform Foundations & PCB Core Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 2 Architecture (the *how*) — a **delta** against
[`docs/architecture/phase_01.md`](phase_01.md). Read that document first; this one only describes
what's new or changed.

**Version:** v0.1.0 (draft)

**Status:** Planned. Several sections below are marked **OPEN** rather than decided — per this
project's standing rule (`docs/plan/phase_01.md` §11), a file-format or architecture fact that
hasn't been verified against a real invocation or a real file does not get guessed into a spec.

---

## Δ1. Object Lifecycle Protocol

Phase 1's protocol (architecture §6.4-§6.5) has exactly three mutation actions, each targeting an
*existing* object by UUID, with no notion of an object appearing or disappearing. This phase's
single largest architectural change is generalizing that to arbitrary create/delete/edit.

**Action shape.** Rather than one generic `CREATE_OBJECT{type, params}` action, this phase keeps
Phase 1's pattern of one action per operation with a typed `parameters` shape — `CREATE_TRACE`,
`CREATE_VIA`, `CREATE_FOOTPRINT`, `CREATE_ZONE`, `CREATE_TEXT`, `CREATE_GRAPHIC`, `DELETE_OBJECT`,
`EDIT_OBJECT`. This trades a longer `Action` enum for compile-time-checked parameter shapes on both
sides, consistent with how `MOVE_COMPONENT`/`ROTATE_COMPONENT`/`FLIP_COMPONENT` are already
distinct actions rather than one generic `MUTATE`. `DELETE_OBJECT` and `EDIT_OBJECT` stay generic
(target by UUID, type-agnostic) since deletion and simple field edits don't need per-type
parameter shapes the way creation does.

**Server-assigned identity.** A client creating an object doesn't know its UUID until the server
assigns one — the same "sender doesn't know the result" situation Phase 1 already solved for
`UNDO`/`REDO` (architecture §6.5's `ACK` shape). The same mechanism extends: `ACK` for a `CREATE_*`
action carries the server-assigned UUID in the existing `target_uuid` field (which is otherwise
unused on the *request* side of a create, since the object doesn't exist yet to be targeted).

**Undo across creation.** Phase 1's inverse commands are always simple field-value patches — MOVE's
inverse is "set position back to X,Y," never a node insertion or removal. Undoing a `DELETE_OBJECT`
means re-inserting an entire subtree at a specific position in its parent's child list, and doing so
byte-identically (same whitespace, same child order) or T-2's guarantee (a diff touches only
intended nodes) breaks. The inverse of a delete must therefore capture not just the removed node's
full serialized form, but its exact position among its siblings — this is a genuinely new kind of
inverse, not a generalization of Phase 1's `AtomEdit` (flip.go's closure-based inverse, architecture
§5.5), which only ever mutated existing atoms, never removed or inserted a `Node`.

**Where does a new node go?** — **OPEN.** When KiCad's own editor adds a footprint, trace, or zone,
it inserts the new `(footprint ...)` / `(segment ...)` / `(zone ...)` node into the file at some
position KiCad itself chooses — appended to the end of that object type's run of nodes, in
practice, based on informal familiarity with KiCad-authored files, but this has **not been verified
against a real KiCad edit-and-resave** the way every other format fact in this codebase is. Do not
assume "append at the end" is correct without checking: open a real board in real KiCad, add one of
each object type, save, and diff. This blocks R-DAT-3 (a creation's diff touching only the intended
nodes) for every object type and should be resolved early in this phase's implementation, the same
way OQ-2/OQ-4 were resolved for Phase 1 — by opening a real file, not by reasoning about what seems
likely.

## Δ2. Project-Directory Storage Model

Phase 1 stores one file per project (`source.kicad_pcb`, `rev_{n}.kicad_pcb`). A KiCad project is
actually a directory: `.kicad_pro` (JSON), `.kicad_pcb`, `.kicad_sch` (Phase 3+), `fp-lib-table`,
local library files. This phase's storage model must generalize from "one file, N revisions" to "N
files, each independently revisioned."

Proposed extension (not yet implemented, described here as the shape to build toward):

- The `revisions` table gains a `file_role` column (`pcb`, `pro`, `sch`, …) — a revision row now
  identifies one file's revision, not the whole project's.
- A new `project_revisions` manifest ties a project-level "save" event to the set of per-file
  revision rows it touched, so "download this project at revision N" resolves to a specific file
  per role, not a single blob.
- `internal/store.ObjectStore` (Phase 1 architecture §4.4's characterization, unchanged interface)
  is unaffected — it already stores arbitrary keyed blobs; only the keying scheme and the Postgres
  schema around it change.

**`.kicad_pro` round-trip scope — OPEN, newly surfaced by this design, not previously visible
because Phase 1 never touched a project file at all.** `.kicad_pro` is JSON, not an S-expression —
`internal/kicad` (Phase 1 architecture §5.2) has no reader for it. R-DAT-2's byte-exact guarantee is
written as if it obviously extends to every file in the project directory, but whether that's worth
building a preserving-JSON-writer for (Go's `encoding/json` normalizes key order and whitespace
exactly the way a naive S-expression writer would have, per Phase 1's own `node.go` history) versus
treating `.kicad_pro` as low-stakes metadata that can be safely regenerated is an open design
question, not a decided one. Resolve before R-DAT-2's scope is finalized for this phase.

## Δ3. `kicad-cli` Sandbox / Batch Tooling

New component, `internal/batch` (name provisional): the single boundary R-ADP-3 requires all
`kicad-cli` invocation to live behind.

**Invocation shape:**

1. Copy the project's current in-memory state (serialized) to an ephemeral scratch directory —
   never the canonical stored files (R-DAT-6).
2. Exec `kicad-cli` as a subprocess with a wall-clock timeout, memory/CPU limits, no network, a
   read-only base filesystem outside the scratch directory, and a non-root user (plan §7.3).
3. Parse the tool's output (format depends on OQ-4 in the plan document: does the JSON report carry
   UUIDs) and map results back to the in-memory AST's UUID index.
4. Delete the scratch directory unconditionally, success or failure.

**Sync vs. async — OPEN, pending the plan document's OQ-9.** Latency of a real containerized
`kicad-cli` invocation against the `large` board has not been measured. This architecture is
designed to support both without a later protocol change: the batch-tooling interface returns a
job handle; a caller that gets a fast-enough result can treat it as synchronous (poll immediately,
get it on the first poll), but the wire protocol (a new `BATCH_JOB_SUBMITTED` / `BATCH_JOB_RESULT`
control-frame pair, following Phase 1's existing envelope discipline of never sending a bare
frame) is job-shaped from day one. Building a synchronous-only path now and retrofitting async
later — the mirror image of Phase 1's own zone-triangulation lesson (`docs/plan/phase_01.md` §10.2,
T-12: a code path built without chunking, on the assumption a board large enough to need it
wouldn't arrive soon, needed retrofitting once it did) — is the failure mode this is deliberately
avoiding.

## Δ4. Ratsnest

Computed client-side from the existing net assignments already present in `BOARD_LOAD_META`
(architecture §6.2's `nets` map and each pad's `net_id`) — no schematic or netlist-generation
dependency exists yet in this phase, so ratsnest here is "connect same-net pads with a straight
line," recomputed on every footprint move from the same live geometry `hittest.ts`'s hit-test grid
already recomputes from (Phase 1 architecture §4.3). This is a rendering-only addition; no new wire
protocol is needed.

## Δ5. Accounts and Auth

Replaces `internal/auth`'s explicit Phase 1 dev-stub (single fixed user, shared API key) with real
signup/session management. Standard, well-understood web-app mechanics (password hashing, session
tokens, CSRF) — not re-derived here since none of it is KiCad-specific or otherwise novel to this
project. The one thing carried forward deliberately: `FromRequest`/`FromWSRequest`'s existing
interface shape (`internal/auth/auth.go`'s own doc comment already flags this) is what a real
implementation must preserve, so `internal/ws`'s auth-before-upgrade discipline (Phase 1 architecture
§7.3) needs no changes above the `internal/auth` boundary.

## Open Questions Introduced By This Document

Consolidated here for visibility; canonical tracking lives in `docs/plan/phase_02.md` §6.

| ID | Question | Blocks |
| --- | --- | --- |
| — | Where does KiCad itself insert a newly-created node in file order? (Δ1) | R-DAT-3 for every new object type |
| — | Does `.kicad_pro`'s round-trip guarantee need a preserving JSON writer, or is regeneration acceptable? (Δ2) | R-DAT-2's scope |
| OQ-3 (plan) | Zone filling: implement in-house or delegate to `kicad-cli`? | Zone drawing/refill |
| OQ-4 (plan) | Does `kicad-cli`'s DRC JSON carry UUIDs? | Δ3's result-mapping step |
| OQ-9 (plan) | Real sandbox invocation latency on the `large` board | Δ3's sync-vs-async default |

Both un-numbered items above should be assigned OQ IDs and added to `docs/plan/phase_02.md` §6
before implementation starts on Δ1/Δ2 respectively.
