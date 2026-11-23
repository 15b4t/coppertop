# Phase 1 Architecture — Ingestion & Placement Editing MVP

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 1 Architecture (the *how*) — split from the original combined spec

**Version:** v0.3.0

**Status:** Implemented. This document now describes the system as built, not a proposal.

**Split note (v0.3.0):** This document was originally `docs/architecture_phase_01.md`, which mixed
architecture (how the system is built) with plan (what it must achieve and why). It has been split
in two:

* **This file** — mechanism only: data structures, protocols, algorithms, component boundaries.
* [`docs/history/plan/phase_01.md`](../plan/phase_01.md) — goals, scope, requirements, non-goals, the
  verification plan and test matrix, performance gates, and open questions.

**Section numbers are preserved from the original combined document** (§2 through §8) specifically
so that every existing code comment citing e.g. `docs/architecture_phase_01.md §5.2` remains valid
with only the path changed, not the section number. §1, §9, §10, §11 and the roadmap appendix moved
to the plan document under the same numbers; §4.6 (Performance Acceptance Gates) moved there too,
folded into §10 as §10.3, since gate *numbers* are a plan/verification concern even though the
mechanisms that must satisfy them live here. §6.4 (Round-Trip Guarantee) was removed as pure
duplication of the plan document's §10.2 test matrix — nothing in the codebase cited it directly by
section number, so nothing breaks.

For the overall multi-phase roadmap, start at [`docs/history/ROADMAP.md`](../ROADMAP.md).

---

## 2. Technical Stack

| Layer | Technology | Purpose |
| --- | --- | --- |
| **Frontend UI** | React 18, Tailwind CSS | Application shell, sidebars, dialogs, layer visibility controls |
| **Canvas Engine** | PixiJS (v8+), TypeScript | Imperative WebGL 2D hardware-accelerated rendering engine |
| **Geometry Helpers** | `earcut` (npm) | Pure JS triangulation of copper zone polygons with holes — **runs client-side at hydrate** (§4.5) |
| **Backend API / WS** | Go (1.22+) | S-expression parser, AST state manager, WebSocket hub |
| **Transport** | WebSockets (`gorilla/websocket`) | Bidirectional; JSON control frames + binary geometry frames (§6.1) |
| **Database** | PostgreSQL | User accounts, project metadata, file URIs, revision log, command log |
| **File Storage** | Local Disk / AWS S3 | Immutable storage for `.kicad_pcb` source files and saved revisions |

---

## 3. System Topology

```text
┌──────────────────────────────────────────────────────────────┐
│                           BROWSER                            │
│                                                              │
│  ┌────────────────────────┐   ┌──────────────────────────┐   │
│  │     React UI Shell     │◄──┤   PCBViewerEngine (TS)   │   │
│  │ (Panels, Layer Toggles)│   │  (PixiJS Canvas / WebGL) │   │
│  └───────────┬────────────┘   └──────────▲───────────────┘   │
│              │ (Imperative API)          │ (60fps loop)      │
│              └───── EngineEventBus ──────┘  (§4.1)           │
└─────────────────────────────┬────────────────────────────────┘
                              │
        WebSocket: JSON control + binary geometry frames
                              │
┌─────────────────────────────▼────────────────────────────────┐
│                          GO BACKEND                          │
│                                                              │
│  ┌────────────────────────────────────────────────────────┐  │
│  │   WebSocket Session Hub (1 write-pump goroutine/conn)   │  │
│  └──────────────────────────┬─────────────────────────────┘  │
│                             │                                │
│  ┌──────────────────────────▼─────────────────────────────┐  │
│  │  Session State: AST + uuid→node index + doc_version     │  │
│  │  + undo/redo stacks + write lease                       │  │
│  └──────────────────────────┬─────────────────────────────┘  │
│                             │                                │
│  ┌──────────────────────────▼─────────────────────────────┐  │
│  │  S-Expression Lexer / Lossless Tree Parser (§5.2)       │  │
│  └──────────────────────────┬─────────────────────────────┘  │
└─────────────────────────────┼────────────────────────────────┘
                              │
┌─────────────────────────────▼────────────────────────────────┐
│                      PERSISTENCE LAYER                       │
│                                                              │
│  PostgreSQL                      Object Storage              │
│   ├─ projects                     ├─ source.kicad_pcb (RO)   │
│   ├─ revisions                    └─ rev_{n}.kicad_pcb       │
│   └─ session_commands (log)                                  │
└──────────────────────────────────────────────────────────────┘
```

---

## 4. Frontend Architecture

### 4.1 React / PixiJS Lifecycle Isolation

React owns the DOM shell. The engine owns the canvas. They communicate through an event bus, never
through render-loop-coupled props.

Two failure modes an earlier draft's code snippet contained, now fixed: (a) mutating a ref does not
trigger a re-render, so passing `engineRef.current` as a prop delivered `null` forever and every
sidebar control was dead; (b) cleanup did not null the ref, so React 18 StrictMode's
mount→unmount→mount cycle left the app holding a destroyed engine.

