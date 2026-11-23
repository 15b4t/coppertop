/**
 * Real KiCad "KiCad Default" PCB editor color theme.
 *
 * This project is a browser-based wrapper around KiCad's own file format
 * and editing model (CLAUDE.md), so the canvas should read as KiCad, not as
 * "a dark theme we made up." Every value below was read directly out of
 * KiCad's own source -- not guessed -- the same discipline CLAUDE.md's
 * "Do not guess file-format facts" applies to the wire format, extended to
 * "don't guess what KiCad actually looks like":
 *
 *   github.com/KiCad/kicad-source-mirror, common/settings/
 *   builtin_color_themes.h, the `s_defaultTheme` map (the CSS_COLOR block --
 *   NOT the COLOR4D(RED)/COLOR4D(GREEN) block further down in the same
 *   file, which is the separate legacy "Classic" theme).
 *
 * Each constant cites the exact KiCad layer ID it was read from, in
 * `rgb(r, g, b)` as KiCad's own CSS_COLOR(r, g, b, a) macro defines it.
 * PixiJS color numbers don't carry alpha, so any alpha KiCad's theme
 * specifies (e.g. F_Mask's 0.4) is applied separately at the call site.
 */
export const KICAD_THEME = {
  /** LAYER_PCB_BACKGROUND: rgb(0, 16, 35) */
  background: 0x001023,

  /** F_Cu: rgb(200, 52, 52). Front-side copper (pads/traces whose
   * layerMask is F.Cu). */
  copperFront: 0xc83434,
  /** B_Cu: rgb(77, 127, 196). Back-side copper. */
  copperBack: 0x4d7fc4,
  /** In1_Cu (representative inner-copper sample -- the wire protocol's
   * layerMask still only carries a generic ".Cu suffix" fallback bit, not
   * per-inner-layer identity, docs/history/plan/phase_01.md §9's "flat aggregate
   * In.Cu toggle" non-goal, so every inner-layer trace/pad renders this
   * one color regardless of which inner layer it's actually on):
   * rgb(127, 200, 127). */
  copperInner: 0x7fc87f,
  /** LAYER_VIA_HOLES: rgb(227, 183, 46). Used for both via bodies and
   * through-hole pad copper (layerMask 8, "all copper"/THT). */
  viaCopper: 0xe3b72e,

  /** F_SilkS: rgb(242, 237, 161). */
  silkFront: 0xf2eda1,
  /** B_SilkS: rgb(232, 178, 167). */
  silkBack: 0xe8b2a7,

  /** Edge_Cuts: rgb(208, 210, 205). */
  edgeCuts: 0xd0d2cd,

  /** F_CrtYd: rgb(255, 38, 226) -- KiCad's real footprint-courtyard pink,
   * visible by default around every front-side footprint in a real KiCad
   * PCB editor session (this is almost certainly what "pink footprints"
   * refers to). Phase 1 doesn't extract true courtyard polygons (that
   * would be a new buffer role, a protocol change -- CLAUDE.md "Protocol
   * changes"), so this is used to outline each footprint's real,
   * always-current bounding box (bake.ts's computeFootprintBBox) instead:
   * same color KiCad uses for the same purpose, an honest approximation of
   * the same shape, not the exact courtyard geometry. */
  courtyardFront: 0xff26e2,
  /** B_CrtYd: rgb(38, 233, 255). Back-side footprint outline. */
  courtyardBack: 0x26e9ff,

  /** LAYER_ANCHOR: rgb(255, 38, 226) -- the same pink as F_CrtYd. KiCad
   * uses this for a footprint's own origin/anchor marker regardless of
   * which side it's on, so unlike courtyard this one constant applies to
   * both sides. */
  anchor: 0xff26e2,

  /** LAYER_SELECT_OVERLAY: rgb(4, 255, 67) -- KiCad's real selection
   * highlight color. It's green, not pink; the pink belongs to courtyard/
   * anchor (above), a genuinely different real KiCad layer. */
  selection: 0x04ff43,

  /** Not a real KiCad layer color -- this project's own invented affordance
   * for a locked footprint's anchor marker (bake.ts's bakeFootprintMarkers),
   * chosen only to read as "warning" and be visually distinct from
   * `anchor`/`selection`. KiCad itself has no dedicated Phase-1-equivalent
   * "locked" indicator color to source this from. */
  locked: 0xffb703,

  /** LAYER_GRID: rgb(132, 132, 132). The visible alignment grid
   * (grid.ts/engine.ts's gridDotTexture). */
  grid: 0x848484,

  /** Not a real KiCad layer color -- this project's own invented affordance
   * for the trace tool's live-clearance warning (clearanceCheck.ts,
   * R-PCB-14): the rubber-band preview and the offending obstacle's own
   * keep-out ring both switch to this while a candidate trace is too close
   * to foreign-net copper. Deliberately a different hue from `locked`'s
   * amber (a different kind of warning) and far from `copperFront`'s red
   * (so "this candidate trace is in violation" reads as a distinct alarm
   * against ordinary copper, not just a slightly different shade of it). */
  routingViolation: 0xff2d55,
} as const;
