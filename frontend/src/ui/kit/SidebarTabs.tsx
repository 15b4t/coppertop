import { useState, type ReactNode } from "react";

export interface SidebarTab {
  id: string;
  label: string;
  content: ReactNode;
}

export interface SidebarTabsProps {
  tabs: SidebarTab[];
  side: "left" | "right";
  className?: string;
  /** Which tab id to open initially, instead of tabs[0] -- e.g. a "jump to
   * the Sync tab" nudge from outside the sidebar. Only read on mount; pass
   * a changing `key` on the SidebarTabs element from the caller if a later
   * jump needs to force it open again. */
  defaultTab?: string;
}

/**
 * The coppertop editor's two-panel tabbed sidebar: left holds structural/browsing panels (Layers,
 * Nets, ...), right holds selection-contextual panels (Properties, DRC).
 * Replaces the single stacked-accordion Sidebar.tsx used before this pass
 * -- every panel it switches between already existed; this only changes
 * how they're reached, not what they do.
 */
export function SidebarTabs({ tabs, side, className = "", defaultTab }: SidebarTabsProps) {
  const [activeId, setActiveId] = useState(defaultTab ?? tabs[0]?.id);
  const active = tabs.find((t) => t.id === activeId) ?? tabs[0];

  return (
    <aside
      className={`flex w-72 shrink-0 flex-col overflow-hidden bg-app-panel text-app-text ${
        side === "left" ? "border-r" : "border-l"
      } border-app-line ${className}`}
    >
      <div className="flex h-7 shrink-0 border-b border-app-line">
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => setActiveId(t.id)}
            className={`flex-1 cursor-pointer truncate border-b-2 px-1 font-heading text-[10.5px] font-semibold tracking-wide uppercase ${
              active?.id === t.id
                ? "border-app-accent text-app-text"
                : "border-transparent text-app-faint hover:text-app-dim"
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {tabs.map((t) => (
          <div key={t.id} hidden={t.id !== active?.id} className="h-full">
            {t.content}
          </div>
        ))}
      </div>
    </aside>
  );
}
