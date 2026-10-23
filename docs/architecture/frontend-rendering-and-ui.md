# Frontend Rendering & UI

Topical deep-dive. Read `docs/architecture.md` first for the whole-system picture. Covers
`frontend/src/engine` (pure TypeScript + PixiJS, never imports React) and `frontend/src/ui` (React +
Tailwind, never imports PixiJS) — the split is a lint rule (`CLAUDE.md`), enforced, not a convention
that can quietly drift. Backs `docs/plan/phase_04.md` (UI/UX Redesign, "coppertop") for the redesign
specifically, and touches every other phase's plan doc for the editor surface each one added.

## The rendering model (unchanged since Phase 1, still correct)

**Steady state is baked**: one PixiJS `Graphics` per layer holding every trace/via/pad/silk element
in world coordinates. Zones are a `Mesh` per layer. **No per-footprint display object exists at
rest** — confirmed in `frontend/src/engine/bake.ts`'s own header comment, which is explicit that only
a drag lift makes a footprint its own container temporarily. Pads and silk are baked through the real
local→world transform (`transform.ts`), which is what makes a back-side footprint's copper and silk
actually render mirrored rather than just changing a color — the mechanism behind the T-10 gate below.

**Drag is a lift, not a redraw**: on `pointerdown`, `lift.ts` removes the footprint's geometry from
the baked layer buffers and re-emits it into a `HotContainer` in local coordinates. `pointermove`
transforms that container only — no geometry recomputation during the drag. `pointerup` snaps
(`snap()`, grid-size-aware, `gridSize <= 0` disables it) and sends exactly one mutation for the whole
gesture, never per-`pointermove`. Note from `lift.ts`'s own header: the actual PixiJS container swap
between steady-state buffers and the `HotContainer` needs a live renderer to verify visually and
isn't itself covered by the unit tests — what's unit-tested is the snap math and the "what do we send
on pointerup" computation, which is exactly where a rounding or float32-vs-float64 slip would corrupt
a save silently (mutation coordinates must come from authoritative float64 state, never a rendered
float32 value — the render buffers are display precision only).

**Hit-testing is a spatial grid, independent of PixiJS**: `hittest.ts` disables pointer events on
every PixiJS child (`eventMode = 'none'`) and owns pointerdown → grid-bucket lookup → candidate list →
precise test entirely on its own, which is what makes it unit-testable without a renderer. Its own
header comment flags a real, easy-to-reintroduce bug class: a footprint's bounding box must be
recomputed from its *current* position/angle/flip on every hit test, never read from the
`FootprintMeta.bbox` sent at `BOARD_LOAD` time — that field is never updated after a move, so using it
stale means a moved footprint becomes unclickable at its new location. `engine.ts`'s `buildHitGrid`
calls `bake.ts`'s `computeFootprintBBox` fresh, for exactly this reason.

**Back-side rendering** (no extra mirror: KiCad stores a flipped footprint's coordinates already
flipped, so `transform.ts` only rotates CCW and translates; text carries its own mirror flag) and
**through-hole pads rendering on both copper layers** are both named blocking tests (T-10, T-11) —
acceptance items, not polish, because getting either wrong draws half of any two-sided real board
incorrectly.

## The coppertop redesign

Shipped 2026-09-01 with **no architecture document describing it until this restructure** — it landed
as real, substantial UI/UX work (design tokens, a light/dark theme toggle, restyled auth/dashboard/
PCB-editor/schematic-editor screens) with no phase ever formally claiming it. `docs/plan/phase_04.md`
is this restructure's fix for that.

Concretely, on top of the rendering model above, coppertop added:
- A real global **command palette** (`frontend/src/ui/CommandPalette.tsx`), wired to real actions —
  not a mockup — including Save, Undo, Redo, DRC, ERC, and netlist generation.
- **Connectivity-aware ratsnest** rendering, sitting on top of the existing connectivity model.
- **Adaptive grid spacing**, layered into the same `lift.ts` snap machinery described above.

## Two real bugs found during that work, still open

Both discovered via real-browser (Playwright, headless Chromium) verification while building
ratsnest/grid, both explicitly out of scope for that work and left unfixed — recorded here so they
aren't lost:

- **A `this.app.screen` `TypeError` in the schematic engine** (`frontend/src/engine/schematic/
  engine.ts`, at least `fitToView()` and `centerOn()`): throws a few seconds after mount with zero
  user interaction, most likely the same category of async-PixiJS-init race the base PCB engine
  already has a documented `app.init()` gate for — the schematic engine appears to be missing the
  equivalent gate. It does not visibly break anything in normal use (canvas, toolbar, panels, and a
  real ERC run all worked in the same session despite the thrown error).
- **A 10+ second pan-gesture stall on the `large` corpus board** (56MB `.kicad_pcb`): a plain camera
  pan with no drag and no mutation took 10.2s for a 20-step gesture on a pre-ratsnest baseline,
  confirmed via git-stash bisection to be pre-existing, not something the ratsnest/grid feature
  introduced (that feature added roughly another 12% on top, from the grid's per-`pointermove`
  update). This means the render-path performance gates this project holds itself to are **not
  currently met** on the `large` corpus tier, and `pnpm bench` cannot catch this — it explicitly
  disclaims measuring the client render path at all in this headless environment. Anyone claiming a
  render-path change is verified needs to actually drive a pan/zoom/drag gesture against `large` in a
  real browser, not trust `pnpm test`/`pnpm bench` alone.

## Real, checked-directly gaps (not assumed)

These read as basic editor table-stakes; none of them were found by assuming — each was checked
directly (grepped for the relevant state/handlers) as part of this restructure's fact-finding, since
"obviously this exists" turned out wrong more than once:

- **No object-level multi-select.** No multi-select state exists anywhere in the frontend.
- **No object locking.**
- **No copy/paste/duplicate at the object level.** The only real "duplicate" in the codebase is
  project-level (the dashboard's project duplicate action) — there is no per-footprint or
  per-schematic-object equivalent.
- **No alignment tool.**
- **No dedicated distance/measurement (ruler) tool**, though a live cursor-coordinate readout does
  exist (`frontend/src/ui/StatusBar.tsx`).

## What's proposed, not built

`docs/architecture.md`'s client/platform section describes a **proposed** live-DRC design — clearly
marked as such there — a client-side, incremental, Web-Worker-based check for clearance/shorts/
minimum-width/self-intersection/dangling-endpoints/annular-ring, with server-side authoritative checks
for anything needing global state. **None of this is built.** Today's DRC is exactly what's described
in `docs/architecture/manufacturing-and-batch-tooling.md`: a real but batch, on-demand `kicad-cli`
invocation, not a live, incremental, in-browser check. The live version is Phase 7's (Live DRC &
Tier-2 Routing) scope, not something this doc should be read as already describing.
