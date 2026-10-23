import { useEffect, useState } from "react";
import type { ConnectionState, PCBViewerEngine } from "../engine/engine";
import type { NackReason } from "../shared/protocol";

export interface StatusBarProps {
  engine: PCBViewerEngine;
}

// One line per reason (docs/architecture/session-and-protocol.md's
// closed NACK set) -- a NACK used to be
// visible only as a console.warn, so a rejected edit looked identical to a
// successful one from the user's side (the optimistic apply just quietly
// rolled back). "locked" is by far the most common in practice: real
// boards routinely have locked footprints (small.kicad_pcb has 4 of 44).
export const REJECTION_MESSAGES: Record<NackReason, string> = {
  locked: "This footprint is locked and can't be moved, rotated, or flipped.",
  no_write_lease: "This session is read-only -- another session holds the write lease.",
  stale_version: "Your view was out of sync with the server; reloading the current state.",
  unknown_target: "That footprint no longer exists on the server.",
  invalid_params: "The server rejected that change (invalid parameters).",
  rate_limited: "Too many changes too fast -- slow down a bit.",
};

const REJECTION_DISPLAY_MS = 4000;

export function StatusBar({ engine }: StatusBarProps) {
  const [state, setState] = useState<ConnectionState>("connecting");
  const [docVersion, setDocVersion] = useState(0);
  const [rejection, setRejection] = useState<string | null>(null);
  const [cursor, setCursor] = useState<{ xMm: number; yMm: number } | null>(null);

  useEffect(() => {
    const unsubs = [
      engine.events.on("connectionStateChanged", setState),
      engine.events.on("docVersionChanged", setDocVersion),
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
      <span className="text-app-faint">doc_version: {docVersion}</span>
    </div>
  );
}
