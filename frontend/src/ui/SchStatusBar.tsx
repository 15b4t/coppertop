import { useEffect, useState } from "react";
import type { ConnectionState, SchematicViewerEngine } from "../engine/schematic/engine";
import { REJECTION_MESSAGES } from "./StatusBar";

export interface SchStatusBarProps {
  engine: SchematicViewerEngine;
}

const REJECTION_DISPLAY_MS = 4000;

/** Schematic-side counterpart of StatusBar.tsx -- the schematic canvas had
 * no bottom overlay at all before this, so a hover coordinate readout had
 * nowhere to live. */
export function SchStatusBar({ engine }: SchStatusBarProps) {
  const [state, setState] = useState<ConnectionState>("connecting");
  const [rejection, setRejection] = useState<string | null>(null);
  const [cursor, setCursor] = useState<{ xMm: number; yMm: number } | null>(null);

  useEffect(() => {
    const unsubs = [
      engine.events.on("connectionStateChanged", setState),
      engine.events.on("mutationRejected", ({ reason }) => setRejection(REJECTION_MESSAGES[reason])),
      engine.events.on("cursorMoved", setCursor),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  useEffect(() => {
    if (!rejection) return;
    const timer = setTimeout(() => setRejection(null), REJECTION_DISPLAY_MS);
    return () => clearTimeout(timer);
  }, [rejection]);

  return (
    <div className="absolute right-0 bottom-0 left-0 flex h-6 items-center justify-between border-t border-app-line bg-app-toolbar px-2.5 font-mono text-[10.5px] text-app-dim">
      <span>{rejection ? <span className="text-warn">{rejection}</span> : state}</span>
      <span className="text-app-faint tabular-nums">
        {cursor ? `${cursor.xMm.toFixed(2)}, ${cursor.yMm.toFixed(2)} mm` : ""}
      </span>
    </div>
  );
}
