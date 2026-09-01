import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";

export interface NetsPanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * Lists the board's nets (already sent in BOARD_LOAD_META -- §6.2's
 * `nets: { "0": "", "1": "GND", ... }`) and lets clicking one highlight its
 * copper (engine.setHighlightedNet), dimming everything else the same way
 * KiCad's own net highlight does. Net 0 is always the unconnected/no-net
 * placeholder (empty name), per the spec's own example payload. Lives
 * directly in the sidebar's "Nets" tab (Sidebar.tsx) -- no PanelSection
 * wrapper, since the tab itself is the section label.
 */
export function NetsPanel({ engine }: NetsPanelProps) {
  const [nets, setNets] = useState<Record<string, string>>({});
  const [highlighted, setHighlighted] = useState<number | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const refresh = () => setNets(engine.boardMeta?.nets ?? {});
    refresh();
    return engine.events.on("docVersionChanged", refresh);
  }, [engine]);

  const entries = Object.entries(nets)
    .map(([id, name]) => ({ id: Number(id), name }))
    .filter((n) => n.name)
    .sort((a, b) => a.name.localeCompare(b.name));

  const select = (id: number) => {
    const next = highlighted === id ? null : id;
    setHighlighted(next);
    engine?.setHighlightedNet(next);
  };

  return (
    <div>
      <div className="px-2.5 pt-2.5 pb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
        Nets · {entries.length}
      </div>
      {entries.length === 0 ? (
        <p className="px-2.5 text-xs text-app-faint">No named nets.</p>
      ) : (
        <ul>
          {entries.map((net) => (
            <li key={net.id}>
              <button
                type="button"
                onClick={() => select(net.id)}
                disabled={!engine}
                title={net.name}
                className={`flex h-7 w-full cursor-pointer items-center gap-2 border-b border-app-line-soft px-2.5 text-left font-mono text-[11.5px] ${
                  highlighted === net.id ? "bg-app-accent-soft text-app-accent" : "text-app-text hover:bg-app-hover"
                }`}
              >
                <span className="truncate">{net.name}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
