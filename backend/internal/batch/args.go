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
// has no such subcommand at all, docs/plan/phase_02.md OQ-15) --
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
}
