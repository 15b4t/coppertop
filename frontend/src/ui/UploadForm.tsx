import { useRef } from "react";

export interface UploadFormProps {
  onUpload: (file: File) => void;
  error: string | null;
}

export function UploadForm({ onUpload, error }: UploadFormProps) {
  const inputRef = useRef<HTMLInputElement>(null);

  return (
    <div className="flex h-screen w-screen items-center justify-center bg-neutral-950 text-neutral-100">
      <div className="flex flex-col items-center gap-4 rounded-lg border border-neutral-800 bg-neutral-900 p-8">
        <p className="text-lg font-medium">Upload a .kicad_pcb file</p>
        <input
          ref={inputRef}
          type="file"
          accept=".kicad_pcb"
          className="text-sm"
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) onUpload(file);
          }}
        />
        {error && <p className="max-w-sm text-sm text-red-400">{error}</p>}
      </div>
    </div>
  );
}
