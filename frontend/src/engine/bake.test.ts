import { describe, expect, it } from "vitest";
import {
  bakeArcs,
  bakeFootprintCourtyard,
  bakeFootprintGeometry,
  bakeFootprintMarkers,
  bakeFootprintSilk,
  bakeGraphicHighlight,
  bakeGraphics,
  bakeSegmentHighlight,
  bakeSelectionHighlight,
  bakeTextHighlight,
  bakeTraces,
  bakeVias,
  bakeViaHighlight,
  computeFootprintBBox,
  computeTextPlacement,
  footprintRelevantLayers,
  graphicBBox,
  mirrorFootprintGeometry,
  padWorldOutline,
  parseArcs,
  parseCourtyard,
  parseGraphics,
  parsePads,
  parseSilk,
  parseTraces,
  parseVias,
  segmentBBox,
  textBBox,
  turnFootprintTo,
  viaBBox,
} from "./bake";
import type { DecodedBuffer } from "./protocol";
import type { FootprintMeta, TextItem } from "../shared/protocol";
import { KICAD_THEME } from "./theme";

function buffer(stride: number, values: number[]): DecodedBuffer {
  return { bufferId: 1, stride, elementCount: values.length / stride, values: new Float32Array(values) };
}

function footprint(overrides: Partial<FootprintMeta> = {}): FootprintMeta {
  return {
    uuid: "u1",
    ref: "R1",
    value: "10k",
    layer: "F.Cu",
    flipped: false,
    pos: [1, 2, 0],
    bbox: [0, 0, 0, 0],
    pad_range: [0, 0],
    silk_range: [0, 0],
    courtyard_range: [0, 0],
    pad_numbers: [],
    texts: [],
    locked: false,
    ...overrides,
  };
}

describe("parseTraces", () => {
  it("splits a stride-7 buffer into segments", () => {
    const segments = parseTraces(buffer(7, [0, 0, 1, 1, 0.25, 3, 1, 2, 2, 3, 3, 0.5, 4, 2]), ["u1", "u2"]);
    expect(segments).toHaveLength(2);
    expect(segments[0]).toEqual({ x1: 0, y1: 0, x2: 1, y2: 1, width: 0.25, netId: 3, layerMask: 1, uuid: "u1" });
    expect(segments[1]).toEqual({ x1: 2, y1: 2, x2: 3, y2: 3, width: 0.5, netId: 4, layerMask: 2, uuid: "u2" });
  });

  it("defaults uuid to empty string when no identity metadata is given", () => {
    const [seg] = parseTraces(buffer(7, [0, 0, 1, 1, 0.25, 0, 1]));
    expect(seg.uuid).toBe("");
  });

  it("rejects an unexpected stride", () => {
    expect(() => parseTraces(buffer(5, [1, 2, 3, 4, 5]))).toThrow(/stride/);
  });

  it("handles an empty buffer", () => {
    expect(parseTraces(buffer(7, []))).toEqual([]);
  });
});

describe("parseVias", () => {
  it("splits a stride-6 buffer into vias", () => {
    // float32 round-trip: values are only approximately equal, matching
    // the geometry buffers' own display-precision-only contract.
    const [via] = parseVias(buffer(6, [10, 20, 0.8, 0.4, 3, 8]), ["u1"]);
    expect(via.x).toBeCloseTo(10);
    expect(via.y).toBeCloseTo(20);
    expect(via.diameter).toBeCloseTo(0.8);
    expect(via.drill).toBeCloseTo(0.4);
    expect(via.netId).toBe(3);
    expect(via.layerMask).toBe(8);
    expect(via.uuid).toBe("u1");
  });

  it("defaults uuid to empty string when no identity metadata is given", () => {
    const [via] = parseVias(buffer(6, [10, 20, 0.8, 0.4, 3, 8]));
    expect(via.uuid).toBe("");
  });
});

