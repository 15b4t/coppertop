import { useEffect, useState } from "react";
import { isAuthed, listProjects, runDRC, runERC, runNetlist, saveProject, saveSchematic, UnauthorizedError, type UploadResponse } from "./ui/api";
import { AuthScreen } from "./ui/auth/AuthScreen";
import { CommandPalette, type Command } from "./ui/CommandPalette";
import type { PCBViewerEngine } from "./engine/engine";
import type { SchematicViewerEngine } from "./engine/schematic/engine";
import { ImportScreen } from "./ui/ImportScreen";
import { IconButton, ToastHost } from "./ui/kit";
import { ManufacturingScreen } from "./ui/ManufacturingScreen";
import { PCBEditor } from "./ui/PCBEditor";
import { ProjectDashboard } from "./ui/ProjectDashboard";
import { SchematicViewer } from "./ui/SchematicViewer";
import { SettingsScreen } from "./ui/SettingsScreen";
import { parseRoute, pathFor, type RouteDescriptor } from "./ui/routes";
import { useTheme } from "./ui/theme";
import { showError, showToast } from "./ui/toast";

type EditorOrigin = "editor" | "schematic";

type View =
  | { name: "auth" }
  | { name: "dashboard" }
  | { name: "editor"; project: UploadResponse }
  | { name: "schematic"; project: UploadResponse }
  | { name: "manufacturing"; project: UploadResponse; from: EditorOrigin | "dashboard" }
  | { name: "settings"; project?: UploadResponse; from: EditorOrigin | "dashboard" }
  // QA-7: reachable from inside an already-open project too, not just the
  // dashboard -- `back` carries where to return to on exit/cancel (the
  // dashboard's own "Import existing design" button omits it, since there
  // is no project yet to go back to).
  | { name: "import"; back?: { from: EditorOrigin; project: UploadResponse } };

/**
 * Top-level view state machine: auth gate -> project dashboard -> placement
 * editor. Phase 1's App.tsx just rendered PCBEditor directly (which owned
 * its own single-file upload flow); now that real accounts and project
 * CRUD exist (docs/history/plan/phase_02.md), there's a real landing page and a real login gate in front
 * of it. No router dependency is added here -- three views, switched by
 * plain state, is simpler than pulling in a routing library for this.
 *
 * Manufacturing is real navigation to a real screen: pre-flight readiness
 * checks and Gerber/drill/pick-and-place/BOM/fab-drawing export, wired to
 * the actual batch-tooling endpoints (corrected 2026-09-10 -- this
 * comment previously grouped it with Settings/Import as "planned-feature
 * previews... mostly inert content," which was true when first written
 * but went stale once manufacturing export shipped). Settings and part of
 * Import are still real navigation to mostly-stub screens (each control
 * honestly toasts "not implemented" rather than faking a response) -- see
 * each screen's own doc comment for exactly what is and isn't real there.
 */
/** The URL-facing identity of a view (see ./ui/routes.ts). */
function routeOf(view: View): RouteDescriptor {
  switch (view.name) {
    case "editor":
    case "schematic":
    case "manufacturing":
      return { name: view.name, projectId: view.project.id };
    default:
      return { name: view.name };
  }
}

