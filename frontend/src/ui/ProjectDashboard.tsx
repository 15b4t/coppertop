import { useCallback, useEffect, useState } from "react";
import {
  createBlankProject,
  createBlankSchematic,
  deleteProject,
  duplicateProject,
  listProjects,
  logout,
  renameProject,
  setProjectArchived,
  UnauthorizedError,
  type ProjectSummary,
  type UploadResponse,
} from "./api";
import { SettingsIcon } from "./icons";
import { Blueprint, Button, ConfirmModal, Divider, IconButton, Tag } from "./kit";
import type { Theme } from "./theme";
import { showError, showToast } from "./toast";

export interface ProjectDashboardProps {
  /** Opens the placement editor against an already-created project --
   * either one just uploaded/duplicated (UploadResponse) or one already in
   * the list (constructed from its ProjectSummary). */
  onOpenProject: (project: UploadResponse) => void;
  /** Opens the read-only schematic viewer (Phase 3 slice 1) for a project -- whether or not it has a
   * schematic yet is decided inside SchematicViewer itself (it shows an
   * upload affordance when none exists), not here, since ProjectSummary
   * doesn't carry a has_schematic field. */
  onOpenSchematic: (project: UploadResponse) => void;
  /** Manufacturing is a planned-feature preview (see ManufacturingScreen's
   * own doc comment) -- reachable from the featured card the same way
   * Open PCB/Open schematic are. */
  onOpenManufacturing: (project: UploadResponse) => void;
  /** Navigates to the dedicated Import screen (real KiCad upload lives
   * there now; every other CAD format is a "not implemented" preview) --
   * this component no longer owns an upload flow itself. */
  onOpenImport: () => void;
  /** Opens the app-wide Settings screen (theme, keyboard shortcuts). */
  onOpenSettings: () => void;
  /** The session's bearer token is invalid/expired (a 401 from any call
   * here) -- the caller (App.tsx) resets to the auth screen. */
  onUnauthorized: () => void;
  /** Chrome theme state, owned by App.tsx (src/ui/theme.ts) -- rendered
   * inline in this header rather than as a floating overlay so it can't
   * cover another control (see App.tsx's own comment on this). */
  theme: Theme;
  onToggleTheme: () => void;
}

function formatDate(iso: string): string {
  try {
    return new Date(iso).toLocaleString(undefined, { month: "short", day: "numeric", year: "numeric", hour: "numeric", minute: "2-digit" });
  } catch {
    return iso;
  }
}

/**
 * The landing page between login and the placement editor (R-ACC-2's
 * project CRUD): list/rename/archive/unarchive/delete/duplicate, plus
 * uploading a new project. Previously there was no such page at all --
 * PCBEditor.tsx owned a single UploadForm and nothing else, so a second
 * project was unreachable from the browser.
 *
 * Styled after the coppertop mockup's Home screen: the most-recently-*opened* project (the
 * list is server-sorted `COALESCE(last_opened_at, created_at) DESC`,
 * backend/cmd/server/projects.go -- QA-2) gets the blueprint-framed
 * featured card; the rest render as a compact list. Every project keeps
 * the same full action set regardless -- the featured treatment is visual
 * only, not a capability difference.
 */
