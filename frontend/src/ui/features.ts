/** Build-time feature flags (Vite env). Off by default so unfinished surfaces
 * aren't shown to users; set the variable to "true" to expose them. */
export const FEATURES = {
  /** The "Assistant" sidebar tab. No AI backend exists yet (Phase 6). */
  aiAssistant: import.meta.env.VITE_ENABLE_AI_ASSISTANT === "true",
} as const;
