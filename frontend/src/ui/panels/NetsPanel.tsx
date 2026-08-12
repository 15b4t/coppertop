import { useEffect, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import { PanelSection } from "./PanelSection";

export interface NetsPanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * Lists the board's nets (already sent in BOARD_LOAD_META -- §6.2's
 * `nets: { "0": "", "1": "GND", ... }`) and lets clicking one highlight its
 * copper (engine.setHighlightedNet), dimming everything else the same way
 * KiCad's own net highlight does. Net 0 is always the unconnected/no-net
 * placeholder (empty name), per the spec's own example payload.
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
    <PanelSection title="Nets" badge={entries.length ? String(entries.length) : undefined}>
      {entries.length === 0 ? (
        <p className="text-xs text-neutral-500">No named nets.</p>
      ) : (
        <ul className="flex max-h-48 flex-col gap-0.5 overflow-y-auto">
          {entries.map((net) => (
            <li key={net.id}>
              <button
                type="button"
                onClick={() => select(net.id)}
                disabled={!engine}
                className={`w-full truncate rounded px-1.5 py-0.5 text-left text-xs ${
                  highlighted === net.id
                    ? "bg-blue-700/40 text-blue-200"
                    : "text-neutral-300 hover:bg-neutral-800"
                }`}
                title={net.name}
              >
                {net.name}
              </button>
            </li>
          ))}
        </ul>
      )}
    </PanelSection>
  );
}
