import { describe, expect, it, vi } from "vitest";
import { decodeBuffer, encodeEnvelope, ProtocolClient, type WebSocketLike } from "./protocol";
import type { Envelope } from "../shared/protocol";

function encodedBuffer(bufferId: number, stride: number, values: number[]): ArrayBuffer {
  const buf = new ArrayBuffer(12 + values.length * 4);
  const header = new DataView(buf, 0, 12);
  header.setUint32(0, bufferId, true);
  header.setUint32(4, values.length / stride, true);
  header.setUint32(8, stride, true);
  new Float32Array(buf, 12).set(values);
  return buf;
}

describe("decodeBuffer", () => {
  it("parses the 12-byte header and float32 payload", () => {
    const buf = encodedBuffer(3, 6, [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
    const decoded = decodeBuffer(buf);
    expect(decoded.bufferId).toBe(3);
    expect(decoded.stride).toBe(6);
    expect(decoded.elementCount).toBe(2);
    expect(Array.from(decoded.values)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
  });
});

describe("encodeEnvelope", () => {
  it("serializes to the exact wire shape (§6.5)", () => {
    const env: Envelope = {
      seq: 1,
      doc_version: 0,
      action: "MOVE_COMPONENT",
      target_uuid: "abc",
      parameters: { x: 1.5, y: 2.5 },
    };
    const json = JSON.parse(encodeEnvelope(env));
    expect(json).toEqual({
      seq: 1,
      doc_version: 0,
      action: "MOVE_COMPONENT",
      target_uuid: "abc",
      parameters: { x: 1.5, y: 2.5 },
    });
  });
});

class FakeSocket implements WebSocketLike {
  binaryType = "";
  onopen: ((ev: Event) => void) | null = null;
  onclose: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  onmessage: ((ev: MessageEvent) => void) | null = null;
  sent: string[] = [];

  send(data: string): void {
    this.sent.push(data);
  }

  close(): void {
    this.onclose?.(new Event("close"));
  }

  emitMessage(data: string | ArrayBuffer): void {
    this.onmessage?.({ data } as MessageEvent);
  }

  emitOpen(): void {
    this.onopen?.(new Event("open"));
  }
}

describe("ProtocolClient", () => {
  it("routes BOARD_LOAD_META, binary buffers, and BOARD_LOAD_END in order", () => {
    let socket!: FakeSocket;
    const onBoardLoadMeta = vi.fn();
    const onBuffer = vi.fn();
    const onBoardLoadEnd = vi.fn();
    const onConnectionStateChanged = vi.fn();

    const client = new ProtocolClient(
      { onBoardLoadMeta, onBuffer, onBoardLoadEnd, onConnectionStateChanged },
      (_url) => {
        socket = new FakeSocket();
        return socket;
      },
    );

    client.connect("ws://example/ws/projects/1");
    expect(onConnectionStateChanged).toHaveBeenCalledWith("connecting");

    socket.emitOpen();
    expect(onConnectionStateChanged).toHaveBeenCalledWith("connected");

    socket.emitMessage(JSON.stringify({ type: "BOARD_LOAD_META", protocol_version: 2 }));
    expect(onBoardLoadMeta).toHaveBeenCalledWith(
      expect.objectContaining({ type: "BOARD_LOAD_META" }),
    );

    socket.emitMessage(encodedBuffer(1, 6, [1, 2, 3, 4, 5, 6]));
    expect(onBuffer).toHaveBeenCalledWith(
      expect.objectContaining({ bufferId: 1, stride: 6, elementCount: 1 }),
    );

    socket.emitMessage(JSON.stringify({ type: "BOARD_LOAD_END", doc_version: 5 }));
    expect(onBoardLoadEnd).toHaveBeenCalledWith(5);
  });

  it("routes ACK/NACK/PATCH/RESYNC/LEASE/SAVED/ERROR as control frames", () => {
    let socket!: FakeSocket;
    const onControlFrame = vi.fn();
    const client = new ProtocolClient({ onControlFrame }, (_url) => {
      socket = new FakeSocket();
      return socket;
    });
    client.connect("ws://example");

    socket.emitMessage(JSON.stringify({ type: "ACK", seq: 1, doc_version: 1 }));
    expect(onControlFrame).toHaveBeenCalledWith({ type: "ACK", seq: 1, doc_version: 1 });
  });

  it("assigns a monotonically increasing seq per send", () => {
    let socket!: FakeSocket;
    const client = new ProtocolClient({}, (_url) => {
      socket = new FakeSocket();
      return socket;
    });
    client.connect("ws://example");

    const seq1 = client.send("MOVE_COMPONENT", "uuid-1", { x: 1, y: 1 }, 0);
    const seq2 = client.send("ROTATE_COMPONENT", "uuid-1", { angle: 90 }, 1);

    expect(seq1).toBe(1);
    expect(seq2).toBe(2);
    expect(JSON.parse(socket.sent[0])).toMatchObject({ seq: 1, action: "MOVE_COMPONENT" });
    expect(JSON.parse(socket.sent[1])).toMatchObject({ seq: 2, action: "ROTATE_COMPONENT" });
  });

  it("caches the fence_token from a LEASE frame and echoes it on every send (ISS-09)", () => {
    let socket!: FakeSocket;
    const onControlFrame = vi.fn();
    const client = new ProtocolClient({ onControlFrame }, (_url) => {
      socket = new FakeSocket();
      return socket;
    });
    client.connect("ws://example");

    // Before any LEASE frame, fence_token defaults to 0 (the wire default
    // for a project that has never had more than one write-lease holder).
    client.send("MOVE_COMPONENT", "uuid-1", { x: 1, y: 1 }, 0);
    expect(JSON.parse(socket.sent[0])).toMatchObject({ fence_token: 0 });

    socket.emitMessage(
      JSON.stringify({ type: "LEASE", write_access: true, fence_token: 7 }),
    );
    expect(onControlFrame).toHaveBeenCalledWith(
      expect.objectContaining({ type: "LEASE", fence_token: 7 }),
    );

    client.send("ROTATE_COMPONENT", "uuid-1", { angle: 90 }, 1);
    expect(JSON.parse(socket.sent[1])).toMatchObject({ fence_token: 7 });
  });

  it("disconnect closes the socket and reports disconnected", () => {
    let socket!: FakeSocket;
    const onConnectionStateChanged = vi.fn();
    const client = new ProtocolClient({ onConnectionStateChanged }, (_url) => {
      socket = new FakeSocket();
      return socket;
    });
    client.connect("ws://example");
    client.disconnect();
    expect(onConnectionStateChanged).toHaveBeenCalledWith("disconnected");
  });
});
