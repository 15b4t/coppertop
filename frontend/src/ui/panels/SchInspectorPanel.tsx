import { useEffect, useState } from "react";
import type { SchematicViewerEngine } from "../../engine/schematic/engine";
import { Button } from "../kit";

export interface SchInspectorPanelProps {
  engine: SchematicViewerEngine | null;
}

type Selected = NonNullable<ReturnType<SchematicViewerEngine["getSelectedInfo"]>>;

const SELECTION_LABELS: Record<Selected["kind"], string> = {
  symbol: "Symbol",
  label: "Label",
  wire: "Wire",
  junction: "Junction",
  no_connect: "No-connect",
};

/**
 * The selected schematic object's own properties -- mirrors
 * ../panels/InspectorPanel.tsx's exact pattern (uncontrolled inputs keyed
 * by uuid, onBlur commits via EDIT_OBJECT, a common Delete button) for the
 * schematic side's own object kinds (symbol/wire/junction/label/
 * no_connect). Lives directly in the right sidebar's "Properties" tab
 * (SchematicRightSidebar.tsx) -- no PanelSection wrapper, since the tab
 * itself is the section label.
 */
export function SchInspectorPanel({ engine }: SchInspectorPanelProps) {
  const [selected, setSelected] = useState<Selected | null>(null);
  const [writeAccess, setWriteAccess] = useState(false);

  useEffect(() => {
    if (!engine) return undefined;
    const refresh = () => setSelected(engine.getSelectedInfo());
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refresh();
    refreshAccess();
    const unsubs = [
      engine.events.on("selectionChanged", refresh),
      engine.events.on("docVersionChanged", refresh),
      engine.events.on("leaseChanged", setWriteAccess),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  if (!selected) {
    return (
      <div className="p-3 text-[12.5px] leading-relaxed text-app-dim">
        Nothing selected. Click an object on the canvas to inspect it.
      </div>
    );
  }

  return (
    <div>
      <div className="border-b border-app-line px-2.5 py-2.5">
        <span className="font-heading text-[10.5px] font-semibold tracking-[.12em] text-app-accent uppercase">
          {SELECTION_LABELS[selected.kind]}
        </span>
        <div className="mt-0.5 truncate font-mono text-[10px] text-app-faint" title={selected.uuid}>
          {selected.uuid}
        </div>
      </div>
      <div className="p-2.5">
        <div className="flex flex-col gap-1">
          {selected.kind === "symbol" && (
            <SymbolFields
              key={selected.uuid}
              reference={selected.symbol.reference}
              value={selected.symbol.value}
              footprint={selected.symbol.footprint ?? ""}
              libId={selected.symbol.lib_id}
              writeAccess={writeAccess}
              onCommitReference={(reference) => engine?.editSelectedObject({ reference })}
              onCommitValue={(value) => engine?.editSelectedObject({ value })}
              onCommitFootprint={(footprint) => engine?.editSelectedObject({ footprint })}
            />
          )}
          {selected.kind === "label" && (
            <LabelFields
              key={selected.uuid}
              text={selected.text}
              writeAccess={writeAccess}
              onCommitText={(text) => engine?.editSelectedObject({ text })}
            />
          )}
        </div>
        <Button variant="danger" size="sm" disabled={!writeAccess} onClick={() => engine?.deleteSelected()} className="mt-3">
          Delete (Del)
        </Button>
      </div>
    </div>
  );
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex h-6 items-center justify-between gap-2 border-b border-app-line-soft text-[11.5px]">
      <span className="text-app-dim">{label}</span>
      <span className="truncate font-mono text-app-text" title={value}>
        {value}
      </span>
    </div>
  );
}

interface SymbolFieldsProps {
  reference: string;
  value: string;
  footprint: string;
  libId: string;
  writeAccess: boolean;
  onCommitReference: (reference: string) => void;
  onCommitValue: (value: string) => void;
  onCommitFootprint: (footprint: string) => void;
}

// Uncontrolled (defaultValue, remounted via key={uuid} on the parent) --
// same discipline InspectorPanel.tsx's own NumberFieldRow documents: an
// external docVersionChanged re-render must never clobber the user's
// in-progress typing between remounts.
function SymbolFields({
  reference,
  value,
  footprint,
  libId,
  writeAccess,
  onCommitReference,
  onCommitValue,
  onCommitFootprint,
}: SymbolFieldsProps) {
  return (
    <>
      <Row label="Symbol" value={libId} />
      <label className="flex h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
        Reference
        <input
          type="text"
          defaultValue={reference}
          disabled={!writeAccess}
          onBlur={(e) => {
            if (e.target.value && e.target.value !== reference) onCommitReference(e.target.value);
          }}
          className="w-28 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
        />
      </label>
      <label className="flex h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
        Value
        <input
          type="text"
          defaultValue={value}
          disabled={!writeAccess}
          onBlur={(e) => {
            if (e.target.value !== value) onCommitValue(e.target.value);
          }}
          className="w-28 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
        />
      </label>
      <label className="flex h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
        Footprint
        <input
          type="text"
          defaultValue={footprint}
          disabled={!writeAccess}
          placeholder="e.g. Resistor_SMD:R_0805_2012Metric"
          onBlur={(e) => {
            if (e.target.value !== footprint) onCommitFootprint(e.target.value);
          }}
          className="w-40 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
        />
      </label>
      <p className="mt-2 text-[11px] text-app-faint">
        R (rotate), X/Y (mirror), drag to move. Set Footprint here to a hosted-library ID (search it in the PCB
        editor&rsquo;s own Footprint panel first) so Update PCB from Schematic can place it.
      </p>
    </>
  );
}

interface LabelFieldsProps {
  text: string;
  writeAccess: boolean;
  onCommitText: (text: string) => void;
}

function LabelFields({ text, writeAccess, onCommitText }: LabelFieldsProps) {
  return (
    <label className="flex h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
      Text
      <input
        type="text"
        defaultValue={text}
        disabled={!writeAccess}
        onBlur={(e) => {
          if (e.target.value && e.target.value !== text) onCommitText(e.target.value);
        }}
        className="w-28 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
      />
    </label>
  );
}
