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
