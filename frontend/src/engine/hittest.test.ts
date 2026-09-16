import { describe, expect, it } from "vitest";
import { filterVisibleEntries, intersects, SpatialGrid, type HitTestEntry } from "./hittest";
import type { RealLayerId } from "./realLayers";

function entry(uuid: string, bbox: HitTestEntry["bbox"], layerOrder = 0, layers: RealLayerId[] = []): HitTestEntry {
  return { uuid, bbox, layerOrder, layers };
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

// filterVisibleEntries backs real-layer visibility's locked "hiding a
// layer also makes its objects unselectable" decision (engine.ts's
// rebuildHitGrid, called before constructing SpatialGrid).
describe("filterVisibleEntries", () => {
  const box = { minX: 0, minY: 0, maxX: 1, maxY: 1 };

  it("drops a single-layer entry (segment/via/text) once its one layer is hidden", () => {
    const e = entry("seg", box, 0, ["F.Cu"]);
    expect(filterVisibleEntries([e], new Set())).toEqual([e]);
    expect(filterVisibleEntries([e], new Set(["F.Cu"]))).toEqual([]);
  });

  it("keeps a footprint visible while ANY of its relevant layers is still visible", () => {
    // A footprint with an F.Cu pad and visible courtyard on F.CrtYd --
    // hiding F.Cu alone must not hide it (locked "whole-bbox-clickable
    // unit" rule: fully unselectable only once EVERY relevant layer is
    // hidden).
    const fp = entry("fp", box, 0, ["F.Cu", "F.CrtYd"]);
    expect(filterVisibleEntries([fp], new Set(["F.Cu"]))).toEqual([fp]);
  });

  it("drops a footprint once every one of its relevant layers is hidden", () => {
    const fp = entry("fp", box, 0, ["F.Cu", "F.CrtYd"]);
    expect(filterVisibleEntries([fp], new Set(["F.Cu", "F.CrtYd"]))).toEqual([]);
  });

  it("treats an inner/through-hole object as hidden only once BOTH F.Cu and B.Cu are hidden (OQ-5's 'either' rule)", () => {
    const via = entry("via", box, 0, ["F.Cu", "B.Cu"]);
    expect(filterVisibleEntries([via], new Set(["F.Cu"]))).toEqual([via]);
    expect(filterVisibleEntries([via], new Set(["F.Cu", "B.Cu"]))).toEqual([]);
  });

  it("never hides an entry with no relevant layers at all, regardless of what's hidden", () => {
    // The rare pad-less/silk-less/courtyard-less footprint fallback case
    // (computeFootprintBBox) -- an empty `layers` array must not be treated
    // as "every layer in an empty set is hidden" (vacuous truth).
    const noLayers = entry("mounting-hole", box, 0, []);
    expect(filterVisibleEntries([noLayers], new Set(["F.Cu", "B.Cu", "F.SilkS"]))).toEqual([noLayers]);
  });
});
