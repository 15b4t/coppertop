// Thin fetch wrappers around the HTTP API (backend/cmd/server's route
// wiring -- see main.go's newMux for the authoritative list of paths).
//
// Phase 1 shipped with a single dev-stub user (a shared VITE_DEV_API_KEY
// query param/header, internal/auth's old stub). The backend has since
// moved on to real accounts (internal/auth.Service: signup, email
// verification, login/logout session tokens, password reset --
// docs/history/plan/phase_02.md) -- this module now speaks that
// protocol instead.
import { SseParser, type AssistantEvent, type ProposalView } from "./assistantStream";
import type { Violation, ViolationItem } from "../shared/violations";
export type { Violation, ViolationItem } from "../shared/violations";

const API_BASE_URL = import.meta.env.VITE_API_BASE_URL ?? "http://localhost:8080";

// --- Session token storage -------------------------------------------
//
// The backend only accepts a bearer token, either as an `Authorization:
// Bearer <token>` header (every REST endpoint) or a `session_token` query
// param (the WS upgrade only, since a browser cannot set a custom header
// on a WebSocket handshake -- internal/auth.Service.FromWSRequest's own
// doc comment). Either way, something in this page's JS has to be able to
// read the token back out to attach it, so no storage location here is
// immune to an XSS that can already run arbitrary JS in this origin -- an
// httpOnly cookie would be, but the backend has no cookie-issuing login
// flow to pair with one (and no CSRF protection yet either, per
// docs/history/plan/phase_02.md's own
// "not yet built" note), so that option doesn't actually exist today.
//
// Given that, sessionStorage over localStorage is the lower-blast-radius
// choice actually available: it's cleared when the tab closes (not
// persisted indefinitely across browser restarts) and is never
// synchronized to other tabs/windows the way localStorage is -- a smaller
// exposure window and a smaller blast radius for the same fundamental
// JS-readability constraint, at the cost of the user having to log in
// again in a fresh tab. If a real cookie-based flow is ever added
// (docs/history/plan/phase_02.md's own flagged follow-up), this should move to that instead.
const TOKEN_KEY = "pcb_session_token";

export function getToken(): string | null {
  try {
    return sessionStorage.getItem(TOKEN_KEY);
  } catch {
    return null;
  }
}

function setToken(token: string): void {
  try {
    sessionStorage.setItem(TOKEN_KEY, token);
  } catch {
    // Storage unavailable (private-browsing edge cases, quota) -- the
    // session simply won't persist; every authenticated call will 401 and
    // the caller's own error handling takes over. Not fatal to report.
  }
}

export function clearToken(): void {
  try {
    sessionStorage.removeItem(TOKEN_KEY);
  } catch {
    // See setToken.
  }
}

export function isAuthed(): boolean {
  return getToken() !== null;
}

/** Thrown by authedFetch when the server rejects the stored token (401) --
 * callers (ProjectDashboard, PCBEditor) use this to distinguish "your
 * session expired, log in again" from any other request failure. */
export class UnauthorizedError extends Error {
  constructor() {
    super("session expired or invalid; please log in again");
    this.name = "UnauthorizedError";
  }
}

async function authedFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const token = getToken();
  const headers = new Headers(init.headers);
  if (token) headers.set("Authorization", `Bearer ${token}`);
  const resp = await fetch(`${API_BASE_URL}${path}`, { ...init, headers });
  if (resp.status === 401) {
    clearToken();
    throw new UnauthorizedError();
  }
  return resp;
}

// --- Friendly error messages (QA-4) -----------------------------------
//
// The backend reports failures two ways: writeError's JSON
// {type:"ERROR", code, fatal} body (limits.go), or http.Error's
// plain-text body -- sometimes prefixed "CODE: " (handlers.go/
// schematic.go's upload validation), sometimes not ("forbidden", "not
// found", ...). Every catch block across the UI already does
// `err instanceof Error ? err.message : String(err)` and shows that
// straight to the user, so translating a code to real copy here, once, at
// the point every request error is thrown, reaches all of them without
// editing each call site -- rather than every screen re-implementing its
// own "is this raw text user-presentable?" judgment call.
const FRIENDLY_MESSAGES: Record<string, string> = {
  BATCH_FAILED: "That operation failed while running. Try again.",
  INVALID_PARAMS: "That request wasn't valid. Try again.",
  ASSISTANT_DISABLED: "The assistant is switched off right now.",
  ASSISTANT_RATE_LIMITED: "The assistant is busy. Try again in a minute.",
  ASSISTANT_SPEND_CAP: "You've reached today's assistant usage limit.",
  ASSISTANT_MISCONFIGURED: "The assistant isn't set up correctly. Contact support.",
  INVALID_QUESTION: "Ask a shorter question (up to 4000 characters).",
  UNSUPPORTED_IMPORT_FORMAT: "That file format isn't supported for import.",
  NET_CLASS_EXISTS: "A net class with that name already exists.",
  SCHEMATIC_ALREADY_EXISTS: "This project already has a schematic.",
  PROJECT_COUNT_LIMIT_EXCEEDED: "You've reached your project limit. Delete or archive a project to make room.",
  BATCH_TIMEOUT: "That operation took too long and was stopped. Try again.",
  NET_CLASS_NOT_FOUND: "That net class no longer exists.",
  NO_SCHEMATIC: "This project doesn't have a schematic yet.",
  OPERATION_NOT_SUPPORTED: "That operation isn't supported yet.",
  STORAGE_QUOTA_EXCEEDED: "You're out of storage space. Delete or archive a project to free some up.",
  BATCH_TOOLING_UNAVAILABLE: "That feature is temporarily unavailable. Try again shortly.",
  IMPORT_UNAVAILABLE: "Import is temporarily unavailable. Try again shortly.",
  RATE_LIMITED: "Too many requests -- wait a moment and try again.",
  IMPORT_CONVERSION_FAILED: "That file couldn't be converted. Double-check it's a valid design file.",
  KICAD_VERSION_TOO_NEW_FOR_SANDBOX: "That file was made with a newer KiCad version than this server supports yet.",
  UPLOAD_TOO_LARGE: "That file is too large to upload.",
};

