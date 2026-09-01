import { useState } from "react";
import { downloadDrill, downloadGerbers, type UploadResponse } from "./api";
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
  { label: "Pick and place", format: ".csv" },
  { label: "Bill of materials", format: ".csv" },
  { label: "Fabrication drawing", format: ".pdf" },
];

/**
 * A preview of where manufacturing export will live (Phase 5). Gerber and
 * drill export are real now (the kicad-cli argv shapes were already built
 * and tested in internal/batch -- only the endpoint was missing); every
 * other output and every pre-flight gate stays inert by design: §ui "show
 * only, say not implemented" rather than fabricating pass/fail status this
 * app can't actually check yet (pick-and-place/BOM have no batch operation
 * at all, and the gates would need real aggregated DRC/ERC/sync state this
 * screen doesn't fetch).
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
            Not built yet (Phase 5, planned) — this previews where export gates and output generation will live.
            Gates must pass before a package can be generated; each will link back to the editor.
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
                Gerber/drill export are real (via kicad-cli). Pick-and-place, BOM, a fabrication drawing, and the
                pre-flight gates on the left aren&rsquo;t built yet — see docs/ROADMAP.md.
              </div>
            </div>
          </div>
        </div>
      </main>
    </div>
  );
}
