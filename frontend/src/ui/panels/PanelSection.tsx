import { useState } from "react";
import { ChevronDownIcon } from "../icons";

export interface PanelSectionProps {
  title: string;
  /** Shown next to the title, e.g. a count badge or "Phase 2" marker. */
  badge?: string;
  defaultOpen?: boolean;
  children: React.ReactNode;
}

/**
 * A collapsible sidebar section, the unit the sidebar's panels (layers,
 * selection inspector, nets, DRC) are built from -- this is the "room for
 * expansion" structure: adding a new panel later is one more PanelSection,
 * not a redesign of the sidebar itself.
 */
export function PanelSection({ title, badge, defaultOpen = true, children }: PanelSectionProps) {
  const [open, setOpen] = useState(defaultOpen);

  return (
    <section className="border-b border-neutral-800">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center justify-between px-3 py-2 text-left text-xs font-semibold tracking-wide text-neutral-400 uppercase hover:text-neutral-200"
      >
        <span className="flex items-center gap-2">
          {title}
          {badge && (
            <span className="rounded-full bg-neutral-800 px-1.5 py-0.5 text-[10px] font-normal text-neutral-400 normal-case">
              {badge}
            </span>
          )}
        </span>
        <ChevronDownIcon
          width={14}
          height={14}
          className={`shrink-0 transition-transform ${open ? "" : "-rotate-90"}`}
        />
      </button>
      {open && <div className="px-3 pb-3">{children}</div>}
    </section>
  );
}