export function ProjectDashboard({
  onOpenProject,
  onOpenSchematic,
  onOpenManufacturing,
  onOpenImport,
  onOpenSettings,
  onUnauthorized,
  theme,
  onToggleTheme,
}: ProjectDashboardProps) {
  const [projects, setProjects] = useState<ProjectSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [showArchived, setShowArchived] = useState(false);
  const [query, setQuery] = useState("");
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [confirmingDeleteId, setConfirmingDeleteId] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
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

  /**
   * Schematic-first project creation. Every project still has a real
   * (blank) PCB from the moment it's created (createBlankProject's own doc
   * comment) -- PCBEditor.tsx has no empty-board state and nothing here
   * changes that invariant. What changes is the starting *view*: this
   * creates the blank PCB and a blank schematic together, then lands the
   * user on the schematic, so starting a design the way
   * docs/history/plan/phase_03.md's S3-1 actually describes ("draws a schematic...
   * syncs it to a new PCB") doesn't require the PCB-first detour the
   * dashboard previously forced (create a blank project, then separately
   * discover the blank-schematic button inside the schematic viewer).
   */
  const handleCreateBlankSchematicFirst = async () => {
    setBlankError(null);
    setCreatingBlank(true);
    try {
      const result = await createBlankProject(blankName);
      await createBlankSchematic(result.id);
      setShowBlankForm(false);
      setBlankName("");
      onOpenSchematic(result);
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
    try {
      await action();
      await refresh();
    } catch (err) {
      if (err instanceof UnauthorizedError) {
        onUnauthorized();
        return;
      }
      // Toasted, not the inline `error` state below: withBusy always acts on
      // one specific row (rename/archive/duplicate/delete), and that row has
      // no visual link to an error message floating up near the "Show
      // archived" checkbox -- unlike `error`, which is refresh()'s own "the
      // whole list failed to load" state, genuinely worth showing inline
      // where the list would otherwise be.
      showError(err instanceof Error ? err.message : String(err));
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
      name: p.name,
    });
  };

  const handleOpenSchematic = (p: ProjectSummary) => {
    onOpenSchematic({
      id: p.id,
      kicad_version: p.kicad_version,
      generator: p.generator,
      write_access: p.write_access,
      name: p.name,
    });
  };

  const handleOpenManufacturing = (p: ProjectSummary) => {
    onOpenManufacturing({
      id: p.id,
      kicad_version: p.kicad_version,
      generator: p.generator,
      write_access: p.write_access,
      name: p.name,
    });
  };

  const handleLogout = async () => {
    await logout();
    onUnauthorized();
  };

  const rowProps = (p: ProjectSummary) => ({
    project: p,
    busy: busyId === p.id,
    renaming: renamingId === p.id,
    onOpen: () => handleOpen(p),
    onOpenSchematic: () => handleOpenSchematic(p),
    onOpenManufacturing: () => handleOpenManufacturing(p),
    onStartRename: () => setRenamingId(p.id),
    onCancelRename: () => setRenamingId(null),
    onCommitRename: (name: string) =>
      withBusy(p.id, async () => {
        await renameProject(p.id, name);
        setRenamingId(null);
        showToast(`Renamed to \u201c${name.trim()}\u201d`);
      }),
    onToggleArchive: () =>
      withBusy(p.id, async () => {
        await setProjectArchived(p.id, !p.archived_at);
        showToast(p.archived_at ? `Unarchived \u201c${p.name}\u201d` : `Archived \u201c${p.name}\u201d`);
      }),
    onDuplicate: () =>
      withBusy(p.id, async () => {
        await duplicateProject(p.id);
        showToast(`Duplicated \u201c${p.name}\u201d`);
      }),
    onStartDelete: () => setConfirmingDeleteId(p.id),
  });

  // Single top-level modal (QA-5), not one confirm-UI per row: a real
  // confirmation for an irreversible action, replacing the small inline
  // text-swap that was too easy to trigger by mistake next to the row's
  // other actions.
  const deletingProject = projects.find((p) => p.id === confirmingDeleteId) ?? null;
  const handleConfirmDelete = () => {
    if (!confirmingDeleteId) return;
    const id = confirmingDeleteId;
    void withBusy(id, async () => {
      await deleteProject(id);
      setConfirmingDeleteId(null);
      showToast("Project deleted");
    });
  };

  const needle = query.trim().toLowerCase();
  const visible = needle ? projects.filter((p) => p.name.toLowerCase().includes(needle)) : projects;
  const [featured, ...rest] = visible;

  return (
    <div className="flex h-screen w-screen flex-col bg-app-bg text-app-text">
      <header className="flex h-9 shrink-0 items-center justify-between border-b border-app-line bg-app-toolbar px-3">
        <span className="font-heading text-[15px] font-semibold tracking-[.13em] text-app-text uppercase">
          coppertop
        </span>
        <div className="flex items-center gap-2.5">
          <IconButton
            title={theme === "light" ? "Switch to dark chrome" : "Switch to light chrome"}
            onClick={onToggleTheme}
          >
            {theme === "light" ? "☾" : "☀"}
          </IconButton>
          <IconButton title="Settings (theme, shortcuts)" onClick={onOpenSettings}>
            <SettingsIcon width={13} height={13} />
          </IconButton>
          <Divider />
          <button type="button" onClick={handleLogout} className="cursor-pointer px-2 py-1.5 text-xs text-app-dim hover:text-app-text">
            Log out
          </button>
        </div>
      </header>

      <main className="flex-1 overflow-y-auto">
        <div className="mx-auto max-w-[1080px] px-10 pt-11 pb-15">
          <div className="flex items-end justify-between border-b border-app-line pb-3.5">
            <div>
              <div className="font-heading text-[10.5px] font-semibold tracking-[.16em] text-app-accent uppercase">
                Workspace
              </div>
              <h1 className="mt-0.5 text-[38px] leading-none">Projects</h1>
            </div>
            <div className="flex gap-1.5">
              <Button size="lg" onClick={onOpenImport}>
                Import existing design
              </Button>
              <Button variant="solid" size="lg" onClick={() => setShowBlankForm((v) => !v)}>
                New project
              </Button>
            </div>
          </div>

          {showBlankForm && (
            <form
              // QA-9: neither creation path is the product's default (real
              // EDA tools treat schematic-first as canonical, but this
              // product's own cross-platform-import pitch is inherently
              // PCB-shaped, so neither should be nudged over the other) --
              // preventDefault only, no implicit Enter-key winner. Both
              // buttons below are plain/ghost and require an explicit click.
              onSubmit={(e) => e.preventDefault()}
              className="mt-3 flex items-center gap-2"
            >
              <label className="text-xs text-app-dim" htmlFor="new-project-name">
                Project name
              </label>
              <input
                id="new-project-name"
                autoFocus
                value={blankName}
                onChange={(e) => setBlankName(e.target.value)}
                placeholder="Untitled Project"
                disabled={creatingBlank}
                className="w-56 border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
              />
              <Button type="button" size="md" disabled={creatingBlank} onClick={() => void handleCreateBlank()}>
                {creatingBlank ? "Creating..." : "Start with PCB"}
              </Button>
              <Button
                type="button"
                size="md"
                disabled={creatingBlank}
                onClick={() => void handleCreateBlankSchematicFirst()}
                title="Also creates a blank PCB (every project has one) -- opens the schematic view first"
              >
                {creatingBlank ? "Creating..." : "Start with schematic"}
              </Button>
              <button
                type="button"
                disabled={creatingBlank}
                onClick={() => {
                  setShowBlankForm(false);
                  setBlankName("");
                  setBlankError(null);
                }}
                className="cursor-pointer px-1.5 py-1 text-xs text-app-dim hover:text-app-text"
              >
                Cancel
              </button>
              {blankError && <span className="text-xs text-err">{blankError}</span>}
            </form>
          )}

          <div className="mt-4 flex items-center justify-between">
            <label className="flex cursor-pointer items-center gap-2 text-xs text-app-dim">
              <input
                type="checkbox"
                checked={showArchived}
                onChange={(e) => setShowArchived(e.target.checked)}
                className="h-3.5 w-3.5 accent-app-accent"
              />
              Show archived
            </label>
            <div className="flex items-center gap-3">
              {error && <span className="text-xs text-err">{error}</span>}
              <span className="text-[11px] text-app-faint">Most recently opened first</span>
              <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="Search projects"
                aria-label="Search projects"
                className="w-48 border border-app-line bg-app-sunk px-2 py-1 text-xs text-app-text"
              />
            </div>
          </div>

          {loading ? (
            <p className="mt-6 text-sm text-app-dim">Loading...</p>
          ) : projects.length === 0 ? (
            <p className="mt-6 text-sm text-app-dim">No projects yet. Create or upload one above to get started.</p>
          ) : visible.length === 0 ? (
            <p className="mt-6 text-sm text-app-dim">No projects match &ldquo;{query.trim()}&rdquo;.</p>
          ) : (
            <>
              <FeaturedProjectCard {...rowProps(featured)} />

              {rest.length > 0 && (
                <div className="mt-8">
                  <div className="mb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
                    Other projects
                  </div>
                  <ul>
                    {rest.map((p) => (
                      <CompactProjectRow key={p.id} {...rowProps(p)} />
                    ))}
                  </ul>
                </div>
              )}
            </>
          )}
        </div>
      </main>
      {deletingProject && (
        <ConfirmModal
          title="Delete this project?"
          body={
            <>
              <strong className="text-app-text">{deletingProject.name}</strong> and every one of its revisions will be
              permanently deleted. This can&rsquo;t be undone.
            </>
          }
          confirmLabel="Delete permanently"
          confirmVariant="dangerSolid"
          busy={busyId === deletingProject.id}
          onConfirm={handleConfirmDelete}
          onCancel={() => setConfirmingDeleteId(null)}
        />
      )}
    </div>
  );
}

