package ws

import "encoding/json"

// Action is the closed set of mutation commands (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol (real action set, verified against code)").
type Action string

// The closed set of Action values.
const (
	ActionMoveComponent   Action = "MOVE_COMPONENT"
	ActionRotateComponent Action = "ROTATE_COMPONENT"
	ActionFlipComponent   Action = "FLIP_COMPONENT"
	ActionUndo            Action = "UNDO"
	ActionRedo            Action = "REDO"

	// ActionCreateTrace/ActionCreateVia/ActionDeleteObject are Phase 2's
	// object lifecycle protocol (see docs/architecture/session-and-protocol.md):
	// CREATE_TRACE/CREATE_VIA
	// carry no target_uuid on the request (the server assigns one and
	// reports it back in ACK's target_uuid); DELETE_OBJECT targets any
	// indexed object type by UUID, generically, like MOVE/ROTATE/FLIP but
	// with no type-specific parameters.
	ActionCreateTrace     Action = "CREATE_TRACE"
	ActionCreateVia       Action = "CREATE_VIA"
	ActionCreateFootprint Action = "CREATE_FOOTPRINT"
	ActionCreateZone      Action = "CREATE_ZONE"
	ActionCreateGraphic   Action = "CREATE_GRAPHIC"
	ActionCreateText      Action = "CREATE_TEXT"
	ActionDeleteObject    Action = "DELETE_OBJECT"
	ActionEditObject      Action = "EDIT_OBJECT"

	// ActionSetLocked toggles a footprint's own (locked ...) attribute --
	// the one mutation allowed regardless of the footprint's current lock
	// state (unlike EDIT_OBJECT/DELETE_OBJECT, which both refuse an already
	// locked footprint).
	ActionSetLocked Action = "SET_LOCKED"

	// ActionDuplicateObject clones an existing object (by uuid) and offsets
	// the copy -- carries no target_uuid on the request (like CREATE_*, the
	// server assigns one and reports it back in ACK's target_uuid).
	ActionDuplicateObject Action = "DUPLICATE_OBJECT"
)

// Envelope is every client -> server command frame (see
// docs/architecture/session-and-protocol.md's "The envelope, and the
// closed NACK set"). Every mutation
// carries seq and doc_version; there is no bare command frame. FenceToken
// (ISS-09) echoes back the token from the most recent LEASE frame the
// client received (LeaseFrame.FenceToken) -- omitted/zero from a client
// that predates this field, which applyLocked treats as "definitely not the
// current token" once any real handoff has ever happened on that project,
// same as any other genuinely stale value.
type Envelope struct {
	Seq        uint64          `json:"seq"`
	DocVersion uint64          `json:"doc_version"`
	Action     Action          `json:"action"`
	TargetUUID string          `json:"target_uuid,omitempty"`
	Parameters json.RawMessage `json:"parameters"`
	FenceToken uint64          `json:"fence_token,omitempty"`
}

// MoveComponentParams is Envelope.Parameters for ActionMoveComponent.
// Coordinates are float64 millimetres, snapped client-side from
// authoritative state (never from a float32 render buffer).
type MoveComponentParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// RotateComponentParams is Envelope.Parameters for ActionRotateComponent.
type RotateComponentParams struct {
	Angle float64 `json:"angle"`
}

// CreateTraceParams is Envelope.Parameters for ActionCreateTrace. Mirrors
// session.CreateSegmentParams's field shape/JSON tags exactly -- this type
// exists separately only so internal/ws doesn't need to import
// internal/session's params type for wire decoding (matching this
// package's existing pattern of not importing session's Command types
// either).
type CreateTraceParams struct {
	StartX float64 `json:"start_x"`
	StartY float64 `json:"start_y"`
	EndX   float64 `json:"end_x"`
	EndY   float64 `json:"end_y"`
	Width  float64 `json:"width"`
	Layer  string  `json:"layer"`
	Net    int     `json:"net"`
}