describe("bake* smoke tests", () => {
  it("bakeTraces builds a Graphics without throwing", () => {
    const g = bakeTraces(parseTraces(buffer(7, [0, 0, 1, 1, 0.25, 0, 1])));
    expect(g).toBeDefined();
  });

  it("bakeTraces builds a Graphics without throwing when a net is highlighted", () => {
    const segments = parseTraces(buffer(7, [0, 0, 1, 1, 0.25, 1, 1, 0, 0, 1, 1, 0.25, 2, 2]));
    expect(bakeTraces(segments, 1)).toBeDefined();
  });

  it("bakeVias builds a Graphics without throwing", () => {
    const g = bakeVias(parseVias(buffer(6, [1, 1, 0.5, 0.2, 0, 8])));
    expect(g).toBeDefined();
  });

  it("bakeVias builds a Graphics without throwing when a net is highlighted", () => {
    const vias = parseVias(buffer(6, [1, 1, 0.5, 0.2, 3, 8]));
    expect(bakeVias(vias, undefined, 1)).toBeDefined();
  });

  it("bakeFootprintMarkers builds a Graphics without throwing", () => {
    const g = bakeFootprintMarkers([footprint()]);
    expect(g).toBeDefined();
  });

  it("bakeFootprintMarkers draws a locked footprint's ring without throwing", () => {
    const g = bakeFootprintMarkers([footprint({ locked: true })]);
    expect(g).toBeDefined();
  });
});

describe("parsePads", () => {
  it("splits a stride-12 buffer into pads", () => {
    const [pad] = parsePads(buffer(12, [0.1, 0.2, 0.5, 0.6, 1, 45, 3, 0, 0, 0, 1, 0]));
    expect(pad.localX).toBeCloseTo(0.1);
    expect(pad.localY).toBeCloseTo(0.2);
    expect(pad.sizeW).toBeCloseTo(0.5);
    expect(pad.sizeH).toBeCloseTo(0.6);
    expect(pad.shape).toBe(1);
    expect(pad.localAngle).toBe(45);
    expect(pad.netId).toBe(3);
    expect(pad.layerMask).toBe(1);
  });

  it("rejects an unexpected stride", () => {
    expect(() => parsePads(buffer(6, [1, 2, 3, 4, 5, 6]))).toThrow(/stride/);
  });
});

describe("parseSilk", () => {
  it("splits a stride-6 buffer into segments, including the real per-segment layerMask", () => {
    // float32 round-trip, like parseVias: only approximately equal.
    // Two segments: one F.SilkS (mask 1), one B.SilkS (mask 2) -- the real
    // two-sided-silk case Phase A's stride 5 -> 6 change exists to capture
    // (verified against a real corpus footprint on the Go side,
    // TestSilkTracksRealFrontBackSide -- urchin.kicad_pcb's footprint
    // 019f0a78-316d-4cdd-b88e-686e731c5af9).
    const segs = parseSilk(buffer(6, [0, 0, 1, 1, 0.12, 1, 2, 2, 3, 3, 0.2, 2]));
    expect(segs).toHaveLength(2);
    expect(segs[0].localX1).toBeCloseTo(0);
    expect(segs[0].localY1).toBeCloseTo(0);
    expect(segs[0].localX2).toBeCloseTo(1);
    expect(segs[0].localY2).toBeCloseTo(1);
    expect(segs[0].width).toBeCloseTo(0.12);
    expect(segs[0].layerMask).toBe(1);
    expect(segs[1].layerMask).toBe(2);
  });

  it("rejects an unexpected stride", () => {
    expect(() => parseSilk(buffer(5, [1, 2, 3, 4, 5]))).toThrow(/stride/);
  });
});

describe("parseCourtyard", () => {
  it("splits a stride-6 buffer into segments, same shape as parseSilk", () => {
    const segs = parseCourtyard(buffer(6, [0, 0, 5, 0, 0.05, 1, 0, 0, 5, 0, 0.05, 2]));
    expect(segs).toHaveLength(2);
    expect(segs[0].localX2).toBeCloseTo(5);
    expect(segs[0].layerMask).toBe(1);
    expect(segs[1].layerMask).toBe(2);
  });

  it("rejects an unexpected stride", () => {
    expect(() => parseCourtyard(buffer(5, [1, 2, 3, 4, 5]))).toThrow(/stride/);
  });
});

describe("parseGraphics", () => {
  it("splits a stride-6 buffer into segments with kind", () => {
    const [seg] = parseGraphics(buffer(6, [0, 0, 10, 0, 0.1, 2]));
    expect(seg.x1).toBeCloseTo(0);
    expect(seg.y1).toBeCloseTo(0);
    expect(seg.x2).toBeCloseTo(10);
    expect(seg.y2).toBeCloseTo(0);
    expect(seg.width).toBeCloseTo(0.1);
    expect(seg.kind).toBe(2);
  });
});

