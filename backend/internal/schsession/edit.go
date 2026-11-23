package schsession

import (
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// EditObjectParams is the client-facing (and replay-facing) shape for
// EDIT_OBJECT -- one struct covering every currently-editable schematic
// type, same "stays type-agnostic" framing as internal/session's own
// EditObjectParams.
type EditObjectParams struct {
	// Reference/Value/Footprint/Datasheet apply to a symbol instance's own
	// (property "Name" ...) nodes.
	Reference *string `json:"reference,omitempty"`
	Value     *string `json:"value,omitempty"`
	Footprint *string `json:"footprint,omitempty"`
	Datasheet *string `json:"datasheet,omitempty"`
	// Text applies to a label's own text argument.
	Text *string `json:"text,omitempty"`
}

// EditObject edits an existing object's fields, generic over UUID.
func (s *Session) EditObject(targetUUID string, p EditObjectParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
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

// propertyEdit is one captured (property "Name" ...) value edit, and its
// captured-inverse counterpart -- same discipline as internal/session's
// fieldValue/fieldRaw for numeric fields, applied here to a property's own
// (already-quoted) string value.
type propertyEdit struct {
	name string
	raw  string // new value, already quoted via kicad.QuoteString
}

type editFieldsCommand struct {
	p EditObjectParams
}

func (c editFieldsCommand) ActionName() string { return ActionEditObject }

func (c editFieldsCommand) Apply(node kicad.Node) (Command, error) {
	switch node.Head() {
	case "symbol":
		var edits []propertyEdit
		if c.p.Reference != nil {
			edits = append(edits, propertyEdit{name: "Reference", raw: kicad.QuoteString(*c.p.Reference)})
		}
		if c.p.Value != nil {
			edits = append(edits, propertyEdit{name: "Value", raw: kicad.QuoteString(*c.p.Value)})
		}
		if c.p.Footprint != nil {
			edits = append(edits, propertyEdit{name: "Footprint", raw: kicad.QuoteString(*c.p.Footprint)})
		}
		if c.p.Datasheet != nil {
			edits = append(edits, propertyEdit{name: "Datasheet", raw: kicad.QuoteString(*c.p.Datasheet)})
		}
		if len(edits) == 0 {
			return nil, fmt.Errorf("schsession: EDIT_OBJECT on a symbol requires reference, value, footprint, and/or datasheet")
		}
		prev, err := applyPropertyEdits(node, edits)
		if err != nil {
			return nil, err
		}

		// A symbol instance's own (instances (project ... (path ...
		// (reference "...") (unit ...)))) block carries a SECOND copy of
		// the reference, alongside the top-level (property "Reference"
		// ...) applyPropertyEdits just changed -- real, verified fact
		// (complex_hierarchy.kicad_sch's own placed instances, e.g. line
		// 695's `(reference "P2")` inside `(path "/..." ...)`). A real
		// bug found via real kicad-cli verification (not this project's
		// own lenient parser): leaving these two out of sync makes
		// kicad-cli's own schematic loader refuse the file outright
		// ("Failed to load schematic", exit 3) -- this project's own
		// round-trip tests never caught it because they only check
		// byte-exactness, not real KiCad's own cross-field consistency
		// rules. Single-sheet-only scope (never formally decided as a recorded
		// product decision -- see docs/history/plan/phase_03.md's OQ-2) means
		// there is exactly one (project (path ...)) to update,
		// not the still-open multi-sheet-path question.
		var instPrev string
		var instChanged bool
		if c.p.Reference != nil {
			instPrev, instChanged = setInstanceReference(node, *c.p.Reference)
		}

		return restorePropertiesCommand{edits: prev, instanceRefPrev: instPrev, instanceRefChanged: instChanged}, nil

	case "label":
		if c.p.Text == nil {
			return nil, fmt.Errorf("schsession: EDIT_OBJECT on a label requires text")
		}
		prevRaw, err := kicad.SetTextValue(node, *c.p.Text)
		if err != nil {
			return nil, err
		}
		return restoreTextCommand{prevRaw: prevRaw}, nil

	default:
		return nil, fmt.Errorf("schsession: EDIT_OBJECT not supported for node kind %q", node.Head())
	}
}

// applyPropertyEdits sets each named (property "Name" "value" ...) node's
// value argument (ChildAt(2)) to its new already-quoted raw text, returning
// the previous raw text of each for an exact-restore inverse.
func applyPropertyEdits(sym kicad.Node, edits []propertyEdit) ([]propertyEdit, error) {
	prev := make([]propertyEdit, len(edits))
	for i, e := range edits {
		prop := findPropertyNode(sym, e.name)
		if prop.IsNil() || prop.NumChildren() < 3 {
			return nil, fmt.Errorf("schsession: symbol has no (property %q ...) node", e.name)
		}
		prev[i] = propertyEdit{name: e.name, raw: prop.ChildAt(2).Raw()}
		prop.ChildAt(2).SetRaw(e.raw)
	}
	return prev, nil
}

func findPropertyNode(sym kicad.Node, name string) kicad.Node {
	for c := range sym.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "property" || c.NumChildren() < 2 {
			continue
		}
		if kicad.AtomValue(c.ChildAt(1)) == name {
			return c
		}
	}
	return kicad.Node{}
}

// setInstanceReference sets sym's own (instances (project ... (path ...
// (reference "...") ...))) reference value to newRef, returning the
// previous already-quoted raw text and whether a node was actually found
// to edit (single-sheet-only scope: at most one (project (path ...))
// pair exists, per setInstanceReference's own caller doc comment).
func setInstanceReference(sym kicad.Node, newRef string) (prevRaw string, found bool) {
	inst := sym.Child("instances")
	if inst.IsNil() {
		return "", false
	}
	proj := inst.Child("project")
	if proj.IsNil() {
		return "", false
	}
	path := proj.Child("path")
	if path.IsNil() {
		return "", false
	}
	ref := path.Child("reference")
	if ref.IsNil() || ref.NumChildren() < 2 {
		return "", false
	}
	prevRaw = ref.ChildAt(1).Raw()
	ref.ChildAt(1).SetRaw(kicad.QuoteString(newRef))
	return prevRaw, true
}

// restoreInstanceReference sets the same node back to prevRaw exactly --
// the inverse counterpart of setInstanceReference, same
// capture-exact-raw-text-for-undo discipline as restorePositionCommand's
// own footprint/symbol position fields.
func restoreInstanceReference(sym kicad.Node, prevRaw string) {
	inst := sym.Child("instances")
	if inst.IsNil() {
		return
	}
	proj := inst.Child("project")
	if proj.IsNil() {
		return
	}
	path := proj.Child("path")
	if path.IsNil() {
		return
	}
	ref := path.Child("reference")
	if ref.IsNil() || ref.NumChildren() < 2 {
		return
	}
	ref.ChildAt(1).SetRaw(prevRaw)
}

type restorePropertiesCommand struct {
	edits              []propertyEdit
	instanceRefChanged bool
	instanceRefPrev    string
}

func (c restorePropertiesCommand) ActionName() string { return ActionEditObject }

func (c restorePropertiesCommand) Apply(node kicad.Node) (Command, error) {
	redo, err := applyPropertyEdits(node, c.edits)
	if err != nil {
		return nil, err
	}

	result := restorePropertiesCommand{edits: redo}
	if c.instanceRefChanged {
		var curRaw string
		if inst := node.Child("instances"); !inst.IsNil() {
			if proj := inst.Child("project"); !proj.IsNil() {
				if path := proj.Child("path"); !path.IsNil() {
					if ref := path.Child("reference"); !ref.IsNil() && ref.NumChildren() >= 2 {
						curRaw = ref.ChildAt(1).Raw()
					}
				}
			}
		}
		restoreInstanceReference(node, c.instanceRefPrev)
		result.instanceRefChanged = true
		result.instanceRefPrev = curRaw
	}
	return result, nil
}

type restoreTextCommand struct {
	prevRaw string
}

func (c restoreTextCommand) ActionName() string { return ActionEditObject }

func (c restoreTextCommand) Apply(node kicad.Node) (Command, error) {
	cur := node.ChildAt(1).Raw()
	if err := kicad.RestoreTextValue(node, c.prevRaw); err != nil {
		return nil, err
	}
	return restoreTextCommand{prevRaw: cur}, nil
}

// editObjectResultParams reads node's CURRENT field values back into an
// EditObjectParams-shaped response, for Undo/Redo reporting.
func editObjectResultParams(node kicad.Node) (json.RawMessage, error) {
	switch node.Head() {
	case "symbol":
		ref := readProperty(node, "Reference")
		val := readProperty(node, "Value")
		fp := readProperty(node, "Footprint")
		ds := readProperty(node, "Datasheet")
		return json.Marshal(EditObjectParams{Reference: &ref, Value: &val, Footprint: &fp, Datasheet: &ds})
	case "label":
		text := ""
		if node.NumChildren() >= 2 {
			text = kicad.AtomValue(node.ChildAt(1))
		}
		return json.Marshal(EditObjectParams{Text: &text})
	default:
		return nil, fmt.Errorf("schsession: EDIT_OBJECT result reporting not supported for node kind %q", node.Head())
	}
}
