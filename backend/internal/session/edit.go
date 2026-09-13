package session

import (
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// EditObjectParams is the client-facing (and replay-facing) shape for
// EDIT_OBJECT (see docs/architecture/session-and-protocol.md). Exactly one subset of fields applies
// depending on the target's actual node type -- kept generic ("stays
// type-agnostic... doesn't need per-type parameter shapes", per its own
// framing) by having one struct cover every currently-editable type rather
// than a discriminated union. Text is a *string (not a float) since
// gr_text's content isn't a number -- see editFieldsCommand.Apply's
// "gr_text" case.
type EditObjectParams struct {
	Width     *float64 `json:"width,omitempty"`
	Size      *float64 `json:"size,omitempty"`
	Drill     *float64 `json:"drill,omitempty"`
	Text      *string  `json:"text,omitempty"`
	Height    *float64 `json:"height,omitempty"`
	Thickness *float64 `json:"thickness,omitempty"`
	Clearance *float64 `json:"clearance,omitempty"`
}

// EditObject edits an existing object's fields, generic over UUID (any
// indexed node type, unlike Apply which is footprint-only). Locked
// footprints are refused the same way DeleteObject refuses them -- kept
// even though EDIT_OBJECT has no footprint-editable fields yet, so it's
// already correct once one is added.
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
	s.recordFieldOverlayLocked(node, inverse)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, cmd: inverse})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// fieldValue is one nested-node edit -- path is the sequence of child-list
// heads to descend (e.g. []string{"stroke", "width"} for a gr_line's
// width, or just []string{"width"} for a segment's own direct child,
// which SetNestedValue treats identically to the old direct-child-only
// SetSingleValue). argIndex selects which Children[i] of the found node to
// set -- almost always 1 (KiCad's single-value convention), except a
// (size H H) node's two identical arguments, which need argIndex 1 and 2
// set to the same height via two separate fieldValue entries.
type fieldValue struct {
	path     []string
	argIndex int
	value    float64
}

// fieldRaw is fieldValue's captured-inverse counterpart: the exact prior
// raw text, restored verbatim (never reformatted through float64) the same
// discipline restorePositionCommand uses for footprints.
type fieldRaw struct {
	path     []string
	argIndex int
	raw      string
}

// editFieldsCommand is the user-initiated form of EDIT_OBJECT. It
// determines which fields apply from the target node's own kind, matching
// createActionAndParams's dispatch-on-Head() pattern in structural.go.
type editFieldsCommand struct {
	p EditObjectParams
}

func (c editFieldsCommand) ActionName() string { return ActionEditObject }

func (c editFieldsCommand) Apply(node kicad.Node) (Command, error) {
	var edits []fieldValue
	var textEdit *string

	switch node.Head() {
	case "segment":
		if c.p.Width == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a segment requires width")
		}
		edits = []fieldValue{{path: []string{"width"}, argIndex: 1, value: *c.p.Width}}
	case "via":
		if c.p.Size == nil && c.p.Drill == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a via requires size and/or drill")
		}
		if c.p.Size != nil {
			edits = append(edits, fieldValue{path: []string{"size"}, argIndex: 1, value: *c.p.Size})
		}
		if c.p.Drill != nil {
			edits = append(edits, fieldValue{path: []string{"drill"}, argIndex: 1, value: *c.p.Drill})
		}
	case "gr_line":
		if c.p.Width == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a gr_line requires width")
		}
		edits = []fieldValue{{path: []string{"stroke", "width"}, argIndex: 1, value: *c.p.Width}}
	case "gr_text":
		if c.p.Text == nil && c.p.Height == nil && c.p.Thickness == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a gr_text requires text, height, and/or thickness")
		}
		if c.p.Height != nil {
			// (size H H): both arguments set to the same value -- KiCad's
			// square-font-size convention this platform's own NewText
			// already writes (kicad/create.go).
			edits = append(edits,
				fieldValue{path: []string{"effects", "font", "size"}, argIndex: 1, value: *c.p.Height},
				fieldValue{path: []string{"effects", "font", "size"}, argIndex: 2, value: *c.p.Height},
			)
		}
		if c.p.Thickness != nil {
			edits = append(edits, fieldValue{path: []string{"effects", "font", "thickness"}, argIndex: 1, value: *c.p.Thickness})
		}
		textEdit = c.p.Text
	case "zone":
		if c.p.Clearance == nil {
			return nil, fmt.Errorf("session: EDIT_OBJECT on a zone requires clearance")
		}
		edits = []fieldValue{{path: []string{"connect_pads", "clearance"}, argIndex: 1, value: *c.p.Clearance}}
	default:
		return nil, fmt.Errorf("session: EDIT_OBJECT not supported for node kind %q", node.Head())
	}

	prev := make([]fieldRaw, len(edits))
	for i, e := range edits {
		p, err := kicad.SetNestedValue(node, e.path, e.argIndex, e.value)
		if err != nil {
			return nil, err
		}
		prev[i] = fieldRaw{path: e.path, argIndex: e.argIndex, raw: p}
	}

	var prevText *string
	if textEdit != nil {
		p, err := kicad.SetTextValue(node, *textEdit)
		if err != nil {
			return nil, err
		}
		prevText = &p
	}

	return restoreFieldsCommand{fields: prev, text: prevText}, nil
}

