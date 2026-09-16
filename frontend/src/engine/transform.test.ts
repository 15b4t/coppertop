import { describe, expect, it } from "vitest";
import { localAngleToWorld, localToWorld } from "./transform";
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
  it("translates only when angle is 0 and not flipped", () => {
    expect(localToWorld(fp(), { x: 1, y: 2 })).toEqual({ x: 11, y: 22 });
  });

  it("rotates 90 degrees (KiCad/PixiJS convention: +x maps to +y)", () => {
    const p = localToWorld(fp({ pos: [0, 0, 90] }), { x: 1, y: 0 });
    expect(p.x).toBeCloseTo(0, 6);
    expect(p.y).toBeCloseTo(1, 6);
  });

  it("mirrors local x when flipped, before rotation", () => {
    const notFlipped = localToWorld(fp({ pos: [0, 0, 0] }), { x: 5, y: 0 });
    const flipped = localToWorld(fp({ pos: [0, 0, 0], flipped: true }), { x: 5, y: 0 });
    expect(notFlipped).toEqual({ x: 5, y: 0 });
    expect(flipped).toEqual({ x: -5, y: 0 });
  });

  it("composes mirror then rotation then translation", () => {
    // Same composition as a container with scale.x=-1 and rotation=90deg:
    // local (1,0) -> mirror -> (-1,0) -> rotate 90 -> (0,-1) -> translate.
    const p = localToWorld(fp({ pos: [10, 20, 90], flipped: true }), { x: 1, y: 0 });
    expect(p.x).toBeCloseTo(10, 6);
    expect(p.y).toBeCloseTo(19, 6);
  });
});

describe("localAngleToWorld", () => {
  it("adds the footprint's own angle when not flipped", () => {
    expect(localAngleToWorld(fp({ pos: [0, 0, 30] }), 15)).toBe(45);
  });

  it("negates the local angle when flipped before adding the footprint's angle", () => {
    expect(localAngleToWorld(fp({ pos: [0, 0, 30], flipped: true }), 15)).toBe(15); // -15 + 30
  });
});
