package kicad

import (
	"context"
	"testing"
)

// TestParseSerializeRoundTrip is a synthetic sanity check on hand-written
// input, not the corpus-based T-1 blocking test (§6.4), which requires real
// KiCad-authored files and lives in roundtrip_test.go once the benchmark
// corpus is sourced.
func TestParseSerializeRoundTrip(t *testing.T) {
	cases := []string{
		"(kicad_pcb (version 20240108) (generator \"pcbnew\"))\n",
		"(kicad_pcb\n  (version 20240108)\n  (generator \"pcbnew\")\n  (footprint \"R_0603\" (at 10.5 20.25 90) (uuid 8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001))\n)\n",
		`(kicad_pcb (gr_text "line1\nline2 \"quoted\"" (at 0 0)))` + "\n",
		"(kicad_pcb)",  // no trailing newline
		"(kicad_pcb )", // whitespace before close paren
	}

	for _, src := range cases {
		doc, err := Parse(context.Background(), src)
		if err != nil {
			t.Fatalf("Parse(%q) error: %v", src, err)
		}
		got := Serialize(doc)
		if got != src {
			t.Errorf("round-trip mismatch:\n  input:  %q\n  output: %q", src, got)
		}
	}
}

func TestParseRejectsNonKicadPcb(t *testing.T) {
	_, err := Parse(context.Background(), "(kicad_sch (version 1))")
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

	_, err := Parse(context.Background(), src)
	if err == nil {
		t.Fatal("expected max-depth error, got nil")
	}
}

func TestParseRejectsUnterminatedString(t *testing.T) {
	_, err := Parse(context.Background(), `(kicad_pcb (gr_text "unterminated))`)
	if err == nil {
		t.Fatal("expected unterminated-string error, got nil")
	}
}

func TestHead(t *testing.T) {
	doc, err := Parse(context.Background(), "(kicad_pcb (at 1 2 3))")
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Root.Head(); got != "kicad_pcb" {
		t.Errorf("Head() = %q, want kicad_pcb", got)
	}
	// Children[0] is the head atom ("kicad_pcb") itself; the "(at ...)"
	// list is the next child.
	at := doc.Root.Children[1]
	if got := at.Head(); got != "at" {
		t.Errorf("Head() = %q, want at", got)
	}
}
