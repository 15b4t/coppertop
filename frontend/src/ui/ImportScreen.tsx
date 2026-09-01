import { useRef, useState } from "react";
import { uploadBoard, UnauthorizedError, type UploadResponse } from "./api";
import { Blueprint } from "./kit";
import { notImplemented } from "./toast";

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
  { name: "EasyEDA", ext: ".json / .epro", note: "Not implemented yet.", implemented: false },
  { name: "Eagle", ext: ".brd", note: "Not implemented yet.", implemented: false },
  { name: "Altium", ext: ".PcbDoc", note: "Not implemented yet.", implemented: false },
  { name: "Fusion 360", ext: ".f3d", note: "Not implemented yet.", implemented: false },
];

/**
 * Reachable from the dashboard's "Import existing design" button (ORTHO
 * mockup). Only the KiCad card is real -- it's the same uploadBoard() flow
 * ProjectDashboard used to own inline; every other CAD format is a
 * genuine "not implemented" placeholder, not a fake importer that would
 * silently do nothing useful if clicked.
 */
export function ImportScreen({ onExit, onImported, onUnauthorized }: ImportScreenProps) {
  const [picked, setPicked] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const handleUpload = async (file: File) => {
    setUploadError(null);
    setUploading(true);
    try {
      const result = await uploadBoard(file);
      onImported(result);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setUploadError(err instanceof Error ? err.message : String(err));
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
            Nothing is discarded silently. KiCad boards are byte-exact preserved; every other format below isn&rsquo;t
            built yet.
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
                    if (file) void handleUpload(file);
                  }}
                />
              </label>
              {uploadError && <span className="text-xs text-err">{uploadError}</span>}
            </div>
          )}

        </div>
      </main>
    </div>
  );
}
