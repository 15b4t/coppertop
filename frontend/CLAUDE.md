# Frontend conventions

Loaded when working under `frontend/`; project-wide rules live in the root `CLAUDE.md`.

- **Steady state is baked:** one `Graphics` per layer holding all traces/vias/pads/silk in world
  coordinates. Zones are `Mesh` per layer. **No per-footprint display object exists at rest.**
- **Drag is a lift:** remove the footprint's geometry from the layer buffers, re-emit into
  `HotContainer` in local coords, transform only, re-bake on ACK. Never recompute geometry during
  a drag.
- **One mutation per gesture,** emitted on `pointerup`. Never per `pointermove`.
- **Geometry buffers are float32 — display precision only.** Never feed a float32 render value back
  into a mutation. Mutation coordinates come from authoritative state, snapped in float64.
- **`eventMode = 'none'` on children.** Hit testing goes through the spatial grid in `hittest.ts`.
- **Back-side footprints are not mirrored again at render time.** KiCad stores a flipped footprint's
  pad/graphic coordinates already flipped (`flip.go`), so `pos + R(angle) * local` is the world
  position; file angles are CCW on screen (Y down) and pad/text angles are absolute board
  orientations. Only text carries a mirror flag (`(justify mirror)`). Verified against `kicad-cli`
  drill/SVG output on real corpus boards (`transform.ts`) -- an earlier `scale.x = -1` rule here was
  wrong. Getting this wrong draws half of any two-sided board incorrectly (T-10).
- **Through-hole pads** (`drill_d > 0`, THT layer bit) render on both copper layers (T-11).
- `earcut` runs client-side at hydrate, chunked at ≤4ms so first paint isn't blocked.
- Y axis is **down**, matching the file format. No axis flip anywhere.

