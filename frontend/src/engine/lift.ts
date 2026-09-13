/**
 * Drag lift / re-bake and grid snap.
 *
 * On pointerdown the engine lifts a footprint: its geometry is removed
 * from the baked layer buffers and re-emitted into a HotContainer in
 * local coordinates; pointermove transforms only, no geometry
 * recomputation; pointerup snaps and sends one mutation per gesture.
 *
 * The actual PixiJS container swap (steady-state buffers <-> HotContainer)
 * needs a live renderer to verify visually and isn't implemented here yet
 * -- what's real and tested below is the snap math and the "what do we
 * send on pointerup" computation, which is where a rounding or
 * float32-vs-float64 mistake would silently corrupt a save (CLAUDE.md's
 * frontend conventions: mutation coordinates must come from authoritative
 * float64 state, never a rendered float32 value).
 */

/** Snaps value to the nearest multiple of gridSize. gridSize <= 0 disables
 * snapping (per-drag modifier key). */
export function snap(value: number, gridSize: number): number {
  if (gridSize <= 0) return value;
  return Math.round(value / gridSize) * gridSize;
}

/** Snaps an angle in degrees to the nearest multiple of step. */
export function snapAngle(angle: number, step: number): number {
  if (step <= 0) return angle;
  return Math.round(angle / step) * step;
}

export interface Point {
  x: number;
  y: number;
}

/**
 * DragSession computes the snapped end state of a drag/rotate gesture from
 * float64 authoritative state plus an accumulated pointer delta. It holds
 * no PixiJS references and touches no float32 render values, by design.
 */
export class DragSession {
  constructor(
    private readonly gridSize = 0.1,
    private readonly angleStep = 90,
  ) {}

  /** Snap reference is the footprint origin: dx/dy are added to the
   * origin's authoritative start position before snapping. */
  computePosition(start: Point, delta: Point, snapEnabled = true): Point {
    const x = start.x + delta.x;
    const y = start.y + delta.y;
    if (!snapEnabled) return { x, y };
    return { x: snap(x, this.gridSize), y: snap(y, this.gridSize) };
  }

  computeAngle(startAngle: number, deltaAngle: number, snapEnabled = true): number {
    const angle = startAngle + deltaAngle;
    if (!snapEnabled) return angle;
    return snapAngle(angle, this.angleStep);
  }
}
