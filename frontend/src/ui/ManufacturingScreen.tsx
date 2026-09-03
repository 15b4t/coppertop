import { useState } from "react";
import {
  downloadBOM,
  downloadDrill,
  downloadFabDrawing,
  downloadGerbers,
  downloadPackage,
  downloadPosition,
  getManufacturingReadiness,
  type ReadinessResponse,
  type UploadResponse,
} from "./api";
import { Button, IconButton } from "./kit";
import type { Theme } from "./theme";
import { showToast } from "./toast";

export interface ManufacturingScreenProps {
  project: UploadResponse;
  onExit: () => void;
  theme: Theme;
  onToggleTheme: () => void;
}

const GATES: { key: keyof ReadinessResponse; label: string }[] = [
  { key: "drc_clean", label: "DRC clean" },
  { key: "erc_clean", label: "ERC clean" },
  { key: "footprints_assigned", label: "All footprints assigned" },
  { key: "zones_filled", label: "Zones filled" },
  { key: "zones_degraded", label: "No degraded zone fills" },
  { key: "schematic_pcb_in_sync", label: "Schematic ↔ PCB in sync" },
];

interface Output {
  label: string;
  format: string;
  download: (projectId: string) => Promise<void>;
}

const OUTPUTS: Output[] = [
  { label: "Gerber files", format: ".zip", download: downloadGerbers },
  { label: "Drill files (Excellon)", format: ".zip", download: downloadDrill },
  { label: "Pick and place", format: ".csv", download: downloadPosition },
  { label: "Bill of materials", format: ".csv", download: downloadBOM },
  { label: "Fabrication drawing", format: ".pdf", download: downloadFabDrawing },
];

/**
 * All five outputs, all five pre-flight gates, and "Generate package" are
 * real now (Track 2.1-2.4, tmp/planning/
 * architecture_and_ai_feature_build_checklist.md): each kicad-cli argv
 * shape was verified against a real board/schematic in internal/batch
 * before its endpoint was wired here. Bill of materials reads from the
 * project's schematic (not the board) and surfaces an honest error if none
 * exists yet, same as the netlist/ERC panels. Gates only run when the user
 * clicks "Run checks" -- a real DRC/ERC pass isn't free, so this is never
 * automatic on screen open (backend/cmd/server/manufacturing_readiness.go's
 * own doc comment).
 */
export function ManufacturingScreen({ project, onExit, theme, onToggleTheme }: ManufacturingScreenProps) {
  const [downloading, setDownloading] = useState<string | null>(null);
  const [readiness, setReadiness] = useState<ReadinessResponse | null>(null);
  const [checkingGates, setCheckingGates] = useState(false);
  // Deliberate, disclosed exception (Fix 4, ISS-02): zones_degraded is the
  // ONE pre-flight gate this screen actually blocks exports on, with an
  // explicit override. Every other gate here stays purely informational --
  // this is not a template for gating on the other four.
  const [overrideDegradedZones, setOverrideDegradedZones] = useState(false);

  const zonesDegradedFailing = readiness?.zones_degraded.status === "fail";
  const exportsBlocked = zonesDegradedFailing && !overrideDegradedZones;

  const handleDownload = async (o: Output) => {
    setDownloading(o.label);
    try {
      await o.download(project.id);
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setDownloading(null);
    }
  };

  const handleRunChecks = async () => {
    setCheckingGates(true);
    // A re-run can surface a DIFFERENT zone as degraded (or resolve the
    // current one) -- a stale override checked against the old gate result
    // must not silently carry over and unblock a new, unreviewed failure.
    setOverrideDegradedZones(false);
    try {
      const result = await getManufacturingReadiness(project.id);
      setReadiness(result);
    } catch (err) {
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setCheckingGates(false);
    }
  };

  const handleGeneratePackage = async () => {
    setDownloading("Generate package");
    try {
      await downloadPackage(project.id);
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
            Every output on the right is a real kicad-cli export (Phase 5). Run the pre-flight checks below before
            generating a package.
          </p>

          <div className="grid grid-cols-2 gap-7">
            <div>
              <div className="mb-1.5 flex items-center justify-between">
                <span className="font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                  Pre-flight
                </span>
                <button
                  type="button"
                  disabled={checkingGates}
                  onClick={() => void handleRunChecks()}
                  className="cursor-pointer text-[11px] text-app-accent hover:underline disabled:cursor-not-allowed disabled:opacity-60"
                >
                  {checkingGates ? "Running…" : "Run checks"}
                </button>
              </div>
              {GATES.map(({ key, label }) => {
                const gate = readiness?.[key];
                const icon = !gate ? "🔒" : gate.status === "pass" ? "✓" : gate.status === "fail" ? "✗" : "?";
                const iconClass = !gate
                  ? "text-app-faint"
                  : gate.status === "pass"
                    ? "text-app-accent"
                    : gate.status === "fail"
                      ? "text-err"
                      : "text-app-faint";
                return (
                  <div
                    key={key}
                    title={gate?.detail}
                    className="flex min-h-8 w-full items-center gap-2.5 border-b border-app-line-soft px-1 py-1 text-left"
                  >
                    <span className={iconClass}>{icon}</span>
                    <span className="flex-1 text-[12.5px]">{label}</span>
                    <span className="font-mono text-[11px] text-app-faint">{gate ? gate.detail : "—"}</span>
                  </div>
                );
              })}
            </div>

            <div>
              <div className="mb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                Outputs
              </div>
              {OUTPUTS.map((o) => (
                <button
                  key={o.label}
                  type="button"
                  disabled={downloading !== null || exportsBlocked}
                  onClick={() => void handleDownload(o)}
                  className="flex h-8 w-full cursor-pointer items-center gap-2.5 border-b border-app-line-soft text-left hover:bg-app-hover disabled:cursor-not-allowed disabled:opacity-60"
                >
                  <span className="flex h-3.5 w-3.5 shrink-0 items-center justify-center border border-app-accent text-app-accent">
                    ✓
                  </span>
                  <span className="flex-1 text-[12.5px]">{downloading === o.label ? `${o.label} (generating...)` : o.label}</span>
                  <span className="font-mono text-[10.5px] text-app-faint">{o.format}</span>
                </button>
              ))}
              <Button
                size="lg"
                className="mt-3 w-full"
                disabled={downloading !== null || exportsBlocked}
                onClick={() => void handleGeneratePackage()}
              >
                {downloading === "Generate package" ? "Generating…" : "Generate package"}
              </Button>
              <div className="mt-2 font-mono text-[10.5px] text-app-faint">
                Generates real Gerbers, drill, position, and fab-drawing files, plus a BOM if a schematic exists.
                {!zonesDegradedFailing && " Not gated on the other pre-flight checks passing."}
              </div>
              {zonesDegradedFailing && (
                <label className="mt-2 flex items-start gap-2 text-[11px] text-err">
                  <input
                    type="checkbox"
                    className="mt-0.5"
                    checked={overrideDegradedZones}
                    onChange={(e) => setOverrideDegradedZones(e.target.checked)}
                  />
                  <span>Export anyway -- I understand a zone fill may have a clearance gap</span>
                </label>
              )}
            </div>
          </div>
        </div>
      </main>
    </div>
  );
}
