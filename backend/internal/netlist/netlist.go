// Package netlist parses kicad-cli's own `sch export netlist --format
// kicadsexpr` output (Phase 3 slice 4, R-SCH-6) using internal/kicad's
// existing lossless S-expression lexer/parser/serializer completely
// unmodified (see docs/architecture/kicad-format-and-parsing.md's "The
// core guarantee: byte-exact round-trip") -- same discipline
// internal/schview already established for reading real KiCad output.
//
// This package does not generate a netlist itself (see
// docs/architecture/schematic-editor.md's "Netlist and ERC: delegated,
// not reimplemented": kicad-cli's own
// connectivity computation is authoritative, verified by construction
// rather than by re-implementing net-tracing logic and testing it against
// kicad-cli's output). It only extracts the two sections this platform's
// own UI and Slice 5's update-PCB-from-schematic sync actually need --
// Components (ref/value/footprint) and Nets (connectivity) -- not the full
// real shape (design/libparts/libraries sections are real and verified to
// exist, in netlist_test.go, but this package doesn't expose them: nothing
// in this project's own scope consumes a part's library definition or
// symbol-library file path independently of what schview.SymbolDefs
// already provides).
package netlist

import (
	"context"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// ParseSource parses raw kicad-cli netlist output into a lossless
// *kicad.Document. context.Background() is not assumed here (unlike
// footprintlib's own embedded-seed parse) -- a real invocation's output
// size scales with schematic complexity, so callers should still apply
// their own timeout the way schview.ParseSource's own callers do.
func ParseSource(ctx context.Context, src string) (*kicad.Document, error) {
	doc, err := kicad.ParseAs(ctx, src, kicad.RootExport)
	if err != nil {
		return nil, fmt.Errorf("netlist: %w", err)
	}
	return doc, nil
}

// Node is one `(node (ref "REF") (pin "N") (pinfunction "...") (pintype
// "..."))` entry of a net -- verified against a real kicad-cli invocation
// (backend/internal/batch/args.go's own OpSchExportNetlist doc comment).
type Node struct {
	Ref         string `json:"ref"`
	Pin         string `json:"pin"`
	PinFunction string `json:"pin_function,omitempty"`
	PinType     string `json:"pin_type,omitempty"`
}

// Net is one `(net (code "N") (name "...") (class "...") (node ...)...)`
// entry.
type Net struct {
	Code  string `json:"code"`
	Name  string `json:"name"`
	Class string `json:"class"`
	Nodes []Node `json:"nodes"`
}

// Component is one `(comp (ref "REF") (value "...") (footprint "...")
// ...)` entry -- the placed-symbol-instance facts Slice 5's
// update-PCB-from-schematic sync needs (forward-instantiate one
// CREATE_FOOTPRINT per component missing from the board).
type Component struct {
	Ref       string `json:"ref"`
	Value     string `json:"value"`
	Footprint string `json:"footprint,omitempty"`
}

// Netlist is this package's extracted view of one kicad-cli netlist
// export.
type Netlist struct {
	Components []Component `json:"components"`
	Nets       []Net       `json:"nets"`
}

// Extract walks a parsed netlist document (see ParseSource) and builds a
// Netlist.
func Extract(doc *kicad.Document) (*Netlist, error) {
	root := doc.Root()
	if root.Head() != "export" {
		return nil, fmt.Errorf("netlist: not a kicad-cli netlist export (head=%q)", root.Head())
	}

	nl := &Netlist{}
	if comps := root.Child("components"); !comps.IsNil() {
		for c := range comps.Children() {
			if c.Kind() == kicad.KindList && c.Head() == "comp" {
				nl.Components = append(nl.Components, parseComponent(c))
			}
		}
	}
	if nets := root.Child("nets"); !nets.IsNil() {
		for n := range nets.Children() {
			if n.Kind() == kicad.KindList && n.Head() == "net" {
				nl.Nets = append(nl.Nets, parseNet(n))
			}
		}
	}
	// A schematic with zero components/nets (e.g. a freshly created blank
	// one) never appends above, leaving these nil -- which encoding/json
	// marshals as `null`, not `[]`. Every caller (SchNetlistErcPanel.tsx,
	// App.tsx's Command Palette) reads .length unconditionally, matching
	// this project's own established convention (cmd/server/syncpcb.go's
	// identical ToAdd normalization) rather than pushing a nil-check onto
	// every consumer.
	if nl.Components == nil {
		nl.Components = []Component{}
	}
	if nl.Nets == nil {
		nl.Nets = []Net{}
	}
	return nl, nil
}

func parseComponent(n kicad.Node) Component {
	c := Component{}
	if ref := childValue(n, "ref"); ref != "" {
		c.Ref = ref
	}
	c.Value = childValue(n, "value")
	c.Footprint = childValue(n, "footprint")
	return c
}

func parseNet(n kicad.Node) Net {
	net := Net{}
	if c := n.Child("code"); !c.IsNil() && c.NumChildren() > 1 {
		net.Code = kicad.AtomValue(c.ChildAt(1))
	}
	if nm := n.Child("name"); !nm.IsNil() && nm.NumChildren() > 1 {
		net.Name = kicad.AtomValue(nm.ChildAt(1))
	}
	if cl := n.Child("class"); !cl.IsNil() && cl.NumChildren() > 1 {
		net.Class = kicad.AtomValue(cl.ChildAt(1))
	}
	for c := range n.Children() {
		if c.Kind() == kicad.KindList && c.Head() == "node" {
			net.Nodes = append(net.Nodes, parseNode(c))
		}
	}
	return net
}

func parseNode(n kicad.Node) Node {
	return Node{
		Ref:         childValue(n, "ref"),
		Pin:         childValue(n, "pin"),
		PinFunction: childValue(n, "pinfunction"),
		PinType:     childValue(n, "pintype"),
	}
}

// childValue returns n's own `(head "value")` child's value, or "" if
// absent -- a two-argument (head atom + one value) child list, the
// convention every field this package reads uses.
func childValue(n kicad.Node, head string) string {
	c := n.Child(head)
	if c.IsNil() || c.NumChildren() < 2 {
		return ""
	}
	return kicad.AtomValue(c.ChildAt(1))
}
