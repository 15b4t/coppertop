// Wire contracts shared between src/engine and src/ui. Mirrors the Go
// structs in backend/internal/ws/envelope.go and backend/internal/view/board.go.
// See docs/architecture_phase_01.md §6. Changing any of these requires the
// Go encoder, this file, and a test to change together (CLAUDE.md "Protocol
// changes").

// --- Client -> server commands (§6.5) ---

export type Action =
  | "MOVE_COMPONENT"
  | "ROTATE_COMPONENT"
  | "FLIP_COMPONENT"
  | "UNDO"
  | "REDO";

export interface MoveComponentParams {
  x: number;
  y: number;
}

export interface RotateComponentParams {
  angle: number;
}

export type EnvelopeParams =
  | MoveComponentParams
  | RotateComponentParams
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
