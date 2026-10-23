import { describe, expect, it } from "vitest";
import { parseRoute, pathFor, type RouteDescriptor } from "./routes";

describe("routes", () => {
  const cases: RouteDescriptor[] = [
    { name: "dashboard" },
    { name: "auth" },
    { name: "import" },
    { name: "settings" },
    { name: "editor", projectId: "abc-123" },
    { name: "schematic", projectId: "abc-123" },
    { name: "manufacturing", projectId: "abc-123" },
  ];

  it.each(cases)("round-trips %j", (route) => {
    expect(parseRoute(pathFor(route))).toEqual(route);
  });

  it("uses readable paths", () => {
    expect(pathFor({ name: "editor", projectId: "p1" })).toBe("/projects/p1/pcb");
  });

  it("falls back to the dashboard for unknown paths and tolerates a trailing slash", () => {
    expect(parseRoute("/nope/at/all")).toEqual({ name: "dashboard" });
    expect(parseRoute("/projects/p1/pcb/")).toEqual({ name: "editor", projectId: "p1" });
  });
});