describe("parseArcs", () => {
  it("splits a stride-8 buffer into arcs", () => {
    // float32 round-trip, like parseVias: only approximately equal.
    const [arc] = parseArcs(buffer(8, [0, 0, 5, 5, 10, 0, 0.2, 3]));
    expect(arc.x1).toBeCloseTo(0);
    expect(arc.y1).toBeCloseTo(0);
    expect(arc.mx).toBeCloseTo(5);
    expect(arc.my).toBeCloseTo(5);
    expect(arc.x2).toBeCloseTo(10);
    expect(arc.y2).toBeCloseTo(0);
    expect(arc.width).toBeCloseTo(0.2);
    expect(arc.netId).toBe(3);
  });
});

describe("geometry bake smoke tests", () => {
  it("bakeGraphics builds a Graphics without throwing", () => {
    expect(bakeGraphics(parseGraphics(buffer(6, [0, 0, 10, 0, 0.1, 1])))).toBeDefined();
  });

  it("bakeArcs builds a Graphics without throwing", () => {
    expect(bakeArcs(parseArcs(buffer(8, [0, 0, 5, 5, 10, 0, 0.2, 3])))).toBeDefined();
  });

  it("bakeFootprintGeometry handles every pad shape without throwing", () => {
    const pads = parsePads(
      buffer(12, [
        // rect, circle, oval, roundrect, trapezoid, custom -- one of each shape
        0, 0, 0.5, 0.5, 1, 0, 0, 0, 0, 0, 1, 0,
        1, 0, 0.5, 0.5, 2, 0, 0, 0, 0, 0, 1, 0,
        2, 0, 0.5, 0.3, 3, 30, 0, 0, 0, 0, 1, 0,
        3, 0, 0.5, 0.5, 4, 0, 0, 0, 0, 0, 1, 0.25,
        4, 0, 0.5, 0.5, 5, 0, 0, 0, 0, 0, 1, 0,
        5, 0, 0.5, 0.5, 6, 0, 0, 0, 0, 0, 1, 0,
      ]),
    );
    const fp = footprint({ pad_range: [0, pads.length] });
    const fpFlipped = footprint({ flipped: true, pad_range: [0, pads.length] });

    expect(bakeFootprintGeometry([fp, fpFlipped], pads)).toBeDefined();
  });

  it("bakeFootprintGeometry builds a Graphics without throwing when a net is highlighted", () => {
    const pads = parsePads(buffer(12, [0, 0, 0.5, 0.5, 1, 0, 1, 0, 0, 0, 1, 0]));
    const fp = footprint({ pad_range: [0, 1] });
    expect(bakeFootprintGeometry([fp], pads, undefined, undefined, 1)).toBeDefined();
  });

  it("bakeFootprintGeometry restricts to the given copper bucket without throwing", () => {
    // Front (mask 1), back (mask 2), and inner/through (mask 4) pads mixed
    // on one footprint -- real-layer visibility's per-side split
    // (engine.ts) calls this once per bucket over the SAME pad_range.
    const pads = parsePads(
      buffer(12, [
        0, 0, 0.5, 0.5, 1, 0, 0, 0, 0, 0, 1, 0,
        1, 0, 0.5, 0.5, 1, 0, 0, 0, 0, 0, 2, 0,
        2, 0, 0.5, 0.5, 1, 0, 0, 0, 0, 0, 4, 0,
      ]),
    );
    const fp = footprint({ pad_range: [0, pads.length] });
    expect(bakeFootprintGeometry([fp], pads, "F.Cu")).toBeDefined();
    expect(bakeFootprintGeometry([fp], pads, "B.Cu")).toBeDefined();
    expect(bakeFootprintGeometry([fp], pads, "both")).toBeDefined();
  });
});