interface ProjectRowProps {
  project: ProjectSummary;
  busy: boolean;
  renaming: boolean;
  onOpen: () => void;
  onOpenSchematic: () => void;
  onOpenManufacturing: () => void;
  onStartRename: () => void;
  onCancelRename: () => void;
  onCommitRename: (name: string) => void;
  onToggleArchive: () => void;
  onDuplicate: () => void;
  onStartDelete: () => void;
}

function StatusTags({ project }: { project: ProjectSummary }) {
  return (
    <>
      {project.archived_at && <Tag tone="neutral">Archived</Tag>}
      {!project.write_access && (
        <Tag tone="warn" title="Unsupported KiCad version -- opens read-only">
          Read-only
        </Tag>
      )}
    </>
  );
}

function SecondaryActions({
  busy,
  renaming,
  onStartRename,
  onToggleArchive,
  onDuplicate,
  onStartDelete,
  isArchived,
}: Pick<ProjectRowProps, "busy" | "renaming" | "onStartRename" | "onToggleArchive" | "onDuplicate" | "onStartDelete"> & {
  isArchived: boolean;
}) {
  return (
    <div className="flex shrink-0 items-center gap-3 text-xs text-app-dim">
      <button type="button" disabled={busy || renaming} onClick={onStartRename} className="cursor-pointer hover:text-app-text">
        Rename
      </button>
      <button type="button" disabled={busy} onClick={onDuplicate} className="cursor-pointer hover:text-app-text">
        Duplicate
      </button>
      <button type="button" disabled={busy} onClick={onToggleArchive} className="cursor-pointer hover:text-app-text">
        {isArchived ? "Unarchive" : "Archive"}
      </button>
      <button type="button" disabled={busy} onClick={onStartDelete} className="cursor-pointer text-err hover:underline">
        Delete
      </button>
    </div>
  );
}

