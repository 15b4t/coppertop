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
import { Button } from "../kit";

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
 * mutation component, independent of the engine entirely. Lives directly
 * in the sidebar's "Rules" tab (Sidebar.tsx) -- no PanelSection wrapper,
 * since the tab itself is the section label.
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
    <div className="p-2.5">
      <div className="mb-2 font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
        Net classes & design rules
      </div>
      <div className="flex flex-col gap-3">
        {error && <p className="text-[11px] text-err">{error}</p>}
        {!data && !error && <p className="text-xs text-app-faint">Loading…</p>}

        {data && !data.has_project_file && (
          <p className="text-[11px] text-app-faint">
            This project has no associated .kicad_pro yet -- add a net class below to create one.
          </p>
        )}

        {data?.classes.map((c) => (
          <div key={c.name} className="flex flex-col gap-1 border border-app-line p-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold text-app-text">{c.name}</span>
              <button
                type="button"
                onClick={() => run(() => deleteNetClass(projectId, c.name))}
                className="cursor-pointer text-[11px] text-err hover:opacity-80"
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
            className="flex-1 border border-app-line bg-app-sunk px-1.5 py-1 text-xs text-app-text"
          />
          <Button
            size="sm"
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
          >
            Add class
          </Button>
        </div>

        <div className="h-px bg-app-line" />

        <span className="font-heading text-[10.5px] font-semibold tracking-[.11em] text-app-dim uppercase">
          Net assignment patterns
        </span>
        {data?.patterns.map((p, i) => (
          <div key={`${p.netclass}-${p.pattern}-${i}`} className="flex items-center justify-between font-mono text-[11.5px] text-app-text">
            <span className="truncate">
              {p.pattern} → {p.netclass}
            </span>
            <button
              type="button"
              onClick={() => run(() => deleteNetClassPattern(projectId, i))}
              className="cursor-pointer text-[11px] text-err hover:opacity-80"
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
            className="flex-1 border border-app-line bg-app-sunk px-1.5 py-1 text-xs text-app-text"
          />
          <input
            type="text"
            placeholder="Class"
            value={patternClass}
            onChange={(e) => setPatternClass(e.target.value)}
            className="w-20 border border-app-line bg-app-sunk px-1.5 py-1 text-xs text-app-text"
          />
          <Button
            size="sm"
            disabled={!patternText.trim() || !patternClass.trim()}
            onClick={() => {
              run(() => createNetClassPattern(projectId, patternClass.trim(), patternText.trim()));
              setPatternText("");
            }}
          >
            Add
          </Button>
        </div>

        <p className="text-[11px] text-app-faint">
          This is the rules <em>model</em> only -- live enforcement against a moving trace head (matching a drawn
          trace&rsquo;s width to its net&rsquo;s class) is Phase 4, not built yet. Edits here are saved immediately;
          there is no undo for this panel.
        </p>
      </div>
    </div>
  );
}

function NumberField({ label, value, onCommit }: { label: string; value: number; onCommit: (v: number) => void }) {
  return (
    <label className="flex items-center justify-between text-xs text-app-dim">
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
        className="w-20 border border-app-line bg-app-sunk px-1.5 py-0.5 text-right font-mono text-app-text"
      />
    </label>
  );
}
