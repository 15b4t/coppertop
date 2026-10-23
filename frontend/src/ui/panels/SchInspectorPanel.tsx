import { useEffect, useState } from "react";
import type { SchematicViewerEngine } from "../../engine/schematic/engine";
import { searchFootprints, type FootprintSearchResult } from "../api";
import { Button } from "../kit";
import { showToast } from "../toast";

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
      <FootprintPicker footprint={footprint} writeAccess={writeAccess} onCommit={onCommitFootprint} />
      <p className="mt-2 text-[11px] text-app-faint">
        R rotates, X/Y mirror, drag to move. Pick a footprint so Update PCB from Schematic can place this part.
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

/** Footprint field with a search-as-you-type picker over the hosted library,
 * so a part's footprint is chosen from real library entries instead of
 * hand-typed from another panel. Typing an exact ID and blurring still works
 * (an ID from a library this server doesn't host is legal), the dropdown
 * just makes the common case a click. */
function FootprintPicker({
  footprint,
  writeAccess,
  onCommit,
}: {
  footprint: string;
  writeAccess: boolean;
  onCommit: (footprint: string) => void;
}) {
  const [text, setText] = useState(footprint);
  const [results, setResults] = useState<FootprintSearchResult[]>([]);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    if (!open) return undefined;
    let cancelled = false;
    const timer = setTimeout(() => {
      searchFootprints(text.trim())
        .then((r) => {
          if (!cancelled) setResults(r.slice(0, 40));
        })
        .catch(() => {
          if (!cancelled) setResults([]);
        });
    }, 200);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [text, open]);

  const choose = (id: string) => {
    setText(id);
    setOpen(false);
    if (id !== footprint) onCommit(id);
  };

  return (
    <div className="relative">
      <label className="flex min-h-6 items-center justify-between gap-2 text-[11.5px] text-app-dim">
        Footprint
        <input
          type="text"
          value={text}
          disabled={!writeAccess}
          placeholder="Search, e.g. 0805"
          onFocus={() => setOpen(true)}
          onChange={(e) => setText(e.target.value)}
          onBlur={() => {
            // Delay so a click on a result registers before the list closes.
            setTimeout(() => setOpen(false), 150);
            if (text !== footprint) onCommit(text);
          }}
          className="w-40 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text disabled:opacity-40"
        />
      </label>
      {open && results.length > 0 && (
        <ul className="absolute right-0 z-20 mt-0.5 max-h-56 w-full overflow-y-auto border border-app-line bg-app-panel shadow-lg">
          {results.map((r) => (
            <li key={r.id}>
              <button
                type="button"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => choose(r.id)}
                className="block w-full cursor-pointer px-2 py-1 text-left hover:bg-app-hover"
              >
                <span className="block truncate font-mono text-[11px] text-app-text">{r.name}</span>
                <span className="block truncate text-[10px] text-app-dim">
                  {r.library} · {r.pad_count} pads
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
