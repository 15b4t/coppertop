package schsession

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// Action names mirror ws's schematic Action string values without
// importing that package (session/command.go's own established rationale
// for its own action consts, applied here).
const (
	ActionMoveSymbol   = "MOVE_SYMBOL"
	ActionRotateSymbol = "ROTATE_SYMBOL"
	ActionMirrorSymbol = "MIRROR_SYMBOL"
	ActionUndo         = "UNDO"
	ActionRedo         = "REDO"

	ActionCreateSymbol    = "CREATE_SYMBOL"
	ActionCreateWire      = "CREATE_WIRE"
	ActionCreateJunction  = "CREATE_JUNCTION"
	ActionCreateLabel     = "CREATE_LABEL"
	ActionCreateNoConnect = "CREATE_NO_CONNECT"
	ActionDeleteObject    = "DELETE_OBJECT"
	ActionEditObject      = "EDIT_OBJECT"
)

// Command is an applied mutation with a well-defined inverse -- identical
// contract to internal/session.Command (Apply always returns "the command
// that undoes what I just did"), duplicated rather than shared because it
// operates on this package's own Session, not internal/session's.
type Command interface {
	Apply(node kicad.Node) (inverse Command, err error)
	ActionName() string
}

// MoveCommand is the user-initiated form of MOVE_SYMBOL -- a symbol
// instance's (at ...) node has the identical x/y/angle shape as a
// footprint's own, so kicad.SetPosition/RestorePosition/AtPosition are
// reused verbatim (they operate generically on any node with an (at ...)
// child, despite session/command.go's footprint-scoped doc comments).
type MoveCommand struct {
	X, Y float64
}

// ActionName implements Command.
func (c MoveCommand) ActionName() string { return ActionMoveSymbol }

// Apply implements Command.
func (c MoveCommand) Apply(node kicad.Node) (Command, error) {
	prevX, prevY, err := kicad.SetPosition(node, c.X, c.Y)
	if err != nil {
		return nil, err
	}
	return restorePositionCommand{prevX: prevX, prevY: prevY}, nil
}

type restorePositionCommand struct {
	prevX, prevY string
}

func (c restorePositionCommand) ActionName() string { return ActionMoveSymbol }

func (c restorePositionCommand) Apply(node kicad.Node) (Command, error) {
	at := node.Child("at")
	if at.IsNil() || at.NumChildren() < 3 {
		return nil, errSymbolMissingAt
	}
	curX, curY := at.ChildAt(1).Raw(), at.ChildAt(2).Raw()
	if err := kicad.RestorePosition(node, c.prevX, c.prevY); err != nil {
		return nil, err
	}
	return restorePositionCommand{prevX: curX, prevY: curY}, nil
}

// RotateCommand is the user-initiated form of ROTATE_SYMBOL.
type RotateCommand struct {
	Angle float64
}

// ActionName implements Command.
func (c RotateCommand) ActionName() string { return ActionRotateSymbol }

// Apply implements Command.
func (c RotateCommand) Apply(node kicad.Node) (Command, error) {
	prevRaw, hadAngle, err := kicad.SetAngle(node, c.Angle)
	if err != nil {
		return nil, err
	}
	return restoreAngleCommand{prevRaw: prevRaw, hadAngle: hadAngle}, nil
}

type restoreAngleCommand struct {
	prevRaw  string
	hadAngle bool
}

func (c restoreAngleCommand) ActionName() string { return ActionRotateSymbol }

func (c restoreAngleCommand) Apply(node kicad.Node) (Command, error) {
	at := node.Child("at")
	if at.IsNil() || at.NumChildren() < 3 {
		return nil, errSymbolMissingAt
	}
	var curRaw string
	curHad := at.NumChildren()-1 >= 3
	if curHad {
		curRaw = at.ChildAt(3).Raw()
	}
	if err := kicad.RestoreAngle(node, c.prevRaw, c.hadAngle); err != nil {
		return nil, err
	}
	return restoreAngleCommand{prevRaw: curRaw, hadAngle: curHad}, nil
}

// MirrorCommand is the user-initiated form of MIRROR_SYMBOL -- real
// KiCad's own two independent mirror axes (kicad.SetMirror's doc comment).
// Axis is "x", "y", or "" (clear any existing mirror); real eeschema
// toggles the SAME axis off if pressed again, which this platform's own
// frontend UI implements by sending Axis: "" the second time (this
// Command itself just sets whatever Axis it's given, unconditionally).
type MirrorCommand struct {
	Axis string
}

// ActionName implements Command.
func (c MirrorCommand) ActionName() string { return ActionMirrorSymbol }

// Apply implements Command.
func (c MirrorCommand) Apply(node kicad.Node) (Command, error) {
	prevAxis, err := kicad.SetMirror(node, c.Axis)
	if err != nil {
		return nil, err
	}
	return MirrorCommand{Axis: prevAxis}, nil
}

// MirrorCommand.Apply's own inverse is another MirrorCommand -- no separate
// restore type needed, unlike Move/Rotate (an optional single-word child
// is simpler to fully re-derive than an optional numeric argument).
