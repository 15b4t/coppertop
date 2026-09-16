import { describe, expect, it } from "vitest";
import { computeAlignedPositions, type AlignItem } from "./align";

function item(uuid: string, x: number, y: number, w: number, h: number): AlignItem {
  return { uuid, x, y, bbox: { minX: x, minY: y, maxX: x + w, maxY: y + h } };
}

describe("computeAlignedPositions", () => {
  it("returns nothing for fewer than 2 items", () => {
    expect(computeAlignedPositions([item("a", 0, 0, 1, 1)], "left")).toEqual([]);
    expect(computeAlignedPositions([], "left")).toEqual([]);
  });

  it("left: moves every item's bbox minX to the group's minimum minX", () => {
    const items = [item("a", 0, 0, 2, 2), item("b", 10, 5, 2, 2), item("c", -3, 8, 2, 2)];
    const result = computeAlignedPositions(items, "left");
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: -3, y: 0 });
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: -3, y: 5 });
    expect(result.find((r) => r.uuid === "c")).toEqual({ uuid: "c", x: -3, y: 8 }); // already leftmost, no-op delta
  });

  it("right: moves every item's bbox maxX to the group's maximum maxX", () => {
    const items = [item("a", 0, 0, 2, 2), item("b", 10, 5, 4, 2)];
    // a's maxX = 2, b's maxX = 14 -- target is 14.
    const result = computeAlignedPositions(items, "right");
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: 12, y: 0 });
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: 10, y: 5 });
  });

  it("top: moves every item's bbox minY to the group's minimum minY", () => {
    const items = [item("a", 0, 5, 2, 2), item("b", 0, -3, 2, 2)];
    const result = computeAlignedPositions(items, "top");
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: 0, y: -3 });
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: 0, y: -3 });
  });

  it("bottom: moves every item's bbox maxY to the group's maximum maxY", () => {
    const items = [item("a", 0, 0, 2, 2), item("b", 0, 10, 2, 4)];
    // a's maxY = 2, b's maxY = 14 -- target 14.
    const result = computeAlignedPositions(items, "bottom");
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: 0, y: 12 });
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: 0, y: 10 });
  });

  it("centerX: aligns every item's horizontal center to the group's overall bbox center", () => {
    // Group spans minX=0 (a) to maxX=12 (b, at x=10 width 2) -- overall center x = 6.
    const items = [item("a", 0, 0, 2, 2), item("b", 10, 0, 2, 2)];
    const result = computeAlignedPositions(items, "centerX");
    // a's own center is 1 -> needs +5 to reach 6.
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: 5, y: 0 });
    // b's own center is 11 -> needs -5 to reach 6.
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: 5, y: 0 });
  });

  it("centerY: aligns every item's vertical center to the group's overall bbox center", () => {
    const items = [item("a", 0, 0, 2, 2), item("b", 0, 10, 2, 2)];
    const result = computeAlignedPositions(items, "centerY");
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: 0, y: 5 });
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: 0, y: 5 });
  });

  it("distributeX: returns nothing for fewer than 3 items", () => {
    expect(computeAlignedPositions([item("a", 0, 0, 1, 1), item("b", 5, 0, 1, 1)], "distributeX")).toEqual([]);
  });

  it("distributeX: keeps the two outermost items fixed and equalizes gaps between the rest", () => {
    // Three 2-wide items at x=0, x=5, x=20 (minX 0, 5, 20; maxX 2, 7, 22).
    // Total span = 22 - 0 = 22; total width = 2+2+2=6; gap space = 16 / 2 gaps = 8 each.
    const items = [item("a", 0, 0, 2, 2), item("b", 5, 0, 2, 2), item("c", 20, 0, 2, 2)];
    const result = computeAlignedPositions(items, "distributeX");
    const a = result.find((r) => r.uuid === "a")!;
    const b = result.find((r) => r.uuid === "b")!;
    const c = result.find((r) => r.uuid === "c")!;
    expect(a).toEqual({ uuid: "a", x: 0, y: 0 }); // first stays put
    expect(c).toEqual({ uuid: "c", x: 20, y: 0 }); // last stays put
    // b's new minX should be a's maxX (2) + gap (8) = 10, so its new x is 10 (delta +5 from its old x=5).
    expect(b).toEqual({ uuid: "b", x: 10, y: 0 });
  });

  it("distributeY: equalizes vertical gaps the same way", () => {
    const items = [item("a", 0, 0, 2, 2), item("b", 0, 5, 2, 2), item("c", 0, 20, 2, 2)];
    const result = computeAlignedPositions(items, "distributeY");
    expect(result.find((r) => r.uuid === "a")).toEqual({ uuid: "a", x: 0, y: 0 });
    expect(result.find((r) => r.uuid === "c")).toEqual({ uuid: "c", x: 0, y: 20 });
    expect(result.find((r) => r.uuid === "b")).toEqual({ uuid: "b", x: 0, y: 10 });
  });
});
