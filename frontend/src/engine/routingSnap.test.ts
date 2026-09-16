import { describe, expect, it } from "vitest";
import { findSnapCandidate } from "./routingSnap";
import type { FootprintMeta } from "../shared/protocol";
import type { Pad, Segment, Via } from "./bake";

function footprint(overrides: Partial<FootprintMeta> = {}): FootprintMeta {
  return {
    uuid: "fp-1",
    ref: "R1",
    value: "10k",
    layer: "F.Cu",
    flipped: false,
    pos: [10, 10, 0],
    bbox: [0, 0, 1, 1],
    pad_range: [0, 0],
    silk_range: [0, 0],
    courtyard_range: [0, 0],
    pad_numbers: [],
    texts: [],
    locked: false,
    ...overrides,
  };
}

function pad(overrides: Partial<Pad> = {}): Pad {
  return {
    localX: 0,
    localY: 0,
    sizeW: 1,
    sizeH: 1,
    shape: 2,
    localAngle: 0,
    netId: 1,
    drillD: 0,
    drillOffX: 0,
    drillOffY: 0,
    layerMask: 1,
    rrRatio: 0,
    ...overrides,
  };
}

function segment(overrides: Partial<Segment> = {}): Segment {
  return { x1: 0, y1: 0, x2: 5, y2: 0, width: 0.25, netId: 2, layerMask: 1, uuid: "seg-1", ...overrides };
}

function via(overrides: Partial<Via> = {}): Via {
  return { x: 0, y: 0, diameter: 0.6, drill: 0.3, netId: 3, layerMask: 8, uuid: "via-1", ...overrides };
}

describe("findSnapCandidate", () => {
  it("returns null when nothing is within radius", () => {
    const fp = footprint({ pad_range: [0, 1] });
    const pads = [pad()];
    expect(findSnapCandidate(100, 100, 0.3, [fp], pads, [], [])).toBeNull();
  });

  it("snaps to a pad center and inherits its net", () => {
    const fp = footprint({ pos: [10, 10, 0], pad_range: [0, 1] });
    const pads = [pad({ localX: 0, localY: 0, netId: 7 })];
    const result = findSnapCandidate(10.1, 10.1, 0.3, [fp], pads, [], []);
    expect(result).toEqual({ x: 10, y: 10, netId: 7 });
  });

  it("snaps to a trace endpoint and inherits its net", () => {
    const seg = segment({ x1: 20, y1: 20, x2: 25, y2: 20, netId: 5 });
    const result = findSnapCandidate(20.2, 20, 0.3, [], [], [seg], []);
    expect(result).toEqual({ x: 20, y: 20, netId: 5 });
  });

  it("snaps to a via center and inherits its net", () => {
    const v = via({ x: 30, y: 30, netId: 9 });
    const result = findSnapCandidate(30.1, 29.9, 0.3, [], [], [], [v]);
    expect(result).toEqual({ x: 30, y: 30, netId: 9 });
  });

  it("picks the nearest candidate when several are within radius", () => {
    const near = segment({ x1: 0, y1: 0, x2: 0, y2: 0, netId: 1, uuid: "near" });
    const far = segment({ x1: 0.25, y1: 0, x2: 0.25, y2: 0, netId: 2, uuid: "far" });
    const result = findSnapCandidate(0.05, 0, 0.3, [], [], [near, far], []);
    expect(result).toEqual({ x: 0, y: 0, netId: 1 });
  });

  it("snaps to an unrouted pad but doesn't invent a net (stays 0)", () => {
    const fp = footprint({ pos: [0, 0, 0], pad_range: [0, 1] });
    const pads = [pad({ localX: 0, localY: 0, netId: 0 })];
    const result = findSnapCandidate(0.05, 0, 0.3, [fp], pads, [], []);
    expect(result).toEqual({ x: 0, y: 0, netId: 0 });
  });
});
