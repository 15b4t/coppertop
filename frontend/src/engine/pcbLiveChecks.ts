/**
 * PCB-side live DRC checks -- see liveChecks.ts's own doc comment for the
 * shared plumbing these build on, and tmp/planning/drc_erc_frontend_survey.md
 * for why exactly these three (all "single-object property check" rows,
 * the survey's cheapest pattern: no spatial index, no net-class rule table
 * yet). Each function is called once per rebake() (engine.ts) over the
 * already-decoded footprint/pad/text arrays -- no new data structure.
 */
import type { FootprintMeta } from "../shared/protocol";
import type { Violation, ViolationItem } from "../shared/violations";
import type { Pad } from "./bake";
import { localToWorld } from "./transform";
import { groupIntoViolation } from "./liveChecks";

/** A common real fab minimum -- not read from any per-board/net-class rule
 * yet (that needs R-PCB-10's rule model wired to the client, a later
 * increment); flagged here rather than presented as board-configured. */
const MIN_ANNULAR_WIDTH_MM = 0.13;

/** mirrored_text_on_front_layer / nonmirrored_text_on_back_layer: front-side
 * text (F.*) should never be mirrored (reads backwards); back-side text
 * (B.*) should always be mirrored (so it reads correctly once the board is
 * flipped, CLAUDE.md's own back-side-render convention). */
export function checkMirroredText(footprints: FootprintMeta[]): Violation | null {
  const items: ViolationItem[] = [];
  for (const fp of footprints) {
    for (const t of fp.texts) {
      const front = t.layer.startsWith("F.");
      const back = t.layer.startsWith("B.");
      if ((front && t.mirror) || (back && !t.mirror)) {
        const pos = localToWorld(fp, { x: t.at[0], y: t.at[1] });
        items.push({
          description: `${fp.ref}: ${front ? "front" : "back"}-side text "${t.text}" is ${front ? "mirrored" : "not mirrored"}`,
          uuid: fp.uuid,
          on_canvas: true,
          pos,
        });
      }
    }
  }
  return groupIntoViolation(
    "mirrored_text_on_front_layer",
    "warning",
    "Mirrored/non-mirrored silkscreen text",
    items,
  );
}

/** through_hole_pad_without_hole: a pad flagged as through-hole (layerMask
 * 8, "all copper" -- bake.ts's padColorFor uses the same enum value) with
 * no drill defined. */
export function checkThroughHolePadWithoutHole(footprints: FootprintMeta[], pads: Pad[]): Violation | null {
  const items: ViolationItem[] = [];
  for (const fp of footprints) {
    const [start, end] = fp.pad_range;
    for (let i = start; i < end && i < pads.length; i++) {
      const pad = pads[i];
      if (pad.layerMask === 8 && pad.drillD === 0) {
        const pos = localToWorld(fp, { x: pad.localX, y: pad.localY });
        items.push({
          description: `${fp.ref}: through-hole pad with no drill defined`,
          uuid: fp.uuid,
          on_canvas: true,
          pos,
        });
      }
    }
  }
  return groupIntoViolation(
    "through_hole_pad_without_hole",
    "error",
    "Through-hole pads missing a drill",
    items,
  );
}

/** annular_width: copper ring around a pad's drill hole thinner than a
 * real fab minimum -- a real yield concern (thin rings crack). Circular
 * pads only for this pass (shape === 2); non-circular THT pads are rarer
 * and need a different width computation, left for later. */
export function checkAnnularWidth(footprints: FootprintMeta[], pads: Pad[]): Violation | null {
  const items: ViolationItem[] = [];
  for (const fp of footprints) {
    const [start, end] = fp.pad_range;
    for (let i = start; i < end && i < pads.length; i++) {
      const pad = pads[i];
      if (pad.shape !== 2 || pad.drillD <= 0) continue;
      const annularWidth = (pad.sizeW - pad.drillD) / 2;
      if (annularWidth < MIN_ANNULAR_WIDTH_MM) {
        const pos = localToWorld(fp, { x: pad.localX, y: pad.localY });
        items.push({
          description: `${fp.ref}: annular ring ${annularWidth.toFixed(3)}mm below ${MIN_ANNULAR_WIDTH_MM}mm minimum`,
          uuid: fp.uuid,
          on_canvas: true,
          pos,
        });
      }
    }
  }
  return groupIntoViolation("annular_width", "error", "Annular ring too thin", items);
}

export function runPcbLiveChecks(footprints: FootprintMeta[], pads: Pad[]): Violation[] {
  const results = [
    checkMirroredText(footprints),
    checkThroughHolePadWithoutHole(footprints, pads),
    checkAnnularWidth(footprints, pads),
  ];
  return results.filter((v): v is Violation => v !== null);
}