// restoreFieldsCommand is the inverse of editFieldsCommand (and of itself,
// for redo): it restores each field's exact previous raw text rather than
// a reformatted float, the same discipline restorePositionCommand uses for
// footprints.
type restoreFieldsCommand struct {
	fields []fieldRaw
	text   *string // previous raw (already-quoted) text, if a text edit happened
}

func (c restoreFieldsCommand) ActionName() string { return ActionEditObject }

func (c restoreFieldsCommand) Apply(node kicad.Node) (Command, error) {
	redo := make([]fieldRaw, len(c.fields))
	for i, f := range c.fields {
		child, err := kicad.DescendPath(node, f.path)
		if err != nil {
			return nil, err
		}
		if child.NumChildren() <= f.argIndex {
			return nil, fmt.Errorf("session: %s has no argument %d along path %v", node.Head(), f.argIndex, f.path)
		}
		redo[i] = fieldRaw{path: f.path, argIndex: f.argIndex, raw: child.ChildAt(f.argIndex).Raw()}
		if err := kicad.RestoreNestedValue(node, f.path, f.argIndex, f.raw); err != nil {
			return nil, err
		}
	}

	var redoText *string
	if c.text != nil {
		if node.NumChildren() < 2 {
			return nil, fmt.Errorf("session: %s missing its text argument", node.Head())
		}
		cur := node.ChildAt(1).Raw()
		redoText = &cur
		if err := kicad.RestoreTextValue(node, *c.text); err != nil {
			return nil, err
		}
	}

	return restoreFieldsCommand{fields: redo, text: redoText}, nil
}

// editObjectResultParams reads node's CURRENT field values back into an
// EditObjectParams-shaped response, the EDIT_OBJECT counterpart to
// resultParams (used by Undo/Redo to report what a field-edit's inverse
// actually produced).
func editObjectResultParams(node kicad.Node) (json.RawMessage, error) {
	switch node.Head() {
	case "segment":
		_, _, _, _, width, _, _, err := kicad.SegmentFields(node, nil)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Width: &width})
	case "via":
		_, _, size, drill, _, _, _, err := kicad.ViaFields(node, nil)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Size: &size, Drill: &drill})
	case "gr_line":
		_, _, _, _, width, _, err := kicad.GraphicFields(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Width: &width})
	case "gr_text":
		text, _, _, _, _, height, thickness, err := kicad.TextFields(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Text: &text, Height: &height, Thickness: &thickness})
	case "zone":
		p, err := zoneFields(node)
		if err != nil {
			return nil, err
		}
		return json.Marshal(EditObjectParams{Clearance: &p.Clearance})
	default:
		return nil, fmt.Errorf("session: EDIT_OBJECT result reporting not supported for node kind %q", node.Head())
	}
}