describe("bakeFootprintSilk", () => {
  it("restricts to the given side without throwing, for a two-sided-silk footprint", () => {
    // One F.SilkS (mask 1), one B.SilkS (mask 2) segment on the same
    // footprint -- the real two-sided-silk case Phase A's per-segment
    // layerMask exists to distinguish (see parseSilk's own test).
    const silk = parseSilk(buffer(6, [0, 0, 1, 1, 0.1, 1, 0, 0, 1, 1, 0.1, 2]));
    const fp = footprint({ silk_range: [0, silk.length] });
    expect(bakeFootprintSilk([fp], silk, "F.SilkS")).toBeDefined();
    expect(bakeFootprintSilk([fp], silk, "B.SilkS")).toBeDefined();
  });

  it("excludes the given uuid (drag-lift exclusion)", () => {
    const silk = parseSilk(buffer(6, [0, 0, 1, 1, 0.1, 1]));
    const fp = footprint({ uuid: "dragged", silk_range: [0, silk.length] });
    expect(bakeFootprintSilk([fp], silk, "F.SilkS", new Set(["dragged"]))).toBeDefined();
  });
});

describe("bakeFootprintCourtyard", () => {
  it("builds a Graphics without throwing, for both front and back segments", () => {
    const courtyard = parseCourtyard(buffer(6, [0, 0, 1, 1, 0.05, 1, 0, 0, 1, 1, 0.05, 2]));
    const fp = footprint({ courtyard_range: [0, courtyard.length] });
    expect(bakeFootprintCourtyard([fp], courtyard, "F.CrtYd")).toBeDefined();
    expect(bakeFootprintCourtyard([fp], courtyard, "B.CrtYd")).toBeDefined();
  });

  it("excludes the given uuid (drag-lift exclusion, same pattern as bakeFootprintGeometry)", () => {
    const courtyard = parseCourtyard(buffer(6, [0, 0, 1, 1, 0.05, 1]));
    const fp = footprint({ uuid: "dragged", courtyard_range: [0, courtyard.length] });
    // Nothing to assert on the drawn geometry directly (Graphics doesn't
    // expose its draw calls), but this must not throw when the only
    // footprint is excluded, leaving nothing to draw.
    expect(bakeFootprintCourtyard([fp], courtyard, "F.CrtYd", new Set(["dragged"]))).toBeDefined();
  });

  it("draws nothing for a footprint with no real courtyard geometry, without throwing", () => {
    // Disclosed behavior change from the old bbox-rectangle approximation
    // (bakeFootprintCourtyard's own doc comment): a footprint with an empty
    // courtyard_range now gets no outline at all, rather than a synthetic
    // bbox rectangle.
    const fp = footprint({ courtyard_range: [0, 0] });
    expect(bakeFootprintCourtyard([fp], [], "F.CrtYd")).toBeDefined();
  });
});

describe("bakeSelectionHighlight", () => {
  it("builds a Graphics without throwing", () => {
    const pads = parsePads(buffer(12, [0, 0, 1, 1, 1, 0, 0, 0, 0, 0, 1, 0]));
    const fp = footprint({ pad_range: [0, 1], silk_range: [0, 0] });
    expect(bakeSelectionHighlight(fp, pads, [])).toBeDefined();
  });
});

// Buffer values round-trip through Float32Array, so an exact-equal
// assertion on a computed bbox is fighting float32 precision, not testing
// this project's logic -- toBeCloseTo is the honest comparison here.
function expectBBoxCloseTo(
  actual: { minX: number; minY: number; maxX: number; maxY: number },
  expected: { minX: number; minY: number; maxX: number; maxY: number },
): void {
  expect(actual.minX).toBeCloseTo(expected.minX, 5);
  expect(actual.minY).toBeCloseTo(expected.minY, 5);
  expect(actual.maxX).toBeCloseTo(expected.maxX, 5);
  expect(actual.maxY).toBeCloseTo(expected.maxY, 5);
}

describe("segmentBBox", () => {
  it("covers the segment's path padded by half its width", () => {
    const [seg] = parseTraces(buffer(7, [0, 0, 4, 3, 0.2, 0, 1]));
    expectBBoxCloseTo(segmentBBox(seg), { minX: -0.1, minY: -0.1, maxX: 4.1, maxY: 3.1 });
  });

  it("normalizes a segment drawn end-to-start the same as start-to-end", () => {
    const [seg] = parseTraces(buffer(7, [4, 3, 0, 0, 0.2, 0, 1]));
    expectBBoxCloseTo(segmentBBox(seg), { minX: -0.1, minY: -0.1, maxX: 4.1, maxY: 3.1 });
  });
});