function App() {
  const [view, setView] = useState<View>(() => (isAuthed() ? { name: "dashboard" } : { name: "auth" }));

  // Browser URL <-> view. The URL is only ever derived from `view` (pushState
  // when it changes); popstate and the first load go the other way, resolving
  // a project id from the deep link back into the project object a view
  // needs. A restore never pushes its own entry because the location already
  // equals the restored view's path by the time the push effect compares them.
  useEffect(() => {
    const restore = async (pathname: string) => {
      const route = parseRoute(pathname);
      if (!isAuthed()) {
        setView({ name: "auth" });
        return;
      }
      if ("projectId" in route) {
        try {
          const p = (await listProjects(true)).find((x) => x.id === route.projectId);
          if (p) {
            const project: UploadResponse = { id: p.id, kicad_version: p.kicad_version, generator: p.generator, write_access: p.write_access, name: p.name };
            setView(
              route.name === "manufacturing"
                ? { name: "manufacturing", project, from: "dashboard" }
                : route.name === "schematic"
                  ? { name: "schematic", project }
                  : { name: "editor", project },
            );
            return;
          }
          showError("That project doesn't exist or you don't have access to it.");
        } catch (err) {
          if (!(err instanceof UnauthorizedError)) showError(err instanceof Error ? err.message : String(err));
        }
        window.history.replaceState(null, "", "/");
        setView({ name: "dashboard" });
        return;
      }
      setView(route.name === "auth" ? { name: "dashboard" } : route.name === "settings" ? { name: "settings", from: "dashboard" } : route.name === "import" ? { name: "import" } : { name: "dashboard" });
    };
    const onPop = () => void restore(window.location.pathname);
    window.addEventListener("popstate", onPop);
    // Deep link on first load.
    if (parseRoute(window.location.pathname).name !== "dashboard") void restore(window.location.pathname);
    return () => window.removeEventListener("popstate", onPop);
  }, []);

  useEffect(() => {
    const target = pathFor(routeOf(view));
    if (window.location.pathname !== target) window.history.pushState(null, "", target);
  }, [view]);
  // Applying the theme lives here regardless of view (it's a document-level
  // [data-theme] attribute -- see src/ui/theme.ts), but the visible toggle
  // control is placed inline in each screen's own header/toolbar as that
  // screen gets restyled as each screen is redesigned, not as a
  // floating overlay that risks covering a screen's own controls. Auth has
  // no header yet, so it keeps a corner-anchored toggle; PCBEditor/
  // SchematicViewer don't have one until their own overhaul steps land.
  const [theme, setTheme] = useTheme();
  const toggleTheme = () => setTheme(theme === "light" ? "dark" : "light");

  const [paletteOpen, setPaletteOpen] = useState(false);

  // Only for the Command Palette's Undo/Redo -- Save/DRC/ERC/netlist below
  // call the existing stateless api.ts functions directly (they only need
  // a project id), so lifting the engine wasn't needed for those. Set via
  // PCBEditor/SchematicViewer's onEngineReady, mirroring how Toolbar.tsx
  // already receives the same engine as a plain prop.
  const [pcbEngine, setPcbEngine] = useState<PCBViewerEngine | null>(null);
  const [schEngine, setSchEngine] = useState<SchematicViewerEngine | null>(null);

  const handleApiError = (err: unknown) => {
    if (err instanceof UnauthorizedError) {
      setView({ name: "auth" });
      return;
    }
    showError(err instanceof Error ? err.message : String(err));
  };

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((v) => !v);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  // Assembled fresh per render from whatever the current view actually
  // supports (CommandPalette's own doc comment) -- always includes theme
  // toggle and, once authenticated, "Go to Projects"; editor/schematic
  // views add their own cross-navigation.
  const commands: Command[] = [
    {
      id: "toggle-theme",
      label: `Switch to ${theme === "light" ? "dark" : "light"} chrome`,
      group: "View",
      implemented: true,
      run: toggleTheme,
    },
  ];
  if (view.name !== "auth" && view.name !== "dashboard") {
    commands.push({
      id: "go-dashboard",
      label: "Go to Projects",
      group: "Navigate",
      implemented: true,
      run: () => setView({ name: "dashboard" }),
    });
  }
  if (view.name === "editor" || view.name === "schematic") {
    const project = view.project;
    if (view.name === "editor") {
      commands.push(
        {
          id: "go-schematic",
          label: "Open schematic",
          group: "Navigate",
          implemented: true,
          run: () => setView({ name: "schematic", project }),
        },
        {
          id: "save",
          label: "Save",
          group: "Editor",
          implemented: true,
          run: () =>
            void (async () => {
              try {
                const result = await saveProject(project.id);
                showToast(`Saved as revision ${result.revision}`);
              } catch (err) {
                handleApiError(err);
              }
            })(),
        },
        { id: "undo", label: "Undo", group: "Editor", implemented: true, run: () => pcbEngine?.undo() },
        { id: "redo", label: "Redo", group: "Editor", implemented: true, run: () => pcbEngine?.redo() },
        {
          id: "run-drc",
          label: "Run DRC",
          group: "Editor",
          implemented: true,
          run: () =>
            void (async () => {
              try {
                const result = await runDRC(project.id);
                showToast(`DRC: ${result.violations.length} violation(s), ${result.unconnected_items.length} unconnected`);
              } catch (err) {
                handleApiError(err);
              }
            })(),
        },
      );
    } else {
      commands.push(
        {
          id: "go-pcb",
          label: "Open PCB",
          group: "Navigate",
          implemented: true,
          run: () => setView({ name: "editor", project }),
        },
        {
          id: "save",
          label: "Save",
          group: "Editor",
          implemented: true,
          run: () =>
            void (async () => {
              try {
                await saveSchematic(project.id);
                showToast("Schematic saved");
              } catch (err) {
                handleApiError(err);
              }
            })(),
        },
        { id: "undo", label: "Undo", group: "Editor", implemented: true, run: () => schEngine?.undo() },
        { id: "redo", label: "Redo", group: "Editor", implemented: true, run: () => schEngine?.redo() },
        {
          id: "run-erc",
          label: "Run ERC",
          group: "Editor",
          implemented: true,
          run: () =>
            void (async () => {
              try {
                const result = await runERC(project.id);
                const total = result.sheets.reduce((n, s) => n + s.violations.length, 0);
                showToast(`ERC: ${total} violation(s)`);
              } catch (err) {
                handleApiError(err);
              }
            })(),
        },
        {
          id: "generate-netlist",
          label: "Generate netlist",
          group: "Editor",
          implemented: true,
          run: () =>
            void (async () => {
              try {
                const result = await runNetlist(project.id);
                showToast(`Netlist: ${result.components.length} component(s), ${result.nets.length} net(s)`);
              } catch (err) {
                handleApiError(err);
              }
            })(),
        },
      );
    }
  }

  const palette = <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} commands={commands} />;

  if (view.name === "auth") {
    return (
      <>
        <IconButton
          className="fixed top-2 right-2 z-50"
          title={theme === "light" ? "Switch to dark chrome" : "Switch to light chrome"}
          onClick={toggleTheme}
        >
          {theme === "light" ? "☾" : "☀"}
        </IconButton>
        <AuthScreen onAuthenticated={() => setView({ name: "dashboard" })} />
        {palette}
        <ToastHost />
      </>
    );
  }

  if (view.name === "editor") {
    return (
      <>
        <PCBEditor
          project={view.project}
          onExit={() => setView({ name: "dashboard" })}
          onOpenSchematic={() => setView({ name: "schematic", project: view.project })}
          onOpenManufacturing={() => setView({ name: "manufacturing", project: view.project, from: "editor" })}
          onOpenSettings={() => setView({ name: "settings", project: view.project, from: "editor" })}
          onOpenImport={() => setView({ name: "import", back: { from: "editor", project: view.project } })}
          onOpenPalette={() => setPaletteOpen(true)}
          onEngineReady={setPcbEngine}
        />
        {palette}
        <ToastHost />
      </>
    );
  }

  if (view.name === "schematic") {
    return (
      <>
        <SchematicViewer
          project={view.project}
          onExit={() => setView({ name: "dashboard" })}
          onOpenPCB={() => setView({ name: "editor", project: view.project })}
          onOpenManufacturing={() => setView({ name: "manufacturing", project: view.project, from: "schematic" })}
          onOpenSettings={() => setView({ name: "settings", project: view.project, from: "schematic" })}
          onOpenImport={() => setView({ name: "import", back: { from: "schematic", project: view.project } })}
          onOpenPalette={() => setPaletteOpen(true)}
          onUnauthorized={() => setView({ name: "auth" })}
          onEngineReady={setSchEngine}
        />
        {palette}
        <ToastHost />
      </>
    );
  }

  if (view.name === "manufacturing") {
    const back = () =>
      setView(
        view.from === "dashboard"
          ? { name: "dashboard" }
          : view.from === "schematic"
            ? { name: "schematic", project: view.project }
            : { name: "editor", project: view.project },
      );
    return (
      <>
        <ManufacturingScreen
          project={view.project}
          onExit={back}
          onOpenPcb={() => setView({ name: "editor", project: view.project })}
          onOpenSchematic={() => setView({ name: "schematic", project: view.project })}
          theme={theme}
          onToggleTheme={toggleTheme}
        />
        {palette}
        <ToastHost />
      </>
    );
  }

  if (view.name === "settings") {
    const back = () =>
      setView(
        !view.project || view.from === "dashboard"
          ? { name: "dashboard" }
          : view.from === "schematic"
            ? { name: "schematic", project: view.project }
            : { name: "editor", project: view.project },
      );
    return (
      <>
        <SettingsScreen onExit={back} theme={theme} onSetTheme={setTheme} from={view.from} />
        {palette}
        <ToastHost />
      </>
    );
  }

  if (view.name === "import") {
    const back = view.back;
    return (
      <>
        <ImportScreen
          onExit={() =>
            setView(
              !back
                ? { name: "dashboard" }
                : back.from === "schematic"
                  ? { name: "schematic", project: back.project }
                  : { name: "editor", project: back.project },
            )
          }
          onImported={(project) => setView({ name: "editor", project })}
          onUnauthorized={() => setView({ name: "auth" })}
        />
        {palette}
        <ToastHost />
      </>
    );
  }

  return (
    <>
      <ProjectDashboard
        theme={theme}
        onToggleTheme={toggleTheme}
        onOpenProject={(project) => setView({ name: "editor", project })}
        onOpenSchematic={(project) => setView({ name: "schematic", project })}
        onOpenManufacturing={(project) => setView({ name: "manufacturing", project, from: "dashboard" })}
        onOpenImport={() => setView({ name: "import" })}
        onOpenSettings={() => setView({ name: "settings", from: "dashboard" })}
        onUnauthorized={() => setView({ name: "auth" })}
      />
      {palette}
      <ToastHost />
    </>
  );
}

export default App;
