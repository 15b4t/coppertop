package kicad

import "strconv"

// NetField is one (net ...) child's parsed value. KiCad has used two
// incompatible shapes for it, both handled by ReadNetField:
//   - Pre-v10 (every format this project supported before this file):
//     (net N) on segment/via, (net N "NAME") on pad, and a separate
//     (net N) + (net_name "NAME") sibling pair on zone -- always a numeric
//     code, optionally paired with a name.
//   - KiCad v10 (verified 2026-08-31 via real kicad-cli 10.0.6's own
//     `pcb upgrade`, run against SPIRIT-org/SPIRIT's real
//     cm5-carrier.kicad_pcb and this project's own testdata/boards corpus):
//     every one of those becomes a single (net "NAME") -- a bare name, no
//     numeric code anywhere, and the board root's own (net N "NAME")
//     declaration table is removed entirely. Confirmed across pad,
//     segment, via, and zone alike; there is no longer a per-kind
//     distinction to make.
type NetField struct {
	Code    int
	Name    string
	HasCode bool
}

// ReadNetField parses a (net ...) node generically, accepting either real
// shape. ok is false only when netNode isn't a usable net field at all (nil,
// or missing its value argument).
func ReadNetField(netNode Node) (NetField, bool) {
	if netNode.IsNil() || netNode.NumChildren() < 2 {
		return NetField{}, false
	}
	first := atomValue(netNode.ChildAt(1))
	if code, err := strconv.Atoi(first); err == nil {
		f := NetField{Code: code, HasCode: true}
		if netNode.NumChildren() >= 3 {
			f.Name = atomValue(netNode.ChildAt(2))
		}
		return f, true
	}
	// Not numeric: v10's name-only shape.
	return NetField{Name: first}, true
}

// NetTable resolves a (net ...) field to a stable per-document integer
// code, making KiCad's two incompatible net-identity representations (see
// NetField) look the same to the rest of this codebase, which has always
// carried net identity as an int end-to-end (session params, the WS
// protocol, the frontend's net-highlight panel). A pre-v10 document's real
// declared codes are used unchanged -- zero behavior change from before
// this file existed. A v10 document (recognized by the absence of any
// root-level (net ...) declaration) instead gets codes synthesized by
// first-seen order across every pad/segment/via/zone/arc, with net ""
// always mapping to 0 to match this codebase's pre-existing "0 = no net"
// convention throughout (view.buffers.go, the protocol, etc). These
// synthesized codes are this platform's own invention, scoped to one
// loaded document/session -- they are never written back into a pre-v10-
// shaped (net N) field, and Synthesized() tells write-side code
// (kicad.Document's NewSegment/NewVia/NewZone) to instead write the v10
// name-only shape for a document built with one.
type NetTable struct {
	codeOf map[string]int
	nameOf map[int]string
	synth  bool
}

// BuildNetTable scans root once. Cheap, and safe to call more than once on
// an unchanged tree, but callers that need one stable table across a
// session's lifetime (internal/session.Session, view.Project) should build
// it once at load time and share it -- not rebuild it per mutation or per
// request.
func BuildNetTable(root Node) *NetTable {
	nt := &NetTable{
		codeOf: map[string]int{"": 0},
		nameOf: map[int]string{0: ""},
	}

	declaredAny := false
	for c := range root.Children() {
		if c.Kind() != KindList || c.Head() != "net" || c.NumChildren() < 2 {
			continue
		}
		code, err := strconv.Atoi(atomValue(c.ChildAt(1)))
		if err != nil {
			continue
		}
		name := ""
		if c.NumChildren() >= 3 {
			name = atomValue(c.ChildAt(2))
		}
		nt.codeOf[name] = code
		nt.nameOf[code] = name
		declaredAny = true
	}
	if declaredAny {
		return nt
	}

	// No root declaration table: either a v10 document, or a genuinely
	// net-free one (e.g. NewBlankBoard) -- either way, derive whatever
	// nets actually exist by first-seen order across the real content.
	nt.synth = true
	next := 1
	see := func(netNode Node) {
		f, ok := ReadNetField(netNode)
		if !ok || f.Name == "" {
			return
		}
		if _, exists := nt.codeOf[f.Name]; exists {
			return
		}
		nt.codeOf[f.Name] = next
		nt.nameOf[next] = f.Name
		next++
	}
	for c := range root.Children() {
		if c.Kind() != KindList {
			continue
		}
		switch c.Head() {
		case "segment", "via", "zone", "arc":
			see(c.Child("net"))
		case "footprint":
			for p := range c.Children() {
				if p.Kind() == KindList && p.Head() == "pad" {
					see(p.Child("net"))
				}
			}
		}
	}
	return nt
}

// Code resolves a (net ...) node to this table's stable integer code. A
// field that carries its own numeric code (every pre-v10 shape) is trusted
// verbatim, exactly as before this table existed, regardless of whether a
// root declaration table was found -- e.g. a hand-built fragment missing
// one still gets its net codes read correctly, not forced through the
// name-keyed synthesis meant for v10's actually-nameless fields. Only a
// genuinely name-only field (v10) resolves via the synthesized table.
func (t *NetTable) Code(netNode Node) int {
	f, ok := ReadNetField(netNode)
	if !ok {
		return 0
	}
	if f.HasCode {
		return f.Code
	}
	return t.codeOf[f.Name]
}

// Name resolves a numeric code back to its net name ("" for 0 or unknown).
func (t *NetTable) Name(code int) string { return t.nameOf[code] }

// Synthesized reports whether this table's codes are this platform's own
// invention (a v10 document, or one with no nets at all) rather than
// KiCad's own declared codes -- write-side code uses this to decide which
// (net ...) shape to emit for a newly created node (see NewSegment/NewVia/
// NewZone).
func (t *NetTable) Synthesized() bool { return t.synth }

// Names returns the full code(as string)->name map for BOARD_LOAD_META's
// nets field.
func (t *NetTable) Names() map[string]string {
	out := make(map[string]string, len(t.nameOf))
	for code, name := range t.nameOf {
		out[strconv.Itoa(code)] = name
	}
	return out
}
