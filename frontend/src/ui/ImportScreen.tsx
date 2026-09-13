import { useRef, useState } from "react";
import {
  importProject,
  peekUnsupportedKicadVersion,
  uploadBoard,
  UnauthorizedError,
  type ImportResponse,
  type UploadResponse,
} from "./api";
import { Blueprint, ConfirmModal } from "./kit";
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
  // Non-optional (MVP v2 §4.1): a converted board silently becomes the
  // user's project, so what conversion actually verified is shown before
  // onImported hands off to the editor, not skipped past.
  const [importResult, setImportResult] = useState<ImportResponse | null>(null);
  // QA-6: set when a picked .kicad_pcb file's own (version ...) isn't on
  // the backend's real allowlist -- peekUnsupportedKicadVersion checks
  // before committing an upload the backend would otherwise only mark
  // read-only after the fact, with no chance to back out first.
  const [pendingLegacyFile, setPendingLegacyFile] = useState<{ file: File; version: string } | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const handleUpload = async (file: File) => {
    setUploading(true);
    try {
      const result = await uploadBoard(file);
      onImported(result);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  const handlePickKicadFile = async (file: File) => {
    const version = await peekUnsupportedKicadVersion(file);
    if (version) {
      setPendingLegacyFile({ file, version });
      return;
    }
    void handleUpload(file);
  };

  const handleImport = async (file: File) => {
    setUploading(true);
    try {
      const result = await importProject("easyeda", file);
      setImportResult(result);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      showToast(err instanceof Error ? err.message : String(err));
    } finally {
      setUploading(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      <header className="flex h-9 shrink-0 items-center border-b border-app-line bg-app-toolbar px-3">
        <button type="button" onClick={onExit} className="cursor-pointer text-xs text-app-dim hover:text-app-text">
          ← Projects
        </button>
      </header>

      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[840px] px-10 pt-9 pb-15">
          <h1 className="mt-1 mb-1 text-[34px] leading-none">Import existing design</h1>
          <p className="mb-6 max-w-[60ch] text-[13.5px] text-app-dim">
            Nothing is discarded silently. KiCad boards are byte-exact preserved; EasyEDA converts through a real
            KiCad importer and keeps your original file; every other format below isn&rsquo;t built yet.
          </p>

          <div className="grid grid-cols-3 gap-3.5">
            {IMPORTERS.map((imp) => (
              <button
                key={imp.name}
                type="button"
                onClick={() => {
                  if (imp.implemented) {
                    setPicked(imp.name);
                  } else {
                    notImplemented(`${imp.name} import`);
                  }
                }}
                className={`text-left ${!imp.implemented ? "opacity-60" : ""}`}
              >
                <Blueprint className={`p-3.5 ${picked === imp.name ? "border-app-accent" : ""}`}>
                  <div className="font-heading text-[19px] font-semibold">{imp.name}</div>
                  <div className="mt-0.5 font-mono text-[10.5px] text-app-dim">{imp.ext}</div>
                  <div className="mt-2 text-[12px] leading-snug text-app-dim">{imp.note}</div>
                </Blueprint>
              </button>
            ))}
          </div>

          {picked === "KiCad" && (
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
                    if (file) void handlePickKicadFile(file);
                  }}
                />
              </label>
            </div>
          )}

          {picked === "EasyEDA" && !importResult && (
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
                    if (file) void handleImport(file);
                  }}
                />
              </label>
            </div>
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
                <p key={i} className="mt-3 text-[11.5px] text-app-dim">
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
          title="Older KiCad version"
          body={
            <>
              This file was made with a KiCad version (<code>{pendingLegacyFile.version}</code>) this server doesn&rsquo;t
              have full support for. It will still import, but the project will open <strong>read-only</strong>.
            </>
          }
          confirmLabel="Import anyway"
          confirmVariant="warningSolid"
          busy={uploading}
          onConfirm={() => {
            const { file } = pendingLegacyFile;
            setPendingLegacyFile(null);
            void handleUpload(file);
          }}
          onCancel={() => {
            setPendingLegacyFile(null);
            if (fileInputRef.current) fileInputRef.current.value = "";
          }}
        />
      )}
    </div>
  );
}