```tsx
export const PCBEditor: React.FC<{ projectId: string }> = ({ projectId }) => {
  const canvasRef = useRef<HTMLCanvasElement>(null);
  // State, not ref: the shell must re-render once the engine exists.
  const [engine, setEngine] = useState<PCBViewerEngine | null>(null);

  useEffect(() => {
    if (!canvasRef.current) return;
    const e = new PCBViewerEngine(canvasRef.current);
    e.connect(`/ws/projects/${projectId}`);
    setEngine(e);

    return () => {
      e.destroy();      // idempotent: safe under StrictMode double-invoke
      setEngine(null);  // never hand out a destroyed engine
    };
  }, [projectId]);

  return (
    <div className="flex h-screen w-screen">
      {/* Sidebar subscribes to engine events; it never reads per-frame state. */}
      <Sidebar engine={engine} />
      <main className="flex-1 relative">
        <canvas ref={canvasRef} className="w-full h-full" />
        {engine && <StatusBar engine={engine} />}
      </main>
    </div>
  );
};
```

**Boundary rules:**

* React may call imperative engine methods (`setLayerVisible`, `zoomToFit`, `commitSelection`).
* The engine emits coarse, throttled events (`selectionChanged`, `docVersionChanged`, `connectionStateChanged`) at ≤10Hz. Per-frame values (cursor position, drag delta) are rendered on-canvas, never lifted into React state.
* No React component re-renders as a consequence of a frame tick. This is a review checklist item on every canvas PR.

### 4.2 Rendering Strategy — Static Bake + Drag Lift

**Steady state (bake):**

* One `PixiJS.Graphics` per layer (`F.Cu`, `B.Cu`, `F.SilkS`, `Edge.Cuts`, …) containing **all** traces, vias, pads and silk geometry for that layer, in **world coordinates**, pre-transformed at hydrate.
* Zones are separate `PixiJS.Mesh` objects per layer (§4.5).
* No per-footprint display object exists in steady state.

**Drag (lift):**

1. On `pointerdown` over a footprint, the engine **lifts** it: its geometry is removed from the baked layer buffers (indices are known from the hydrate-time index map) and re-emitted into a temporary `HotContainer` in local coordinates.
2. `pointermove` updates only `hot.position` / `hot.rotation`. No geometry is recomputed.
3. On `pointerup`, the engine snaps (§4.4), sends the mutation (§6.5), and on `ACK` **re-bakes** the footprint into its layer buffers and clears the `HotContainer`.

Only the selected footprint is ever a container. Multi-select drag lifts all selected footprints into one `HotContainer`.

**Back-side rendering:** a footprint on `B.Cu` renders with `scale.x = -1`. This inverts rotation sense (KiCad angles are CCW) and mirrors text; the engine applies the mirror at the container level and negates the applied angle. On a two-sided board, omitting this renders half the components wrong — it is a Phase 1 acceptance item, not a polish item.

### 4.3 Hit Testing

PixiJS interaction is disabled on all children (`eventMode = 'none'`). The engine performs its own hit testing:

* At hydrate, build a uniform spatial grid (bucket size ≈ 5mm, tuned against the benchmark corpus) over footprint bounding boxes. Bounding box = courtyard if present, else pad + silk extents, **recomputed from live geometry on every rebake**, not cached from `BOARD_LOAD` time — a footprint's hit box must track wherever it actually is after a move.
* `pointerdown` → grid bucket lookup → candidate list → precise test against pad rects only.
* Ties (overlapping bboxes) resolve to the smallest-area candidate, then to the top-most layer.
* Target: hit test ≤ 1ms at p99 on the large benchmark board.

### 4.4 Grid Snap

* Snap is applied **client-side**, before the mutation is sent; the server stores exactly what it receives.
* Default grid 0.1mm; selectable 0.01 / 0.05 / 0.1 / 0.5 / 1.0mm. Rotation snaps to 90° by default, 45° / 15° / 1° selectable.
* Snap reference is the footprint origin, matching KiCad behavior.
* Snapping is computed in float64 (§6.5) and may be disabled per-drag with a modifier key.

### 4.5 Zone Triangulation

