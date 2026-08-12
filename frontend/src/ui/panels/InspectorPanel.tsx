import { useEffect, useRef, useState } from "react";
import type { PCBViewerEngine } from "../../engine/engine";
import type { FootprintMeta } from "../../shared/protocol";
import { PanelSection } from "./PanelSection";

export interface InspectorPanelProps {
  engine: PCBViewerEngine | null;
}

/**
 * The selected footprint's own properties -- ref/value/layer/position/
 * rotation/side. Previously the sidebar only ever showed the raw selected
 * UUID; this is real FootprintMeta data, already sent in BOARD_LOAD_META
 * and kept current by the engine's own optimistic-apply/PATCH handling, so
 * no new wire data is needed to show it.
 */
export function InspectorPanel({ engine }: InspectorPanelProps) {
  const [fp, setFp] = useState<FootprintMeta | undefined>(undefined);
  // A ref, not state: docVersionChanged's handler must read whichever
  // footprint is CURRENTLY selected, not whatever selectedUuid closed over
  // when the effect below last ran (it only re-runs on `engine` changing).
  const selectedUuidRef = useRef<string | null>(null);

  useEffect(() => {
    if (!engine) return undefined;
    const refresh = () => {
      const uuid = selectedUuidRef.current;
      setFp(uuid ? engine.getFootprintMeta(uuid) : undefined);
    };
    const unsubs = [
      engine.events.on("selectionChanged", (uuids) => {
        selectedUuidRef.current = uuids[0] ?? null;
        refresh();
      }),
      // A move/rotate/flip/undo/redo can change the selected footprint's
      // own fields without a new selectionChanged event -- re-read on
      // every doc_version change too, so position/angle/side stay live.
      engine.events.on("docVersionChanged", refresh),
    ];
    return () => unsubs.forEach((unsub) => unsub());
  }, [engine]);

  return (
    <PanelSection title="Selection">
      {!fp ? (
        <p className="text-xs text-neutral-500">Click a footprint to inspect it.</p>
      ) : (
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
      )}
    </PanelSection>
  );
}
