/**
 * Chunked earcut triangulation of zone fill polygons at hydrate (§4.5).
 *
 * Known gap: backend/internal/view does not extract zone_fill geometry
 * yet -- OQ-4 (docs/architecture_phase_01.md §11, how KiCad represents
 * fill holes) is still open, and resolving it needs real zone data the
 * backend doesn't send. What's implemented here is the triangulation
 * contract itself (earcut(vertices, holeIndices, 2), exactly as the
 * server is meant to hand it over) and the frame-chunking scheduler, both
 * fully real and independent of whether zone data exists yet.
 */
import earcut from "earcut";

export interface ZoneFillBuffer {
  /** Concatenated rings, flattened x,y pairs -- earcut's own contract. */
  vertices: ArrayLike<number>;
  holeIndices: number[];
}

/** Triangulates one zone fill polygon. §4.5: "not a parallel holes list
 * as in v1.0.0" -- vertices are one flat ring buffer, holeIndices marks
 * where each hole ring starts within it. */
export function triangulate(zone: ZoneFillBuffer): Uint32Array {
  return new Uint32Array(earcut(Array.from(zone.vertices), zone.holeIndices, 2));
}

/**
 * Runs process over every item in budgetMs-sized time slices, yielding to
 * the event loop between slices via requestAnimationFrame (falling back
 * to setTimeout where that's unavailable, e.g. in tests) so triangulating
 * many zones doesn't block first paint (§4.5: "chunked across frames,
 * <=4ms per chunk").
 */
export function runChunked<T>(items: T[], process: (item: T) => void, budgetMs = 4): Promise<void> {
  return new Promise((resolve) => {
    if (items.length === 0) {
      resolve();
      return;
    }
    let i = 0;
    function step(): void {
      const start = now();
      // do/while, not while: guarantees forward progress even when
      // budgetMs is 0 or the clock's resolution is coarser than the
      // budget, so a tiny budget can never stall the scheduler forever.
      do {
        process(items[i]);
        i++;
      } while (i < items.length && now() - start < budgetMs);

      if (i >= items.length) {
        resolve();
        return;
      }
      schedule(step);
    }
    step();
  });
}

function now(): number {
  return typeof performance !== "undefined" ? performance.now() : Date.now();
}

function schedule(fn: () => void): void {
  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(fn);
  } else {
    setTimeout(fn, 0);
  }
}