* The server sends zone **fill** geometry (KiCad's `filled_polygon`), not zone outlines — thermal reliefs and clearances are already resolved in the fill, so the client never computes clearance.
* Polygons arrive as a flat vertex buffer plus a `hole_indices` array in exactly the form `earcut` requires (`earcut(vertices, holeIndices, 2)`) — concatenated rings with hole ring start-indices.
* Triangulation runs once at hydrate on the client, chunked across frames (target ≤4ms per chunk) so the first paint is not blocked, rendering as `PixiJS.Mesh` (one draw call per layer) rather than per-triangle `Graphics` draws. **Implementation note (added post-hydrate, 2026-08-12):** the chunked scheduler (`zones.ts`'s `runChunked`) existed and was tested well before it was actually wired into the render path (`engine.ts`'s `rebake()`) — it had no board large enough to expose the gap until the `large` benchmark tier was sourced. `bakeZoneFillsChunked` is fire-and-forget from `rebake()`: it does not block the synchronous portion of the bake (traces/vias/pads/silk/outline), so first paint of the board's structure can complete before zone fills finish streaming in.
* Zone fills render with a flat tint per net.

---

## 5. Backend Architecture

### 5.1 Session State

```go
type Session struct {
    ID         string
    ProjectID  string
    AST        *sexpr.Node            // lossless syntax tree (§5.2)
    Index      map[string]*sexpr.Node // footprint UUID -> footprint node (§5.3)
    DocVersion uint64                 // monotonic; increments per applied mutation
    Undo       []Command              // applied commands with inverses
    Redo       []Command
    Lease      *WriteLease            // §5.4
    mu         sync.RWMutex
}
```

### 5.2 Lossless Syntax Tree

A naive `{Type, Value, Children}` tree cannot represent an S-expression faithfully: it conflates atoms with lists (there is nowhere for the three atoms of `(at 10 20 90)` to live), discards whether a string was quoted, discards KiCad's escaping, and — if coordinates round-trip through `float64` unconditionally — reformats every number in the file. That last point does not break KiCad's parser but produces a whole-file diff on every save, which is the single most common complaint about third-party KiCad tooling.

```go
type Kind uint8

const (
    KindList Kind = iota
    KindAtom
)

type Node struct {
    Kind     Kind
    Raw      string  // KindAtom only: EXACT source text, including quotes and escapes
    Children []*Node // KindList only
    Leading  string  // raw bytes immediately before this node (whitespace)
    Trailing string  // KindList only: raw bytes between last child and ")"
}

// Head returns the first child's raw text for a list, e.g. "footprint", "at", "pad".
func (n *Node) Head() string { /* ... */ }
```

**Rules:**

* Atoms are stored as raw source strings. Numbers are parsed to `float64` **only** for nodes the system mutates, and re-serialized with KiCad's own formatting rules (§5.5).
* Unrecognized nodes are preserved verbatim, including child order.
* Whitespace: every byte of whitespace in the original file is captured on some node's `Leading` (or a list's `Trailing`), so serializing an untouched subtree plays those bytes back verbatim — this is what makes byte-exact round-trip achievable without reconstructing KiCad's pretty-printing rules from scratch. (Resolves OQ-1 from the plan document: original whitespace is retained, not reformatted from rules.)

### 5.3 Identity: UUID, Not Ref

Reference designators are **not** unique in a `.kicad_pcb`: unannotated footprints are `REF**`, and duplicates are legal. Keying the payload dictionary or mutation targeting on `ref` silently drops colliding footprints and makes `MOVE_COMPONENT REF**` target whichever node a tree walk finds first.

* Every footprint's `(uuid …)` (or, on KiCad-7-era files, `(tstamp …)` — no `(uuid …)` node exists at all on those; both are handled, verified against real corpus files, not assumed) is the wire identity across the entire system: payload keys, mutation `target_uuid`, command log, selection state.
* `ref` is carried as a display label only. Duplicate refs are surfaced in the UI as a warning, not an error.
* Footprints missing any identity node are assigned a UUID at ingest; this counts as a mutation and is recorded in the command log.
* `Index` is built during the ingest tree walk, making mutation lookup O(1) instead of a tree walk per command.

### 5.4 Concurrency: Write Lease

Two browser tabs, or a single reconnect after a dropped connection, yields two divergent in-memory ASTs over one project if nothing arbitrates — last-save-wins would silently destroy work. Concurrent sessions are the *default* accident, not an advanced feature to defer.

* One **write lease** per project, held by the first connecting session.
* Additional sessions connect **read-only**: they render and select, mutations are rejected with `NACK{reason: "no_write_lease"}`, and the UI displays a read-only banner.
* The lease requires a heartbeat every 10s and expires 30s after the last heartbeat. An expired lease may be taken over by any waiting session.
* Lease state lives in Postgres (`projects.write_lease_session_id`, `write_lease_expires_at`) so it survives a single-process restart and is correct across replicas — the lock is a conditional `UPDATE`, not in-memory state, so a heartbeat is just calling `Acquire` again.

#### 5.4.1 Full lease state machine (added for ISS-07/ISS-09)

The bullets above were the whole of this section until this update; the mechanics below (renewal cadence, expiry-during-partition behavior, the fencing token, and the `locked`/`no_write_lease` distinction) existed only in code and were never written down. `internal/store.LeaseStore`/`SchematicLeaseStore` implement this state machine identically for the board's and schematic's own lease row (`projects.write_lease_session_id`/`write_lease_expires_at`/`fence_token` and their `sch_` counterparts, migrations `0001_init.sql`/`0007_schematic_session.sql`/`0009_lease_fence_token.sql`); "session" below means whichever of the two a given connection is.

