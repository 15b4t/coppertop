import { useEffect, useMemo, useState } from "react";
import { notImplemented } from "./toast";

export interface Command {
  id: string;
  label: string;
  group: string;
  key?: string;
  /** Commands that actually do something vs. ones that exist to show
   * where a planned feature will eventually live (§ui: "show only, say
   * not implemented"). An unimplemented command still runs `run` -- it's
   * just a no-op the caller can leave as `() => {}` -- the toast is shown
   * here, not by the caller, so every screen gets identical wording. */
  implemented: boolean;
  run: () => void;
}

export interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
  commands: Command[];
}

/**
 * Global ⌘K/Ctrl+K palette (tmp/design's ORTHO mockup: "Search or run a
 * command"). Mounted once in App.tsx; the command list is assembled fresh
 * per render from whatever the current view actually supports, so it
 * never lists a command for a screen that isn't showing.
 */
export function CommandPalette({ open, onClose, commands }: CommandPaletteProps) {
  const [query, setQuery] = useState("");

  useEffect(() => {
    if (!open) return undefined;
    // eslint-disable-next-line react-hooks/set-state-in-effect -- resetting local query for a fresh open, not reacting to external state
    setQuery("");
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onClose]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    return commands.filter(
      (c) => c.label.toLowerCase().includes(q) || c.group.toLowerCase().includes(q) || c.id.toLowerCase().includes(q),
    );
  }, [commands, query]);

  if (!open) return null;

  const run = (c: Command) => {
    onClose();
    c.run();
    if (!c.implemented) notImplemented(c.label);
  };

  return (
    <div className="fixed inset-0 z-[60] flex items-start justify-center bg-black/30 pt-[88px]" onClick={onClose}>
      <div
        className="flex max-h-[70vh] w-[620px] max-w-[92vw] flex-col border border-app-line bg-app-panel shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex h-11 items-center gap-2 border-b border-app-line px-3">
          <span className="font-mono text-[13px] text-app-accent">&gt;</span>
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search or run a command"
            className="flex-1 bg-transparent text-[15px] text-app-text outline-none"
          />
          <span className="border border-app-line px-1 font-mono text-[10px] text-app-faint">esc</span>
        </div>
        <div className="min-h-0 overflow-auto">
          {filtered.length === 0 ? (
            <p className="p-4 text-sm text-app-dim">No matching commands.</p>
          ) : (
            filtered.map((c) => (
              <button
                key={c.id}
                type="button"
                onClick={() => run(c)}
                className="flex w-full cursor-pointer items-center gap-3 px-3 py-2 text-left hover:bg-app-hover"
              >
                <span className={`w-4 text-center font-mono text-xs ${c.implemented ? "text-app-accent" : "text-app-faint"}`}>
                  {c.implemented ? "›" : "·"}
                </span>
                <span className="flex-1 truncate text-[13px] text-app-text">{c.label}</span>
                {!c.implemented && (
                  <span className="font-mono text-[9.5px] tracking-wide text-app-faint uppercase">not implemented</span>
                )}
                <span className="font-mono text-[10px] text-app-faint">{c.group}</span>
                {c.key && <span className="min-w-[44px] text-right font-mono text-[10px] text-app-dim">{c.key}</span>}
              </button>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
