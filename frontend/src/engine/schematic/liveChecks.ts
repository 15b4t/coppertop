/**
 * Schematic-side live ERC checks -- mirrors ../pcbLiveChecks.ts's shape and
 * reasoning. See tmp/planning/drc_erc_frontend_survey.md for why these
 * three (all "single-object property check" rows).
 */
import type { SchLabel, SchSymbolInstance, SchWire } from "../../ui/api";
import type { Violation, ViolationItem } from "../../shared/violations";
import { groupIntoViolation } from "../liveChecks";
import { positiveMod } from "../grid";

/** KiCad's real default schematic connection grid (1.27mm/50mil) -- already
 * cited this session as the schematic engine's own dot-grid base spacing
 * (engine.ts's updateGrid). No separate "connection grid" setting exists
 * in this project yet, so this is the same real value, not a new guess. */
const CONNECTION_GRID_MM = 1.27;
const GRID_EPS_MM = 0.01;

/** ERCE_UNANNOTATED: a placed symbol still has its pre-annotation reference
 * (e.g. "R?" instead of "R14"). */
export function checkUnannotatedReference(symbols: SchSymbolInstance[]): Violation | null {
  const items: ViolationItem[] = symbols
    .filter((s) => /\?$/.test(s.reference))
    .map((s) => ({
      description: `${s.reference || s.lib_id}: unannotated reference designator`,
      uuid: s.uuid,
      on_canvas: true,
      pos: { x: s.x, y: s.y },
    }));
  return groupIntoViolation("unannotated_reference", "warning", "Unannotated symbols", items);
}

/** ERCE_EMPTY_LABEL_NAME: a label placed with a blank name. */
export function checkEmptyLabel(labels: SchLabel[]): Violation | null {
  const items: ViolationItem[] = labels
    .filter((l) => l.text.trim() === "")
    .map((l) => ({
      description: "Label with an empty name",
      uuid: l.uuid,
      on_canvas: true,
      pos: { x: l.x, y: l.y },
    }));
  return groupIntoViolation("empty_label_name", "warning", "Empty labels", items);
}

/** ERCE_ENDPOINT_OFF_GRID, scoped to wire endpoints only for this pass (pin
 * endpoints need a per-symbol transform lookup -- a later increment). A
 * wire endpoint not landing on the real connection grid silently fails to
 * join a coincident-looking point. */
export function checkWireEndpointOffGrid(wires: SchWire[]): Violation | null {
  const offGrid = (v: number) => {
    const rem = positiveMod(v, CONNECTION_GRID_MM);
    const dist = Math.min(rem, CONNECTION_GRID_MM - rem);
    return dist > GRID_EPS_MM;
  };
  const items: ViolationItem[] = [];
  for (const w of wires) {
    if (offGrid(w.x1) || offGrid(w.y1)) {
      items.push({ description: "Wire endpoint off the connection grid", uuid: w.uuid, on_canvas: true, pos: { x: w.x1, y: w.y1 } });
    }
    if (offGrid(w.x2) || offGrid(w.y2)) {
      items.push({ description: "Wire endpoint off the connection grid", uuid: w.uuid, on_canvas: true, pos: { x: w.x2, y: w.y2 } });
    }
  }
  return groupIntoViolation("endpoint_off_grid", "warning", "Wire endpoints off-grid", items);
}

export function runSchematicLiveChecks(symbols: SchSymbolInstance[], labels: SchLabel[], wires: SchWire[]): Violation[] {
  const results = [
    checkUnannotatedReference(symbols),
    checkEmptyLabel(labels),
    checkWireEndpointOffGrid(wires),
  ];
  return results.filter((v): v is Violation => v !== null);
}
