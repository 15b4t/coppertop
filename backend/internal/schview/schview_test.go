package schview

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// testdataDir points at backend/testdata/schematics (real files, cited in
// backend/testdata/schematics/SOURCES.md).
func testdataDir(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "testdata", "schematics")
}

func readCorpus(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(testdataDir(t), name))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(b)
}

// TestParseSourceRoundTrip confirms the byte-exact round-trip guarantee
// (docs/history/plan/phase_01.md T-1's discipline) extends to real .kicad_sch
// files through internal/kicad's completely unmodified lexer/parser/
// serializer, once ParseSource's head-atom shim (documented on ParseSource
// itself) sidesteps the parser's "kicad_pcb"-only root check the way it
// used to be hardcoded, before it took a wantRoot parameter (kicad.Parse
// today). This is the central grammar-reuse claim underlying schview's
// existence, verified
// against real bytes rather than assumed.
//
// Auto-discovers every *.kicad_sch in testdata/schematics/ (mirroring
// internal/kicad/roundtrip_test.go's os.ReadDir approach for the PCB side)
// rather than a hardcoded file list, so this is a real blocking gate for
// S3-3 (docs/history/plan/phase_03.md) -- a new corpus file that fails to round-trip
// now fails this test automatically, instead of silently never being
// checked because nobody remembered to add its name to a list. Closes the
// gap docs/architecture.md Part I §1.3 (docs/architecture/schematic-editor.md
// in full) disclosed as real, outstanding work.
//
// No longer CI-skipped (corrected 2026-09-10, same reasoning as
// internal/kicad/roundtrip_test.go's identical correction): .gitignore now
// carves a small fixture subset back in specifically so CI can exercise
// it. The zero-files t.Fatal below still covers a real bug (a corpus
// directory that lost its files some other way).
func TestParseSourceRoundTrip(t *testing.T) {
	entries, err := os.ReadDir(testdataDir(t))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", testdataDir(t), err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".kicad_sch") {
			files = append(files, e.Name())
		}
	}
	if len(files) == 0 {
		t.Fatal("no *.kicad_sch files found in testdata/schematics/")
	}
	for _, name := range files {
		name := name
		t.Run(name, func(t *testing.T) {
			src := readCorpus(t, name)
			doc, err := ParseSource(context.Background(), src)
			if err != nil {
				t.Fatalf("ParseSource: %v", err)
			}
			if doc.Root().Head() != "kicad_sch" {
				t.Fatalf("root head = %q, want kicad_sch", doc.Root().Head())
			}
			out := kicad.Serialize(doc)
			if out != src {
				t.Fatalf("round-trip mismatch for %s: serialized output differs from original bytes", name)
			}
		})
	}
}

// TestParseSourceRejectsNonSchematic documents, rather than works around,
// the one real blocker this spike found in the board parser: it is not just
// "any s-expression file," it hardcodes the literal "kicad_pcb" head. A
// file that is neither .kicad_pcb nor .kicad_sch (once shimmed) still
// fails the same way. This is left as evidence for the spike report, not
// something this package should silently paper over.
func TestParseSourceRejectsGarbage(t *testing.T) {
	_, err := ParseSource(context.Background(), "(not_a_real_format 1 2 3)")
	if err == nil {
		t.Fatalf("expected an error for a non-kicad_sch source")
	}
}

