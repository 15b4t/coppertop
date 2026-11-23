# Phase 4 Plan — UI/UX Redesign ("coppertop")

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 4 Plan (as-built record, written retroactively)

**Version:** v0.1.0 (2026-09-09)

**Process note, stated plainly:** this phase shipped on 2026-09-01 with **no requirement ID and no
plan document anywhere** — it was real, substantial work with no phase ever claiming it, one of the
two concrete examples that motivated the 2026-09-09 documentation restructure (`docs/history/ROADMAP.md`).
This document is being written *after* the work, not before it. Its success criteria (§2) are
therefore **defined retroactively against what's actually true today**, not goals that were set and
then verified — that distinction matters and is called out inline rather than hidden.

**Status: Done, shipped 2026-09-01.** Codename "coppertop": design tokens, a light/dark theme toggle,
restyled auth/dashboard/PCB-editor/schematic-editor screens, a global command palette wired to real
actions, connectivity-aware ratsnest, and adaptive grid spacing. See
`docs/architecture/frontend-rendering-and-ui.md` for mechanism depth.

**Depends on:** Phases 1-3, all complete — this phase restyled and exposed functionality those
phases built; it did not add new editing capability of its own (see Non-Goals, §5).

---

## 1. Purpose

A real visual and UX overhaul of the entire frontend, landed once Phases 1-3 gave the product enough
real screens and real actions to make presentable. Before this phase, the product had a working
editor with no cohesive visual identity or a way to discover what it could do beyond memorized UI
locations; after it, there's a themed design system and a command palette that surfaces every wired
action in one place.

## 2. What Was Actually Built, and Whether It's Verified

| Item | Status | Verification |
| --- | --- | --- |
| Design tokens, consistent visual language across screens | ✅ Done | Real-browser-tested per the codebase's own build record; not independently re-verified for this document. |
| Light/dark theme toggle | ✅ Done | A real command-palette action (`toggle-theme`, `frontend/src/App.tsx`). Whether it renders both themes *correctly* on every screen was not re-checked here — flagging as unverified rather than asserting it. |
| Global command palette (⌘K/Ctrl+K) | ✅ Done, and genuinely wired | Checked directly, 2026-09-09: `frontend/src/ui/CommandPalette.tsx` supports an explicit `implemented: boolean` per command — a command can be listed and show a "not implemented" toast on selection rather than silently doing nothing, by design. Checked the actual command list built in `frontend/src/App.tsx`: every command currently registered (theme toggle, navigation, Save, Undo, Redo, Run DRC, Run ERC, Generate netlist) is `implemented: true`. **The palette's honesty mechanism exists but isn't exercising its "not implemented" path today** — worth knowing if a future command gets added half-finished. |
| Ratsnest overlay | ✅ Done | Connectivity-aware, built in this phase per the earlier feature/status work in this project. |
| Adaptive grid spacing | ✅ Done | |
| Restyled dashboard, auth, PCB editor, schematic editor screens | ✅ Done | |

## 3. Two Real Bugs Found During This Work, Neither Fixed

Both were explicitly out of scope for this phase when found — recorded here so they don't get lost,
not as something this phase closed:

- **A `this.app.screen` TypeError race in the schematic engine**, found during this phase's
  real-browser verification. Pre-existing, unrelated to the redesign itself.
- **A 10+ second pan-gesture stall on the `large` corpus board**, found via real-browser bisection
  while verifying the ratsnest/grid work. Unrelated to ratsnest or grid specifically — a pre-existing
  performance issue the new features happened to surface.

Neither is scoped to any current phase. Whoever picks these up next should treat them as standalone
bugs, not part of finishing this phase.

## 4. Real, Checked-Directly Gaps Adjacent to This Phase

Not this phase's own scope, but editor-UX-shaped and worth listing here since a redesign is the
natural place someone would expect them: **no object-level multi-select, no lock, no copy/paste/
duplicate at the object level, no alignment tool.** Verified by direct grep against the frontend
codebase on 2026-09-09 (`multiSelect`, `isLocked`, `duplicate`/`clipboard`, `align` — no real hits
beyond unrelated comments and project-level duplicate). None of these were ever in this phase's scope
(they're editing-infrastructure features, not visual redesign), but they're genuinely missing and
easy to assume exist once a screen looks finished.

## 5. Explicit Non-Goals (as-built)

This phase restyled and exposed existing functionality. It explicitly did **not**:

- ❌ Add new DRC, ERC, netlist, or manufacturing-readiness capability — the command palette actions
  for these call functionality Phases 2/3/5 already built; this phase did not touch their logic.
- ❌ Add multi-select, object locking, copy/paste, or alignment tools (see §4).
- ❌ Fix either bug in §3.
- ❌ Add new editing primitives of any kind.

## 6. Exit Gate

Retroactively defined, since none existed before this document: **the redesigned screens are in
production use, and every command-palette action that claims to be implemented actually calls a real
backend or engine method.** The second half is now directly verified (§2) rather than asserted. The
first half — whether the redesign is actually in production use and has been exercised in a real
browser across both themes — matches the project's own stated build record but was not independently
re-verified for this document; if that record is ever in doubt, re-run a real-browser check across
both themes and all five restyled screens rather than trusting this line indefinitely.
