// Package schgen generates an initial schematic from an existing PCB's
// footprints and net assignments -- a one-time reverse-netlist bootstrap
// for a project that was created PCB-first (e.g. via a bare upload or
// internal/convert's cross-platform import) and has no schematic yet.
//
// This is deliberately NOT back-annotation: docs/history/plan/phase_03.md's D-3
// ("schematic -> PCB sync is one-way... back-annotation is deferred past
// this arc") governs reconciling an EXISTING schematic against PCB
// changes, which stays out of scope. Generate has no existing schematic to
// reconcile against -- there is nothing to diverge from, so none of D-3's
// deferred UUID-matching-under-hierarchy questions arise. Re-running
// Generate against a project that already has a schematic is refused by
// the caller (cmd/server), the same way handleCreateBlankSchematic already
// refuses a second blank schematic -- this package itself has no opinion
// on that policy, it only ever produces a new document from scratch.
package schgen

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/symbollib"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
)

// footprintLibraryToSymbol maps a real, verified KiCad standard footprint
// library prefix (the part of a footprint's own "Library:Name" id before
// the colon) to a real, hosted schematic symbol. Conservative by design,
// per this feature's own product decision (docs/architecture.md is the
// whole-system reference; this table is the concrete implementation of
// "conservative pattern-match + honest fallback"): only unambiguous,
// two-terminal device families, each verified two ways --
//
//   - the library prefix itself, against real corpus boards
//     (`grep -ohE '\(footprint "[A-Za-z_]+_(SMD|THT):' backend/testdata/boards/*.kicad_pcb`,
//     Track 0's corpus expansion, 2026-09-01/02) -- every prefix below was
//     seen on a real, permissively-licensed board, not guessed;
//   - the resolved symbol's own real pin numbers, against
//     internal/symbollib/seed/Device.kicad_sym directly (grepped, not
//     recalled): R, C, D, LED, and L all number their two pins "1"/"2".
//
// This gives a footprint-pad-number -> symbol-pin-number mapping of
// identity (pad "1" -> pin "1", pad "2" -> pin "2") for every entry here,
// which resolveSymbol double-checks by also requiring the footprint's own
// real pad COUNT to be exactly 2 -- a same-prefix footprint with more than
// two pads (e.g. a resistor network) is deliberately left unresolved
// rather than force-fit onto a two-pin symbol. Package_SO (a real, hosted
// footprint library, internal/footprintlib/seed/) is deliberately absent:
// "small-outline IC package" names hundreds of unrelated real chips with
// no safe generic symbol, unlike a two-terminal passive.
var footprintLibraryToSymbol = map[string]string{
	"Resistor_SMD":           "Device:R",
	"Resistor_THT":           "Device:R",
	"Capacitor_SMD":          "Device:C",
	"Capacitor_THT":          "Device:C",
	"Capacitor_Tantalum_SMD": "Device:C",
	"Diode_SMD":              "Device:D",
	"Diode_THT":              "Device:D",
	"LED_SMD":                "Device:LED",
	"Inductor_SMD":           "Device:L",
}

// PadInfo is one real PCB pad's number and net assignment -- nothing about
// PCB-space geometry, which is irrelevant once the part is placed fresh in
// schematic space.
type PadInfo struct {
	Number  string // real PCB pad number/name, e.g. "1", "A1"
	NetName string // "" if this pad has no net assignment (net code 0)
}

// FootprintInfo is one PCB footprint's data relevant to schematic
// generation.
type FootprintInfo struct {
	Ref       string
	Value     string
	LibraryID string // "Library:Name", e.g. "Resistor_SMD:R_0805_2012Metric"
	Pads      []PadInfo
}

// ExtractFootprints walks a PCB document's root for every top-level
// (footprint ...) node and returns its reference, value, library id, and
// pad list. Verified real shapes:
//   - ref/value: view.FootprintRefValue, the same real property/fp_text
//     convention every other footprint-reading code path in this project
//     already uses.
//   - library id: the footprint node's own name atom (kicad.AtomValue on
//     its second child) -- the same technique
//     internal/session/create_footprint.go's footprintFields uses for the
//     identical fact.
//   - pad net name: a real pad's own (net N "NAME") child already carries
//     the name as its own second argument -- verified directly against
//     backend/testdata/boards/medium.kicad_pcb, e.g.
//     `(net 23 "Net-(C53-Pad1)")` -- no NetTable cross-reference needed.
func ExtractFootprints(boardRoot kicad.Node) []FootprintInfo {
	var out []FootprintInfo
	for c := range boardRoot.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "footprint" {
			continue
		}
		ref, value := view.FootprintRefValue(c)
		if ref == "" {
			continue
		}
		pads := extractPads(c)
		if len(pads) == 0 {
			// A real electrical component always has at least one pad;
			// a footprint node with none (never observed in this
			// project's own corpus) is almost certainly non-electrical
			// (a fiducial/mounting-hole footprint some libraries model
			// this way) and has nothing for a schematic symbol to
			// connect, so it's excluded rather than generating a
			// pinless, meaningless symbol.
			continue
		}
		out = append(out, FootprintInfo{Ref: ref, Value: value, LibraryID: footprintLibraryID(c), Pads: pads})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out
}

