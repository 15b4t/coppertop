import { useState } from "react";
import { isAuthed, type UploadResponse } from "./ui/api";
import { AuthScreen } from "./ui/auth/AuthScreen";
import { IconButton } from "./ui/kit";
import { PCBEditor } from "./ui/PCBEditor";
import { ProjectDashboard } from "./ui/ProjectDashboard";
import { SchematicViewer } from "./ui/SchematicViewer";
import { useTheme } from "./ui/theme";

type View =
  | { name: "auth" }
  | { name: "dashboard" }
  | { name: "editor"; project: UploadResponse }
  | { name: "schematic"; project: UploadResponse };

/**
 * Top-level view state machine: auth gate -> project dashboard -> placement
 * editor. Phase 1's App.tsx just rendered PCBEditor directly (which owned
 * its own single-file upload flow); now that real accounts and project
 * CRUD exist (docs/architecture/phase_02.md Δ5, docs/plan/phase_02.md
 * §5.5/§4.1), there's a real landing page and a real login gate in front
 * of it. No router dependency is added here -- three views, switched by
 * plain state, is simpler than pulling in a routing library for this.
 */
function App() {
  const [view, setView] = useState<View>(() => (isAuthed() ? { name: "dashboard" } : { name: "auth" }));
  // Applying the theme lives here regardless of view (it's a document-level
  // [data-theme] attribute -- see src/ui/theme.ts), but the visible toggle
  // control is placed inline in each screen's own header/toolbar as that
  // screen gets restyled (tmp/design/ui_overhaul_plan.md), not as a
  // floating overlay that risks covering a screen's own controls. Auth has
  // no header yet, so it keeps a corner-anchored toggle; PCBEditor/
  // SchematicViewer don't have one until their own overhaul steps land.
  const [theme, setTheme] = useTheme();
  const toggleTheme = () => setTheme(theme === "light" ? "dark" : "light");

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
      </>
    );
  }

  if (view.name === "editor") {
    return (
      <PCBEditor
        project={view.project}
        onExit={() => setView({ name: "dashboard" })}
        onOpenSchematic={() => setView({ name: "schematic", project: view.project })}
      />
    );
  }

  if (view.name === "schematic") {
    return (
      <SchematicViewer
        project={view.project}
        onExit={() => setView({ name: "dashboard" })}
        onOpenPCB={() => setView({ name: "editor", project: view.project })}
        onUnauthorized={() => setView({ name: "auth" })}
      />
    );
  }

  return (
    <ProjectDashboard
      theme={theme}
      onToggleTheme={toggleTheme}
      onOpenProject={(project) => setView({ name: "editor", project })}
      onOpenSchematic={(project) => setView({ name: "schematic", project })}
      onUnauthorized={() => setView({ name: "auth" })}
    />
  );
}

export default App;
