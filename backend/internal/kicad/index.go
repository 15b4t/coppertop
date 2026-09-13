package kicad

import (
	"strconv"
	"strings"
)

// Index maps a footprint's UUID (the wire identity -- see
// docs/architecture/session-and-protocol.md's "The object model: UUID is
// identity, `ref` is a label") to its node.
// Built once during ingest so mutation lookup is O(1); ref is never used as
// a key, since reference designators are not unique (REF**, duplicates are
// legal).
type Index map[string]Node

// topLevelPathPrefix marks a synthetic, position-derived identity (see
// ResolveTopLevelIdentities) so it can never collide with a real
// (uuid ...)/(tstamp ...) string, which never contains a NUL byte.
const topLevelPathPrefix = "\x00path:"

// topLevelPathIdentity is the derived-path fallback for a root-level node
// with no usable native identity: its 0-based ordinal position among ALL
// of root's direct children (not just kind-matching ones, so the same
// position means the same thing regardless of which caller -- BuildIndex,
// BuildFullIndex, BuildSchematicIndex, internal/view -- is asking).
func topLevelPathIdentity(pos int) string {
	return topLevelPathPrefix + strconv.Itoa(pos)
}

// ResolveTopLevelIdentities computes, in one pass over root's direct
// children, the final identity string for every child keep accepts --
// the shared rule BuildIndex, BuildFullIndex and BuildSchematicIndex all
// apply, and the one internal/view must also apply when it shows/sends a
// node's id externally, so a value shown to a client and a value looked up
// server-side always agree.
//
// The rule: a node's own (uuid ...)/(tstamp ...) value when it is present
// AND unique among ALL of root's children (not merely unique among
// keep-matching ones -- a real uuid is meant to be globally unique, not
// unique-per-kind) -- otherwise a synthetic topLevelPathIdentity fallback.
//
// The fallback covers two real, corpus-confirmed cases, not one:
//
//   - No native identity at all. docs/architecture.md Part III §3.3:
//     filmscanner.kicad_pcb (real, MIT-licensed, on the write allowlist)
//     has real footprint and gr_text nodes with neither field. Previously
//     these were silently omitted from every Index -- untargetable by
//     MOVE_COMPONENT/DELETE_OBJECT/EDIT_OBJECT and invisible to
//     internal/view -- not merely unresolvable by a stale key.
//   - A native identity that collides with a sibling's.
//     blemoisture.kicad_pcb (real, pre-KiCad-6 `(version 20160815)`
//     export) has three separate real (zone ...) nodes sharing the
//     literal legacy placeholder (tstamp 0) -- a real identity collision
//     in the wild, not synthetic test data; KiCad 6 introduced per-object
//     UUIDs specifically because this class of bug was possible in the
//     older tstamp scheme. Keying on "0" as-is would silently alias all
//     three to one Index slot (whichever was walked last); each now gets
//     its own derived key instead.
//
// Position is stable for the life of a parsed Document: root's children
// are only ever appended to, never reordered or spliced
// (docs/architecture.md §3.5), and a faithful structural copy
// (kicad.Document.CopyFrom, used to snapshot overlay.Base -- see
// internal/session/overlay_base.go) preserves child order for the same
// underlying reason byte-exact serialization requires it to. So this key
// means the same thing computed against either document, for any node
// present in both -- the property internal/session/overlay_base.go's
// baseSnapshot depends on for every OTHER node kind already.
//
// Returns both directions: byIdentity for BuildIndex-family callers
// (string -> Node, the shape Index already is), byNode for callers like
// internal/view that hold a Node and need to show/send its id (Node is a
// small comparable value -- a document pointer and an arena index -- so
// it's a valid map key).
func ResolveTopLevelIdentities(root Node, keep func(Node) bool) (byIdentity map[string]Node, byNode map[Node]string) {
	type entry struct {
		node   Node
		native string
	}
	var all []entry
	counts := map[string]int{}
	for c := range root.Children() {
		native := ""
		if c.Kind() == KindList {
			native = NodeIdentity(c)
		}
		if native != "" {
			counts[native]++
		}
		all = append(all, entry{node: c, native: native})
	}
	byIdentity = make(map[string]Node)
	byNode = make(map[Node]string)
	for pos, e := range all {
		if !keep(e.node) {
			continue
		}
		id := e.native
		if id == "" || counts[id] > 1 {
			id = topLevelPathIdentity(pos)
		}
		byIdentity[id] = e.node
		byNode[e.node] = id
	}
	return byIdentity, byNode
}

// BuildIndex walks root (a parsed kicad_pcb list) and indexes every
// footprint by its identity value (see ResolveTopLevelIdentities for the
// native-value-or-derived-path rule). Built once during ingest so
// mutation lookup is O(1); ref is never used as a key, since reference
// designators are not unique (REF**, duplicates are legal). Footprint-only:
// Phase 1's MOVE/ROTATE/FLIP are only ever valid against a footprint, and
// existing code (e.g. Flip's own corpus tests) assumes every entry in this
// index is one. Phase 2's broader object lifecycle protocol (see
// docs/architecture/session-and-protocol.md), which
// needs to reach segment/via/etc. by UUID too, uses BuildFullIndex instead.
func BuildIndex(root Node) Index {
	byIdentity, _ := ResolveTopLevelIdentities(root, func(n Node) bool {
		return n.Kind() == KindList && n.Head() == "footprint"
	})
	return Index(byIdentity)
}

