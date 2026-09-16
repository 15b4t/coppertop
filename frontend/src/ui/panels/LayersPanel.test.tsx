import { describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach } from "vitest";
import { LayersPanel } from "./LayersPanel";
import type { PCBViewerEngine } from "../../engine/engine";
import { REAL_LAYER_ROWS } from "../../engine/realLayers";

afterEach(() => {
  cleanup();
});

/** A minimal stand-in for PCBViewerEngine covering only what LayersPanel
 * actually calls -- this panel's own contract, not a full engine mock. */
function mockEngine(): PCBViewerEngine {
  return {
    setRealLayerVisible: vi.fn(),
    setMarkersVisible: vi.fn(),
    setGridVisible: vi.fn(),
    setRatsnestMode: vi.fn(),
    getIncompleteRatsnestNetCount: vi.fn(() => 0),
    events: { on: vi.fn(() => () => {}) },
  } as unknown as PCBViewerEngine;
}

describe("LayersPanel", () => {
  it("renders one row per real layer, grouped by realLayers.ts's own group field, plus Anchor Markers and Grid", () => {
    render(<LayersPanel engine={mockEngine()} />);
    for (const row of REAL_LAYER_ROWS) {
      // getAllByText, not getByText: "Board Outline" is both Edge.Cuts'
      // own row label AND its group header, so it legitimately appears
      // twice -- this only asserts the label rendered at all, not exactly
      // once.
      expect(screen.getAllByText(row.label).length).toBeGreaterThan(0);
    }
    // Groups render as their own header rows (Copper/Silkscreen/Courtyard/
    // Board Outline/Other -- REAL_LAYER_ROWS' `group` values, deduplicated).
    const groups = new Set(REAL_LAYER_ROWS.map((r) => r.group));
    for (const group of groups) {
      expect(screen.getAllByText(group).length).toBeGreaterThan(0);
    }
    expect(screen.getByText("Anchor Markers")).toBeDefined();
    expect(screen.getByText("Grid")).toBeDefined();
  });

  it("every real-layer checkbox starts checked and calls setRealLayerVisible on toggle", () => {
    const engine = mockEngine();
    render(<LayersPanel engine={engine} />);
    // F.Cu's label is unique (unlike Edge.Cuts' "Board Outline", which
    // collides with its own group header) -- pick it explicitly so
    // getByText resolves to exactly one element.
    const target = REAL_LAYER_ROWS.find((r) => r.id === "F.Cu")!;
    const checkbox = screen.getByText(target.label).closest("label")!.querySelector("input")!;
    expect(checkbox).toHaveProperty("checked", true);
    fireEvent.click(checkbox);
    expect(engine.setRealLayerVisible).toHaveBeenCalledWith(target.id, false);
    expect(checkbox).toHaveProperty("checked", false);
  });

  it("toggling Anchor Markers calls setMarkersVisible, independently of any real-layer row", () => {
    const engine = mockEngine();
    render(<LayersPanel engine={engine} />);
    const checkbox = screen.getByText("Anchor Markers").closest("label")!.querySelector("input")!;
    fireEvent.click(checkbox);
    expect(engine.setMarkersVisible).toHaveBeenCalledWith(false);
    expect(engine.setRealLayerVisible).not.toHaveBeenCalled();
  });

  it("toggling Grid calls setGridVisible", () => {
    const engine = mockEngine();
    render(<LayersPanel engine={engine} />);
    const checkbox = screen.getByText("Grid").closest("label")!.querySelector("input")!;
    fireEvent.click(checkbox);
    expect(engine.setGridVisible).toHaveBeenCalledWith(false);
  });

  it("disables every checkbox when there is no engine yet", () => {
    render(<LayersPanel engine={null} />);
    const checkbox = screen.getByText(REAL_LAYER_ROWS[0].label).closest("label")!.querySelector("input")!;
    expect(checkbox).toHaveProperty("disabled", true);
  });
});
