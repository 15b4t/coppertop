import { describe, expect, it } from "vitest";
import { Container } from "pixi.js";
import { bakeZoneFillsChunked, runChunked, triangulate } from "./zones";
import type { DecodedBuffer } from "./protocol";
import type { Zone } from "../shared/protocol";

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

describe("bakeZoneFillsChunked", () => {
  function zone(overrides: Partial<Zone> = {}): Zone {
    return { buffer_id: 7, layer: "F.Cu", net_id: 1, hole_indices: [], unfilled: false, rule_area: false, ...overrides };
  }

  function containers(): { front: Container; back: Container } {
    return { front: new Container(), back: new Container() };
  }

  it("appends one Mesh per filled zone polygon, into the front container for an F.Cu zone", async () => {
    const buf: DecodedBuffer = { bufferId: 7, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const c = containers();
    await bakeZoneFillsChunked(c, [zone()], new Map([[7, buf]]));
    expect(c.front.children.length).toBe(1);
    expect(c.back.children.length).toBe(0);
  });

  it("routes a B.Cu zone into the back container only", async () => {
    const buf: DecodedBuffer = { bufferId: 7, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const c = containers();
    await bakeZoneFillsChunked(c, [zone({ layer: "B.Cu" })], new Map([[7, buf]]));
    expect(c.front.children.length).toBe(0);
    expect(c.back.children.length).toBe(1);
  });

  it("appends an inner-layer zone's already-triangulated mesh into BOTH containers (OQ-5's 'either' rule)", async () => {
    const buf: DecodedBuffer = { bufferId: 7, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const c = containers();
    await bakeZoneFillsChunked(c, [zone({ layer: "In1.Cu" })], new Map([[7, buf]]));
    expect(c.front.children.length).toBe(1);
    expect(c.back.children.length).toBe(1);
  });

  it("skips an unfilled zone even if its buffer_id happens to collide", async () => {
    const buf: DecodedBuffer = { bufferId: 0, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const c = containers();
    await bakeZoneFillsChunked(c, [zone({ unfilled: true, buffer_id: 0 })], new Map([[0, buf]]));
    expect(c.front.children.length).toBe(0);
  });

  it("skips a rule-area zone", async () => {
    const buf: DecodedBuffer = { bufferId: 7, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const c = containers();
    await bakeZoneFillsChunked(c, [zone({ rule_area: true })], new Map([[7, buf]]));
    expect(c.front.children.length).toBe(0);
  });

  it("skips a zone whose buffer never arrived", async () => {
    const c = containers();
    await bakeZoneFillsChunked(c, [zone({ buffer_id: 99 })], new Map());
    expect(c.front.children.length).toBe(0);
  });

  it("processes every polygon across multiple chunks with a tiny budget", async () => {
    const buf: DecodedBuffer = { bufferId: 7, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const zones = Array.from({ length: 20 }, (_, i) => zone({ net_id: i }));
    const c = containers();
    // A near-zero budget forces multiple runChunked frames (see its own
    // tests) -- this exercises the same chunking path a real large-board
    // hydrate relies on to keep first paint unblocked.
    await bakeZoneFillsChunked(c, zones, new Map([[7, buf]]), { budgetMs: 0 });
    expect(c.front.children.length).toBe(20);
  });

  it("stops doing real work once shouldContinue reports stale", async () => {
    const buf: DecodedBuffer = { bufferId: 7, stride: 2, elementCount: 4, values: new Float32Array([0, 0, 10, 0, 10, 10, 0, 10]) };
    const zones = Array.from({ length: 5 }, (_, i) => zone({ net_id: i }));
    const c = containers();
    await bakeZoneFillsChunked(c, zones, new Map([[7, buf]]), { shouldContinue: () => false });
    expect(c.front.children.length).toBe(0);
  });
});
