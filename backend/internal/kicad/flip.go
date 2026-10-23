package kicad

import (
	"fmt"
	"strconv"
	"strings"
)

// AtomEdit is one change Flip made. Undo reverts it and returns the
// AtomEdit that would redo it -- the same symmetric "restoring captures
// its own inverse" shape session.restorePositionCommand already
// establishes for MOVE_COMPONENT, generalized so FLIP_COMPONENT's
// undo/redo needs one mechanism for an arbitrary number of atoms instead
// of a bespoke inverse type per field. Most edits are a plain raw-text
// swap; the angle edits wrap RestoreAngle's own append/remove-aware
// restore (a plain swap can't express "this atom didn't exist before")
// behind the same interface.
type AtomEdit struct {
	undo func() AtomEdit
}

// Undo reverts this edit and returns the edit that would redo it.
func (e AtomEdit) Undo() AtomEdit { return e.undo() }

// RestoreFlipEdits undoes every edit Flip made and returns the edits that
// would redo it (same order -- each edit targets a distinct atom, so
// order carries no dependency between them).
func RestoreFlipEdits(edits []AtomEdit) []AtomEdit {
	redo := make([]AtomEdit, len(edits))
	for i, e := range edits {
		redo[i] = e.Undo()
	}
	return redo
}

func rawEdit(n Node, prevRaw string) AtomEdit {
	return AtomEdit{undo: func() AtomEdit {
		cur := n.Raw()
		n.SetRaw(prevRaw)
		return rawEdit(n, cur)
	}}
}

// angleEdit wraps RestoreAngle so it fits the same AtomEdit interface as
// every other edit here. RestoreAngle can only overwrite an existing 3rd
// (at ...) argument or remove one it knows was appended -- it can't
// recreate an argument that a *later* undo already removed. That case
// arises on redo, right at the append/remove boundary (angle was 0/absent,
// became non-zero, so SetAngle appended a 3rd argument; undoing removes
// it; redoing must append it again) -- SetAngle already knows how to
// append, so redo goes through it directly instead of RestoreAngle.
func angleEdit(n Node, prevRaw string, hadAngle bool) AtomEdit {
	return AtomEdit{undo: func() AtomEdit {
		at := n.Child("at")
		curHad := at.NumChildren()-1 >= 3
		var curRaw string
		if curHad {
			curRaw = at.ChildAt(3).Raw()
		}
		if hadAngle && !curHad {
			v, _ := strconv.ParseFloat(prevRaw, 64)
			_, _, _ = SetAngle(n, v)
		} else {
			_ = RestoreAngle(n, prevRaw, hadAngle) // validated when SetAngle first set it
		}
		return angleEdit(n, curRaw, curHad)
	}}
}