func footprintLibraryID(fp kicad.Node) string {
	if fp.NumChildren() < 2 {
		return ""
	}
	return kicad.AtomValue(fp.ChildAt(1))
}

func extractPads(fp kicad.Node) []PadInfo {
	var out []PadInfo
	for c := range fp.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "pad" || c.NumChildren() < 2 {
			continue
		}
		number := kicad.AtomValue(c.ChildAt(1))
		if number == "" {
			// A real, empty pad number is KiCad's own convention for a
			// non-plated mechanical pad (np_thru_hole -- a screw/alignment
			// hole, no net, no electrical function) -- verified directly
			// against backend/testdata/boards/medium.kicad_pcb, e.g.
			// `(pad "" np_thru_hole circle locked ...)`. These have no
			// schematic pin to become and must not silently turn into one
			// with an empty, invalid pin number.
			continue
		}
		netName := ""
		if netNode := c.Child("net"); !netNode.IsNil() && netNode.NumChildren() >= 3 {
			netName = kicad.AtomValue(netNode.ChildAt(2))
		}
		out = append(out, PadInfo{Number: number, NetName: netName})
	}
	return out
}

// uniquePadNumbers returns pads' real pad numbers in first-seen order,
// de-duplicated. Real footprints can legitimately have multiple physical
// pads sharing one pad number (e.g. a large current/ground connection
// split across several copper pads for mechanical strength, all logically
// "pin 2") -- verified directly against medium.kicad_pcb. A generic
// placeholder symbol needs exactly one schematic pin per distinct
// electrical pin, not one per physical pad, or it would emit a symbol
// definition with two pins both numbered "2", which real KiCad rejects.
func uniquePadNumbers(pads []PadInfo) []string {
	seen := make(map[string]bool, len(pads))
	var out []string
	for _, p := range pads {
		if seen[p.Number] {
			continue
		}
		seen[p.Number] = true
		out = append(out, p.Number)
	}
	return out
}

// resolveSymbol decides which real schematic symbol (if any) a footprint's
// own library id confidently maps to. See footprintLibraryToSymbol's own
// doc comment for the verification behind both checks this makes.
func resolveSymbol(fp FootprintInfo) (symbolLibID string, ok bool) {
	prefix, _, found := strings.Cut(fp.LibraryID, ":")
	if !found {
		return "", false
	}
	symbolLibID, known := footprintLibraryToSymbol[prefix]
	if !known || len(fp.Pads) != 2 {
		return "", false
	}
	return symbolLibID, true
}

// Resolution records how one footprint's schematic symbol was determined
// -- the fidelity-report-equivalent this feature produces, matching
// cmd/server/import.go's buildFidelityReport discipline: state exactly
// what was resolved vs. generic, never leave it implicit.
type Resolution struct {
	Ref         string `json:"ref"`
	LibraryID   string `json:"library_id"`
	SymbolLibID string `json:"symbol_lib_id,omitempty"` // real resolved symbol; omitted if generic
	Resolved    bool   `json:"resolved"`
}

// Report is what Generate returns alongside the new document.
type Report struct {
	TotalFootprints int          `json:"total_footprints"`
	ResolvedCount   int          `json:"resolved_count"`
	GenericCount    int          `json:"generic_count"`
	NetsWired       int          `json:"nets_wired"`
	Resolutions     []Resolution `json:"resolutions"`
}

// localPin is one pin's number and LOCAL position/orientation (relative to
// its own symbol instance's origin, unrotated) -- enough to compute a
// world position and a real wire-stub direction once every generated
// instance is placed unrotated (see Generate's own doc comment for why no
// rotation/mirror transform is needed at all under that restriction).
// Angle follows the real, verified KiCad pin convention (confirmed against
// Device:R's own real pins): the pin's electrical connection point is at
// (X, Y); the visible pin line, and therefore the symbol body, is in the
// Angle direction from there (0=+X, 90=+Y, 180=-X, 270=-Y) -- so a wire
// extending the connection *outward*, away from the body, goes in the
// Angle+180 direction.
type localPin struct {
	Number string
	X, Y   float64
	Angle  float64
}

// outwardDirection returns the unit vector pointing away from a pin's own
// symbol body, given that pin's real Angle (localPin's own doc comment).
func outwardDirection(angleDegrees float64) (dx, dy float64) {
	rad := (angleDegrees + 180) * math.Pi / 180
	return math.Cos(rad), math.Sin(rad)
}