function FeaturedProjectCard({
  project,
  busy,
  renaming,
  onOpen,
  onOpenSchematic,
  onOpenManufacturing,
  onStartRename,
  onCancelRename,
  onCommitRename,
  onToggleArchive,
  onDuplicate,
  onStartDelete,
}: ProjectRowProps) {
  const [name, setName] = useState(project.name);
  const isArchived = Boolean(project.archived_at);

  return (
    <Blueprint className="mt-7 grid grid-cols-[1.35fr_1fr] gap-6 p-5">
      <div>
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
              className="min-w-0 flex-1 border border-app-line bg-app-sunk px-2 py-1 text-lg text-app-text"
            />
            <Button type="submit" size="md" disabled={busy}>
              Save
            </Button>
            <Button size="md" onClick={onCancelRename}>
              Cancel
            </Button>
          </form>
        ) : (
          <div className="flex items-baseline gap-2.5">
            <h2 className="text-[27px] leading-none">{project.name}</h2>
            <span className="font-mono text-[10.5px] text-app-dim">
              {project.kicad_version || "unknown version"} · rev {project.latest_revision}
            </span>
          </div>
        )}
        <div className="mt-1.5 flex items-center gap-1.5">
          <StatusTags project={project} />
        </div>
        <div className="mt-4 flex gap-1.5">
          {/* QA-9: no `variant="solid"` on either -- see the new-project
              form's own comment above on why neither path is the default. */}
          <Button size="md" onClick={onOpenSchematic} disabled={busy}>
            Open schematic
          </Button>
          <Button size="md" onClick={onOpen} disabled={busy}>
            Open PCB
          </Button>
          <Button size="md" onClick={onOpenManufacturing} disabled={busy}>
            Manufacturing
          </Button>
        </div>
        <div className="mt-3">
          <SecondaryActions
            busy={busy}
            renaming={renaming}
            onStartRename={onStartRename}
            onToggleArchive={onToggleArchive}
            onDuplicate={onDuplicate}
            onStartDelete={onStartDelete}
            isArchived={isArchived}
          />
        </div>
      </div>
      <div>
        <div className="mb-1.5 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
          Project info
        </div>
        <InfoRow label="Created" value={formatDate(project.created_at)} />
        <InfoRow label="Revision" value={String(project.latest_revision)} />
        <InfoRow label="KiCad version" value={project.kicad_version || "unknown"} />
        <InfoRow label="Access" value={project.write_access ? "read/write" : "read-only"} />
      </div>
    </Blueprint>
  );
}

function InfoRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex h-7 items-center justify-between border-b border-app-line-soft text-[12.5px]">
      <span className="text-app-dim">{label}</span>
      <span className="font-mono text-app-text">{value}</span>
    </div>
  );
}

function CompactProjectRow({
  project,
  busy,
  renaming,
  onOpen,
  onOpenSchematic,
  onStartRename,
  onCancelRename,
  onCommitRename,
  onToggleArchive,
  onDuplicate,
  onStartDelete,
}: ProjectRowProps) {
  const [name, setName] = useState(project.name);
  const isArchived = Boolean(project.archived_at);

  if (renaming) {
    return (
      <li className="border-b border-app-line-soft py-1.5">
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
            className="min-w-0 flex-1 border border-app-line bg-app-sunk px-2 py-1 text-sm text-app-text"
          />
          <Button type="submit" size="sm" disabled={busy}>
            Save
          </Button>
          <Button size="sm" onClick={onCancelRename}>
            Cancel
          </Button>
        </form>
      </li>
    );
  }

  return (
    <li className="flex items-center gap-3 border-b border-app-line-soft py-1.5">
      {/* QA-9: the name used to be a big flex-1 button that only opened the
          PCB, with "Schematic" a small link off to the side -- the single
          biggest click target in the whole row favored one path. Now the
          name is a plain label and PCB/Schematic are two equally-sized
          buttons, neither the default. */}
      <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-app-text">{project.name}</span>
      <div className="flex items-center gap-1.5">
        <StatusTags project={project} />
      </div>
      <span className="w-[210px] shrink-0 whitespace-nowrap text-right font-mono text-[10.5px] text-app-dim">
        rev {project.latest_revision} · {formatDate(project.created_at)}
      </span>
      <div className="flex shrink-0 items-center gap-1.5">
        <Button size="sm" disabled={busy} onClick={onOpen}>
          PCB
        </Button>
        <Button size="sm" disabled={busy} onClick={onOpenSchematic}>
          Schematic
        </Button>
      </div>
      <SecondaryActions
        busy={busy}
        renaming={renaming}
        onStartRename={onStartRename}
        onToggleArchive={onToggleArchive}
        onDuplicate={onDuplicate}
        onStartDelete={onStartDelete}
        isArchived={isArchived}
      />
    </li>
  );
}
