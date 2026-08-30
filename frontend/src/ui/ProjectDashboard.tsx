import { useCallback, useEffect, useRef, useState } from "react";
import {
  createBlankProject,
  deleteProject,
  duplicateProject,
  listProjects,
  logout,
  renameProject,
  setProjectArchived,
  uploadBoard,
  UnauthorizedError,
  type ProjectSummary,
  type UploadResponse,
} from "./api";

export interface ProjectDashboardProps {
  /** Opens the placement editor against an already-created project --
   * either one just uploaded/duplicated (UploadResponse) or one already in
   * the list (constructed from its ProjectSummary). */
  onOpenProject: (project: UploadResponse) => void;
  /** Opens the read-only schematic viewer (Phase 3 slice 1,
   * tmp/phase-3/ROADMAP.md) for a project -- whether or not it has a
   * schematic yet is decided inside SchematicViewer itself (it shows an
   * upload affordance when none exists), not here, since ProjectSummary
   * doesn't carry a has_schematic field. */
  onOpenSchematic: (project: UploadResponse) => void;
  /** The session's bearer token is invalid/expired (a 401 from any call
   * here) -- the caller (App.tsx) resets to the auth screen. */
  onUnauthorized: () => void;
}

/**
 * The landing page between login and the placement editor (R-ACC-2's
 * project CRUD): list/rename/archive/unarchive/delete/duplicate, plus
 * uploading a new project. Previously there was no such page at all --
 * PCBEditor.tsx owned a single UploadForm and nothing else, so a second
 * project was unreachable from the browser.
 */
