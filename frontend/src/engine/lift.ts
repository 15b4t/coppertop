// Drag lift / re-bake: on pointerdown, remove the footprint's geometry from
// the baked layer buffers and re-emit it into a HotContainer in local
// coordinates; transform only during the drag; re-bake on ACK. One
// mutation per gesture, sent on pointerup. Not yet implemented -- see
// docs/architecture_phase_01.md §4.2, §6.5.
export {};
