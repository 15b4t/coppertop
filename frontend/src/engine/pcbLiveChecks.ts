/**
 * PCB-side live DRC checks -- see liveChecks.ts's own doc comment for the
 * shared plumbing these build on, and tmp/planning/drc_erc_frontend_survey.md
 * for why exactly these (all "single-object property check" rows, the
 * survey's cheapest pattern). Each function is called once per rebake()
 * (engine.ts) over the already-decoded footprint/pad/text arrays -- no new
 * data structure.
 *
 * Hard invariant for every rule in this file: a live finding must be a
 * sound subset of what the real kicad-cli-backed DRC panel would confirm --
 * missing a violation the server catches is fine (this engine is advisory,
 * not authoritative), but flagging one the server run doesn't confirm is
 * not acceptable at any rate. Concretely: no rule here may depend on a
 * hardcoded stand-in for a real per-board/net-class design-rule value
 * (annular width, track width minimums, etc.) -- this project doesn't
 * model those board-wide constraints server-side at all yet (checked
 * 2026-09-16: backend/internal/kicadpro has real per-net-class
 * TrackWidth/ViaDiameter/ViaDrill/Clearance, but no board-wide minimum
 * annular width or equivalent), so a rule needing one either reads the
 * real configured value once that modeling exists, or doesn't ship here at
 * all. An earlier version of this file shipped an annular-width check
 * against a hardcoded 0.13mm constant -- pulled for exactly this reason,
 * not because the idea is wrong, only because nothing real backs the
 * number yet. */

import type { FootprintMeta } from "../shared/protocol";
import type { Violation, ViolationItem } from "../shared/violations";
import type { Pad } from "./bake";
import { localToWorld } from "./transform";
import { groupIntoViolation } from "./liveChecks";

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

// annular_width was removed here (2026-09-16) -- it depended on a hardcoded
// stand-in minimum with no real per-board rule behind it. See this file's
// own doc comment above. Re-add once a real board-wide minimum-annular-
// width design rule exists server-side and is readable client-side.

export function runPcbLiveChecks(footprints: FootprintMeta[], pads: Pad[]): Violation[] {
  const results = [checkMirroredText(footprints), checkThroughHolePadWithoutHole(footprints, pads)];
  return results.filter((v): v is Violation => v !== null);
}
