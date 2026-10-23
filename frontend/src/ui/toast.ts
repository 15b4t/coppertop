export type ToastKind = "info" | "error";

export interface ToastMessage {
  text: string;
  kind: ToastKind;
}

type Listener = (toast: ToastMessage) => void;

let listener: Listener | null = null;

/** Fire-and-forget global toast. Used by every "planned feature" screen's
 * inert affordances ("show only, say not implemented") so they don't
 * need a callback threaded down from App.tsx -- one <ToastHost/> mounted
 * once is the only subscriber. */
export function showToast(message: string): void {
  listener?.({ text: message, kind: "info" });
}

/** Same as showToast, but styled as a failure and kept on screen longer. */
export function showError(message: string): void {
  listener?.({ text: message, kind: "error" });
}

export function setToastListener(l: Listener | null): void {
  listener = l;
}

/** The standard message every not-yet-built control shows when clicked. */
export function notImplemented(feature: string): void {
  showToast(`${feature} — not implemented yet`);
}
