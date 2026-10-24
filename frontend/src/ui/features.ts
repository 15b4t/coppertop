/** Build-time feature flags (Vite env). Off by default so unfinished surfaces
 * aren't shown to users; set the variable to "true" to expose them. */
export const FEATURES = {
  /** The "Assistant" sidebar tab (Phase 6, analysis-only on its own). */
  aiAssistant: import.meta.env.VITE_ENABLE_AI_ASSISTANT === "true",
  /** Write-capable proposals inside the assistant tab (needs the server's ASSISTANT_PROPOSALS_ENABLED too). */
  aiProposals: import.meta.env.VITE_ENABLE_AI_ASSISTANT === "true" && import.meta.env.VITE_ENABLE_AI_PROPOSALS === "true",
} as const;
