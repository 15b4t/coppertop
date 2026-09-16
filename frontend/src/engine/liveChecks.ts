/**
 * Shared plumbing for client-side ("live") DRC/ERC checks -- pure TS, no
 * PixiJS/React import (same convention as grid.ts). The one piece every
 * rule-check function in pcbLiveChecks.ts/schematic/liveChecks.ts actually
 * has in common: wrapping a rule's matched items into the same Violation
 * shape the real kicad-cli-backed panels already use (shared/violations.ts).
 * Each rule's own scan logic stays its own small function -- the source
 * data (a FootprintMeta's TextItem vs. a Pad vs. a SchWire) differs too
 * much to force one fake-generic "check any object" interface over it.
 *
 * See tmp/planning/drc_erc_frontend_survey.md for which rules are worth a
 * live implementation at all (accepted rows) and why.
 */
import type { Violation, ViolationItem } from "../shared/violations";

export function groupIntoViolation(
  type: string,
  severity: "error" | "warning",
  description: string,
  items: ViolationItem[],
): Violation | null {
  if (items.length === 0) return null;
  return { type, severity, description, items };
}