**States, per project.** A lease is *unheld* (`write_lease_session_id IS NULL`, the initial state and the state after every holder's lease has expired with nobody re-acquiring it), *held-valid* (a session ID is set and `write_lease_expires_at` is in the future), or *held-expired* (a session ID is set — see below for why it is never cleared back to `NULL` — but `write_lease_expires_at` has passed). `Acquire(projectID, sessionID, ttl)` succeeds (grants or re-grants the lease to `sessionID`, extending `write_lease_expires_at` to `now()+ttl`) whenever the row is unheld, held-expired, or held-valid by that same `sessionID`; it fails with `ErrLeaseHeld` (reporting the real current holder) only when held-valid by a *different* session.

**Renewal cadence.** `ws.SessionRouter.Attach`/`SchematicRouter.Attach` call `Acquire` once when a connection first attaches (`ttl` = `leaseTTL`, 30s in production, `cmd/server/registry.go`), then start `renewLeaseUntilClosed`, a goroutine that calls `Acquire` again for that same `sessionID` every `ttl/3` (10s) for as long as the connection stays open. This is a heartbeat, not a fresh grant: `Acquire`'s own WHERE clause treats "same session re-acquiring" as always eligible regardless of expiry, so a real editing session (routinely open far longer than the 30s TTL) never actually loses its lease just from time passing, as long as its connection is alive and its renewal goroutine keeps running. If a renewal call ever fails (this connection's `sessionID` no longer matches who currently holds it — someone else's `Acquire` won a race, or a bug elsewhere released it), the connection demotes itself locally (`st.writable = false`) and sends a fresh `LEASE{write_access:false}` frame immediately, rather than waiting to be told by a subsequent mutation's NACK.

**Expiry during a partition.** If a connection's socket dies without a clean close (network partition, tab crash, process kill) or its renewal goroutine stops running (e.g. blocked on a stuck database call past `dbTimeout`), nothing clears its lease proactively — it simply stops being renewed and sits *held-expired* once `write_lease_expires_at` passes, exactly like any other stale state. A clean disconnect (`Detach` → `Release`) reaches the same held-expired state immediately rather than waiting out the TTL, so a waiting second session doesn't have to sit through 30s of dead air. Either way, the next `Acquire` from a different session succeeds once the row is held-expired.

**Why `Release` no longer clears `write_lease_session_id` to `NULL`.** Before ISS-07, `Release` nulled out both `write_lease_session_id` and `write_lease_expires_at`. This lost exactly the information a real handoff needs to react to: "who held this immediately before." `Release` now only moves `write_lease_expires_at` into the past, leaving `write_lease_session_id` set to whichever session released it — behaviorally identical for every existing caller (the row is still eligible for a fresh `Acquire` by anyone), but it means a `Release` that races a fresh `Attach`'s `Acquire` (one of the real handoff triggers named below) still lets that `Acquire` correctly attribute the handoff to the connection that just left, not to "nobody."

**Undo/redo scoping on handoff (ISS-07).** `session.Session`/`schsession.Session`'s `undoStack`/`redoStack` are session-wide (one document, one shared history), not scoped to whichever connection pushed each entry. Without a fix, a second connection that takes over the write lease from a first could `UNDO` an edit it never made — not a corruption of the file (every undo entry is a real, valid inverse), but a real surprise: "undo" stops meaning what the person pressing it intended. `Acquire` now also reports `previousHolder` (the session ID it just displaced, captured in the same statement as the grant, so there's no race window between reading the old value and writing the new one). `Attach` calls `Session.ClearUndoHistory()` (discards both stacks) whenever `previousHolder` is non-empty and differs from the newly-granted connection's own ID — i.e. on a *real* handoff, never on that same connection's own routine heartbeat renewal (which can never itself be "a different session"). Real triggers this catches: a page reload racing its own not-yet-closed predecessor, a second tab taking over, and a stale connection's `Detach`/`Release` losing a race against a fresh `Attach`.

**Fencing token (ISS-09).** The TTL bounds *how long* a stale lease can be mistakenly believed valid; it does not, by itself, guarantee a specific stale message gets rejected once a newer lease already exists elsewhere — a delayed or reordered network packet from a connection that has already lost the lease could in principle still arrive and look, to that connection's own stale local state, like a legitimate mutation. `fence_token`/`sch_fence_token` (one per project, alongside the session ID/expiry columns) is a monotonic counter that advances by exactly 1 the moment `Acquire` grants the lease to a session that displaces a real, different previous holder (the same "non-empty and different" condition as the undo-clearing check above — a fresh project's very first `Acquire`, and every same-session renewal thereafter, leave it unchanged). Every `LEASE{write_access:true}` frame carries the lease's current token; the client caches it and echoes it back as `fence_token` on every mutation `Envelope`/`SchEnvelope` it sends thereafter. `ws.SessionRouter`/`SchematicRouter` each keep their own in-memory `currentFenceToken`, updated under the same lock every time *any* connection's `Acquire` succeeds (`Attach` or a renewal), so `applyLocked` can reject a mutation whose echoed token doesn't match the router's live view — with no extra database round-trip on the mutation path, which a per-mutation lease re-read would have cost. A mismatch NACKs with `no_write_lease` (see below for why, rather than a new reason).

**`locked` vs `no_write_lease` (already correct, now written down).** These two `NACK` reasons cover genuinely different failures and were already correctly distinguished in code before this update (`ws` routers' `nackForError`): `no_write_lease` means *this connection* has no valid claim on the document at all (no lease, someone else's lease, or — as of ISS-09 — a lease that's since been fenced out from under it); `locked` means the connection *does* hold a valid write lease, but the specific target it tried to mutate is individually locked (KiCad's own footprint `(locked)` attribute, checked in `session.Session.Apply`). The client-side rollback is identical for both (§6.5: revert to the pre-gesture transform) — the distinction exists for what the UI tells the user (read-only banner vs. "this part is locked"), not for how the rollback itself behaves. ISS-09's new stale-fence-token case reuses `no_write_lease` rather than inventing a new reason (`CLAUDE.md`'s NACK set is closed): semantically this connection no longer has a valid write lease, even though its own cached belief hasn't caught up to that yet, so it gets the identical rollback treatment as any other `no_write_lease` NACK.

