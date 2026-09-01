import { useState } from "react";
import { downloadBOM, downloadDrill, downloadFabDrawing, downloadGerbers, downloadPosition, type UploadResponse } from "./api";
import { Button, IconButton } from "./kit";
import type { Theme } from "./theme";
import { notImplemented, showToast } from "./toast";

export interface ManufacturingScreenProps {
  project: UploadResponse;
  onExit: () => void;
  theme: Theme;
  onToggleTheme: () => void;
}

const GATES = [
  "DRC clean",
  "ERC clean",
  "All footprints assigned",
  "Zones filled",
  "Schematic ↔ PCB in sync",
];

interface Output {
  label: string;
  format: string;
  download?: (projectId: string) => Promise<void>;
}

const OUTPUTS: Output[] = [
  { label: "Gerber files", format: ".zip", download: downloadGerbers },
  { label: "Drill files (Excellon)", format: ".zip", download: downloadDrill },
  { label: "Pick and place", format: ".csv", download: downloadPosition },
  { label: "Bill of materials", format: ".csv", download: downloadBOM },
  { label: "Fabrication drawing", format: ".pdf", download: downloadFabDrawing },
];

/**
 * A preview of where manufacturing export will live (Phase 5). All five
 * outputs are real now (Track 2.1-2.3, tmp/planning/
 * architecture_and_ai_feature_build_checklist.md): each kicad-cli argv
 * shape was verified against a real board/schematic in internal/batch
 * before its endpoint was wired here. Bill of materials reads from the
 * project's schematic (not the board) and surfaces an honest error if none
 * exists yet, same as the netlist/ERC panels. The pre-flight gates on the
 * left stay inert by design: §ui "show only, say not implemented" rather
 * than fabricating pass/fail status -- they need a real aggregated
 * DRC/ERC/sync endpoint (Track 2.4) this screen doesn't call yet.
 */
export function ManufacturingScreen({ project, onExit, theme, onToggleTheme }: ManufacturingScreenProps) {
  const [downloading, setDownloading] = useState<string | null>(null);

  const handleDownload = async (o: Output) => {
    if (!o.download) {
      notImplemented(o.label);
      return;
    }
    setDownloading(o.label);
    try {
      await o.download(project.id);
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setDownloading(null);
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      <header className="flex h-9 shrink-0 items-center justify-between border-b border-app-line bg-app-toolbar px-3">
        <button type="button" onClick={onExit} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
          ← Back
        </button>
        <IconButton
          title={theme === "light" ? "Switch to dark chrome" : "Switch to light chrome"}
          onClick={onToggleTheme}
        >
          {theme === "light" ? "☾" : "☀"}
        </IconButton>
      </header>

      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[940px] px-10 pt-9 pb-15">
          <h1 className="mb-1 text-[34px] leading-none">Manufacturing</h1>
          <p className="mb-6 text-[13px] text-app-dim">
            Every output on the right is a real kicad-cli export (Phase 5). Pre-flight gates and a combined
            &ldquo;Generate package&rdquo; download aren&rsquo;t built yet — see docs/ROADMAP.md.
          </p>

          <div className="grid grid-cols-2 gap-7">
            <div>
              <div className="mb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                Pre-flight
              </div>
              {GATES.map((label) => (
                <button
                  key={label}
                  type="button"
                  onClick={() => notImplemented(label)}
                  className="flex h-8 w-full cursor-pointer items-center gap-2.5 border-b border-app-line-soft px-1 text-left hover:bg-app-hover"
                >
                  <span className="text-app-faint">🔒</span>
                  <span className="flex-1 text-[12.5px]">{label}</span>
                  <span className="font-mono text-[11px] text-app-faint">—</span>
                </button>
              ))}
            </div>

            <div>
              <div className="mb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                Outputs
              </div>
              {OUTPUTS.map((o) => (
                <button
                  key={o.label}
                  type="button"
                  disabled={downloading !== null}
                  onClick={() => void handleDownload(o)}
                  className="flex h-8 w-full cursor-pointer items-center gap-2.5 border-b border-app-line-soft text-left hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-60"
                >
                  <span
                    className={`flex h-3.5 w-3.5 shrink-0 items-center justify-center border ${o.download ? "border-app-accent text-app-accent" : "border-app-line"}`}
                  >
                    {o.download ? "✓" : ""}
                  </span>
                  <span className="flex-1 text-[12.5px]">{downloading === o.label ? `${o.label} (generating...)` : o.label}</span>
                  <span className="font-mono text-[10.5px] text-app-faint">{o.format}</span>
                </button>
              ))}
              <Button size="lg" className="mt-3 w-full" onClick={() => notImplemented("Generate package")}>
                Generate package
              </Button>
              <div className="mt-2 font-mono text-[10.5px] text-app-faint">
                All five outputs are real (via kicad-cli). &ldquo;Generate package&rdquo; and the pre-flight gates on
                the left aren&rsquo;t built yet — see docs/ROADMAP.md.
              </div>
            </div>
          </div>
        </div>
      </main>
    </div>
  );
}
