import { useState } from "react";
import type { Violation } from "../../shared/violations";

export interface ViolationListProps {
  title?: string;
  items: Violation[];
  /** Jumps the canvas to a violation item's location -- both
   * PCBViewerEngine and SchematicViewerEngine expose `centerOn(x, y)`, so
   * callers just close over whichever engine they have rather than this
   * component importing either engine type. */
  onJump: (pos: { x: number; y: number }) => void;
}

interface Group {
  key: string;
  description: string;
  severity: string;
  violations: Violation[];
}

const SEVERITY_ORDER: Record<string, number> = { error: 0, warning: 1 };

/** Groups violations that are the same rule with the same message (e.g. one
 * "library not configured" warning per footprint), errors first, so one noisy
 * rule can't bury the real problems. */
function groupViolations(items: Violation[]): Group[] {
  const groups = new Map<string, Group>();
  for (const v of items) {
    const key = `${v.severity}|${v.type}|${v.description}`;
    const g = groups.get(key);
    if (g) g.violations.push(v);
    else groups.set(key, { key, description: v.description, severity: v.severity, violations: [v] });
  }
  return [...groups.values()].sort(
    (a, b) => (SEVERITY_ORDER[a.severity] ?? 2) - (SEVERITY_ORDER[b.severity] ?? 2),
  );
}

/**
 * Shared violation-list rendering, used by DrcPanel.tsx (real kicad-cli DRC
 * output) and SchNetlistErcPanel.tsx (real kicad-cli ERC output), and by
 * both panels' "Live findings" section (client-side liveChecks.ts output).
 *
 * Repeats of the same rule collapse into one expandable group with a count;
 * a title is clickable (jumps to the first location that resolves on the
 * canvas, or expands a multi-violation group) and wraps rather than being
 * cut off, so the full text is always readable.
 */
export function ViolationList({ title, items, onJump }: ViolationListProps) {
  const [open, setOpen] = useState<Record<string, boolean>>({});
  if (items.length === 0) return null;
  const groups = groupViolations(items);

  return (
    <div className="mb-3 flex flex-col gap-1.5">
      {title && (
        <span className="font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
          {title}
        </span>
      )}
      {groups.map((g) => {
        const many = g.violations.length > 1;
        const expanded = open[g.key] ?? !many;
        const firstJumpable = g.violations.flatMap((v) => v.items).find((it) => it.on_canvas);
        const onTitleClick = () => {
          if (many) setOpen((o) => ({ ...o, [g.key]: !expanded }));
          else if (firstJumpable) onJump(firstJumpable.pos);
        };
        return (
          <div key={g.key} className="border border-app-line-soft p-1.5">
            <button
              type="button"
              onClick={onTitleClick}
              aria-expanded={many ? expanded : undefined}
              title={g.description}
              className="flex w-full cursor-pointer items-start justify-between gap-2 text-left text-[12.5px] text-app-text hover:text-app-accent"
            >
              <span className="min-w-0 break-words">
                {many && <span className="mr-1 text-app-dim">{expanded ? "▾" : "▸"}</span>}
                {g.description}
                {many && <span className="ml-1.5 font-mono text-[10.5px] text-app-dim">×{g.violations.length}</span>}
              </span>
              <span
                className={`shrink-0 font-mono text-[9.5px] tracking-wide uppercase ${
                  g.severity === "error" ? "text-err" : "text-warn"
                }`}
              >
                {g.severity}
              </span>
            </button>
            {expanded &&
              g.violations.flatMap((v, vi) =>
                v.items.map((item, ii) => (
                  <button
                    key={`${vi}-${item.uuid}-${ii}`}
                    type="button"
                    disabled={!item.on_canvas}
                    onClick={() => onJump(item.pos)}
                    title={item.on_canvas ? "Click to jump to this location" : "Not resolvable to a live object on canvas"}
                    className="mt-0.5 block w-full cursor-pointer break-words pl-2 text-left font-mono text-[10.5px] text-app-dim hover:text-app-text disabled:cursor-default disabled:text-app-faint disabled:hover:text-app-faint"
                  >
                    {item.description}
                  </button>
                )),
              )}
          </div>
        );
      })}
    </div>
  );
}