### 5.5 Mutation Application

1. Client sends an enveloped command (§6.5) carrying its observed `doc_version`.
2. Server validates: lease held, `target_uuid` present in `Index`, target not locked (KiCad's own `(locked)` attribute, checked against the footprint node — `NACK{reason: "locked"}` if set), `doc_version` current, parameters in range.
3. Server captures the **inverse** command (e.g. prior `(at …)` values), applies the patch to the tree, increments `DocVersion`, pushes the inverse onto `Undo`, clears `Redo`.
4. Server appends the command to `session_commands` in Postgres **before** replying `ACK`.
5. Server replies `ACK{seq, doc_version}` and broadcasts `PATCH` to read-only sessions.

Number formatting on patch: coordinates are written with KiCad's convention (millimetres, trailing zeros trimmed, up to 6 decimal places) so patched lines are indistinguishable from KiCad-authored lines. Only mutated nodes are reformatted; the rest of the file is untouched.

**`FLIP_COMPONENT`'s transform** is verified against KiCad 7.0.11's real source (`gitlab.com/kicad/code/kicad`, tag `7.0.11` — the version `medium.kicad_pcb` was exported from: `FOOTPRINT::Flip`, `PAD::Flip`, `FP_SHAPE::Flip`, `FP_TEXT::Flip`), not recalled from memory — neither corpus board has an asymmetric footprint actually placed on the back to verify a sign convention against empirically, so the real implementation was read directly instead of guessed. It replicates KiCad's *default* single-footprint flip (its own `editing.flip_left_right` setting defaults to `true`): mirror around the footprint's own anchor composed with a same-anchor 180° rotation. Net effect:

* The footprint's own `(x, y)` is **unchanged**; its angle becomes `180 - angle`; its `(layer …)` swaps `F.Cu ↔ B.Cu`.
* Every pad's local `y → -y` and local angle `→ -angle` (a plain negation — verified distinct from text's `180 - angle`); each side-specific entry in `(layers …)` swaps `F.* ↔ B.*`.
* Every `fp_line`/`fp_circle`/`fp_poly` (silk/courtyard/fab graphics, which have no rotation field of their own): local `y → -y`; layer swapped the same way.
* Every `fp_text`/`property` (reference/value/user/other fields): local `y → -y`, angle `→ 180 - angle` (same convention as the footprint itself), layer swapped.
* The undo/redo mechanism for a flip is a small closure-based type (`AtomEdit{ undo func() AtomEdit }`): calling `.Undo()` reverts the edit and hands back a new `AtomEdit` that would redo it — one mechanism covering however many atoms a flip touches, instead of one bespoke inverse type per field.

Two narrow, explicitly-tracked gaps rather than guesses: the text mirror/justify rendering hint is not toggled, and `fp_arc` is not transformed — neither corpus file has an `fp_arc` on a side-specific layer Phase 1 renders (both real occurrences are on `F.Fab`/`B.Fab`).

### 5.6 Durability and Recovery

The in-memory AST alone is not durable — a crash or a deploy between load and save must not lose work.

* `session_commands (project_id, seq, action, target_uuid, params_json, applied_at)` is an append-only log, written before ACK.
* Recovery = re-parse the immutable source (or latest saved revision) and replay the log to the recorded `doc_version`. Because every command is a deterministic coordinate patch, replay is exact.
* On reconnect, the client sends its last known `doc_version`; if the server cannot cheaply bring the client forward, it replies `RESYNC` **followed by a fresh `BOARD_LOAD`** (an earlier implementation sent `RESYNC` alone with no follow-up payload — fixed; `sendBoardLoad` is now called from both the initial-attach and the resync path).
* The same log provides undo across reconnects, which would otherwise be absent.

### 5.7 WebSocket Write Discipline

`gorilla/websocket` panics on concurrent writes to one connection. Per connection:

* Exactly one **write-pump** goroutine owns the socket; all senders push to a buffered outbound channel (capacity 64).
* Overflow closes the connection with `1013 Try Again Later` rather than blocking a mutation handler — **except** the bulk `BOARD_LOAD` transfer (meta + N binary buffers + end), which uses a blocking send specifically because it can legitimately exceed 64 frames on a board with many zone-fill polygons; racing it against the overflow-close path was a real bug (a board with 89 zone buffers failed to fully load more often than not) before this distinction was made.
* One read-pump goroutine, with `SetReadLimit` (1 MB), read deadline (60s) and pong handler.

---

## 6. Data Contracts

### 6.1 Transport Framing

Bulk geometry is binary (`encoding/binary` → `Float32Array`), not JSON-wrapped float arrays — for the large board, JSON floats are tens of megabytes and block the main thread for seconds; binary requires no WASM and is both simpler and materially faster.

`BOARD_LOAD` is delivered as one JSON metadata frame followed by N binary geometry frames:

