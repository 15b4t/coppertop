package overlay

import "github.com/15b4t/pcb_design_ai/backend/internal/kicad"

// Base wraps an immutable parsed document. Serialize only ever calls
// Base.Root's read-only accessors (Children, Leading, Raw, Trailing, Kind,
// Head) plus kicad.NodeIdentity -- nothing in this package ever calls a
// mutating method on Base.
type Base struct {
	Root kicad.Node
}

// NodeIdentity identifies an existing node by its real (uuid ...)/
// (tstamp ...) value (the top-level kinds kicad.BuildFullIndex/
// BuildSchematicIndex already cover -- see internal/kicad/create.go's
// flatShapeKinds-adjacent fullyIndexedTopLevelKinds/
// schematicIndexedTopLevelKinds), or the RootIdentity sentinel meaning "the
// document root itself" as a create target.
type NodeIdentity string

// RootIdentity is the sentinel FieldPatch.Target/CreatedSubtree.Parent
// value meaning "the document root," never a real (uuid ...)/(tstamp ...)
// value. Deliberately not the empty string: a node with no identity at all
// (e.g. an ordinary (at X Y) value-list) also reports "" from
// kicad.NodeIdentity, and colliding the two would make every un-identified
// node in the tree an accidental match for a root-targeted patch or
// create.
const RootIdentity NodeIdentity = "\x00root"

// FieldPatch overwrites one existing argument of an existing, identified
// node's own field -- Target identifies the node (see NodeIdentity), Path
// is the sequence of child-list head names to descend through from Target
// to reach the value's actual container (e.g. []string{"stroke", "width"}
// for a gr_line's stroke width; an empty Path for a field that is Target's
// own direct child, e.g. a segment's own (width W)), mirroring
// kicad.DescendPath's exact walk. ArgIndex selects which child of the
// resulting node to set (almost always 1, KiCad's single-value convention,
// except a (size H H) node's two identical arguments, which need ArgIndex
// 1 and 2 set via two separate FieldPatch entries -- see
// internal/session/edit.go's real gr_text height edit for the precedent
// this mirrors).
//
// Value is the already-formatted raw text: numbers via the existing
// kicad.FormatNumber, strings via the existing kicad.QuoteString, computed
// by the caller. This package never formats a value itself -- it only
// substitutes already-formatted text, so it can never grow a second,
// inconsistent formatting convention.
type FieldPatch struct {
	Target   NodeIdentity
	Path     []string
	ArgIndex int
	Value    string
}

// Tombstone marks an existing, identified node as deleted: it and its
// whole subtree are omitted from Serialize's output. Removing a Tombstone
// (simply not including it in the next Serialize call) makes the node
// reappear at exactly its original position, since Base is never
// restructured -- no positional bookkeeping is needed, unlike
// internal/session's current array-index-based undo-of-delete.
type Tombstone struct {
	Target NodeIdentity
}

// CreatedSubtree inserts a brand-new node as the last child of Parent.
// Always end-appended, never spliced into a specific position among Base's
// real children -- docs/architecture.md Part III §3.5 establishes
// top-level order isn't semantically meaningful to KiCad, so
// deterministic-but-arbitrary (SequencePosition) is sufficient.
// SequencePosition is the sort key used to order CreatedSubtrees that
// share one Parent, deterministically, regardless of what order the
// Overlays that produced them are merged in -- this, not node content, is
// what order-independence under concurrent creation actually needs.
type CreatedSubtree struct {
	Parent           NodeIdentity
	SequencePosition string
	// Build returns a freshly built, unattached subtree in its own scratch
	// *kicad.Document (kicad.NewDocument()) -- never in Base's own
	// document, so Serialize never allocates into Base at all; Base really
	// is only ever read.
	Build func() kicad.Node
}

// Overlay is one actor's independently-authored set of pending edits over
// a shared Base. Serialize accepts any number of Overlays and must produce
// identical bytes regardless of the order they're passed in, or the order
// their own Patches/Deletes/Creates slices are built in.
type Overlay struct {
	Patches []FieldPatch
	Deletes []Tombstone
	Creates []CreatedSubtree
}