describe("viaBBox", () => {
  it("is centered on the via, sized to its diameter", () => {
    const [via] = parseVias(buffer(6, [5, 6, 0.8, 0.4, 0, 3]));
    expectBBoxCloseTo(viaBBox(via), { minX: 4.6, minY: 5.6, maxX: 5.4, maxY: 6.4 });
  });
});

describe("bakeSegmentHighlight / bakeViaHighlight", () => {
  it("build a Graphics without throwing", () => {
    const [seg] = parseTraces(buffer(7, [0, 0, 1, 1, 0.25, 0, 1]));
    const [via] = parseVias(buffer(6, [1, 1, 0.5, 0.2, 0, 3]));
    expect(bakeSegmentHighlight(seg)).toBeDefined();
    expect(bakeViaHighlight(via)).toBeDefined();
  });
});

describe("graphicBBox", () => {
  it("covers the segment's path padded by half its width", () => {
    const [seg] = parseGraphics(buffer(6, [0, 0, 10, 0, 0.1, 1]));
    expectBBoxCloseTo(graphicBBox(seg), { minX: -0.05, minY: -0.05, maxX: 10.05, maxY: 0.05 });
  });
});

describe("textBBox", () => {
  it("is centered on the text's anchor point, sized by height and length", () => {
    const item: TextItem = { text: "REV A", at: [5, 5, 0], height: 1, thickness: 0.1, layer: "F.SilkS", mirror: false };
    const b = textBBox(item);
    expect(b.minX).toBeLessThan(5);
    expect(b.maxX).toBeGreaterThan(5);
    expect(b.minY).toBeLessThan(5);
    expect(b.maxY).toBeGreaterThan(5);
    // Longer text should produce a wider bbox for the same height.
    const longer = textBBox({ ...item, text: "REV A LONGER STRING" });
    expect(longer.maxX - longer.minX).toBeGreaterThan(b.maxX - b.minX);
  });
});

describe("bakeGraphicHighlight / bakeTextHighlight", () => {
  it("build a Graphics without throwing", () => {
    const [seg] = parseGraphics(buffer(6, [0, 0, 1, 1, 0.1, 1]));
    const item: TextItem = { text: "X", at: [0, 0, 0], height: 1, thickness: 0.1, layer: "F.SilkS", mirror: false };
    expect(bakeGraphicHighlight(seg)).toBeDefined();
    expect(bakeTextHighlight(item)).toBeDefined();
  });
});

describe("computeTextPlacement", () => {
  it("places a board-level text (no footprint) at its own world coords, unmirrored, in front-silk color", () => {
    const item: TextItem = { text: "REV B", at: [10, 5, 30], height: 1.5, thickness: 0.2, layer: "F.SilkS", mirror: false };
    expect(computeTextPlacement(item)).toEqual({
      text: "REV B",
      fontSize: 1.5,
      x: 10,
      y: 5,
      angleDeg: 30,
      flipX: false,
      color: KICAD_THEME.silkFront,
      layer: "F.SilkS",
    });
  });

  it("transforms a footprint-local text through the footprint's world position", () => {
    const item: TextItem = { kind: "reference", text: "R1", at: [0, -1.5, 0], height: 1, thickness: 0.15, layer: "F.SilkS", mirror: false };
    const fp = footprint({ pos: [10, 20, 0] });
    const placement = computeTextPlacement(item, fp);
    expect(placement.x).toBeCloseTo(10);
    expect(placement.y).toBeCloseTo(18.5);
    expect(placement.flipX).toBe(false);
    expect(placement.color).toBe(KICAD_THEME.silkFront);
    expect(placement.layer).toBe("F.SilkS");
  });

  it("sets flipX and back-silk color for a back-side footprint's text", () => {
    const item: TextItem = { kind: "reference", text: "R1", at: [0, -1.5, 0], height: 1, thickness: 0.15, layer: "B.SilkS", mirror: true };
    const fp = footprint({ pos: [10, 20, 0], flipped: true });
    const placement = computeTextPlacement(item, fp);
    expect(placement.flipX).toBe(true);
    expect(placement.color).toBe(KICAD_THEME.silkBack);
    expect(placement.layer).toBe("B.SilkS");
  });

  it("floors fontSize at 0.1 for a degenerate zero height", () => {
    const item: TextItem = { text: "x", at: [0, 0, 0], height: 0, thickness: 0, layer: "F.SilkS", mirror: false };
    expect(computeTextPlacement(item).fontSize).toBe(0.1);
  });

  it("resolves a footprint text's real layer from item.layer, not the footprint's own flip state", () => {
    // A footprint's own .flipped is false, but this specific text item is
    // explicitly tagged B.SilkS -- item.layer wins (A1's disclosed fix:
    // ref/value text color/bucketing used to come from fp.flipped alone).
    const item: TextItem = { kind: "reference", text: "R1", at: [0, 0, 0], height: 1, thickness: 0.15, layer: "B.SilkS", mirror: true };
    const fp = footprint({ flipped: false });
    const placement = computeTextPlacement(item, fp);
    expect(placement.layer).toBe("B.SilkS");
    expect(placement.color).toBe(KICAD_THEME.silkBack);
  });

  it("falls back to the footprint's flip state when item.layer doesn't resolve to a silk side", () => {
    const item: TextItem = { kind: "reference", text: "R1", at: [0, 0, 0], height: 1, thickness: 0.15, layer: "Cmts.User", mirror: false };
    const fp = footprint({ flipped: true });
    expect(computeTextPlacement(item, fp).layer).toBe("B.SilkS");
  });

  it("classifies an unresolved board-level text (no footprint) as Other, with no flip fallback available", () => {
    const item: TextItem = { text: "NOTE", at: [0, 0, 0], height: 1, thickness: 0.1, layer: "Cmts.User", mirror: false };
    expect(computeTextPlacement(item).layer).toBe("Other");
  });
});