// fullyIndexedTopLevelKinds are the top-level node types Phase 2's object
// lifecycle protocol (see docs/architecture/session-and-protocol.md) can target by UUID via
// BuildFullIndex. Confirmed against real corpus files that segment/via/
// zone/gr_line/gr_text all carry the same identity-field convention as
// footprint (backend/testdata/boards/SOURCES.md): (uuid "...") quoted on
// KiCad 9.0, (tstamp ...) bare on KiCad 7. zone/gr_line/gr_text were added
// once CREATE_ZONE/CREATE_GRAPHIC/CREATE_TEXT landed -- without this, a
// zone/graphic/text that already existed in an *uploaded* board (as
// opposed to one created this session, which Create* adds to Session.Index
// directly) would be untargetable by DELETE_OBJECT/EDIT_OBJECT: a real
// completeness gap this map's own prior comment had already flagged as
// "added when CREATE_ZONE/CREATE_TEXT/CREATE_GRAPHIC land."
var fullyIndexedTopLevelKinds = map[string]bool{
	"footprint": true,
	"segment":   true,
	"via":       true,
	"zone":      true,
	"gr_line":   true,
	"gr_text":   true,
}

// BuildFullIndex is BuildIndex extended to every object type the object
// lifecycle protocol (see docs/architecture/session-and-protocol.md) can create/delete/edit, not just
// footprints. Session uses this (not BuildIndex) for its own Index field,
// since DELETE_OBJECT/EDIT_OBJECT must be able to target any of them, while
// MOVE_COMPONENT/ROTATE_COMPONENT/FLIP_COMPONENT still separately verify
// their target is actually a footprint before proceeding (a via has its own
// (at ...) node too, so without that check a MOVE_COMPONENT sent against a
// via's UUID would silently succeed at the wrong semantic).
func BuildFullIndex(root Node) Index {
	byIdentity, _ := ResolveTopLevelIdentities(root, func(n Node) bool {
		return n.Kind() == KindList && fullyIndexedTopLevelKinds[n.Head()]
	})
	return Index(byIdentity)
}

// schematicIndexedTopLevelKinds are the top-level node types Phase 3's
// schematic object lifecycle protocol (see
// docs/architecture/schematic-editor.md's "The real action set") can target by
// UUID: symbol/wire/junction/label/no_connect/text/sheet, verified against
// real corpus files (backend/testdata/schematics/) to all carry the same
// (uuid ...)/(tstamp ...) identity convention as the PCB side's indexed
// kinds. A separate set from fullyIndexedTopLevelKinds (not a union) since
// a schematic and a board never share one document/index -- keeping them
// apart also means a schematic-only kind (e.g. "symbol") is never
// accidentally indexable against a *board* document, where "symbol" has no
// meaning at all.
var schematicIndexedTopLevelKinds = map[string]bool{
	"symbol":     true,
	"wire":       true,
	"junction":   true,
	"label":      true,
	"no_connect": true,
	"text":       true,
	"sheet":      true,
}

// BuildSchematicIndex is BuildFullIndex's schematic-side counterpart --
// indexes every top-level node schsession.Session can create/delete/edit
// by its identity value.
func BuildSchematicIndex(root Node) Index {
	byIdentity, _ := ResolveTopLevelIdentities(root, func(n Node) bool {
		return n.Kind() == KindList && schematicIndexedTopLevelKinds[n.Head()]
	})
	return Index(byIdentity)
}

// NodeIdentity returns a top-level node's identity value (its (uuid ...) or
// (tstamp ...) child), or "" if it has neither. Generalizes FootprintUUID's
// original uuid/tstamp fallback to any indexed node type, since segment and
// via nodes use the identical convention.
func NodeIdentity(n Node) string {
	idNode := n.Child("uuid")
	if idNode.IsNil() {
		idNode = n.Child("tstamp")
	}
	if idNode.IsNil() || idNode.NumChildren() < 2 {
		return ""
	}
	return atomValue(idNode.ChildAt(1))
}

// FootprintUUID returns a single footprint node's identity value, or "" if
// it has none. Kept as its own name (internal/view reads it specifically
// for footprint metadata) but is now just NodeIdentity under the hood.
func FootprintUUID(footprint Node) string {
	return NodeIdentity(footprint)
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
func FootprintLocked(footprint Node) bool {
	if l := footprint.Child("locked"); !l.IsNil() {
		if l.NumChildren() < 2 {
			return true // (locked) with no value: presence alone means locked
		}
		return atomValue(l.ChildAt(1)) != "no"
	}
	for c := range footprint.Children() {
		if c.Kind() == KindAtom && c.Raw() == "locked" {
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
func AtomValue(n Node) string { return atomValue(n) }

// atomValue returns an atom's semantic text: quotes and backslash escapes
// stripped for a quoted atom, the raw text unchanged for a bare atom. This
// project doesn't yet know whether the corpus writes (uuid ...) as a quoted
// string or a bare token, so both are handled; kept separate from Node.Raw()
// because Raw must stay the exact source text for byte-exact round-trip.
func atomValue(n Node) string {
	raw := n.Raw()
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
