# Phase 1 Architecture Specification

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 1 Architecture Specification — Ingestion & Placement Editing MVP

**Version:** v0.2.0 (draft)

**Status:** Draft for Review — supersedes v1.0.0

**Changelog vs v1.0.0:** identity switched from `ref` to UUID; full protocol envelope added (seq / doc_version / ACK / NACK / RESYNC / undo); single-writer lease and command log added; rendering batching contradiction resolved; numeric acceptance gates added; AST node struct redefined for byte-exact round-trip; geometry contract extended (board outline, arcs, text, drills, layer sets, back-side mirroring, pad numbers); binary transport for bulk geometry; ingest hardening; non-destructive versioned save; scope renamed from "Editing" to "Placement Editing".

---

## 1. Executive Summary & Core Principles

Phase 1 establishes the rendering, state synchronization, and interaction engine required to run a PCB **placement editor** in a browser. Before introducing AI agents, headless execution workers, or multi-EDA graph models, the system must reliably parse, render, and modify physical board layouts in real time — and prove, by test, that it never corrupts a file.

### 1.1 The Objective

Upload a `.kicad_pcb` file, parse its geometry on a Go backend, stream a lightweight view payload over WebSockets, render the layout at 60fps using WebGL in the browser, allow component selection / translation / rotation / flip with undo, and write the updated layout to a **new** valid `.kicad_pcb` revision with zero data loss.

### 1.2 Scope Naming (explicit)

Phase 1 is a **placement editor**, not a general PCB editor. The complete Phase 1 mutation set is:

* `MOVE_COMPONENT`
* `ROTATE_COMPONENT`
* `FLIP_COMPONENT`
* `UNDO` / `REDO`

Trace editing, adding or deleting objects, zone editing, and text editing are out of scope (§9). Any request framed as "the editor should be able to…" outside this list is Phase 2+ scope, by definition of this section.

### 1.3 Non-Negotiable Engineering Constraints

1. **Zero High-Complexity Tooling:** No Rust, no WebAssembly (WASM), and no C++ bindings.
2. **Strict Stack Isolation:**
   * **Backend:** Pure Go (parsing, WebSockets, state holding).
   * **Frontend UI:** React + Tailwind CSS (toolbars, layer controls, property sidebars).
   * **Frontend Canvas:** Pure TypeScript + PixiJS (direct WebGL loop; zero React reconciliation inside the render loop).
3. **No Heavy Worker Infrastructure in Phase 1:** No Docker job runners, no `kicad-cli` execution, no Redis queues.
4. **AST Patch Method:** Parse the file into a lossless syntax tree, project a flat view model to the frontend, and apply coordinate patches to the tree on save.
5. **Non-Destructive Persistence:** The uploaded source file is immutable. Saving always writes a new revision (§7.4).
6. **Correctness Over Features:** A failed byte-exact round-trip test (§6.4) blocks release. Missing features do not.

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

React owns the DOM shell. The engine owns the canvas. They communicate through an event bus, never through render-loop-coupled props.

Two failure modes the v1.0.0 snippet contained, now fixed: (a) mutating a ref does not trigger a re-render, so passing `engineRef.current` as a prop delivered `null` forever and every sidebar control was dead; (b) cleanup did not null the ref, so React 18 StrictMode's mount→unmount→mount cycle left the app holding a destroyed engine.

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

v1.0.0 specified both "one `Graphics` per layer to minimize draw calls" and "every footprint is a `Container`". These are mutually exclusive, because pads are simultaneously layer content and footprint content; the second strategy would produce 2000+ non-batchable containers on a large board and eliminate the batching benefit entirely. Resolution:

**Steady state (bake):**

* One `PixiJS.Graphics` per layer (`F.Cu`, `B.Cu`, `F.SilkS`, `Edge.Cuts`, …) containing **all** traces, vias, pads and silk geometry for that layer, in **world coordinates**, pre-transformed server-side-adjacent at hydrate.
* Zones are separate `PixiJS.Mesh` objects per layer (§4.5).
* No per-footprint display object exists in steady state.

**Drag (lift):**

1. On `pointerdown` over a footprint, the engine **lifts** it: its geometry is removed from the baked layer buffers (indices are known from the hydrate-time index map) and re-emitted into a temporary `HotContainer` in local coordinates.
2. `pointermove` updates only `hot.position` / `hot.rotation`. No geometry is recomputed.
3. On `pointerup`, the engine snaps (§4.4), sends the mutation (§6.3), and on `ACK` **re-bakes** the footprint into its layer buffers and clears the `HotContainer`.