describe("computeFootprintBBox", () => {
  // Regression test: FootprintMeta.bbox is computed once server-side at
  // BOARD_LOAD time and never updated. If hit-testing used that stale
  // field after a move, clicking the footprint at its new location would
  // miss entirely (exactly what a real user hit -- see engine.ts's
  // buildHitGrid). This asserts the bbox tracks CURRENT pos, not bbox.
  it("tracks the footprint's current position, ignoring the stale bbox field", () => {
    const pads = parsePads(buffer(12, [0, 0, 1, 1, 1, 0, 0, 0, 0, 0, 1, 0]));
    const fp = footprint({ pos: [100, 200, 0], bbox: [0, 0, 0, 0], pad_range: [0, 1] });
    const box = computeFootprintBBox(fp, pads, []);
    expect(box.minX).toBeCloseTo(99.5);
    expect(box.maxX).toBeCloseTo(100.5);
    expect(box.minY).toBeCloseTo(199.5);
    expect(box.maxY).toBeCloseTo(200.5);
  });

  it("includes silk extent alongside pads", () => {
    const pads = parsePads(buffer(12, [0, 0, 0.2, 0.2, 1, 0, 0, 0, 0, 0, 1, 0]));
    const silk = parseSilk(buffer(6, [5, 5, -5, -5, 0.1, 1]));
    const fp = footprint({ pos: [0, 0, 0], pad_range: [0, 1], silk_range: [0, 1] });
    const box = computeFootprintBBox(fp, pads, silk);
    expect(box.minX).toBeCloseTo(-5);
    expect(box.maxX).toBeCloseTo(5);
  });

  it("does not mirror a flipped footprint's already-flipped local coordinates", () => {
    const pads = parsePads(buffer(12, [3, 0, 0.2, 0.2, 1, 0, 0, 0, 0, 0, 1, 0]));
    const fp = footprint({ pos: [10, 0, 0], flipped: true, pad_range: [0, 1] });
    const box = computeFootprintBBox(fp, pads, []);
    // local x=3 translates by +10 -> world x=13 (see transform.ts).
    expect(box.minX).toBeCloseTo(12.9);
    expect(box.maxX).toBeCloseTo(13.1);
  });

  it("falls back to a small box around the origin when there is no pad or silk data", () => {
    const fp = footprint({ pos: [5, 5, 0], pad_range: [0, 0], silk_range: [0, 0] });
    const box = computeFootprintBBox(fp, [], []);
    expect(box.minX).toBeLessThan(5);
    expect(box.maxX).toBeGreaterThan(5);
  });
});

