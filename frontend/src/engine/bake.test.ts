import { describe, expect, it } from "vitest";
import { bakeFootprintMarkers, bakeTraces, bakeVias, parseTraces, parseVias } from "./bake";
import type { DecodedBuffer } from "./protocol";
import type { FootprintMeta } from "../shared/protocol";

function buffer(stride: number, values: number[]): DecodedBuffer {
  return { bufferId: 1, stride, elementCount: values.length / stride, values: new Float32Array(values) };
}

describe("parseTraces", () => {
  it("splits a stride-6 buffer into segments", () => {
    const segments = parseTraces(buffer(6, [0, 0, 1, 1, 0.25, 3, 2, 2, 3, 3, 0.5, 4]));
    expect(segments).toHaveLength(2);
    expect(segments[0]).toEqual({ x1: 0, y1: 0, x2: 1, y2: 1, width: 0.25, netId: 3 });
    expect(segments[1]).toEqual({ x1: 2, y1: 2, x2: 3, y2: 3, width: 0.5, netId: 4 });
  });

  it("rejects an unexpected stride", () => {
    expect(() => parseTraces(buffer(5, [1, 2, 3, 4, 5]))).toThrow(/stride/);
  });

  it("handles an empty buffer", () => {
    expect(parseTraces(buffer(6, []))).toEqual([]);
  });
});

describe("parseVias", () => {
  it("splits a stride-6 buffer into vias", () => {
    // float32 round-trip: values are only approximately equal, matching
    // the geometry buffers' own display-precision-only contract (§6.5).
    const [via] = parseVias(buffer(6, [10, 20, 0.8, 0.4, 3, 8]));
    expect(via.x).toBeCloseTo(10);
    expect(via.y).toBeCloseTo(20);
    expect(via.diameter).toBeCloseTo(0.8);
    expect(via.drill).toBeCloseTo(0.4);
    expect(via.netId).toBe(3);
    expect(via.layerMask).toBe(8);
  });
});

describe("bake* smoke tests", () => {
  it("bakeTraces builds a Graphics without throwing", () => {
    const g = bakeTraces(parseTraces(buffer(6, [0, 0, 1, 1, 0.25, 0])));
    expect(g).toBeDefined();
  });

  it("bakeVias builds a Graphics without throwing", () => {
    const g = bakeVias(parseVias(buffer(6, [1, 1, 0.5, 0.2, 0, 8])));
    expect(g).toBeDefined();
  });

  it("bakeFootprintMarkers builds a Graphics without throwing", () => {
    const fp: FootprintMeta = {
      uuid: "u1",
      ref: "R1",
      value: "10k",
      layer: "F.Cu",
      flipped: false,
      pos: [1, 2, 0],
      bbox: [0, 0, 0, 0],
      pad_range: [0, 0],
      silk_range: [0, 0],
      pad_numbers: [],
      texts: [],
    };
    const g = bakeFootprintMarkers([fp]);
    expect(g).toBeDefined();
  });
});
