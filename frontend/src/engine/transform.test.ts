import { describe, expect, it } from "vitest";
import { localToWorld, rotateCcw } from "./transform";
import type { FootprintMeta } from "../shared/protocol";

function fp(overrides: Partial<FootprintMeta> = {}): FootprintMeta {
  return {
    uuid: "u",
    ref: "R1",
    value: "",
    layer: "F.Cu",
    flipped: false,
    pos: [10, 20, 0],
    bbox: [0, 0, 0, 0],
    pad_range: [0, 0],
    silk_range: [0, 0],
    courtyard_range: [0, 0],
    pad_numbers: [],
    texts: [],
    locked: false,
    ...overrides,
  };
}

describe("localToWorld", () => {
  it("translates only when angle is 0", () => {
    expect(localToWorld(fp(), { x: 1, y: 2 })).toEqual({ x: 11, y: 22 });
  });

  it("rotates CCW on screen: at 90 degrees +x maps to -y (Y axis down)", () => {
    const p = localToWorld(fp({ pos: [0, 0, 90] }), { x: 1, y: 0 });
    expect(p.x).toBeCloseTo(0, 6);
    expect(p.y).toBeCloseTo(-1, 6);
  });

  it("matches kicad-cli's drill hole for a real 90 degree through-hole pad", () => {
    // cynthion.kicad_pcb: footprint (at 150.525 87.5 90), pad (at 2.5 0).
    // `kicad-cli pcb export drill` puts that hole at (150.525, 85.0).
    const p = localToWorld(fp({ pos: [150.525, 87.5, 90] }), { x: 2.5, y: 0 });
    expect(p.x).toBeCloseTo(150.525, 6);
    expect(p.y).toBeCloseTo(85, 6);
  });

  it("does not mirror a back-side footprint's already-flipped coordinates", () => {
    // blemoisture.kicad_pcb: B.Cu footprint (at 85.56 93.4) with a pad at
    // local (2.54, 0): kicad-cli's drill hole is at x = 88.1, not 83.02.
    const p = localToWorld(fp({ pos: [85.56, 93.4, 0], flipped: true, layer: "B.Cu" }), { x: 2.54, y: 0 });
    expect(p.x).toBeCloseTo(88.1, 6);
    expect(p.y).toBeCloseTo(93.4, 6);
  });
});

describe("rotateCcw", () => {
  it("is the identity at 0 and a full turn", () => {
    expect(rotateCcw({ x: 3, y: 4 }, 0)).toEqual({ x: 3, y: 4 });
    const p = rotateCcw({ x: 3, y: 4 }, 360);
    expect(p.x).toBeCloseTo(3, 6);
    expect(p.y).toBeCloseTo(4, 6);
  });

  it("rotates by 180 degrees to the point opposite the origin", () => {
    const p = rotateCcw({ x: 1, y: 2 }, 180);
    expect(p.x).toBeCloseTo(-1, 6);
    expect(p.y).toBeCloseTo(-2, 6);
  });
});
