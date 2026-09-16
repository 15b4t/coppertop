import { describe, expect, it } from "vitest";
import { checkEmptyLabel, checkUnannotatedReference } from "./liveChecks";
import type { SchLabel, SchSymbolInstance } from "../../ui/api";

function makeSymbol(overrides: Partial<SchSymbolInstance> = {}): SchSymbolInstance {
  return { uuid: "s-1", lib_id: "Device:R", x: 0, y: 0, angle: 0, unit: 1, reference: "R1", value: "10k", ...overrides };
}

function makeLabel(overrides: Partial<SchLabel> = {}): SchLabel {
  return { uuid: "l-1", text: "VCC", x: 0, y: 0, angle: 0, ...overrides };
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
