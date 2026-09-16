// Wire contracts shared between src/engine and src/ui. Mirrors the Go
// structs in backend/internal/ws/envelope.go and backend/internal/view/board.go.
// Changing any of these requires the Go encoder, this file, and a test to
// change together (CLAUDE.md "Protocol changes").

// --- Client -> server commands ---

export type Action =
  | "MOVE_COMPONENT"
  | "ROTATE_COMPONENT"
  | "FLIP_COMPONENT"
  | "UNDO"
  | "REDO"
  // Phase 2's object lifecycle protocol
  // (docs/architecture/session-and-protocol.md's "The object lifecycle
  // protocol" section).
  // CREATE_TRACE/CREATE_VIA carry no target_uuid on the request -- the
  // server assigns one and reports it back in ACK's target_uuid.
  // DELETE_OBJECT/EDIT_OBJECT target any indexed object type by UUID,
  // generically, matching backend/internal/ws/envelope.go.
  | "CREATE_TRACE"
  | "CREATE_VIA"
  | "CREATE_FOOTPRINT"
  | "CREATE_ZONE"
  | "CREATE_GRAPHIC"
  | "CREATE_TEXT"
  | "DELETE_OBJECT"
  | "EDIT_OBJECT"
  // SET_LOCKED toggles a footprint's own (locked ...) attribute -- the one
  // mutation allowed regardless of the footprint's current lock state
  // (unlike EDIT_OBJECT/DELETE_OBJECT, which both refuse an already locked
  // footprint).
  | "SET_LOCKED"
  // DUPLICATE_OBJECT clones an existing object (by uuid) and offsets the
  // copy -- carries no target_uuid on the request (like CREATE_*, the
  // server assigns one and reports it back in ACK's target_uuid).
  | "DUPLICATE_OBJECT";

export interface MoveComponentParams {
  x: number;
  y: number;
}

export interface RotateComponentParams {
  angle: number;
}

// CreateTraceParams is Envelope.parameters for CREATE_TRACE. Mirrors
// backend/internal/ws/envelope.go's CreateTraceParams field-for-field
// (snake_case JSON tags, float64 millimetres, snapped client-side before
// sending -- never a float32 render value).
export interface CreateTraceParams {
  start_x: number;
  start_y: number;
  end_x: number;
  end_y: number;
  width: number;
  layer: string;
  net: number;
}

// CreateViaParams is Envelope.parameters for CREATE_VIA. Mirrors
// backend/internal/ws/envelope.go's CreateViaParams.
export interface CreateViaParams {
  x: number;
  y: number;
  size: number;
  drill: number;
  layer1: string;
  layer2: string;
  net: number;
}

// CreateFootprintParams is Envelope.parameters for CREATE_FOOTPRINT. Mirrors
// backend/internal/ws/envelope.go's CreateFootprintParams. layer is
// optional; this first cut only supports "F.Cu" (session.ErrUnsupportedLayer
// otherwise) -- see RoutingPanel/FootprintPanel's own doc comment.
export interface CreateFootprintParams {
  footprint_id: string;
  x: number;
  y: number;
  angle?: number;
  layer?: string;
}

// ZonePoint is one (x, y) zone outline vertex, wire shape.
export interface ZonePoint {
  x: number;
  y: number;
}

// CreateZoneParams is Envelope.parameters for CREATE_ZONE. Mirrors
// backend/internal/ws/envelope.go's CreateZoneParams field-for-field.
export interface CreateZoneParams {
  layer: string;
  net: number;
  net_name: string;
  outline: ZonePoint[];
  connect_pads_solid: boolean;
  clearance: number;
  min_thickness: number;
  thermal_gap: number;
  thermal_bridge_width: number;
  min_island_area: number;
  hatch_edge: number;
  priority: number;
}

// CreateGraphicParams is Envelope.parameters for CREATE_GRAPHIC (a
// board-level gr_line -- board outline editing on Edge.Cuts uses this same
// action).
export interface CreateGraphicParams {
  start_x: number;
  start_y: number;
  end_x: number;
  end_y: number;
  width: number;
  layer: string;
}

// CreateTextParams is Envelope.parameters for CREATE_TEXT (a board-level
// gr_text, e.g. a silkscreen label).
export interface CreateTextParams {
  text: string;
  x: number;
  y: number;
  angle?: number;
  layer: string;
  height: number;
  thickness: number;
}

