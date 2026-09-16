/**
 * Schematic-side live ERC checks -- mirrors ../pcbLiveChecks.ts's shape and
 * reasoning (all "single-object property check" rows,
 * tmp/planning/drc_erc_frontend_survey.md).
 *
 * Same hard invariant as ../pcbLiveChecks.ts: a live finding must be a
 * sound subset of what a real kicad-cli-backed ERC run would confirm --
 * never a false positive, even if it means missing something. No rule
 * here may stand in a hardcoded guess for a real per-project setting this
 * project doesn't actually model. An earlier version of this file shipped
 * ERCE_ENDPOINT_OFF_GRID against a hardcoded 1.27mm "connection grid"
 * constant -- pulled 2026-09-16 for exactly that reason: this project
 * doesn't track a per-project connection-grid setting anywhere, so a real
 * project using a different grid could get a false positive from it.
 * Re-add once that setting is actually modeled and readable client-side.
 */
import type { SchLabel, SchSymbolInstance } from "../../ui/api";
import type { Violation, ViolationItem } from "../../shared/violations";
import { groupIntoViolation } from "../liveChecks";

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

// ERCE_ENDPOINT_OFF_GRID was removed here (2026-09-16) -- see this file's
// own doc comment above.

export function runSchematicLiveChecks(symbols: SchSymbolInstance[], labels: SchLabel[]): Violation[] {
  const results = [checkUnannotatedReference(symbols), checkEmptyLabel(labels)];
  return results.filter((v): v is Violation => v !== null);
}