| Frame | Type | Contents |
| --- | --- | --- |
| 1 | JSON (text) | `BOARD_LOAD_META` — versions, nets, layers, footprint metadata, text, buffer manifest |
| 2..N | Binary | Little-endian `float32` / `int32` buffers, one per manifest entry |
| N+1 | JSON (text) | `BOARD_LOAD_END{doc_version}` |

* `permessage-deflate` is **not currently enabled** on the server's `websocket.Upgrader` — this is a known gap against the plan document's payload-size gate (§10.3), not a design decision; see that document's re-measurement notes.
* Every binary frame is prefixed with a 12-byte header: `uint32 buffer_id`, `uint32 element_count`, `uint32 stride`.
* A `?transport=json` debug flag serves the whole payload as JSON for development and test fixtures. Binary is the production path.
* **Geometry buffers are float32 (display precision only).** Mutations are always JSON float64 sourced from the authoritative server state, never from a rendered float32 value (§6.5).
* The full zone-fill manifest (buffer IDs 7+) is built and included in `BOARD_LOAD_META` *before* that frame is sent, not appended afterward — an earlier ordering bug meant the client never saw zone data even though the binary frames themselves were sent correctly.

### 6.2 `BOARD_LOAD_META` (Go → TS)

```json
{
  "type": "BOARD_LOAD_META",
  "protocol_version": 2,
  "doc_version": 0,
  "source": {
    "kicad_version": "20240108",
    "generator": "pcbnew",
    "units": "mm",
    "y_axis": "down"
  },
  "write_access": true,
  "nets": { "0": "", "1": "GND", "2": "+3V3" },
  "layers": [
    { "id": 0,  "name": "F.Cu",      "type": "copper" },
    { "id": 31, "name": "B.Cu",      "type": "copper" },
    { "id": 37, "name": "F.SilkS",   "type": "silk" },
    { "id": 44, "name": "Edge.Cuts", "type": "outline" }
  ],
  "buffers": [
    { "id": 1, "role": "traces",   "layer": "F.Cu",      "stride": 6,  "count": 1842 },
    { "id": 2, "role": "arcs",     "layer": "F.Cu",      "stride": 8,  "count": 12 },
    { "id": 3, "role": "vias",     "layer": null,        "stride": 6,  "count": 210 },
    { "id": 4, "role": "graphics", "layer": "Edge.Cuts", "stride": 6,  "count": 8 },
    { "id": 5, "role": "pads",     "layer": null,        "stride": 12, "count": 3400 },
    { "id": 6, "role": "silk",     "layer": "F.SilkS",   "stride": 5,  "count": 5100 },
    { "id": 7, "role": "zone_fill","layer": "F.Cu",      "stride": 2,  "count": 9800 }
  ],
  "footprints": [
    {
      "uuid": "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001",
      "ref": "U1",
      "value": "STM32F103",
      "layer": "F.Cu",
      "flipped": false,
      "pos": [105.2, 42.1, 90.0],
      "bbox": [101.0, 38.0, 109.4, 46.2],
      "pad_range": [0, 48],
      "silk_range": [0, 34],
      "pad_numbers": ["1", "2", "3", "..."],
      "texts": [
        { "kind": "reference", "text": "U1", "at": [0.0, -3.5, 0.0],
          "height": 1.0, "thickness": 0.15, "layer": "F.SilkS", "mirror": false }
      ],
      "locked": false
    }
  ],
  "board_texts": [
    { "text": "REV B", "at": [10.0, 5.0, 0.0], "height": 1.5,
      "thickness": 0.2, "layer": "F.SilkS", "mirror": false }
  ],
  "zones": [
    { "buffer_id": 7, "layer": "F.Cu", "net_id": 1,
      "hole_indices": [412, 480], "unfilled": false, "rule_area": false }
  ],
  "warnings": [
    { "code": "DUPLICATE_REF", "detail": "R5 appears 2 times" }
  ]
}
```

Every array field (`footprints`, `texts`, `pad_numbers`, `warnings`, `board_texts`, `layers`,
`zones`, …) is normalized to `[]` server-side before marshaling, never left as Go's nil-slice
`null`. This is a real, previously-shipped bug, not defensive boilerplate: TypeScript declares these
fields as always-present, non-optional arrays, so a `null` crashes the first `.find()`/`.map()` call
against it — which happened in production the first time a real board with an all-hidden-text
footprint (a `MountingHole`) was opened. Any *new* slice field added to this payload needs the same
normalization, and nothing enforces that automatically.

### 6.3 Buffer Stride Schemas

All coordinates are board-global millimetres unless the role says local. Y is down, matching the KiCad file format; the engine applies no axis flip so that on-screen coordinates match KiCad's own readouts.

| Role | Stride | Layout |
| --- | --- | --- |
| `traces` | 6 | `[x1, y1, x2, y2, width, net_id]` |
| `arcs` | 8 | `[x1, y1, mx, my, x2, y2, width, net_id]` — start / mid / end, as KiCad stores them |
| `vias` | 6 | `[x, y, diameter, drill, net_id, layer_mask]` |
| `graphics` | 6 | `[x1, y1, x2, y2, width, kind]` — `kind`: 1 = segment, 2 = arc-flattened chord |
| `pads` | 12 | `[local_x, local_y, size_w, size_h, shape, local_angle, net_id, drill_d, drill_off_x, drill_off_y, layer_mask, rr_ratio]` |
| `silk` | 5 | `[local_x1, local_y1, local_x2, local_y2, width]` |
| `zone_fill` | 2 | `[x, y]` — concatenated rings, split by `hole_indices` |