export function ProjectDashboard({ onOpenProject, onOpenSchematic, onUnauthorized }: ProjectDashboardProps) {
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [showArchived, setShowArchived] = useState(false);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [confirmingDeleteId, setConfirmingDeleteId] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const [showBlankForm, setShowBlankForm] = useState(false);
  const [blankName, setBlankName] = useState("");
  const [creatingBlank, setCreatingBlank] = useState(false);
  const [blankError, setBlankError] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setProjects(await listProjects(showArchived));
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [showArchived, onUnauthorized]);

  useEffect(() => {
    // Mount-time (and showArchived-toggle) data fetch -- React's own
    // documented "Fetching data" effect pattern. The lint rule below
    // assumes every effect either mirrors React state onto an external
    // system or reacts to that system's own callbacks; an initial fetch
    // fits neither shape but is still the standard way to load a list on
    // mount.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void refresh();
  }, [refresh]);

  const handleUpload = async (file: File) => {
    setUploadError(null);
    setUploading(true);
    try {
      const result = await uploadBoard(file);
      await refresh();
      onOpenProject(result);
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

  const handleCreateBlank = async () => {
    setBlankError(null);
    setCreatingBlank(true);
    try {
      const result = await createBlankProject(blankName);
      setShowBlankForm(false);
      setBlankName("");
      onOpenProject(result);
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setBlankError(err instanceof Error ? err.message : String(err));
    } finally {
      setCreatingBlank(false);
    }
  };

  const withBusy = async (id: string, action: () => Promise<void>) => {
    setBusyId(id);
    setError(null);
    try {
      await action();
      await refresh();
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const handleOpen = (p: ProjectSummary) => {
    onOpenProject({
      id: p.id,
      kicad_version: p.kicad_version,
      generator: p.generator,
      write_access: p.write_access,
    });
  };

  const handleOpenSchematic = (p: ProjectSummary) => {
    onOpenSchematic({
      id: p.id,
      kicad_version: p.kicad_version,
      generator: p.generator,
      write_access: p.write_access,
    });
  };

  const handleLogout = async () => {
    await logout();
    onUnauthorized();
  };

  return (
    <div className="flex h-screen w-screen flex-col bg-neutral-950 text-neutral-100">
      <header className="flex h-12 shrink-0 items-center justify-between border-b border-neutral-800 px-4">
        <h1 className="text-sm font-semibold tracking-wide text-neutral-300 uppercase">Your projects</h1>
        <button type="button" onClick={handleLogout} className="text-xs text-neutral-500 hover:text-neutral-300">
          Log out
        </button>
      </header>

      <main className="flex-1 overflow-y-auto p-6">
        <section className="mb-6 flex items-center gap-3 rounded-lg border border-neutral-800 bg-neutral-900 p-4">
          <label className="flex cursor-pointer items-center gap-2 rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600">
            {uploading ? "Uploading..." : "Upload new project"}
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
          <span className="text-xs text-neutral-500">Uploads a .kicad_pcb file as a new project.</span>
          {uploadError && <span className="text-xs text-red-400">{uploadError}</span>}

          <span className="mx-1 h-4 w-px bg-neutral-800" aria-hidden="true" />

          {showBlankForm ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                void handleCreateBlank();
              }}
              className="flex items-center gap-2"
            >
              <input
                autoFocus
                value={blankName}
                onChange={(e) => setBlankName(e.target.value)}
                placeholder="Untitled Board"
                disabled={creatingBlank}
                className="w-48 rounded border border-neutral-700 bg-neutral-800 px-2 py-1.5 text-sm text-neutral-100"
              />
              <button
                type="submit"
                disabled={creatingBlank}
                className="rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600"
              >
                {creatingBlank ? "Creating..." : "Create"}
              </button>
              <button
                type="button"
                disabled={creatingBlank}
                onClick={() => {
                  setShowBlankForm(false);
                  setBlankName("");
                  setBlankError(null);
                }}
                className="text-xs text-neutral-500 hover:text-neutral-300"
              >
                Cancel
              </button>
            </form>
          ) : (
            <button
              type="button"
              onClick={() => setShowBlankForm(true)}
              className="rounded border border-neutral-700 px-3 py-1.5 text-sm font-medium text-neutral-200 hover:bg-neutral-800"
            >
              New blank project
            </button>
          )}
          {blankError && <span className="text-xs text-red-400">{blankError}</span>}
        </section>

        <div className="mb-3 flex items-center justify-between">
          <label className="flex items-center gap-2 text-xs text-neutral-400">
            <input
              type="checkbox"
              checked={showArchived}
              onChange={(e) => setShowArchived(e.target.checked)}
              className="h-3.5 w-3.5 accent-blue-600"
            />
            Show archived
          </label>
          {error && <span className="text-xs text-red-400">{error}</span>}
        </div>

        {loading ? (
          <p className="text-sm text-neutral-500">Loading...</p>
        ) : projects.length === 0 ? (
          <p className="text-sm text-neutral-500">No projects yet. Upload one above to get started.</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {projects.map((p) => (
              <ProjectRow
                key={p.id}
                project={p}
                busy={busyId === p.id}
                renaming={renamingId === p.id}
                confirmingDelete={confirmingDeleteId === p.id}
                onOpen={() => handleOpen(p)}
                onOpenSchematic={() => handleOpenSchematic(p)}
                onStartRename={() => setRenamingId(p.id)}
                onCancelRename={() => setRenamingId(null)}
                onCommitRename={(name) =>
                  withBusy(p.id, async () => {
                    await renameProject(p.id, name);
                    setRenamingId(null);
                  })
                }
                onToggleArchive={() => withBusy(p.id, () => setProjectArchived(p.id, !p.archived_at))}
                onDuplicate={() => withBusy(p.id, () => duplicateProject(p.id).then(() => undefined))}
                onStartDelete={() => setConfirmingDeleteId(p.id)}
                onCancelDelete={() => setConfirmingDeleteId(null)}
                onConfirmDelete={() =>
                  withBusy(p.id, async () => {
                    await deleteProject(p.id);
                    setConfirmingDeleteId(null);
                  })
                }
              />
            ))}
          </ul>
        )}
      </main>
    </div>
  );
}