describe("padWorldOutline", () => {
  it("rotates a pad by its own absolute angle only, not again by the footprint's", () => {
    // A 2x1 rect pad whose file angle is 90, on a footprint also at 90: the
    // file's pad angle already includes the footprint's, so the pad is 1
    // wide and 2 tall in world space.
    const pads = parsePads(buffer(12, [0, 0, 2, 1, 1, 90, 0, 0, 0, 0, 1, 0]));
    const outline = padWorldOutline(footprint({ pos: [0, 0, 90], pad_range: [0, 1] }), pads[0]);
    const xs = outline.map((p) => p.x);
    const ys = outline.map((p) => p.y);
    expect(Math.max(...xs) - Math.min(...xs)).toBeCloseTo(1, 6);
    expect(Math.max(...ys) - Math.min(...ys)).toBeCloseTo(2, 6);
  });
});

describe("mirrorFootprintGeometry", () => {
  // Regression test: FLIP_COMPONENT used to only update FootprintMeta's
  // pos/layer/flipped, leaving decodedPads/decodedSilk pointing at their
  // pre-flip local coordinates -- correct position, stale shapes, until a
  // fresh BOARD_LOAD. This asserts the mirror is applied for real.
  it("negates pad local Y and local angle, and swaps F.Cu/B.Cu layerMask", () => {
    const pads = parsePads(buffer(12, [3, 4, 1, 1, 1, 30, 0, 0, 0, 0, 1, 0]));
    const fp = footprint({ pad_range: [0, 1], silk_range: [0, 0] });
    mirrorFootprintGeometry(fp, pads, [], []);
    expect(pads[0].localX).toBeCloseTo(3); // x untouched
    expect(pads[0].localY).toBeCloseTo(-4);
    expect(pads[0].localAngle).toBeCloseTo(-30);
    expect(pads[0].layerMask).toBe(2); // F.Cu (1) -> B.Cu (2)
  });

  it("leaves inner-copper and through-hole layerMask values alone", () => {
    const pads = parsePads(buffer(12, [0, 0, 1, 1, 1, 0, 0, 0, 0, 0, 4, 0, 0, 0, 1, 1, 1, 0, 0, 0, 0, 0, 8, 0]));
    const fp = footprint({ pad_range: [0, 2], silk_range: [0, 0] });
    mirrorFootprintGeometry(fp, pads, [], []);
    expect(pads[0].layerMask).toBe(4); // inner-copper fallback: not F./B.-prefixed, untouched
    expect(pads[1].layerMask).toBe(8); // *.Cu (THT, all-copper): untouched
  });

  it("negates silk segment local Y at both endpoints and swaps its layerMask, leaving X untouched", () => {
    const silk = parseSilk(buffer(6, [1, 2, 3, 4, 0.1, 1]));
    const fp = footprint({ pad_range: [0, 0], silk_range: [0, 1] });
    mirrorFootprintGeometry(fp, [], silk, []);
    expect(silk[0].localX1).toBeCloseTo(1);
    expect(silk[0].localY1).toBeCloseTo(-2);
    expect(silk[0].localX2).toBeCloseTo(3);
    expect(silk[0].localY2).toBeCloseTo(-4);
    expect(silk[0].layerMask).toBe(2); // F.SilkS (1) -> B.SilkS (2)
  });

  it("negates courtyard segment local Y at both endpoints and swaps its layerMask", () => {
    const courtyard = parseCourtyard(buffer(6, [1, 2, 3, 4, 0.05, 2]));
    const fp = footprint({ pad_range: [0, 0], silk_range: [0, 0], courtyard_range: [0, 1] });
    mirrorFootprintGeometry(fp, [], [], courtyard);
    expect(courtyard[0].localY1).toBeCloseTo(-2);
    expect(courtyard[0].localY2).toBeCloseTo(-4);
    expect(courtyard[0].layerMask).toBe(1); // B.CrtYd (2) -> F.CrtYd (1)
  });

  it("is self-inverse: applying it twice restores the original pad/silk/courtyard values", () => {
    const pads = parsePads(buffer(12, [3, 4, 1, 1, 1, 30, 0, 0, 0, 0, 1, 0]));
    const silk = parseSilk(buffer(6, [1, 2, 3, 4, 0.1, 1]));
    const courtyard = parseCourtyard(buffer(6, [1, 2, 3, 4, 0.05, 1]));
    const fp = footprint({ pad_range: [0, 1], silk_range: [0, 1], courtyard_range: [0, 1] });
    const before = { pad: { ...pads[0] }, silk: { ...silk[0] }, courtyard: { ...courtyard[0] } };
    mirrorFootprintGeometry(fp, pads, silk, courtyard);
    mirrorFootprintGeometry(fp, pads, silk, courtyard);
    expect(pads[0]).toEqual(before.pad);
    expect(silk[0]).toEqual(before.silk);
    expect(courtyard[0]).toEqual(before.courtyard);
  });

  it("only touches pads/silk within the footprint's own pad_range/silk_range", () => {
    const pads = parsePads(buffer(12, [0, 1, 1, 1, 1, 0, 0, 0, 0, 0, 1, 0, 0, 5, 1, 1, 1, 0, 0, 0, 0, 0, 1, 0]));
    const fp = footprint({ pad_range: [1, 2], silk_range: [0, 0] });
    mirrorFootprintGeometry(fp, pads, [], []);
    expect(pads[0].localY).toBeCloseTo(1); // untouched -- outside pad_range
    expect(pads[1].localY).toBeCloseTo(-5); // mirrored -- inside pad_range
  });
});

