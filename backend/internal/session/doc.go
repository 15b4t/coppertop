// Package session holds per-project session state: the AST, the UUID->node
// index, doc_version, the undo/redo stacks, and the write lease. Mutation
// application follows the fixed order in docs/architecture_phase_01.md §5.1,
// §5.4, §5.5: validate -> capture inverse -> patch -> doc_version++ -> append
// to session_commands -> ACK. Not yet implemented: the Command/inverse type
// pairs with ws.Envelope actions, and the WriteLease state machine.
package session
