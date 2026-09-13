package session

import (
	"strings"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/footprintlib"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
)

// footprintLibraryOnce lazily loads the hosted footprint library exactly
// once per process. footprintlib.New() only ever parses its own embedded
// seed data (no I/O, no network) -- verified deterministic and side-effect
// free by that package's own tests -- so a package-level singleton here is
// simpler than threading a *footprintlib.Library through every
// session.New/ws.SessionRouter/ProjectRegistry call site for what is,
// today, always the same one library.
var (
	footprintLibraryOnce sync.Once
	footprintLibrary     *footprintlib.Library
	footprintLibraryErr  error
)

func loadedFootprintLibrary() (*footprintlib.Library, error) {
	footprintLibraryOnce.Do(func() {
		footprintLibrary, footprintLibraryErr = footprintlib.New()
	})
	return footprintLibrary, footprintLibraryErr
}

// CreateFootprintParams is the client-facing (and replay-facing) shape for
// CREATE_FOOTPRINT (see docs/architecture/session-and-protocol.md, R-PCB-1). FootprintID is
// footprintlib's own stable "Library:Name" identity (R-LIB-1..4).
type CreateFootprintParams struct {
	FootprintID string  `json:"footprint_id"`
	X           float64 `json:"x"`
	Y           float64 `json:"y"`
	Angle       float64 `json:"angle"`
	// Layer is optional; "" defaults to "F.Cu". Any other value is refused
	// (ErrUnsupportedLayer) -- see that error's doc comment for why
	// back-side placement isn't supported by this first cut.
	Layer string `json:"layer"`
	// Reference is optional -- "" leaves the library file's own template
	// reference untouched (e.g. "R" for Resistor_SMD's own default), same
	// behavior this field's addition must not change for every existing
	// caller (the WS CREATE_FOOTPRINT path never sets this). A non-empty
	// value overwrites it, needed for Phase 3 slice 5's update-PCB-from-
	// schematic sync (cmd/server/syncpcb.go), which places a footprint
	// under the SAME reference designator its matching netlist component
	// already has -- without this, every synced footprint would keep the
	// library template's own generic reference, making reference-based
	// matching (this platform's own single-sheet-scope simplification for
	// Δ4's UUID-path question) useless the moment a second one landed.
	Reference string `json:"reference,omitempty"`
}