**`shape` enum:** `1` = rect, `2` = circle, `3` = oval, `4` = roundrect, `5` = trapezoid, `6` = custom *(roundrect/trapezoid/custom are all rendered client-side as a plain rotated rectangle — the buffer carries no corner-radius or trapezoid-delta parameter to render them exactly; a `CUSTOM_PAD_APPROXIMATED` warning is emitted for the custom case)*.

**`layer_mask` bits:** `0` = F.Cu, `1` = B.Cu, `2` = inner copper, `3` = all copper (through-hole). A pad with `drill_d > 0` and the THT bit set renders on both copper layers — without this, every through-hole part on the board is drawn incorrectly.

**Arcs and curved outlines:** copper trace arcs (the `arcs` buffer) carry full start/mid/end curvature and are flattened client-side to polylines with a maximum chord error of 0.01mm, recomputed on zoom change beyond 4× — this buffer can move during a drag, so the client needs the real curve, not a fixed-resolution chord list. **Caveat, not yet resolved by real data:** neither corpus board contains a real copper trace arc, so this path is implemented against the file-format contract but unverified end-to-end; the client currently renders a straight start→end chord as an honest fallback rather than guessing a flattening implementation with zero real test coverage.

Edge.Cuts arcs (`gr_arc`) are different: the `graphics` buffer's stride (`[x1, y1, x2, y2, width, kind]`) has no room for a midpoint, so these are flattened once, server-side, at ingest, to the same 0.01mm chord tolerance, and shipped as ordinary `kind: 2` segment records. This is deliberate: Edge.Cuts never moves, so pre-flattening it server-side costs nothing and lets the `graphics` buffer stay a flat stride-6 layout. `gr_circle`/`gr_rect` on Edge.Cuts are unimplemented — verified absent from both corpus boards, not guessed into non-existence.

**Text:** rendered with a cached PixiJS bitmap font rather than KiCad's stroke font. Glyph shapes will not match KiCad exactly; extents are approximated from `height`/`thickness`. Accepted fidelity tradeoff (plan document, OQ-3).

### 6.4 Mutation Commands (TS → Go)

Every client→server frame carries an envelope — no bare command frame ever exists. Without `seq`/`doc_version`, an optimistically-dragged component and the server AST could silently disagree, a failure the user would discover only at save time.

```json
{
  "seq": 41,
  "doc_version": 17,
  "action": "MOVE_COMPONENT",
  "target_uuid": "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001",
  "parameters": { "x": 108.5, "y": 45.0 },
  "fence_token": 3
}
```

```json
{ "seq": 44, "doc_version": 20, "action": "UNDO", "parameters": {}, "fence_token": 3 }
```

**Rules:**

* `seq` is a per-connection monotonic counter. The server ignores duplicates (idempotent replay after reconnect — a `seq` at or below the last-seen value re-`ACK`s without re-applying).
* `doc_version` must equal the server's current version. If it does not, the server replies `NACK{reason:"stale_version"}` and the client requests `RESYNC`.
* Coordinates are float64 in millimetres. Clients must send snapped values derived from authoritative state, never from float32 render buffers.
* **Granularity: one mutation per gesture.** Commands are emitted on `pointerup`, not per `pointermove`. Per-frame mutations at 60Hz would take a write lock on a large tree 60 times a second and flood the command log.
* `UNDO`/`REDO` carry no `target_uuid` and no parameters, because the client doesn't know what it's about to undo — only the server does; see §6.5's `ACK` shape for how the client learns the result.
* `fence_token` (ISS-09, §5.4.1) echoes back the token from the most recent `LEASE` frame the client received. Omitted (defaults to 0) by a client that predates this field, or before the client has ever seen a `LEASE` frame; a mismatch against the server's current live token for this project NACKs `no_write_lease` even if this connection's own cached belief is that it still holds the lease.

### 6.5 Server → Client Control Frames

| Type | Payload | Meaning |
| --- | --- | --- |
| `ACK` | `{seq, doc_version, action?, target_uuid?, parameters?}` | Command applied. The optional fields report what actually changed, in the same shape a `PATCH` would report it to an observer — required for `UNDO`/`REDO`, whose own sender never applied anything optimistically and has no other way to learn the restored `x`/`y`/`angle`; omitted for `MOVE_COMPONENT`/`ROTATE_COMPONENT`/`FLIP_COMPONENT`, whose sender already applied its own result, and for the idempotent-replay-of-an-already-applied-`seq` case, which has nothing new to report. |
| `NACK` | `{seq, reason, detail}` | Rejected; client rolls back to pre-drag transform. `reason` ∈ `no_write_lease`, `stale_version`, `unknown_target`, `invalid_params`, `rate_limited`, `locked` |
| `PATCH` | `{doc_version, action, target_uuid, parameters}` | Another session mutated the board (read-only viewers) |
| `RESYNC` | `{doc_version}` followed by a full `BOARD_LOAD` | Client state discarded and rebuilt |
| `ERROR` | `{code, detail, fatal}` | Session-level failure (parse error, lease lost, internal) |
| `LEASE` | `{write_access, holder, expires_at, fence_token?}` | Lease acquired, lost, or available for takeover. `fence_token` (ISS-09, §5.4.1) is present when `write_access` is true; the client caches it and echoes it on every subsequent mutation. |
| `SAVED` | `{revision, uri, doc_version}` | Revision written and verified |