// EditObjectParams is Envelope.parameters for EDIT_OBJECT. Mirrors
// backend/internal/ws/envelope.go's EditObjectParams: width applies to a
// segment/gr_line, size/drill to a via, text/height/thickness to a gr_text,
// clearance to a zone -- the server dispatches on the target node's own
// kind (session.EditObject), so this stays one generic shape rather than a
// discriminated union.
export interface EditObjectParams {
  width?: number;
  size?: number;
  drill?: number;
  text?: string;
  height?: number;
  thickness?: number;
  clearance?: number;
}

// SetLockedParams is Envelope.parameters for SET_LOCKED. Mirrors
// backend/internal/ws/envelope.go's SetLockedParams.
export interface SetLockedParams {
  locked: boolean;
}

// DuplicateObjectParams is Envelope.parameters for DUPLICATE_OBJECT.
// Mirrors backend/internal/ws/envelope.go's DuplicateObjectParams.
export interface DuplicateObjectParams {
  source_uuid: string;
  dx: number;
  dy: number;
}

export type EnvelopeParams =
  | MoveComponentParams
  | RotateComponentParams
  | CreateTraceParams
  | CreateViaParams
  | CreateFootprintParams
  | CreateZoneParams
  | CreateGraphicParams
  | CreateTextParams
  | EditObjectParams
  | SetLockedParams
  | DuplicateObjectParams
  | Record<string, never>;

export interface Envelope {
  seq: number;
  doc_version: number;
  action: Action;
  target_uuid?: string;
  parameters: EnvelopeParams;
  // fence_token (ISS-09) echoes back the token from the most recent LEASE
  // frame this client received (LeaseFrame.fence_token) -- see that field's
  // doc comment for what it protects against. Optional so an older/other
  // caller that never learned a token can still omit it, matching the Go
  // side's `omitempty`.
  fence_token?: number;
}

// --- Server -> client control frames ---

export type NackReason =
  | "no_write_lease"
  | "stale_version"
  | "unknown_target"
  | "invalid_params"
  | "rate_limited"
  | "locked";

// action/target_uuid/parameters are populated when the client has no
// other way to know what actually changed -- concretely, UNDO/REDO's own
// sender never applied anything optimistically (unlike MOVE/ROTATE/FLIP,
// which already know what they asked for), so it needs the server to
// report the resulting state the same way a PatchFrame would report it to
// an observer. Absent for the idempotent-replay-of-an-already-applied-seq
// case, which has nothing new to report.
export interface AckFrame {
  type: "ACK";
  seq: number;
  doc_version: number;
  action?: Action;
  target_uuid?: string;
  parameters?: EnvelopeParams;
  // command_id is the server-assigned session_commands row identity for the
  // command just applied (migration 0009_command_id.sql, ISS-01) -- the real
  // per-project ordering/identity key, independent of seq (a per-connection,
  // client-assigned counter that restarts at 1 on every reconnect). Absent
  // for the idempotent-replay-of-an-already-applied-seq case (action is also
  // absent there), which applied nothing new.
  command_id?: number;
}

export interface NackFrame {
  type: "NACK";
  seq: number;
  reason: NackReason;
  detail?: string;
}

export interface PatchFrame {
  type: "PATCH";
  doc_version: number;
  action: Action;
  target_uuid: string;
  parameters: EnvelopeParams;
  // command_id is the server-assigned session_commands row identity for the
  // single applied command this PATCH reports -- see AckFrame's command_id
  // doc comment.
  command_id?: number;
}

export interface ResyncFrame {
  type: "RESYNC";
  doc_version: number;
}

export interface ErrorFrame {
  type: "ERROR";
  code: string;
  detail: string;
  fatal: boolean;
}

export interface LeaseFrame {
  type: "LEASE";
  write_access: boolean;
  holder?: string;
  expires_at?: string;
  // fence_token (ISS-09) is the current lease's monotonic fencing token,
  // present whenever write_access is true -- the client must cache it and
  // echo it back on every mutation it sends thereafter (Envelope.fence_token
  // / SchEnvelope.fence_token) so the server can reject a mutation from a
  // connection that's since been fenced out by a later write-lease grant to
  // someone else, even before this connection's own belief that it still
  // holds the lease has caught up. Meaningless (and absent) when
  // write_access is false.
  fence_token?: number;
}