// CreateFootprint places a hosted-library footprint on the board under
// identity (the server-assigned UUID for the footprint's own top-level
// node) -- the live caller generates a fresh one via
// kicad.NewUUID(); replay instead passes the identity already recorded in
// session_commands, exactly the same discipline CreateSegment/CreateVia
// already follow (structural.go).
//
// Every sub-element inside the instantiated footprint (pads, fp_text,
// etc.) that carries its own identity node also gets a UUID/tstamp derived
// from identity here (restyleSubElementIdentities), not a random one --
// footprintlib.Instantiate deliberately assigns none of these itself (see
// that function's doc comment). Reusing the library file's own stored
// sub-element identities across every placement of the same footprint
// would silently collide UUID-is-identity's core guarantee
// (docs/architecture/session-and-protocol.md's "The object model: UUID is
// identity, `ref` is a label") the first time two instances of the same footprint landed on one
// board -- deriving from identity (unique per placement) avoids that the
// same way a fresh random UUID would, while also making replay
// reproduce the exact same sub-element UUIDs the original live call did
// (kicad.NewDeterministicUUID's own doc comment).
func (s *Session) CreateFootprint(identity string, p CreateFootprintParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	layer := p.Layer
	if layer == "" {
		layer = "F.Cu"
	}
	if layer != "F.Cu" {
		return ErrUnsupportedLayer
	}

	lib, err := loadedFootprintLibrary()
	if err != nil {
		return err
	}
	node, err := lib.Instantiate(s.Doc, p.FootprintID)
	if err != nil {
		return ErrUnknownFootprint
	}

	stripLibraryOnlyFields(node)
	setFootprintLayer(node, layer)
	if p.Reference != "" {
		setFootprintReference(node, p.Reference)
	}

	docStyle := kicad.DetectIdentityStyle(s.Doc.Root())
	restyleSubElementIdentities(node, identity)
	insertAfterLayer(node, s.Doc.NewIdentityNode(docStyle, identity))
	insertAfterLayer(node, s.Doc.NewAtNode(p.X, p.Y, p.Angle))

	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node
	s.recordAppearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// stripLibraryOnlyFields removes (version ...)/(generator ...)/(tedit ...)
// -- confirmed absent from every real placed footprint in this project's
// own corpus (backend/testdata/boards/medium.kicad_pcb: zero occurrences
// inside any footprint node), but present in the raw library file
// footprintlib.Instantiate returns (its own doc comment flags this as a
// wiring-step decision, not something it strips itself).
func stripLibraryOnlyFields(footprint kicad.Node) {
	var kept []kicad.Node
	for c := range footprint.Children() {
		if c.Kind() == kicad.KindList {
			switch c.Head() {
			case "version", "generator", "tedit":
				continue
			}
		}
		kept = append(kept, c)
	}
	footprint.SetChildren(kept)
}

// setFootprintLayer overwrites the footprint's (layer ...) node's value in
// place, preserving that node's existing quote style rather than
// hardcoding one -- every real library file already quotes it
// ((layer "F.Cu")), but this matches the same defensive convention
// identityChild-adjacent code in this package already follows rather than
// assuming.
func setFootprintLayer(footprint kicad.Node, layer string) {
	layerNode := footprint.Child("layer")
	if layerNode.IsNil() || layerNode.NumChildren() < 2 {
		return
	}
	raw := layer
	if isQuotedIdentityRaw(layerNode.ChildAt(1).Raw()) {
		raw = `"` + layer + `"`
	}
	layerNode.ChildAt(1).SetRaw(raw)
}

// setFootprintReference overwrites a placed footprint's own reference
// designator in place, preserving whichever real shape the library file
// already uses -- KiCad 9's own `(property "Reference" "R" ...)` or KiCad
// 7's `(fp_text reference "R" ...)` (both real, verified shapes;
// view.FootprintRefValue's own doc comment cites the same two forms for
// the read side). Silently does nothing if neither is found -- a library
// footprint missing this field entirely has never been observed in this
// project's own seed corpus, but this must not panic if it ever were.
func setFootprintReference(footprint kicad.Node, reference string) {
	for c := range footprint.Children() {
		if c.Kind() != kicad.KindList || c.NumChildren() < 3 {
			continue
		}
		switch c.Head() {
		case "property":
			if kicad.AtomValue(c.ChildAt(1)) == "Reference" {
				setQuotedLike(c.ChildAt(2), reference)
				return
			}
		case "fp_text":
			if kicad.AtomValue(c.ChildAt(1)) == "reference" {
				setQuotedLike(c.ChildAt(2), reference)
				return
			}
		}
	}
}

// setQuotedLike sets n's raw text to value, quoted or bare matching n's
// own existing quote style -- same discipline setFootprintLayer already
// establishes for a different field.
func setQuotedLike(n kicad.Node, value string) {
	raw := value
	if isQuotedIdentityRaw(n.Raw()) {
		raw = `"` + value + `"`
	}
	n.SetRaw(raw)
}

// insertAfterLayer inserts child immediately after the footprint's own
// (layer ...) node -- matching the real, verified order placed footprints
// use (backend/testdata/boards/medium.kicad_pcb: "(footprint ... (layer
// "F.Cu") (tstamp ...) (at ...) ...)"). Falls back to appending at the end
// if, somehow, no (layer ...) child exists (never observed in a real seed
// file, but this function shouldn't panic if it did).
func insertAfterLayer(footprint, child kicad.Node) {
	for i, c := range footprint.ChildrenIdx() {
		if c.Kind() == kicad.KindList && c.Head() == "layer" {
			kicad.InsertChildAt(footprint, child, i+1)
			return
		}
	}
	footprint.AppendChild(child)
}

// restyleSubElementIdentities gives every (uuid ...)/(tstamp ...) node
// found anywhere inside footprint (footprintlib.IdentityNodes) a stable
// identity derived from parentIdentity (the footprint's own, already
// server-assigned UUID) and that node's position in the walk --
// kicad.NewDeterministicUUID, not NewUUID -- so replaying the
// CREATE_FOOTPRINT command that produced this footprint regenerates the
// SAME sub-element UUIDs, not different ones (see NewDeterministicUUID's
// own doc comment for the reconstructRevision bug this fixes). Each node's
// own existing field name (uuid vs. tstamp) and quote style is preserved
// rather than forcing the document's style onto every sub-element -- real
// library files mix both per node (footprintlib's own doc comment), so a
// uniform document-wide style would be a guess this project's culture
// doesn't make.
func restyleSubElementIdentities(footprint kicad.Node, parentIdentity string) {
	for i, idNode := range footprintlib.IdentityNodes(footprint) {
		if idNode.NumChildren() < 2 {
			continue
		}
		newID := kicad.NewDeterministicUUID(parentIdentity, i)
		raw := newID
		if isQuotedIdentityRaw(idNode.ChildAt(1).Raw()) {
			raw = `"` + newID + `"`
		}
		idNode.ChildAt(1).SetRaw(raw)
	}
}

func isQuotedIdentityRaw(raw string) bool {
	return len(raw) >= 2 && strings.HasPrefix(raw, `"`) && strings.HasSuffix(raw, `"`)
}

// footprintFields reads back the fields a re-inserted footprint node needs
// to report itself the same way its original CREATE_FOOTPRINT request
// would have (createActionAndParams, structural.go) -- FootprintID from
// the node's own (already library-qualified) name atom, position/angle via
// the existing kicad.AtPosition, and layer via the same (layer ...) node
// setFootprintLayer writes.
func footprintFields(node kicad.Node) (CreateFootprintParams, error) {
	x, y, angle, err := kicad.AtPosition(node)
	if err != nil {
		return CreateFootprintParams{}, err
	}
	footprintID := ""
	if node.NumChildren() >= 2 {
		footprintID = strings.Trim(node.ChildAt(1).Raw(), `"`)
	}
	layer := "F.Cu"
	if layerNode := node.Child("layer"); !layerNode.IsNil() && layerNode.NumChildren() >= 2 {
		layer = strings.Trim(layerNode.ChildAt(1).Raw(), `"`)
	}
	ref, _ := view.FootprintRefValue(node)
	return CreateFootprintParams{FootprintID: footprintID, X: x, Y: y, Angle: angle, Layer: layer, Reference: ref}, nil
}
