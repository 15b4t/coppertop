import { describe, expect, it } from "vitest";
import { pointBBox, symbolWorldBBox, wireBBox } from "./hitbbox";
import type { SchSymbolDef } from "../../ui/api";

describe("pointBBox", () => {
  it("builds a square box around the point", () => {
    const b = pointBBox(10, 20, 2);
    expect(b).toEqual({ minX: 8, minY: 18, maxX: 12, maxY: 22 });
  });
});

describe("wireBBox", () => {
  it("envelopes both endpoints regardless of direction, plus padding", () => {
    const b = wireBBox(5, 10, 1, 2);
    expect(b.minX).toBeLessThan(1);
    expect(b.maxX).toBeGreaterThan(5);
    expect(b.minY).toBeLessThan(2);
    expect(b.maxY).toBeGreaterThan(10);
  });
});

describe("symbolWorldBBox", () => {
  const rDef: SchSymbolDef = {
    lib_id: "Device:R",
    rectangles: [{ unit: 1, x1: -1, y1: -2.5, x2: 1, y2: 2.5, stroke_width: 0.25, stroke_type: "default", fill_type: "none" }],
    pins: [
      { unit: 1, electrical_type: "passive", graphic_style: "line", x: 0, y: 3.81, angle: 270, length: 1.27, name: "~", number: "1" },
      { unit: 1, electrical_type: "passive", graphic_style: "line", x: 0, y: -3.81, angle: 90, length: 1.27, name: "~", number: "2" },
    ],
  };

  it("computes a real bbox from body + pin graphics at the origin", () => {
    const bbox = symbolWorldBBox({ x: 0, y: 0, angle: 0, unit: 1 }, rDef);
    // Pin 1 extends to y=3.81-1.27=2.54 (toward body), pin 2 to y=-2.54;
    // rectangle spans y in [-2.5, 2.5] -- the union should reach at least
    // the pin extremes on the Y axis and the rectangle's X extent.
    expect(bbox.maxY).toBeGreaterThanOrEqual(2.5);
    expect(bbox.minY).toBeLessThanOrEqual(-2.5);
    expect(bbox.maxX).toBeGreaterThanOrEqual(1);
    expect(bbox.minX).toBeLessThanOrEqual(-1);
  });

  it("translates with the instance's own placement position", () => {
    const atOrigin = symbolWorldBBox({ x: 0, y: 0, angle: 0, unit: 1 }, rDef);
    const shifted = symbolWorldBBox({ x: 100, y: 200, angle: 0, unit: 1 }, rDef);
    expect(shifted.minX).toBeCloseTo(atOrigin.minX + 100, 6);
    expect(shifted.minY).toBeCloseTo(atOrigin.minY + 200, 6);
  });

  it("only includes a unit-specific shape when it matches the instance's own unit", () => {
    const twoUnitDef: SchSymbolDef = {
      lib_id: "Test:Dual",
      rectangles: [
        { unit: 1, x1: -1, y1: -1, x2: 1, y2: 1, stroke_width: 0.1, stroke_type: "default", fill_type: "none" },
        { unit: 2, x1: -50, y1: -50, x2: 50, y2: 50, stroke_width: 0.1, stroke_type: "default", fill_type: "none" },
      ],
    };
    const bboxUnit1 = symbolWorldBBox({ x: 0, y: 0, angle: 0, unit: 1 }, twoUnitDef);
    expect(bboxUnit1.maxX).toBeLessThan(10); // unit 2's huge rectangle must not leak in
  });

  it("falls back to a small box around the origin when no graphics resolve", () => {
    const bbox = symbolWorldBBox({ x: 5, y: 5, angle: 0, unit: 1 }, { lib_id: "Unresolved:X" });
    expect(bbox.minX).toBeLessThan(5);
    expect(bbox.maxX).toBeGreaterThan(5);
  });
});
