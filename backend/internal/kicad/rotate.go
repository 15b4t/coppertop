package kicad

import "math"

// Rotate sets footprint's own angle to newAngle and turns every pad and
// text item with it, returning every edit made so RestoreFlipEdits can undo
// (and redo) with the exact prior bytes.
//
// A pad's and a text's (at x y angle) angle is its absolute board
// orientation, not an offset from the footprint's own angle: verified
// against real boards in testdata/boards/ (a footprint at 90 carries pads
// `(at -1.2 0 90)`, a footprint at -90 carries pads at 270 and texts at 90),
// and against kicad-cli's own drill/SVG output. Their local x/y, and every
// graphic's coordinates, are stored with the footprint's rotation already
// removed, so a rotation never touches them. Rewriting only the footprint's
// own angle would leave every pad and text pointing at its old orientation
// when KiCad loads the saved file.
func Rotate(footprint Node, newAngle float64) ([]AtomEdit, error) {
	_, _, oldAngle, err := AtPosition(footprint)
	if err != nil {
		return nil, err
	}
	delta := newAngle - oldAngle

	fpEdit, err := flipAngleOnly(footprint, func(float64) float64 { return newAngle })
	if err != nil {
		return nil, err
	}
	edits := []AtomEdit{fpEdit}

	turn := func(old float64) float64 { return normalizeAngle360(old + delta) }
	for c := range footprint.Children() {
		if c.Kind() != KindList {
			continue
		}
		switch c.Head() {
		case "pad":
			e, err := flipAngleOnly(c, turn)
			if err != nil {
				return nil, err
			}
			edits = append(edits, e)
		case "property", "fp_text":
			// Same tolerance as Flip: a text-like node with no (at ...)
			// is skipped rather than aborting the whole rotation.
			if e, err := flipAngleOnly(c, turn); err == nil {
				edits = append(edits, e)
			}
		}
	}
	return edits, nil
}

// normalizeAngle360 maps a to [0, 360), the range KiCad itself writes for
// pad angles (a pad on a -90 footprint is stored as 270).
func normalizeAngle360(a float64) float64 {
	a = math.Mod(a, 360)
	if a < 0 {
		a += 360
	}
	return a
}
