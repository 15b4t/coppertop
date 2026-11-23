// Package overlay implements the base+overlay model from docs/architecture.md
// Part III: an immutable, shared Base tree plus one or more independently
// authored Overlays (field patches, tombstones, created subtrees), merged
// only at serialization time.
//
// This promotes internal/kicad/overlayspike's already-corpus-verified
// mechanism (docs/history/spikes/track1_overlay_formatting_spike.md) into a
// production package, not a fresh design: Serialize's order-independence
// and base-derived formatting are the same properties that spike measured
// against the full real corpus, PASS on both real format families. Two
// real differences from the spike, found while checking this package
// against internal/session's actual EDIT_OBJECT/DELETE_OBJECT surface
// (Track 4.1):
//
//  1. FieldPatch carries a Path, not a flat Head. The spike only reached a
//     node's own direct single-value children (e.g. a footprint's own
//     (at X Y)). Real EDIT_OBJECT (internal/session/edit.go) already edits
//     nested fields -- a gr_line's stroke.width, a gr_text's
//     effects.font.size/thickness, a zone's connect_pads.clearance --
//     addressed the same way kicad.SetNestedValue/DescendPath already do:
//     a sequence of child-list head names to descend through, ending at
//     the node whose ChildAt(ArgIndex) is the actual value being set.
//     Value is the already-formatted raw text (kicad.FormatNumber for a
//     number, kicad.QuoteString for a string), computed by the caller, so
//     this package stays a pure text-substitution layer and never owns a
//     second formatting convention.
//
//  2. Deletion needs no positional bookkeeping. internal/session's current
//     DELETE_OBJECT captures both a removed node's identity AND its array
//     index, purely to reproduce exact pre-delete byte order on undo
//     (internal/session/structural.go). Under base+overlay this need
//     disappears: Base is never restructured, so removing a Tombstone for
//     a base node makes it reappear at its original position for free --
//     Serialize just stops skipping it. No index to capture or restore.
//
// A third, real finding from this package's own corpus test
// (TestNodeIdentityCoverageAcrossCorpus), answering docs/architecture.md
// Part III §3.3's open question: NOT every indexed-kind node in every
// real, currently-supported board carries a native (uuid ...)/
// (tstamp ...) identity. filmscanner.kicad_pcb (real, MIT-licensed,
// version 20221018 -- on the write allowlist) has real footprint and
// gr_text nodes with neither field; blemoisture.kicad_pcb (real,
// pre-KiCad-6) has three real zone nodes sharing one colliding legacy
// tstamp value. **Resolved**: kicad.ResolveTopLevelIdentities implements
// the architecture doc's own anticipated "child-index chain from root"
// fallback -- a node's ordinal position among root's children when its
// native value is empty or shared with a sibling -- and
// BuildIndex/BuildFullIndex/BuildSchematicIndex all use it now. This
// package's own Serialize is unaffected: it never targets these nodes by
// identity in the first place (see writeNode's use of kicad.NodeIdentity
// directly), and internal/session/overlay_base.go's ambiguity check
// (findAmbiguousIdentities) now treats "no native identity" the same
// safe way it already treated a real collision -- rebase rather than
// trust a shared/absent key.
package overlay
