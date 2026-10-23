import { useRef, useState } from "react";
import {
  importProject,
  peekUnsupportedKicadVersion,
  wrongKicadFileKind,
  type UnsupportedVersion,
  uploadBoard,
  UnauthorizedError,
  type ImportResponse,
  type UploadResponse,
} from "./api";
import { Blueprint, Button, ConfirmModal } from "./kit";
import { notImplemented, showToast } from "./toast";

export interface ImportScreenProps {
  onExit: () => void;
  onImported: (project: UploadResponse) => void;
  onUnauthorized: () => void;
}

interface Importer {
  name: string;
  ext: string;
  note: string;
  implemented: boolean;
}

/** A reasonable starting name for a picked file, before extension --
 * QA-8's name step is prefilled with this rather than starting empty, but
 * the user can change it before the upload/import request is sent. */
function nameFromFilename(filename: string): string {
  const withoutExt = filename.replace(/\.[^./\\]+$/, "");
  return withoutExt || filename;
}

const IMPORTERS: Importer[] = [
  { name: "KiCad", ext: ".kicad_pcb", note: "Uploads a real board file. Byte-exact source is kept, read-only.", implemented: true },
  {
    name: "EasyEDA",
    ext: ".json",
    note: "Converts via a real KiCad importer. Original file is kept, read-only.",
    implemented: true,
  },
  { name: "Eagle", ext: ".brd", note: "Not implemented yet.", implemented: false },
  { name: "Altium", ext: ".PcbDoc", note: "Not implemented yet.", implemented: false },
  { name: "Fusion 360", ext: ".f3d", note: "Not implemented yet.", implemented: false },
];

/**
 * Reachable from the dashboard's "Import existing design" button (ORTHO
 * mockup). KiCad is the original uploadBoard() flow ProjectDashboard used
 * to own inline; EasyEDA is real too (MVP v2 Pillar 2, cross-platform
 * import), going through internal/convert's pcbnew sandbox instead --
 * every other CAD format remains a genuine "not implemented" placeholder,
 * not a fake importer that would silently do nothing useful if clicked.
 */
