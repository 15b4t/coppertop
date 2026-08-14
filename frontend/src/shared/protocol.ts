// Wire contracts shared between src/engine and src/ui. Mirrors the Go
// structs in backend/internal/ws/envelope.go and backend/internal/view/board.go.
// See docs/architecture/phase_01.md §6. Changing any of these requires the
// Go encoder, this file, and a test to change together (CLAUDE.md "Protocol
// changes").

// --- Client -> server commands (§6.5) ---

export type Action =
  | "MOVE_COMPONENT"
  | "ROTATE_COMPONENT"
  | "FLIP_COMPONENT"
  | "UNDO"
  | "REDO"
  // Phase 2 object lifecycle protocol (docs/architecture/phase_02.md Δ1).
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
  | "EDIT_OBJECT";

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
  | Record<string, never>;

export interface Envelope {
  seq: number;
  doc_version: number;
  action: Action;
  target_uuid?: string;
  parameters: EnvelopeParams;
}

// --- Server -> client control frames (§6.6) ---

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

// --- BOARD_LOAD_META (§6.1, §6.2) ---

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

// uuid is the wire identity; ref is a display label only (§5.3) and must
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
  warnings: Warning[];
}
