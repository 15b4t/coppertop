import { Button } from "./kit";
import type { Theme } from "./theme";
import { notImplemented } from "./toast";

export interface SettingsScreenProps {
  onExit: () => void;
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
  /** Which editor Settings was opened from -- the two engines bind
   * genuinely different keyboard shortcuts (engine.ts's onKeyDown ignores
   * every Ctrl/Cmd combo; schematic/engine.ts's own onKeyDown is the only
   * one of the two that binds Ctrl/Cmd+Z/Y), so this picks the accurate
   * list rather than showing one that's half wrong. */
  from: "editor" | "schematic";
}

const EDITOR_ROWS: { label: string; value: string }[] = [
  { label: "Grid snap", value: "0.1 mm (fixed)" },
  { label: "Rotation snap", value: "90°" },
];

const PCB_SHORTCUTS: { key: string; label: string }[] = [
  { key: "R", label: "Rotate counter-clockwise" },
  { key: "Shift+R", label: "Rotate clockwise" },
  { key: "F", label: "Flip" },
  { key: "Delete", label: "Delete selection" },
  { key: "Escape", label: "Cancel current tool" },
  { key: "Enter", label: "Close zone polygon" },
];

const SCHEMATIC_SHORTCUTS: { key: string; label: string }[] = [
  { key: "Ctrl/Cmd+Z", label: "Undo" },
  { key: "Ctrl/Cmd+Shift+Z", label: "Redo" },
  { key: "R", label: "Rotate" },
  { key: "X", label: "Mirror horizontal" },
  { key: "Y", label: "Mirror vertical" },
  { key: "Delete", label: "Delete selection" },
  { key: "Escape", label: "Cancel current tool" },
];

/** Reachable from the PCB/schematic toolbar's gear icon (matches the ORTHO
 * mockup's project-bar "Project settings" button). Only the theme toggle
 * is real; everything else is either a genuine fixed fact about the
 * current engine (grid/rotation snap, keyboard shortcuts -- read from the
 * actual bound handlers, not guessed) or an inert "not implemented"
 * placeholder -- no fabricated editable controls for settings that don't
 * exist yet. */
export function SettingsScreen({ onExit, theme, onSetTheme, from }: SettingsScreenProps) {
  const shortcuts = from === "schematic" ? SCHEMATIC_SHORTCUTS : PCB_SHORTCUTS;

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      <header className="flex h-9 shrink-0 items-center border-b border-app-line bg-app-toolbar px-3">
        <button type="button" onClick={onExit} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
          ← Back
        </button>
      </header>

      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[900px] px-10 pt-9 pb-15">
          <h1 className="mb-6 text-[34px] leading-none">Settings</h1>

          <div className="grid grid-cols-2 gap-8">
            <div>
              <div className="mb-2 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                Editor
              </div>
              {EDITOR_ROWS.map((row) => (
                <div key={row.label} className="flex h-[34px] items-center gap-3 border-b border-app-line-soft">
                  <span className="flex-1 text-[12.5px]">{row.label}</span>
                  <span className="border border-app-line bg-app-sunk px-2 py-0.5 font-mono text-[11.5px]">
                    {row.value}
                  </span>
                </div>
              ))}
              <button
                type="button"
                onClick={() => notImplemented("Zen mode")}
                className="flex h-[34px] w-full cursor-pointer items-center gap-3 border-b border-app-line-soft text-left hover:bg-app-hover"
              >
                <span className="flex-1 text-[12.5px]">Zen mode (hide panels)</span>
                <span className="font-mono text-[11px] text-app-faint">not implemented</span>
              </button>
              <button
                type="button"
                onClick={() => notImplemented("Auto-save")}
                className="flex h-[34px] w-full cursor-pointer items-center gap-3 border-b border-app-line-soft text-left hover:bg-app-hover"
              >
                <span className="flex-1 text-[12.5px]">Auto-save</span>
                <span className="font-mono text-[11px] text-app-faint">not implemented</span>
              </button>

              <div className="mt-3 flex h-10 items-center gap-3">
                <span className="flex-1 text-[12.5px]">Theme</span>
                <Button variant={theme === "light" ? "solid" : "ghost"} size="md" onClick={() => onSetTheme("light")}>
                  Light
                </Button>
                <Button variant={theme === "dark" ? "solid" : "ghost"} size="md" onClick={() => onSetTheme("dark")}>
                  Dark
                </Button>
              </div>
            </div>

            <div>
              <div className="mb-2 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                Keyboard ({from === "schematic" ? "schematic" : "PCB"} editor)
              </div>
              {shortcuts.map((s) => (
                <div key={s.key} className="flex h-[26px] items-center gap-3 border-b border-app-line-soft">
                  <span className="w-28 shrink-0 font-mono text-[11px] text-app-accent">{s.key}</span>
                  <span className="flex-1 text-[12.5px] text-app-dim">{s.label}</span>
                </div>
              ))}
            </div>
          </div>
        </div>
      </main>
    </div>
  );
}