A footprint's `locked` field (§6.2) mirrors the same check §5.5 enforces server-side before
`MOVE`/`ROTATE`/`FLIP` — sent so the client can show a footprint is locked up front (selectable, a
visible ring indicator, never lifted for drag) instead of the only evidence being a `NACK` after a
round trip that was always going to fail.

---

## 7. Ingestion, Validation and Persistence

### 7.1 Upload Hardening

Untrusted files reach a hand-written recursive-descent parser, so limits are mandatory rather than defensive:

* Max upload size **64 MB**; rejected before buffering.
* Max nesting depth **128** — unbounded recursion on adversarial input is a stack-overflow crash.
* Max token count 50M; parse timeout 10s with context cancellation.
* First token must be `kicad_pcb`; anything else is rejected with `UNSUPPORTED_FILE`.
* Extension and content-type checks are advisory only; the token check is authoritative.

### 7.2 Format Version Policy

`.kicad_pcb` changes shape across KiCad major versions.

* The `(version …)` and `(generator …)` nodes are read and **preserved verbatim**; the platform never rewrites them to claim it is KiCad.
* Accepted versions are an explicit allowlist pinned in `internal/kicad/versions.go`, populated by testing real files exported from each KiCad major release. Exact integers are verified against real corpus files, never hardcoded from memory (see the plan document's corpus-sourcing notes).
* An unknown version loads in **read-only** mode with a `UNKNOWN_FORMAT_VERSION` warning: render, do not risk a corrupting write.

### 7.3 WebSocket Authorization

* The WS upgrade requires the same session authentication as the HTTP API; the token is validated **before** upgrade, not after.
* `Origin` is checked against an allowlist. `gorilla/websocket`'s default `CheckOrigin` is permissive for same-origin and must be set explicitly.
* Project ownership/membership is verified per connection; the project ID in the URL is never trusted alone.
* Rate limit: 20 mutations/sec/connection, then `NACK{rate_limited}`.

### 7.4 Save Path (Non-Destructive)

For a tool whose central risk is "did you mangle my board", overwriting the source file is not acceptable under any circumstance.

1. Serialize the in-memory AST to a temp file in the same directory/bucket prefix.
2. `fsync`, then atomic `rename` to `rev_{n}.kicad_pcb`. The uploaded source is never written to.
3. **Re-parse the written file** and structurally diff it against the in-memory AST. On mismatch: delete the revision, reply `ERROR{code:"SAVE_VERIFY_FAILED", fatal:false}`, retain the session so no work is lost.
4. Insert a `revisions` row `(project_id, n, uri, doc_version, bytes, sha256, created_at)`.
5. Reply `SAVED`.

**Download:** `GET /api/projects/{id}/revisions/{n}/download` streams the exact stored bytes with `Content-Disposition`.

---

## 8. Execution Lifecycle (Phase 1)

```text
[ Upload ] ──> HTTP POST (.kicad_pcb)
                  │  size / depth / token guards (§7.1), version allowlist (§7.2)
                  ▼
            Store immutable source + projects row
                  │
                  ▼
[ Connect ] ─> Authn + Origin + membership check, THEN upgrade (§7.3)
                  │
                  ▼
            Acquire write lease (or attach read-only) (§5.4)
                  │
                  ▼
            Parse -> lossless AST + uuid index; replay command log if resuming (§5.6)
                  │
                  ▼
            BOARD_LOAD_META (JSON) + geometry buffers (binary) + BOARD_LOAD_END (§6.1)
                  │
                  ▼
[ Client ] ──> Bake layer batches, chunked earcut, build hit-test grid (§4.2, §4.3, §4.5)
                  │
                  ▼
[ Render ] ──> against the plan document's performance gates (§10.3)
                  │
                  ▼
[ Drag ] ────> Lift U1 into HotContainer; transform only; snap on pointerup (§4.2, §4.4)
                  │
                  ▼
[ Commit ] ──> One enveloped MOVE_COMPONENT {seq, doc_version} (§6.4)
                  │
                  ├── NACK ──> roll back transform, RESYNC if stale
                  ▼
[ Server ] ──> Validate -> capture inverse -> patch AST -> ++doc_version
               -> append command log -> ACK -> broadcast PATCH (§5.5)
                  │
                  ▼
[ Client ] ──> On ACK: re-bake footprint into layer buffers
                  │
                  ▼
[ Save ] ────> Serialize -> temp -> fsync -> rename rev_{n} -> RE-PARSE & VERIFY -> SAVED (§7.4)
                  │
                  ▼
[ Download ] ─> GET /revisions/{n}/download
```
