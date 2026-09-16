/**
 * Spatial-grid hit testing over footprint bounding boxes. Pointer
 * events are disabled on all PixiJS children (eventMode = 'none'); this
 * module owns pointerdown -> grid bucket lookup -> candidate list ->
 * precise test, entirely independent of PixiJS so it's unit-testable on
 * its own.
 *
 * The bbox for each entry must be recomputed from current position/angle/
 * flip, not read from FootprintMeta.bbox as sent at BOARD_LOAD time -- that
 * field is never updated after a move/rotate/flip, optimistic or not, so
 * using it stale means clicking a footprint at its new location misses
 * entirely once it's been moved (see bake.ts's computeFootprintBBox, which
 * engine.ts's buildHitGrid calls for exactly this reason).
 */
import type { RealLayerId } from "./realLayers";

export interface BBox {
  minX: number;
  minY: number;
  maxX: number;
  maxY: number;
}

export interface HitTestEntry {
  uuid: string;
  bbox: BBox;
  /** Higher layers win hit-test ties ("top-most layer"). */
  layerOrder: number;
  /**
   * Every real KiCad layer (realLayers.ts) this entry's own geometry lives
   * on -- real-layer visibility's locked "hiding a layer also makes its
   * objects unselectable" decision. A segment/via/graphic/text always has
   * exactly one (or, for an inner/through-hole copper object, two under
   * OQ-5's "either" rule -- realLayers.ts's copperGroupsForMask); a
   * footprint gets the union of its own pads'/silk's/courtyard's current
   * sides (bake.ts's footprintRelevantLayers) -- the locked "footprints
   * stay one whole-bbox-clickable unit" design: a footprint becomes fully
   * unselectable only when NONE of its relevant layers are visible, not
   * when just one of several is hidden.
   *
   * Optional (not just possibly empty) because this module is shared with
   * the schematic engine (src/engine/schematic/engine.ts), whose own
   * entries have no PCB real layer at all and never go through
   * filterVisibleEntries below -- undefined there is simply never gated,
   * the same as an explicit empty array. A PCB entry with an empty array
   * (e.g. a footprint with no pads/silk/courtyard at all,
   * computeFootprintBBox's own rare fallback case) means the same thing:
   * "not gated by any real layer" -- see filterVisibleEntries's own doc
   * comment for why this must never be treated as "every layer in an empty
   * set is hidden."
   */
  layers?: RealLayerId[];
}

/**
 * Drops every entry whose relevant layers (HitTestEntry.layers) are ALL
 * currently hidden -- called once per rebuildHitGrid, BEFORE constructing
 * SpatialGrid, rather than threading a hiddenLayers set into SpatialGrid
 * itself: this keeps SpatialGrid's own API (and resolveMarquee, which reads
 * the same filtered hitGridEntries array this produces) untouched, since
 * both already just consume whatever entries list they're handed.
 *
 * An entry with an undefined or empty `layers` is NEVER hidden by this,
 * regardless of hiddenLayers' contents -- `layers.every(...)` on an empty
 * array is vacuously true, which would otherwise silently hide every "not
 * gated by any real layer" entry (e.g. a pad-less/silk-less/courtyard-less
 * footprint, or any schematic-engine entry) the moment ANY layer was
 * toggled off. The explicit checks below are what avoid that.
 */
export function filterVisibleEntries(
  entries: HitTestEntry[],
  hiddenLayers: ReadonlySet<RealLayerId>,
): HitTestEntry[] {
  return entries.filter((e) => !e.layers || e.layers.length === 0 || e.layers.some((l) => !hiddenLayers.has(l)));
}

function bboxArea(b: BBox): number {
  return Math.max(0, b.maxX - b.minX) * Math.max(0, b.maxY - b.minY);
}

/** Exported for marquee (box) select, engine.ts's resolveMarquee: a plain
 * bbox-vs-bbox overlap test (a point query is just a zero-area bbox, which
 * is why SpatialGrid.hitTest below doesn't need its own separate check). */
export function intersects(a: BBox, b: BBox): boolean {
  return a.minX <= b.maxX && a.maxX >= b.minX && a.minY <= b.maxY && a.maxY >= b.minY;
}

/**
 * SpatialGrid buckets entries by their bounding box so a point query only
 * has to scan the handful of entries sharing a bucket, not the whole
 * board. Bucket size is in the same units as the bboxes (board mm);
 * This is tuned to ~5mm against the benchmark corpus.
 */
export class SpatialGrid {
  private readonly bucketSize: number;
  private readonly buckets = new Map<string, HitTestEntry[]>();

  constructor(entries: HitTestEntry[], bucketSize = 5) {
    this.bucketSize = bucketSize;
    for (const entry of entries) {
      for (const key of this.bucketKeysFor(entry.bbox)) {
        const bucket = this.buckets.get(key);
        if (bucket) {
          bucket.push(entry);
        } else {
          this.buckets.set(key, [entry]);
        }
      }
    }
  }

  private bucketKey(bx: number, by: number): string {
    return `${bx},${by}`;
  }

  private bucketKeysFor(bbox: BBox): string[] {
    const x0 = Math.floor(bbox.minX / this.bucketSize);
    const x1 = Math.floor(bbox.maxX / this.bucketSize);
    const y0 = Math.floor(bbox.minY / this.bucketSize);
    const y1 = Math.floor(bbox.maxY / this.bucketSize);
    const keys: string[] = [];
    for (let bx = x0; bx <= x1; bx++) {
      for (let by = y0; by <= y1; by++) {
        keys.push(this.bucketKey(bx, by));
      }
    }
    return keys;
  }

  /**
   * Returns the entry a point hits, resolving overlapping candidates to
   * the smallest-area one, then the top-most layer. Returns null
   * if nothing at (x, y).
   */
  hitTest(x: number, y: number): HitTestEntry | null {
    const bucket = this.buckets.get(
      this.bucketKey(Math.floor(x / this.bucketSize), Math.floor(y / this.bucketSize)),
    );
    if (!bucket) return null;

    const point: BBox = { minX: x, maxX: x, minY: y, maxY: y };
    let best: HitTestEntry | null = null;
    let bestArea = Infinity;

    for (const entry of bucket) {
      if (!intersects(entry.bbox, point)) continue;
      const area = bboxArea(entry.bbox);
      if (
        best === null ||
        area < bestArea ||
        (area === bestArea && entry.layerOrder > best.layerOrder)
      ) {
        best = entry;
        bestArea = area;
      }
    }
    return best;
  }
}
