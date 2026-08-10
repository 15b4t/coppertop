package kicad

import "strings"

// Index maps a footprint's UUID (the wire identity, §5.3) to its node.
// Built once during ingest so mutation lookup is O(1); ref is never used as
// a key, since reference designators are not unique (REF**, duplicates are
// legal).
type Index map[string]*Node

// BuildIndex walks root (a parsed kicad_pcb list) and indexes every
// footprint by its (uuid ...) value.
func BuildIndex(root *Node) Index {
	idx := make(Index)
	for _, c := range root.Children {
		if c.Kind != KindList || c.Head() != "footprint" {
			continue
		}
		uuidNode := c.Child("uuid")
		if uuidNode == nil || len(uuidNode.Children) < 2 {
			continue
		}
		if uuid := atomValue(uuidNode.Children[1]); uuid != "" {
			idx[uuid] = c
		}
	}
	return idx
}

// atomValue returns an atom's semantic text: quotes and backslash escapes
// stripped for a quoted atom, the raw text unchanged for a bare atom. This
// project doesn't yet know whether the corpus writes (uuid ...) as a quoted
// string or a bare token, so both are handled; kept separate from Node.Raw
// because Raw must stay the exact source text for byte-exact round-trip.
func atomValue(n *Node) string {
	raw := n.Raw
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return raw
	}
	inner := raw[1 : len(raw)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			i++
		}
		b.WriteByte(inner[i])
	}
	return b.String()
}