export interface SavedFrame {
  type: "SAVED";
  revision: number;
  uri: string;
  doc_version: number;
}

export type ControlFrame =
  | AckFrame
  | NackFrame
  | PatchFrame
  | ResyncFrame
  | ErrorFrame
  | LeaseFrame
  | SavedFrame;

// --- BOARD_LOAD_META ---

export interface Source {
  kicad_version: string;
  generator: string;
  units: string;
  y_axis: string;
}

export type BufferRole =
  | "traces"
  | "arcs"
  | "vias"
  | "graphics"
  | "pads"
  | "silk"
  | "courtyard"
  | "zone_fill";

export interface Layer {
  id: number;
  name: string;
  type: string;
}

export interface BufferManifestEntry {
  id: number;
  role: BufferRole;
  layer: string | null;
  stride: number;
  count: number;
}

export interface TextItem {
  kind?: "reference" | "value" | "user";
  text: string;
  at: [number, number, number];
  height: number;
  thickness: number;
  layer: string;
  mirror: boolean;
}

// uuid is the wire identity; ref is a display label only
// (docs/architecture/session-and-protocol.md's "The object model: UUID is
// identity, `ref` is a label") and must
// never be used to key or target a mutation.
export interface FootprintMeta {
  uuid: string;
  ref: string;
  value: string;
  layer: string;
  flipped: boolean;
  pos: [number, number, number];
  bbox: [number, number, number, number];
  pad_range: [number, number];
  silk_range: [number, number];
  // courtyard_range indexes into the "courtyard" buffer, same file-walk-
  // order range convention as pad_range/silk_range (backend/internal/view's
  // FootprintMeta.CourtyardRange).
  courtyard_range: [number, number];
  pad_numbers: string[];
  texts: TextItem[];
  // Mirrors the same (locked ...) check the server enforces before
  // MOVE/ROTATE/FLIP (NACK reason "locked"). Lets the engine show this
  // up front -- selectable but not draggable, with a visible indicator --
  // instead of the only evidence being a NACK after a failed round trip.
  locked: boolean;
}

export interface Zone {
  buffer_id: number;
  layer: string;
  net_id: number;
  hole_indices: number[];
  unfilled: boolean;
  rule_area: boolean;
}

export interface Warning {
  code: string;
  detail: string;
}

export interface BoardLoadMeta {
  type: "BOARD_LOAD_META";
  protocol_version: number;
  doc_version: number;
  source: Source;
  write_access: boolean;
  nets: Record<string, string>;
  layers: Layer[];
  buffers: BufferManifestEntry[];
  footprints: FootprintMeta[];
  board_texts: TextItem[];
  zones: Zone[];
  // trace_uuids/via_uuids are index-aligned with the "traces"/"vias"
  // buffers' records, the same "flat metadata array indexed in file-walk
  // order" idea as FootprintMeta.pad_range indexing into the "pads"
  // buffer -- lets a pre-existing (already-in-the-file) trace/via be
  // addressed the same way footprints and session-created objects already
  // are.
  trace_uuids: string[];
  via_uuids: string[];
  warnings: Warning[];
  // last_command_id is the highest session_commands command_id logged for
  // this project so far (migration 0009_command_id.sql, ISS-01) -- 0 if
  // nothing has been logged yet. Lets a reconnecting client learn the
  // server's real last-applied command identity, independent of its own
  // (per-connection, restarts-at-1) seq counter.
  last_command_id?: number;
}

// --- Phase 3 slice 2: schematic authoring protocol ---
// Mirrors backend/internal/ws/schematic_envelope.go field-for-field. A
// separate SchAction/SchEnvelope/Sch*ControlFrame set, not a reuse of
// Action/Envelope above -- the Go side keeps these as two distinct types
// for the same reason (schematic_envelope.go's own doc comment), and this
// file should mirror that rather than force one union that could dispatch
// a schematic frame against the PCB engine or vice versa.

export type SchAction =
  | "MOVE_SYMBOL"
  | "ROTATE_SYMBOL"
  | "MIRROR_SYMBOL"
  | "UNDO"
  | "REDO"
  | "CREATE_SYMBOL"
  | "CREATE_WIRE"
  | "CREATE_JUNCTION"
  | "CREATE_LABEL"
  | "CREATE_NO_CONNECT"
  | "DELETE_OBJECT"
  | "EDIT_OBJECT";

