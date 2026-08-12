import { useEffect, useState } from "react";
import type { ConnectionState, PCBViewerEngine } from "../engine/engine";

export interface StatusBarProps {
  engine: PCBViewerEngine;
}

export function StatusBar({ engine }: StatusBarProps) {
  const [state, setState] = useState<ConnectionState>("connecting");
  const [docVersion, setDocVersion] = useState(0);

  useEffect(() => {
    const unsubs = [
      engine.events.on("connectionStateChanged", setState),
      engine.events.on("docVersionChanged", setDocVersion),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  return (
    <div className="absolute right-0 bottom-0 left-0 flex justify-between bg-neutral-900/80 px-3 py-1 text-xs text-neutral-300">
      <span>{state}</span>
      <span className="text-neutral-500">doc_version: {docVersion}</span>
    </div>
  );
}
