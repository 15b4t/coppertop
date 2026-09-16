import { describe, expect, it } from "vitest";
import { checkAnnularWidth, checkMirroredText, checkThroughHolePadWithoutHole } from "./pcbLiveChecks";
import type { FootprintMeta } from "../shared/protocol";
import type { Pad } from "./bake";

function makeFootprint(overrides: Partial<FootprintMeta> = {}): FootprintMeta {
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
    pad_numbers: [],
    texts: [],
    locked: false,
    ...overrides,
  };
}

function makePad(overrides: Partial<Pad> = {}): Pad {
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

describe("checkMirroredText", () => {
  it("flags front-side text that is mirrored", () => {
    const fp = makeFootprint({ texts: [{ text: "R1", at: [0, 0, 0], height: 1, thickness: 0.1, layer: "F.SilkS", mirror: true }] });
    const v = checkMirroredText([fp]);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(1);
  });

  it("flags back-side text that is not mirrored", () => {
    const fp = makeFootprint({ texts: [{ text: "R1", at: [0, 0, 0], height: 1, thickness: 0.1, layer: "B.SilkS", mirror: false }] });
    const v = checkMirroredText([fp]);
    expect(v).not.toBeNull();
  });

  it("does not flag correctly-mirrored text either side", () => {
    const fp = makeFootprint({
      texts: [
        { text: "R1", at: [0, 0, 0], height: 1, thickness: 0.1, layer: "F.SilkS", mirror: false },
        { text: "R1", at: [0, 0, 0], height: 1, thickness: 0.1, layer: "B.SilkS", mirror: true },
      ],
    });
    expect(checkMirroredText([fp])).toBeNull();
  });
});

describe("checkThroughHolePadWithoutHole", () => {
  it("flags a THT pad (layerMask 8) with no drill", () => {
    const fp = makeFootprint({ pad_range: [0, 1] });
    const pads = [makePad({ layerMask: 8, drillD: 0 })];
    const v = checkThroughHolePadWithoutHole([fp], pads);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(1);
  });

  it("does not flag a THT pad that has a drill", () => {
    const fp = makeFootprint({ pad_range: [0, 1] });
    const pads = [makePad({ layerMask: 8, drillD: 0.3 })];
    expect(checkThroughHolePadWithoutHole([fp], pads)).toBeNull();
  });

  it("does not flag a plain SMD pad (layerMask 1) with no drill", () => {
    const fp = makeFootprint({ pad_range: [0, 1] });
    const pads = [makePad({ layerMask: 1, drillD: 0 })];
    expect(checkThroughHolePadWithoutHole([fp], pads)).toBeNull();
  });
});

describe("checkAnnularWidth", () => {
  it("flags a circular pad with a too-thin annular ring", () => {
    const fp = makeFootprint({ pad_range: [0, 1] });
    // sizeW 0.5, drillD 0.4 -> annular width 0.05mm, below the 0.13mm minimum.
    const pads = [makePad({ shape: 2, sizeW: 0.5, drillD: 0.4 })];
    const v = checkAnnularWidth([fp], pads);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(1);
  });

  it("does not flag a pad with a healthy annular ring", () => {
    const fp = makeFootprint({ pad_range: [0, 1] });
    // sizeW 1.0, drillD 0.4 -> annular width 0.3mm, comfortably above minimum.
    const pads = [makePad({ shape: 2, sizeW: 1.0, drillD: 0.4 })];
    expect(checkAnnularWidth([fp], pads)).toBeNull();
  });

  it("skips non-circular pads and pads with no drill", () => {
    const fp = makeFootprint({ pad_range: [0, 2] });
    const pads = [makePad({ shape: 1, sizeW: 0.1, drillD: 0.4 }), makePad({ shape: 2, sizeW: 0.5, drillD: 0 })];
    expect(checkAnnularWidth([fp], pads)).toBeNull();
  });
});
