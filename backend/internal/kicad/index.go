package kicad

import "strings"

// Index maps a footprint's UUID (the wire identity, §5.3) to its node.
// Built once during ingest so mutation lookup is O(1); ref is never used as
// a key, since reference designators are not unique (REF**, duplicates are
// legal).
type Index map[string]*Node

// BuildIndex walks root (a parsed kicad_pcb list) and indexes every
// footprint by its identity value. Verified against real corpus files
// (backend/testdata/boards/SOURCES.md): KiCad 9.0 writes a footprint's
// identity as (uuid "..."), quoted; KiCad 7 has no (uuid ...) node at all
// and instead identifies the footprint with (tstamp ...), bare/unquoted.
// Both are checked, uuid first.
func BuildIndex(root *Node) Index {
	idx := make(Index)
	for _, c := range root.Children {
		if c.Kind != KindList || c.Head() != "footprint" {
			continue
		}
		if id := FootprintUUID(c); id != "" {
			idx[id] = c
		}
	}
	return idx
}

// FootprintUUID returns a single footprint node's identity value, or "" if
// it has none. See BuildIndex's doc comment for the uuid/tstamp fallback.
func FootprintUUID(footprint *Node) string {
	idNode := footprint.Child("uuid")
	if idNode == nil {
		idNode = footprint.Child("tstamp")
	}
	if idNode == nil || len(idNode.Children) < 2 {
		return ""
	}
	return atomValue(idNode.Children[1])
}

// FootprintLocked reports whether a footprint's own (locked) attribute is
// set, checked against both real corpus representations (backend/testdata/
// boards/SOURCES.md): KiCad 9 (small.kicad_pcb) writes it as its own child
// list, (locked yes); the 20221018-era format (medium.kicad_pcb) instead
// writes a bare "locked" atom directly in the footprint's own header
// argument list, alongside the library-id string, the same way pad flags
// like "smd" appear. Neither corpus file ever writes (locked no) -- KiCad
// omits the attribute entirely for an unlocked footprint -- so any form
// found is treated as locked.
func FootprintLocked(footprint *Node) bool {
	if l := footprint.Child("locked"); l != nil {
		if len(l.Children) < 2 {
			return true // (locked) with no value: presence alone means locked
		}
		return atomValue(l.Children[1]) != "no"
	}
	for _, c := range footprint.Children {
		if c.Kind == KindAtom && c.Raw == "locked" {
			return true
		}
	}
	return false
}

// AtomValue returns an atom's semantic text: quotes and backslash escapes
// stripped for a quoted atom, the raw text unchanged for a bare atom. This
// is the exported form of atomValue, for other packages (e.g. internal/view)
// that need to read a value like (layer "F.Cu") without caring whether the
// source quoted it.
func AtomValue(n *Node) string { return atomValue(n) }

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
