/**
 * Local -> world transform for a footprint's own geometry (pads, silk,
 * text): rotate by the footprint's angle, translate to the footprint's
 * position.
 *
 * Conventions, each checked against kicad-cli's own output on real corpus
 * boards (through-hole pad positions compared with `kicad-cli pcb export
 * drill` holes; text orientation with `kicad-cli pcb export svg`), not
 * assumed:
 *
 *  - Angles in the file are CCW as seen on screen. The Y axis points down,
 *    so a CCW rotation by `a` maps local (x, y) to
 *    (x cos a + y sin a, -x sin a + y cos a): +x maps to -y at 90 degrees.
 *    PixiJS' own `rotation` is clockwise on screen, so anything handed to a
 *    Pixi display object negates the file angle.
 *  - A back-side footprint is NOT mirrored at render time. KiCad stores a
 *    flipped footprint's pad/graphic coordinates already flipped (see
 *    backend/internal/kicad/flip.go: local y -> -y, angle -> 180 - angle,
 *    which together mirror the part across its anchor), so
 *    pos + R(angle) * local is already the correct world position.
 *  - Pad and text angles in the file are absolute board orientations, not
 *    relative to the footprint's own angle, so they are used as-is.
 */
import type { FootprintMeta } from "../shared/protocol";

export interface Point {
  x: number;
  y: number;
}

/** Rotates (x, y) CCW on screen by angleDeg, in the Y-down file frame. */
export function rotateCcw(p: Point, angleDeg: number): Point {
  const rad = (angleDeg * Math.PI) / 180;
  const cos = Math.cos(rad);
  const sin = Math.sin(rad);
  return { x: p.x * cos + p.y * sin, y: -p.x * sin + p.y * cos };
}

/** Maps one local point (relative to the footprint's own origin, unrotated,
 * exactly as the pads/silk buffers carry it) to world space. */
export function localToWorld(fp: FootprintMeta, local: Point): Point {
  const [fx, fy, angleDeg] = fp.pos;
  const r = rotateCcw(local, angleDeg);
  return { x: fx + r.x, y: fy + r.y };
}
