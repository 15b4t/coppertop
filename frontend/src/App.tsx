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
  const [theme, setTheme] = useTheme();

  // Lives here (not inside the project-mode bar built in a later overhaul
  // step) so both themes are checkable on every screen, including auth,
  // starting from this foundation commit.
  const themeToggle = (
    <IconButton
      className="fixed top-2 right-2 z-50"
      title={theme === "light" ? "Switch to dark chrome" : "Switch to light chrome"}
      onClick={() => setTheme(theme === "light" ? "dark" : "light")}
    >
      {theme === "light" ? "☾" : "☀"}
    </IconButton>
  );

  if (view.name === "auth") {
    return (
      <>
        {themeToggle}
        <AuthScreen onAuthenticated={() => setView({ name: "dashboard" })} />
      </>
    );
  }

  if (view.name === "editor") {
    return (
      <>
        {themeToggle}
        <PCBEditor
          project={view.project}
          onExit={() => setView({ name: "dashboard" })}
          onOpenSchematic={() => setView({ name: "schematic", project: view.project })}
        />
      </>
    );
  }

  if (view.name === "schematic") {
    return (
      <>
        {themeToggle}
        <SchematicViewer
          project={view.project}
          onExit={() => setView({ name: "dashboard" })}
          onOpenPCB={() => setView({ name: "editor", project: view.project })}
          onUnauthorized={() => setView({ name: "auth" })}
        />
      </>
    );
  }

  return (
    <>
      {themeToggle}
      <ProjectDashboard
        onOpenProject={(project) => setView({ name: "editor", project })}
        onOpenSchematic={(project) => setView({ name: "schematic", project })}
        onUnauthorized={() => setView({ name: "auth" })}
      />
    </>
  );
}

export default App;
