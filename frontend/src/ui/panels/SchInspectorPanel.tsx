import { useEffect, useState } from "react";
import type { SchematicViewerEngine } from "../../engine/schematic/engine";
import { PanelSection } from "./PanelSection";

export interface SchInspectorPanelProps {
  engine: SchematicViewerEngine | null;
}

type Selected = NonNullable<ReturnType<SchematicViewerEngine["getSelectedInfo"]>>;

/**
 * The selected schematic object's own properties -- mirrors
 * ../panels/InspectorPanel.tsx's exact pattern (uncontrolled inputs keyed
 * by uuid, onBlur commits via EDIT_OBJECT, a common Delete button) for the
 * schematic side's own object kinds (symbol/wire/junction/label/
 * no_connect).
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
      <PanelSection title="Selection">
        <p className="text-xs text-neutral-500">Click an object to inspect it.</p>
      </PanelSection>
    );
  }

  return (
    <PanelSection title="Selection">
      <div className="flex flex-col gap-2">
        {selected.kind === "symbol" && (
          <SymbolFields
            key={selected.uuid}
            uuid={selected.uuid}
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
            uuid={selected.uuid}
            text={selected.text}
            writeAccess={writeAccess}
            onCommitText={(text) => engine?.editSelectedObject({ text })}
          />
        )}
        {(selected.kind === "wire" || selected.kind === "junction" || selected.kind === "no_connect") && (
          <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
            <dt className="text-neutral-500">Type</dt>
            <dd className="text-neutral-200">
              {selected.kind === "wire" ? "Wire" : selected.kind === "junction" ? "Junction" : "No-connect"}
            </dd>
            <dt className="text-neutral-500">UUID</dt>
            <dd className="truncate text-neutral-500" title={selected.uuid}>
              {selected.uuid}
            </dd>
          </dl>
        )}
        <button
          type="button"
          disabled={!writeAccess}
          onClick={() => engine?.deleteSelected()}
          className="mt-1 self-start rounded bg-red-900/50 px-2 py-1 text-xs text-red-200 hover:bg-red-900/80 disabled:pointer-events-none disabled:opacity-30"
        >
          Delete (Del)
        </button>
      </div>
    </PanelSection>
  );
}

interface SymbolFieldsProps {
  uuid: string;
  reference: string;
  value: string;
  footprint: string;
  libId: string;
  writeAccess: boolean;
  onCommitReference: (reference: string) => void;
  onCommitValue: (value: string) => void;
  onCommitFootprint: (footprint: string) => void;
}

// Uncontrolled (defaultValue, remounted via key={uuid}) -- same discipline
// InspectorPanel.tsx's own SegmentFields documents: an external
// docVersionChanged re-render must never clobber the user's in-progress
// typing between remounts.
function SymbolFields({
  uuid,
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
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-neutral-500">Symbol</dt>
        <dd className="text-neutral-200">{libId}</dd>
        <dt className="text-neutral-500">UUID</dt>
        <dd className="truncate text-neutral-500" title={uuid}>
          {uuid}
        </dd>
      </dl>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Reference
        <input
          type="text"
          defaultValue={reference}
          disabled={!writeAccess}
          onBlur={(e) => {
            if (e.target.value && e.target.value !== reference) onCommitReference(e.target.value);
          }}
          className="w-28 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Value
        <input
          type="text"
          defaultValue={value}
          disabled={!writeAccess}
          onBlur={(e) => {
            if (e.target.value !== value) onCommitValue(e.target.value);
          }}
          className="w-28 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Footprint
        <input
          type="text"
          defaultValue={footprint}
          disabled={!writeAccess}
          placeholder="e.g. Resistor_SMD:R_0805_2012Metric"
          onBlur={(e) => {
            if (e.target.value !== footprint) onCommitFootprint(e.target.value);
          }}
          className="w-40 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
      <p className="text-[11px] text-neutral-500">
        R (rotate), X/Y (mirror), drag to move. Set Footprint here to a hosted-library ID (search it in the PCB
        editor&rsquo;s own Footprint panel first) so Update PCB from Schematic can place it.
      </p>
    </>
  );
}

interface LabelFieldsProps {
  uuid: string;
  text: string;
  writeAccess: boolean;
  onCommitText: (text: string) => void;
}

function LabelFields({ uuid, text, writeAccess, onCommitText }: LabelFieldsProps) {
  return (
    <>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-neutral-500">Type</dt>
        <dd className="text-neutral-200">Label</dd>
        <dt className="text-neutral-500">UUID</dt>
        <dd className="truncate text-neutral-500" title={uuid}>
          {uuid}
        </dd>
      </dl>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Text
        <input
          type="text"
          defaultValue={text}
          disabled={!writeAccess}
          onBlur={(e) => {
            if (e.target.value && e.target.value !== text) onCommitText(e.target.value);
          }}
          className="w-28 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
    </>
  );
}
