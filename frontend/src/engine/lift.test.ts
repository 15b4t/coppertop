import { describe, expect, it } from "vitest";
import { DragSession, snap, snapAngle } from "./lift";

describe("snap", () => {
  it("rounds to the nearest grid multiple", () => {
    expect(snap(10.03, 0.1)).toBeCloseTo(10.0);
    expect(snap(10.07, 0.1)).toBeCloseTo(10.1);
  });

  it("handles negative values symmetrically", () => {
    expect(snap(-10.03, 0.1)).toBeCloseTo(-10.0);
    expect(snap(-10.07, 0.1)).toBeCloseTo(-10.1);
  });

  it("passes through unchanged when disabled via gridSize <= 0", () => {
    expect(snap(10.037, 0)).toBe(10.037);
    expect(snap(10.037, -1)).toBe(10.037);
  });

  it("snaps to coarser grids", () => {
    expect(snap(1.24, 0.5)).toBeCloseTo(1.0);
    expect(snap(1.26, 0.5)).toBeCloseTo(1.5);
  });
});

describe("snapAngle", () => {
  it("snaps to 90 degree steps by default increments", () => {
    expect(snapAngle(44, 90)).toBe(0);
    expect(snapAngle(46, 90)).toBe(90);
    expect(snapAngle(-46, 90)).toBe(-90);
  });

  it("snaps to 45 degree steps", () => {
    expect(snapAngle(20, 45)).toBe(0);
    expect(snapAngle(30, 45)).toBe(45);
  });
});

describe("DragSession", () => {
  it("computes a snapped position from origin + delta", () => {
    const session = new DragSession(0.1, 90);
    const pos = session.computePosition({ x: 10, y: 20 }, { x: 5.03, y: -2.98 });
    expect(pos.x).toBeCloseTo(15.0);
    expect(pos.y).toBeCloseTo(17.0);
  });

  it("skips snapping when disabled (modifier key held, §4.4)", () => {
    const session = new DragSession(0.1, 90);
    const pos = session.computePosition({ x: 10, y: 20 }, { x: 5.037, y: -2.981 }, false);
    expect(pos.x).toBeCloseTo(15.037);
    expect(pos.y).toBeCloseTo(17.019);
  });

  it("computes a snapped angle from start + delta", () => {
    const session = new DragSession(0.1, 90);
    expect(session.computeAngle(0, 46)).toBe(90);
    expect(session.computeAngle(90, 44)).toBe(90);
  });

  it("supports a finer angle step", () => {
    const session = new DragSession(0.1, 15);
    expect(session.computeAngle(0, 7)).toBe(0);
    expect(session.computeAngle(0, 8)).toBe(15);
  });
});
