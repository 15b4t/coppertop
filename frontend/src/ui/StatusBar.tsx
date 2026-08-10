import { useEffect, useState } from "react";
import type { ConnectionState, PCBViewerEngine } from "../engine/engine";

export interface StatusBarProps {
  engine: PCBViewerEngine;
}

export function StatusBar({ engine }: StatusBarProps) {
  const [state, setState] = useState<ConnectionState>("connecting");

  useEffect(() => engine.events.on("connectionStateChanged", setState), [engine]);

  return (
    <div className="absolute right-0 bottom-0 left-0 bg-neutral-900/80 px-3 py-1 text-xs text-neutral-300">
      {state}
    </div>
  );
}
