package kicad

// RemoveChild removes target from root's children and returns the index it
// was removed from, so an inverse can re-insert it at the exact same
// position (InsertChildAt). Returns ok=false if target is not a direct child
// of root.
//
// Package-level wrappers over the Node methods of the same name, kept
// because callers read more naturally as kicad.RemoveChild(root, target)
// than root.RemoveChild(target) at the DELETE_OBJECT call sites.
func RemoveChild(root, target Node) (index int, ok bool) {
	return root.RemoveChild(target)
}

// InsertChildAt re-inserts child at index among root's children -- the
// inverse of RemoveChild, used by DELETE_OBJECT's undo. child is the exact
// same Node RemoveChild returned (same Leading, same subtree), so this
// reproduces the pre-delete bytes exactly, not a reformatted reconstruction.
func InsertChildAt(root, child Node, index int) {
	root.InsertChildAt(child, index)
}