// CreateViaParams is Envelope.Parameters for ActionCreateVia.
type CreateViaParams struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Size   float64 `json:"size"`
	Drill  float64 `json:"drill"`
	Layer1 string  `json:"layer1"`
	Layer2 string  `json:"layer2"`
	Net    int     `json:"net"`
}

// CreateFootprintParams is Envelope.Parameters for ActionCreateFootprint.
// FootprintID names a footprint in the hosted library (footprintlib's own
// "Library:Name" identity, R-LIB-1). Layer is optional; "" defaults to
// "F.Cu" server-side -- back-side placement isn't supported by this first
// cut (session.ErrUnsupportedLayer).
type CreateFootprintParams struct {
	FootprintID string  `json:"footprint_id"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	Angle       float64 `json:"angle,omitempty"`
	Layer       string  `json:"layer,omitempty"`
}

// ZonePoint is one (x, y) vertex of a zone outline, wire shape.
type ZonePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CreateZoneParams is Envelope.Parameters for ActionCreateZone. See
// session.CreateZoneParams's doc comment for this first cut's scope
// (fill clears same-layer vias/segments only, not footprint pads).
type CreateZoneParams struct {
	Layer              string      `json:"layer"`
	Net                int         `json:"net"`
	NetName            string      `json:"net_name"`
	Outline            []ZonePoint `json:"outline"`
	ConnectPadsSolid   bool        `json:"connect_pads_solid"`
	Clearance          float64     `json:"clearance"`
	MinThickness       float64     `json:"min_thickness"`
	ThermalGap         float64     `json:"thermal_gap"`
	ThermalBridgeWidth float64     `json:"thermal_bridge_width"`
	MinIslandArea      float64     `json:"min_island_area"`
	HatchEdge          float64     `json:"hatch_edge"`
	Priority           int         `json:"priority"`
}

// CreateGraphicParams is Envelope.Parameters for ActionCreateGraphic (a
// board-level gr_line -- board outline editing on Edge.Cuts uses this same
// action).
type CreateGraphicParams struct {
	StartX float64 `json:"start_x"`
	StartY float64 `json:"start_y"`
	EndX   float64 `json:"end_x"`
	EndY   float64 `json:"end_y"`
	Width  float64 `json:"width"`
	Layer  string  `json:"layer"`
}

// CreateTextParams is Envelope.Parameters for ActionCreateText (a
// board-level gr_text, e.g. a silkscreen label).
type CreateTextParams struct {
	Text      string  `json:"text"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle,omitempty"`
	Layer     string  `json:"layer"`
	Height    float64 `json:"height"`
	Thickness float64 `json:"thickness"`
}

// EditObjectParams is Envelope.Parameters for ActionEditObject. Mirrors
// session.EditObjectParams's field shape/JSON tags exactly (see
// CreateTraceParams's doc comment for why this package keeps its own copy).
type EditObjectParams struct {
	Width     *float64 `json:"width,omitempty"`
	Size      *float64 `json:"size,omitempty"`
	Drill     *float64 `json:"drill,omitempty"`
	Text      *string  `json:"text,omitempty"`
	Height    *float64 `json:"height,omitempty"`
	Thickness *float64 `json:"thickness,omitempty"`
	Clearance *float64 `json:"clearance,omitempty"`
}

// SetLockedParams is Envelope.Parameters for ActionSetLocked. Mirrors
// session.SetLockedParams's field shape/JSON tags exactly (see
// CreateTraceParams's doc comment for why this package keeps its own copy).
type SetLockedParams struct {
	Locked bool `json:"locked"`
}

// DuplicateObjectParams is Envelope.Parameters for ActionDuplicateObject.
// Mirrors session.DuplicateObjectParams's field shape/JSON tags exactly.
type DuplicateObjectParams struct {
	SourceUUID string  `json:"source_uuid"`
	DX         float64 `json:"dx"`
	DY         float64 `json:"dy"`
}

// NackReason is the closed set of NACK reasons (see
// docs/architecture/session-and-protocol.md's "The envelope, and the
// closed NACK set"). Every value must have a defined client-side rollback.
type NackReason string