export interface MoveSymbolParams {
  x: number;
  y: number;
}

export interface RotateSymbolParams {
  angle: number;
}

export interface MirrorSymbolParams {
  axis: string; // "x", "y", or "" to clear
}

export interface CreateWireParams {
  start_x: number;
  start_y: number;
  end_x: number;
  end_y: number;
}

export interface CreateJunctionParams {
  x: number;
  y: number;
}

export interface CreateLabelParams {
  text: string;
  x: number;
  y: number;
  angle: number;
}

export interface CreateNoConnectParams {
  x: number;
  y: number;
}

// CreateSymbolParams is SchEnvelope.parameters for CREATE_SYMBOL. Mirrors
// backend/internal/schsession's CreateSymbolParams. symbol_id is
// symbollib's own stable "Library:Name" identity (GET /api/symbols/search).
// reference is optional -- "" (or omitted) auto-assigns the next available
// designator server-side (R-SCH-4).
export interface CreateSymbolParams {
  symbol_id: string;
  x: number;
  y: number;
  angle?: number;
  mirror?: string;
  unit?: number;
  reference?: string;
}

// SchEditObjectParams is SchEnvelope.parameters for EDIT_OBJECT against a
// schematic object -- reference/value/footprint/datasheet apply to a
// symbol instance's own properties; text applies to a label.
export interface SchEditObjectParams {
  reference?: string;
  value?: string;
  footprint?: string;
  datasheet?: string;
  text?: string;
}

export type SchEnvelopeParams =
  | MoveSymbolParams
  | RotateSymbolParams
  | MirrorSymbolParams
  | CreateWireParams
  | CreateJunctionParams
  | CreateLabelParams
  | CreateNoConnectParams
  | CreateSymbolParams
  | SchEditObjectParams
  | Record<string, never>;

export interface SchEnvelope {
  seq: number;
  doc_version: number;
  action: SchAction;
  target_uuid?: string;
  parameters: SchEnvelopeParams;
  // fence_token (ISS-09) -- see Envelope.fence_token's doc comment.
  fence_token?: number;
}

export interface SchAckFrame {
  type: "ACK";
  seq: number;
  doc_version: number;
  action?: SchAction;
  target_uuid?: string;
  parameters?: SchEnvelopeParams;
  // command_id is the server-assigned schematic_commands row identity for
  // the command just applied -- see AckFrame's command_id doc comment
  // above, same rationale, mirrored for the schematic document.
  command_id?: number;
}

export interface SchNackFrame {
  type: "NACK";
  seq: number;
  reason: NackReason;
  detail?: string;
}

export interface SchPatchFrame {
  type: "PATCH";
  doc_version: number;
  action: SchAction;
  target_uuid: string;
  parameters: SchEnvelopeParams;
  // command_id is the server-assigned schematic_commands row identity for
  // the single applied command this PATCH reports -- see AckFrame's
  // command_id doc comment above.
  command_id?: number;
}

export interface SchResyncFrame {
  type: "RESYNC";
  doc_version: number;
}

export interface SchSavedFrame {
  type: "SAVED";
  uri: string;
  doc_version: number;
}

export type SchControlFrame =
  | SchAckFrame
  | SchNackFrame
  | SchPatchFrame
  | SchResyncFrame
  | ErrorFrame
  | LeaseFrame
  | SchSavedFrame;

// --- SCHEMATIC_LOAD (ws/schematic_router.go's sendSchematicLoad) ---
// Mirrors backend/internal/schview.Schematic exactly -- same shape
// GET /api/projects/{id}/schematic already returns (see src/ui/api.ts's
// existing Schematic/SchSymbolDef/SchSymbolInstance types), so the WS load
// frame reuses those types rather than a second copy.
export interface SchematicLoadFrame {
  type: "SCHEMATIC_LOAD";
  doc_version: number;
  // last_command_id is the highest schematic_commands command_id logged for
  // this project so far (migration 0009_command_id.sql, ISS-01) -- 0 if
  // nothing has been logged yet. See BoardLoadMeta's last_command_id doc
  // comment above for the full rationale.
  last_command_id?: number;
  // schematic itself is typed where it already lives (src/ui/api.ts's
  // Schematic type) to avoid a duplicate declaration of the same shape --
  // frontend/src/engine/schematic/protocol.ts imports both and merges them.
}
