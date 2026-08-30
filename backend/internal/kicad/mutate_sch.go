package kicad

// SetMirror sets or clears a schematic symbol instance's own optional
// `(mirror x|y)` child (schview.Symbol.Mirror's real shape, verified
// against backend/testdata/schematics/complex_hierarchy.kicad_sch, e.g.
// `(symbol (lib_id ...) (at 41.91 66.04 0) (mirror y) (unit 1) ...)`) --
// the schematic-side counterpart of SetAngle's "append if absent, remove if
// clearing" discipline for an optional (at ...) argument, applied here to
// an optional whole child node instead of an optional third argument.
//
// axis is "x" or "y" (real KiCad's own two independent mirror axes -- a
// symbol is never mirrored on both at once, matching every real placed
// instance this project's corpus shows). Passing "" clears any existing
// mirror. prevAxis is the axis that was set before this call ("" if none),
// for RestoreMirror to undo exactly.
func SetMirror(sym Node, axis string) (prevAxis string, err error) {
	m := sym.Child("mirror")
	if !m.IsNil() && m.NumChildren() >= 2 {
		prevAxis = m.ChildAt(1).Raw()
	}

	if axis == "" {
		if !m.IsNil() {
			removeListChild(sym, m)
		}
		return prevAxis, nil
	}

	if !m.IsNil() {
		m.ChildAt(1).SetRaw(axis)
		return prevAxis, nil
	}

	// No (mirror ...) node exists yet: insert one immediately after (at ...),
	// matching the real, verified child order (complex_hierarchy.kicad_sch:
	// lib_id, at, mirror, unit).
	newMirror := sym.Doc().List(" ", sym.Doc().Atom("", "mirror"), sym.Doc().Atom(" ", axis))
	insertAfterChild(sym, "at", newMirror)
	return prevAxis, nil
}

// RestoreMirror undoes SetMirror: prevAxis is exactly what SetMirror
// returned, so restoring "" removes whatever mirror child is currently
// present and restoring a non-empty axis sets (or re-inserts) it.
func RestoreMirror(sym Node, prevAxis string) error {
	_, err := SetMirror(sym, prevAxis)
	return err
}

// removeListChild removes the one child of parent equal to target (Node is
// a small comparable {doc, index} value, so == is exact node identity).
func removeListChild(parent, target Node) {
	var kept []Node
	for c := range parent.Children() {
		if c == target {
			continue
		}
		kept = append(kept, c)
	}
	parent.SetChildren(kept)
}

// insertAfterChild inserts child immediately after parent's own existing
// child list-node named afterHead, or appends it at the end if no such
// child exists.
func insertAfterChild(parent Node, afterHead string, child Node) {
	for i, c := range parent.ChildrenIdx() {
		if c.Kind() == KindList && c.Head() == afterHead {
			InsertChildAt(parent, child, i+1)
			return
		}
	}
	parent.AppendChild(child)
}
