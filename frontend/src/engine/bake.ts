// Layer batching: one PixiJS.Graphics per layer holding all traces, vias,
// pads, and silk in world coordinates at steady state; zones are separate
// Mesh objects per layer. No per-footprint display object exists at rest.
// Not yet implemented -- see docs/architecture_phase_01.md §4.2.
export {};
