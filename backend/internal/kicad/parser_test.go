package kicad

import (
	"context"
	"testing"
)

// TestParseSerializeRoundTrip is a synthetic sanity check on hand-written
// input, not the corpus-based T-1 blocking test (docs/history/plan/phase_01.md
// §10.2), which requires real KiCad-authored files and lives in
// roundtrip_test.go once the benchmark corpus is sourced.
func TestParseSerializeRoundTrip(t *testing.T) {
	cases := []string{
		"(kicad_pcb (version 20240108) (generator \"pcbnew\"))\n",
		"(kicad_pcb\n  (version 20240108)\n  (generator \"pcbnew\")\n  (footprint \"R_0603\" (at 10.5 20.25 90) (uuid 8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001))\n)\n",
		`(kicad_pcb (gr_text "line1\nline2 \"quoted\"" (at 0 0)))` + "\n",
		"(kicad_pcb)",  // no trailing newline
		"(kicad_pcb )", // whitespace before close paren
	}

	for _, src := range cases {
		doc, err := ParseAsPCB(context.Background(), src)
		if err != nil {
			t.Fatalf("ParseAsPCB(%q) error: %v", src, err)
		}
		got := Serialize(doc)
		if got != src {
			t.Errorf("round-trip mismatch:\n  input:  %q\n  output: %q", src, got)
		}
	}
}

func TestParseRejectsNonKicadPcb(t *testing.T) {
	_, err := ParseAsPCB(context.Background(), "(kicad_sch (version 1))")
	if err == nil {
		t.Fatal("expected error for non-kicad_pcb first token, got nil")
	}
}

func TestParseRejectsMaxDepth(t *testing.T) {
	src := "(kicad_pcb "
	for i := 0; i < MaxDepth+2; i++ {
		src += "("
	}
	for i := 0; i < MaxDepth+2; i++ {
		src += ")"
	}
	src += ")"

	_, err := ParseAsPCB(context.Background(), src)
	if err == nil {
		t.Fatal("expected max-depth error, got nil")
	}
}

func TestParseRejectsUnterminatedString(t *testing.T) {
	_, err := ParseAsPCB(context.Background(), `(kicad_pcb (gr_text "unterminated))`)
	if err == nil {
		t.Fatal("expected unterminated-string error, got nil")
	}
}

func TestHead(t *testing.T) {
	doc, err := ParseAsPCB(context.Background(), "(kicad_pcb (at 1 2 3))")
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Root().Head(); got != "kicad_pcb" {
		t.Errorf("Head() = %q, want kicad_pcb", got)
	}
	// Children[0] is the head atom ("kicad_pcb") itself; the "(at ...)"
	// list is the next child.
	at := doc.Root().ChildAt(1)
	if got := at.Head(); got != "at" {
		t.Errorf("Head() = %q, want at", got)
	}
}

// TestParseRootHead covers Parse's generalized root check: the head must
// match wantRoot, "" accepts any head, and ParseAsPCB still pins "kicad_pcb"
// so the board-upload path cannot accept a schematic or a footprint file.
func TestParseRootHead(t *testing.T) {
	const sch = `(kicad_sch (version 20230121) (paper "A4"))`
	const mod = `(footprint "R_0805" (layer "F.Cu"))`
	const pcb = `(kicad_pcb (version 20221018))`

	for _, tc := range []struct {
		name, src, wantRoot string
		wantErr             bool
	}{
		{"schematic as schematic", sch, RootKiCadSch, false},
		{"footprint as footprint", mod, RootFootprint, false},
		{"board as board", pcb, RootKiCadPCB, false},
		{"schematic as board", sch, RootKiCadPCB, true},
		{"board as schematic", pcb, RootKiCadSch, true},
		{"any head accepted", sch, "", false},
		{"any head accepted, footprint", mod, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse(context.Background(), tc.src, tc.wantRoot)
			switch {
			case tc.wantErr && err == nil:
				t.Fatalf("Parse(%q, %q) succeeded, want an error", tc.src, tc.wantRoot)
			case !tc.wantErr && err != nil:
				t.Fatalf("Parse(%q, %q): %v", tc.src, tc.wantRoot, err)
			case tc.wantErr:
				return
			}
			if got := Serialize(doc); got != tc.src {
				t.Fatalf("round-trip mismatch:\n want %q\n  got %q", tc.src, got)
			}
		})
	}

	// ParseAsPCB is Parse pinned to the board head: this is the upload
	// path's safety property, so it gets its own explicit assertion.
	if _, err := ParseAsPCB(context.Background(), sch); err == nil {
		t.Fatal("ParseAsPCB accepted a .kicad_sch source; the board path must reject it")
	}
	if _, err := ParseAsPCB(context.Background(), mod); err == nil {
		t.Fatal("ParseAsPCB accepted a .kicad_mod source; the board path must reject it")
	}
}
