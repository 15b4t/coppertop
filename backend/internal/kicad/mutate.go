package kicad

import (
	"fmt"
	"strconv"
	"strings"
)

// formatNumber writes f using KiCad's own convention for patched numbers
// (CLAUDE.md "Backend conventions"): millimetres, trailing zeros trimmed,
// up to 6 decimal places, so a patched line is indistinguishable from a
// KiCad-authored one.
func formatNumber(f float64) string {
	if f == 0 {
		return "0"
	}
	s := strconv.FormatFloat(f, 'f', 6, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimSuffix(s, ".")
	return s
}

// FormatNumber is formatNumber's exported form, for internal/kicad/overlayspike
// (Track 1's formatting-determinism spike, tmp/planning/
// architecture_and_ai_feature_build_checklist.md) to reuse this codebase's
// one patched-number rule rather than inventing a second one from a
// different package.
func FormatNumber(f float64) string { return formatNumber(f) }

// SetSingleValue sets the one-value child list named head (e.g. (width W),
// (size S), (drill D)) on node to f, formatted KiCad's own way, returning
// the previous raw text so an inverse can restore it exactly rather than
// through a reformatted float (see
// docs/architecture/session-and-protocol.md's EDIT_OBJECT, mirroring
// SetPosition's discipline for footprints).
func SetSingleValue(node Node, head string, f float64) (prevRaw string, err error) {
	child := node.Child(head)
	if child.IsNil() || child.NumChildren() < 2 {
		return "", fmt.Errorf("kicad: %s has no (%s ...) node", node.Head(), head)
	}
	prevRaw = child.ChildAt(1).Raw()
	child.ChildAt(1).SetRaw(formatNumber(f))
	return prevRaw, nil
}

// RestoreSingleValue sets head's value atom back to prevRaw exactly (used
// by undo), rather than reformatting through float64.
func RestoreSingleValue(node Node, head, prevRaw string) error {
	child := node.Child(head)
	if child.IsNil() || child.NumChildren() < 2 {
		return fmt.Errorf("kicad: %s has no (%s ...) node", node.Head(), head)
	}
	child.ChildAt(1).SetRaw(prevRaw)
	return nil
}

// DescendPath walks node via successive Child(name) calls -- e.g. path
// []string{"stroke", "width"} on a gr_line finds the (width W) node nested
// inside its (stroke ...) list, which SetSingleValue's direct-child-only
// lookup can't reach.
func DescendPath(node Node, path []string) (Node, error) {
	cur := node
	for _, name := range path {
		cur = cur.Child(name)
		if cur.IsNil() {
			return Node{}, fmt.Errorf("kicad: %s has no (%s ...) node along path %v", node.Head(), name, path)
		}
	}
	return cur, nil
}

// SetNestedValue generalizes SetSingleValue to a value that isn't node's
// own direct child (e.g. a gr_line's width, nested under stroke; a
// gr_text's font size/thickness, nested under effects.font) and to a node
// that may carry more than one value argument (argIndex selects which
// Children[argIndex] to set -- e.g. a (size H H) node needs both its
// height and width arguments set to the same value for CREATE_TEXT's
// square font size convention, two separate SetNestedValue calls with
// argIndex 1 and 2 against the same path).
func SetNestedValue(node Node, path []string, argIndex int, f float64) (prevRaw string, err error) {
	target, err := DescendPath(node, path)
	if err != nil {
		return "", err
	}
	if target.NumChildren() <= argIndex {
		return "", fmt.Errorf("kicad: %s: node at path %v has no argument %d", node.Head(), path, argIndex)
	}
	prevRaw = target.ChildAt(argIndex).Raw()
	target.ChildAt(argIndex).SetRaw(formatNumber(f))
	return prevRaw, nil
}

// RestoreNestedValue is SetNestedValue's inverse, restoring the exact
// previous raw text rather than reformatting through float64.
func RestoreNestedValue(node Node, path []string, argIndex int, prevRaw string) error {
	target, err := DescendPath(node, path)
	if err != nil {
		return err
	}
	if target.NumChildren() <= argIndex {
		return fmt.Errorf("kicad: %s: node at path %v has no argument %d", node.Head(), path, argIndex)
	}
	target.ChildAt(argIndex).SetRaw(prevRaw)
	return nil
}

// SetTextValue rewrites a gr_text node's own text argument (Children[1])
// to text, escaped via QuoteString, returning the previous raw (still
// quoted/escaped) text for an exact-restore inverse.
func SetTextValue(node Node, text string) (prevRaw string, err error) {
	if node.NumChildren() < 2 {
		return "", fmt.Errorf("kicad: %s missing its text argument", node.Head())
	}
	prevRaw = node.ChildAt(1).Raw()
	node.ChildAt(1).SetRaw(QuoteString(text))
	return prevRaw, nil
}

// RestoreTextValue sets a gr_text node's text argument back to the exact
// previous raw (already-quoted) text.
func RestoreTextValue(node Node, prevRaw string) error {
	if node.NumChildren() < 2 {
		return fmt.Errorf("kicad: %s missing its text argument", node.Head())
	}
	node.ChildAt(1).SetRaw(prevRaw)
	return nil
}

// atArgs returns a footprint's (at ...) node and how many arguments it
// carries after the head atom, or an error if the node is missing. Shared by
// every (at ...) reader/writer below, which all need the same two facts.
func atArgs(footprint Node) (at Node, nargs int, err error) {
	at = footprint.Child("at")
	if at.IsNil() {
		return Node{}, 0, fmt.Errorf("kicad: footprint has no (at ...) node")
	}
	nargs = at.NumChildren() - 1
	if nargs < 2 {
		return Node{}, 0, fmt.Errorf("kicad: (at ...) node has too few arguments")
	}
	return at, nargs, nil
}

// AtPosition reads a footprint's (at x y [angle]) node. angle is 0 when the
// third argument is omitted, matching KiCad's own convention of eliding a
// zero angle.
func AtPosition(footprint Node) (x, y, angle float64, err error) {
	at, nargs, err := atArgs(footprint)
	if err != nil {
		return 0, 0, 0, err
	}
	if x, err = strconv.ParseFloat(at.ChildAt(1).Raw(), 64); err != nil {
		return 0, 0, 0, fmt.Errorf("kicad: parsing at.x: %w", err)
	}
	if y, err = strconv.ParseFloat(at.ChildAt(2).Raw(), 64); err != nil {
		return 0, 0, 0, fmt.Errorf("kicad: parsing at.y: %w", err)
	}
	if nargs >= 3 {
		if angle, err = strconv.ParseFloat(at.ChildAt(3).Raw(), 64); err != nil {
			return 0, 0, 0, fmt.Errorf("kicad: parsing at.angle: %w", err)
		}
	}
	return x, y, angle, nil
}

// SetPosition sets a footprint's x, y in its (at ...) node in place,
// mutating only the two atoms' Raw text (Leading/Trailing are untouched,
// so nothing else in the file's formatting shifts — see T-2). It returns
// the previous raw text of both atoms so the caller can build an inverse.
func SetPosition(footprint Node, x, y float64) (prevX, prevY string, err error) {
	at, _, err := atArgs(footprint)
	if err != nil {
		return "", "", err
	}
	ax, ay := at.ChildAt(1), at.ChildAt(2)
	prevX, prevY = ax.Raw(), ay.Raw()
	ax.SetRaw(formatNumber(x))
	ay.SetRaw(formatNumber(y))
	return prevX, prevY, nil
}

// SetPositionYOnly sets a footprint's y in its (at ...) node in place,
// leaving the x atom's raw text completely untouched. Used by Flip, where
// x is invariant under the mirror transform (see flip.go's doc comment):
// unlike SetPosition, which is built for MOVE_COMPONENT where both x and y
// are legitimately new values, this must not reformat x through float64
// merely because the caller happens to still know its value.
func SetPositionYOnly(footprint Node, y float64) (prevY string, err error) {
	at, _, err := atArgs(footprint)
	if err != nil {
		return "", err
	}
	ay := at.ChildAt(2)
	prevY = ay.Raw()
	ay.SetRaw(formatNumber(y))
	return prevY, nil
}

// RestorePosition sets the (at ...) x/y atoms back to previously captured
// raw text exactly (used by undo), rather than reformatting through
// float64, so an undo is guaranteed to reproduce the prior bytes exactly.
func RestorePosition(footprint Node, prevX, prevY string) error {
	at, _, err := atArgs(footprint)
	if err != nil {
		return err
	}
	at.ChildAt(1).SetRaw(prevX)
	at.ChildAt(2).SetRaw(prevY)
	return nil
}

// SetAngle sets a footprint's rotation angle in its (at ...) node. If the
// node currently omits the angle and the new angle is non-zero, a third
// atom is appended (with a single leading space) rather than always
// carrying three arguments, mirroring KiCad's own elision of a zero angle.
// hadAngle reports whether a third argument already existed, so an inverse
// can either restore its previous text or remove the appended one.
func SetAngle(footprint Node, angle float64) (prevRaw string, hadAngle bool, err error) {
	at, nargs, err := atArgs(footprint)
	if err != nil {
		return "", false, err
	}
	if nargs >= 3 {
		// OQ-1: this keeps the 3rd argument and writes it as literal "0" when a
		// footprint that already had an explicit angle is rotated back to 0,
		// rather than truncating to a 2-argument (at x y). No corpus board's
		// footprint-level (at ...) contains a literal "0" 3rd argument (checked
		// across the whole of testdata/boards/*.kicad_pcb), so this shape may
		// never be one real KiCad itself produces -- but that only shows what
		// KiCad writes from scratch, not what its own editor does to an
		// existing 3-argument (at ...) on this exact edit, which is the
		// untested case here. Not verified either way; do not change this
		// without a real KiCad-edited before/after fixture to check against.
		a := at.ChildAt(3)
		prevRaw = a.Raw()
		a.SetRaw(formatNumber(angle))
		return prevRaw, true, nil
	}
	if angle == 0 {
		return "", false, nil
	}
	at.AppendChild(at.Doc().Atom(" ", formatNumber(angle)))
	return "", false, nil
}

// RestoreAngle undoes SetAngle: if hadAngle, it restores the third
// argument's previous raw text; otherwise it removes the third argument
// SetAngle appended, returning the (at ...) node to exactly its prior
// two-argument form.
func RestoreAngle(footprint Node, prevRaw string, hadAngle bool) error {
	at, nargs, err := atArgs(footprint)
	if err != nil {
		return err
	}
	switch {
	case hadAngle:
		if nargs < 3 {
			return fmt.Errorf("kicad: (at ...) node no longer has an angle argument")
		}
		at.ChildAt(3).SetRaw(prevRaw)
	case nargs >= 3:
		at.TruncateChildren(at.NumChildren() - 1)
	}
	return nil
}
