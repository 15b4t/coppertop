/** World transform for one placed schematic symbol instance's local-frame
 * body/pin geometry (position, rotation in radians, and mirror as a
 * per-axis scale) -- the container-level transform a caller applies before
 * drawing a SchSymbolDef's rectangles/circles/polylines/pins, which are all
 * expressed in the symbol's own local coordinate frame.
 *
 * Mirror is composed before rotation, and mirroring negates the applied
 * angle -- this is the same rule ../transform.ts already established and
 * verified for PCB back-side footprints (T-10/T-11: "the engine applies
 * the mirror at the container level and negates the applied angle").
 *
 * OQ: this specific mirror-x/mirror-y axis assignment and mirror-before-
 * rotate composition has NOT been independently re-verified against real
 * KiCad eeschema source the way the PCB-side rule was (attempted during
 * this slice; KiCad's own sch_io_kicad_sexpr_parser.cpp is large enough
 * that the placed-symbol-instance mirror-handling code could not be
 * reliably located via automated fetch). Applied here as the
 * least-guessed default available: reusing this codebase's own
 * already-verified PCB rule rather than inventing an unrelated one. Real
 * corpus files do exercise both `(mirror x)` and `(mirror y)` (see
 * backend/testdata/schematics/*.kicad_sch) -- confirm against a real KiCad
 * eeschema screenshot of one of those files before this engine gains any
 * feature whose correctness depends on exact mirror fidelity.
 */
export interface SymbolInstancePose {
  x: number;
  y: number;
  angle: number;
  mirror?: string;
}

export interface WorldTransform {
  x: number;
  y: number;
  rotation: number; // radians
  scaleX: number;
  scaleY: number;
}

/** A pin's local-frame endpoint (the body/root end, `length` away from its
 * own `(at x y angle)` connection point) -- direct angleDeg*PI/180 ->
 * cos/sin, no sign flip, same convention as symbolTransform's own rotation
 * above and ../transform.ts's footprint rotation. Verified against three
 * real pins in the corpus by checking the computed endpoint lands exactly
 * on its own symbol body's real rectangle edge (see bake.ts's own comment
 * for the specific pins checked) -- an earlier draft of this formula
 * negated the Y term, which is wrong; don't reintroduce that without
 * re-checking against a real pin first.
 */
export function pinEndpoint(pin: { x: number; y: number; angle: number; length: number }): { x: number; y: number } {
  const rad = (pin.angle * Math.PI) / 180;
  return { x: pin.x + pin.length * Math.cos(rad), y: pin.y + pin.length * Math.sin(rad) };
}

/** Maps a local-frame point (e.g. a symbol body rectangle corner, or a
 * pin endpoint) through an already-computed WorldTransform -- the point
 * counterpart of symbolTransform itself, needed for hit-test bounding
 * boxes (hitbbox.ts) since a selectable symbol's real extent is its body
 * graphics' world-space bounds, not just its origin. */
export function applyWorldTransform(local: { x: number; y: number }, t: WorldTransform): { x: number; y: number } {
  const cos = Math.cos(t.rotation);
  const sin = Math.sin(t.rotation);
  const sx = local.x * t.scaleX;
  const sy = local.y * t.scaleY;
  return {
    x: t.x + sx * cos - sy * sin,
    y: t.y + sx * sin + sy * cos,
  };
}

export function symbolTransform(pose: SymbolInstancePose): WorldTransform {
  let scaleX = 1;
  let scaleY = 1;
  let angleDeg = pose.angle;
  if (pose.mirror === "y") {
    scaleX = -1;
    angleDeg = -angleDeg;
  } else if (pose.mirror === "x") {
    scaleY = -1;
    angleDeg = -angleDeg;
  }
  return { x: pose.x, y: pose.y, rotation: (angleDeg * Math.PI) / 180, scaleX, scaleY };
}
