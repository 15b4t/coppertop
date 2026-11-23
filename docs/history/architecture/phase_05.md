# Phase 5 Architecture — Manufacturing Output & Sourcing

**Project:** AI-Native PCB Engineering Platform

**Document:** Phase 5 Architecture (the *how*) — a **delta** against
[`docs/architecture/phase_04.md`](phase_04.md) and everything it builds on.

**Version:** v0.1.0 (draft)

**Status:** Planned. The lowest-architectural-risk phase in this arc — everything here is either a
direct extension of Phase 2's batch-tooling boundary or a fairly standard third-party API
integration, not a new file-format or latency question.

---

## Δ1. Manufacturing Export

New operations on Phase 2's batch-tooling interface (`docs/architecture/phase_02.md` Δ3):
Gerber export, drill file export, pick-and-place export, BOM export — each a `kicad-cli` subcommand
invoked against the same ephemeral-sandbox mechanism already built for DRC/ERC. No new sandboxing
design is needed; this is new call sites against an existing boundary, plus result packaging (a
zip of the exported file set, streamed the same way `docs/architecture/phase_01.md` §7.4's
download endpoint already streams a stored revision).

## Δ2. BOM Data Model

A per-project BOM is derived data — grouped by value+footprint+part-number from the current
schematic's symbol fields (Phase 3, `docs/architecture/phase_03.md`), not a separately
hand-maintained list that could drift from the design. Part number assignment and alternates are
stored as project-local metadata keyed by symbol UUID (not by reference designator — the same
identity discipline as everywhere else in this codebase, `docs/architecture/phase_01.md` §5.3),
so a BOM survives re-annotation.

## Δ3. Distributor API Integration Boundary

A single interface (`internal/sourcing`, name provisional) wrapping whichever distributor API is
chosen (`docs/history/plan/phase_05.md`'s OQ-5): `LookupPricing(partNumbers []string) (map[string]Pricing,
error)`, `LookupStock(...)`, `LookupLifecycle(...)`. Kept behind one interface specifically so the
distributor choice (or a multi-distributor fallback, if OQ-5 resolves that way) doesn't leak into
the BOM UI or storage model — the same "one boundary, swappable behind it" discipline
`docs/history/plan/phase_02.md`'s R-ADP-3 already established for `kicad-cli`. Results are cached with a
TTL respecting whatever the chosen distributor's terms actually permit (OQ-5) — this is a real
constraint on the cache design, not a performance nicety to add later, since caching restrictions
in a distributor's terms of service are a contract question, not a technical one.

## Open Questions Introduced By This Document

None new. This document only extends existing boundaries (Δ1, Δ3) and introduces one derived-data
model (Δ2) with no unresolved format or latency questions of its own — everything genuinely open in
this phase (OQ-5) is a product/legal question already tracked in `docs/history/plan/phase_05.md` §6.