describe("footprintRelevantLayers", () => {
  it("unions copper/silk/courtyard sides from the footprint's own current geometry", () => {
    // Front pad (mask 1), back silk (mask 2), front courtyard (mask 1).
    const pads = parsePads(buffer(12, [0, 0, 0.5, 0.5, 1, 0, 0, 0, 0, 0, 1, 0]));
    const silk = parseSilk(buffer(6, [0, 0, 1, 1, 0.1, 2]));
    const courtyard = parseCourtyard(buffer(6, [0, 0, 1, 1, 0.05, 1]));
    const fp = footprint({ pad_range: [0, 1], silk_range: [0, 1], courtyard_range: [0, 1] });
    const layers = footprintRelevantLayers(fp, pads, silk, courtyard);
    expect(new Set(layers)).toEqual(new Set(["F.Cu", "B.SilkS", "F.CrtYd"]));
  });

  it("treats an inner/through-hole pad as gated by both F.Cu and B.Cu", () => {
    const pads = parsePads(buffer(12, [0, 0, 0.5, 0.5, 1, 0, 0, 0, 0, 0, 8, 0]));
    const fp = footprint({ pad_range: [0, 1] });
    const layers = footprintRelevantLayers(fp, pads, [], []);
    expect(new Set(layers)).toEqual(new Set(["F.Cu", "B.Cu"]));
  });

  it("returns an empty list for a footprint with no pad/silk/courtyard geometry", () => {
    const fp = footprint({ pad_range: [0, 0], silk_range: [0, 0], courtyard_range: [0, 0] });
    expect(footprintRelevantLayers(fp, [], [], [])).toEqual([]);
  });
});

describe("turnFootprintTo", () => {
  it("turns the footprint and every pad and text by the same delta", () => {
    const pads = parsePads(buffer(12, [1, 0, 1, 1, 1, 90, 0, 0, 0, 0, 1, 0]));
    const fp = footprint({
      pos: [5, 5, 90],
      pad_range: [0, 1],
      texts: [{ kind: "reference", text: "R1", at: [0, -1, 90], height: 1, thickness: 0.15, layer: "F.SilkS", mirror: false }],
    });
    turnFootprintTo(fp, pads, 180);
    expect(fp.pos).toEqual([5, 5, 180]);
    expect(pads[0].localAngle).toBe(180);
    expect(fp.texts[0].at[2]).toBe(180);
    turnFootprintTo(fp, pads, 90); // and back
    expect(pads[0].localAngle).toBe(90);
    expect(fp.texts[0].at[2]).toBe(90);
  });
});

describe("mirrorFootprintGeometry texts", () => {
  it("mirrors a footprint's texts like kicad.Flip and is self-inverse", () => {
    const fp = footprint({
      texts: [{ kind: "reference", text: "R1", at: [1, -2, 30], height: 1, thickness: 0.15, layer: "F.SilkS", mirror: false }],
    });
    mirrorFootprintGeometry(fp, [], [], []);
    expect(fp.texts[0]).toMatchObject({ at: [1, 2, 150], layer: "B.SilkS", mirror: true });
    mirrorFootprintGeometry(fp, [], [], []);
    expect(fp.texts[0]).toMatchObject({ at: [1, -2, 30], layer: "F.SilkS", mirror: false });
  });
});
