import { useEffect, useRef, useState } from "react";
import type { AlignMode } from "../../engine/align";
import type { PCBViewerEngine } from "../../engine/engine";
import type { FootprintMeta } from "../../shared/protocol";
import { Button } from "../kit";
import { showToast } from "../toast";

export interface InspectorPanelProps {
  engine: PCBViewerEngine | null;
}

// (mode, label, minimum selection count that makes it meaningful --
// align.ts's own computeAlignedPositions doc comment: edge/center modes
// need >=2, distribute modes need >=3).
const ALIGN_BUTTONS: { mode: AlignMode; label: string; min: number }[] = [
  { mode: "left", label: "Left", min: 2 },
  { mode: "right", label: "Right", min: 2 },
  { mode: "top", label: "Top", min: 2 },
  { mode: "bottom", label: "Bottom", min: 2 },
  { mode: "centerX", label: "Center X", min: 2 },
  { mode: "centerY", label: "Center Y", min: 2 },
  { mode: "distributeX", label: "Distribute X", min: 3 },
  { mode: "distributeY", label: "Distribute Y", min: 3 },
];

type Selected = NonNullable<ReturnType<PCBViewerEngine["getSelectedObject"]>>;

const SELECTION_LABELS: Record<Selected["kind"], string> = {
  footprint: "Footprint",
  segment: "Trace segment",
  via: "Via",
  graphic: "Board outline",
  text: "Board text",
};

/**
 * The selected object's own properties. Originally footprint-only
 * (ref/value/layer/position/rotation/side, all already sent in
 * BOARD_LOAD_META); extended here for Phase 2's object lifecycle protocol
 * (docs/architecture/session-and-protocol.md's "The object lifecycle
 * protocol" section) to also show a session-created segment's width or
 * via's size/drill, with inline editing (EDIT_OBJECT) and a delete button
 * (DELETE_OBJECT) common to every kind. See engine.ts's SessionSegment doc
 * comment for why only objects created THIS session can appear here at
 * all -- a segment/via that was already in the uploaded file has no UUID
 * available to this client. Lives directly in the right sidebar's
 * "Properties" tab (RightSidebar.tsx) -- no PanelSection wrapper, since
 * the tab itself is the section label.
 */
