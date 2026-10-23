import { Text } from "pixi.js";

/**
 * World-space text sizes are millimetres (~1-2), so a Text built with
 * fontSize = mm rasterizes its glyph texture at ~1-2px tall and the camera
 * then magnifies that texture by the zoom factor -- an unreadable smear.
 * Rasterizing at TEXT_RASTER_SCALE times the size and scaling the display
 * object back down gives the texture enough pixels to stay legible across
 * the zoom range without re-rasterizing on every zoom step.
 */
export const TEXT_RASTER_SCALE = 32;

export function makeCrispText(text: string, fontSizeMm: number, fill: number): Text {
  const t = new Text({ text, style: { fontSize: fontSizeMm * TEXT_RASTER_SCALE, fill } });
  t.scale.set(1 / TEXT_RASTER_SCALE);
  return t;
}