// Decodes ParseAs's own stable format string, "kicad: unsupported file:
// first token is %q, want %q" (internal/kicad/parser.go's ParseAs) --
// the one UNSUPPORTED_FILE case worth going further than the table
// above, since it names exactly what the user picked vs. what this
// upload expected.
const ROOT_LABELS: Record<string, string> = {
  kicad_pcb: "a board (.kicad_pcb)",
  kicad_sch: "a schematic (.kicad_sch)",
  footprint: "a footprint file (.kicad_mod)",
  kicad_symbol_lib: "a symbol library (.kicad_sym)",
};

function friendlyMessage(body: string): string {
  const trimmed = body.trim();

  const unsupportedFile = /^UNSUPPORTED_FILE:\s*(.*)$/s.exec(trimmed);
  if (unsupportedFile) {
    const tokens = /first token is "([a-z_]+)", want "([a-z_]+)"/.exec(unsupportedFile[1]);
    if (tokens) {
      const [, got, want] = tokens;
      return `That file is ${ROOT_LABELS[got] ?? "a different kind of file"}, but ${ROOT_LABELS[want] ?? "another kind of file"} is needed here.`;
    }
    return "That file isn't valid for this. Double-check you picked the right one.";
  }

  try {
    const parsed = JSON.parse(trimmed) as { code?: string };
    if (parsed.code) return FRIENDLY_MESSAGES[parsed.code] ?? parsed.code;
  } catch {
    // Not JSON -- fall through to the plain-text table/fallback below.
  }

  return FRIENDLY_MESSAGES[trimmed] ?? (trimmed || "Something went wrong. Try again.");
}

async function throwIfNotOk(resp: Response, action: string): Promise<void> {
  if (!resp.ok) {
    const body = await resp.text().catch(() => "");
    if (import.meta.env.DEV) console.warn(`${action} failed (${resp.status}):`, body);
    throw new Error(friendlyMessage(body));
  }
}

// --- Auth (backend/cmd/server/auth_handlers.go, POST /api/auth/...) --

/** Creates a new account. The account can log in immediately -- email
 * verification gates nothing functionally yet (internal/auth.Signup's own
 * doc comment) -- so callers should send the user straight to login. */
export async function signup(email: string, password: string): Promise<{ id: string }> {
  const resp = await fetch(`${API_BASE_URL}/api/auth/signup`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  });
  await throwIfNotOk(resp, "signup");
  return (await resp.json()) as { id: string };
}

/** Logs in and stores the returned session token (30-day TTL server-side,
 * internal/auth's sessionTTL) for subsequent authedFetch calls. */
