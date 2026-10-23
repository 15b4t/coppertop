import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { ViolationList } from "./ViolationList";
import type { Violation } from "../../shared/violations";

afterEach(() => cleanup());

function v(description: string, severity: string, at: number, type = "t"): Violation {
  return {
    description,
    severity,
    type,
    items: [{ description: `item ${at}`, uuid: `u${at}`, on_canvas: true, pos: { x: at, y: at } }],
  };
}

describe("ViolationList", () => {
  it("collapses repeats of one rule into a counted group and expands on click", () => {
    const items = [v("Library missing", "warning", 1), v("Library missing", "warning", 2), v("Library missing", "warning", 3)];
    render(<ViolationList items={items} onJump={vi.fn()} />);
    expect(screen.getByText("×3")).toBeTruthy();
    expect(screen.queryByText("item 1")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Library missing/ }));
    expect(screen.getByText("item 2")).toBeTruthy();
  });

  it("lists errors before warnings", () => {
    render(<ViolationList items={[v("Soft", "warning", 1, "a"), v("Hard", "error", 2, "b")]} onJump={vi.fn()} />);
    const titles = screen.getAllByRole("button", { name: /Soft|Hard/ }).map((b) => b.getAttribute("title"));
    expect(titles).toEqual(["Hard", "Soft"]);
  });

  it("jumps from a single violation's title", () => {
    const onJump = vi.fn();
    render(<ViolationList items={[v("Only one", "error", 7)]} onJump={onJump} />);
    fireEvent.click(screen.getByRole("button", { name: /Only one/ }));
    expect(onJump).toHaveBeenCalledWith({ x: 7, y: 7 });
  });
});
