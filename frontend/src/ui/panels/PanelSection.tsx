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
    <section className="border-b border-app-line">
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        className="flex w-full items-center justify-between px-2.5 py-2 text-left font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase hover:text-app-text"
      >
        <span className="flex items-center gap-2">
          {title}
          {badge && (
            <span className="border border-app-line bg-app-sunk px-1.5 py-0.5 font-mono text-[9.5px] font-normal tracking-normal text-app-faint normal-case">
              {badge}
            </span>
          )}
        </span>
        <ChevronDownIcon
          width={13}
          height={13}
          className={`shrink-0 transition-transform ${open ? "" : "-rotate-90"}`}
        />
      </button>
      {open && <div className="px-2.5 pb-3">{children}</div>}
    </section>
  );
}