export async function login(email: string, password: string): Promise<{ accountId: string }> {
  const resp = await fetch(`${API_BASE_URL}/api/auth/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email, password }),
  });
  await throwIfNotOk(resp, "login");
  const body = (await resp.json()) as { token: string; account_id: string };
  setToken(body.token);
  return { accountId: body.account_id };
}

/** Invalidates the current session server-side (best-effort) and clears
 * the locally stored token regardless of whether the request succeeds --
 * a failed logout call must not leave the user stuck "logged in" client
 * side with a token the server may have already revoked. */
export async function logout(): Promise<void> {
  const token = getToken();
  clearToken();
  if (!token) return;
  try {
    await fetch(`${API_BASE_URL}/api/auth/logout`, {
      method: "POST",
      headers: { Authorization: `Bearer ${token}` },
    });
  } catch {
    // Best-effort; the token is already cleared locally.
  }
}

/** Requests a password-reset email. Always resolves (the backend
 * deliberately returns 204 whether or not the email exists, to avoid
 * account enumeration -- internal/auth.RequestPasswordReset's own doc
 * comment), so the UI should show the same message either way. */
export async function requestPasswordReset(email: string): Promise<void> {
  const resp = await fetch(`${API_BASE_URL}/api/auth/password-reset/request`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ email }),
  });
  await throwIfNotOk(resp, "password reset request");
}

/** Consumes a reset token (see PasswordResetForm's own doc comment for how
 * a user actually gets one in this dev environment -- there is no email
 * transport, only backend server logs). */
export async function confirmPasswordReset(token: string, newPassword: string): Promise<void> {
  const resp = await fetch(`${API_BASE_URL}/api/auth/password-reset/confirm`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token, new_password: newPassword }),
  });
  await throwIfNotOk(resp, "password reset confirm");
}

/** Consumes an email-verification token, same dev-environment caveat as
 * confirmPasswordReset. Optional: verification gates nothing functionally
 * in this phase. */
export async function verifyEmail(token: string): Promise<void> {
  const resp = await fetch(`${API_BASE_URL}/api/auth/verify-email`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ token }),
  });
  await throwIfNotOk(resp, "email verification");
}

// --- Projects (backend/cmd/server/projects.go, handlers.go) ----------

export interface UploadResponse {
  id: string;
  kicad_version: string;
  generator: string;
  write_access: boolean;
  /** Display name, when the caller already knows it (the dashboard list does;
   * a fresh upload response doesn't carry one). */
  name?: string;
}

export interface ProjectSummary {
  id: string;
  name: string;
  kicad_version: string;
  generator: string;
  write_access: boolean;
  created_at: string;
  archived_at?: string;
  latest_revision: number;
}

// --- Legacy-version pre-upload warning (QA-6) -------------------------

let supportedKicadVersionsCache: Promise<string[]> | null = null;

/** The backend's real (version ...) allowlist (GET /api/kicad-versions,
 * unauthenticated, cacheable like /healthz) -- fetched once per page load
 * and memoized, rather than hardcoded here, so this can never silently
 * drift from internal/kicad.SupportedVersions as that list grows. */
function getSupportedKicadVersions(): Promise<string[]> {
  if (!supportedKicadVersionsCache) {
    supportedKicadVersionsCache = fetch(`${API_BASE_URL}/api/kicad-versions`)
      .then((resp) => resp.json() as Promise<{ supported: string[] }>)
      .then((body) => body.supported)
      .catch(() => []); // Unreachable/erroring: peekBoardVersion below just won't warn.
  }
  return supportedKicadVersionsCache;
}

/** Reads only the first 4KB of a picked .kicad_pcb file to find its
 * (version ...) integer -- real files put it in the root list's first
 * couple of children (internal/kicad/blank.go's own template does the
 * same), so a full parse isn't needed just to peek at this one field.
 * Returns null if a version couldn't be found (never blocks upload on
 * this failing -- the backend is still the real authority either way) or
 * if it's on the supported allowlist; returns the version string if it's
 * one the backend would open read-only. */
export async function peekUnsupportedKicadVersion(file: File): Promise<UnsupportedVersion | null> {
  const head = await file.slice(0, 4096).text();
  const match = /\(version\s+"?([A-Za-z0-9.]+)"?\)/.exec(head);
  if (!match) return null;
  const version = match[1];
  const supported = await getSupportedKicadVersions();
  if (supported.length === 0 || supported.includes(version)) return null;
  // Version integers are format dates, so numeric order is age order. A
  // non-numeric or tiny value (legacy "4") is older than anything supported.
  const newest = Math.max(...supported.map(Number).filter((n) => Number.isFinite(n)));
  const n = Number(version);
  return { version, newer: Number.isFinite(n) && Number.isFinite(newest) && n > newest };
}

export interface UnsupportedVersion {
  version: string;
  /** True when the file's format is newer than anything this server supports, false when it is older. */
  newer: boolean;
}

/** Looks at a picked file's first token to tell what kind of KiCad file it
 * is, so the wrong kind (a schematic picked in the board importer) is caught
 * on selection instead of after the upload round-trip. Returns null when the
 * file is the expected kind or can't be identified -- the backend stays the
 * authority either way. */
export async function wrongKicadFileKind(file: File, expected: "kicad_pcb" | "kicad_sch"): Promise<string | null> {
  const head = await file.slice(0, 256).text();
  const m = /^\s*\(\s*([a-z_]+)/.exec(head);
  if (!m || m[1] === expected) return null;
  if (m[1] === "kicad_sch") return "That's a schematic (.kicad_sch). Choose a board file (.kicad_pcb) here.";
  if (m[1] === "kicad_pcb") return "That's a board (.kicad_pcb). Choose a schematic file (.kicad_sch) here.";
  return null;
}

/** name (QA-8) becomes the project's name if given -- the request body is
 * the raw file itself, so there's nowhere else to carry one; omitted or
 * blank falls back to the backend's own default. */
export async function uploadBoard(file: File, name?: string): Promise<UploadResponse> {
  const qs = name?.trim() ? `?name=${encodeURIComponent(name.trim())}` : "";
  const resp = await authedFetch(`/api/projects${qs}`, { method: "POST", body: file });
  await throwIfNotOk(resp, "upload");
  return (await resp.json()) as UploadResponse;
}

export type ImportFormat = "easyeda";

export interface FidelityReportWarning {
  code: string;
  detail: string;
}

/** What cross-platform import actually verified about the conversion
 * (cmd/server/import.go's own doc comment): real post-conversion structural
 * counts and ingest warnings, plus a disclosed note that per-item pcbnew
 * plugin warnings aren't available through this pipeline -- never a
 * fabricated list of "N issues found". */
export interface FidelityReport {
  converting_kicad_version: string;
  footprints: number;
  traces: number;
  arcs: number;
  vias: number;
  zones: number;
  nets: number;
  warnings: FidelityReportWarning[];
  notes: string[];
}

export interface ImportResponse extends UploadResponse {
  import_format: ImportFormat;
  fidelity_report: FidelityReport;
}

/** Converts a foreign-CAD-format file into a real project (MVP v2 Pillar 2)
 * via internal/convert's pcbnew
 * PCB_IO_MGR sandbox. Only "easyeda" is wired end to end today -- see
 * ImportScreen.tsx's own IMPORTERS list for the rest. */
/** name (QA-8): see uploadBoard's own doc comment -- same reasoning. */
export async function importProject(format: ImportFormat, file: File, name?: string): Promise<ImportResponse> {
  const nameQs = name?.trim() ? `&name=${encodeURIComponent(name.trim())}` : "";
  const resp = await authedFetch(`/api/projects/import?format=${format}${nameQs}`, { method: "POST", body: file });
  await throwIfNotOk(resp, "import");
  return (await resp.json()) as ImportResponse;
}

/** Creates a project with no uploaded file -- the backend seeds it from a
 * minimal, empty, valid .kicad_pcb (internal/kicad.NewBlankBoard), so it's
 * a real project from the moment it's created, not a special-cased empty
 * state. `name` defaults server-side to "Untitled Project" if omitted/blank. */
export async function createBlankProject(name?: string): Promise<UploadResponse> {
  const resp = await authedFetch("/api/projects/blank", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name: name ?? "" }),
  });
  await throwIfNotOk(resp, "create blank project");
  return (await resp.json()) as UploadResponse;
}

export async function listProjects(includeArchived = false): Promise<ProjectSummary[]> {
  const qs = includeArchived ? "?include_archived=true" : "";
  const resp = await authedFetch(`/api/projects${qs}`);
  await throwIfNotOk(resp, "list projects");
  return (await resp.json()) as ProjectSummary[];
}

export async function renameProject(projectId: string, name: string): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name }),
  });
  await throwIfNotOk(resp, "rename project");
}

export async function setProjectArchived(projectId: string, archived: boolean): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}/${archived ? "archive" : "unarchive"}`, {
    method: "POST",
  });
  await throwIfNotOk(resp, archived ? "archive project" : "unarchive project");
}

