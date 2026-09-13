import { useEffect } from "react";
import { Button, type ButtonVariant } from "./Button";

export interface ConfirmModalProps {
  title: string;
  body: React.ReactNode;
  confirmLabel: string;
  cancelLabel?: string;
  /** "dangerSolid" for an irreversible action (delete), "warningSolid" for
   * one that's reversible but worth a second look (importing a legacy
   * file read-only). */
  confirmVariant: Extract<ButtonVariant, "dangerSolid" | "warningSolid">;
  busy?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * A real modal for a destructive/risky action (QA-5, QA-6), replacing the
 * small inline text-swap confirmations those two review findings flagged --
 * an accidental click next to other row actions was too easy, and neither
 * had the visual weight the action deserved. Shared rather than one-off per
 * caller since both need the same backdrop/panel/Cancel-plus-one-colored-
 * action shape, just a different tone and copy.
 */
export function ConfirmModal({
  title,
  body,
  confirmLabel,
  cancelLabel = "Cancel",
  confirmVariant,
  busy,
  onConfirm,
  onCancel,
}: ConfirmModalProps) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onCancel();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onCancel]);

  return (
    <div
      className="fixed inset-0 z-[80] flex items-center justify-center bg-black/50 p-4"
      onClick={onCancel}
      role="presentation"
    >
      <div
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="confirm-modal-title"
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-sm border border-app-line bg-app-panel p-5 text-app-text shadow-xl"
      >
        <h2 id="confirm-modal-title" className="font-heading text-[17px] font-semibold">
          {title}
        </h2>
        <div className="mt-2 text-[13px] text-app-dim">{body}</div>
        <div className="mt-5 flex justify-end gap-2.5">
          <Button size="md" onClick={onCancel} disabled={busy}>
            {cancelLabel}
          </Button>
          <Button size="md" variant={confirmVariant} onClick={onConfirm} disabled={busy}>
            {busy ? "Working..." : confirmLabel}
          </Button>
        </div>
      </div>
    </div>
  );
}
