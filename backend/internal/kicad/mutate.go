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

// SetSingleValue sets the one-value child list named head (e.g. (width W),
// (size S), (drill D)) on node to f, formatted KiCad's own way, returning
// the previous raw text so an inverse can restore it exactly rather than
// through a reformatted float (architecture Δ1's EDIT_OBJECT, mirroring
// SetPosition's discipline for footprints).
func SetSingleValue(node *Node, head string, f float64) (prevRaw string, err error) {
	child := node.Child(head)
	if child == nil || len(child.Children) < 2 {
		return "", fmt.Errorf("kicad: %s has no (%s ...) node", node.Head(), head)
	}
	prevRaw = child.Children[1].Raw
	child.Children[1].Raw = formatNumber(f)
	return prevRaw, nil
}

// RestoreSingleValue sets head's value atom back to prevRaw exactly (used
// by undo), rather than reformatting through float64.
func RestoreSingleValue(node *Node, head, prevRaw string) error {
	child := node.Child(head)
	if child == nil || len(child.Children) < 2 {
		return fmt.Errorf("kicad: %s has no (%s ...) node", node.Head(), head)
	}
	child.Children[1].Raw = prevRaw
	return nil
}

// AtPosition reads a footprint's (at x y [angle]) node. angle is 0 when the
// third argument is omitted, matching KiCad's own convention of eliding a
// zero angle.
func AtPosition(footprint *Node) (x, y, angle float64, err error) {
	at := footprint.Child("at")
	if at == nil {
		return 0, 0, 0, fmt.Errorf("kicad: footprint has no (at ...) node")
	}
	args := at.Children[1:]
	if len(args) < 2 {
		return 0, 0, 0, fmt.Errorf("kicad: (at ...) node has too few arguments")
	}
	if x, err = strconv.ParseFloat(args[0].Raw, 64); err != nil {
		return 0, 0, 0, fmt.Errorf("kicad: parsing at.x: %w", err)
	}
	if y, err = strconv.ParseFloat(args[1].Raw, 64); err != nil {
		return 0, 0, 0, fmt.Errorf("kicad: parsing at.y: %w", err)
	}
	if len(args) >= 3 {
		if angle, err = strconv.ParseFloat(args[2].Raw, 64); err != nil {
			return 0, 0, 0, fmt.Errorf("kicad: parsing at.angle: %w", err)
		}
	}
	return x, y, angle, nil
}

// SetPosition sets a footprint's x, y in its (at ...) node in place,
// mutating only the two atoms' Raw text (Leading/Trailing are untouched,
// so nothing else in the file's formatting shifts — see T-2). It returns
// the previous raw text of both atoms so the caller can build an inverse.
func SetPosition(footprint *Node, x, y float64) (prevX, prevY string, err error) {
	at := footprint.Child("at")
	if at == nil {
		return "", "", fmt.Errorf("kicad: footprint has no (at ...) node")
	}
	args := at.Children[1:]
	if len(args) < 2 {
		return "", "", fmt.Errorf("kicad: (at ...) node has too few arguments")
	}
	prevX, prevY = args[0].Raw, args[1].Raw
	args[0].Raw = formatNumber(x)
	args[1].Raw = formatNumber(y)
	return prevX, prevY, nil
}

// RestorePosition sets the (at ...) x/y atoms back to previously captured
// raw text exactly (used by undo), rather than reformatting through
// float64, so an undo is guaranteed to reproduce the prior bytes exactly.
func RestorePosition(footprint *Node, prevX, prevY string) error {
	at := footprint.Child("at")
	if at == nil {
		return fmt.Errorf("kicad: footprint has no (at ...) node")
	}
	args := at.Children[1:]
	if len(args) < 2 {
		return fmt.Errorf("kicad: (at ...) node has too few arguments")
	}
	args[0].Raw, args[1].Raw = prevX, prevY
	return nil
}

// SetAngle sets a footprint's rotation angle in its (at ...) node. If the
// node currently omits the angle and the new angle is non-zero, a third
// atom is appended (with a single leading space) rather than always
// carrying three arguments, mirroring KiCad's own elision of a zero angle.
// hadAngle reports whether a third argument already existed, so an inverse
// can either restore its previous text or remove the appended one.
func SetAngle(footprint *Node, angle float64) (prevRaw string, hadAngle bool, err error) {
	at := footprint.Child("at")
	if at == nil {
		return "", false, fmt.Errorf("kicad: footprint has no (at ...) node")
	}
	args := at.Children[1:]
	if len(args) < 2 {
		return "", false, fmt.Errorf("kicad: (at ...) node has too few arguments")
	}
	if len(args) >= 3 {
		prevRaw = args[2].Raw
		args[2].Raw = formatNumber(angle)
		return prevRaw, true, nil
	}
	if angle == 0 {
		return "", false, nil
	}
	at.Children = append(at.Children, &Node{Kind: KindAtom, Raw: formatNumber(angle), Leading: " "})
	return "", false, nil
}

// RestoreAngle undoes SetAngle: if hadAngle, it restores the third
// argument's previous raw text; otherwise it removes the third argument
// SetAngle appended, returning the (at ...) node to exactly its prior
// two-argument form.
func RestoreAngle(footprint *Node, prevRaw string, hadAngle bool) error {
	at := footprint.Child("at")
	if at == nil {
		return fmt.Errorf("kicad: footprint has no (at ...) node")
	}
	args := at.Children[1:]
	switch {
	case hadAngle:
		if len(args) < 3 {
			return fmt.Errorf("kicad: (at ...) node no longer has an angle argument")
		}
		args[2].Raw = prevRaw
	case len(args) >= 3:
		at.Children = at.Children[:len(at.Children)-1]
	}
	return nil
}
