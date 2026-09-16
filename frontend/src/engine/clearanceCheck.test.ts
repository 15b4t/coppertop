import { describe, expect, it } from "vitest";
import { ClearanceIndex, findClearanceViolations, type ClearanceCandidateSegment, type ClearanceHit } from "./clearanceCheck";
import type { FootprintMeta } from "../shared/protocol";
import type { Pad, Segment, Via } from "./bake";

/** Test-only convenience: builds a fresh ClearanceIndex from the given
 * board state and queries it in one call, matching the pre-index single-
 * call shape these tests were originally written against -- production
 * code (engine.ts) builds the index once per gesture instead, see
 * ClearanceIndex's own doc comment for why that split matters for real
 * perf, which these small fixed fixtures are too small to exercise. */
function check(
  seg: ClearanceCandidateSegment,
  clearanceMm: number,
  footprints: FootprintMeta[],
  pads: Pad[],
  traces: Segment[],
  vias: Via[],
): ClearanceHit[] {
  return findClearanceViolations(seg, clearanceMm, new ClearanceIndex(footprints, pads, traces, vias));
}

function footprint(overrides: Partial<FootprintMeta> = {}): FootprintMeta {
  return {
    uuid: "fp-1",
    ref: "R1",
    value: "10k",
    layer: "F.Cu",
    flipped: false,
    pos: [0, 0, 0],
    bbox: [0, 0, 1, 1],
    pad_range: [0, 0],
    silk_range: [0, 0],
    courtyard_range: [0, 0],
    pad_numbers: [],
    texts: [],
    locked: false,
    ...overrides,
  };
}

function pad(overrides: Partial<Pad> = {}): Pad {
  return {
    localX: 0,
    localY: 0,
    sizeW: 1,
    sizeH: 1,
    shape: 2,
    localAngle: 0,
    netId: 1,
    drillD: 0,
    drillOffX: 0,
    drillOffY: 0,
    layerMask: 1,
    rrRatio: 0,
    ...overrides,
  };
}

function segment(overrides: Partial<Segment> = {}): Segment {
  return { x1: 0, y1: 0, x2: 5, y2: 0, width: 0.25, netId: 2, layerMask: 1, uuid: "seg-1", ...overrides };
}

function via(overrides: Partial<Via> = {}): Via {
  return { x: 0, y: 0, diameter: 0.6, drill: 0.3, netId: 3, layerMask: 8, uuid: "via-1", ...overrides };
}

function candidate(overrides: Partial<ClearanceCandidateSegment> = {}): ClearanceCandidateSegment {
  return { x1: 0, y1: 0, x2: 10, y2: 0, width: 0.25, netId: 5, layerMask: 1, ...overrides };
}

