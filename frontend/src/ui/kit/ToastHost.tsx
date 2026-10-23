import { useEffect, useState } from "react";
import { setToastListener, type ToastMessage } from "../toast";

const DISPLAY_MS = 2600;
// A failure carries information the user has to read and act on, so it
// stays up longer than a passing confirmation.
const ERROR_DISPLAY_MS = 6000;

/** Mounted once in App.tsx, outside the view switch, so a toast survives a
 * screen change (e.g. clicking "not implemented" right before navigating
 * away). See ../toast.ts's own doc comment for why this is a tiny
 * module-level pub-sub instead of prop-drilled callbacks. */
export function ToastHost() {
  const [toast, setToast] = useState<ToastMessage | null>(null);

  useEffect(() => {
    setToastListener(setToast);
    return () => setToastListener(null);
  }, []);

  useEffect(() => {
    if (!toast) return undefined;
    const timer = setTimeout(() => setToast(null), toast.kind === "error" ? ERROR_DISPLAY_MS : DISPLAY_MS);
    return () => clearTimeout(timer);
  }, [toast]);

  if (!toast) return null;
  const isError = toast.kind === "error";

  return (
    <div
      role={isError ? "alert" : "status"}
      className={`fixed bottom-8 left-1/2 z-[70] flex max-w-[min(90vw,560px)] -translate-x-1/2 items-center gap-2.5 border bg-app-panel px-3 py-2 shadow-lg ${isError ? "border-err" : "border-app-line"}`}
    >
      <span className={`h-1.5 w-1.5 shrink-0 ${isError ? "bg-err" : "bg-ok"}`} />
      <span className="font-mono text-[11.5px] text-app-text">{toast.text}</span>
    </div>
  );
}