Only the selected footprint is ever a container. Multi-select drag lifts all selected footprints into one `HotContainer`.

**Back-side rendering:** a footprint on `B.Cu` renders with `scale.x = -1`. This inverts rotation sense (KiCad angles are CCW) and mirrors text; the engine applies the mirror at the container level and negates the applied angle. On a two-sided board, omitting this renders half the components wrong — it is a Phase 1 acceptance item, not a polish item.

### 4.3 Hit Testing

PixiJS interaction is disabled on all children (`eventMode = 'none'`). The engine performs its own hit testing:

* At hydrate, build a uniform spatial grid (bucket size ≈ 5mm, tuned against the benchmark corpus) over footprint bounding boxes. Bounding box = courtyard if present, else pad + silk extents.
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
* Polygons arrive as a flat vertex buffer plus a `hole_indices` array in exactly the form `earcut` requires (`earcut(vertices, holeIndices, 2)`) — concatenated rings with hole ring start-indices, **not** a parallel `holes` list as in v1.0.0.
* Triangulation runs once at hydrate on the client, chunked across frames (≤4ms per chunk) so the first paint is not blocked.
* Zone fills render as `PixiJS.Mesh` with a flat tint per net.

### 4.6 Performance Acceptance Gates

Measured on the benchmark corpus (§10.1), reference hardware: Apple M-series laptop and a mid-range x86 laptop with integrated graphics, Chrome stable, 1080p viewport.

| Metric | Small board | Large board |
| --- | --- | --- |
| Footprints | ~50 | ~2,000 |
| Trace segments | ~2k | ≤ 200k |
| Zone triangles | ~10k | ≤ 400k |
| Payload size (compressed) | — | ≤ 8 MB |
| Time to first paint | ≤ 300ms | ≤ 1.5s |
| Time to interactive (post-triangulation) | ≤ 500ms | ≤ 3.0s |
| Sustained pan/zoom frame time | ≤ 8ms | ≤ 16ms |
| Drag frame time | ≤ 8ms | ≤ 8ms |
| Browser heap after hydrate | — | ≤ 400 MB |

"60fps" without a stated board size is not a testable claim. These numbers are the gate; if the large board misses, the fix is scoped in Phase 1, not deferred.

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

v1.0.0's `{Type, Value, Children}` cannot represent an S-expression faithfully: it conflates atoms with lists (there is nowhere for the three atoms of `(at 10 20 90)` to live), discards whether a string was quoted, discards KiCad's escaping, and — because coordinates round-trip through `float64` — reformats every number in the file. The last point does not break KiCad's parser but produces a whole-file diff on every save, which is the single most common complaint about third-party KiCad tooling.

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
}

