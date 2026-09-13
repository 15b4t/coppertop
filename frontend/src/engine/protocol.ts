// Envelope send + ACK/NACK/RESYNC/BOARD_LOAD handling for the engine's
// WebSocket connection (docs/architecture/session-and-protocol.md's
// envelope/NACK sections). Wire types live in
// src/shared/protocol.ts; this module owns the actual socket, the seq
// counter, and decoding both JSON control frames and binary geometry
// buffers.
import type {
  Action,
  BoardLoadMeta,
  ControlFrame,
  Envelope,
  EnvelopeParams,
} from "../shared/protocol";

function isLeaseFrame(frame: { type?: string }): frame is ControlFrame & { type: "LEASE" } {
  return frame.type === "LEASE";
}

export interface DecodedBuffer {
  bufferId: number;
  elementCount: number;
  stride: number;
  values: Float32Array;
}

/**
 * Parses one binary geometry frame: a 12-byte little-endian header
 * (buffer_id, element_count, stride, all uint32) followed by that many
 * stride*element_count float32 values.
 */
export function decodeBuffer(data: ArrayBuffer): DecodedBuffer {
  const header = new DataView(data, 0, 12);
  return {
    bufferId: header.getUint32(0, true),
    elementCount: header.getUint32(4, true),
    stride: header.getUint32(8, true),
    values: new Float32Array(data.slice(12)),
  };
}

/** Serializes a client -> server command frame. */
export function encodeEnvelope(env: Envelope): string {
  return JSON.stringify(env);
}

type BoardLoadEndFrame = { type: "BOARD_LOAD_END"; doc_version: number };

function isBoardLoadMeta(frame: { type?: string }): frame is BoardLoadMeta {
  return frame.type === "BOARD_LOAD_META";
}

function isBoardLoadEnd(frame: { type?: string }): frame is BoardLoadEndFrame {
  return frame.type === "BOARD_LOAD_END";
}

export type ConnectionState = "disconnected" | "connecting" | "connected";

/** The subset of the WebSocket API this module needs -- lets tests inject
 * a fake instead of requiring a real socket. */
export interface WebSocketLike {
  binaryType: string;
  onopen: ((ev: Event) => void) | null;
  onclose: ((ev: Event) => void) | null;
  onerror: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  send(data: string): void;
  close(): void;
}

export interface ProtocolCallbacks {
  onBoardLoadMeta?(meta: BoardLoadMeta): void;
  onBuffer?(buf: DecodedBuffer): void;
  onBoardLoadEnd?(docVersion: number): void;
  onControlFrame?(frame: ControlFrame): void;
  onConnectionStateChanged?(state: ConnectionState): void;
}

/**
 * ProtocolClient owns one WS connection's protocol handling: sending
 * envelopes with a monotonic seq, and routing inbound frames to the
 * right callback -- BOARD_LOAD_META/binary buffers/BOARD_LOAD_END during
 * hydrate, control frames (ACK/NACK/PATCH/RESYNC/ERROR/LEASE/SAVED) after.
 */
export class ProtocolClient {
  private ws: WebSocketLike | null = null;
  private seq = 0;
  private readonly callbacks: ProtocolCallbacks;
  private readonly wsFactory: (url: string) => WebSocketLike;
  // fenceToken (ISS-09) caches the most recent LEASE frame's own token
  // (LeaseFrame.fence_token), echoed on every send() thereafter so the
  // server can reject a mutation from a connection it's since fenced out --
  // see LeaseFrame.fence_token's doc comment (src/shared/protocol.ts). 0
  // until the first LEASE frame arrives, matching the wire default for a
  // project that has never had more than one write-lease holder.
  private fenceToken = 0;

  constructor(callbacks: ProtocolCallbacks, wsFactory?: (url: string) => WebSocketLike) {
    this.callbacks = callbacks;
    this.wsFactory =
      wsFactory ??
      ((url: string) => new WebSocket(url) as unknown as WebSocketLike);
  }

  connect(url: string): void {
    this.callbacks.onConnectionStateChanged?.("connecting");
    const ws = this.wsFactory(url);
    ws.binaryType = "arraybuffer";
    ws.onopen = () => this.callbacks.onConnectionStateChanged?.("connected");
    ws.onclose = () => this.callbacks.onConnectionStateChanged?.("disconnected");
    ws.onmessage = (ev) => this.handleMessage(ev.data as string | ArrayBuffer);
    this.ws = ws;
  }

  disconnect(): void {
    this.ws?.close();
    this.ws = null;
  }

  private handleMessage(data: string | ArrayBuffer): void {
    if (data instanceof ArrayBuffer) {
      this.callbacks.onBuffer?.(decodeBuffer(data));
      return;
    }

    const frame = JSON.parse(data) as { type?: string };
    if (isBoardLoadMeta(frame)) {
      this.callbacks.onBoardLoadMeta?.(frame);
    } else if (isBoardLoadEnd(frame)) {
      this.callbacks.onBoardLoadEnd?.(frame.doc_version);
    } else {
      if (isLeaseFrame(frame)) {
        this.fenceToken = frame.fence_token ?? 0;
      }
      this.callbacks.onControlFrame?.(frame as ControlFrame);
    }
  }

  /** Sends one command, assigning the next seq. Returns that seq so the
   * caller can match it against the eventual ACK/NACK for rollback. */
  send(action: Action, targetUuid: string | undefined, parameters: EnvelopeParams, docVersion: number): number {
    this.seq += 1;
    const env: Envelope = {
      seq: this.seq,
      doc_version: docVersion,
      action,
      target_uuid: targetUuid,
      parameters,
      fence_token: this.fenceToken,
    };
    this.ws?.send(encodeEnvelope(env));
    return this.seq;
  }

  /** Requests a fresh BOARD_LOAD on this same connection, without touching
   * the write lease or resetting the seq counter (ws.SessionRouter's own
   * HandleMessage doc comment explains why this exists instead of a
   * reconnect: a reconnect hands out a brand-new ProtocolClient whose seq
   * counter restarts at 1, colliding with session_commands' (project_id,
   * seq) primary key against a seq the very mutation that triggered the
   * reload already logged -- caught by real browser verification: drawing
   * a zone right after placing a footprint NACK'd "invalid_params" with a
   * raw Postgres unique-violation as its detail, every time). Mirrors
   * ./schematic/protocol.ts's own requestReload exactly. */
  requestReload(): void {
    this.ws?.send(JSON.stringify({ type: "RELOAD" }));
  }
}