export function ImportScreen({ onExit, onImported, onUnauthorized }: ImportScreenProps) {
  const [picked, setPicked] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  // Non-optional: a converted board silently becomes the
  // user's project, so what conversion actually verified is shown before
  // onImported hands off to the editor, not skipped past.
  const [importResult, setImportResult] = useState<ImportResponse | null>(null);
  // QA-6: set when a picked .kicad_pcb file's own (version ...) isn't on
  // the backend's real allowlist -- peekUnsupportedKicadVersion checks
  // before committing an upload the backend would otherwise only mark
  // read-only after the fact, with no chance to back out first.
  const [pendingLegacyFile, setPendingLegacyFile] = useState<{ file: File; name: string; legacy: UnsupportedVersion } | null>(
    null,
  );
  // QA-8: a picked file no longer uploads/imports immediately -- these hold
  // it while the user gets a chance to name the project first (prefilled
  // from the filename), for either importer.
  const [pendingKicadFile, setPendingKicadFile] = useState<{ file: File; name: string } | null>(null);
  const [pendingEasyEdaFile, setPendingEasyEdaFile] = useState<{ file: File; name: string } | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const resetFileInput = () => {
    if (fileInputRef.current) fileInputRef.current.value = "";
  };

  const handleUpload = async (file: File, name: string) => {
    setUploading(true);
    try {
      const result = await uploadBoard(file, name);
      onImported(result);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
      resetFileInput();
    }
  };

  const handleConfirmKicadName = async () => {
    if (!pendingKicadFile) return;
    const { file, name } = pendingKicadFile;
    const legacy = await peekUnsupportedKicadVersion(file);
    if (legacy) {
      setPendingKicadFile(null);
      setPendingLegacyFile({ file, name, legacy });
      return;
    }
    setPendingKicadFile(null);
    void handleUpload(file, name);
  };

  const handleImport = async (file: File, name: string) => {
    setUploading(true);
    try {
      // Hold the "Converting..." state long enough to be seen -- a fast
      // conversion otherwise flashes past and the result looks like it
      // appeared from nowhere.
      const [result] = await Promise.all([
        importProject("easyeda", file, name),
        new Promise((resolve) => setTimeout(resolve, 800)),
      ]);
      setImportResult(result);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
      resetFileInput();
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      <header className="flex h-9 shrink-0 items-center border-b border-app-line bg-app-toolbar px-3">
        <button type="button" onClick={onExit} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
          ← Back
        </button>
      </header>

      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[840px] px-10 pt-9 pb-15">
          <h1 className="mt-1 mb-1 text-[34px] leading-none">Import existing design</h1>
          <p className="mb-6 max-w-[60ch] text-[13.5px] text-app-dim">
            Nothing is discarded silently. KiCad boards are byte-exact preserved; EasyEDA converts through a real
            KiCad importer and keeps your original file; every other format below isn&rsquo;t built yet.
          </p>

          <div className={`grid grid-cols-3 gap-3.5 ${importResult ? "pointer-events-none opacity-40" : ""}`}>
            {IMPORTERS.map((imp) => (
              <button
                key={imp.name}
                type="button"
                aria-label={imp.implemented ? `Import from ${imp.name}` : `${imp.name} import (not available yet)`}
                onClick={() => {
                  if (imp.implemented) {
                    setPicked(imp.name);
                  } else {
                    notImplemented(`${imp.name} import`);
                  }
                }}
                className={`block h-full w-full text-left ${!imp.implemented ? "opacity-60" : ""}`}
              >
                <Blueprint className={`h-full p-3.5 ${picked === imp.name ? "border-app-accent" : ""}`}>
                  <div className="font-heading text-[19px] font-semibold">{imp.name}</div>
                  <div className="mt-0.5 font-mono text-[10.5px] text-app-dim">{imp.ext}</div>
                  <div className="mt-2 text-[12px] leading-snug text-app-dim">{imp.note}</div>
                </Blueprint>
              </button>
            ))}
          </div>

          {picked === "KiCad" && !pendingKicadFile && (
            <div className="mt-7 flex items-center gap-2.5">
              <label className="inline-flex h-[33px] cursor-pointer items-center border border-app-accent bg-app-accent px-3.5 font-heading text-[13.5px] font-semibold text-app-panel">
                {uploading ? "Uploading..." : "Choose a .kicad_pcb file"}
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".kicad_pcb"
                  disabled={uploading}
                  className="hidden"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (!file) return;
                    void wrongKicadFileKind(file, "kicad_pcb").then((problem) => {
                      if (problem) {
                        showToast(problem);
                        resetFileInput();
                        return;
                      }
                      setPendingKicadFile({ file, name: nameFromFilename(file.name) });
                    });
                  }}
                />
              </label>
            </div>
          )}

          {pendingKicadFile && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void handleConfirmKicadName();
              }}
              className="mt-7 flex items-center gap-2.5"
            >
              <span className="text-[12.5px] text-app-dim">Project name</span>
              <input
                autoFocus
                value={pendingKicadFile.name}
                onChange={(e) => setPendingKicadFile({ ...pendingKicadFile, name: e.target.value })}
                className="min-w-0 flex-1 max-w-[280px] border border-app-line bg-app-sunk px-2 py-1.5 text-[13px] text-app-text"
              />
              <Button type="submit" size="md" variant="solid" disabled={uploading}>
                {uploading ? "Uploading..." : "Upload"}
              </Button>
              <Button
                size="md"
                disabled={uploading}
                onClick={() => {
                  setPendingKicadFile(null);
                  resetFileInput();
                }}
              >
                Cancel
              </Button>
            </form>
          )}

          {picked === "EasyEDA" && !importResult && !pendingEasyEdaFile && (
            <div className="mt-7 flex items-center gap-2.5">
              <label className="inline-flex h-[33px] cursor-pointer items-center border border-app-accent bg-app-accent px-3.5 font-heading text-[13.5px] font-semibold text-app-panel">
                {uploading ? "Converting..." : "Choose an EasyEDA .json file"}
                <input
                  ref={fileInputRef}
                  type="file"
                  accept=".json"
                  disabled={uploading}
                  className="hidden"
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    if (file) setPendingEasyEdaFile({ file, name: nameFromFilename(file.name) });
                  }}
                />
              </label>
            </div>
          )}

          {pendingEasyEdaFile && !importResult && (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                const { file, name } = pendingEasyEdaFile;
                setPendingEasyEdaFile(null);
                void handleImport(file, name);
              }}
              className="mt-7 flex items-center gap-2.5"
            >
              <span className="text-[12.5px] text-app-dim">Project name</span>
              <input
                autoFocus
                value={pendingEasyEdaFile.name}
                onChange={(e) => setPendingEasyEdaFile({ ...pendingEasyEdaFile, name: e.target.value })}
                className="min-w-0 flex-1 max-w-[280px] border border-app-line bg-app-sunk px-2 py-1.5 text-[13px] text-app-text"
              />
              <Button type="submit" size="md" variant="solid" disabled={uploading}>
                {uploading ? "Converting..." : "Convert"}
              </Button>
              <Button
                size="md"
                disabled={uploading}
                onClick={() => {
                  setPendingEasyEdaFile(null);
                  resetFileInput();
                }}
              >
                Cancel
              </Button>
            </form>
          )}

          {importResult && (
            <div className="mt-7 max-w-[520px] border border-app-line bg-app-panel p-4">
              <div className="font-heading text-[15px] font-semibold">Conversion fidelity report</div>
              <div className="mt-0.5 text-[11px] text-app-dim">
                Converted via {importResult.fidelity_report.converting_kicad_version}
              </div>
              <dl className="mt-3 grid grid-cols-2 gap-x-4 gap-y-1 text-[12.5px]">
                <dt className="text-app-dim">Footprints</dt>
                <dd className="text-right font-mono">{importResult.fidelity_report.footprints}</dd>
                <dt className="text-app-dim">Traces</dt>
                <dd className="text-right font-mono">{importResult.fidelity_report.traces}</dd>
                <dt className="text-app-dim">Arcs</dt>
                <dd className="text-right font-mono">{importResult.fidelity_report.arcs}</dd>
                <dt className="text-app-dim">Vias</dt>
                <dd className="text-right font-mono">{importResult.fidelity_report.vias}</dd>
                <dt className="text-app-dim">Zones</dt>
                <dd className="text-right font-mono">{importResult.fidelity_report.zones}</dd>
                <dt className="text-app-dim">Nets</dt>
                <dd className="text-right font-mono">{importResult.fidelity_report.nets}</dd>
              </dl>
              {importResult.fidelity_report.warnings.length > 0 && (
                <ul className="mt-3 space-y-1 text-[11.5px] text-warn">
                  {importResult.fidelity_report.warnings.map((w, i) => (
                    <li key={i}>
                      {w.code}: {w.detail}
                    </li>
                  ))}
                </ul>
              )}
              {importResult.fidelity_report.notes.map((n, i) => (
                <p key={i} className="mt-3 border border-warn bg-warn-soft px-2.5 py-2 text-[12px] text-app-text">
                  {n}
                </p>
              ))}
              <button
                type="button"
                onClick={() => onImported(importResult)}
                className="mt-4 h-[31px] cursor-pointer border border-app-accent bg-app-accent px-3.5 font-heading text-[13px] font-semibold text-app-panel"
              >
                Continue to project
              </button>
            </div>
          )}

        </div>
      </main>
      {pendingLegacyFile && (
        <ConfirmModal
          title={pendingLegacyFile.legacy.newer ? "Newer KiCad version" : "Older KiCad version"}
          body={
            <>
              This board&rsquo;s file format (version <code>{pendingLegacyFile.legacy.version}</code>) is{" "}
              {pendingLegacyFile.legacy.newer ? "newer than" : "older than"} the versions this server fully supports. It
              will still import, but the project will open <strong>read-only</strong>.
            </>
          }
          confirmLabel="Import anyway"
          confirmVariant="warningSolid"
          busy={uploading}
          onConfirm={() => {
            const { file, name } = pendingLegacyFile;
            setPendingLegacyFile(null);
            void handleUpload(file, name);
          }}
          onCancel={() => {
            setPendingLegacyFile(null);
            resetFileInput();
          }}
        />
      )}
    </div>
  );
}
