// Package session holds per-project session state: the AST, the UUID->node
// index, doc_version, and the undo/redo stacks. Mutation application
// follows the fixed order in docs/architecture/phase_01.md §5.1, §5.4,
// §5.5: validate -> capture inverse -> patch -> doc_version++ -> append to
// session_commands -> ACK. The append-to-log and ACK steps are the caller's
// responsibility (internal/ws, internal/store), not Session.Apply's --
// Apply only owns the AST-side of the order (validate/inverse/patch/version).
//
// This package intentionally does not import internal/ws: it is the domain
// layer, ws is transport, and ws depends on session, not the reverse. Where
// this package needs an action name (for the session_commands log), it uses
// its own string constants that mirror ws.Action's values rather than
// importing that type.
//
// Not yet implemented: the WriteLease state machine (§5.4).
package session
