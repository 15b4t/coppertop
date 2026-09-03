// Envelope send + ACK/NACK/RESYNC/SCHEMATIC_LOAD handling for the schematic
// editor's WebSocket connection -- mirrors ../protocol.ts's ProtocolClient
// exactly, against SchEnvelope/SchControlFrame instead of Envelope/
// ControlFrame (see shared/protocol.ts's own "two distinct types" doc
// comment for why). Unlike the PCB engine, there is no binary buffer
// stream to decode -- the whole schematic view model is one JSON
// SCHEMATIC_LOAD frame (schematic_router.go's own doc comment on why: this
// platform's own schematic NFR target, 200 symbols, doesn't need a binary
// buffer protocol the way PCB geometry counts do).
import type { SchAction, SchControlFrame, SchEnvelope, SchEnvelopeParams } from "../../shared/protocol";
import type { Schematic } from "../../ui/api";

export type ConnectionState = "disconnected" | "connecting" | "connected";

/** The subset of the WebSocket API this module needs -- lets tests inject
 * a fake instead of requiring a real socket (mirrors ../protocol.ts's
 * WebSocketLike exactly). */
export interface WebSocketLike {
  binaryType: string;
  onopen: ((ev: Event) => void) | null;
  onclose: ((ev: Event) => void) | null;
  onerror: ((ev: Event) => void) | null;
  onmessage: ((ev: MessageEvent) => void) | null;
  send(data: string): void;
  close(): void;
}

export interface SchematicLoadPayload {
  doc_version: number;
  schematic: Schematic;
  // last_command_id mirrors shared/protocol.ts's SchematicLoadFrame field of
  // the same name (migration 0009_command_id.sql, ISS-01) -- decoded here
  // for type completeness only; no client behavior reads it yet.
  last_command_id?: number;
}

export interface SchProtocolCallbacks {
  onSchematicLoad?(payload: SchematicLoadPayload): void;
  onControlFrame?(frame: SchControlFrame): void;
  onConnectionStateChanged?(state: ConnectionState): void;
}

function isSchematicLoad(frame: { type?: string }): frame is SchematicLoadPayload & { type: "SCHEMATIC_LOAD" } {
  return frame.type === "SCHEMATIC_LOAD";
}

function isLeaseFrame(frame: { type?: string }): frame is SchControlFrame & { type: "LEASE" } {
  return frame.type === "LEASE";
}

export class SchProtocolClient {
  private ws: WebSocketLike | null = null;
  private seq = 0;
  private readonly callbacks: SchProtocolCallbacks;
  private readonly wsFactory: (url: string) => WebSocketLike;
  // fenceToken (ISS-09) -- mirrors ../protocol.ts's ProtocolClient.fenceToken
  // exactly (see LeaseFrame.fence_token's doc comment, shared/protocol.ts).
  private fenceToken = 0;

  constructor(callbacks: SchProtocolCallbacks, wsFactory?: (url: string) => WebSocketLike) {
    this.callbacks = callbacks;
    this.wsFactory = wsFactory ?? ((url: string) => new WebSocket(url) as unknown as WebSocketLike);
  }

  connect(url: string): void {
    this.callbacks.onConnectionStateChanged?.("connecting");
    const ws = this.wsFactory(url);
    ws.binaryType = "arraybuffer";
    ws.onopen = () => this.callbacks.onConnectionStateChanged?.("connected");
    ws.onclose = () => this.callbacks.onConnectionStateChanged?.("disconnected");
    ws.onmessage = (ev) => this.handleMessage(ev.data as string);
    this.ws = ws;
  }

  disconnect(): void {
    this.ws?.close();
    this.ws = null;
  }

  private handleMessage(data: string): void {
    const frame = JSON.parse(data) as { type?: string };
    if (isSchematicLoad(frame)) {
      this.callbacks.onSchematicLoad?.(frame);
    } else {
      if (isLeaseFrame(frame)) {
        this.fenceToken = frame.fence_token ?? 0;
      }
      this.callbacks.onControlFrame?.(frame as SchControlFrame);
    }
  }

  /** Sends one command, assigning the next seq. Returns that seq so the
   * caller can match it against the eventual ACK/NACK for rollback. */
  send(action: SchAction, targetUuid: string | undefined, parameters: SchEnvelopeParams, docVersion: number): number {
    this.seq += 1;
    const env: SchEnvelope = {
      seq: this.seq,
      doc_version: docVersion,
      action,
      target_uuid: targetUuid,
      parameters,
      fence_token: this.fenceToken,
    };
    this.ws?.send(JSON.stringify(env));
    return this.seq;
  }

  /** Requests a fresh SCHEMATIC_LOAD on this same connection, without
   * touching the write lease at all (ws.SchematicRouter's own
   * HandleMessage doc comment explains why this exists instead of a
   * reconnect: a reconnect raced the old connection's lease release
   * against the new one's lease acquire, intermittently leaving the
   * client stuck read-only after its own successful mutation). */
  requestReload(): void {
    this.ws?.send(JSON.stringify({ type: "RELOAD" }));
  }
}
