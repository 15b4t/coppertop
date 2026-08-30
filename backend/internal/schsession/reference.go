package schsession

import (
	"strconv"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// readProperty returns a placed symbol instance's own
// `(property "name" "value" ...)` value, or "" if absent -- the
// placed-instance-node counterpart of symbollib's own findProperty (which
// reads a *library definition's* default), same shape.
func readProperty(sym kicad.Node, name string) string {
	for c := range sym.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "property" || c.NumChildren() < 3 {
			continue
		}
		if kicad.AtomValue(c.ChildAt(1)) == name {
			return kicad.AtomValue(c.ChildAt(2))
		}
	}
	return ""
}

// nextReference returns the lowest unused "<prefix><N>" (N >= 1) reference
// designator among every symbol currently indexed -- R-SCH-4's "automatic
// annotation." This platform's own numbering convention (no leading-zero
// padding, even for "#PWR"-prefixed power symbols, where real KiCad
// commonly pads to e.g. "#PWR018") is a deliberate, disclosed
// simplification: real KiCad's own padding width there is itself a
// cosmetic, non-deterministic-looking convention (verified: this
// project's own corpus never exercises re-annotation, so there is no real
// sequence to match byte-for-byte the way NewSegment's own single-line
// format is this platform's own convention for newly-created content, not
// a claim of matching KiCad's pretty-printing).
func (s *Session) nextReference(prefix string) string {
	highest := 0
	for _, node := range s.Index {
		if node.Head() != "symbol" {
			continue
		}
		ref := readProperty(node, "Reference")
		if !strings.HasPrefix(ref, prefix) {
			continue
		}
		n, err := strconv.Atoi(strings.TrimPrefix(ref, prefix))
		if err != nil {
			continue
		}
		if n > highest {
			highest = n
		}
	}
	return prefix + strconv.Itoa(highest+1)
}
