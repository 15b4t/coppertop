// Package schsession is Phase 3 slice 2's schematic authoring session: the
// Session type, undo/redo stacks, and object-lifecycle mutations
// (CREATE_SYMBOL/CREATE_WIRE/CREATE_JUNCTION/CREATE_LABEL/CREATE_NO_CONNECT/
// DELETE_OBJECT/EDIT_OBJECT/MOVE_SYMBOL/ROTATE_SYMBOL/MIRROR_SYMBOL/UNDO/
// REDO -- see docs/architecture/schematic-editor.md's "The real action
// set") for a project's .kicad_sch document.
//
// This mirrors internal/session's own structure and conventions closely
// (same fixed mutation order, same "Apply returns its own inverse" Command
// shape, same structural-op undo-stack entry for node insertion/removal)
// but is a genuinely separate package, session, undo history, write
// lease, and command log from internal/session's -- a project's board and
// schematic are two independent documents that must never share one
// write-lease row or one seq/doc_version history (see migration
// 0007_schematic_session.sql's own comment). Like internal/session, this
// package doesn't import internal/ws (ws decodes the wire envelope and
// calls into this package; this package never touches a Conn).
package schsession
