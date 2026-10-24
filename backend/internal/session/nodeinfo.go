package session

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// NodeInfo reports what the node addressed by id is, without exposing the tree: its head ("footprint",
// "segment", "via", ...) and, for a footprint, whether it is locked. ok is false for an unknown id. It lets
// non-UI callers (the assistant's op validator) check a target before building a command.
func (s *Session) NodeInfo(id string) (head string, locked, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, found := s.Index[id]
	if !found {
		return "", false, false
	}
	head = n.Head()
	return head, head == "footprint" && kicad.FootprintLocked(n), true
}

// Read runs fn with a consistent, read-locked view of the document: the root, every node's wire identity
// (session-owned, stable across deletes and compaction), the net table and the doc_version. fn must copy out
// whatever it needs and return quickly; it must never call an LLM or block on I/O (AI non-negotiable 6), and
// must not retain root or the nodes past its return.
func (s *Session) Read(fn func(root kicad.Node, ids map[kicad.Node]string, nt *kicad.NetTable, docVersion uint64)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(s.Doc.Root(), s.nodeIdentitiesLocked(), s.NetTable, s.DocVersion)
}