// Flip mutates footprint in place to the other side of the board: layer
// swap plus the coordinate/angle/layer transform on every pad and every
// silk/courtyard/fab graphic and text item it owns. It returns every edit
// made, in apply order, so RestoreFlipEdits can undo (and, symmetrically,
// redo) with the exact prior bytes rather than reformatting a second time
// through float64 -- the same discipline SetPosition/SetAngle already
// hold MOVE_COMPONENT/ROTATE_COMPONENT to.
//
// The transform is verified against KiCad 7.0.11's real source
// (gitlab.com/kicad/code/kicad, tag 7.0.11 -- the version medium.kicad_pcb
// was exported from), not recalled from memory or guessed: FOOTPRINT::Flip
// (footprint.cpp), PAD::Flip (pad.cpp), FP_SHAPE::Flip (fp_shape.cpp),
// FP_TEXT::Flip (fp_text.cpp). This replicates KiCad's *default*
// single-footprint flip (its own "editing.flip_left_right" setting
// defaults to true): mirror around the footprint's own anchor, so its own
// (x, y) is unchanged, composed with a same-anchor 180 degree rotation.
// Net effect, per item:
//
//   - Footprint itself: (x, y) unchanged; angle -> 180 - angle; layer
//     F.Cu <-> B.Cu.
//   - Each pad: local y -> -y; local angle -> -angle (pads use a plain
//     negation, verified distinct from text's "180 - angle" -- see
//     PAD::Flip vs FP_TEXT::Flip); each layer in (layers ...) with an F./B.
//     prefix swapped, others (e.g. "*.Cu") untouched.
//   - Each fp_line/fp_circle/fp_poly (silk/courtyard/fab graphics -- these
//     have no rotation field of their own): every point's local y -> -y;
//     layer swapped the same way.
//   - Each fp_text/property (reference/value/user/other fields): local
//     y -> -y; local angle -> 180 - angle (same convention as the
//     footprint itself, per FP_TEXT::Flip); layer swapped; the
//     (justify mirror) hint toggled (back-side text carries it in every
//     real corpus board, e.g. medium.kicad_pcb's B.SilkS references).
//     fp_arc is not transformed --
//     neither corpus file has an fp_arc on a side-specific layer Phase 1
//     renders (both real occurrences are on F.Fab/B.Fab), so this is a
//     documented, narrow gap rather than an unverified guess.
func Flip(footprint Node) ([]AtomEdit, error) {
	var edits []AtomEdit

	layerNode := footprint.Child("layer")
	if layerNode.IsNil() || layerNode.NumChildren() < 2 {
		return nil, fmt.Errorf("kicad: footprint has no (layer ...) node")
	}
	edits = append(edits, flipLayerAtom(layerNode.ChildAt(1)))

	fpEdit, err := flipAngleOnly(footprint, textAngleTransform)
	if err != nil {
		return nil, fmt.Errorf("kicad: flipping footprint angle: %w", err)
	}
	edits = append(edits, fpEdit)

	for c := range footprint.Children() {
		if c.Kind() != KindList {
			continue
		}
		switch c.Head() {
		case "pad":
			e, err := flipPositionAndAngle(c, padAngleTransform)
			if err != nil {
				return nil, fmt.Errorf("kicad: flipping pad: %w", err)
			}
			edits = append(edits, e...)
			if layers := c.Child("layers"); !layers.IsNil() {
				for l := range layers.ChildrenFrom(1) {
					edits = append(edits, flipLayerAtom(l))
				}
			}
		case "fp_line", "fp_circle":
			for _, headName := range []string{"start", "end", "center"} {
				if p := c.Child(headName); !p.IsNil() {
					e, err := flipPointY(p)
					if err != nil {
						return nil, fmt.Errorf("kicad: flipping %s %s: %w", c.Head(), headName, err)
					}
					edits = append(edits, e...)
				}
			}
			edits = append(edits, flipLayerOf(c)...)
		case "fp_poly":
			if pts := c.Child("pts"); !pts.IsNil() {
				for xy := range pts.Children() {
					if xy.Kind() != KindList || xy.Head() != "xy" {
						continue
					}
					e, err := flipPointY(xy)
					if err != nil {
						return nil, fmt.Errorf("kicad: flipping fp_poly point: %w", err)
					}
					edits = append(edits, e...)
				}
			}
			edits = append(edits, flipLayerOf(c)...)
		case "property", "fp_text":
			// Tolerant of a property/fp_text with no (at ...) -- verified
			// present on every real property/fp_text checked (Reference,
			// Value, Datasheet, Description in small.kicad_pcb; reference,
			// value in medium.kicad_pcb), but not proven universal across
			// every possible field name, so a missing (at ...) skips the
			// position/angle edit rather than aborting the whole flip.
			if e, err := flipPositionAndAngle(c, textAngleTransform); err == nil {
				edits = append(edits, e...)
			}
			edits = append(edits, flipLayerOf(c)...)
			edits = append(edits, flipTextMirror(c)...)
		}
	}

	return edits, nil
}

func padAngleTransform(old float64) float64  { return -old }
func textAngleTransform(old float64) float64 { return 180 - old }

// flipPositionAndAngle negates a node's local (at ...) y and applies
// angleTransform to its angle, reusing AtPosition/SetPositionYOnly/SetAngle
// -- already correct for the "elide a zero angle" and "append the 3rd
// argument if it becomes non-zero" rules -- rather than duplicating that
// logic here. x is read only to compute nothing (SetPositionYOnly needs no
// x argument at all) -- deliberately not routed through SetPosition, which
// would reformat the untouched x atom through float64 (CLAUDE.md non-
// negotiable #5: don't reformat atoms you didn't mutate).
func flipPositionAndAngle(n Node, angleTransform func(float64) float64) ([]AtomEdit, error) {
	_, y, angle, err := AtPosition(n)
	if err != nil {
		return nil, err
	}
	prevY, err := SetPositionYOnly(n, -y)
	if err != nil {
		return nil, err
	}
	at := n.Child("at")
	edits := []AtomEdit{rawEdit(at.ChildAt(2), prevY)}

	prevAngleRaw, hadAngle, err := SetAngle(n, angleTransform(angle))
	if err != nil {
		return nil, err
	}
	edits = append(edits, angleEdit(n, prevAngleRaw, hadAngle))
	return edits, nil
}

