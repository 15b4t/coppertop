# Phase 2 Architecture — Platform Foundations & PCB Core Editor

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 2 Architecture (the *how*) — a **delta** against
[`docs/architecture/phase_01.md`](phase_01.md). Read that document first; this one only describes
what's new or changed.

**Version:** v0.1.0 (draft)

**Status:** All five deltas (Δ1-Δ5) are **implemented** — Δ2 (storage model) and Δ5
(accounts/quotas/rate limiting) as of 2026-08-13; Δ1 (object lifecycle protocol), Δ3 (`kicad-cli`
sandbox), and Δ4 (ratsnest) as of 2026-08-14 — see each section's own status note for exactly what's
built and where. A real bug in Δ1 (footprint sub-element UUIDs non-deterministic on replay, breaking
revision-download reconstruction) was found and fixed 2026-09-01, also noted in that section. What's
still genuinely open is narrower than a "several sections marked OPEN" framing would suggest: CSRF
(Δ5), the multi-file `project_revisions` manifest (Δ2), and a handful of disclosed scope gaps within
Δ1 itself (R-LIB-3, layer stack config, curved graphics, zone canvas hit-test, zone-fill not yet
treating pads as obstacles) — flagged in-line in their own sections below, per this project's
standing "verify, don't guess" rule (`docs/history/plan/phase_01.md` §11), rather than repeated here.

---

## Δ1. Object Lifecycle Protocol

