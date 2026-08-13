package session

import (
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// EditObjectParams is the client-facing (and replay-facing) shape for
// EDIT_OBJECT (architecture Δ1). Exactly one shape applies depending on the
// target's actual node type: Width for a segment, Size and/or Drill for a
// via -- kept generic ("stays type-agnostic... doesn't need per-type
// parameter shapes", per Δ1's own framing) by having the same struct cover
// every currently-editable type rather than a discriminated union.
type EditObjectParams struct {
	Width *float64 `json:"width,omitempty"`
	Size  *float64 `json:"size,omitempty"`
	Drill *float64 `json:"drill,omitempty"`
}

// EditObject edits an existing segment or via's fields, generic over UUID
// (any indexed node type, unlike Apply which is footprint-only). Locked
// footprints would be refused the same way DeleteObject refuses them, but
// EDIT_OBJECT has no footprint-editable fields yet, so that branch is
// currently unreachable -- kept for when it does.
func (s *Session) EditObject(targetUUID string, p EditObjectParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
	}
	if node.Head() == "footprint" && kicad.FootprintLocked(node) {
		return ErrLocked
	}

	inverse, err := editFieldsCommand{p: p}.Apply(node)
	if err != nil {
		return err
	}

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, cmd: inverse})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// fieldValue is one (child-list-name, value-to-set) pair -- the unit
// editFieldsCommand.Apply operates on.
type fieldValue struct {
	head  string
	value float64
}

// fieldRaw is one (child-list-name, exact-previous-raw-text) pair --
// restoreFieldsCommand's unit, kept separate from fieldValue because an
// inverse must restore the *exact* prior text (never a reformatted float),
// the same discipline restorePositionCommand uses for footprints.
type fieldRaw struct {
	head string
	raw  string
}

// editFieldsCommand is the user-initiated form of EDIT_OBJECT. It
// determines which fields apply from the target node's own kind, matching
// createActionAndParams's dispatch-on-Head() pattern in structural.go.
type editFieldsCommand struct {
	p EditObjectParams
}

func (c editFieldsCommand) ActionName() string { return ActionEditObject }

func (c editFieldsCommand) Apply(node *kicad.Node) (Command, error) {
	var edits []fieldValue
	switch node.Head() {
	case "segment":
		if c.p.Width == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a segment requires width")
		}
		edits = []fieldValue{{head: "width", value: *c.p.Width}}
	case "via":
		if c.p.Size == nil && c.p.Drill == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a via requires size and/or drill")
		}
		if c.p.Size != nil {
			edits = append(edits, fieldValue{head: "size", value: *c.p.Size})
		}
		if c.p.Drill != nil {
			edits = append(edits, fieldValue{head: "drill", value: *c.p.Drill})
		}
	default:
		return nil, fmt.Errorf("session: EDIT_OBJECT not supported for node kind %q", node.Head())
	}

	prev := make([]fieldRaw, len(edits))
	for i, e := range edits {
		p, err := kicad.SetSingleValue(node, e.head, e.value)
		if err != nil {
			return nil, err
		}
		prev[i] = fieldRaw{head: e.head, raw: p}
	}
	return restoreFieldsCommand{fields: prev}, nil
}

// restoreFieldsCommand is the inverse of editFieldsCommand (and of itself,
// for redo): it restores each field's exact previous raw text rather than
// a reformatted float, the same discipline restorePositionCommand uses for
// footprints.
type restoreFieldsCommand struct {
	fields []fieldRaw
}

func (c restoreFieldsCommand) ActionName() string { return ActionEditObject }

func (c restoreFieldsCommand) Apply(node *kicad.Node) (Command, error) {
	redo := make([]fieldRaw, len(c.fields))
	for i, f := range c.fields {
		child := node.Child(f.head)
		if child == nil || len(child.Children) < 2 {
			return nil, fmt.Errorf("session: %s has no (%s ...) node", node.Head(), f.head)
		}
		redo[i] = fieldRaw{head: f.head, raw: child.Children[1].Raw}
		if err := kicad.RestoreSingleValue(node, f.head, f.raw); err != nil {
			return nil, err
		}
	}
	return restoreFieldsCommand{fields: redo}, nil
}

// editObjectResultParams reads node's CURRENT field values back into an
// EditObjectParams-shaped response, the EDIT_OBJECT counterpart to
// resultParams (used by Undo/Redo to report what a field-edit's inverse
// actually produced).
func editObjectResultParams(node *kicad.Node) (json.RawMessage, error) {
	switch node.Head() {
	case "segment":
		_, _, _, _, width, _, _, err := kicad.SegmentFields(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Width: &width})
	case "via":
		_, _, size, drill, _, _, _, err := kicad.ViaFields(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Size: &size, Drill: &drill})
	default:
		return nil, fmt.Errorf("session: EDIT_OBJECT result reporting not supported for node kind %q", node.Head())
	}
}