func TestExtractArduinoUno(t *testing.T) {
	src := readCorpus(t, "Arduino_Uno.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if sch.Version != "20221206" {
		t.Errorf("Version = %q, want 20221206 (verified against the file's own (version ..) node)", sch.Version)
	}
	if sch.Generator != "eeschema" {
		t.Errorf("Generator = %q, want eeschema", sch.Generator)
	}

	// Counts independently verified with grep against the real file (see
	// the spike report); this is a single-sheet template, so it has no
	// (sheet ..) nodes at all.
	if len(sch.Symbols) != 9 {
		t.Errorf("len(Symbols) = %d, want 9", len(sch.Symbols))
	}
	if len(sch.Wires) != 37 {
		t.Errorf("len(Wires) = %d, want 37", len(sch.Wires))
	}
	if len(sch.Junctions) != 1 {
		t.Errorf("len(Junctions) = %d, want 1", len(sch.Junctions))
	}
	if len(sch.Sheets) != 0 {
		t.Errorf("len(Sheets) = %d, want 0 (single-sheet file)", len(sch.Sheets))
	}
	if len(sch.LibSymbolIDs) != 7 {
		t.Errorf("len(LibSymbolIDs) = %d, want 7", len(sch.LibSymbolIDs))
	}

	// Symbol library resolution's open question (see
	// docs/architecture/schematic-editor.md's "Symbol library resolution"),
	// answered for this real file: every placed
	// symbol's lib_id resolves against this same file's own embedded
	// (lib_symbols ..) cache -- no unresolved references, no external
	// sym-lib-table lookup needed just to render what's already saved.
	if len(sch.UnresolvedLibIDs) != 0 {
		t.Errorf("UnresolvedLibIDs = %v, want none (embedded lib_symbols cache should resolve every placement)", sch.UnresolvedLibIDs)
	}

	// A single-sheet file's top-level sheet_instances is just the root
	// page registry: one entry, path "/", page "1". No (project ..)
	// wrapper at this level (contrast with per-symbol/per-sheet instances
	// below, which do have one) -- see parseRootSheetInstances.
	if len(sch.RootSheetInstances) != 1 {
		t.Fatalf("len(RootSheetInstances) = %d, want 1", len(sch.RootSheetInstances))
	}
	if sch.RootSheetInstances[0].Path != "/" || sch.RootSheetInstances[0].Page != "1" {
		t.Errorf("RootSheetInstances[0] = %+v, want Path=/ Page=1", sch.RootSheetInstances[0])
	}

	// UUID is identity here too, same rule as PCB footprints (see
	// docs/architecture/session-and-protocol.md's "The object model: UUID
	// is identity, `ref` is a label"): every symbol must carry a real
	// (uuid ..), and every symbol's Reference must be non-empty for a
	// template file that is meant to be immediately usable.
	seen := map[string]bool{}
	for _, s := range sch.Symbols {
		if s.UUID == "" {
			t.Errorf("symbol %q has no uuid", s.LibID)
		}
		if seen[s.UUID] {
			t.Errorf("duplicate symbol uuid %q", s.UUID)
		}
		seen[s.UUID] = true
		if s.Reference == "" {
			t.Errorf("symbol %q (uuid %s) has no Reference property", s.LibID, s.UUID)
		}
	}
}

// TestExtractArduinoUnoAnnotations covers the three sheet-level node types
// added after the original spike (label, no_connect, free text), with
// counts independently grep-verified against the real file (`grep -c '^  (label '`
// etc. -- the leading two-space indent matters, since it's what
// distinguishes a sheet-level node from something nested inside a symbol
// definition).
func TestExtractArduinoUnoAnnotations(t *testing.T) {
	src := readCorpus(t, "Arduino_Uno.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if len(sch.Labels) != 26 {
		t.Errorf("len(Labels) = %d, want 26", len(sch.Labels))
	}
	if len(sch.NoConnects) != 1 {
		t.Errorf("len(NoConnects) = %d, want 1", len(sch.NoConnects))
	}
	if len(sch.Texts) != 1 {
		t.Errorf("len(Texts) = %d, want 1", len(sch.Texts))
	}
	for _, l := range sch.Labels {
		if l.UUID == "" {
			t.Errorf("label %q has no uuid", l.Text)
		}
	}
}

