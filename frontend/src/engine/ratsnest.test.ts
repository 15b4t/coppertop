import { describe, expect, it } from "vitest";
import type { CopperArc, Pad, Segment, Via } from "./bake";
import { computeRatsnest } from "./ratsnest";
import type { FootprintMeta } from "../shared/protocol";

function footprint(uuid: string, pos: [number, number, number], padRange: [number, number]): FootprintMeta {
  return {
    uuid,
    ref: uuid,
    value: "",
    layer: "F.Cu",
    flipped: false,
    pos,
    bbox: [0, 0, 0, 0],
    pad_range: padRange,
    silk_range: [0, 0],
    courtyard_range: [0, 0],
    pad_numbers: [],
    texts: [],
    locked: false,
  };
}

function pad(localX: number, localY: number, netId: number): Pad {
  return {
    localX,
    localY,
    sizeW: 1,
    sizeH: 1,
    shape: 2,
    localAngle: 0,
    netId,
    drillD: 0,
    drillOffX: 0,
    drillOffY: 0,
    layerMask: 1,
    rrRatio: 0,
  };
}

const NO_ARCS: CopperArc[] = [];
const NO_VIAS: Via[] = [];
const NETS = { "0": "", "5": "GND" };

describe("computeRatsnest", () => {
  it("bridges two same-net pads with no copper between them", () => {
    // Footprint at (0,0) with a pad at its origin; another at (10,0) likewise
    // -- world positions are exactly the footprint origins.
    const footprints = [footprint("f1", [0, 0, 0], [0, 1]), footprint("f2", [10, 0, 0], [1, 2])];
    const pads = [pad(0, 0, 5), pad(0, 0, 5)];

    const result = computeRatsnest(footprints, pads, [], NO_ARCS, NO_VIAS, NETS, "all");

    expect(result.incompleteNetIds).toEqual(new Set([5]));
    expect(result.edges).toHaveLength(1);
    expect(result.edges[0]).toEqual({ x1: 0, y1: 0, x2: 10, y2: 0, netId: 5 });
  });

  it("shows nothing once a trace already joins the two pads", () => {
    const footprints = [footprint("f1", [0, 0, 0], [0, 1]), footprint("f2", [10, 0, 0], [1, 2])];
    const pads = [pad(0, 0, 5), pad(0, 0, 5)];
    const segments: Segment[] = [{ x1: 0, y1: 0, x2: 10, y2: 0, width: 0.25, netId: 5, layerMask: 1, uuid: "seg-1" }];

    const result = computeRatsnest(footprints, pads, segments, NO_ARCS, NO_VIAS, NETS, "all");

    expect(result.incompleteNetIds.size).toBe(0);
    expect(result.edges).toHaveLength(0);
  });

  it("bridges only the still-isolated pad once two of three are already joined", () => {
    const footprints = [
      footprint("f1", [0, 0, 0], [0, 1]),
      footprint("f2", [10, 0, 0], [1, 2]),
      footprint("f3", [20, 0, 0], [2, 3]),
    ];
    const pads = [pad(0, 0, 5), pad(0, 0, 5), pad(0, 0, 5)];
    // f1 <-> f2 already connected by a trace; f3 is not connected to either.
    const segments: Segment[] = [{ x1: 0, y1: 0, x2: 10, y2: 0, width: 0.25, netId: 5, layerMask: 1, uuid: "seg-1" }];

    const result = computeRatsnest(footprints, pads, segments, NO_ARCS, NO_VIAS, NETS, "all");

    expect(result.incompleteNetIds).toEqual(new Set([5]));
    expect(result.edges).toHaveLength(1);
    // Bridges from the nearer end of the connected cluster (f2 at x=10) to f3 (x=20),
    // not from f1 (x=0) -- the whole point of nearest-pad-pair MST, not centroid.
    expect(result.edges[0]).toEqual({ x1: 10, y1: 0, x2: 20, y2: 0, netId: 5 });
  });

  it("connects a via sitting under one pad to the rest of the net via geometry", () => {
    const footprints = [
      footprint("f1", [0, 0, 0], [0, 1]),
      footprint("f2", [10, 0, 0], [1, 2]),
      footprint("f3", [20, 0, 0], [2, 3]),
    ];
    const pads = [pad(0, 0, 5), pad(0, 0, 5), pad(0, 0, 5)];
    const segments: Segment[] = [{ x1: 0, y1: 0, x2: 10, y2: 0, width: 0.25, netId: 5, layerMask: 1, uuid: "seg-1" }];
    // A via exactly at f3's pad position, on the same net -- coincidence
    // should union it with f3's pad point even with no direct edge.
    const vias: Via[] = [{ x: 20, y: 0, diameter: 0.6, drill: 0.3, netId: 5, layerMask: 8, uuid: "via-1" }];

    const result = computeRatsnest(footprints, pads, segments, NO_ARCS, vias, NETS, "all");

    // The via alone doesn't connect f3 to the f1/f2 cluster -- still incomplete.
    expect(result.incompleteNetIds).toEqual(new Set([5]));
    expect(result.edges).toHaveLength(1);
  });

  it("ignores net 0 / unnamed nets entirely", () => {
    const footprints = [footprint("f1", [0, 0, 0], [0, 1]), footprint("f2", [10, 0, 0], [1, 2])];
    const pads = [pad(0, 0, 0), pad(0, 0, 0)];

    const result = computeRatsnest(footprints, pads, [], NO_ARCS, NO_VIAS, NETS, "all");

    expect(result.edges).toHaveLength(0);
    expect(result.incompleteNetIds.size).toBe(0);
  });

  it("in 'selected' mode, only draws edges for the highlighted net", () => {
    const footprints = [
      footprint("f1", [0, 0, 0], [0, 1]),
      footprint("f2", [10, 0, 0], [1, 2]),
      footprint("f3", [0, 20, 0], [2, 3]),
      footprint("f4", [10, 20, 0], [3, 4]),
    ];
    const pads = [pad(0, 0, 5), pad(0, 0, 5), pad(0, 0, 6), pad(0, 0, 6)];
    const nets = { "0": "", "5": "GND", "6": "VCC" };

    const result = computeRatsnest(footprints, pads, [], NO_ARCS, NO_VIAS, nets, "selected", 6);

    // "Incomplete nets" is a whole-board count, unaffected by which net is
    // selected -- only the drawn edges are filtered.
    expect(result.incompleteNetIds).toEqual(new Set([5, 6]));
    expect(result.edges).toHaveLength(1);
    expect(result.edges[0].netId).toBe(6);
  });

  it("in 'off' mode, still reports the true incomplete-net count with no edges drawn", () => {
    const footprints = [footprint("f1", [0, 0, 0], [0, 1]), footprint("f2", [10, 0, 0], [1, 2])];
    const pads = [pad(0, 0, 5), pad(0, 0, 5)];

    const result = computeRatsnest(footprints, pads, [], NO_ARCS, NO_VIAS, NETS, "off");

    expect(result.edges).toHaveLength(0);
    expect(result.incompleteNetIds).toEqual(new Set([5]));
  });
});
