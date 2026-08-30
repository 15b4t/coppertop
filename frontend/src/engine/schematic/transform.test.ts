import { describe, expect, it } from "vitest";
import { applyWorldTransform, pinEndpoint, symbolTransform } from "./transform";

describe("symbolTransform", () => {
  it("translates only when angle is 0 and not mirrored", () => {
    const t = symbolTransform({ x: 10, y: 20, angle: 0 });
    expect(t).toEqual({ x: 10, y: 20, rotation: 0, scaleX: 1, scaleY: 1 });
  });

  it("converts angle degrees to radians directly (KiCad/PixiJS convention: +x maps to +y)", () => {
    const t = symbolTransform({ x: 0, y: 0, angle: 90 });
    expect(t.rotation).toBeCloseTo(Math.PI / 2, 6);
    expect(t.scaleX).toBe(1);
    expect(t.scaleY).toBe(1);
  });

  it('mirror "y" flips X (scaleX=-1) and negates the angle', () => {
    const t = symbolTransform({ x: 0, y: 0, angle: 90, mirror: "y" });
    expect(t.scaleX).toBe(-1);
    expect(t.scaleY).toBe(1);
    expect(t.rotation).toBeCloseTo(-Math.PI / 2, 6);
  });

  it('mirror "x" flips Y (scaleY=-1) and negates the angle', () => {
    const t = symbolTransform({ x: 0, y: 0, angle: 90, mirror: "x" });
    expect(t.scaleX).toBe(1);
    expect(t.scaleY).toBe(-1);
    expect(t.rotation).toBeCloseTo(-Math.PI / 2, 6);
  });

  it("an unrecognized mirror value is treated as no mirror", () => {
    const t = symbolTransform({ x: 0, y: 0, angle: 45, mirror: "" });
    expect(t.scaleX).toBe(1);
    expect(t.scaleY).toBe(1);
    expect(t.rotation).toBeCloseTo((45 * Math.PI) / 180, 6);
  });
});

// Every case here is a real pin from backend/testdata/schematics/
// complex_hierarchy.kicad_sch / ampli_ht.kicad_sch, checked against its own
// symbol body's real rectangle edge -- not invented numbers. A prior draft
// of pinEndpoint negated the Y term and got angle 90/270 backwards (still
// correct for 0/180, since sin is 0 there); these cases exist specifically
// to catch that regressing again.
describe("pinEndpoint", () => {
  it("angle 0 extends toward the body in +X (ICL7660 CAP+ pin)", () => {
    const p = pinEndpoint({ x: -21.59, y: 6.35, angle: 0, length: 7.62 });
    expect(p.x).toBeCloseTo(-13.97, 6); // ICL7660's real body rectangle left edge
    expect(p.y).toBeCloseTo(6.35, 6);
  });

  it("angle 180 extends toward the body in -X (ICL7660 VOUT pin)", () => {
    const p = pinEndpoint({ x: 21.59, y: 3.81, angle: 180, length: 7.62 });
    expect(p.x).toBeCloseTo(13.97, 6); // ICL7660's real body rectangle right edge
    expect(p.y).toBeCloseTo(3.81, 6);
  });

  it("angle 90 extends toward the body in +Y (ICL7660 GND pin)", () => {
    const p = pinEndpoint({ x: -1.27, y: -16.51, angle: 90, length: 7.62 });
    expect(p.x).toBeCloseTo(-1.27, 6);
    expect(p.y).toBeCloseTo(-8.89, 6); // ICL7660's real body rectangle bottom edge
  });

  it("angle 270 extends toward the body in -Y (ampli_ht R_1_1 pin)", () => {
    const p = pinEndpoint({ x: 0, y: 3.81, angle: 270, length: 1.27 });
    expect(p.x).toBeCloseTo(0, 6);
    expect(p.y).toBeCloseTo(2.54, 6); // the real R_1_1 body rectangle's top edge
  });
});

describe("applyWorldTransform", () => {
  it("is the identity for an untransformed pose", () => {
    const t = symbolTransform({ x: 10, y: 20, angle: 0 });
    const p = applyWorldTransform({ x: 3, y: 4 }, t);
    expect(p.x).toBeCloseTo(13, 6);
    expect(p.y).toBeCloseTo(24, 6);
  });

  it("rotates a local point 90 degrees around the instance origin", () => {
    const t = symbolTransform({ x: 0, y: 0, angle: 90 });
    const p = applyWorldTransform({ x: 1, y: 0 }, t);
    // Same convention as symbolTransform's own rotation: +x maps to +y.
    expect(p.x).toBeCloseTo(0, 6);
    expect(p.y).toBeCloseTo(1, 6);
  });

  it("mirrors a local point before translating", () => {
    const t = symbolTransform({ x: 5, y: 5, angle: 0, mirror: "y" });
    const p = applyWorldTransform({ x: 2, y: 3 }, t);
    expect(p.x).toBeCloseTo(3, 6); // 5 + (-2)
    expect(p.y).toBeCloseTo(8, 6); // 5 + 3
  });
});