// Head returns the first child's raw text for a list, e.g. "footprint", "at", "pad".
func (n *Node) Head() string { /* ... */ }
```

**Rules:**

* Atoms are stored as raw source strings. Numbers are parsed to `float64` **only** for nodes the system mutates, and re-serialized with KiCad's own formatting rules (§5.5).
* Unrecognized nodes are preserved verbatim, including child order.
* Comments and whitespace: KiCad's writer output is deterministic, so the serializer reproduces its formatting rules rather than storing original whitespace. **Verification is by test (§6.4), not by assumption** — if byte-exactness fails on the corpus, the parser retains original inter-token whitespace as a fallback. This is tracked as OQ-1 (§11).

### 5.3 Identity: UUID, Not Ref

Reference designators are **not** unique in a `.kicad_pcb`: unannotated footprints are `REF**`, and duplicates are legal. v1.0.0 keyed both the payload dictionary and mutation targeting on `ref`, which silently drops colliding footprints and makes `MOVE_COMPONENT REF**` target whichever node the tree walk finds first.

* Every footprint's `(uuid …)` is the wire identity across the entire system: payload keys, mutation `target_uuid`, command log, selection state.
* `ref` is carried as a display label only. Duplicate refs are surfaced in the UI as a warning, not an error.
* Footprints missing a UUID (hand-edited or ancient files) are assigned one at ingest; this counts as a mutation and is recorded in the command log.
* `Index` is built during the ingest tree walk, making mutation lookup O(1) instead of the O(n) walk implied by v1.0.0.

### 5.4 Concurrency: Write Lease

v1.0.0 deferred "collaborative multi-user editing locks" to a later phase, but the architecture makes concurrent sessions the *default* case rather than an advanced feature: two browser tabs, or a single reconnect after a dropped connection, yields two divergent in-memory ASTs over one project, and last-save-wins silently destroys work.

* One **write lease** per project, held by the first connecting session.
* Additional sessions connect **read-only**: they render and select, mutations are rejected with `NACK{reason: "no_write_lease"}`, and the UI displays a read-only banner.
* The lease requires a heartbeat every 10s and expires 30s after the last heartbeat. An expired lease may be taken over by any waiting session.
* Lease state lives in Postgres (`projects.write_lease_session_id`, `write_lease_expires_at`) so it survives a single-process restart and is correct across replicas.

### 5.5 Mutation Application

1. Client sends an enveloped command (§6.3) carrying its observed `doc_version`.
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

Two narrow, explicitly-tracked gaps rather than guesses: the text mirror/justify rendering hint is not toggled, and `fp_arc` is not transformed — neither corpus file has an `fp_arc` on a side-specific layer Phase 1 renders (both real occurrences are on `F.Fab`/`B.Fab`).

### 5.6 Durability and Recovery

The in-memory AST *is* the state in v1.0.0, so a crash or a deploy between load and save loses all work.

* `session_commands (project_id, seq, action, target_uuid, params_json, applied_at)` is an append-only log, written before ACK.
* Recovery = re-parse the immutable source (or latest saved revision) and replay the log to the recorded `doc_version`. Because every command is a deterministic coordinate patch, replay is exact.
* On reconnect, the client sends its last known `doc_version`; the server replies `RESYNC` with a fresh `BOARD_LOAD` if it cannot cheaply bring the client forward.
* The same log provides undo across reconnects, which is otherwise absent from Phase 1.

### 5.7 WebSocket Write Discipline

`gorilla/websocket` panics on concurrent writes to one connection. Per connection:

* Exactly one **write-pump** goroutine owns the socket; all senders push to a buffered outbound channel (capacity 64).
* Overflow closes the connection with `1013 Try Again Later` rather than blocking a mutation handler.
* One read-pump goroutine, with `SetReadLimit` (1 MB), read deadline (60s) and pong handler.

---

## 6. Data Contracts

### 6.1 Transport Framing

v1.0.0 chose flat float arrays for parse performance and then wrapped them in JSON, which for the large board is tens of megabytes and blocks the main thread for seconds. `encoding/binary` → `Float32Array` requires no WASM, violates no stated constraint, and is both simpler and materially faster.

`BOARD_LOAD` is delivered as one JSON metadata frame followed by N binary geometry frames:

| Frame | Type | Contents |
| --- | --- | --- |
| 1 | JSON (text) | `BOARD_LOAD_META` — versions, nets, layers, footprint metadata, text, buffer manifest |
| 2..N | Binary | Little-endian `float32` / `int32` buffers, one per manifest entry |
| N+1 | JSON (text) | `BOARD_LOAD_END{doc_version}` |

* `permessage-deflate` is enabled; text and geometry both compress well.
* Every binary frame is prefixed with a 12-byte header: `uint32 buffer_id`, `uint32 element_count`, `uint32 stride`.
* A `?transport=json` debug flag serves the whole payload as JSON for development and test fixtures. Binary is the production path.
* **Geometry buffers are float32 (display precision only).** Mutations are always JSON float64 sourced from the authoritative server state, never from a rendered float32 value (§6.5).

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

**`shape` enum:** `1` = rect, `2` = circle, `3` = oval, `4` = roundrect, `5` = trapezoid, `6` = custom *(Phase 1 approximates custom pads by their bounding box and emits a `CUSTOM_PAD_APPROXIMATED` warning)*.

**`layer_mask` bits:** `0` = F.Cu, `1` = B.Cu, `2` = inner copper, `3` = all copper (through-hole). A pad with `drill_d > 0` and the THT bit set renders on both copper layers — without this, every through-hole part on the board is drawn incorrectly.

**Arcs and curved outlines:** copper trace arcs (the `arcs` buffer) carry full start/mid/end curvature and are flattened client-side to polylines with a maximum chord error of 0.01mm, recomputed on zoom change beyond 4× — this buffer moves during a drag, so the client needs the real curve, not a fixed-resolution chord list.

Edge.Cuts arcs (`gr_arc`) are different: the `graphics` buffer's stride (`[x1, y1, x2, y2, width, kind]`) has no room for a midpoint, so these are flattened once, server-side, at ingest, to the same 0.01mm chord tolerance, and shipped as ordinary `kind: 2` segment records (see `internal/view.Graphics`). This is deliberate, not an oversight: Edge.Cuts never moves, so pre-flattening it server-side costs nothing and lets the `graphics` buffer stay a flat stride-6 layout. `gr_circle`/`gr_rect` on Edge.Cuts are unimplemented — verified absent from both corpus boards, not guessed into existence.

**Text:** Phase 1 does not edit text, so text is rendered with a cached PixiJS bitmap font rather than KiCad's stroke font. Glyph shapes will not match KiCad exactly; extents are approximated from `height`/`thickness`. This is an accepted fidelity tradeoff, recorded as OQ-3 (§11). Rendering *no* text — as v1.0.0 specified — makes the one interaction Phase 1 promises unusable, because the user cannot tell which footprint is `U1`.

### 6.4 Round-Trip Guarantee (Testable)

"100% data preservation" is a test, not a claim.

* **T-1 (blocking):** for every file in the corpus, `parse → serialize` is **byte-identical** to the input. Runs in CI on every commit touching the parser.
* **T-2 (blocking):** `parse → apply N random moves/rotations → serialize` differs from the input **only** on the `(at …)` lines of the mutated footprints, verified by structural diff.
* **T-3 (blocking):** every saved revision is re-parsed and structurally compared against the in-memory AST; a mismatch aborts the save and surfaces an error (§7.4).
* **T-4:** `kicad-cli` (developer machines only — not a runtime dependency) opens every saved revision without error. Advisory in Phase 1, promoted to blocking in Phase 2.

### 6.5 Mutation Commands (TS → Go)

Every client→server frame carries an envelope. v1.0.0 defined no ACK, no error type, no sequence number and no document version, which means an optimistically-dragged component and the server AST can silently disagree — a failure the user discovers only at save time.

```json
{
  "seq": 41,
  "doc_version": 17,
  "action": "MOVE_COMPONENT",
  "target_uuid": "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001",
  "parameters": { "x": 108.5, "y": 45.0 }
}
```

```json
{
  "seq": 42,
  "doc_version": 18,
  "action": "ROTATE_COMPONENT",
  "target_uuid": "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001",
  "parameters": { "angle": 180.0 }
}
```

```json
{ "seq": 43, "doc_version": 19, "action": "FLIP_COMPONENT",
  "target_uuid": "8f14e45f-…", "parameters": {} }
