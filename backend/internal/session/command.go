package session

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// Action names mirror ws.Action's string values without importing that
// package (see package doc comment).
const (
	ActionMoveComponent   = "MOVE_COMPONENT"
	ActionRotateComponent = "ROTATE_COMPONENT"
	ActionFlipComponent   = "FLIP_COMPONENT"
	ActionUndo            = "UNDO"
	ActionRedo            = "REDO"

	// ActionCreateTrace/ActionCreateVia/ActionDeleteObject are Phase 2's
	// object lifecycle protocol (see docs/architecture/session-and-protocol.md). Unlike the Command
	// interface above (atom-level edits against an existing footprint),
	// these change the tree's shape -- see structural.go.
	ActionCreateTrace     = "CREATE_TRACE"
	ActionCreateVia       = "CREATE_VIA"
	ActionCreateFootprint = "CREATE_FOOTPRINT"
	ActionCreateZone      = "CREATE_ZONE"
	ActionCreateGraphic   = "CREATE_GRAPHIC"
	ActionCreateText      = "CREATE_TEXT"
	ActionDeleteObject    = "DELETE_OBJECT"
	ActionEditObject      = "EDIT_OBJECT"

	// ActionSetLocked toggles a footprint's own (locked ...) attribute (see
	// lock.go) -- the one mutation allowed regardless of the footprint's
	// current lock state.
	ActionSetLocked = "SET_LOCKED"

	// ActionDuplicateObject clones an existing object and offsets the copy
	// (see duplicate.go) -- a create-shaped action like CREATE_TRACE/
	// CREATE_VIA/etc, just sourced from an existing node instead of
	// client-sent geometry params.
	ActionDuplicateObject = "DUPLICATE_OBJECT"
)

// Command is an applied mutation with a well-defined inverse (see
// docs/architecture/session-and-protocol.md's "Mutation order is fixed, and
// the order matters"). Apply
// always returns "the command that undoes what I just did" -- applying a
// command's own inverse a second time produces the original command back,
// which is what lets a single Undo/Redo stack pair work symmetrically in
// both directions.
type Command interface {
	Apply(footprint kicad.Node) (inverse Command, err error)
	ActionName() string
}

// MoveCommand is the user-initiated form of MOVE_COMPONENT (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol").
type MoveCommand struct {
	X, Y float64
}

// ActionName implements Command.
func (c MoveCommand) ActionName() string { return ActionMoveComponent }

// Apply implements Command.
func (c MoveCommand) Apply(footprint kicad.Node) (Command, error) {
	prevX, prevY, err := kicad.SetPosition(footprint, c.X, c.Y)
	if err != nil {
		return nil, err
	}
	return restorePositionCommand{prevX: prevX, prevY: prevY}, nil
}

// restorePositionCommand is the inverse of MoveCommand (and of itself, for
// redo). It restores the exact previous raw text rather than a reformatted
// float, so undo reproduces the prior bytes exactly.
type restorePositionCommand struct {
	prevX, prevY string
}

func (c restorePositionCommand) ActionName() string { return ActionMoveComponent }

func (c restorePositionCommand) Apply(footprint kicad.Node) (Command, error) {
	at := footprint.Child("at")
	if at.IsNil() || at.NumChildren() < 3 {
		return nil, errFootprintMissingAt
	}
	curX, curY := at.ChildAt(1).Raw(), at.ChildAt(2).Raw()

	if err := kicad.RestorePosition(footprint, c.prevX, c.prevY); err != nil {
		return nil, err
	}
	return restorePositionCommand{prevX: curX, prevY: curY}, nil
}

// RotateCommand is the user-initiated form of ROTATE_COMPONENT (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol").
type RotateCommand struct {
	Angle float64
}

// ActionName implements Command.
func (c RotateCommand) ActionName() string { return ActionRotateComponent }

// Apply implements Command.
func (c RotateCommand) Apply(footprint kicad.Node) (Command, error) {
	prevRaw, hadAngle, err := kicad.SetAngle(footprint, c.Angle)
	if err != nil {
		return nil, err
	}
	return restoreAngleCommand{prevRaw: prevRaw, hadAngle: hadAngle}, nil
}

// restoreAngleCommand is the inverse of RotateCommand (and of itself).
type restoreAngleCommand struct {
	prevRaw  string
	hadAngle bool
}

func (c restoreAngleCommand) ActionName() string { return ActionRotateComponent }

func (c restoreAngleCommand) Apply(footprint kicad.Node) (Command, error) {
	at := footprint.Child("at")
	if at.IsNil() || at.NumChildren() < 3 {
		return nil, errFootprintMissingAt
	}
	var curRaw string
	curHad := at.NumChildren()-1 >= 3
	if curHad {
		curRaw = at.ChildAt(3).Raw()
	}

	if err := kicad.RestoreAngle(footprint, c.prevRaw, c.hadAngle); err != nil {
		return nil, err
	}
	return restoreAngleCommand{prevRaw: curRaw, hadAngle: curHad}, nil
}

// FlipCommand is the user-initiated form of FLIP_COMPONENT (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol"). It
// carries no parameters -- flip is always relative to the footprint's
// current side.
type FlipCommand struct{}

// ActionName implements Command.
func (c FlipCommand) ActionName() string { return ActionFlipComponent }

// Apply implements Command.
func (c FlipCommand) Apply(footprint kicad.Node) (Command, error) {
	edits, err := kicad.Flip(footprint)
	if err != nil {
		return nil, err
	}
	return restoreFlipCommand{edits: edits}, nil
}

// restoreFlipCommand is the inverse of FlipCommand (and of itself, for
// redo). kicad.RestoreFlipEdits already returns the edits that would redo
// what it just undid -- an exact-byte restore, not a reformatted
// recompute -- so this just wraps that rather than duplicating the
// per-field restore logic restorePositionCommand/restoreAngleCommand each
// have for their one field.
type restoreFlipCommand struct {
	edits []kicad.AtomEdit
}

func (c restoreFlipCommand) ActionName() string { return ActionFlipComponent }

func (c restoreFlipCommand) Apply(_ kicad.Node) (Command, error) {
	return restoreFlipCommand{edits: kicad.RestoreFlipEdits(c.edits)}, nil
}
