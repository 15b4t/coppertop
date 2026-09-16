import { describe, expect, it } from "vitest";
import { checkEmptyLabel, checkUnannotatedReference, checkWireEndpointOffGrid } from "./liveChecks";
import type { SchLabel, SchSymbolInstance, SchWire } from "../../ui/api";

function makeSymbol(overrides: Partial<SchSymbolInstance> = {}): SchSymbolInstance {
  return { uuid: "s-1", lib_id: "Device:R", x: 0, y: 0, angle: 0, unit: 1, reference: "R1", value: "10k", ...overrides };
}

function makeLabel(overrides: Partial<SchLabel> = {}): SchLabel {
  return { uuid: "l-1", text: "VCC", x: 0, y: 0, angle: 0, ...overrides };
}

function makeWire(overrides: Partial<SchWire> = {}): SchWire {
  return { uuid: "w-1", x1: 0, y1: 0, x2: 1.27, y2: 0, point_count: 2, ...overrides };
}

describe("checkUnannotatedReference", () => {
  it("flags a reference ending in ?", () => {
    const v = checkUnannotatedReference([makeSymbol({ reference: "R?" })]);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(1);
  });

  it("does not flag a fully annotated reference", () => {
    expect(checkUnannotatedReference([makeSymbol({ reference: "R14" })])).toBeNull();
  });
});

describe("checkEmptyLabel", () => {
  it("flags a blank label", () => {
    const v = checkEmptyLabel([makeLabel({ text: "" }), makeLabel({ text: "   " })]);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(2);
  });

  it("does not flag a real label name", () => {
    expect(checkEmptyLabel([makeLabel({ text: "VCC" })])).toBeNull();
  });
});

describe("checkWireEndpointOffGrid", () => {
  it("flags a wire endpoint off the 1.27mm connection grid", () => {
    const v = checkWireEndpointOffGrid([makeWire({ x1: 0, y1: 0, x2: 1.3, y2: 0 })]);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(1);
  });

  it("does not flag endpoints exactly on-grid", () => {
    expect(checkWireEndpointOffGrid([makeWire({ x1: 0, y1: 0, x2: 2.54, y2: 1.27 })])).toBeNull();
  });

  it("flags both endpoints when both are off-grid", () => {
    const v = checkWireEndpointOffGrid([makeWire({ x1: 0.5, y1: 0, x2: 1.9, y2: 0 })]);
    expect(v).not.toBeNull();
    expect(v!.items).toHaveLength(2);
  });
});