export async function deleteProject(projectId: string): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}`, { method: "DELETE" });
  await throwIfNotOk(resp, "delete project");
}

export async function duplicateProject(projectId: string): Promise<UploadResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/duplicate`, { method: "POST" });
  await throwIfNotOk(resp, "duplicate project");
  return (await resp.json()) as UploadResponse;
}

export interface SaveResponse {
  type: "SAVED";
  revision: number;
  doc_version: number;
}

export async function saveProject(projectId: string): Promise<SaveResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/save`, { method: "POST" });
  await throwIfNotOk(resp, "save");
  return (await resp.json()) as SaveResponse;
}

/** Downloads one saved revision's exact bytes and triggers a browser save,
 * for R-ACC-3/S2-1's "downloads the project" step. The download endpoint
 * (backend/cmd/server/handlers.go's handleDownload) only accepts a bearer
 * Authorization header, not a query param -- unlike the WS upgrade, this
 * isn't a browser-imposed constraint, so a plain `<a href>` can't carry
 * the header. Fetching the bytes ourselves and handing the browser a
 * blob: URL is the standard workaround. */
export async function downloadRevision(projectId: string, revision: number): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}/revisions/${revision}/download`);
  await throwIfNotOk(resp, "download");
  const blob = await resp.blob();
  const url = URL.createObjectURL(blob);
  try {
    const a = document.createElement("a");
    a.href = url;
    a.download = `rev_${revision}.kicad_pcb`;
    document.body.appendChild(a);
    a.click();
    a.remove();
  } finally {
    URL.revokeObjectURL(url);
  }
}

/** Downloads any manufacturing-export endpoint's response
 * (backend/cmd/server/manufacturing_export.go) and triggers a browser save,
 * same blob-URL-via-fetch pattern as downloadRevision -- these endpoints
 * only accept a bearer Authorization header too. Named generically (not
 * downloadZip, its original name from when Gerbers/drill were the only two
 * exports) since position/fab-drawing/BOM are single files, not zips. */
async function downloadFile(url: string, filename: string): Promise<void> {
  const resp = await authedFetch(url);
  await throwIfNotOk(resp, "export");
  const blob = await resp.blob();
  const objectURL = URL.createObjectURL(blob);
  try {
    const a = document.createElement("a");
    a.href = objectURL;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
  } finally {
    URL.revokeObjectURL(objectURL);
  }
}

export async function downloadGerbers(projectId: string): Promise<void> {
  await downloadFile(`/api/projects/${projectId}/export/gerbers`, "gerbers.zip");
}

export async function downloadDrill(projectId: string): Promise<void> {
  await downloadFile(`/api/projects/${projectId}/export/drill`, "drill.zip");
}

export async function downloadPosition(projectId: string): Promise<void> {
  await downloadFile(`/api/projects/${projectId}/export/position`, "position.csv");
}

export async function downloadFabDrawing(projectId: string): Promise<void> {
  await downloadFile(`/api/projects/${projectId}/export/fab-drawing`, "fab-drawing.pdf");
}

export async function downloadBOM(projectId: string): Promise<void> {
  await downloadFile(`/api/projects/${projectId}/export/bom`, "bom.csv");
}

/** Runs every real manufacturing export and zips them into one download
 * (backend/cmd/server/manufacturing_export.go's handleGenerateManufacturingPackage)
 * -- not gated on the pre-flight gates passing, since re-running DRC/ERC a
 * second time just to decide whether to allow this would double real
 * batch-tooling cost for every package generated. */
export async function downloadPackage(projectId: string): Promise<void> {
  await downloadFile(`/api/projects/${projectId}/manufacturing/package`, "manufacturing-package.zip");
}

// --- Footprint library (backend/cmd/server/footprints.go) ------------

export interface FootprintSearchResult {
  id: string;
  library: string;
  name: string;
  description: string;
  tags: string[];
  pad_count: number;
}

/** Searches (or, for an empty query, browses) the hosted footprint library
 * for FootprintPanel's placement tool. Not project-scoped -- the library is
 * shared, static, seeded data (see footprints.go's own doc comment). */
