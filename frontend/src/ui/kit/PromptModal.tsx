import { useEffect, useState } from "react";
import { Button } from "./Button";

export interface PromptModalProps {
  title: string;
  label: string;
  confirmLabel: string;
  initialValue?: string;
  onSubmit: (value: string) => void;
  onCancel: () => void;
}

/**
 * A themed single-line text prompt, replacing the browser's native
 * window.prompt (unthemed, blocking, and unusable from automation). Escape
 * or a backdrop click cancels; Enter submits a non-blank value.
 */
export function PromptModal({ title, label, confirmLabel, initialValue = "", onSubmit, onCancel }: PromptModalProps) {
  const [value, setValue] = useState(initialValue);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onCancel]);

  const trimmed = value.trim();

  return (
    <div className="fixed inset-0 z-[80] flex items-center justify-center bg-black/50 p-4" onClick={onCancel} role="presentation">
      <form
        role="dialog"
        aria-modal="true"
        aria-labelledby="prompt-modal-title"
        onClick={(e) => e.stopPropagation()}
        onSubmit={(e) => {
          e.preventDefault();
          if (trimmed) onSubmit(trimmed);
        }}
        className="w-full max-w-sm border border-app-line bg-app-panel p-5 text-app-text shadow-xl"
      >
        <h2 id="prompt-modal-title" className="font-heading text-[17px] font-semibold">
          {title}
        </h2>
        <label className="mt-3 flex flex-col gap-1 text-xs text-app-dim">
          {label}
          <input
            autoFocus
            value={value}
            onChange={(e) => setValue(e.target.value)}
            className="border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
          />
        </label>
        <div className="mt-5 flex justify-end gap-2.5">
          <Button size="md" onClick={onCancel}>
            Cancel
          </Button>
          <Button type="submit" size="md" variant="solid" disabled={!trimmed}>
            {confirmLabel}
          </Button>
        </div>
      </form>
    </div>
  );
}
