# Session, WebSocket Protocol, and Registry Caching

**Packages:** `backend/internal/session` (PCB), `backend/internal/schsession` (schematic — a
structurally separate package with its own `Command` interface, not a shared base class, since it
operates on a different `Session` type), `backend/internal/ws` (transport, shared by both), and
`backend/cmd/server/registry.go` (per-project caching and lifecycle, shared by both via generics).

## The object model: UUID is identity, `ref` is a label

Reference designators (`R1`, `C4`, ...) are not unique in a real KiCad file — `REF**` placeholders
and genuine duplicates are legal. **Never key a map, target a mutation, or track selection by
`ref`.** Every node the session touches is addressed by its real UUID, resolved through an
**O(1) UUID→node index** built once during the ingest walk — mutation paths never re-walk the tree
to find a target. This was one of the "mistakes already made once" in an earlier spec version
(`CLAUDE.md`); it is now a structural invariant, not a convention people have to remember.

## Mutation order is fixed, and the order matters

Every mutation, PCB or schematic, follows the same sequence:

```
validate → capture inverse → patch → doc_version++ → append to session_commands log → ACK
```

**Never ACK before the log write.** If the process dies between patching in memory and appending to
the log, an ACK'd edit that never made it to durable storage is silently lost on the next reload —
this ordering is what prevents that, not a performance nicety.

"Capture inverse" is what makes undo/redo symmetric in both directions: `Command.Apply` always
returns "the command that undoes what I just did," so applying a command's own inverse a second time
reproduces the original command. PCB (`session.Command`) and schematic (`schsession.Command`) define
this identically but independently — verified directly against both `command.go` files rather than
assumed to be shared.

## The object lifecycle protocol (real action set, verified against code)

PCB side (`backend/internal/session/command.go`):
`MOVE_COMPONENT`, `ROTATE_COMPONENT`, `FLIP_COMPONENT`, `UNDO`, `REDO` (Phase 1's original closed
scope) plus `CREATE_TRACE`, `CREATE_VIA`, `CREATE_FOOTPRINT`, `CREATE_ZONE`, `CREATE_GRAPHIC`,
`CREATE_TEXT`, `DELETE_OBJECT`, `EDIT_OBJECT` (Phase 2's object-creation protocol — these change the
tree's shape, not just an existing node's fields, and get server-assigned UUID identity), plus
`SET_LOCKED` (editor table-stakes pass, 2026-09-16 — toggles a footprint's own `(locked ...)`
attribute; deliberately its own action rather than an `EDIT_OBJECT` field, since it's the one
mutation allowed on an already-locked footprint, where `EDIT_OBJECT`/`DELETE_OBJECT` both refuse).

Schematic side (`backend/internal/schsession/command.go`) — **a different, smaller set; do not
assume parity with the PCB side**: `MOVE_SYMBOL`, `ROTATE_SYMBOL`, `MIRROR_SYMBOL`, `UNDO`, `REDO`,
`CREATE_SYMBOL`, `CREATE_WIRE`, `CREATE_JUNCTION`, `CREATE_LABEL`, `CREATE_NO_CONNECT`,
`DELETE_OBJECT`, `EDIT_OBJECT`. Notably absent, confirmed by reading the actual const block rather
than inferring from the PCB side: **no `CREATE_TEXT`, no `CREATE_GRAPHIC`, no `CREATE_BUS`** on the
schematic side. `MirrorSymbol` supports both of real KiCad's independent mirror axes (`"x"`, `"y"`,
or `""` to clear) — real eeschema toggles the same axis off on a second press, which the frontend
implements by sending `Axis: ""`, not something the command itself enforces.

## Object addressing for non-UI clients (agents)

Any client that is not the human canvas (the Phase 6 assistant, an MCP wrapper) addresses a board object only by
the identity string the server gives it, treated as opaque and round-tripped exactly:

- A node's own `(uuid ...)`/`(tstamp ...)` value when present and unique among **all** of root's children.
- Otherwise a derived-path key (`\x00path:<ordinal>`; the NUL prefix cannot collide with a real uuid).
- Never `ref` (non-negotiable 3).

A derived-path key is assigned once per session (at load) and carried across `DELETE_OBJECT`, undo and `Compact`
(`Session.NodeIdentities`); it is never re-derived from the live document, because the pure function
`kicad.ResolveTopLevelIdentities` is positional and would shift after a delete (fixed 2026-10-24, see
`docs/spikes/pre_phase_6_findings.md`). Audit coverage: `internal/kicad/identity_audit_test.go`,
`internal/session/identity_drift_test.go`.

## The envelope, and the closed NACK set

