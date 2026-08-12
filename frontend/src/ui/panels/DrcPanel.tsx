import { PanelSection } from "./PanelSection";

/**
 * A reserved, explicitly non-functional placeholder. Design Rule Checking
 * is a named Phase 1 non-goal (CLAUDE.md's scope guard, docs/
 * architecture_phase_01.md §9) -- this panel exists so the sidebar's
 * layout has a real slot for it later, not to imply DRC runs today. Do not
 * wire this up to anything without checking that the scope guard has
 * actually been lifted first.
 */
export function DrcPanel() {
  return (
    <PanelSection title="Design Rule Check" badge="Phase 2" defaultOpen={false}>
      <p className="text-xs text-neutral-500">
        DRC is out of scope for Phase 1 (placement editing only). This panel is a reserved slot for
        when it&rsquo;s added.
      </p>
    </PanelSection>
  );
}
