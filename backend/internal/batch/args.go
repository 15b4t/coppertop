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
// real kicad-cli 7.0.11 invocation (batch_test.go). Deliberately absent:
// OpDRC/OpERC -- 7.0.11 has no such subcommand at all, and no other build
// is configured yet (docs/plan/phase_02.md OQ-15), so there is nothing real
// to verify an argv shape against. Adding an entry here without a build
// that both supports and has been used to verify it would be exactly the
// kind of guess this project's culture exists to prevent.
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
}
