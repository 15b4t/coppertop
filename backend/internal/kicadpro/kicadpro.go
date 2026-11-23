// Package kicadpro implements lossless, byte-exact parsing and
// serialization of .kicad_pro project files (JSON), resolving Phase 2's
// OQ-11 (docs/history/plan/phase_02.md §2.2, see also
// docs/architecture/storage-and-revisions.md).
//
// Unlike internal/kicad's hand-rolled lossless tree (Leading/Trailing
// capture over an s-expression grammar), this package uses Go's standard
// encoding/json, configured precisely:
//   - Decoder.UseNumber() preserves each number's exact original literal
//     text (so an untouched "1.0" round-trips as "1.0", not collapsed to
//     "1" the way decoding into float64 would).
//   - Encoder.SetIndent("", "  ") matches KiCad's own 2-space convention.
//   - Encoder.SetEscapeHTML(false) avoids introducing escaping KiCad's own
//     writer doesn't use.
//
// This was verified, not assumed: all 34 real .kicad_pro files shipped by
// this machine's installed KiCad 7.0.11 (kicad-demos + kicad-templates)
// round-trip byte-exact through exactly this configuration, including full
// object-key ordering at every nesting level -- see testdata/SOURCES.md for
// the verification method. KiCad's own writer always emits object keys
// alphabetically sorted, which is exactly what encoding/json does for a
// map[string]interface{}, so no separate key-order capture is needed either.
package kicadpro

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Document is a parsed .kicad_pro file. Root is always map[string]interface{}
// for a well-formed file (every real file observed is a JSON object at top
// level); numeric leaves are json.Number, preserving their exact source
// text until a caller deliberately replaces one.
type Document struct {
	Root any
}

// Parse decodes raw JSON bytes, preserving exact numeric literal text via
// json.Number, and rejects trailing content after the top-level value
// (encoding/json.Unmarshal's own strictness; a bare Decoder would silently
// ignore it).
func Parse(data []byte) (*Document, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("kicadpro: parse: %w", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("kicadpro: parse: unexpected trailing content after top-level value")
	}
	return &Document{Root: root}, nil
}

// Serialize re-encodes doc to match KiCad's own formatting. Any value not
// deliberately replaced since Parse is still the same json.Number/string
// the parser produced, so it reproduces its exact original text.
func Serialize(doc *Document) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc.Root); err != nil {
		return nil, fmt.Errorf("kicadpro: serialize: %w", err)
	}
	return buf.Bytes(), nil
}
