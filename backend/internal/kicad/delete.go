package kicad

// RemoveChild removes target from root.Children (by identity, not by
// value-equality) and returns the index it was removed from, so an inverse
// can re-insert it at the exact same position (InsertChildAt). Returns
// ok=false if target is not a direct child of root.
//
// Only the slice itself changes -- target's own Leading is left untouched,
// so if it's re-inserted later (undo), it reproduces the exact original
// bytes at that position without needing to be reconstructed.
func RemoveChild(root, target *Node) (index int, ok bool) {
	for i, c := range root.Children {
		if c == target {
			root.Children = append(root.Children[:i], root.Children[i+1:]...)
			return i, true
		}
	}
	return -1, false
}

// InsertChildAt re-inserts child at index among root.Children -- the
// inverse of RemoveChild, used by DELETE_OBJECT's undo. child is the exact
// same *Node RemoveChild returned (same Leading, same subtree), so this
// reproduces the pre-delete bytes exactly, not a reformatted reconstruction.
func InsertChildAt(root, child *Node, index int) {
	if index < 0 || index > len(root.Children) {
		index = len(root.Children)
	}
	root.Children = append(root.Children, nil)
	copy(root.Children[index+1:], root.Children[index:])
	root.Children[index] = child
}
