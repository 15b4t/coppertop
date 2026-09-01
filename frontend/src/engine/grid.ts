/**
 * Pure math for the visible alignment grid engine.ts draws over the
 * canvas. Kept separate from the PixiJS scene-graph wiring (a TilingSprite
 * lives at the `app.stage` level, not `this.world`, specifically so
 * `rebake()`'s `world.removeChildren()` never tears it down -- the grid is
 * camera-driven, not board-content-driven) so the spacing/offset math is
 * unit-testable on its own, the same split bake.ts/hittest.ts/zones.ts/
 * lift.ts already use for their own pure logic.
 */

/** 1-2-5-per-decade step sequence (0.1, 0.2, 0.5, 1, 2, 5, 10, ...),
 * anchored at `baseMm` so every displayed spacing is an exact multiple of
 * the actual snap grid -- a dot that isn't a real snap point would be
 * actively misleading, not just imprecise. */
function spacingAtStep(baseMm: number, step: number): number {
  const multipliers = [1, 2, 5];
  return baseMm * multipliers[((step % 3) + 3) % 3] * 10 ** Math.floor(step / 3);
}

/**
 * Picks the coarsest-to-finest step (starting from `baseMm` itself, never
 * finer) whose on-screen spacing lands in [minPx, maxPx] at the given
 * screen-pixels-per-board-mm scale -- the standard adaptive-grid technique
 * (Figma/Illustrator-style): dense enough to be useful, never so dense it
 * renders as visual noise when zoomed out over a whole board.
 */
export function pickGridSpacingMm(scalePxPerMm: number, baseMm = 0.1, minPx = 12, maxPx = 80): number {
  if (!(scalePxPerMm > 0)) return baseMm;
  let step = 0;
  while (spacingAtStep(baseMm, step) * scalePxPerMm < minPx) step++;
  while (step > 0 && spacingAtStep(baseMm, step) * scalePxPerMm > maxPx) step--;
  return spacingAtStep(baseMm, step);
}

/** Positive-only modulo (JS's `%` keeps the sign of the dividend, which
 * would misalign a TilingSprite's tilePosition every time the camera pans
 * to a negative screen offset). */
export function positiveMod(value: number, modulus: number): number {
  if (modulus <= 0) return 0;
  return ((value % modulus) + modulus) % modulus;
}
