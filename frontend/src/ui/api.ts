// Thin fetch wrappers around the HTTP API (§7, cmd/server/handlers.go).
// Dev-mode auth (internal/auth) needs the key on every request; see
// .env.example for VITE_API_BASE_URL / VITE_DEV_API_KEY.
const API_BASE_URL = import.meta.env.VITE_API_BASE_URL ?? "http://localhost:8080";
const DEV_API_KEY = import.meta.env.VITE_DEV_API_KEY ?? "";

export interface UploadResponse {
  id: string;
  kicad_version: string;
  generator: string;
  write_access: boolean;
}

export async function uploadBoard(file: File): Promise<UploadResponse> {
  const resp = await fetch(`${API_BASE_URL}/api/projects`, {
    method: "POST",
    headers: { Authorization: `Bearer ${DEV_API_KEY}` },
    body: file,
  });
  if (!resp.ok) {
    throw new Error(`upload failed (${resp.status}): ${await resp.text()}`);
  }
  return (await resp.json()) as UploadResponse;
}

export interface SaveResponse {
  type: "SAVED";
  revision: number;
  uri: string;
  doc_version: number;
}

export async function saveProject(projectId: string): Promise<SaveResponse> {
  const resp = await fetch(`${API_BASE_URL}/api/projects/${projectId}/save`, {
    method: "POST",
    headers: { Authorization: `Bearer ${DEV_API_KEY}` },
  });
  if (!resp.ok) {
    throw new Error(`save failed (${resp.status}): ${await resp.text()}`);
  }
  return (await resp.json()) as SaveResponse;
}

/** api_key is a query param, not a header: browsers can't set custom
 * headers on a WebSocket handshake (see backend/internal/auth's
 * FromWSRequest doc comment for the same constraint from the other side). */
export function wsURL(projectId: string): string {
  const base = API_BASE_URL.replace(/^http/, "ws");
  return `${base}/ws/projects/${projectId}?api_key=${encodeURIComponent(DEV_API_KEY)}`;
}
