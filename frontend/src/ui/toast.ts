type Listener = (message: string) => void;

let listener: Listener | null = null;

/** Fire-and-forget global toast. Used by every "planned feature" screen's
 * inert affordances (§ui: "show only, say not implemented") so they don't
 * need a callback threaded down from App.tsx -- one <ToastHost/> mounted
 * once is the only subscriber. */
export function showToast(message: string): void {
  listener?.(message);
}

export function setToastListener(l: Listener | null): void {
  listener = l;
}

/** The standard message every not-yet-built control shows when clicked. */
export function notImplemented(feature: string): void {
  showToast(`${feature} — not implemented yet`);
}