// The closed set of NackReason values.
const (
	NackNoWriteLease  NackReason = "no_write_lease"
	NackStaleVersion  NackReason = "stale_version"
	NackUnknownTarget NackReason = "unknown_target"
	NackInvalidParams NackReason = "invalid_params"
	NackRateLimited   NackReason = "rate_limited"
	NackLocked        NackReason = "locked"
)

// AckFrame acknowledges an applied command. Action/TargetUUID/
// Parameters are populated when the client has no other way to know what
// actually changed -- concretely, UNDO/REDO's own sender never applied
// anything optimistically (unlike MOVE/ROTATE/FLIP, which already know
// what they asked for), so it needs the server to report the resulting
// state the same way a PATCH would report it to an observer. Omitted
// (empty) for the idempotent-replay-of-an-already-applied-seq case, which
// has nothing new to report.
type AckFrame struct {
	Type       string          `json:"type"` // "ACK"
	Seq        uint64          `json:"seq"`
	DocVersion uint64          `json:"doc_version"`
	Action     Action          `json:"action,omitempty"`
	TargetUUID string          `json:"target_uuid,omitempty"`
	Parameters json.RawMessage `json:"parameters,omitempty"`
	// CommandID is the server-assigned session_commands row identity for
	// the command just applied (migration 0009_command_id.sql, ISS-01) --
	// the real per-project ordering/identity key, independent of Seq (a
	// per-connection, client-assigned counter that restarts at 1 on every
	// reconnect). Omitted for the idempotent-replay-of-an-already-applied-
	// seq case (Action is also empty there), which applied nothing new.
	CommandID uint64 `json:"command_id,omitempty"`
}

// NackFrame rejects a command; the client rolls back to its pre-drag
// transform.
type NackFrame struct {
	Type   string     `json:"type"` // "NACK"
	Seq    uint64     `json:"seq"`
	Reason NackReason `json:"reason"`
	Detail string     `json:"detail,omitempty"`
}

// PatchFrame broadcasts another session's applied mutation to read-only
// observers.
type PatchFrame struct {
	Type       string          `json:"type"` // "PATCH"
	DocVersion uint64          `json:"doc_version"`
	Action     Action          `json:"action"`
	TargetUUID string          `json:"target_uuid"`
	Parameters json.RawMessage `json:"parameters"`
	// CommandID is the server-assigned session_commands row identity for
	// the single applied command this PATCH reports -- see AckFrame's
	// CommandID doc comment.
	CommandID uint64 `json:"command_id,omitempty"`
}

// ResyncFrame tells the client to discard and rebuild its state from a fresh
// BOARD_LOAD.
type ResyncFrame struct {
	Type       string `json:"type"` // "RESYNC"
	DocVersion uint64 `json:"doc_version"`
}

// ErrorFrame reports a session-level failure.
type ErrorFrame struct {
	Type   string `json:"type"` // "ERROR"
	Code   string `json:"code"`
	Detail string `json:"detail"`
	Fatal  bool   `json:"fatal"`
}

// LeaseFrame reports write-lease state. FenceToken (ISS-09) is
// the current lease's monotonic fencing token, sent whenever WriteAccess is
// true so the client can echo it on every mutation it sends thereafter
// (Envelope.FenceToken) -- see store.LeaseInfo's doc comment for exactly
// when this value changes. It is meaningless (and omitted) when
// WriteAccess is false: a read-only connection never sends mutations, so it
// has nothing to echo.
type LeaseFrame struct {
	Type        string `json:"type"` // "LEASE"
	WriteAccess bool   `json:"write_access"`
	Holder      string `json:"holder,omitempty"`
	ExpiresAt   string `json:"expires_at,omitempty"`
	FenceToken  uint64 `json:"fence_token,omitempty"`
}

// SavedFrame confirms a verified, written revision (see
// docs/architecture/storage-and-revisions.md's "The core model:
// content-addressed blobs + event-sourced revisions").
type SavedFrame struct {
	Type       string `json:"type"` // "SAVED"
	Revision   int64  `json:"revision"`
	URI        string `json:"uri"`
	DocVersion uint64 `json:"doc_version"`
}