export async function searchFootprints(query: string): Promise<FootprintSearchResult[]> {
  const qs = query ? `?q=${encodeURIComponent(query)}` : "";
  const resp = await authedFetch(`/api/footprints/search${qs}`);
  await throwIfNotOk(resp, "search footprints");
  return (await resp.json()) as FootprintSearchResult[];
}

// --- Net classes / design rules (backend/cmd/server/netclasses.go) ---
//
// Deliberately separate from the WS object-lifecycle protocol (protocol.ts):
// a project's .kicad_pro is a different file with its own package
// (internal/kicadpro), edited here as plain, immediately-persisted HTTP
// resources, not AST mutations inside an open PCB editing session -- see
// netclasses.go's own doc comment. There is no undo/redo for these edits.

export interface NetClass {
  name: string;
  clearance: number;
  track_width: number;
  via_diameter: number;
  via_drill: number;
  microvia_diameter: number;
  microvia_drill: number;
  diff_pair_width: number;
  diff_pair_gap: number;
  diff_pair_via_gap: number;
  bus_width: number;
  wire_width: number;
}

export interface NetClassPattern {
  netclass: string;
  pattern: string;
}

export interface ViaPreset {
  diameter: number;
  drill: number;
}

export interface NetClassesResponse {
  has_project_file: boolean;
  classes: NetClass[];
  patterns: NetClassPattern[];
  track_width_presets: number[];
  via_presets: ViaPreset[];
}

export async function getNetClasses(projectId: string): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/net-classes`);
  await throwIfNotOk(resp, "get net classes");
  return (await resp.json()) as NetClassesResponse;
}

/** Creates a new net class. fields carries only the numeric fields the
 * caller wants set (unset ones simply don't exist on the new class yet --
 * matches kicadpro.AddNetClass's own "never invents a value" discipline,
 * see backend testdata/SOURCES.md). */
export async function createNetClass(
  projectId: string,
  name: string,
  fields: Partial<Omit<NetClass, "name">>,
): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/net-classes`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, fields }),
  });
  await throwIfNotOk(resp, "create net class");
  return (await resp.json()) as NetClassesResponse;
}

/** Edits one or more fields of an existing net class; unspecified fields
 * are left completely untouched server-side (kicadpro.SetNetClassField's
 * own per-field discipline). */
export async function editNetClass(
  projectId: string,
  name: string,
  fields: Partial<Omit<NetClass, "name">>,
): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/net-classes/${encodeURIComponent(name)}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(fields),
  });
  await throwIfNotOk(resp, "edit net class");
  return (await resp.json()) as NetClassesResponse;
}

export async function deleteNetClass(projectId: string, name: string): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/net-classes/${encodeURIComponent(name)}`, {
    method: "DELETE",
  });
  await throwIfNotOk(resp, "delete net class");
  return (await resp.json()) as NetClassesResponse;
}

export async function createNetClassPattern(
  projectId: string,
  netclass: string,
  pattern: string,
): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/net-class-patterns`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ netclass, pattern }),
  });
  await throwIfNotOk(resp, "create net class pattern");
  return (await resp.json()) as NetClassesResponse;
}

export async function deleteNetClassPattern(projectId: string, index: number): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/net-class-patterns/${index}`, { method: "DELETE" });
  await throwIfNotOk(resp, "delete net class pattern");
  return (await resp.json()) as NetClassesResponse;
}

export async function setDesignRulePresets(
  projectId: string,
  presets: { track_widths?: number[]; via_presets?: ViaPreset[] },
): Promise<NetClassesResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/design-rule-presets`, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(presets),
  });
  await throwIfNotOk(resp, "set design rule presets");
  return (await resp.json()) as NetClassesResponse;
}

// --- Schematic (backend/cmd/server/schematic.go, internal/schview) ---
//
// Phase 3 slice 1: a render-only schematic viewer.
// A project's .kicad_sch is a second, independent file (same pattern as
// .kicad_pro above -- schematic.go's own doc comment), fetched as a plain
// JSON resource. No WS protocol surface, no undo/redo, no doc_version --
// these types mirror internal/schview's Go structs field-for-field (same
// json tags), not shared/protocol.ts's WS envelope shapes.

export interface SchInstancePath {
  project?: string;
  path: string;
  page?: string;
  reference?: string;
  unit?: number;
}

export interface SchSymbolInstance {
  uuid: string;
  lib_id: string;
  x: number;
  y: number;
  angle: number;
  mirror?: string;
  unit: number;
  reference: string;
  value: string;
  footprint?: string;
  instances?: SchInstancePath[];
}

export interface SchWire {
  uuid: string;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  point_count: number;
}

export interface SchJunction {
  uuid: string;
  x: number;
  y: number;
}

export interface SchSheet {
  uuid: string;
  name: string;
  file: string;
  x: number;
  y: number;
  w: number;
  h: number;
  instances?: SchInstancePath[];
}

export interface SchLabel {
  uuid: string;
  text: string;
  x: number;
  y: number;
  angle: number;
}

export interface SchNoConnect {
  uuid: string;
  x: number;
  y: number;
}

export interface SchText {
  uuid: string;
  value: string;
  x: number;
  y: number;
  angle: number;
}

export interface SchPoint {
  x: number;
  y: number;
}

/** stroke_type/fill_type are the raw keyword schview.go's own Rectangle/
 * Circle/Polyline structs preserve (e.g. "default", "none", "background")
 * -- not a closed TS union, since the real corpus already shows more than
 * one fill value and this package doesn't assume a closed set either. */