// TestExtractSymbolDefConnGeneric confirms real symbol-body graphics are
// extracted from a single-unit connector definition: 7 rectangles (6 pin
// stubs + 1 outline box) and 6 pins, all tagged unit 1 -- the real counts
// checked directly against Connector_Generic:Conn_01x06's own
// "Conn_01x06_1_1" sub-block in Arduino_Uno.kicad_sch (this def has no
// separate unit-0 sub-block at all, unlike a multi-unit part).
func TestExtractSymbolDefConnGeneric(t *testing.T) {
	src := readCorpus(t, "Arduino_Uno.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	def, ok := sch.SymbolDefs["Connector_Generic:Conn_01x06"]
	if !ok {
		t.Fatalf("missing SymbolDefs entry for Connector_Generic:Conn_01x06")
	}
	if len(def.Rectangles) != 7 {
		t.Errorf("len(Rectangles) = %d, want 7", len(def.Rectangles))
	}
	if len(def.Pins) != 6 {
		t.Errorf("len(Pins) = %d, want 6", len(def.Pins))
	}
	if len(def.Circles) != 0 || len(def.Polylines) != 0 {
		t.Errorf("expected no circles/polylines on a connector def, got %d/%d", len(def.Circles), len(def.Polylines))
	}
	for _, r := range def.Rectangles {
		if r.Unit != 1 {
			t.Errorf("rectangle unit = %d, want 1 (this def has no separate unit-0 sub-block)", r.Unit)
		}
	}
	for _, p := range def.Pins {
		if p.Unit != 1 {
			t.Errorf("pin unit = %d, want 1", p.Unit)
		}
		if p.ElectricalType != "passive" {
			t.Errorf("pin %q electrical type = %q, want passive", p.Number, p.ElectricalType)
		}
		if p.GraphicStyle != "line" {
			t.Errorf("pin %q graphic style = %q, want line", p.Number, p.GraphicStyle)
		}
		if p.Name == "" || p.Number == "" {
			t.Errorf("pin missing name/number: %+v", p)
		}
	}
}

// TestExtractSymbolDefVCCUnitZeroShared confirms the multi-unit "unit 0 is
// shared graphics" mechanism (SymbolDef's own doc comment) against a real
// power-symbol definition: complex_hierarchy_schlib:VCC nests a "VCC_0_1"
// sub-block (1 polyline + 1 circle, the body/flag shape drawn regardless of
// which unit is placed) and a separate "VCC_1_1" sub-block (the pin) --
// confirmed directly against the real file, not assumed from the general
// KiCad multi-unit convention.
func TestExtractSymbolDefVCCUnitZeroShared(t *testing.T) {
	src := readCorpus(t, "complex_hierarchy.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	def, ok := sch.SymbolDefs["complex_hierarchy_schlib:VCC"]
	if !ok {
		t.Fatalf("missing SymbolDefs entry for complex_hierarchy_schlib:VCC")
	}
	if len(def.Polylines) != 1 || def.Polylines[0].Unit != 0 {
		t.Errorf("Polylines = %+v, want exactly one, unit 0", def.Polylines)
	}
	if len(def.Circles) != 1 || def.Circles[0].Unit != 0 {
		t.Errorf("Circles = %+v, want exactly one, unit 0", def.Circles)
	}
	if len(def.Pins) != 1 || def.Pins[0].Unit != 1 {
		t.Fatalf("Pins = %+v, want exactly one, unit 1", def.Pins)
	}
	if def.Pins[0].ElectricalType != "power_in" {
		t.Errorf("pin electrical type = %q, want power_in", def.Pins[0].ElectricalType)
	}
}

func TestExtractComplexHierarchy(t *testing.T) {
	src := readCorpus(t, "complex_hierarchy.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if len(sch.Symbols) != 27 {
		t.Errorf("len(Symbols) = %d, want 27", len(sch.Symbols))
	}
	if len(sch.Wires) != 44 {
		t.Errorf("len(Wires) = %d, want 44", len(sch.Wires))
	}
	if len(sch.UnresolvedLibIDs) != 0 {
		t.Errorf("UnresolvedLibIDs = %v, want none", sch.UnresolvedLibIDs)
	}

	// The real find for the schematic->PCB sync's UUID-path question (see
	// docs/architecture/schematic-editor.md's "Schematic → PCB sync:
	// forward-instantiation only"): this root file
	// instantiates the SAME child sheet file (ampli_ht.kicad_sch) twice,
	// as two distinct (sheet ..) nodes with two distinct sheet UUIDs.
	if len(sch.Sheets) != 2 {
		t.Fatalf("len(Sheets) = %d, want 2", len(sch.Sheets))
	}
	byName := map[string]Sheet{}
	for _, s := range sch.Sheets {
		byName[s.Name] = s
	}
	vert, ok := byName["ampli_ht_vertical"]
	if !ok {
		t.Fatalf("missing sheet %q", "ampli_ht_vertical")
	}
	horiz, ok := byName["ampli_ht_horizontal"]
	if !ok {
		t.Fatalf("missing sheet %q", "ampli_ht_horizontal")
	}
	if vert.File != "ampli_ht.kicad_sch" || horiz.File != "ampli_ht.kicad_sch" {
		t.Errorf("expected both sheets to reference ampli_ht.kicad_sch, got %q and %q", vert.File, horiz.File)
	}
	if vert.UUID == horiz.UUID {
		t.Errorf("the two sheet instances must have distinct UUIDs, both got %q", vert.UUID)
	}

	// Each sheet's own (instances (project .. (path "/<root-uuid>"
	// (page ..)))) records which page of the PARENT project it renders
	// as -- confirming the UUID-path format is "/" plus a chain of sheet
	// UUIDs rooted at the top schematic's own (uuid ..).
	if len(vert.Instances) != 1 || vert.Instances[0].Path != "/"+sch.UUID || vert.Instances[0].Page != "2" {
		t.Errorf("ampli_ht_vertical.Instances = %+v, want one entry at /%s page 2", vert.Instances, sch.UUID)
	}
	if len(horiz.Instances) != 1 || horiz.Instances[0].Path != "/"+sch.UUID || horiz.Instances[0].Page != "3" {
		t.Errorf("ampli_ht_horizontal.Instances = %+v, want one entry at /%s page 3", horiz.Instances, sch.UUID)
	}

	// Root-level sheet_instances still only describes THIS file's own
	// page (page 1) -- it does not enumerate the child sheets' pages.
	if len(sch.RootSheetInstances) != 1 || sch.RootSheetInstances[0].Path != "/" || sch.RootSheetInstances[0].Page != "1" {
		t.Errorf("RootSheetInstances = %+v, want one entry / page 1", sch.RootSheetInstances)
	}
}

// TestExtractAmpliHtSharedInstancePaths is the sharpest confirmation of
// docs/architecture/schematic-editor.md's "Schematic → PCB sync:
// forward-instantiation only" open question: a symbol placed in a sheet
// file that itself gets instantiated twice (see
// TestExtractComplexHierarchy) does NOT get duplicated on disk. It exists
// once, with one uuid, in ampli_ht.kicad_sch -- and carries TWO entries in
// its own (instances (project ..)) block, one per parent sheet placement,
// each with a different resolved (reference ..). That is the real
// mechanism by which "the same symbol placed twice in a hierarchical
// design maps to two distinct references" -- not two symbol nodes, one
// symbol node with two instance paths.
func TestExtractAmpliHtSharedInstancePaths(t *testing.T) {
	src := readCorpus(t, "ampli_ht.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if len(sch.Symbols) != 46 {
		t.Errorf("len(Symbols) = %d, want 46", len(sch.Symbols))
	}
	if len(sch.Wires) != 81 {
		t.Errorf("len(Wires) = %d, want 81", len(sch.Wires))
	}
	if len(sch.UnresolvedLibIDs) != 0 {
		t.Errorf("UnresolvedLibIDs = %v, want none", sch.UnresolvedLibIDs)
	}

	var pot *Symbol
	for i := range sch.Symbols {
		if sch.Symbols[i].UUID == "00000000-0000-0000-0000-00004b3a1357" {
			pot = &sch.Symbols[i]
			break
		}
	}
	if pot == nil {
		t.Fatalf("expected to find the shared POT symbol by its known uuid")
		return // unreachable; keeps staticcheck's SA5011 from flagging the derefs below
	}
	if pot.LibID != "complex_hierarchy_schlib:POT" {
		t.Errorf("LibID = %q, want complex_hierarchy_schlib:POT", pot.LibID)
	}
	if len(pot.Instances) != 2 {
		t.Fatalf("len(Instances) = %d, want 2 (one per parent sheet placement)", len(pot.Instances))
	}
	refs := map[string]bool{}
	for _, inst := range pot.Instances {
		refs[inst.Reference] = true
		if inst.Project != "complex_hierarchy" {
			t.Errorf("instance project = %q, want complex_hierarchy", inst.Project)
		}
	}
	if !refs["RV1"] || !refs["RV2"] {
		t.Errorf("instance references = %v, want RV1 and RV2", refs)
	}
}

// TestWriteSVGProducesNonEmptyOutput proves the extracted data is usable
// end-to-end for a real render, not just structurally present -- this
// spike's "render one real file faithfully" bar
// (docs/history/plan/phase_02.md §2.4's schematic-format-spike bullet), even
// though the deliverable format
// here is a plain SVG dump rather than a production PixiJS view.
func TestWriteSVGProducesNonEmptyOutput(t *testing.T) {
	src := readCorpus(t, "Arduino_Uno.kicad_sch")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	var buf []byte
	w := &sliceWriter{buf: &buf}
	if err := WriteSVG(w, sch, "Arduino_Uno"); err != nil {
		t.Fatalf("WriteSVG: %v", err)
	}
	out := string(buf)
	if len(out) < 100 {
		t.Fatalf("SVG output suspiciously short: %d bytes", len(out))
	}
	wantSubstrings := []string{"<svg", "</svg>", "<line", "<circle"}
	for _, want := range wantSubstrings {
		if !strings.Contains(out, want) {
			t.Errorf("SVG output missing %q", want)
		}
	}
}

// TestJSONRoundTripPreservesDistinctFields guards against a real mistake
// this package's own JSON tags could reintroduce: a struct tag written as
// `X, Y float64 `json:"x"“ compiles fine but silently gives both fields
// the identical tag, so Y clobbers X on marshal. This test marshals a
// Schematic with deliberately distinct X/Y (and X1/Y1/X2/Y2, CX/CY) values
// on every affected type and confirms round-tripping through JSON preserves
// each one separately, not collapsed onto a shared key.
func TestJSONRoundTripPreservesDistinctFields(t *testing.T) {
	sch := &Schematic{
		Symbols:    []Symbol{{UUID: "s1", X: 1, Y: 2}},
		Wires:      []Wire{{UUID: "w1", X1: 1, Y1: 2, X2: 3, Y2: 4}},
		Junctions:  []Junction{{UUID: "j1", X: 1, Y: 2}},
		Sheets:     []Sheet{{UUID: "sh1", X: 1, Y: 2, W: 3, H: 4}},
		Labels:     []Label{{UUID: "l1", X: 1, Y: 2}},
		NoConnects: []NoConnect{{UUID: "n1", X: 1, Y: 2}},
		Texts:      []Text{{UUID: "t1", X: 1, Y: 2}},
		SymbolDefs: map[string]*SymbolDef{
			"lib:Part": {
				LibID:      "lib:Part",
				Rectangles: []Rectangle{{X1: 1, Y1: 2, X2: 3, Y2: 4}},
				Circles:    []Circle{{CX: 1, CY: 2, R: 3}},
				Polylines:  []Polyline{{Points: []Point{{X: 1, Y: 2}, {X: 3, Y: 4}}}},
				Pins:       []Pin{{X: 1, Y: 2, Angle: 3, Name: "1", Number: "1"}},
			},
		},
	}

	data, err := json.Marshal(sch)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got Schematic
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if got.Symbols[0].X != 1 || got.Symbols[0].Y != 2 {
		t.Errorf("Symbol X/Y = %v/%v, want 1/2", got.Symbols[0].X, got.Symbols[0].Y)
	}
	if got.Wires[0].X1 != 1 || got.Wires[0].Y1 != 2 || got.Wires[0].X2 != 3 || got.Wires[0].Y2 != 4 {
		t.Errorf("Wire coords = %+v, want X1=1 Y1=2 X2=3 Y2=4", got.Wires[0])
	}
	if got.Sheets[0].X != 1 || got.Sheets[0].Y != 2 || got.Sheets[0].W != 3 || got.Sheets[0].H != 4 {
		t.Errorf("Sheet coords = %+v, want X=1 Y=2 W=3 H=4", got.Sheets[0])
	}
	def := got.SymbolDefs["lib:Part"]
	if def.Rectangles[0].X1 != 1 || def.Rectangles[0].Y1 != 2 || def.Rectangles[0].X2 != 3 || def.Rectangles[0].Y2 != 4 {
		t.Errorf("Rectangle coords = %+v, want X1=1 Y1=2 X2=3 Y2=4", def.Rectangles[0])
	}
	if def.Circles[0].CX != 1 || def.Circles[0].CY != 2 || def.Circles[0].R != 3 {
		t.Errorf("Circle coords = %+v, want CX=1 CY=2 R=3", def.Circles[0])
	}
	if len(def.Polylines[0].Points) != 2 || def.Polylines[0].Points[1].X != 3 || def.Polylines[0].Points[1].Y != 4 {
		t.Errorf("Polyline points = %+v, want [{1 2} {3 4}]", def.Polylines[0].Points)
	}
	if def.Pins[0].X != 1 || def.Pins[0].Y != 2 || def.Pins[0].Angle != 3 {
		t.Errorf("Pin coords = %+v, want X=1 Y=2 Angle=3", def.Pins[0])
	}
}

// TestExtract_QuotedUUIDsAreUnquoted is a regression test for a real bug
// found during Phase 3 slice 2's browser verification (schsession/schview
// git history): every node type's own UUID field used Node.Raw() instead
// of kicad.AtomValue()/unquote(), so a real quoted `(uuid "...")` node
// (KiCad 9's own convention, and this project's server-assigned identity
// for a freshly created node -- kicad.NewSymbolInstance's own
// identityChild) came back with the literal quote characters still
// embedded. Invisible in Slice 1 (read-only, nothing ever fed a UUID back
// into a mutation target), but broke every MOVE_SYMBOL/ROTATE_SYMBOL/
// DELETE_OBJECT/etc. targeting such a node once authoring existed (NACK
// unknown_target, since the server's own UUID index key has no quotes).
// This project's own 3-file real corpus happens to use the unquoted
// tstamp-style convention throughout, so it never exercised this --
// verified directly by grep before writing this synthetic fixture, per
// CLAUDE.md's "do not guess file-format facts": this test deliberately
// uses a literal, minimal fixture with EVERY extracted kind's own quoted
// uuid form, not a claim about any real file's actual convention.
func TestExtract_QuotedUUIDsAreUnquoted(t *testing.T) {
	src := `(kicad_sch (version 20221206) (generator eeschema) (uuid "00000000-0000-0000-0000-000000000000")
  (lib_symbols)
  (symbol (lib_id "Device:R") (at 1 2 0) (unit 1) (uuid "11111111-1111-1111-1111-111111111111"))
  (wire (pts (xy 0 0) (xy 1 1)) (uuid "22222222-2222-2222-2222-222222222222"))
  (junction (at 0 0) (uuid "33333333-3333-3333-3333-333333333333"))
  (label "NET1" (at 0 0 0) (uuid "44444444-4444-4444-4444-444444444444"))
  (no_connect (at 0 0) (uuid "55555555-5555-5555-5555-555555555555"))
  (text "hello" (at 0 0 0) (uuid "66666666-6666-6666-6666-666666666666"))
)`
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	sch, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	check := func(label, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s UUID = %q, want %q (unquoted)", label, got, want)
		}
		if strings.Contains(got, `"`) {
			t.Errorf("%s UUID = %q contains a literal quote character", label, got)
		}
	}
	check("Schematic", sch.UUID, "00000000-0000-0000-0000-000000000000")
	check("Symbol", sch.Symbols[0].UUID, "11111111-1111-1111-1111-111111111111")
	check("Wire", sch.Wires[0].UUID, "22222222-2222-2222-2222-222222222222")
	check("Junction", sch.Junctions[0].UUID, "33333333-3333-3333-3333-333333333333")
	check("Label", sch.Labels[0].UUID, "44444444-4444-4444-4444-444444444444")
	check("NoConnect", sch.NoConnects[0].UUID, "55555555-5555-5555-5555-555555555555")
	check("Text", sch.Texts[0].UUID, "66666666-6666-6666-6666-666666666666")
}

type sliceWriter struct{ buf *[]byte }

func (w *sliceWriter) Write(p []byte) (int, error) {
	*w.buf = append(*w.buf, p...)
	return len(p), nil
}
