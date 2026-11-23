/**
 * Real KiCad "KiCad Default" eeschema (schematic editor) color theme --
 * same discipline as ../theme.ts's own PCB theme: every value below was
 * read directly out of KiCad's real source, not guessed.
 *
 *   github.com/KiCad/kicad-source-mirror, common/settings/
 *   builtin_color_themes.h, the `s_defaultTheme` map's CSS_COLOR block.
 *
 * Unlike the PCB theme, eeschema's own default background is light
 * (rgb(245, 244, 239)) -- confirmed against the same source file, not
 * assumed to match pcbnew's dark theme just because they're both "KiCad
 * Default."
 */
export const SCH_THEME = {
  /** LAYER_SCHEMATIC_BACKGROUND: rgb(245, 244, 239) */
  background: 0xf5f4ef,
  /** LAYER_WIRE: rgb(0, 150, 0) */
  wire: 0x009600,
  /** LAYER_JUNCTION: rgb(0, 150, 0) -- same color as LAYER_WIRE in KiCad's own default theme. */
  junction: 0x009600,
  /** LAYER_LOCLABEL: rgb(15, 15, 15). This engine's corpus has no
   * hierarchical/global labels (docs/history/spikes/phase02_kicad_sch_spike.md's
   * disclosed gap, confirmed absent by direct grep during this slice), so
   * every extracted Label uses this one color regardless of what KiCad
   * kind it really was. */
  label: 0x0f0f0f,
  /** LAYER_NOCONNECT: rgb(0, 0, 132) */
  noConnect: 0x000084,
  /** LAYER_NOTES: rgb(0, 0, 194). Free schematic-level text. */
  text: 0x0000c2,
  /** LAYER_DEVICE: rgb(132, 0, 0). Symbol body graphics (rectangle/circle/
   * polyline) default stroke color -- real files can override per-primitive
   * (none in this engine's corpus do), so this is the fallback, not a
   * per-shape read. */
  device: 0x840000,
  /** LAYER_PIN: rgb(132, 0, 0). Pin line color -- same red as LAYER_DEVICE
   * in KiCad's own default theme. */
  pin: 0x840000,
  /** LAYER_PINNAM: rgb(0, 100, 100). Pin name text. */
  pinName: 0x006464,
  /** LAYER_PINNUM: rgb(169, 0, 0). Pin number text. */
  pinNumber: 0xa90000,
  /** LAYER_SHEET: rgb(132, 0, 0). Hierarchical sheet box outline -- rendered
   * as a plain box in this slice, Sheetfile exposed but not walked into
   * (a deliberate single-sheet-first scope decision). */
  sheet: 0x840000,
} as const;
