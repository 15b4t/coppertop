import { describe, expect, it } from "vitest";
import { intersects, SpatialGrid, type HitTestEntry } from "./hittest";

function entry(uuid: string, bbox: HitTestEntry["bbox"], layerOrder = 0): HitTestEntry {
  return { uuid, bbox, layerOrder };
}

describe("SpatialGrid", () => {
  it("finds a footprint whose bbox contains the point", () => {
    const grid = new SpatialGrid([entry("a", { minX: 0, minY: 0, maxX: 2, maxY: 2 })]);
    expect(grid.hitTest(1, 1)?.uuid).toBe("a");
  });

  it("returns null when nothing is at the point", () => {
    const grid = new SpatialGrid([entry("a", { minX: 0, minY: 0, maxX: 2, maxY: 2 })]);
    expect(grid.hitTest(50, 50)).toBeNull();
  });

  it("resolves overlapping candidates to the smallest area", () => {
    const grid = new SpatialGrid([
      entry("big", { minX: 0, minY: 0, maxX: 10, maxY: 10 }),
      entry("small", { minX: 4, minY: 4, maxX: 6, maxY: 6 }),
    ]);
    expect(grid.hitTest(5, 5)?.uuid).toBe("small");
  });

  it("resolves an equal-area tie to the top-most layer", () => {
    const grid = new SpatialGrid([
      entry("bottom", { minX: 0, minY: 0, maxX: 4, maxY: 4 }, 0),
      entry("top", { minX: 0, minY: 0, maxX: 4, maxY: 4 }, 1),
    ]);
    expect(grid.hitTest(2, 2)?.uuid).toBe("top");
  });

  it("finds entries spanning multiple buckets near a bucket boundary", () => {
    const grid = new SpatialGrid(
      [entry("spans", { minX: 4, minY: 4, maxX: 6, maxY: 6 })],
      5, // bucket size 5: this bbox straddles buckets (0,0) and (1,1)
    );
    expect(grid.hitTest(4.5, 4.5)?.uuid).toBe("spans");
    expect(grid.hitTest(5.5, 5.5)?.uuid).toBe("spans");
  });

  it("handles an empty grid", () => {
    const grid = new SpatialGrid([]);
    expect(grid.hitTest(0, 0)).toBeNull();
  });
});

// intersects is the marquee (box) select building block (engine.ts's
// resolveMarquee): every hit-test entry whose bbox intersects the drag
// rectangle gets selected.
describe("intersects", () => {
  it("is true for overlapping boxes", () => {
    expect(intersects({ minX: 0, minY: 0, maxX: 4, maxY: 4 }, { minX: 2, minY: 2, maxX: 6, maxY: 6 })).toBe(true);
  });

  it("is true when one box fully contains the other", () => {
    expect(intersects({ minX: 0, minY: 0, maxX: 10, maxY: 10 }, { minX: 2, minY: 2, maxX: 3, maxY: 3 })).toBe(true);
  });

  it("is true for boxes that only touch at an edge", () => {
    expect(intersects({ minX: 0, minY: 0, maxX: 2, maxY: 2 }, { minX: 2, minY: 0, maxX: 4, maxY: 2 })).toBe(true);
  });

  it("is false for disjoint boxes", () => {
    expect(intersects({ minX: 0, minY: 0, maxX: 2, maxY: 2 }, { minX: 10, minY: 10, maxX: 12, maxY: 12 })).toBe(false);
  });
});