export interface SchRectangle {
  unit: number;
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  stroke_width: number;
  stroke_type: string;
  fill_type: string;
}

export interface SchCircle {
  unit: number;
  cx: number;
  cy: number;
  r: number;
  stroke_width: number;
  stroke_type: string;
  fill_type: string;
}

export interface SchPolyline {
  unit: number;
  points: SchPoint[];
  stroke_width: number;
  stroke_type: string;
  fill_type: string;
}

/** electrical_type/graphic_style are the raw keyword actually present
 * (schview.Pin's own doc comment lists what's been observed in the real
 * corpus) -- not validated against a closed set here either. */
export interface SchPin {
  unit: number;
  electrical_type: string;
  graphic_style: string;
  x: number;
  y: number;
  angle: number;
  length: number;
  name: string;
  number: string;
}

/** One distinct library symbol definition, keyed by lib_id in
 * Schematic.symbol_defs -- real body/pin graphics, not a placeholder shape.
 * unit 0 (on any of Rectangles/Circles/Polylines/Pins) means "shared across
 * every unit"; a placed SchSymbolInstance with a given `unit` should render
 * this def's unit-0 primitives unioned with that specific unit's own
 * (schview.SymbolDef's own doc comment). */
export interface SchSymbolDef {
  lib_id: string;
  rectangles?: SchRectangle[];
  circles?: SchCircle[];
  polylines?: SchPolyline[];
  pins?: SchPin[];
}

export interface Schematic {
  version: string;
  generator: string;
  uuid: string;
  lib_symbol_ids?: string[];
  symbol_defs?: Record<string, SchSymbolDef>;
  symbols?: SchSymbolInstance[];
  wires?: SchWire[];
  junctions?: SchJunction[];
  /** Rendered as boxes only in this slice -- Sheetfile is exposed but not
   * walked into (a deliberate single-sheet-first scope decision). */
  sheets?: SchSheet[];
  labels?: SchLabel[];
  no_connects?: SchNoConnect[];
  texts?: SchText[];
  root_sheet_instances?: SchInstancePath[];
  unresolved_lib_ids?: string[];
}

export interface SchematicResponse {
  has_schematic: boolean;
  kicad_version?: string;
  generator?: string;
  write_access: boolean;
  schematic?: Schematic;
}

/** Read-only fetch -- a project with no schematic yet reports
 * has_schematic: false with no `schematic` payload, not an error. */
export async function getSchematic(projectId: string): Promise<SchematicResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/schematic`);
  await throwIfNotOk(resp, "get schematic");
  return (await resp.json()) as SchematicResponse;
}

export interface UploadSchematicResponse {
  kicad_version: string;
  generator: string;
  write_access: boolean;
}

export async function uploadSchematic(projectId: string, file: File): Promise<UploadSchematicResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/schematic`, { method: "POST", body: file });
  await throwIfNotOk(resp, "upload schematic");
  return (await resp.json()) as UploadSchematicResponse;
}

/** Creates a schematic from nothing (kicad.NewBlankSchematic) rather than
 * an uploaded file -- the schematic-side counterpart to createBlankProject
 * above. Fails (409, surfaced via throwIfNotOk) if the project already has
 * a schematic; re-upload is the only way to replace one. */
export async function createBlankSchematic(projectId: string): Promise<UploadSchematicResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/schematic/blank`, { method: "POST" });
  await throwIfNotOk(resp, "create blank schematic");
  return (await resp.json()) as UploadSchematicResponse;
}

/** One footprint's schematic-symbol resolution, as generateSchematicFromPCB
 * reports it (backend/internal/schgen.Resolution) -- symbol_lib_id is only
 * present when resolved is true. */
export interface SchGenResolution {
  ref: string;
  library_id: string;
  symbol_lib_id?: string;
  resolved: boolean;
}

/** What generateSchematicFromPCB actually did, per footprint -- the same
 * "state exactly what was resolved vs. generic, never leave it implicit"
 * discipline as the cross-platform importer's FidelityReport. */
export interface SchGenReport {
  total_footprints: number;
  resolved_count: number;
  generic_count: number;
  nets_wired: number;
  resolutions: SchGenResolution[];
}

export interface GenerateSchematicResponse extends UploadSchematicResponse {
  report: SchGenReport;
}

/** Generates an initial schematic from the project's current PCB
 * footprints/nets (internal/schgen) -- a one-time reverse-netlist
 * bootstrap for a project that has real board data but no schematic yet,
 * not back-annotation (there's no existing schematic to reconcile
 * against). Fails (409, surfaced via throwIfNotOk) if the project already
 * has a schematic, same as createBlankSchematic. */
export async function generateSchematicFromPCB(projectId: string): Promise<GenerateSchematicResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/schematic/generate-from-pcb`, { method: "POST" });
  await throwIfNotOk(resp, "generate schematic from PCB");
  return (await resp.json()) as GenerateSchematicResponse;
}

export interface SaveSchematicResponse {
  type: "SAVED";
  uri: string;
  doc_version: number;
}

/** Non-destructive save of the live schematic authoring session (Phase 3
 * slice 2) -- mirrors saveProject exactly, against the schematic's own
 * endpoint/session (cmd/server/schematic.go's handleSaveSchematic). */
