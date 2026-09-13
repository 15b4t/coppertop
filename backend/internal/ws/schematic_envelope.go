package ws

import "encoding/json"

// SchAction is the closed set of Phase 3 schematic mutation commands (see
// docs/architecture/schematic-editor.md's "The real action set") -- the
// schematic-side counterpart of Action. A
// separate string type (not a reuse of Action) so the two protocols can
// never be dispatched against the wrong router by a type-level accident,
// even though some string values below coincide with Action's own
// (MOVE_SYMBOL/ROTATE_SYMBOL are semantically the drag/rotate gestures
// MOVE_COMPONENT/ROTATE_COMPONENT already are on the PCB side, just against
// a different document).
type SchAction string

// The closed set of SchAction values.
const (
	SchActionMoveSymbol   SchAction = "MOVE_SYMBOL"
	SchActionRotateSymbol SchAction = "ROTATE_SYMBOL"
	SchActionMirrorSymbol SchAction = "MIRROR_SYMBOL"
	SchActionUndo         SchAction = "UNDO"
	SchActionRedo         SchAction = "REDO"

	SchActionCreateSymbol    SchAction = "CREATE_SYMBOL"
	SchActionCreateWire      SchAction = "CREATE_WIRE"
	SchActionCreateJunction  SchAction = "CREATE_JUNCTION"
	SchActionCreateLabel     SchAction = "CREATE_LABEL"
	SchActionCreateNoConnect SchAction = "CREATE_NO_CONNECT"
	SchActionDeleteObject    SchAction = "DELETE_OBJECT"
	SchActionEditObject      SchAction = "EDIT_OBJECT"
)

// SchEnvelope is every client -> server schematic command frame -- same
// shape/discipline as Envelope (every mutation carries seq and
// doc_version, no bare command frame), including FenceToken (ISS-09; see
// Envelope.FenceToken's doc comment).
type SchEnvelope struct {
	Seq        uint64          `json:"seq"`
	DocVersion uint64          `json:"doc_version"`
	Action     SchAction       `json:"action"`
	TargetUUID string          `json:"target_uuid,omitempty"`
	Parameters json.RawMessage `json:"parameters"`
	FenceToken uint64          `json:"fence_token,omitempty"`
}

// MoveSymbolParams is SchEnvelope.Parameters for SchActionMoveSymbol.
type MoveSymbolParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// RotateSymbolParams is SchEnvelope.Parameters for SchActionRotateSymbol.
type RotateSymbolParams struct {
	Angle float64 `json:"angle"`
}

// MirrorSymbolParams is SchEnvelope.Parameters for SchActionMirrorSymbol.
type MirrorSymbolParams struct {
	Axis string `json:"axis"` // "x", "y", or "" to clear
}

// CreateWireParams is SchEnvelope.Parameters for SchActionCreateWire.
type CreateWireParams struct {
	StartX float64 `json:"start_x"`
	StartY float64 `json:"start_y"`
	EndX   float64 `json:"end_x"`
	EndY   float64 `json:"end_y"`
}

// CreateJunctionParams is SchEnvelope.Parameters for SchActionCreateJunction.
type CreateJunctionParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CreateLabelParams is SchEnvelope.Parameters for SchActionCreateLabel.
type CreateLabelParams struct {
	Text  string  `json:"text"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Angle float64 `json:"angle"`
}

// CreateNoConnectParams is SchEnvelope.Parameters for SchActionCreateNoConnect.
type CreateNoConnectParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CreateSymbolParams is SchEnvelope.Parameters for SchActionCreateSymbol.
// Mirrors schsession.CreateSymbolParams's field shape/JSON tags exactly.
type CreateSymbolParams struct {
	SymbolID  string  `json:"symbol_id"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle,omitempty"`
	Mirror    string  `json:"mirror,omitempty"`
	Unit      int     `json:"unit,omitempty"`
	Reference string  `json:"reference,omitempty"`
}

// SchEditObjectParams is SchEnvelope.Parameters for SchActionEditObject.
// Mirrors schsession.EditObjectParams's field shape/JSON tags exactly.
type SchEditObjectParams struct {
	Reference *string `json:"reference,omitempty"`
	Value     *string `json:"value,omitempty"`
	Footprint *string `json:"footprint,omitempty"`
	Datasheet *string `json:"datasheet,omitempty"`
	Text      *string `json:"text,omitempty"`
}

// SchAckFrame acknowledges an applied schematic command -- same reporting
// rationale as AckFrame.
type SchAckFrame struct {
	Type       string          `json:"type"` // "ACK"
	Seq        uint64          `json:"seq"`
	DocVersion uint64          `json:"doc_version"`
	Action     SchAction       `json:"action,omitempty"`
	TargetUUID string          `json:"target_uuid,omitempty"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
	// CommandID is the server-assigned schematic_commands row identity for
	// the command just applied -- see AckFrame's CommandID doc comment
	// (envelope.go), same rationale, mirrored for the schematic document.
	CommandID uint64 `json:"command_id,omitempty"`
}

// SchNackFrame rejects a schematic command; the client rolls back to its
// pre-gesture state, same NACK-reason contract as NackFrame.
type SchNackFrame struct {
	Type   string     `json:"type"` // "NACK"
	Seq    uint64     `json:"seq"`
	Reason NackReason `json:"reason"`
	Detail string     `json:"detail,omitempty"`
}

// SchPatchFrame broadcasts another session's applied schematic mutation to
// read-only observers.
type SchPatchFrame struct {
	Type       string          `json:"type"` // "PATCH"
	DocVersion uint64          `json:"doc_version"`
	Action     SchAction       `json:"action"`
	TargetUUID string          `json:"target_uuid"`
	Parameters json.RawMessage `json:"parameters"`
	// CommandID is the server-assigned schematic_commands row identity for
	// the single applied command this PATCH reports -- see AckFrame's
	// CommandID doc comment (envelope.go).
	CommandID uint64 `json:"command_id,omitempty"`
}

// SchResyncFrame tells the client to discard and rebuild its state from a
// fresh SCHEMATIC_LOAD.
type SchResyncFrame struct {
	Type       string `json:"type"` // "RESYNC"
	DocVersion uint64 `json:"doc_version"`
}

// SchSavedFrame confirms a verified, written schematic blob -- no Revision
// field (unlike SavedFrame): this slice keeps the single-current-blob model
// (migration 0007_schematic_session.sql's own comment), not a numbered
// revision history.
type SchSavedFrame struct {
	Type       string `json:"type"` // "SAVED"
	URI        string `json:"uri"`
	DocVersion uint64 `json:"doc_version"`
}
