import { notImplemented } from "../toast";

const SUGGESTIONS = [
  "Explain the selected object's connectivity",
  "Suggest a placement to clear the nearest DRC violation",
  "Summarize open DRC/ERC violations",
  "Why is this net still incomplete?",
];

/**
 * A preview of where the engineering assistant will live (planned, not
 * built — no AI backend exists in this project yet). Mirrors the ORTHO
 * mockup's "idle" state exactly: real assistant behavior (reading live
 * selection/DRC state, proposing an explicit undoable operation, never
 * editing the board directly) is a real future design constraint worth
 * previewing, but nothing here is wired to an actual model. Every control
 * shows "not implemented" rather than faking a response. Shared between
 * the PCB and schematic right sidebars -- deliberately engine-agnostic
 * (no selection-context wiring) to avoid duck-typing across the two
 * different engine classes for a panel that does nothing real yet.
 */
export function AiAssistantPanel() {
  return (
    <div className="flex h-full flex-col">
      <div className="border-b border-app-line bg-ai-soft px-2.5 py-2">
        <div className="font-heading text-[10.5px] font-semibold tracking-[.12em] text-ai uppercase">Context</div>
        <div className="mt-0.5 font-mono text-[11px] leading-snug">
          Not implemented — no assistant backend exists yet.
        </div>
      </div>

      <div className="flex-1 overflow-y-auto p-2.5">
        <p className="text-[12.5px] leading-relaxed text-app-dim">
          The assistant will read the current selection, layer and DRC state and propose explicit EDA operations —
          it will never edit the board directly. Applying a proposal will be one undoable transaction, the same as
          any other change here.
        </p>
        <div className="mt-3 flex flex-col gap-1.5">
          {SUGGESTIONS.map((s) => (
            <button
              key={s}
              type="button"
              onClick={() => notImplemented("Engineering assistant")}
              className="cursor-pointer border border-app-line px-2 py-1.5 text-left text-[12px] text-app-text hover:bg-app-hover"
            >
              {s}
            </button>
          ))}
        </div>
      </div>

      <div className="sticky bottom-0 border-t border-app-line bg-app-panel px-2.5 py-2">
        <div className="flex gap-1.5">
          <input
            placeholder="Ask about the selection…"
            disabled
            className="h-[27px] flex-1 border border-app-line bg-app-sunk px-2 text-[12px] text-app-text disabled:opacity-50"
          />
          <button
            type="button"
            onClick={() => notImplemented("Engineering assistant")}
            className="flex h-[27px] w-[27px] shrink-0 cursor-pointer items-center justify-center border border-ai bg-ai text-app-panel"
          >
            →
          </button>
        </div>
      </div>
    </div>
  );
}
