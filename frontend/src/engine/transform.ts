/**
 * Local -> world transform for a footprint's own geometry (pads, silk,
 * text): mirror (if on the back), rotate by the footprint's angle,
 * translate to the footprint's position.
 *
 * CLAUDE.md: "Back-side footprints render with scale.x = -1, which
 * inverts rotation sense and mirrors text; the engine applies the mirror
 * at the container level and negates the applied angle." At rest there is
 * no per-footprint container (§4.2: one Graphics per layer), so this
 * computes the identical result a real `container.scale.x = -1` +
 * `container.rotation = angle` would produce for a child at local (x, y)
 * -- mirror composed *before* rotation, matching how PixiJS (and any
 * standard 2D affine stack) applies a container's scale before its
 * rotation -- directly into world coordinates instead. The backend's
 * footprintBBox (internal/view/project.go) uses the same composition, so
 * bbox and rendering stay consistent with each other.
 */
import type { FootprintMeta } from "../shared/protocol";

export interface Point {
  x: number;
  y: number;
}

/** Maps one local point (relative to the footprint's own origin, unrotated,
 * unmirrored -- exactly as the pads/silk buffers carry it) to world space. */
export function localToWorld(fp: FootprintMeta, local: Point): Point {
  const [fx, fy, angleDeg] = fp.pos;
  const lx = fp.flipped ? -local.x : local.x;
  const rad = (angleDeg * Math.PI) / 180;
  const cos = Math.cos(rad);
  const sin = Math.sin(rad);
  return {
    x: fx + lx * cos - local.y * sin,
    y: fy + lx * sin + local.y * cos,
  };
}

/** Maps a local rotation angle (degrees, e.g. a pad's own local_angle) to
 * its effective world angle, for shapes whose orientation matters (rect,
 * roundrect, oval). Mirroring negates the angle (composed before the
 * footprint's own rotation is added) -- the same "inverts rotation sense"
 * CLAUDE.md states for the footprint itself, applied identically to its
 * children. */
export function localAngleToWorld(fp: FootprintMeta, localAngleDeg: number): number {
  const a = fp.flipped ? -localAngleDeg : localAngleDeg;
  return a + fp.pos[2];
}
