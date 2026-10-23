/** Maps between the app's view state and the browser URL, so refresh, the
 * back button and bookmarks land where the user was. Pure functions only --
 * App.tsx owns reading/writing the History API. */

export type RouteDescriptor =
  | { name: "auth" }
  | { name: "dashboard" }
  | { name: "import" }
  | { name: "settings" }
  | { name: "editor" | "schematic" | "manufacturing"; projectId: string };

const PROJECT_SEGMENT: Record<"editor" | "schematic" | "manufacturing", string> = {
  editor: "pcb",
  schematic: "schematic",
  manufacturing: "manufacturing",
};

export function pathFor(route: RouteDescriptor): string {
  switch (route.name) {
    case "auth":
      return "/login";
    case "dashboard":
      return "/";
    case "import":
      return "/import";
    case "settings":
      return "/settings";
    default:
      return `/projects/${encodeURIComponent(route.projectId)}/${PROJECT_SEGMENT[route.name]}`;
  }
}

/** Anything unrecognized falls back to the dashboard rather than a dead page. */
export function parseRoute(pathname: string): RouteDescriptor {
  const path = pathname.replace(/\/+$/, "") || "/";
  if (path === "/login") return { name: "auth" };
  if (path === "/import") return { name: "import" };
  if (path === "/settings") return { name: "settings" };
  const m = /^\/projects\/([^/]+)\/(pcb|schematic|manufacturing)$/.exec(path);
  if (m) {
    const name = m[2] === "pcb" ? "editor" : (m[2] as "schematic" | "manufacturing");
    return { name, projectId: decodeURIComponent(m[1]) };
  }
  return { name: "dashboard" };
}