interface ProjectRowProps {
  project: ProjectSummary;
  busy: boolean;
  renaming: boolean;
  confirmingDelete: boolean;
  onOpen: () => void;
  onOpenSchematic: () => void;
  onStartRename: () => void;
  onCancelRename: () => void;
  onCommitRename: (name: string) => void;
  onToggleArchive: () => void;
  onDuplicate: () => void;
  onStartDelete: () => void;
  onCancelDelete: () => void;
  onConfirmDelete: () => void;
}

function ProjectRow({
  project,
  busy,
  renaming,
  confirmingDelete,
  onOpen,
  onOpenSchematic,
  onStartRename,
  onCancelRename,
  onCommitRename,
  onToggleArchive,
  onDuplicate,
  onStartDelete,
  onCancelDelete,
  onConfirmDelete,
}: ProjectRowProps) {
  const [name, setName] = useState(project.name);
  const isArchived = Boolean(project.archived_at);

  return (
    <li className="flex items-center gap-3 rounded-lg border border-neutral-800 bg-neutral-900 px-4 py-3">
      <div className="min-w-0 flex-1">
        {renaming ? (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              onCommitRename(name);
            }}
            className="flex gap-2"
          >
            <input
              autoFocus
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="min-w-0 flex-1 rounded border border-neutral-700 bg-neutral-800 px-2 py-1 text-sm text-neutral-100"
            />
            <button type="submit" disabled={busy} className="text-xs text-blue-400 hover:text-blue-300">
              Save
            </button>
            <button type="button" onClick={onCancelRename} className="text-xs text-neutral-500 hover:text-neutral-300">
              Cancel
            </button>
          </form>
        ) : (
          <div className="flex items-center gap-2">
            <span className="truncate text-sm text-neutral-100">{project.name}</span>
            {isArchived && (
              <span className="rounded-full bg-neutral-800 px-1.5 py-0.5 text-[10px] text-neutral-400">Archived</span>
            )}
            {!project.write_access && (
              <span
                className="rounded-full bg-yellow-900/40 px-1.5 py-0.5 text-[10px] text-yellow-300"
                title="Unsupported KiCad version -- opens read-only"
              >
                Read-only
              </span>
            )}
          </div>
        )}
        <p className="text-xs text-neutral-500">
          {project.kicad_version || "unknown version"} · revision {project.latest_revision}
        </p>
      </div>

      {confirmingDelete ? (
        <div className="flex items-center gap-2 text-xs">
          <span className="text-red-300">Delete permanently?</span>
          <button type="button" disabled={busy} onClick={onConfirmDelete} className="text-red-400 hover:text-red-300">
            Confirm
          </button>
          <button type="button" onClick={onCancelDelete} className="text-neutral-500 hover:text-neutral-300">
            Cancel
          </button>
        </div>
      ) : (
        <div className="flex shrink-0 items-center gap-3 text-xs">
          <button type="button" disabled={busy} onClick={onOpen} className="text-blue-400 hover:text-blue-300">
            Open
          </button>
          <button type="button" disabled={busy} onClick={onOpenSchematic} className="text-blue-400 hover:text-blue-300">
            Schematic
          </button>
          <button type="button" disabled={busy || renaming} onClick={onStartRename} className="text-neutral-400 hover:text-neutral-200">
            Rename
          </button>
          <button type="button" disabled={busy} onClick={onDuplicate} className="text-neutral-400 hover:text-neutral-200">
            Duplicate
          </button>
          <button type="button" disabled={busy} onClick={onToggleArchive} className="text-neutral-400 hover:text-neutral-200">
            {isArchived ? "Unarchive" : "Archive"}
          </button>
          <button type="button" disabled={busy} onClick={onStartDelete} className="text-red-400 hover:text-red-300">
            Delete
          </button>
        </div>
      )}
    </li>
  );
}