const (
	colSpacing = 25.4  // 1 inch between columns -- clears both a Device:R-sized (~2mm) and a generic placeholder (10.16mm) body with room to spare
	rowSpacing = 20.32 // 0.8 inch between rows -- clears the tallest generic placeholder this pass is likely to generate (a handful of pins) without measuring every one exactly, a deliberate simplification consistent with "no attempt at pretty routing"
	perRow     = 8
	wireStub   = 2.54 // one grid unit -- real KiCad connectivity requires a label to sit on an actual wire, not merely share a pin's bare coordinate (verified: a label placed directly on a pin with no wire was left real-ERC-flagged "not connected" on the vast majority of generated nets before this was added, bisected via a real kicad-cli ERC run, not assumed)
)

// Generate builds a new schematic document from a PCB board's current
// footprints and net assignments.
//
// Every generated symbol is placed unrotated (angle 0, no mirror) --
// a disclosed, deliberate simplification. No server-side pin
// world-position transform exists in this codebase (that math lives only
// client-side, frontend/src/engine/schematic/transform.ts, used for
// rendering already-placed real schematics) -- porting a general
// rotate+mirror transform to Go was judged more risk than this bootstrap
// feature's own value justifies, when restricting to unrotated placement
// makes a pin's world position exactly its local definition position plus
// the instance's own (x,y), with no transform needed at all, while still
// producing a fully correct, real, ERC-checkable schematic. A human
// reviewing the result can rearrange/rotate parts afterward with the
// ordinary schematic editor -- this feature already assumes that much,
// since it explicitly does not attempt pretty routing either (net
// connectivity is real labels sharing real net names, not routed wires).
func Generate(ctx context.Context, boardRoot kicad.Node, projectID string) (*kicad.Document, Report, error) {
	footprints := ExtractFootprints(boardRoot)

	doc, err := kicad.NewBlankSchematic(ctx)
	if err != nil {
		return nil, Report{}, fmt.Errorf("schgen: NewBlankSchematic: %w", err)
	}
	style := kicad.DetectSchematicIdentityStyle(doc.Root())
	rootUUID := rootSheetUUID(doc)

	lib, libErr := symbollib.New()

	report := Report{TotalFootprints: len(footprints)}
	netPositions := map[string][]localPin{} // net name -> every pin (world position + angle) sharing it
	genericIndex := 0

	for i, fp := range footprints {
		x := float64(i%perRow) * colSpacing
		y := float64(i/perRow) * rowSpacing

		symbolLibID, resolved := "", false
		if libErr == nil {
			if candidate, ok := resolveSymbol(fp); ok {
				if _, getErr := lib.Get(candidate); getErr == nil {
					symbolLibID, resolved = candidate, true
				}
			}
		}

		var pins []localPin
		var instancePins []kicad.SymbolPin

		if resolved {
			if !hasLibSymbol(doc.Root(), symbolLibID) {
				if defNode, instErr := lib.Instantiate(doc, symbolLibID); instErr == nil {
					defNode.SetLeading("\n    ")
					ensureLibSymbols(doc).AppendChild(defNode)
				} else {
					resolved = false // real instantiate failure -- fall through to generic below rather than reference a lib_id with no cached definition
				}
			}
		}
		if resolved {
			symDef, _ := lib.Get(symbolLibID)
			for _, p := range symDef.Def().Pins {
				if p.Unit != 0 && p.Unit != 1 {
					continue
				}
				pins = append(pins, localPin{Number: p.Number, X: p.X, Y: p.Y, Angle: p.Angle})
				instancePins = append(instancePins, kicad.SymbolPin{Number: p.Number, Identity: kicad.NewUUID()})
			}
		} else {
			genericIndex++
			symbolLibID = fmt.Sprintf("Generated:UNRESOLVED_%d", genericIndex)
			defNode, defPins := doc.NewGenericSymbolDefinition(symbolLibID, uniquePadNumbers(fp.Pads))
			defNode.SetLeading("\n    ")
			ensureLibSymbols(doc).AppendChild(defNode)
			for _, p := range defPins {
				// Angle 0: NewGenericSymbolDefinition always draws its pins
				// pointing +X (into the body, which sits to the right) --
				// see that function's own doc comment for the verified
				// convention this matches.
				pins = append(pins, localPin{Number: p.Number, X: p.X, Y: p.Y, Angle: 0})
				instancePins = append(instancePins, kicad.SymbolPin{Number: p.Number, Identity: kicad.NewUUID()})
			}
		}

		node := doc.NewSymbolInstance(kicad.NewSymbolInstanceParams{
			LibID: symbolLibID, X: x, Y: y, Angle: 0, Unit: 1,
			Reference: fp.Ref, Value: fp.Value, Footprint: fp.LibraryID,
			Pins: instancePins, ProjectName: projectID, RootSheetUUID: rootUUID,
		}, kicad.NewUUID(), style)
		kicad.AppendTopLevel(doc.Root(), node)

		report.Resolutions = append(report.Resolutions, Resolution{
			Ref: fp.Ref, LibraryID: fp.LibraryID, SymbolLibID: symbolLibID, Resolved: resolved,
		})
		if resolved {
			report.ResolvedCount++
		} else {
			report.GenericCount++
		}

		pinByNumber := make(map[string]localPin, len(pins))
		for _, p := range pins {
			pinByNumber[p.Number] = localPin{Number: p.Number, X: x + p.X, Y: y + p.Y, Angle: p.Angle}
		}
		// Real footprints can have multiple physical pads sharing one pad
		// number (uniquePadNumbers' own doc comment) -- each such pad maps
		// to the SAME single generated pin position, so track which
		// numbers this footprint already wired to avoid stacking identical
		// duplicate wires/labels at that one shared position.
		wired := make(map[string]bool, len(pins))
		for _, pad := range fp.Pads {
			if pad.NetName == "" || wired[pad.Number] {
				continue // unconnected on the board (left bare, not force-flagged no-connect -- that would assert something not actually known), or already wired via an earlier duplicate-numbered pad
			}
			world, ok := pinByNumber[pad.Number]
			if !ok {
				continue // pad number with no matching generated pin -- can't happen given uniquePadNumbers/defPins are built from the same list above, defensive only
			}
			wired[pad.Number] = true
			netPositions[pad.NetName] = append(netPositions[pad.NetName], world)
		}
	}

	// A label sharing a pin's bare coordinate, with no wire, is NOT
	// reliably recognized as connected by real KiCad ERC -- confirmed
	// directly (a real kicad-cli sch erc run against an earlier version of
	// this function's own output, without this stub, flagged the large
	// majority of generated nets "not connected"/"dangling", bisected down
	// to exactly this before this fix was added, not assumed from format
	// documentation). Each pin gets a short real wire, extending outward
	// from its own body (localPin.Angle, never guessed), with the net
	// label at the wire's far end -- the label's exact coordinate no
	// longer needs to coincide with the pin at all, only the wire's own
	// two endpoints matter for connectivity.
	for netName, positions := range netPositions {
		for _, pin := range positions {
			dx, dy := outwardDirection(pin.Angle)
			stubX, stubY := pin.X+dx*wireStub, pin.Y+dy*wireStub
			kicad.AppendTopLevel(doc.Root(), doc.NewWire(pin.X, pin.Y, stubX, stubY, kicad.NewUUID(), style))
			kicad.AppendTopLevel(doc.Root(), doc.NewLabel(netName, stubX, stubY, 0, kicad.NewUUID(), style))
		}
	}
	report.NetsWired = len(netPositions)

	return doc, report, nil
}

