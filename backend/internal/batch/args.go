package batch

import "path/filepath"

// OperationSpec is one Operation's fixed argv shape, verified against a
// real kicad-cli invocation (see batch_test.go) before being added here --
// never guessed from --help text alone.
type OperationSpec struct {
	// Argv is the fixed leading argv for this operation, e.g.
	// {"pcb", "export", "svg"}. Run appends "--output <path>", the
	// request's ExtraArgs, then the input path, in that order.
	Argv []string
	// OutputIsDirectory reports whether this operation's --output names a
	// directory it writes one or more files into (gerbers, drill) as
	// opposed to a single output file (svg).
	OutputIsDirectory bool
	// singleOutputExt is the file extension used to derive the output
	// filename when OutputIsDirectory is false. Unused otherwise.
	singleOutputExt string
}

// SingleOutputName returns the output filename for a non-directory
// operation, derived from the input filename's stem plus this spec's own
// extension. Only called when OutputIsDirectory is false.
func (s OperationSpec) SingleOutputName(inputFilename string) string {
	stem := inputFilename[:len(inputFilename)-len(filepath.Ext(inputFilename))]
	return stem + s.singleOutputExt
}

// operationSpecs holds only operations this package has verified against a
// real kicad-cli invocation (batch_test.go). OpDRC/OpERC were verified
// 2026-08-14 against the real kicad/kicad:9.0 Docker image (7.0.11 still
// has no such subcommand at all, docs/history/plan/phase_02.md OQ-15) --
// `kicad-cli pcb drc --format json --output <path> <input>` and
// `kicad-cli sch erc --format json --output <path> <input>` were both run
// by hand against real corpus/demo files before being added here.
var operationSpecs = map[Operation]OperationSpec{
	OpPCBExportSVG: {
		Argv:              []string{"pcb", "export", "svg"},
		OutputIsDirectory: false,
		singleOutputExt:   ".svg",
	},
	OpPCBExportGerbers: {
		Argv:              []string{"pcb", "export", "gerbers"},
		OutputIsDirectory: true,
	},
	OpPCBExportDrill: {
		Argv:              []string{"pcb", "export", "drill"},
		OutputIsDirectory: true,
	},
	OpDRC: {
		Argv:              []string{"pcb", "drc", "--format", "json"},
		OutputIsDirectory: false,
		singleOutputExt:   ".json",
	},
	OpERC: {
		// Verified against a real .kicad_sch (kicad-demos' pic_programmer):
		// the report shape differs from DRC's -- violations are nested per
		// sheet (`sheets[].violations`, each sheet carrying its own
		// `uuid_path`) rather than one flat top-level `violations` array.
		// Re-verified 2026-08-31 against backend/testdata/schematics/
		// Arduino_Uno.kicad_sch for Phase 3 slice 4's own handleERC
		// endpoint, which now consumes this.
		Argv:              []string{"sch", "erc", "--format", "json"},
		OutputIsDirectory: false,
		singleOutputExt:   ".json",
	},
	OpSchExportNetlist: {
		// Verified 2026-08-31 against Arduino_Uno.kicad_sch: real output
		// starts "(export (version \"E\") ...)", the same s-expression
		// grammar this project already parses for every other KiCad file
		// format -- internal/netlist reuses internal/kicad's lexer/parser
		// exactly, same discipline as internal/schview. --format defaults
		// to "kicadsexpr" (kicad-cli's own default), which is what's wanted
		// here, so no --format flag is passed.
		Argv:              []string{"sch", "export", "netlist"},
		OutputIsDirectory: false,
		singleOutputExt:   ".net",
	},
	OpPCBExportPosition: {
		// Verified 2026-09-02 against backend/testdata/boards/medium.kicad_pcb
		// with the real, locally installed kicad-cli 7.0.11: real output is a
		// CSV with header "Ref,Val,Package,PosX,PosY,Rot,Side" -- this
		// platform's own fixed choice (csv/mm/both, no per-request format
		// picker, matching Gerbers/DRC's "one fixed shape" convention), not
		// exposed via ExtraArgs since none of these three is meaningfully
		// request-varying the way SVG's --layers is.
		Argv:              []string{"pcb", "export", "pos", "--format", "csv", "--units", "mm", "--side", "both"},
		OutputIsDirectory: false,
		singleOutputExt:   ".csv",
	},
	OpPCBExportFabDrawing: {
		// Verified 2026-09-02 against medium.kicad_pcb with kicad-cli
		// 7.0.11: real output starts "%PDF-1.5". Layer list
		// (F.Fab,F.SilkS,Edge.Cuts) is this platform's own fixed choice for
		// "a fabrication drawing" specifically -- F.Fab is real KiCad's own
		// fabrication-outline layer (confirmed present in the corpus, grep
		// of medium.kicad_pcb's own layer table), distinct from the copper
		// layers a Gerber export needs.
		Argv:              []string{"pcb", "export", "pdf", "--layers", "F.Fab,F.SilkS,Edge.Cuts", "--include-border-title"},
		OutputIsDirectory: false,
		singleOutputExt:   ".pdf",
	},
	OpSchExportBOM: {
		// Verified 2026-09-02 against backend/testdata/schematics/
		// Arduino_Uno.kicad_sch, real kicad/kicad:9.0 Docker image: real
		// output is a quoted CSV using --labels' header row, grouped rows
		// per --group-by. --fields/--labels reproduce kicad-cli's own
		// documented default; --group-by "Value,Footprint" is this
		// platform's own fixed choice (a fab wants identical parts grouped
		// together, not one row per placed symbol) -- no per-request BOM
		// knob is exposed, per this platform's existing "one fixed shape"
		// convention for manufacturing outputs.
		Argv: []string{
			"sch", "export", "bom",
			"--fields", "Reference,Value,Footprint,${QUANTITY},${DNP}",
			"--labels", "Refs,Value,Footprint,Qty,DNP",
			"--group-by", "Value,Footprint",
		},
		OutputIsDirectory: false,
		singleOutputExt:   ".csv",
	},
}
