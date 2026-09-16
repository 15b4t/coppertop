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