export async function saveSchematic(projectId: string): Promise<SaveSchematicResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/schematic/save`, { method: "POST" });
  await throwIfNotOk(resp, "save schematic");
  return (await resp.json()) as SaveSchematicResponse;
}

// --- Symbol library (backend/cmd/server/symbols.go) -------------------

export interface SymbolSearchResult {
  id: string;
  library: string;
  name: string;
  reference_prefix: string;
  description: string;
  keywords: string[];
  is_power: boolean;
  pin_count: number;
  unit_count: number;
}

/** Searches (or, for an empty query, browses) the hosted symbol library for
 * the schematic editor's placement tool. Not project-scoped, same
 * rationale as searchFootprints. */
export async function searchSymbols(query: string): Promise<SymbolSearchResult[]> {
  const qs = query ? `?q=${encodeURIComponent(query)}` : "";
  const resp = await authedFetch(`/api/symbols/search${qs}`);
  await throwIfNotOk(resp, "search symbols");
  return (await resp.json()) as SymbolSearchResult[];
}

// --- DRC (backend/cmd/server/drc.go) ----------------------------------

export type DrcViolationItem = ViolationItem;
export type DrcViolation = Violation;

export interface DrcResponse {
  build_used: string;
  kicad_version: string;
  violations: DrcViolation[];
  unconnected_items: DrcViolation[];
}

/** Runs a real kicad-cli DRC pass against the project's current live state
 * (docs/architecture/manufacturing-and-batch-tooling.md's "The sandbox:
 * two KiCad builds, not one" section) -- can take up to ~90s on a large board (batchTimeout's
 * own comment in export.go, based on a real measured ~42s run), so callers
 * should show a loading state, not assume this resolves quickly. */
export async function runDRC(projectId: string): Promise<DrcResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/drc`, { method: "POST" });
  await throwIfNotOk(resp, "run DRC");
  return (await resp.json()) as DrcResponse;
}

// --- AI assistant (backend/cmd/server/assistant.go, Phase 6 Track B) ------

/** Asks the analysis-only assistant a question; progress and the final answer arrive as SSE events through
 * onEvent. The stream is read with fetch (not EventSource) because the request needs the bearer token. The LLM
 * key never leaves the server; this only talks to our own endpoint. */
export async function askAssistant(
  projectId: string,
  question: string,
  onEvent: (e: AssistantEvent) => void,
  opts: { skipDrc?: boolean; signal?: AbortSignal } = {},
): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}/assistant/ask`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ question, skip_drc: opts.skipDrc ?? false }),
    signal: opts.signal,
  });
  await throwIfNotOk(resp, "ask the assistant");
  await readSse(resp, onEvent);
}

async function readSse(resp: Response, onEvent: (e: AssistantEvent) => void): Promise<void> {
  if (!resp.body) throw new Error("the assistant returned no stream");
  const reader = resp.body.getReader();
  const decoder = new TextDecoder();
  const parser = new SseParser();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    for (const ev of parser.push(decoder.decode(value, { stream: true }))) onEvent(ev);
  }
}

/** Asks the assistant to propose fixes for DRC errors (runs real DRC server-side; can take a while). Empty
 * violationIds means "the largest auto-fixable group". The result arrives as a "proposal" event. */
export async function proposeFixes(
  projectId: string,
  violationIds: string[],
  onEvent: (e: AssistantEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}/assistant/propose`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ violation_ids: violationIds }),
    signal,
  });
  await throwIfNotOk(resp, "propose fixes");
  await readSse(resp, onEvent);
}

export async function getProposal(projectId: string, proposalId: string): Promise<ProposalView> {
  const resp = await authedFetch(`/api/projects/${projectId}/assistant/proposals/${proposalId}`);
  await throwIfNotOk(resp, "load the proposal");
  return (await resp.json()) as ProposalView;
}

export type MergeOutcome = { merged: true; docVersion: number } | { merged: false; reason: "stale" | "failed" };

/** Merges a proposal into the live board as ordinary undoable commands. */
export async function mergeProposal(projectId: string, proposalId: string): Promise<MergeOutcome> {
  const resp = await authedFetch(`/api/projects/${projectId}/assistant/proposals/${proposalId}/merge`, { method: "POST" });
  if (resp.status === 409) {
    const body = (await resp.json().catch(() => ({}))) as { code?: string };
    return { merged: false, reason: body.code === "STALE_PROPOSAL" ? "stale" : "failed" };
  }
  await throwIfNotOk(resp, "merge the proposal");
  const body = (await resp.json()) as { doc_version: number };
  return { merged: true, docVersion: body.doc_version };
}

export async function rejectProposal(projectId: string, proposalId: string): Promise<void> {
  const resp = await authedFetch(`/api/projects/${projectId}/assistant/proposals/${proposalId}/reject`, { method: "POST" });
  await throwIfNotOk(resp, "discard the proposal");
}

// --- Netlist / ERC (backend/cmd/server/netlist.go, Phase 3 slice 4) ----

export interface NetlistNode {
  ref: string;
  pin: string;
  pin_function?: string;
  pin_type?: string;
}

export interface NetlistNet {
  code: string;
  name: string;
  class: string;
  nodes: NetlistNode[];
}

export interface NetlistComponent {
  ref: string;
  value: string;
  footprint?: string;
}

export interface NetlistResponse {
  build_used: string;
  components: NetlistComponent[];
  nets: NetlistNet[];
}

/** Runs a real kicad-cli `sch export netlist` pass against the schematic's
 * current live session (docs/architecture/schematic-editor.md's "Netlist
 * and ERC: delegated, not reimplemented" section)
 * and returns the parsed components/nets. */