// flipAngleOnly applies angleTransform to a node's (at ...) angle without
// touching its x/y -- used for the footprint's own (at ...), whose
// position is invariant under the composite mirror+180-degree-rotation
// transform (both applied around the footprint's own anchor; see Flip's
// doc comment). Reuses AtPosition/SetAngle so the "append/elide a zero
// angle" rule stays in one place.
func flipAngleOnly(n Node, angleTransform func(float64) float64) (AtomEdit, error) {
	_, _, angle, err := AtPosition(n)
	if err != nil {
		return AtomEdit{}, err
	}
	prevAngleRaw, hadAngle, err := SetAngle(n, angleTransform(angle))
	if err != nil {
		return AtomEdit{}, err
	}
	return angleEdit(n, prevAngleRaw, hadAngle), nil
}

// flipPointY negates the y atom (Children[2]) of a (head x y ...) list --
// (start x y), (end x y), (center x y), or (xy x y) all share this shape.
func flipPointY(n Node) ([]AtomEdit, error) {
	if n.NumChildren() < 3 {
		return nil, fmt.Errorf("kicad: point node %q has too few arguments", n.Head())
	}
	yAtom := n.ChildAt(2)
	prev := yAtom.Raw()
	y, err := strconv.ParseFloat(yAtom.Raw(), 64)
	if err != nil {
		return nil, fmt.Errorf("kicad: parsing y: %w", err)
	}
	yAtom.SetRaw(formatNumber(-y))
	return []AtomEdit{rawEdit(yAtom, prev)}, nil
}

// flipLayerOf flips n's own (layer ...) child, if it has one.
func flipLayerOf(n Node) []AtomEdit {
	l := n.Child("layer")
	if l.IsNil() || l.NumChildren() < 2 {
		return nil
	}
	return []AtomEdit{flipLayerAtom(l.ChildAt(1))}
}

// flipLayerAtom swaps an "F."/"B." prefix on a single layer-name atom
// (quoted or bare, matching the source's own quoting). Layers with no
// side prefix (e.g. "*.Cu", "In1.Cu") are left untouched, matching
// PAD::FlipLayerMask's real behavior of only remapping the front/back
// bits.
func flipLayerAtom(atom Node) AtomEdit {
	prev := atom.Raw()
	val := atomValue(atom)
	switch {
	case strings.HasPrefix(val, "F."):
		val = "B." + val[2:]
	case strings.HasPrefix(val, "B."):
		val = "F." + val[2:]
	default:
		return rawEdit(atom, prev)
	}
	if len(prev) >= 2 && prev[0] == '"' {
		atom.SetRaw(`"` + val + `"`)
	} else {
		atom.SetRaw(val)
	}
	return rawEdit(atom, prev)
}

// flipTextMirror toggles the "mirror" flag of a text item's
// (effects ... (justify ... mirror)) -- KiCad draws text on a back layer
// mirrored, so a flip that left it unchanged would be flagged by KiCad's own
// "mirrored text on back layer" DRC check. Adds (justify mirror) when the
// text had none, drops it again when it was the only justification, and
// adds/removes just the atom otherwise. Every change is a tree link/unlink,
// so undo reproduces the prior bytes exactly.
func flipTextMirror(text Node) []AtomEdit {
	effects := text.Child("effects")
	if effects.IsNil() {
		return nil
	}
	d := effects.Doc()
	justify := effects.Child("justify")
	if justify.IsNil() {
		leading := " "
		if font := effects.Child("font"); !font.IsNil() {
			leading = font.Leading()
		}
		j := d.List(leading, d.Atom("", "justify"), d.Atom(" ", "mirror"))
		effects.AppendChild(j)
		return []AtomEdit{insertedEdit(effects, j)}
	}
	for i := 1; i < justify.NumChildren(); i++ {
		c := justify.ChildAt(i)
		if c.Kind() != KindAtom || atomValue(c) != "mirror" {
			continue
		}
		if justify.NumChildren() == 2 { // (justify mirror) -> drop the whole node
			idx, _ := effects.RemoveChild(justify)
			return []AtomEdit{removedEdit(effects, justify, idx)}
		}
		idx, _ := justify.RemoveChild(c)
		return []AtomEdit{removedEdit(justify, c, idx)}
	}
	m := d.Atom(" ", "mirror")
	justify.AppendChild(m)
	return []AtomEdit{insertedEdit(justify, m)}
}

// insertedEdit is the AtomEdit for a child just attached to parent: undo
// detaches it (remembering where), and redo re-attaches it at that spot.
func insertedEdit(parent, child Node) AtomEdit {
	return AtomEdit{undo: func() AtomEdit {
		idx, _ := parent.RemoveChild(child)
		return removedEdit(parent, child, idx)
	}}
}

func removedEdit(parent, child Node, idx int) AtomEdit {
	return AtomEdit{undo: func() AtomEdit {
		parent.InsertChildAt(child, idx)
		return insertedEdit(parent, child)
	}}
}
