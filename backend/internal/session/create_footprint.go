package session

import (
	"strings"
	"sync"

	"github.com/15b4t/pcb_design_ai/backend/internal/footprintlib"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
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
// CREATE_FOOTPRINT (architecture Δ1, R-PCB-1). FootprintID is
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
}

// CreateFootprint places a hosted-library footprint on the board under
// identity (the server-assigned UUID for the footprint's own top-level
// node, architecture Δ1) -- the live caller generates a fresh one via
// kicad.NewUUID(); replay instead passes the identity already recorded in
// session_commands, exactly the same discipline CreateSegment/CreateVia
// already follow (structural.go).
//
// Every sub-element inside the instantiated footprint (pads, fp_text,
// etc.) that carries its own identity node also gets a freshly generated
// UUID/tstamp here -- footprintlib.Instantiate deliberately assigns none of
// these itself (see that function's doc comment); reusing the library
// file's own stored sub-element identities across every placement of the
// same footprint would silently collide UUID-is-identity's core guarantee
// (architecture §5.3) the first time two instances of the same footprint
// landed on one board.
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
	node, err := lib.Instantiate(p.FootprintID)
	if err != nil {
		return ErrUnknownFootprint
	}

	stripLibraryOnlyFields(node)
	setFootprintLayer(node, layer)

	docStyle := kicad.DetectIdentityStyle(s.Doc.Root)
	restyleSubElementIdentities(node)
	insertAfterLayer(node, kicad.NewIdentityNode(docStyle, identity))
	insertAfterLayer(node, kicad.NewAtNode(p.X, p.Y, p.Angle))

	kicad.AppendChild(s.Doc.Root, node)
	s.Index[identity] = node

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
func stripLibraryOnlyFields(footprint *kicad.Node) {
	kept := footprint.Children[:0:0]
	for _, c := range footprint.Children {
		if c.Kind == kicad.KindList {
			switch c.Head() {
			case "version", "generator", "tedit":
				continue
			}
		}
		kept = append(kept, c)
	}
	footprint.Children = kept
}

// setFootprintLayer overwrites the footprint's (layer ...) node's value in
// place, preserving that node's existing quote style rather than
// hardcoding one -- every real library file already quotes it
// ((layer "F.Cu")), but this matches the same defensive convention
// identityChild-adjacent code in this package already follows rather than
// assuming.
func setFootprintLayer(footprint *kicad.Node, layer string) {
	layerNode := footprint.Child("layer")
	if layerNode == nil || len(layerNode.Children) < 2 {
		return
	}
	raw := layer
	if isQuotedIdentityRaw(layerNode.Children[1].Raw) {
		raw = `"` + layer + `"`
	}
	layerNode.Children[1] = &kicad.Node{Kind: kicad.KindAtom, Raw: raw, Leading: layerNode.Children[1].Leading}
}

// insertAfterLayer inserts child immediately after the footprint's own
// (layer ...) node -- matching the real, verified order placed footprints
// use (backend/testdata/boards/medium.kicad_pcb: "(footprint ... (layer
// "F.Cu") (tstamp ...) (at ...) ...)"). Falls back to appending at the end
// if, somehow, no (layer ...) child exists (never observed in a real seed
// file, but this function shouldn't panic if it did).
func insertAfterLayer(footprint, child *kicad.Node) {
	for i, c := range footprint.Children {
		if c.Kind == kicad.KindList && c.Head() == "layer" {
			kicad.InsertChildAt(footprint, child, i+1)
			return
		}
	}
	kicad.AppendChild(footprint, child)
}

// restyleSubElementIdentities gives every (uuid ...)/(tstamp ...) node
// found anywhere inside footprint (footprintlib.IdentityNodes) a freshly
// generated identity, preserving each node's own existing field name
// (uuid vs. tstamp) and quote style rather than forcing the document's
// style onto every sub-element -- real library files mix both per node
// (footprintlib's own doc comment), so a uniform document-wide style would
// be a guess this project's culture doesn't make.
func restyleSubElementIdentities(footprint *kicad.Node) {
	for _, idNode := range footprintlib.IdentityNodes(footprint) {
		if len(idNode.Children) < 2 {
			continue
		}
		newID := kicad.NewUUID()
		raw := newID
		if isQuotedIdentityRaw(idNode.Children[1].Raw) {
			raw = `"` + newID + `"`
		}
		idNode.Children[1] = &kicad.Node{Kind: kicad.KindAtom, Raw: raw, Leading: idNode.Children[1].Leading}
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
func footprintFields(node *kicad.Node) (CreateFootprintParams, error) {
	x, y, angle, err := kicad.AtPosition(node)
	if err != nil {
		return CreateFootprintParams{}, err
	}
	footprintID := ""
	if len(node.Children) >= 2 {
		footprintID = strings.Trim(node.Children[1].Raw, `"`)
	}
	layer := "F.Cu"
	if layerNode := node.Child("layer"); layerNode != nil && len(layerNode.Children) >= 2 {
		layer = strings.Trim(layerNode.Children[1].Raw, `"`)
	}
	return CreateFootprintParams{FootprintID: footprintID, X: x, Y: y, Angle: angle, Layer: layer}, nil
}