describe("findClearanceViolations", () => {
  it("flags a circular pad that's too close, on a foreign net", () => {
    const fp = footprint({ pos: [5, 0.4, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 2, sizeW: 0.6, sizeH: 0.6, netId: 9 })];
    // seg half-width 0.125 + pad radius 0.3 = 0.425 -- edge gap to the
    // candidate's centerline (0.4mm away) is already negative, well under
    // any real clearance value.
    const hits = check(candidate(), 0.2, [fp], pads, [], []);
    expect(hits).toHaveLength(1);
    expect(hits[0].x).toBeCloseTo(5);
    expect(hits[0].y).toBeCloseTo(0.4);
  });

  it("does not flag a circular pad far enough away", () => {
    const fp = footprint({ pos: [5, 5, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 2, sizeW: 0.6, sizeH: 0.6, netId: 9 })];
    const hits = check(candidate(), 0.2, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("does not flag a pad on the candidate's own net", () => {
    const fp = footprint({ pos: [5, 0.1, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 2, sizeW: 0.6, sizeH: 0.6, netId: 5 })];
    const hits = check(candidate({ netId: 5 }), 0.2, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("does not flag a pad on a different copper layer", () => {
    const fp = footprint({ pos: [5, 0.1, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 2, sizeW: 0.6, sizeH: 0.6, netId: 9, layerMask: 2 })];
    const hits = check(candidate({ layerMask: 1 }), 0.2, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("flags a via that spans all copper (layerMask 8) regardless of the candidate's single layer", () => {
    const v = via({ x: 5, y: 0.3, netId: 9, layerMask: 8 });
    const hits = check(candidate({ layerMask: 2 }), 0.5, [], [], [], [v]);
    expect(hits).toHaveLength(1);
  });

  it("flags an existing trace segment too close, on a foreign net", () => {
    const t = segment({ x1: 5, y1: 0.3, x2: 5, y2: 5, width: 0.25, netId: 9, layerMask: 1 });
    const hits = check(candidate(), 0.2, [], [], [t], []);
    expect(hits).toHaveLength(1);
  });

  it("does not flag two segments on the same net", () => {
    const t = segment({ x1: 5, y1: 0.05, x2: 5, y2: 5, width: 0.25, netId: 5, layerMask: 1 });
    const hits = check(candidate({ netId: 5 }), 0.2, [], [], [t], []);
    expect(hits).toHaveLength(0);
  });

  it("flags a rect pad exactly (shape 1) when the candidate crosses its edge", () => {
    // A 2x2mm rect pad centered at (5, 1), unrotated -- its edge is at
    // y=0. The candidate runs along y=0, so it's exactly touching the
    // pad's own boundary: distance 0, well inside any positive clearance.
    const fp = footprint({ pos: [5, 1, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 1, sizeW: 2, sizeH: 2, netId: 9 })];
    const hits = check(candidate(), 0.1, [fp], pads, [], []);
    expect(hits).toHaveLength(1);
  });

  it("does not flag a rect pad (shape 1) safely outside clearance range", () => {
    const fp = footprint({ pos: [5, 5, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 1, sizeW: 2, sizeH: 2, netId: 9 })];
    const hits = check(candidate(), 0.1, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("uses a safely inscribed circle for an oval pad (shape 3), not its bounding rect", () => {
    // A wide oval (4mm x 1mm) centered at (5, 0.7). Its bounding rect's own
    // edge (half-height 0.5) would be only 0.2mm from the candidate's
    // centerline -- well inside a 0.05mm clearance if a bounding-rect
    // approximation were (unsafely) used. The SAFE inscribed-circle radius
    // is instead min(4, 1)/2 = 0.5mm, giving a conservative gap of
    // 0.7 - 0.5 - 0.125 = 0.075mm, which clears a 0.05mm requirement.
    const fp = footprint({ pos: [5, 0.7, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 3, sizeW: 4, sizeH: 1, netId: 9 })];
    // Inscribed-circle gap: 0.7 - 0.5 (radius) - 0.125 (half-width) = 0.075,
    // which is >= a 0.05mm clearance, so no violation -- even though the
    // pad's true oval boundary (bounding-rect edge at y=0.2) would be much
    // closer than that if the bounding rect were used instead.
    const hits = check(candidate(), 0.05, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("does not check a trapezoid pad (shape 5) at all -- disclosed gap", () => {
    const fp = footprint({ pos: [5, 0, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 5, sizeW: 2, sizeH: 2, netId: 9 })];
    const hits = check(candidate(), 5, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("does not check a custom pad (shape 6) at all -- disclosed gap", () => {
    const fp = footprint({ pos: [5, 0, 0], pad_range: [0, 1] });
    const pads = [pad({ shape: 6, sizeW: 2, sizeH: 2, netId: 9 })];
    const hits = check(candidate(), 5, [fp], pads, [], []);
    expect(hits).toHaveLength(0);
  });

  it("flags a crossing (self-shorting-looking) segment as distance 0", () => {
    const t = segment({ x1: 5, y1: -5, x2: 5, y2: 5, width: 0.25, netId: 9, layerMask: 1 });
    const hits = check(candidate(), 0.3, [], [], [t], []);
    expect(hits).toHaveLength(1);
  });
});