export async function runNetlist(projectId: string): Promise<NetlistResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/netlist`, { method: "POST" });
  await throwIfNotOk(resp, "run netlist");
  return (await resp.json()) as NetlistResponse;
}

export type ErcViolationItem = ViolationItem;
export type ErcViolation = Violation;

export interface ErcSheet {
  path: string;
  uuid_path: string;
  violations: ErcViolation[];
}

export interface ErcResponse {
  build_used: string;
  kicad_version: string;
  sheets: ErcSheet[];
}

/** Runs a real kicad-cli ERC pass against the schematic's current live
 * session, mirroring runDRC exactly (same delegate-to-kicad-cli
 * rationale). ERC's own report shape nests violations per sheet, unlike
 * DRC's flat array -- see backend/cmd/server/netlist.go's own doc comment. */
export async function runERC(projectId: string): Promise<ErcResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/erc`, { method: "POST" });
  await throwIfNotOk(resp, "run ERC");
  return (await resp.json()) as ErcResponse;
}

// --- Update PCB from schematic (backend/cmd/server/syncpcb.go, Phase 3 slice 5) ---

export interface SyncComponentDiff {
  ref: string;
  value: string;
  footprint_id?: string;
  status: "add" | "present" | "unresolved_footprint";
}

export interface SyncDiffResponse {
  to_add: SyncComponentDiff[];
  present: SyncComponentDiff[];
  unresolved: SyncComponentDiff[];
  to_remove: string[];
}

/** Computes (without applying) the diff between the schematic's current
 * netlist and the board's current footprint set (R-SCH-7's "reviewable
 * change preview before it is applied"). Single-sheet-only scope: matches
 * by reference designator alone (see syncpcb.go's own doc comment for
 * why that's sufficient here but not
 * docs/architecture/schematic-editor.md's "Schematic → PCB sync" section's
 * full answer). */
export async function syncPcbPreview(projectId: string): Promise<SyncDiffResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/sync-pcb/preview`, { method: "POST" });
  await throwIfNotOk(resp, "sync preview");
  return (await resp.json()) as SyncDiffResponse;
}

export interface SyncApplyResponse {
  added: string[];
  failed: Record<string, string>;
  skipped: SyncDiffResponse;
}

/** Applies the "to add" half of the diff: one real, undoable, logged
 * CREATE_FOOTPRINT per netlist component missing from the board,
 * placed in a simple staging grid (the netlist carries no placement hint
 * at all). Never removes a board footprint automatically, even one no
 * longer in the netlist (R-SCH-7). */
export async function syncPcbApply(projectId: string): Promise<SyncApplyResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/sync-pcb/apply`, { method: "POST" });
  await throwIfNotOk(resp, "sync apply");
  return (await resp.json()) as SyncApplyResponse;
}

/** One manufacturing pre-flight gate's outcome (backend/cmd/server/
 * manufacturing_readiness.go). "unknown" covers both "batch tooling
 * unavailable" and "this gate needs a schematic that doesn't exist yet" --
 * never silently reported as pass. */
export interface GateResult {
  status: "pass" | "fail" | "unknown";
  detail: string;
}

export interface ReadinessResponse {
  drc_clean: GateResult;
  erc_clean: GateResult;
  footprints_assigned: GateResult;
  zones_filled: GateResult;
  /** Fix 4, ISS-02: "fail" iff some live zone's own CREATE_ZONE command was
   * logged with a degraded fill (a real, disclosed clearance-precision
   * compromise -- see internal/zonefill's package doc). "unknown" when any
   * live zone predates that tracking (came from the uploaded file, or was
   * created before this gate shipped) and can't be classified either way --
   * never silently "pass" in that case. This is the one gate
   * ManufacturingScreen.tsx actually blocks exports on; every other gate
   * here stays informational. */
  zones_degraded: GateResult;
  schematic_pcb_in_sync: GateResult;
}

/** Runs all five manufacturing pre-flight gates against the project's
 * current live state. Not free (it runs a real DRC pass, and ERC/netlist
 * if a schematic exists) -- callers should only call this from an explicit
 * "Run checks" action, never automatically on screen open. */
export async function getManufacturingReadiness(projectId: string): Promise<ReadinessResponse> {
  const resp = await authedFetch(`/api/projects/${projectId}/manufacturing/readiness`);
  await throwIfNotOk(resp, "check manufacturing readiness");
  return (await resp.json()) as ReadinessResponse;
}

/** api_key is a query param, not a header: browsers can't set custom
 * headers on a WebSocket handshake. internal/auth.Service.FromWSRequest
 * accepts a `session_token` query param specifically for this route (its
 * own doc comment) -- NOT `api_key`, which was Phase 1's now-retired
 * dev-stub param name. */
export function wsURL(projectId: string): string {
  const base = API_BASE_URL.replace(/^http/, "ws");
  const token = getToken() ?? "";
  return `${base}/ws/projects/${projectId}?session_token=${encodeURIComponent(token)}`;
}

/** Schematic-side counterpart of wsURL (Phase 3 slice 2) -- same
 * query-param auth workaround, against the separate schematic WS route
 * (ws.SchematicRouter, an independent session/lease/log from the board's). */
export function schWsURL(projectId: string): string {
  const base = API_BASE_URL.replace(/^http/, "ws");
  const token = getToken() ?? "";
  return `${base}/ws/projects/${projectId}/schematic?session_token=${encodeURIComponent(token)}`;
}
