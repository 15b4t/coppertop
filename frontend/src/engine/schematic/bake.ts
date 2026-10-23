import { Container, Graphics, Text } from "pixi.js";
import type {
  Schematic,
  SchSymbolDef,
  SchSymbolInstance,
  SchLabel,
  SchText,
} from "../../ui/api";
import { pinEndpoint, symbolTransform } from "./transform";
import { SCH_THEME } from "./theme";
import { makeCrispText } from "../crispText";
import type { BBox } from "../hittest";

/** Default label/text font size (mm) -- schview.Label/schview.Text don't
 * carry the real per-node (effects (font (size ..))) value yet (a known
 * simplification, not an oversight: the corpus's own common default is
 * 1.27mm, seen repeatedly across all three real files). A future slice
 * that needs exact font-size fidelity should extend the backend extraction
 * first rather than guess a per-node value here. */
const DEFAULT_FONT_SIZE = 1.27;

/** Draws every wire as a single line into `g` (one Graphics layer, steady-
 * state geometry -- this engine is read-only, so "one Graphics per layer"
 * is a simplicity choice here, not the strict PCB-engine performance rule
 * ../engine.ts's own conventions are written for). */
export function bakeWires(g: Graphics, wires: Schematic["wires"]): void {
  for (const w of wires ?? []) {
    g.moveTo(w.x1, w.y1).lineTo(w.x2, w.y2).stroke({ width: 0.15, color: SCH_THEME.wire });
  }
}

/** Radius of KiCad's default 36 mil junction dot, so a junction reads as a
 * clear dot against a 0.15mm wire instead of a speck. */
const JUNCTION_RADIUS_MM = 0.4572;

export function bakeJunctions(g: Graphics, junctions: Schematic["junctions"]): void {
  for (const j of junctions ?? []) {
    g.circle(j.x, j.y, JUNCTION_RADIUS_MM).fill({ color: SCH_THEME.junction });
  }
}

/** KiCad draws a no-connect marker as a real "X" -- this is the actual
 * shape (two crossed diagonal lines), not a placeholder dot. */
export function bakeNoConnects(g: Graphics, noConnects: Schematic["no_connects"]): void {
  const r = 0.8;
  for (const nc of noConnects ?? []) {
    g.moveTo(nc.x - r, nc.y - r)
      .lineTo(nc.x + r, nc.y + r)
      .moveTo(nc.x - r, nc.y + r)
      .lineTo(nc.x + r, nc.y - r)
      .stroke({ width: 0.2, color: SCH_THEME.noConnect });
  }
}

/** Sheets render as plain labeled boxes -- Sheetfile is exposed on the
 * type but not walked into/parsed (a deliberate single-sheet-first scope
 * decision), so this is deliberately a
 * placeholder box, not a real child-sheet render. */
export function bakeSheets(g: Graphics, sheets: Schematic["sheets"]): void {
  for (const sh of sheets ?? []) {
    g.rect(sh.x, sh.y, sh.w, sh.h).stroke({ width: 0.15, color: SCH_THEME.sheet });
  }
}

function bakeSymbolDefGraphics(g: Graphics, def: SchSymbolDef, unit: number): void {
  for (const r of def.rectangles ?? []) {
    if (r.unit !== 0 && r.unit !== unit) continue;
    g.rect(Math.min(r.x1, r.x2), Math.min(r.y1, r.y2), Math.abs(r.x2 - r.x1), Math.abs(r.y2 - r.y1)).stroke({
      width: Math.max(r.stroke_width, 0.05),
      color: SCH_THEME.device,
    });
  }
  for (const c of def.circles ?? []) {
    if (c.unit !== 0 && c.unit !== unit) continue;
    g.circle(c.cx, c.cy, c.r).stroke({ width: Math.max(c.stroke_width, 0.05), color: SCH_THEME.device });
  }
  for (const p of def.polylines ?? []) {
    if (p.unit !== 0 && p.unit !== unit) continue;
    if (p.points.length === 0) continue;
    g.moveTo(p.points[0].x, p.points[0].y);
    for (const pt of p.points.slice(1)) g.lineTo(pt.x, pt.y);
    g.stroke({ width: Math.max(p.stroke_width, 0.05), color: SCH_THEME.device });
  }
  for (const pin of def.pins ?? []) {
    if (pin.unit !== 0 && pin.unit !== unit) continue;
    const end = pinEndpoint(pin);
    g.moveTo(pin.x, pin.y).lineTo(end.x, end.y).stroke({ width: 0.15, color: SCH_THEME.pin });
  }
}

/** Bakes one placed symbol instance's real body/pin graphics into its own
 * Container (position/rotation/scale from symbolTransform), unioning the
 * definition's unit-0 (shared) primitives with the instance's own placed
 * unit -- see SchSymbolDef's own doc comment in ui/api.ts. */
export function bakeSymbolInstance(sym: SchSymbolInstance, def: SchSymbolDef): Container {
  const container = new Container();
  const t = symbolTransform(sym);
  container.position.set(t.x, t.y);
  container.rotation = t.rotation;
  container.scale.set(t.scaleX, t.scaleY);

  const g = new Graphics();
  bakeSymbolDefGraphics(g, def, sym.unit);
  container.addChild(g);
  return container;
}

export function makeLabelText(l: SchLabel): Text {
  const t = makeCrispText(l.text, DEFAULT_FONT_SIZE, SCH_THEME.label);
  t.position.set(l.x, l.y);
  t.rotation = (l.angle * Math.PI) / 180;
  t.anchor.set(0, 0.5);
  return t;
}

export function makeFreeText(item: SchText): Text {
  const t = makeCrispText(item.value, DEFAULT_FONT_SIZE, SCH_THEME.text);
  t.position.set(item.x, item.y);
  t.rotation = (item.angle * Math.PI) / 180;
  t.anchor.set(0, 0.5);
  return t;
}

/** Reference + value labels for a placed symbol. The view model doesn't
 * carry each property's own `(at ...)`, so they sit to the right of the
 * symbol's world bbox, reference above value -- KiCad's own default
 * arrangement for a freshly placed two-pin part -- rather than at the
 * file's exact property positions. */
export function makeSymbolFieldTexts(sym: SchSymbolInstance, bbox: BBox): Text[] {
  if (!Number.isFinite(bbox.maxX)) return [];
  const cy = (bbox.minY + bbox.maxY) / 2;
  const x = bbox.maxX + DEFAULT_FONT_SIZE * 0.5;
  const out: Text[] = [];
  const add = (value: string, y: number) => {
    if (!value) return;
    const t = makeCrispText(value, DEFAULT_FONT_SIZE, SCH_THEME.text);
    t.position.set(x, y);
    t.anchor.set(0, 0.5);
    out.push(t);
  };
  add(sym.reference, cy - DEFAULT_FONT_SIZE * 0.6);
  add(sym.value, cy + DEFAULT_FONT_SIZE * 0.6);
  return out;
}