export function InspectorPanel({ engine }: InspectorPanelProps) {
  const [selected, setSelected] = useState<Selected | null>(null);
  const [selectionCount, setSelectionCount] = useState(0);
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
        setSelectionCount(uuids.length);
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

  // A multi-selection (always footprints, engine.ts's selectedUuids doc
  // comment) has no per-field editing here -- just a summary and a way to
  // delete/lock the whole group. Single-selection (below) is unaffected.
  if (selectionCount > 1) {
    return (
      <div className="p-3 text-[12.5px] leading-relaxed text-app-dim">
        <div className="mb-3">
          <span className="font-heading text-[10.5px] font-semibold tracking-[.12em] text-app-accent uppercase">
            {selectionCount} objects selected
          </span>
        </div>
        <div className="mb-3 grid grid-cols-2 gap-1.5">
          {ALIGN_BUTTONS.map((b) => (
            <Button
              key={b.mode}
              size="sm"
              disabled={!writeAccess || selectionCount < b.min}
              onClick={() => engine?.alignSelected(b.mode)}
            >
              {b.label}
            </Button>
          ))}
        </div>
        <div className="flex gap-1.5">
          <Button size="sm" disabled={!writeAccess} onClick={() => engine?.setLockedForSelection(true)}>
            Lock all
          </Button>
          <Button size="sm" disabled={!writeAccess} onClick={() => engine?.setLockedForSelection(false)}>
            Unlock all
          </Button>
        </div>
        <Button variant="danger" size="sm" disabled={!writeAccess} onClick={() => engine?.deleteSelected()} className="mt-1.5">
          Delete all (Del)
        </Button>
      </div>
    );
  }

  if (!selected) {
    return (
      <div className="p-3 text-[12.5px] leading-relaxed text-app-dim">
        Nothing selected. Click an object on the canvas, or a row in the components / nets panel.
      </div>
    );
  }

  return (
    <div>
      <div className="border-b border-app-line px-2.5 py-2.5">
        <span className="font-heading text-[10.5px] font-semibold tracking-[.12em] text-app-accent uppercase">
          {SELECTION_LABELS[selected.kind]}
        </span>
        <button
          type="button"
          onClick={() => {
            void navigator.clipboard?.writeText(selected.uuid).then(() => showToast("ID copied"));
          }}
          title={`Copy object ID (${selected.uuid})`}
          className="mt-0.5 cursor-pointer text-[10.5px] text-app-dim hover:text-app-text"
        >
          Copy ID
        </button>
      </div>
      <div className="p-2.5">
        <div className="flex flex-col gap-1">
          {selected.kind === "footprint" && (
            <FootprintFields
              fp={selected.footprint}
              writeAccess={writeAccess}
              onToggleLocked={(locked) => engine?.setLocked(selected.uuid, locked)}
            />
          )}
          {selected.kind === "segment" && (
            <SegmentFields
              key={selected.uuid}
              width={selected.segment.width}
              layer={selected.segment.layer}
              writeAccess={writeAccess}
              onCommitWidth={(width) => engine?.editSelectedObject({ width })}
            />
          )}
          {selected.kind === "via" && (
            <ViaFields
              key={selected.uuid}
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
              width={selected.graphic.width}
              writeAccess={writeAccess}
              onCommitWidth={(width) => engine?.editSelectedObject({ width })}
            />
          )}
          {selected.kind === "text" && (
            <TextFields
              key={selected.uuid}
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

function FootprintFields({
  fp,
  writeAccess,
  onToggleLocked,
}: {
  fp: FootprintMeta;
  writeAccess: boolean;
  onToggleLocked: (locked: boolean) => void;
}) {
  return (
    <>
      <Row label="Ref" value={fp.ref} />
      <Row label="Value" value={fp.value || "—"} />
      <Row label="Layer" value={fp.layer} />
      <Row label="Side" value={fp.flipped ? "Back" : "Front"} />
      <Row label="Position" value={`${fp.pos[0].toFixed(3)}, ${fp.pos[1].toFixed(3)} mm`} />
      <Row label="Rotation" value={`${fp.pos[2].toFixed(1)}°`} />
      <label className="flex h-6 items-center justify-between gap-2 border-b border-app-line-soft text-[11.5px]">
        <span className="text-app-dim">Locked</span>
        <input
          type="checkbox"
          checked={fp.locked}
          disabled={!writeAccess}
          onChange={(e) => onToggleLocked(e.target.checked)}
        />
      </label>
    </>
  );
}

interface NumberFieldRowProps {
  label: string;
  value: number;
  min: number;
  step: number;
  writeAccess: boolean;
  onCommit: (v: number) => void;
}

// Uncontrolled (defaultValue, not value): the field is remounted via the
// `key={uuid}` prop on the parent whenever the selection changes, which is
// when an external value change actually needs to be reflected. Between
// remounts, the user's own in-progress typing must never be clobbered by a
// docVersionChanged-triggered re-render (e.g. from an unrelated undo
// elsewhere), which a controlled input tied straight to server state would
// do.
function NumberFieldRow({ label, value, min, step, writeAccess, onCommit }: NumberFieldRowProps) {
  return (
    <label className="flex h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
      {label}
      <input
        type="number"
        step={step}
        min={min}
        defaultValue={value}
        disabled={!writeAccess}
        onBlur={(e) => {
          const v = Number(e.target.value);
          if (Number.isFinite(v) && v > 0 && v !== value) onCommit(v);
        }}
        className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
      />
    </label>
  );
}

function SegmentFields({
  width,
  layer,
  writeAccess,
  onCommitWidth,
}: {
  width: number;
  layer: string;
  writeAccess: boolean;
  onCommitWidth: (width: number) => void;
}) {
  return (
    <>
      <Row label="Layer" value={layer} />
      <NumberFieldRow label="Width (mm)" value={width} min={0.05} step={0.05} writeAccess={writeAccess} onCommit={onCommitWidth} />
    </>
  );
}

function ViaFields({
  size,
  drill,
  writeAccess,
  onCommitSize,
  onCommitDrill,
}: {
  size: number;
  drill: number;
  writeAccess: boolean;
  onCommitSize: (size: number) => void;
  onCommitDrill: (drill: number) => void;
}) {
  return (
    <>
      <NumberFieldRow label="Size (mm)" value={size} min={0.1} step={0.05} writeAccess={writeAccess} onCommit={onCommitSize} />
      <NumberFieldRow label="Drill (mm)" value={drill} min={0.05} step={0.05} writeAccess={writeAccess} onCommit={onCommitDrill} />
    </>
  );
}

function GraphicFields({
  width,
  writeAccess,
  onCommitWidth,
}: {
  width: number;
  writeAccess: boolean;
  onCommitWidth: (width: number) => void;
}) {
  return <NumberFieldRow label="Width (mm)" value={width} min={0.05} step={0.05} writeAccess={writeAccess} onCommit={onCommitWidth} />;
}

function TextFields({
  text,
  layer,
  height,
  thickness,
  writeAccess,
  onCommitText,
  onCommitHeight,
  onCommitThickness,
}: {
  text: string;
  layer: string;
  height: number;
  thickness: number;
  writeAccess: boolean;
  onCommitText: (text: string) => void;
  onCommitHeight: (height: number) => void;
  onCommitThickness: (thickness: number) => void;
}) {
  return (
    <>
      <Row label="Layer" value={layer} />
      <label className="flex h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
        Text
        <input
          type="text"
          defaultValue={text}
          disabled={!writeAccess}
          onBlur={(e) => {
            if (e.target.value !== text) onCommitText(e.target.value);
          }}
          className="w-28 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
        />
      </label>
      <NumberFieldRow label="Height (mm)" value={height} min={0.1} step={0.1} writeAccess={writeAccess} onCommit={onCommitHeight} />
      <NumberFieldRow label="Thickness (mm)" value={thickness} min={0.05} step={0.05} writeAccess={writeAccess} onCommit={onCommitThickness} />
    </>
  );
}
