import { describe, expect, it } from "vitest";
import { runChunked, triangulate } from "./zones";

describe("triangulate", () => {
  it("triangulates a convex polygon with no holes", () => {
    // A unit square: earcut should produce exactly 2 triangles (6 indices).
    const indices = triangulate({ vertices: [0, 0, 1, 0, 1, 1, 0, 1], holeIndices: [] });
    expect(indices.length).toBe(6);
  });

  it("triangulates a polygon with a hole", () => {
    // Outer 10x10 square, inner 2x2 hole -- earcut's own documented example
    // shape (concatenated rings, hole start index passed via holeIndices).
    const vertices = [
      0, 0, 10, 0, 10, 10, 0, 10, // outer ring
      4, 4, 6, 4, 6, 6, 4, 6, // hole ring
    ];
    const indices = triangulate({ vertices, holeIndices: [4] });
    expect(indices.length).toBeGreaterThan(0);
    expect(indices.length % 3).toBe(0);
  });

  it("returns no triangles for a degenerate (zero-area) polygon", () => {
    const indices = triangulate({ vertices: [0, 0, 1, 0, 2, 0], holeIndices: [] });
    expect(indices.length).toBe(0);
  });
});

describe("runChunked", () => {
  it("processes every item across possibly multiple chunks", async () => {
    const items = Array.from({ length: 50 }, (_, i) => i);
    const seen: number[] = [];
    // A near-zero budget forces at least one yield between items, since
    // now() - start is very unlikely to stay under it for two iterations.
    await runChunked(items, (item) => seen.push(item), 0);
    expect(seen).toEqual(items);
  });

  it("resolves immediately for an empty item list", async () => {
    const seen: number[] = [];
    await runChunked([], (item: number) => seen.push(item));
    expect(seen).toEqual([]);
  });

  it("processes all items within one chunk when the budget is generous", async () => {
    const items = Array.from({ length: 5 }, (_, i) => i);
    const seen: number[] = [];
    await runChunked(items, (item) => seen.push(item), 1000);
    expect(seen).toEqual(items);
  });
});
