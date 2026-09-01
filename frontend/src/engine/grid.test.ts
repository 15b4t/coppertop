import { describe, expect, it } from "vitest";
import { pickGridSpacingMm, positiveMod } from "./grid";

describe("pickGridSpacingMm", () => {
  it("uses the base spacing when it already lands in range", () => {
    // 0.1mm * 150 px/mm = 15px, within the default [12, 80] window.
    expect(pickGridSpacingMm(150, 0.1)).toBeCloseTo(0.1);
  });

  it("coarsens when the base spacing would render too dense", () => {
    // Zoomed way out: 0.1mm would be 0.5px -- far too dense. Should step up
    // through the 1-2-5 sequence until on-screen spacing clears minPx.
    const spacing = pickGridSpacingMm(5, 0.1, 12, 80);
    expect(spacing * 5).toBeGreaterThanOrEqual(12);
    expect(spacing * 5).toBeLessThanOrEqual(80);
  });

  it("never goes finer than the base grid even when zoomed in far", () => {
    expect(pickGridSpacingMm(10000, 0.1)).toBe(0.1);
  });

  it("returns every displayed spacing as an exact multiple of the base grid", () => {
    for (const scale of [0.5, 3, 20, 150, 1200, 9000]) {
      const spacing = pickGridSpacingMm(scale, 0.1);
      const ratio = spacing / 0.1;
      expect(Math.round(ratio)).toBeCloseTo(ratio, 6);
    }
  });

  it("falls back to baseMm for a non-positive scale", () => {
    expect(pickGridSpacingMm(0, 0.1)).toBe(0.1);
    expect(pickGridSpacingMm(-5, 0.1)).toBe(0.1);
  });
});

describe("positiveMod", () => {
  it("matches plain % for positive values", () => {
    expect(positiveMod(7, 3)).toBe(1);
  });

  it("stays positive for negative values, unlike JS's %", () => {
    expect(positiveMod(-1, 5)).toBe(4);
    expect(positiveMod(-7, 3)).toBe(2);
  });

  it("returns 0 for a non-positive modulus", () => {
    expect(positiveMod(5, 0)).toBe(0);
    expect(positiveMod(5, -3)).toBe(0);
  });
});
