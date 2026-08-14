import { useEffect, useState } from "react";
import {
  createNetClass,
  createNetClassPattern,
  deleteNetClass,
  deleteNetClassPattern,
  editNetClass,
  getNetClasses,
  type NetClassesResponse,
} from "../api";
import { PanelSection } from "./PanelSection";

export interface NetClassPanelProps {
  projectId: string;
}

/**
 * Net-class / design-rules "model" editing (docs/plan/phase_02.md §4.2:
 * "the rules *model* -- the live *enforcement* of those rules against a
 * moving trace head is Phase 4"). Talks directly to backend/cmd/server/
 * netclasses.go's plain HTTP resource, NOT the WS object-lifecycle
 * protocol -- a project's .kicad_pro is a separate file with no undo/redo
 * of its own (see api.ts's own doc comment on this module). Every edit here
 * is immediately persisted; there is no local optimistic-then-rollback
 * state to manage, so this panel is a plain fetch-on-mount, refetch-after-
 * mutation component, independent of the engine entirely.
 */
export function NetClassPanel({ projectId }: NetClassPanelProps) {
  const [data, setData] = useState<NetClassesResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [newName, setNewName] = useState("");
  const [patternClass, setPatternClass] = useState("");
  const [patternText, setPatternText] = useState("");

  function refresh() {
    getNetClasses(projectId)
      .then(setData)
      .catch((e: unknown) => setError(e instanceof Error ? e.message : String(e)));
  }

  useEffect(refresh, [projectId]);

  async function run(action: () => Promise<NetClassesResponse>) {
    try {
      setData(await action());
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }

  return (
    <PanelSection title="Net Classes & Design Rules" badge="Phase 2" defaultOpen={false}>
      <div className="flex flex-col gap-3">
        {error && <p className="text-[11px] text-red-400">{error}</p>}
        {!data && !error && <p className="text-xs text-neutral-500">Loading…</p>}

        {data && !data.has_project_file && (
          <p className="text-[11px] text-neutral-500">
            This project has no associated .kicad_pro yet -- add a net class below to create one.
          </p>
        )}

        {data?.classes.map((c) => (
          <div key={c.name} className="flex flex-col gap-1 rounded bg-neutral-800/60 p-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-neutral-200">{c.name}</span>
              <button
                type="button"
                onClick={() => run(() => deleteNetClass(projectId, c.name))}
                className="text-[11px] text-red-400 hover:text-red-300"
              >
                Delete
              </button>
            </div>
            <NumberField label="Clearance (mm)" value={c.clearance} onCommit={(v) => run(() => editNetClass(projectId, c.name, { clearance: v }))} />
            <NumberField label="Track width (mm)" value={c.track_width} onCommit={(v) => run(() => editNetClass(projectId, c.name, { track_width: v }))} />
            <NumberField label="Via diameter (mm)" value={c.via_diameter} onCommit={(v) => run(() => editNetClass(projectId, c.name, { via_diameter: v }))} />
            <NumberField label="Via drill (mm)" value={c.via_drill} onCommit={(v) => run(() => editNetClass(projectId, c.name, { via_drill: v }))} />
          </div>
        ))}

        <div className="flex gap-1">
          <input
            type="text"
            placeholder="New class name"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            className="flex-1 rounded bg-neutral-800 px-1.5 py-1 text-xs text-neutral-100"
          />
          <button
            type="button"
            disabled={!newName.trim()}
            onClick={() => {
              run(() =>
                createNetClass(projectId, newName.trim(), {
                  clearance: 0.2,
                  track_width: 0.25,
                  via_diameter: 0.8,
                  via_drill: 0.4,
                }),
              );
              setNewName("");
            }}
            className="rounded bg-neutral-700 px-2 py-1 text-xs text-neutral-200 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-30"
          >
            Add class
          </button>
        </div>

        <hr className="border-neutral-800" />

        <span className="text-[11px] font-semibold tracking-wide text-neutral-500 uppercase">Net assignment patterns</span>
        {data?.patterns.map((p, i) => (
          <div key={`${p.netclass}-${p.pattern}-${i}`} className="flex items-center justify-between text-xs text-neutral-300">
            <span className="truncate">
              {p.pattern} → {p.netclass}
            </span>
            <button
              type="button"
              onClick={() => run(() => deleteNetClassPattern(projectId, i))}
              className="text-[11px] text-red-400 hover:text-red-300"
            >
              Remove
            </button>
          </div>
        ))}
        <div className="flex gap-1">
          <input
            type="text"
            placeholder="Net name pattern"
            value={patternText}
            onChange={(e) => setPatternText(e.target.value)}
            className="flex-1 rounded bg-neutral-800 px-1.5 py-1 text-xs text-neutral-100"
          />
          <input
            type="text"
            placeholder="Class"
            value={patternClass}
            onChange={(e) => setPatternClass(e.target.value)}
            className="w-20 rounded bg-neutral-800 px-1.5 py-1 text-xs text-neutral-100"
          />
          <button
            type="button"
            disabled={!patternText.trim() || !patternClass.trim()}
            onClick={() => {
              run(() => createNetClassPattern(projectId, patternClass.trim(), patternText.trim()));
              setPatternText("");
            }}
            className="rounded bg-neutral-700 px-2 py-1 text-xs text-neutral-200 hover:bg-neutral-600 disabled:pointer-events-none disabled:opacity-30"
          >
            Add
          </button>
        </div>

        <p className="text-[11px] text-neutral-500">
          This is the rules <em>model</em> only -- live enforcement against a moving trace head (matching a drawn
          trace&rsquo;s width to its net&rsquo;s class) is Phase 4, not built yet. Edits here are saved immediately;
          there is no undo for this panel.
        </p>
      </div>
    </PanelSection>
  );
}

function NumberField({ label, value, onCommit }: { label: string; value: number; onCommit: (v: number) => void }) {
  return (
    <label className="flex items-center justify-between text-xs text-neutral-400">
      {label}
      <input
        type="number"
        step={0.05}
        min={0}
        defaultValue={value}
        onBlur={(e) => {
          const v = Number(e.target.value);
          if (Number.isFinite(v) && v >= 0 && v !== value) onCommit(v);
        }}
        className="w-20 rounded bg-neutral-800 px-1.5 py-0.5 text-right text-neutral-100"
      />
    </label>
  );
}