func rootSheetUUID(doc *kicad.Document) string {
	u := doc.Root().Child("uuid")
	if u.IsNil() || u.NumChildren() < 2 {
		return ""
	}
	return kicad.AtomValue(u.ChildAt(1))
}

// hasLibSymbol/ensureLibSymbols mirror internal/schsession's own
// unexported equivalents of the same name exactly (libsymbols.go) --
// duplicated rather than exported from schsession deliberately: this
// package builds a schematic document from scratch with no live Session
// at all, and schsession's own surface is Session/WS-shaped throughout, so
// reusing its internals would mean depending on a package this one has no
// other reason to import. The logic itself is small and already
// real-corpus-verified there; see that file's own doc comments for the
// verification behind the real insertion position.
func hasLibSymbol(root kicad.Node, id string) bool {
	libSymbols := root.Child("lib_symbols")
	if libSymbols.IsNil() {
		return false
	}
	for c := range libSymbols.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "symbol" || c.NumChildren() < 2 {
			continue
		}
		if kicad.AtomValue(c.ChildAt(1)) == id {
			return true
		}
	}
	return false
}

func ensureLibSymbols(doc *kicad.Document) kicad.Node {
	root := doc.Root()
	if existing := root.Child("lib_symbols"); !existing.IsNil() {
		return existing
	}
	node := doc.List("\n  ", doc.Atom("", "lib_symbols"))
	node.SetTrailing("\n  ")
	insertAfter := -1
	for i, c := range root.ChildrenIdx() {
		if c.Kind() != kicad.KindList {
			continue
		}
		switch c.Head() {
		case "version", "generator", "uuid", "paper", "title_block":
			insertAfter = i
		}
	}
	if insertAfter >= 0 {
		kicad.InsertChildAt(root, node, insertAfter+1)
	} else {
		kicad.InsertChildAt(root, node, 0)
	}
	return node
}