**Backend and frontend implemented, 2026-08-13/2026-08-14 (see this section's own frontend
addendum below for the browser side).** `CREATE_TRACE`,
`CREATE_VIA`, `CREATE_FOOTPRINT`, `DELETE_OBJECT`, and `EDIT_OBJECT` (segment width; via size/drill)
are built, tested, and wired end to end (`internal/kicad/create.go`+`delete.go`+`read.go`+
`mutate.go`'s `SetSingleValue`, `internal/session/structural.go`+`edit.go`+`create_footprint.go`,
`internal/ws/router.go`), including undo/redo across creation and field edits, and crash-recovery
replay reconstructing the exact server-assigned UUID (`TestT6RecoveryReplayRestoresCreateAndDelete`,
`TestT6RecoveryReplayRestoresFootprintTopLevelUUID`). `CREATE_FOOTPRINT` draws on the newly-built
hosted footprint library (`internal/footprintlib`, R-LIB-1/2/4, seeded from real KiCad standard
libraries — see that package's own doc comments for provenance) via `Library.Instantiate`; the
wiring step strips library-only fields (`version`/`generator`/`tedit`, confirmed absent from every
real placed footprint in the corpus) and assigns fresh identity both to the footprint's own
top-level node and to every sub-element inside it (pads, `fp_text`) — verified two placements of the
same footprint never share a sub-element identity, which the library itself deliberately leaves
unassigned (see `footprintlib.Instantiate`'s own doc comment). **First cut is F.Cu-placement only**
(`ErrUnsupportedLayer` refuses B.Cu) — back-side placement needs the same mirror transform Phase 1's
`FLIP_COMPONENT` already implements, deliberately not duplicated for a not-yet-existing object; a
follow-up can apply `kicad.Flip` to a freshly created front-side footprint instead. **Fixed
2026-09-01** (was an accepted, documented gap): a footprint's sub-element (pad/text) identities are
now derived from the footprint's own server-assigned UUID plus each sub-element's fixed walk
position (`kicad.NewDeterministicUUID`), not randomly regenerated per call — so replay, including
crash recovery, reproduces the exact same sub-element UUIDs the original live call produced. The
random-per-call version silently broke `reconstructRevision`'s byte-for-byte verification
(`cmd/server/handlers.go`) for any project containing a session-created footprint: downloading a
non-checkpoint revision replays the log, hashes the result, and got a mismatch on a board that was
never actually wrong. Found by re-examining this exact disclosed gap against `reconstructRevision`'s
real behavior, not by a user report — see `internal/kicad/create.go`'s `NewDeterministicUUID` and
`internal/session/create_footprint.go`'s `restyleSubElementIdentities`. **`CREATE_ZONE` added 2026-08-14**, on top of the in-house zone-fill algorithm
(`internal/zonefill`, OQ-3 resolved: implement in-house, verified against real corpus zones
including `medium.kicad_pcb`'s actual filled-zone geometry — see that package's own doc comment and
`fill_corpus_test.go`). `internal/session/create_zone.go` gathers same-layer obstacles from the
board, calls `zonefill.Fill`, and keyhole-stitches the resulting outer+holes regions into the single
ring real `(filled_polygon ...)` nodes use (KiCad's own on-disk format, confirmed against the
corpus). **Disclosed scope of this first cut**: the fill clears same-layer **vias and copper
segments only** — footprint **pads are not yet included as obstacles**. Correctly transforming a
pad's local coordinates through its footprint's board position, angle, and front/back mirroring
(architecture §5.5's `Flip` transform) needs dedicated verification against real rotated/mirrored
corpus footprints that this pass didn't have time to do safely; getting a transform sign wrong would
silently produce a *wrong* hole position, exactly the kind of guess this project's culture forbids.
The mitigation is real, not hand-waved: the DRC endpoint (`POST /api/projects/{id}/drc`, this same
document's Δ3) runs a real KiCad DRC pass and will flag any pad-clearance violation a freshly
created/filled zone introduces — run it after creating a zone near footprints. Manually verified
end to end: a zone created by this platform, serialized, loads cleanly in real `kicad/kicad:9.0` and
DRCs successfully (one benign warning, "Legacy zone fill strategy is not supported anymore... best
effort conversion," which the *real corpus zones this code's shape is modeled on* also trigger when
opened by the newer KiCad — not a defect introduced by this implementation). **`CREATE_GRAPHIC`/`CREATE_TEXT` added 2026-08-14`** — straight-segment board graphics
(`gr_line`, verified real shape) and board-level text (`gr_text`), following the same pattern as
CREATE_TRACE/CREATE_VIA. Board outline editing on Edge.Cuts uses `CREATE_GRAPHIC` directly (an
outline segment is just a `gr_line` on that layer) — no separate action was needed. Curved outline
segments (`gr_arc`) are a disclosed, not-yet-built gap (straight-segment-only outlines for now).
`CREATE_TEXT` required a genuinely new piece of machinery this project didn't have before: writing
arbitrary user-supplied string content into a quoted S-expression atom, which Phase 1 never needed
(only numbers were ever patched). `kicad.QuoteString`/`unquoteKiCadString` escape `\`, `"`, and a
real newline as the literal `\n` two-character sequence, verified against a real multi-line
`(gr_text "by\n@lucysrausch\n...")` node in `medium.kicad_pcb` — confirmed round-trip-safe through
the real lexer with a test that serializes, re-parses from scratch, and reads the text back exactly
(quotes, backslash, and a newline all in one string).

**`EDIT_OBJECT` extended 2026-08-14** to `gr_line` (width, nested under `stroke`), `gr_text`
(text/height/thickness — text is a new `*string` field on `EditObjectParams`, the first
non-numeric EDIT_OBJECT field), and `zone` (clearance). Required two new generic `internal/kicad`
primitives beyond the existing direct-child-only `SetSingleValue`: `SetNestedValue`/
`RestoreNestedValue` (descend a path of child-list heads, e.g. `["stroke","width"]` or
`["effects","font","size"]`, and set/restore a specific argument index — needed because a `(size H
H)` node has two identical arguments that both need updating for CREATE_TEXT's square-font-size
convention) and `SetTextValue`/`RestoreTextValue` (the text-content counterpart, using
`QuoteString`/exact-raw-text restore instead of number formatting). **A real, separately-found
completeness gap fixed alongside this**: `fullyIndexedTopLevelKinds` (the set `BuildFullIndex`
consults when loading an *uploaded* board) still only listed `footprint`/`segment`/`via` even
after `CREATE_ZONE`/`CREATE_GRAPHIC`/`CREATE_TEXT` landed — meaning a zone/graphic/text that
already existed in an uploaded file (not one created this session, which `Create*` indexes
directly) was untargetable by `DELETE_OBJECT`/`EDIT_OBJECT` at all. Fixed by adding
`zone`/`gr_line`/`gr_text` to that set, verified against `medium.kicad_pcb`'s own real pre-existing
zones/graphics/text (`TestBuildFullIndexIndexesPreExistingZonesAndGraphics`), not just
this-session-created fixtures.

One real
finding along the way: net classes (design rules editing, §4.2) turn out to live in `.kicad_pro`'s
JSON (`net_settings.classes`), **not** in `.kicad_pcb` at all (verified against real `.kicad_pro`
files, `internal/kicadpro/testdata/`) — net-class/design-rules editing needed the project-directory
model (a project having an associated `.kicad_pro`) that Phase 2's project management work (§4.1)
had deliberately deferred. **Resolved 2026-08-14**: rather than build the full multi-file
`project_revisions` model this section describes above (a materially larger, separate piece of
work), a narrower `.kicad_pro` association was built specifically to unblock this one feature —
see this document's own Δ2 addendum above for the storage model, and `docs/history/plan/phase_02.md` §4.2
for the endpoints.

**A real, independently-found protocol bug, fixed 2026-08-14**: `ws.EditObjectParams` (the wire
decode struct `internal/ws/router.go`'s `ActionEditObject` case unmarshals into) still only had
`Width`/`Size`/`Drill` — it was never extended when `session.EditObjectParams` gained
`Text`/`Height`/`Thickness`/`Clearance` for the `gr_line`/`gr_text`/`zone` EDIT_OBJECT extension
documented above. The result: every EDIT_OBJECT sent over a real WebSocket connection for those
three node kinds silently NACK'd `invalid_params` (`session.EditObject`'s own gr_text case requires
at least one of text/height/thickness to be non-nil), even though the feature was fully built and
passing tests one layer down — the gap was invisible to `internal/session`'s own tests because they
call `Session.EditObject` directly, never through the wire decode step. Found while building the
frontend's text/graphic inspector fields (below), which is what actually exercises this path for the
first time. Fixed by extending `ws.EditObjectParams` to match; a new end-to-end regression test
(`TestEditObjectTextFieldsEndToEnd`, `internal/ws/lifecycle_test.go`) exercises exactly the path a
browser client uses, not just the session-level API.

**Frontend, 2026-08-14: every CREATE_* type this protocol supports now has a browser tool.**
`ZonePanel` (click-to-place polygon vertices, close via click-near-first-vertex or Enter),
`FootprintPanel` (search/browse the hosted library, arm-then-click-to-place), `GraphicTextPanel`
(Edge.Cuts outline lines, board text placement), extending the existing `RoutingPanel` (trace/via)
and `InspectorPanel` (now also shows/edits a selected graphic's width or a selected text's
text/height/thickness). Two protocol-level facts drove real engine design decisions, not just UI:
- `CREATE_ZONE`/`CREATE_FOOTPRINT`'s real rendering depends on server-computed binary buffer data
  (a triangulated fill; pad/silk geometry sliced by index from the shared buffers) that their own
  ACK's scalar parameters can't provide — unlike CREATE_TRACE/CREATE_VIA/CREATE_GRAPHIC/CREATE_TEXT,
  whose bake inputs are exactly the scalars the ACK already carries. The engine (`engine.ts`'s
  `reconnectForFreshData`) handles this by reopening the WS connection after either ACK, which
  triggers exactly the same "objects created this session are already real AST nodes by the time of
  a fresh BOARD_LOAD" path `handleBoardLoadMeta` already relies on for a server-initiated RESYNC —
  not a new mechanism, just triggered client-side immediately instead of waiting for one.
- The server's `graphics` render buffer (§6.3) only ever populates from Edge.Cuts `gr_line`/`gr_arc`
  nodes (`internal/view/buffers.go`) — so the frontend's outline tool is deliberately scoped to
  Edge.Cuts only, not a free layer choice, because a `gr_line` drawn on any other layer would create
  successfully server-side but silently never render for anyone, including a reconnect of the same
  client. This is a real backend limitation surfaced by building the frontend tool against it, not a
  frontend-only design choice.

**Disclosed frontend gap**: an existing zone (created this session or already in the uploaded file)
has no canvas hit-test — `SelectedKind` deliberately excludes `"zone"` — so a zone can be created but
not yet selected/edited/deleted from the browser. `internal/session`'s own `EditObject`/`DeleteObject`
already support a zone by UUID; only the canvas-side hit-test/selection UI is missing.

**DRC panel, 2026-08-14**: `DrcPanel` (previously an explicitly non-functional placeholder, dating
to a Phase-1-scope note that predates this phase's real DRC endpoint) now calls
`POST /api/projects/{id}/drc` and lists every violation, with `engine.centerOn` panning the canvas to
an item's position when `on_canvas` is true. Not a full "select the object" experience (most
violation kinds, e.g. a board-edge clearance issue, name no single object to select) — "jump to
roughly where the problem is," consistent with what the endpoint's own `on_canvas` flag actually
promises.

One real finding that changed this section's own insertion-order proposal: real corpus data
(medium.kicad_pcb) shows segment/via nodes are **not** grouped into one contiguous run each — they're
interleaved throughout the file (by net/history, not by type). "Append to the end of that object
type's contiguous run" doesn't apply cleanly when no such single run exists, so the actual rule
implemented is simpler and still satisfies R-DAT-3: every new top-level node is appended as the last
child of the whole `kicad_pcb` list, full stop (`kicad.AppendChild`) — still this platform's own
single, consistent, self-diff-minimal rule, just not partitioned by type.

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

**Where does a new node go? — RESOLVED empirically, 2026-08-14, with a different and more useful
answer than the question assumed.** Verified against real KiCad 7.0.11 (`pcbnew`'s Python
scripting module, headless, no GUI needed — `import pcbnew; pcbnew.LoadBoard(...)`, add a
footprint or track, `pcbnew.SaveBoard(...)`), against `medium.kicad_pcb` (the one corpus tier this
KiCad version can actually open — see the version-mismatch finding below). Two independent tests
(duplicating a footprint; adding a bare copper track), each checked both in-memory
(`board.GetFootprints()`/`GetTracks()` order right after `Add()`) and in the serialized file:

- **The naive assumption — "appended to the end of that object type's run" — is wrong.** Both new
  items landed at **index 0**, first in the container, in both the in-memory order and the
  serialized file, not last. The exact internal mechanism (an ordered container keyed by something
  UUID-like, a plain prepend/`push_front`, or something else in KiCad's C++ `BOARD` class) wasn't
  traced further — it didn't need to be, because of the next finding.
- **This doesn't actually matter for R-DAT-3, and the question was framed on a false premise.**
  R-DAT-3 only requires that a diff between *our own* consecutive revisions touches only the
  intended nodes — it does not require matching KiCad's own internal insertion convention. As long
  as this platform picks **one simple, self-consistent rule** or its own (proposed: always append
  a newly-created node to the end of that object type's contiguous run in the file) and applies it
  consistently across every one of its own saves, R-DAT-3 holds regardless of what KiCad's own GUI
  would have done with the same edit. Trying to reverse-engineer and replicate KiCad's own
  (apparently non-obvious) internal ordering would have been real, unnecessary effort spent solving
  a problem that doesn't exist.
- **Bigger, validating finding: KiCad's own native save is not minimal-diff either.** Both test
  saves — even the bare-track one, which touched nothing else — produced a ~7,000-line diff against
  the original, dominated by KiCad reformatting an *unrelated, untouched* zone-fill polygon's
  coordinate line-wrapping (same exact lines reformatted in both independent tests, confirming it's
  an unconditional save-time behavior, not an artifact of the specific edit). This is strong,
  concrete evidence for why Phase 1 built its own lossless, `Leading`/`Trailing`-preserving
  serializer instead of ever delegating saves to `kicad-cli`/`pcbnew` — the reference implementation
  itself does not achieve byte-exact minimal diffs, so nothing about this platform's own approach
  was over-engineering.

## Δ2. Project-Directory Storage Model

**Implemented, 2026-08-13.** `internal/store.BlobStore` (content-addressed, ref-counted via a new
`blob_refs` table) plus event-sourced revisions (`revisions.uri` nullable — non-null only for the
current checkpoint; `session_commands` gained an explicit `doc_version` column, migration
`0003_content_addressed_storage.sql`, so replay-to-a-revision is a precise query instead of relying
on `seq` ordering). `internal/session.Reconstruct` replays from source to rebuild a superseded
revision on demand; `cmd/server`'s `handleSave`/`handleDownload` wire the checkpoint-supersession and
reconstruction-on-download paths, both covered by real end-to-end tests (`TestSecondSaveSupersedes...`
in `cmd/server/main_test.go`). The multi-file `project_revisions` manifest and `.kicad_sch`/local-lib
file roles described below are **not yet built** — deferred until Phase 3 actually introduces a
second file per project; `file_role` exists as a column (always `'pcb'` today) so that lands as a
data migration, not a schema redesign, when it's needed. `.kicad_pro` preservation (this section's own
OQ-11) is implemented separately, as `internal/kicadpro` — see `docs/history/plan/phase_02.md`'s OQ-11 entry.

**`.kicad_pro` association, implemented 2026-08-14 — narrower than the full multi-file model
above, built specifically to unblock net-class/design-rules editing (§4.2).** `projects` gained
`pro_uri`/`pro_bytes` (migration `0005_project_kicad_pro.sql`), mirroring `source_uri`/
`source_bytes`'s own shape: a single current-state, content-addressed blob reference, nullable
(`NULL` means "no `.kicad_pro` associated yet," not "empty file"). `cmd/server/netclasses.go`'s
`loadProjectPro`/`saveProjectPro` read/replace it, following `handleSave`'s own reserve-before-write,
release-after-success discipline. **Deliberately not revisioned**: there is no `file_role = 'pro'`
row in `revisions` yet, so a `.kicad_pro` has no history of its own and R-DAT-5's "zip of the project
directory at any revision" does not cover it — only the multi-file model's full `project_revisions`
manifest (still not built) would close that gap correctly, and building a narrower one-off wasn't
justified for this feature alone. A project uploaded as a bare `.kicad_pcb` (the common case today)
has no `.kicad_pro` — rather than fabricate a plausible default net-class ("Default", clearance
0.2mm, …), which real corpus checking found is genuinely per-project/per-tool-version state with no
safe stand-in value (18 distinct real "Default" class value-sets found across this machine's
installed KiCad demos/templates, `internal/kicadpro/testdata/SOURCES.md`), a lazily-materialized
project starts from **`/usr/share/kicad/template/kicad.kicad_pro`**, the literal file KiCad's own
"New Project" wizard seeds an empty project directory from (`net_settings.classes: []` — genuinely
no net class exists until one is added), embedded verbatim via `internal/kicadpro/blank.go`.

Phase 1 stores one file per project (`source.kicad_pcb`, `rev_{n}.kicad_pcb`), and — this is the
part worth being honest about rather than carrying forward quietly — it does so **inefficiently**
in a way that compounds with real usage. Two distinct problems, confirmed against this project's
own dev data (2026-08-14), not hypothetical:

1. **No deduplication.** `Session.Save` (`internal/session/save.go`) writes the full serialized
   file on every save, and `handleUpload` writes the full upload unconditionally. A dev-environment
   check of 88 stored "projects" found only **6 distinct file contents** — 46 copies of one file,
   29 of another, purely from repeated test uploads with no content-addressing to notice they were
   identical. This problem exists independent of revisioning and would exist even with perfect
   delta storage below.
2. **No delta storage.** Every explicit save writes a complete new copy of the whole file, even
   though T-2 guarantees a mutation touches only a few lines. A board saved 50 times currently means
   50 near-complete copies on disk, when the actual authored content between them might be a few
   kilobytes of real change.

Both are addressed here, since Phase 2's storage model is already being generalized for
multi-file project directories (`.kicad_pro`, `.kicad_pcb`, `.kicad_sch` (Phase 3+), `fp-lib-table`,
local library files) and this is the right point to fix both rather than carrying the current
model's inefficiency into a larger surface.

**Content-addressed storage (fixes problem 1).** `internal/store.ObjectStore` keys objects by
`sha256(content)` instead of `{project_id}/{filename}`, reference-counted (a `blob_refs` table:
`sha256 -> count`, incremented on write, decremented on delete/supersede, garbage-collected at zero).
Two projects — or two revisions of the same project — with identical bytes share one stored blob.
This is a storage-layer change only; nothing above `ObjectStore`'s interface needs to know a blob is
shared.

**Event-sourced revisions (fixes problem 2).** `session_commands` (Phase 1 architecture §5.6) is
already an append-only patch log capable of reconstructing any historical state by replay from the
source — the same mechanism `internal/session/replay.go` already uses for crash recovery. Rather
than adding a second, redundant persistence mechanism (a full-file snapshot) on top of a log that
can already reconstruct that state, a save should:

1. Reconstruct the full file **in memory** (source + `Replay` up to the target `doc_version`).
2. Verify it byte-for-byte against the in-memory AST — T-3's existing check, unchanged in spirit.
3. Persist a small **revision marker** (`project_id, revision, doc_version, file_role, sha256,
   created_at`) — not the reconstructed bytes.
4. On download, or when this phase's `kicad-cli` sandbox (Δ3) needs a working copy: reconstruct the
   same way, **re-verify against the recorded `sha256` before serving**, and only then hand out
   bytes.

**The tradeoff this creates, stated plainly rather than glossed over:** today, a download is a
static byte-stream with zero runtime risk, because verification happens once, at save time, forever
after. Under this model, every download/sandbox-copy does a replay-and-verify step instead — cheap
(these are simple field patches, and this phase's node insert/delete, Δ1, is still just a tree edit,
not expensive computation), but it moves risk from "verified once" to "verified on every serve." For
a project whose central premise is never risking the user's file, that is a real shift to make
deliberately, not a free win — flagged here explicitly so it's adopted on purpose.

**Bounding replay cost:** a periodic full-snapshot checkpoint (every N revisions, or always caching
the latest reconstructed file, itself stored content-addressed like everything else) keeps replay
cost bounded for a project with a long history — standard event-sourcing practice, not a new
mechanism.

**Replay purity (ISS-05, fixed 2026-09-03).** Everything above assumes that replaying a logged
command reproduces the *exact* state the original live call produced. That assumption is not free —
it has to be argued for each command, not just asserted — and one command already violated it
silently: `internal/session/replay.go`'s `ActionCreateZone` case called `Session.CreateZone`, which
re-runs the real `internal/zonefill.Fill` computation against whatever vias/segments exist in the
document at replay time, rather than replaying the exact geometry the original live call computed
and saved. This worked only incidentally, and only for as long as two things both held: (a)
`zonefill.Fill` is a pure function of its inputs for a FIXED version of the algorithm, and (b) every
replay reaches the same intermediate board states in the same order (true for `session_commands`'
strictly linear log). Neither holds across a real code change to `zonefill.Fill` itself — and this
project has already shipped exactly that kind of change twice without anything to catch it: commit
`867d065` (2026-09-01, thermal-relief fallback for small vias) and this session's own boundary-
clipping/tessellation/raster-noise-floor work (`757091f`/`d0c1f48`/`87a3d43`, 2026-09-03). Either one,
had this fix not existed at the time, would have made replaying an OLD `CREATE_ZONE` row through the
NEW code silently produce DIFFERENT `filled_polygon` geometry than what the user's board actually
contained on save — no error, no warning, nothing.

The general rule this fix establishes, for `CREATE_ZONE` and for any future command with the same
shape: **a command may be replayed as "re-run the same function" only if that function is provably a
pure, versioned function of (the row's own logged params, prior document state).** Anything whose
output can silently change across an ordinary code change — `zonefill.Fill` is the only current
example, but the same reasoning would apply to, say, a future auto-routing or DRC-derived command —
must do one of:

- **(a) Version-gate it**, the approach taken here: tag the algorithm with an exported version
  constant (`zonefill.FillAlgorithmVersion`), persist that tag alongside the row's logged params, and
  at replay time only recompute when the row's stored version still matches — otherwise reconstruct
  from stored output instead of trusting a recompute.
- **(b) Store its own computed result outright** and never recompute at replay time at all.

`CREATE_ZONE` now does effectively both: `internal/ws/router.go`'s `applyLocked` merges a
`"zone_fill"` field into the logged row — `internal/session.StoredZoneFill`, mirroring
`zonefill.FilledRegion`'s own outer-ring-plus-holes shape, plus the `zonefill.FillAlgorithmVersion`
that computed it (extending the same params-augmentation mechanism this file's `degraded` flag
already used, ISS-02 Fix 3, rather than adding a second one). `internal/session/replay.go`'s
`ActionCreateZone` case reads that back: version matches (or the row predates this fix and carries no
`"zone_fill"` at all) → recompute via `Session.CreateZoneWithFillResult` exactly as before, since a
version match is itself the proof that recomputing reproduces the same result; version differs →
`Session.createZoneWithGeometry` builds the zone node directly from the STORED geometry, never
calling `zonefill.Fill`. This makes `CREATE_ZONE`'s stored row bigger — a real, known tradeoff,
already anticipated by `tmp/reviews/storage_design_proposal.md` §3.2 (which argues a checkpoint-
promotion trigger for the "Bounding replay cost" caching above must count command log **bytes**, not
command **count**, specifically because of rows like this one) and §3.6 (which independently names
this exact `CREATE_ZONE` version-or-store-geometry fix as an example of "making replay
deterministic"). That document's own checkpoint-promotion/retention design is now implemented — see
"Retained checkpoints (ISS-03" below — built on top of this replay-purity fix exactly as §3.7
required ("land `command_id` first, or land both together").

**Why this matters beyond zone-fill display fidelity.** `UNDO`/`REDO` are correct-by-construction
only *conditionally*: `replay.go`'s `ActionUndo`/`ActionRedo` cases just pop whatever the freshly-
rebuilt in-memory undo stack holds at that exact point in replay — correct only as long as every
forward action replayed so far was itself deterministic. An incorrectly-replayed `CREATE_ZONE` (or
any future non-pure command that skipped this same version-gating discipline) feeding into a
subsequent replayed `UNDO` would resurrect the wrong prior state, not just render the wrong fill —
this is the concrete reason "replay purity" is a documented invariant here rather than an implicit
assumption left for the next person to rediscover the hard way.

**Retained checkpoints (ISS-03, implemented 2026-09-03).** `revisions` gained three columns
(migration `0012_retained_checkpoints.sql`): `retained` (bool — exempt from the demotion `handleSave`
otherwise performs unconditionally on the previous checkpoint), `command_id` (this checkpoint's own
`session_commands` high-water mark at save time), and `engine_versions` (jsonb — the versioned-engine
tags, currently just `{"zonefill": zonefill.FillAlgorithmVersion}`, that produced this checkpoint's
content). The migration backfills every existing project's current checkpoint as retained (costs
nothing — the blob already exists) with `command_id` derived from `session_commands`, giving every
pre-existing project an immediate prune floor (storage_design_proposal.md §8 step 3).

*Promotion* (`store.ShouldPromote`, called from `handleSave` before its `revisions.Insert`): a save
becomes a retained checkpoint when there is no retained checkpoint yet for this project (bootstrap —
the very first checkpoint of a project's life is always retained, guaranteeing pruning always has a
floor going forward), when accumulated `session_commands.params_json` bytes since the last retained
checkpoint reach `CHECKPOINT_PROMOTION_BYTES` (default 3 MiB), or when the current build's
`engine_versions` differ from the last retained checkpoint's (§3.6's correctness trigger — a version
boundary always gets a fresh checkpoint). A non-promoting save behaves exactly as before ISS-03:
the previous checkpoint (if not itself retained) is demoted and its storage released.

*Logarithmic thinning* (`store.RetainedCheckpointsToKeep`, a pure function, called from `handleSave`
only on a promoting save): keeps the new head and whichever existing checkpoint is nearest each
power-of-two distance back from head (1, 2, 4, ... 2^(depth-1) saves back, `CHECKPOINT_RETENTION_DEPTH`
default 10) — that alone is usually enough to guarantee *some* existing checkpoint survives as a
floor. "Pin the oldest retained checkpoint" (storage_design_proposal.md §3.3) is a **fallback**, not
an unconditional permanent pin: only if the power-of-two matching above kept none of the previously-
existing checkpoints at all (every slot's nearest match resolved to the brand-new head itself — which
only happens when every existing checkpoint is farther back than roughly 2^depth saves, a
pathological/rare case) does the single oldest one get force-kept, purely so pruning is never left
with zero floor at all (guardrail 1, §3.4). An earlier version of this function got this wrong —
pinning the *global* minimum unconditionally, which meant the prune floor could never advance past a
project's very first-ever checkpoint, silently defeating the whole point of pruning (`session_commands`
would still have grown unbounded for a long-lived project's entire life, just with a bound on replay
depth instead). Under the corrected rule, the effective floor genuinely advances over a project's
lifetime as newer checkpoints become better matches for the largest target slot than an aging one —
demonstrated concretely in `TestRetainedFloorAdvancesOverManyPromotions`
(`internal/store/retention_test.go`): simulating 5000 sequential promotions at depth 10, the minimum
retained revision number stays at the bootstrap checkpoint (`1`) through headN=500, then genuinely
advances — `385` by headN=1000, `1537` by headN=2000, `4609` by headN=5000. Everything un-retained by
either rule gets demoted (`revisions.Demote`) in the same ISS-08 transactional shape (`Demote` +
`Quota.ReleaseStorage` in one tx, `BlobStore.Release` after commit) already used for ordinary
supersession.

*Pruning's guardrail* (`handleSave`, after a promoting save's thinning): before calling
`CommandLog.PruneBelow`, the new prune floor's own blob is re-read and passed through a T-1-style
self-consistency check (parse → serialize → compare byte-for-byte against itself,
`verifyCheckpointSelfConsistent`). A floor that fails this is never trusted as a replay base — pruning
is skipped for that save (loudly logged) without failing the save request itself, which already
succeeded and must not be jeopardized by best-effort cleanup.

*The `reconstructRevision` base-switch* (`cmd/server/handlers.go`) is the correctness-critical
counterpart: it now finds the nearest checkpoint with a real stored blob at or before the target
`doc_version` (`revisions.NearestCheckpointAtOrBefore`) and replays only `CommandLog.FetchBetween`
that checkpoint and the target, instead of always re-parsing the original upload and replaying
`FetchUpTo` from `doc_version` 0. `session.Reconstruct` gained a `baseDocVersion` parameter for
this — a fresh `Session` always zero-values `DocVersion`, so replaying a delta against a non-zero-doc-
version checkpoint needs that seeded explicitly or the returned `doc_version` undercounts by exactly
the base's own value. A project with no retained checkpoint yet (pre-ISS-03 history, or one that has
literally never been saved) falls back to exactly the original from-source behavior. This is what
makes pruning *safe*, not merely an optimization: once rows are pruned, the old always-from-source
path would silently reconstruct the wrong content (or fail its own doc_version check) for any
revision at or after the pruned floor —
`TestReconstructionAfterPruningUsesNearestCheckpoint` reproduces this exact failure mode directly
against the old-style replay path to prove the fix is load-bearing, not cosmetic.

Deliberately **not implemented**: `storage_design_proposal.md` §6's "make retention depth a plan
attribute" — this codebase has no billing/plan/tier concept anywhere, and inventing one to support
only this feature would be scope this project's own CLAUDE.md "Scope guard" rules out.
`CHECKPOINT_RETENTION_DEPTH` is one global, env-configurable value for every account.

**Multi-file revisioning, otherwise unchanged from the original proposal:**

- The `revisions` table gains a `file_role` column (`pcb`, `pro`, `sch`, …) — a revision row now
  identifies one file's revision, not the whole project's.
- A new `project_revisions` manifest ties a project-level "save" event to the set of per-file
  revision rows (now markers, not blobs) it touched, so "download this project at revision N"
  resolves to a specific file per role.

**Per-account storage tracking (feeds Δ5's quota enforcement).** A `accounts.storage_bytes_used`
counter, updated transactionally alongside every `blob_refs` increment/decrement (never computed by
scanning storage on demand — that doesn't scale and defeats the point of tracking it at all).
Content-addressing means this counter reflects *unique* bytes actually attributable to the account,
not naive sum-of-uploads — an account that saves the same board 50 times with 3 real edits among
them is charged for the 3 edits' worth of unique content, not 50 full copies.

**`.kicad_pro` round-trip scope — OPEN, newly surfaced by this design, not previously visible
because Phase 1 never touched a project file at all.** `.kicad_pro` is JSON, not an S-expression —
`internal/kicad` (Phase 1 architecture §5.2) has no reader for it. R-DAT-2's byte-exact guarantee is
written as if it obviously extends to every file in the project directory, but whether that's worth
building a preserving-JSON-writer for (Go's `encoding/json` normalizes key order and whitespace
exactly the way a naive S-expression writer would have, per Phase 1's own `node.go` history) versus
treating `.kicad_pro` as low-stakes metadata that can be safely regenerated is an open design
question, not a decided one. Resolve before R-DAT-2's scope is finalized for this phase.

## Δ3. `kicad-cli` Sandbox / Batch Tooling

**Partially implemented, 2026-08-13; OQ-15/OQ-4/OQ-14 resolved 2026-08-14.** `internal/batch`
(name is no longer provisional) implements the worker-pool/scratch-directory/timeout-with-
process-group-kill design below and the version-capability model (`batch.KiCadBuild`), wired to one
real, end-to-end-tested REST endpoint (`GET /api/projects/{id}/export/svg`, `cmd/server/export.go`).
Verified against the real installed KiCad 7.0.11: `pcb_export_svg`/`pcb_export_gerbers`/
`pcb_export_drill` all work end to end against `medium.kicad_pcb` (the corpus tier 7.0.11 can open).

**Environment correction, 2026-08-14: Docker *is* available in this dev sandbox after all**,
contradicting an earlier session's note (and this document's prior text) that neither root nor
Docker was available — checked directly (`docker run --rm hello-world` succeeds; the dev user is in
the `docker` group, no `sudo` needed). This matters materially: it means real container-level
process isolation is available now, not just a future "a real deployment should add this" caveat,
and — the load-bearing consequence — **a second, newer KiCad build can be run via a container
image without installing anything at the OS package level (which has no newer-than-7.0.11 candidate
in this distro's repos — checked via `apt-cache policy kicad`/`apt-cache madison kicad`, only
`7.0.11+dfsg-1build4` is available that way).** `docker pull kicad/kicad:9.0` (the official KiCad
Docker image) works and resolves OQ-15 directly — see below.

**OQ-15 resolved, 2026-08-14, via `kicad/kicad:9.0` (Docker Hub, official image), verified directly,
not assumed:**
- `docker run --rm kicad/kicad:9.0 kicad-cli --version` → `9.0.9`.
- `kicad-cli pcb --help` on this image lists a real `drc` subcommand (`Runs the Design Rules Check
  (DRC) on the PCB and creates a report`); `kicad-cli sch --help` lists a real `erc` subcommand.
  7.0.11 has neither, at all — this second, newer build genuinely fixes the missing-feature problem,
  not just a version-skew nuance.
- **It opens all three corpus tiers**, resolving the compounding version-split finding from the
  section below: `kicad/kicad:9.0` ran `pcb drc --format json` successfully against `medium.kicad_pcb`
  (KiCad-7-era, `(version 20221018)`), `small.kicad_pcb`, and `large.kicad_pcb` (both KiCad-9-era,
  `(version 20241229)`) — real backward compatibility, not guessed.
- **OQ-4 resolved as part of the same check: yes, the DRC JSON report carries a real per-item
  `uuid`**, alongside a human-readable `description` and a `pos` (x/y). Verified on a real violation
  from `medium.kicad_pcb`'s actual DRC run (1,760 real violations found): each `items[]` entry in a
  violation has its own `uuid`, matching this platform's own UUID-is-identity convention exactly —
  mapping a violation to an on-canvas marker is a direct UUID lookup against the existing `Index`,
  no secondary matching scheme needed.
- **OQ-14 resolved as part of the same check, and the answer is the opposite of the risk the
  question anticipated: `kicad-cli pcb drc` exits `0` regardless of whether violations were found**
  (verified: exit `0` on a clean-looking run description, and exit `0` again on the 1,760-violation
  `medium.kicad_pcb` run and the 2,087-violation `large.kicad_pcb` run — same exit code both times).
  A real failure (nonexistent input file) exits `3` with `Failed to load board` on stderr and no
  JSON output at all. **Consequence for implementation: exit code can only ever signal
  crashed-vs-ran; the JSON body's own `violations`/`unconnected_items` arrays are the only source of
  truth for whether the board is clean — never treat exit `0` as "no violations," and never treat a
  report with violations as though it should have been non-zero.**

**Real measured DRC latency, 2026-08-14 (bears on OQ-9), via `docker run kicad/kicad:9.0 kicad-cli
pcb drc`, warm image, this sandbox's own hardware**: `medium.kicad_pcb` (224 footprints, 89 zones)
→ **~1.4s**, comfortably inside §7.1's "Batch DRC on medium board, dispatch to markers ≤10s" gate,
which is scoped to the medium board specifically (not large) — this justifies a **synchronous**
REST endpoint for DRC now, no job-queue/polling protocol needed yet. `large.kicad_pcb` (1,508
footprints, 12 copper layers) → **~42s**, real and measured, well past what any synchronous request
should ever block on — a genuine future data point for Δ3's still-open "sync vs. async" question
(the wire protocol should still stay job-shaped when that's built, per this section's existing
sync-vs-async paragraph, precisely so switching a *large*-board DRC to async later doesn't need a
protocol change) but not a blocker for shipping DRC against realistic (small/medium) boards today.

**Revised sandbox design given the above**: the existing bare-process worker pool (7.0.11,
process-level isolation only) is kept as-is for the export operations it's already verified against
— no need to disturb something already tested and working. A second, Docker-backed `KiCadBuild`
(image `kicad/kicad:9.0`, run via `docker run --rm -v <scratch>:/work -w /work kicad/kicad:9.0
kicad-cli ...`, R-DAT-6's ephemeral-copy discipline unchanged — the container only ever sees the
scratch directory, never a canonical file) is registered specifically for DRC/ERC, and is also the
natural choice for any future operation that needs to open a KiCad-9-format file. This is exactly
the version-capability model architecture already anticipated (`batch.KiCadBuild`) — a second build
is a new registered capability, not an interface change. Container isolation for this build is real
(Docker's own namespace/cgroup isolation), a genuine improvement over the bare-process build's
`ulimit -v`-only isolation, still with no network, a read-only image filesystem outside the mounted
scratch directory, and a non-root container user.

New component, `internal/batch`: the single boundary R-ADP-3 requires all
`kicad-cli` invocation to live behind.

**Critical finding, verified 2026-08-14, that changes this section's risk profile materially:
KiCad 7.0.11's `kicad-cli` has no `drc` or `erc` subcommand at all.** Checked directly (`kicad-cli
pcb --help` / `kicad-cli sch --help` against a real installed 7.0.11): the only subcommands are
`pcb export {drill,dxf,gerber,gerbers,pdf,pos,step,svg}` and
`sch export {dxf,hpgl,netlist,pdf,ps,python-bom,svg}`. DRC/ERC-via-CLI does not exist on this
version at all — this is not a subtle output-format difference of the kind RK-5/OQ-4/OQ-14 were
written to anticipate, it is a **missing feature**, discovered only by running the real tool, exactly
the outcome this project's "verify, don't guess" discipline exists to catch before it becomes a
mid-implementation surprise. Consequences:

- **R-PCB-8 / R-ADP-3 / S2-3 (batch DRC via `kicad-cli`) cannot be built against a 7.0.11 sandbox at
  all.** The sandbox needs a newer KiCad version specifically for DRC/ERC/analysis operations.
- **This does not conflict with R-DAT-7's version-skew refusal, once the distinction is made
  explicit**: R-DAT-7 is about *write* operations that could silently upgrade a file in place —
  it says nothing about which build of `kicad-cli` may run a *read-only* analysis (DRC, ERC) against
  an ephemeral copy (R-DAT-6 already guarantees the canonical file is never touched). KiCad's own
  parsers are broadly backward-compatible (newer KiCad opens older files routinely; the reverse is
  what R-DAT-7 refuses), so **the batch-tooling sandbox can reasonably run the newest available
  KiCad for DRC/ERC/export, decoupled from whatever version considerations govern file *parsing* in
  `internal/kicad`** — those are different concerns that happened to get conflated under "pin one
  KiCad version" in the original framing of this section.
- **A second, compounding version finding**: this project's own corpus has a version split that a
  single pinned 7.0.11 sandbox couldn't even parse, regardless of DRC: `small.kicad_pcb` and
  `large.kicad_pcb` are both KiCad **9.0** format (`(version 20241229)`,
  `(generator_version "9.0")`); only `medium.kicad_pcb` is KiCad 7-era (`(version 20221018)`, no
  `generator_version` field at all). A 7.0.11 `pcbnew`/`kicad-cli` **refuses to open** `small` or
  `large` outright ("created with a more recent version... upgrade KiCad to a version dated
  12/29/24 or later") — confirmed directly, not inferred. Two of this project's own three corpus
  tiers would be unusable against a 7.0.11-only sandbox.
- **What does work, confirmed against the real corpus tier it can open (`medium.kicad_pcb`)**:
  `pcb export {gerbers,drill,pos,step,...}` and, notably, `sch export netlist` and
  `sch export python-bom` — directly relevant to Phase 3's R-SCH-6 (netlist generation, and a real
  candidate answer to OQ-13's delegate-vs-implement question) and Phase 5's R-MFG-1/R-MFG-3 (Gerber
  export, BOM). These are genuinely good news, found as a side effect of checking the bad news.

**Revised plan: the sandbox should run the newest KiCad version reasonably available** (verify
what that actually is when this is built — not assumed here either) for all analysis/export
operations, independent of `internal/kicad`'s own parser-version allowlist (Phase 1 architecture
§7.2), which governs a completely different concern (what this platform's *own* writer will risk
upgrading in place). This is now the load-bearing open item for this section — see OQ-15.

**`kicad-cli` has no daemon mode — clarifying what "the sandbox" actually is.** `kicad-cli` itself
is a one-shot process: argv in, files/stdout/exit-code out, then it exits. There is no persistent
`kicad-cli` process to keep "running in the background," and no API it exposes beyond that — what
this section actually designs is (a) whether the *worker* that execs it is long-lived or spun up
fresh per request, and (b) the process-level IPC contract (pipes, exit codes, the filesystem) our
Go code uses to talk to it, since that IPC surface has real correctness traps beyond "parse the
output."

**Worker pool, not spin-up-per-request.** A fixed-size pool of N long-lived sandboxed workers
(containers or equivalent OS-level isolation), each accepting jobs and `exec`'ing `kicad-cli` fresh
*inside itself* per job, scratch directory wiped between jobs. This avoids container/image cold-start
latency on every single request — a real cost, and one this document previously left conflated with
`kicad-cli`'s own runtime cost under the vague word "ephemeral." The pool size is itself the
concurrency limit (see below) and should be tuned against Phase 2's own latency spike (plan §8), not
guessed.

**Invocation shape, per job, inside a worker:**

1. Copy the project's current in-memory state (serialized) to the worker's scratch directory —
   never the canonical stored files (R-DAT-6).
2. Exec `kicad-cli` as a subprocess via `exec.CommandContext` with a wall-clock timeout, memory/CPU
   limits, no network, a read-only base filesystem outside the scratch directory, and a non-root
   user (plan §7.3).
3. Parse the tool's output (format depends on OQ-4 in the plan document: does the JSON report carry
   UUIDs) and map results back to the in-memory AST's UUID index.
4. Wipe the scratch directory unconditionally, success or failure, before the worker accepts its
   next job.

**Process-IPC correctness requirements — new, not covered by the invocation shape above:**

- **Exit code semantics must be verified against a real invocation, not assumed.** Many CLI tools
  return a non-zero exit code for "ran fine, found problems" (e.g. DRC violations), distinct from
  "crashed." Treating any non-zero exit as a hard error would silently discard a valid violations
  report — the same "verify against real invocation" discipline as OQ-4, and arguably a prerequisite
  to it: confirm what a *violating* board's exit code even is before trusting the JSON on top of it.
- **stdout/stderr must be drained concurrently, not sequentially**, to avoid the classic
  `os/exec` pipe-buffer deadlock on a large DRC report. `exec.Cmd.Output()`/`CombinedOutput()`
  handle this correctly; a hand-rolled `StdoutPipe()` reader easily does not.
- **Timeout must kill the whole process group**, not just the direct child, in case `kicad-cli` ever
  spawns its own subprocesses — `exec.CommandContext`'s default signal only reaches the immediate
  child.
- **The `kicad-cli` binary version is pinned in the worker image**, deliberately and explicitly
  upgraded (with the version matrix re-tested, R-DAT-7/RK-5), not auto-updated — its CLI flags and
  output shape are exactly as capable of drifting across versions as the file format itself.
- **No progress streaming is available from `kicad-cli` itself** — the whole result arrives at once
  on process exit, there is no incremental "N% done" signal to relay. Any progress UI can only ever
  show "queued / running / done," not a real percentage.

**Concurrency and abuse control.** The worker pool's fixed size is the first backpressure
mechanism — it bounds total concurrent `kicad-cli` processes regardless of how many accounts are
asking. On top of that, an explicit **per-account rate limit** on batch operations (tighter than
Phase 1's existing 20/sec WS mutation limit, architecture §7.3, since a `kicad-cli` invocation is
orders of magnitude more expensive than an AST patch) prevents one account from monopolizing the
whole pool — see Δ5, which covers this alongside the account/quota system it's a part of.

**Sync vs. async — OPEN, pending the plan document's OQ-9.** Latency of a real containerized
`kicad-cli` invocation against the `large` board has not been measured. This architecture is
designed to support both without a later protocol change: the batch-tooling interface returns a
job handle; a caller that gets a fast-enough result can treat it as synchronous (poll immediately,
get it on the first poll), but the wire protocol (a new `BATCH_JOB_SUBMITTED` / `BATCH_JOB_RESULT`
control-frame pair, following Phase 1's existing envelope discipline of never sending a bare
frame) is job-shaped from day one. Building a synchronous-only path now and retrofitting async
later — the mirror image of Phase 1's own zone-triangulation lesson (`docs/history/plan/phase_01.md` §10.2,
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

## Δ5. Accounts, Storage Quotas, and Rate Limiting

**Implemented, 2026-08-13.** `internal/auth.Service` (bcrypt password hashing, hashed session/
verification/reset tokens, `internal/mail.DevSender` as the accepted dev-transport stub), CSRF is
not yet added (tracked below, still open), `internal/store.QuotaStore` (atomic conditional-UPDATE
reservations for storage bytes and project count — S2-7 verified against real over-quota/over-limit
HTTP requests in `cmd/server/main_test.go` and `projects_test.go`, not just code review), and
`internal/ratelimit.Limiter` (per-account fixed-window limiter, wired to upload/save; the
batch-tooling tier is defined in `cmd/server/limits.go` but has no endpoint to guard yet, pending
Δ3). Tenant isolation (R-ACC-4, S2-6) is enforced in every REST handler and the WS upgrade path via
`auth.Service.Owns`, verified with a real cross-account access attempt
(`TestCrossAccountAccessDenied`). **Not yet built**: CSRF protection and secure session-cookie
delivery (session tokens are bearer-only today, matching Phase 1's `Authorization: Bearer` /
query-param convention — no cookie-based flow exists yet to make CSRF a live concern, but it should
be revisited before this ships a browser UI that stores the token in a cookie).

Replaces `internal/auth`'s explicit Phase 1 dev-stub (single fixed user, shared API key) with real
signup/session management. Standard, well-understood web-app mechanics (password hashing, session
tokens, CSRF) — not re-derived here since none of it is KiCad-specific or otherwise novel to this
project. The one thing carried forward deliberately: `FromRequest`/`FromWSRequest`'s existing
interface shape (`internal/auth/auth.go`'s own doc comment already flags this) is what a real
implementation must preserve, so `internal/ws`'s auth-before-upgrade discipline (Phase 1 architecture
§7.3) needs no changes above the `internal/auth` boundary.

**This section is deliberately not an afterthought bolted on after storage/editing work, and should
be built first within this phase, not last.** Δ2's storage-efficiency work (dedup, event-sourced
revisions) reduces *how fast* storage grows per unit of real usage; it does not bound *how much*
usage a single account or the platform as a whole can generate. Without real accounts, every upload
is anonymous and unattributable — there is no account to charge storage to, no identity to rate-limit
against, and no lever to pull if one user (or one script) decides to upload the `large` board a
thousand times, which is exactly what this dev environment's own 88-project, 6-distinct-file state
already demonstrates informally. Auth is the prerequisite that makes every other control in this
section possible, which is why it comes first.

**Storage quotas.** Enforced against Δ2's per-account `storage_bytes_used` counter, checked
**before** accepting bytes, not after: `handleUpload` and the save path both reject (with a specific,
distinguishable error — not a generic 500) if the account is at or over quota, *before* writing
anything to the object store or incrementing any counter. R-ACC-5 already requires quota usage be
"surfaced before it is hit" — concretely, that means the UI reads the same counter proactively (a
simple authenticated `GET`, not a storage-layer scan) rather than only discovering the limit on a
failed upload.

**Project-count limits.** Same shape, simpler: a per-account `project_count` column, checked before
`handleUpload` creates a new project row.

**Rate limiting, two tiers, not one.** Phase 1 already has a per-*connection* WS mutation rate limit
(20/sec, architecture §7.3) — that stays, unchanged, for AST patches. This phase adds a
per-*account* rate limit (a token bucket keyed by account ID, since one account can hold several
connections/tabs) on the HTTP surface: uploads, saves, and — tightest of all, given real cost —
batch-tooling requests (Δ3), where the limit should be set well below the worker pool's total
capacity so no single account can starve every other account's DRC/export requests. Standard
web-hardening rate limiting (login attempts, signup) is separate again and follows ordinary
practice, not covered further here since none of it is specific to this project.

**Sequencing note for implementation, not just architecture:** given the account/quota/rate-limit
system is what makes every other Phase 2 deliverable safe to expose to real, non-dev-stub traffic,
build and land it first within this phase's actual implementation order — before, or at minimum
alongside, the object lifecycle protocol (Δ1) — rather than treating it as Platform Foundations'
last item to get to.

## Open Questions Introduced By This Document

Consolidated here for visibility; canonical tracking lives in `docs/history/plan/phase_02.md` §6.

| ID | Question | Status |
| --- | --- | --- |
| — | Where does KiCad itself insert a newly-created node in file order? (Δ1) | **Resolved 2026-08-14** — empirically, and the answer turned out not to matter for R-DAT-3 the way originally framed. See Δ1. |
| — | Does `.kicad_pro`'s round-trip guarantee need a preserving JSON writer, or is regeneration acceptable? (Δ2) | **Resolved 2026-08-14**: byte-exact preservation required (product decision). A preserving JSON writer needs to be built, mirroring `node.go`'s `Leading`/`Trailing` approach for JSON. |
| OQ-3 (plan) | Zone filling: implement in-house or delegate to `kicad-cli`? | **Resolved 2026-08-14**: implement in-house. |
| OQ-4 (plan) | Does `kicad-cli`'s DRC JSON carry UUIDs? | **Cannot be checked at all on the pinned 7.0.11 build — it has no `drc` subcommand.** Superseded in practice by OQ-15. |
| OQ-9 (plan) | Real sandbox invocation latency on the `large` board | Open. Also now blocked on OQ-15 (which KiCad version the sandbox actually runs), since `large.kicad_pcb` can't even be opened by 7.0.11. |
| OQ-14 (plan) | Does `kicad-cli` distinguish "ran fine, found violations" from "crashed" via exit code? | Same status as OQ-4 — no `drc` subcommand to check it against on 7.0.11. |
| OQ-15 *(new — see Δ3)* | Which KiCad version does the batch-tooling sandbox actually run for DRC/ERC/export, given 7.0.11 lacks `drc`/`erc` entirely and can't open 2 of 3 corpus tiers? | **Open, now the load-bearing question for this whole section** — resolve by installing/checking a newer KiCad (8.x+) before Δ3 is implemented; OQ-4/OQ-14 get answered as a direct byproduct once that's available. |
