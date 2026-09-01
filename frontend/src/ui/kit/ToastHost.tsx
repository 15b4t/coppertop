import { useEffect, useState } from "react";
import { setToastListener } from "../toast";

const DISPLAY_MS = 2600;

/** Mounted once in App.tsx, outside the view switch, so a toast survives a
 * screen change (e.g. clicking "not implemented" right before navigating
 * away). See ../toast.ts's own doc comment for why this is a tiny
 * module-level pub-sub instead of prop-drilled callbacks. */
export function ToastHost() {
  const [message, setMessage] = useState<string | null>(null);

  useEffect(() => {
    setToastListener(setMessage);
    return () => setToastListener(null);
  }, []);

  useEffect(() => {
    if (!message) return undefined;
    const timer = setTimeout(() => setMessage(null), DISPLAY_MS);
    return () => clearTimeout(timer);
  }, [message]);

  if (!message) return null;

  return (
    <div className="fixed bottom-8 left-1/2 z-[70] flex -translate-x-1/2 items-center gap-2.5 border border-app-line bg-app-panel px-3 py-2 shadow-lg">
      <span className="h-1.5 w-1.5 shrink-0 bg-ok" />
      <span className="font-mono text-[11.5px] text-app-text">{message}</span>
    </div>
  );
}