Every WS message carries `seq` and `doc_version` (`backend/internal/ws/envelope.go`) — there is no
bare command frame. `NackReason` is a closed set, and the real code matches the documented list
exactly: `no_write_lease`, `stale_version`, `unknown_target`, `invalid_params`, `rate_limited`,
`locked`. Every reason needs a defined client-side rollback in `frontend/src/engine/protocol.ts`;
adding a NACK reason without a matching rollback is exactly the kind of partial protocol change that
desyncs the canvas from the AST.

**One write-pump goroutine per connection** (`backend/internal/ws/conn.go`) — `gorilla/websocket`
panics on concurrent writes, so every sender pushes to a buffered outbound channel
(`outboundBufferSize = 64`) instead of writing directly. Overflow closes the connection with policy
code **1013**, not a silent drop or an indefinite block — confirmed directly in `conn.go`'s constants
and `Send`'s select-with-default behavior.

## Registry: one generic cache, two independent sessions

`Registry[T ws.Handler]` (`backend/cmd/server/registry.go`) is a single generic caching/dispatch
shell shared by `ProjectRegistry` (`Registry[*ws.SessionRouter]`, PCB) and `SchematicRegistry`
(`Registry[*ws.SchematicRouter]`, schematic) — genuinely different session types and genuinely
different backing columns/blobs, sharing only the caching mechanism. It implements `ws.Handler`
itself so one WS hub can serve every project, dispatching by each `*ws.Conn`'s `ProjectID`.

It lazily loads a project's session on first use — parse source, build the session, replay the
command log — and caches it. `routerFor` is called both by real WS connects (`HandleConnect`) and by
many one-shot HTTP handlers that need a project's live session without holding a connection open
(save, export, DRC, manufacturing readiness, sync-pcb, netlist). This matters for the eviction design
below: only `HandleConnect`/`HandleClose` know a connection's real lifetime, so only they touch
per-entry connection counts — `routerFor` itself stays connection-count-neutral.

### Session residency and eviction (formerly "process topology," now built)

**Decision: single-instance, with an eviction policy — not multi-instance sticky routing.** Checked
directly before this was decided: nothing in any phase's plan document states a target concurrent-
user or concurrent-project count, or any multi-instance deployment requirement. Sticky routing
(consistent hashing or a project→instance table, lease enforcement moved to the process layer) is a
materially larger build solving a scaling problem with no stated evidence for it yet. Revisit this
decision explicitly if that changes — don't grow into multi-instance by patching around
single-instance assumptions.

Before this was built, a cached router never shrank except on project deletion — "open" meant
"opened once since process start," not "someone is editing," so a project's memory was never
reclaimed. What exists now, piggybacked on the registry's existing lock rather than a background
goroutine (this codebase has no periodic-goroutine pattern anywhere else, and connects/requests are
frequent enough to sweep promptly):

- **Idle eviction**: a cached session with zero active connections, idle past `EVICTION_IDLE_TIMEOUT`
  (default 20 minutes), is dropped.
- **Resident-count backstop**: if the registry grows past `EVICTION_MAX_RESIDENT` (default 200) even
  with connections open elsewhere, the oldest-idle entries are evicted first, toward the cap. This is
  a project-*count* cap, not a byte cap — no live per-session byte-size hook exists anywhere in this
  codebase to measure against (the corpus memory benchmark in `manufacturing-and-batch-tooling.md`'s
  sibling doc is an offline, one-shot tool, not a running gauge). A deliberate scope cut, not an
  oversight.
- **Hard invariant, not a heuristic: a session is never evicted while it has an active connection**,
  regardless of idle time or how far over the cap the registry is. `HandleMessage`/`HandleClose` look
  a router up by project ID and silently no-op on a cache miss — evicting a router a live `*ws.Conn`
  is still attached to would silently drop every message that connection sends afterward.

Both knobs are env-configurable (`EVICTION_IDLE_TIMEOUT`, `EVICTION_MAX_RESIDENT`), not hardcoded,
same pattern as the checkpoint-retention knobs in `storage-and-revisions.md` — because, again, no
document states the deployment scale a hardcoded number would need to be correct for. **Disclosed,
deliberate scope cut**: eviction does not force a checkpoint first. This is a performance tradeoff,
not a correctness gap — the retained-checkpoint mechanism (`storage-and-revisions.md`) already makes
reconstruction correct from whatever checkpoint exists, or the original source if none does,
regardless of why a session was evicted.

## Authorization and tenancy

Authorize **before** upgrade, not after — `CheckOrigin` is set explicitly on the WS upgrader (the
library default is permissive, which would be a real cross-origin hijack risk if left as-is). Tenant
isolation is checked in every handler and on WS upgrade, not assumed from a prior check.