```

```json
{ "seq": 44, "doc_version": 20, "action": "UNDO", "parameters": {} }
```

**Rules:**

* `seq` is a per-connection monotonic counter. The server ignores duplicates (idempotent replay after reconnect).
* `doc_version` must equal the server's current version. If it does not, the server replies `NACK{reason:"stale_version"}` and the client requests `RESYNC`.
* Coordinates are float64 in millimetres. Clients must send snapped values derived from authoritative state, never from float32 render buffers.
* **Granularity: one mutation per gesture.** Commands are emitted on `pointerup`, not per `pointermove`. Per-frame mutations at 60Hz would take a write lock on a large tree 60 times a second and flood the command log.

### 6.6 Server → Client Control Frames

| Type | Payload | Meaning |
| --- | --- | --- |
| `ACK` | `{seq, doc_version, action?, target_uuid?, parameters?}` | Command applied. The optional fields report what actually changed, in the same shape a `PATCH` would report it to an observer — required for `UNDO`/`REDO`, whose own sender never applied anything optimistically and has no other way to learn the restored `x`/`y`/`angle`; omitted for `MOVE_COMPONENT`/`ROTATE_COMPONENT`/`FLIP_COMPONENT`, whose sender already applied its own result, and for the idempotent-replay-of-an-already-applied-`seq` case, which has nothing new to report. |
| `NACK` | `{seq, reason, detail}` | Rejected; client rolls back to pre-drag transform. `reason` ∈ `no_write_lease`, `stale_version`, `unknown_target`, `invalid_params`, `rate_limited`, `locked` |
| `PATCH` | `{doc_version, action, target_uuid, parameters}` | Another session mutated the board (read-only viewers) |
| `RESYNC` | `{doc_version}` + full `BOARD_LOAD` | Client state discarded and rebuilt |
| `ERROR` | `{code, detail, fatal}` | Session-level failure (parse error, lease lost, internal) |
| `LEASE` | `{write_access, holder, expires_at}` | Lease acquired, lost, or available for takeover |
| `SAVED` | `{revision, uri, doc_version}` | Revision written and verified |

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

`.kicad_pcb` changes shape across KiCad major versions, and v1.0.0 stated no policy.

* The `(version …)` and `(generator …)` nodes are read and **preserved verbatim**; the platform never rewrites them to claim it is KiCad.
* Accepted versions are an explicit allowlist pinned in `internal/kicad/versions.go`, populated by testing real files exported from each KiCad major release. Exact integers are **not** hardcoded from memory — see OQ-2 (§11).
* An unknown version loads in **read-only** mode with a `UNKNOWN_FORMAT_VERSION` warning: render, do not risk a corrupting write.

### 7.3 WebSocket Authorization

* The WS upgrade requires the same session authentication as the HTTP API; the token is validated **before** upgrade, not after.
* `Origin` is checked against an allowlist. `gorilla/websocket`'s default `CheckOrigin` is permissive for same-origin and must be set explicitly.
* Project ownership/membership is verified per connection; the project ID in the URL is never trusted alone.
* Rate limit: 20 mutations/sec/connection, then `NACK{rate_limited}`.

### 7.4 Save Path (Non-Destructive)

For a tool whose central risk is "did you mangle my board", overwriting the source file — as v1.0.0's lifecycle did — is not acceptable.

1. Serialize the in-memory AST to a temp file in the same directory/bucket prefix.
2. `fsync`, then atomic `rename` to `rev_{n}.kicad_pcb`. The uploaded source is never written to.
3. **Re-parse the written file** and structurally diff it against the in-memory AST (T-3). On mismatch: delete the revision, reply `ERROR{code:"SAVE_VERIFY_FAILED", fatal:false}`, retain the session so no work is lost.
4. Insert a `revisions` row `(project_id, n, uri, doc_version, bytes, sha256, created_at)`.
5. Reply `SAVED`.

**Download:** `GET /api/projects/{id}/revisions/{n}/download` streams the exact stored bytes with `Content-Disposition`. v1.0.0 had no path for the user to retrieve their own file.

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
[ Render ] ──> 60fps against §4.6 gates
                  │
                  ▼
[ Drag ] ────> Lift U1 into HotContainer; transform only; snap on pointerup (§4.2, §4.4)
                  │
                  ▼
[ Commit ] ──> One enveloped MOVE_COMPONENT {seq, doc_version} (§6.5)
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

---

## 9. Explicit Non-Goals for Phase 1

Deferred, unchanged from v1.0.0:

* ❌ No Design Rule Checking (DRC) or Electrical Rules Checking (ERC)
* ❌ No `kicad-cli` worker integration or container execution *(dev-machine test usage only, §6.4 T-4)*
* ❌ No schematic editing or `.kicad_sch` parsing
* ❌ No multi-EDA abstraction schema or relational CAD database layer
* ❌ No AI tool gateway, LLM integration, or automated routing

Deferred, newly stated to prevent scope ambiguity:

* ❌ No **concurrent multi-user editing.** A single-writer lease with read-only observers is the Phase 1 answer (§5.4), not full collaboration or CRDTs.
* ❌ No creation or deletion of any object; no trace, via, zone or text editing.
* ❌ No KiCad stroke-font fidelity; text is display-only (§6.3).
* ❌ No custom pad shape fidelity; approximated by bounding box (§6.3).
* ❌ No net highlight or ratsnest. *`nets` is shipped in the payload for label display and zone tinting; if it earns no consumer by the end of the phase, cut it from the contract.*
* ❌ No inner-copper-layer visualization beyond a flat aggregate `In.Cu` toggle.

---

## 10. Verification Plan

### 10.1 Benchmark Corpus

Three real boards are checked into `testdata/boards/` and pinned by SHA-256. Every performance gate (§4.6) and round-trip test (§6.4) runs against all three:

| Tier | Target shape | Purpose |
| --- | --- | --- |
| `small` | 2-layer, ~50 footprints, no zones | Fast CI signal |
| `medium` | 4-layer, ~400 footprints, filled zones, THT + SMD mix | Realistic case |
| `large` | 4+ layer, ~2,000 footprints, dense zones, arcs, both sides populated | Gate for §4.6 |

Selection criterion: permissively-licensed open-source hardware exported from a supported KiCad release. **Specific projects must be chosen and verified by the team before implementation begins** — file-format details vary by KiCad version and no board should be assumed to have a given shape without opening it (see OQ-2).

### 10.2 Test Matrix

| ID | Test | Blocking |
| --- | --- | --- |
| T-1 | Byte-identical parse→serialize on corpus | Yes |
| T-2 | Mutation diff touches only mutated `(at …)` lines | Yes |
| T-3 | Saved revision re-parses and matches in-memory AST | Yes |
| T-4 | `kicad-cli` opens saved revisions (dev machines) | Advisory |
| T-5 | Duplicate-ref and `REF**` boards load with all footprints intact | Yes |
| T-6 | Kill server mid-session; replay log restores exact `doc_version` | Yes |
| T-7 | Two sessions: second is read-only, receives `PATCH`, cannot mutate | Yes |
| T-8 | Reconnect with stale `doc_version` produces `RESYNC`, not divergence | Yes |
| T-9 | Fuzz the parser (`go-fuzz`) — no panic, no OOM, no stack overflow | Yes |
| T-10 | Back-side footprints render mirrored; flip round-trips through KiCad | Yes |
| T-11 | THT pads appear on both copper layers | Yes |
| T-12 | Performance gates in §4.6 on `large` | Yes |
| T-13 | 1000 scripted drags → no drift between canvas and server state | Yes |

---

## 11. Open Questions (resolve before implementation)

| ID | Question | Owner | Impact if wrong |
| --- | --- | --- | --- |
| OQ-1 | Is KiCad's writer output deterministic enough that a formatting-rule serializer achieves byte-exactness, or must original whitespace be retained? | Backend | Parser data structure (§5.2) |
| OQ-2 | Exact `(version …)` integers per supported KiCad major release, confirmed against real exported files rather than recalled from memory. | Backend | Version allowlist (§7.2), corpus (§10.1) |
| OQ-3 | Is bitmap-font text acceptable for placement work, or is a stroke-font renderer required in Phase 1? | Product + Frontend | §6.3, ~3–5 days |
| OQ-4 | **Resolved**, for the two KiCad major versions in the corpus (7 and 9): a zone's fill is one or more `filled_polygon` entries, each a single simple ring — verified against every `filled_polygon` in both `small.kicad_pcb` (6) and `medium.kicad_pcb` (89). None nest a hole ring inside one `filled_polygon`; a pour excluding a pad clearance routes its outer boundary around the exclusion instead. `island` marks an electrically-isolated fill region (still real geometry to render), not a hole. `hole_indices` is therefore always empty in Phase 1's payload; see `internal/view.ZoneFills`. | Backend | Zone rendering correctness |
| OQ-5 | Do inner copper layers need individual visibility in Phase 1, or is one aggregate toggle sufficient? | Product | Layer model, payload size |
| OQ-6 | Is a 30s lease expiry acceptable UX for a user who closes and reopens a tab? | Product | §5.4 |

Items marked "verify against real files" are deliberately unresolved: guessing a file-format detail into a spec is how a data-preservation guarantee gets broken.

---

## Appendix: Overall Project Roadmap

* **Phase 1: Ingestion & Placement Editing MVP** *(current phase)*
  * S-expression parsing with byte-exact round-trip, PixiJS WebGL renderer, AST patching with UUID identity, versioned protocol over WebSockets, single-writer lease, command log, non-destructive versioned save.
* **Phase 2: Headless EDA Execution Engine**
  * Isolated Docker workers running `kicad-cli` for backend DRC, Gerber generation, and automated validation reports. T-4 becomes blocking.
* **Phase 3: The Canonical Engineering Graph**
  * Migration from AST patching to a database-backed, platform-owned engineering schema with an immutable revision log and requirement traceability. The Phase 1 UUID identity and command log are the migration seam.
* **Phase 4: AI Control Plane & Orchestration Layer**
  * LLM agents acting via typed engineering commands, context-constrained retrieval, candidate state exploration, and automated design proposal verification. The Phase 1 mutation envelope is the prototype for the typed command surface.