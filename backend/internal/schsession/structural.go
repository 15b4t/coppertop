package schsession

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func parseFloatField(n kicad.Node) (float64, error) {
	return strconv.ParseFloat(kicad.AtomValue(n), 64)
}

func parseIntField(n kicad.Node) (int, error) {
	return strconv.Atoi(kicad.AtomValue(n))
}

// structuralOp is the inverse of a node insertion or removal -- identical
// shape/rationale to internal/session's own structuralOp.
type structuralOp struct {
	insert bool
	node   kicad.Node
	index  int
}

// NewUUID returns a fresh server-assigned identity for a CREATE_* action.
func NewUUID() string { return kicad.NewUUID() }

// CreateWireParams is the client-facing (and replay-facing) shape for
// CREATE_WIRE.
type CreateWireParams struct {
	StartX float64 `json:"start_x"`
	StartY float64 `json:"start_y"`
	EndX   float64 `json:"end_x"`
	EndY   float64 `json:"end_y"`
}

// CreateWire creates a new wire segment under identity.
func (s *Session) CreateWire(identity string, p CreateWireParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectSchematicIdentityStyle(s.Doc.Root())
	node := s.Doc.NewWire(p.StartX, p.StartY, p.EndX, p.EndY, identity, style)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateJunctionParams is the client-facing (and replay-facing) shape for
// CREATE_JUNCTION.
type CreateJunctionParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CreateJunction creates a new junction under identity.
func (s *Session) CreateJunction(identity string, p CreateJunctionParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectSchematicIdentityStyle(s.Doc.Root())
	node := s.Doc.NewJunction(p.X, p.Y, identity, style)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateLabelParams is the client-facing (and replay-facing) shape for
// CREATE_LABEL.
type CreateLabelParams struct {
	Text  string  `json:"text"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Angle float64 `json:"angle"`
}

// CreateLabel creates a new local net label under identity.
func (s *Session) CreateLabel(identity string, p CreateLabelParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectSchematicIdentityStyle(s.Doc.Root())
	node := s.Doc.NewLabel(p.Text, p.X, p.Y, p.Angle, identity, style)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateNoConnectParams is the client-facing (and replay-facing) shape for
// CREATE_NO_CONNECT.
type CreateNoConnectParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CreateNoConnect creates a new no-connect flag under identity.
func (s *Session) CreateNoConnect(identity string, p CreateNoConnectParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectSchematicIdentityStyle(s.Doc.Root())
	node := s.Doc.NewNoConnect(p.X, p.Y, identity, style)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateSymbolParams is the client-facing (and replay-facing) shape for
// CREATE_SYMBOL. SymbolID is symbollib's own stable "Library:Name"
// identity (R-LIB-5..9). Reference is optional -- "" auto-assigns the next
// available "<prefix><N>" designator (R-SCH-4); Unit defaults to 1 if 0
// (real files never place unit 0, which holds only shared graphics, never
// a placeable instance).
type CreateSymbolParams struct {
	SymbolID  string  `json:"symbol_id"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle,omitempty"`
	Mirror    string  `json:"mirror,omitempty"`
	Unit      int     `json:"unit,omitempty"`
	Reference string  `json:"reference,omitempty"`
}

// CreateSymbol places a hosted-library symbol on the schematic under
// identity (the placed instance's own server-assigned UUID). If this is
// the first placement of SymbolID in this document, its real graphics/pin
// definition is instantiated into the document's own `(lib_symbols ...)`
// cache first (Δ2: the embedded cache is authoritative) -- every
// subsequent placement of the same SymbolID reuses that one cached
// definition, matching real KiCad's own dedup-by-lib_id convention
// (verified: this project's own corpus never repeats a lib_symbols entry
// for the same lib_id even when a part is placed many times).
func (s *Session) CreateSymbol(identity string, p CreateSymbolParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	lib, err := loadedSymbolLibrary()
	if err != nil {
		return err
	}
	symDef, err := lib.Get(p.SymbolID)
	if err != nil {
		return ErrUnknownSymbol
	}

	unit := p.Unit
	if unit == 0 {
		unit = 1
	}
	reference := p.Reference
	if reference == "" {
		prefix := symDef.ReferencePrefix
		if prefix == "" {
			prefix = "U"
		}
		reference = s.nextReference(prefix)
	}

	if !hasLibSymbol(s.Doc.Root(), p.SymbolID) {
		libSymbols := ensureLibSymbols(s.Doc)
		defNode, err := lib.Instantiate(s.Doc, p.SymbolID)
		if err != nil {
			return ErrUnknownSymbol
		}
		defNode.SetLeading("\n    ")
		libSymbols.AppendChild(defNode)
	}

	var pins []kicad.SymbolPin
	for _, pin := range symDef.Def().Pins {
		if pin.Unit != 0 && pin.Unit != unit {
			continue
		}
		pins = append(pins, kicad.SymbolPin{Number: pin.Number, Identity: kicad.NewUUID()})
	}

	style := kicad.DetectSchematicIdentityStyle(s.Doc.Root())
	node := s.Doc.NewSymbolInstance(kicad.NewSymbolInstanceParams{
		LibID: p.SymbolID, X: p.X, Y: p.Y, Angle: p.Angle, Mirror: p.Mirror, Unit: unit,
		Reference: reference, Value: symDef.Name, Pins: pins, ProjectName: s.ProjectName,
		RootSheetUUID: s.rootSheetUUID(),
	}, identity, style)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// DeleteObject removes the node identified by targetUUID -- any indexed
// type (symbol/wire/junction/label/no_connect/text/sheet).
func (s *Session) DeleteObject(targetUUID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
	}

	index, ok := kicad.RemoveChild(s.Doc.Root(), node)
	if !ok {
		return ErrUnknownTarget
	}
	delete(s.Index, targetUUID)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, structural: &structuralOp{insert: true, node: node, index: index}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// applyStructuralLocked applies entry.structural and returns its reverse
// plus what to report -- identical rationale to internal/session's own
// applyStructuralLocked.
func (s *Session) applyStructuralLocked(entry undoEntry) (reverse undoEntry, action, targetUUID string, params json.RawMessage, err error) {
	st := entry.structural
	if st.insert {
		kicad.InsertChildAt(s.Doc.Root(), st.node, st.index)
		s.Index[entry.targetUUID] = st.node
		s.DocVersion++

		action, params, err = createActionAndParams(st.node)
		if err != nil {
			return undoEntry{}, "", "", nil, err
		}
		return undoEntry{targetUUID: entry.targetUUID, structural: &structuralOp{insert: false, node: st.node}},
			action, entry.targetUUID, params, nil
	}

	index, ok := kicad.RemoveChild(s.Doc.Root(), st.node)
	if !ok {
		return undoEntry{}, "", "", nil, ErrUnknownTarget
	}
	delete(s.Index, entry.targetUUID)
	s.DocVersion++

	return undoEntry{targetUUID: entry.targetUUID, structural: &structuralOp{insert: true, node: st.node, index: index}},
		ActionDeleteObject, entry.targetUUID, json.RawMessage("{}"), nil
}

// createActionAndParams reports a re-inserted node the same way its
// original CREATE_* request would have.
func createActionAndParams(node kicad.Node) (action string, params json.RawMessage, err error) {
	switch node.Head() {
	case "wire":
		x1, y1, x2, y2, err := wireEndpoints(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateWireParams{StartX: x1, StartY: y1, EndX: x2, EndY: y2})
		return ActionCreateWire, b, err
	case "junction":
		x, y, err := xyAt(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateJunctionParams{X: x, Y: y})
		return ActionCreateJunction, b, err
	case "label":
		x, y, angle, err := kicad.AtPosition(node)
		if err != nil {
			return "", nil, err
		}
		text := ""
		if node.NumChildren() >= 2 {
			text = kicad.AtomValue(node.ChildAt(1))
		}
		b, err := json.Marshal(CreateLabelParams{Text: text, X: x, Y: y, Angle: angle})
		return ActionCreateLabel, b, err
	case "no_connect":
		x, y, err := xyAt(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateNoConnectParams{X: x, Y: y})
		return ActionCreateNoConnect, b, err
	case "symbol":
		p, err := symbolFields(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(p)
		return ActionCreateSymbol, b, err
	default:
		return "", nil, fmt.Errorf("schsession: unsupported node kind %q for structural re-insertion", node.Head())
	}
}

func xyAt(node kicad.Node) (x, y float64, err error) {
	at := node.Child("at")
	if at.IsNil() || at.NumChildren() < 3 {
		return 0, 0, fmt.Errorf("schsession: %s missing (at x y)", node.Head())
	}
	x, y, _, err = kicad.AtPosition(node)
	return x, y, err
}

func wireEndpoints(node kicad.Node) (x1, y1, x2, y2 float64, err error) {
	pts := node.Child("pts")
	if pts.IsNil() {
		return 0, 0, 0, 0, fmt.Errorf("schsession: wire missing (pts ...)")
	}
	var xy []kicad.Node
	for c := range pts.Children() {
		if c.Kind() == kicad.KindList && c.Head() == "xy" {
			xy = append(xy, c)
		}
	}
	if len(xy) < 2 {
		return 0, 0, 0, 0, fmt.Errorf("schsession: wire has fewer than 2 points")
	}
	first, last := xy[0], xy[len(xy)-1]
	if first.NumChildren() < 3 || last.NumChildren() < 3 {
		return 0, 0, 0, 0, fmt.Errorf("schsession: wire (xy ...) missing x/y")
	}
	x1f, err := parseFloatField(first.ChildAt(1))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	y1f, err := parseFloatField(first.ChildAt(2))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	x2f, err := parseFloatField(last.ChildAt(1))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	y2f, err := parseFloatField(last.ChildAt(2))
	if err != nil {
		return 0, 0, 0, 0, err
	}
	return x1f, y1f, x2f, y2f, nil
}

func symbolFields(node kicad.Node) (CreateSymbolParams, error) {
	x, y, angle, err := kicad.AtPosition(node)
	if err != nil {
		return CreateSymbolParams{}, err
	}
	libID := ""
	if lib := node.Child("lib_id"); !lib.IsNil() && lib.NumChildren() >= 2 {
		libID = kicad.AtomValue(lib.ChildAt(1))
	}
	mirror := ""
	if m := node.Child("mirror"); !m.IsNil() && m.NumChildren() >= 2 {
		mirror = kicad.AtomValue(m.ChildAt(1))
	}
	unit := 1
	if u := node.Child("unit"); !u.IsNil() && u.NumChildren() >= 2 {
		if n, err := parseIntField(u.ChildAt(1)); err == nil {
			unit = n
		}
	}
	return CreateSymbolParams{
		SymbolID: libID, X: x, Y: y, Angle: angle, Mirror: mirror, Unit: unit,
		Reference: readProperty(node, "Reference"),
	}, nil
}
