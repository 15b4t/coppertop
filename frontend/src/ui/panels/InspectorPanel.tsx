import { useEffect, useRef, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import type { FootprintMeta } from "../../shared/protocol";
import { PanelSection } from "./PanelSection";

export interface InspectorPanelProps {
  engine: PCBViewerEngine | null;
}

type Selected = NonNullable<ReturnType<PCBViewerEngine["getSelectedObject"]>>;

/**
 * The selected object's own properties. Originally footprint-only
 * (ref/value/layer/position/rotation/side, all already sent in
 * BOARD_LOAD_META); extended here for Phase 2's object lifecycle protocol
 * (architecture Δ1) to also show a session-created segment's width or
 * via's size/drill, with inline editing (EDIT_OBJECT) and a delete button
 * (DELETE_OBJECT) common to every kind. See engine.ts's SessionSegment doc
 * comment for why only objects created THIS session can appear here at
 * all -- a segment/via that was already in the uploaded file has no UUID
 * available to this client.
 */
export function InspectorPanel({ engine }: InspectorPanelProps) {
  const [selected, setSelected] = useState<Selected | null>(null);
  const [writeAccess, setWriteAccess] = useState(false);
  // A ref, not state: docVersionChanged's handler must always read the
  // CURRENTLY selected object, not whatever was selected when the effect
  // below last ran (it only re-runs on `engine` changing).
  const selectedUuidRef = useRef<string | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const refresh = () => setSelected(engine.getSelectedObject());
    const refreshAccess = () => setWriteAccess(engine.hasWriteAccess);
    refresh();
    refreshAccess();
    const unsubs = [
      engine.events.on("selectionChanged", (uuids) => {
        selectedUuidRef.current = uuids[0] ?? null;
        refresh();
      }),
      // A move/rotate/flip/edit/undo/redo can change the selected object's
      // own fields (or delete it) without a new selectionChanged event --
      // re-read on every doc_version change too, so this stays live.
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
        {selected.kind === "footprint" && <FootprintFields fp={selected.footprint} />}
        {selected.kind === "segment" && (
          <SegmentFields
            key={selected.uuid}
            uuid={selected.uuid}
            width={selected.segment.width}
            layer={selected.segment.layer}
            writeAccess={writeAccess}
            onCommitWidth={(width) => engine?.editSelectedObject({ width })}
          />
        )}
        {selected.kind === "via" && (
          <ViaFields
            key={selected.uuid}
            uuid={selected.uuid}
            size={selected.via.diameter}
            drill={selected.via.drill}
            writeAccess={writeAccess}
            onCommitSize={(size) => engine?.editSelectedObject({ size })}
            onCommitDrill={(drill) => engine?.editSelectedObject({ drill })}
          />
        )}
        {selected.kind === "graphic" && (
          <GraphicFields
            key={selected.uuid}
            uuid={selected.uuid}
            width={selected.graphic.width}
            writeAccess={writeAccess}
            onCommitWidth={(width) => engine?.editSelectedObject({ width })}
          />
        )}
        {selected.kind === "text" && (
          <TextFields
            key={selected.uuid}
            uuid={selected.uuid}
            text={selected.text.text}
            layer={selected.text.layer}
            height={selected.text.height}
            thickness={selected.text.thickness}
            writeAccess={writeAccess}
            onCommitText={(text) => engine?.editSelectedObject({ text })}
            onCommitHeight={(height) => engine?.editSelectedObject({ height })}
            onCommitThickness={(thickness) => engine?.editSelectedObject({ thickness })}
          />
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

function FootprintFields({ fp }: { fp: FootprintMeta }) {
  return (
    <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
      <dt className="text-neutral-500">Ref</dt>
      <dd className="text-neutral-200">{fp.ref}</dd>
      <dt className="text-neutral-500">Value</dt>
      <dd className="text-neutral-200">{fp.value || "—"}</dd>
      <dt className="text-neutral-500">Layer</dt>
      <dd className="text-neutral-200">{fp.layer}</dd>
      <dt className="text-neutral-500">Side</dt>
      <dd className="text-neutral-200">{fp.flipped ? "Back" : "Front"}</dd>
      <dt className="text-neutral-500">Position</dt>
      <dd className="text-neutral-200">
        {fp.pos[0].toFixed(3)}, {fp.pos[1].toFixed(3)} mm
      </dd>
      <dt className="text-neutral-500">Rotation</dt>
      <dd className="text-neutral-200">{fp.pos[2].toFixed(1)}°</dd>
      <dt className="text-neutral-500">UUID</dt>
      <dd className="truncate text-neutral-500" title={fp.uuid}>
        {fp.uuid}
      </dd>
    </dl>
  );
}

interface SegmentFieldsProps {
  uuid: string;
  width: number;
  layer: string;
  writeAccess: boolean;
  onCommitWidth: (width: number) => void;
}

// Uncontrolled (defaultValue, not value): the field is remounted via the
// `key={uuid}` prop above whenever the selection changes, which is when an
// external value change actually needs to be reflected. Between remounts,
// the user's own in-progress typing must never be clobbered by a
// docVersionChanged-triggered re-render (e.g. from an unrelated undo
// elsewhere), which a controlled input tied straight to server state
// would do.
function SegmentFields({ uuid, width, layer, writeAccess, onCommitWidth }: SegmentFieldsProps) {
  return (
    <>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-neutral-500">Type</dt>
        <dd className="text-neutral-200">Trace segment</dd>
        <dt className="text-neutral-500">Layer</dt>
        <dd className="text-neutral-200">{layer}</dd>
        <dt className="text-neutral-500">UUID</dt>
        <dd className="truncate text-neutral-500" title={uuid}>
          {uuid}
        </dd>
      </dl>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Width (mm)
        <input
          type="number"
          step={0.05}
          min={0.05}
          defaultValue={width}
          disabled={!writeAccess}
          onBlur={(e) => {
            const v = Number(e.target.value);
            if (Number.isFinite(v) && v > 0 && v !== width) onCommitWidth(v);
          }}
          className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
    </>
  );
}

interface ViaFieldsProps {
  uuid: string;
  size: number;
  drill: number;
  writeAccess: boolean;
  onCommitSize: (size: number) => void;
  onCommitDrill: (drill: number) => void;
}

function ViaFields({ uuid, size, drill, writeAccess, onCommitSize, onCommitDrill }: ViaFieldsProps) {
  return (
    <>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-neutral-500">Type</dt>
        <dd className="text-neutral-200">Via</dd>
        <dt className="text-neutral-500">UUID</dt>
        <dd className="truncate text-neutral-500" title={uuid}>
          {uuid}
        </dd>
      </dl>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Size (mm)
        <input
          type="number"
          step={0.05}
          min={0.1}
          defaultValue={size}
          disabled={!writeAccess}
          onBlur={(e) => {
            const v = Number(e.target.value);
            if (Number.isFinite(v) && v > 0 && v !== size) onCommitSize(v);
          }}
          className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Drill (mm)
        <input
          type="number"
          step={0.05}
          min={0.05}
          defaultValue={drill}
          disabled={!writeAccess}
          onBlur={(e) => {
            const v = Number(e.target.value);
            if (Number.isFinite(v) && v > 0 && v !== drill) onCommitDrill(v);
          }}
          className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
    </>
  );
}

interface GraphicFieldsProps {
  uuid: string;
  width: number;
  writeAccess: boolean;
  onCommitWidth: (width: number) => void;
}

// Same uncontrolled/key={uuid} discipline as SegmentFields -- see its own
// doc comment.
function GraphicFields({ uuid, width, writeAccess, onCommitWidth }: GraphicFieldsProps) {
  return (
    <>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-neutral-500">Type</dt>
        <dd className="text-neutral-200">Board outline (Edge.Cuts)</dd>
        <dt className="text-neutral-500">UUID</dt>
        <dd className="truncate text-neutral-500" title={uuid}>
          {uuid}
        </dd>
      </dl>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Width (mm)
        <input
          type="number"
          step={0.05}
          min={0.05}
          defaultValue={width}
          disabled={!writeAccess}
          onBlur={(e) => {
            const v = Number(e.target.value);
            if (Number.isFinite(v) && v > 0 && v !== width) onCommitWidth(v);
          }}
          className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
    </>
  );
}

interface TextFieldsProps {
  uuid: string;
  text: string;
  layer: string;
  height: number;
  thickness: number;
  writeAccess: boolean;
  onCommitText: (text: string) => void;
  onCommitHeight: (height: number) => void;
  onCommitThickness: (thickness: number) => void;
}

// Same uncontrolled/key={uuid} discipline as SegmentFields -- see its own
// doc comment.
function TextFields({ uuid, text, layer, height, thickness, writeAccess, onCommitText, onCommitHeight, onCommitThickness }: TextFieldsProps) {
  return (
    <>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1 text-xs">
        <dt className="text-neutral-500">Type</dt>
        <dd className="text-neutral-200">Board text</dd>
        <dt className="text-neutral-500">Layer</dt>
        <dd className="text-neutral-200">{layer}</dd>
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
            if (e.target.value !== text) onCommitText(e.target.value);
          }}
          className="w-28 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Height (mm)
        <input
          type="number"
          step={0.1}
          min={0.1}
          defaultValue={height}
          disabled={!writeAccess}
          onBlur={(e) => {
            const v = Number(e.target.value);
            if (Number.isFinite(v) && v > 0 && v !== height) onCommitHeight(v);
          }}
          className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
      <label className="flex items-center justify-between text-xs text-neutral-400">
        Thickness (mm)
        <input
          type="number"
          step={0.05}
          min={0.05}
          defaultValue={thickness}
          disabled={!writeAccess}
          onBlur={(e) => {
            const v = Number(e.target.value);
            if (Number.isFinite(v) && v > 0 && v !== thickness) onCommitThickness(v);
          }}
          className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100 disabled:opacity-40"
        />
      </label>
    </>
  );
}
