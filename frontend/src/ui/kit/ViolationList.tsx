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

/**
 * Shared violation-list rendering, used by DrcPanel.tsx (real kicad-cli DRC
 * output) and SchNetlistErcPanel.tsx (real kicad-cli ERC output), and by
 * both panels' new "Live findings" section (client-side liveChecks.ts
 * output) -- all four already produced/consumed the exact same shape
 * before this component existed as one place instead of two copies.
 */
export function ViolationList({ title, items, onJump }: ViolationListProps) {
  if (items.length === 0) return null;
  return (
    <div className="mb-3 flex flex-col gap-1.5">
      {title && (
        <span className="font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
          {title}
        </span>
      )}
      {items.map((v, vi) => (
        <div key={`${v.type}-${vi}`} className="border border-app-line-soft p-1.5">
          <div className="flex items-center justify-between gap-2 text-[12.5px] text-app-text">
            <span className="truncate">{v.description}</span>
            <span
              className={`shrink-0 font-mono text-[9.5px] tracking-wide uppercase ${
                v.severity === "error" ? "text-err" : "text-warn"
              }`}
            >
              {v.severity}
            </span>
          </div>
          {v.items.map((item, ii) => (
            <button
              key={`${item.uuid}-${ii}`}
              type="button"
              disabled={!item.on_canvas}
              onClick={() => onJump(item.pos)}
              title={item.on_canvas ? "Click to jump to this location" : "Not resolvable to a live object on canvas"}
              className="mt-0.5 block w-full cursor-pointer truncate pl-2 text-left font-mono text-[10.5px] text-app-dim hover:text-app-text disabled:cursor-default disabled:text-app-faint disabled:hover:text-app-faint"
            >
              {item.description}
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}
