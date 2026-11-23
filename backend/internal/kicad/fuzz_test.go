package kicad

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// FuzzParse is the blocking fuzz test (T-9, docs/history/plan/phase_01.md §10.2):
// adversarial input must not panic, OOM, or stack-overflow. The size/depth/
// token guards in parser.go and lexer.go (see
// docs/architecture/kicad-format-and-parsing.md's "Adversarial-input
// hardening") are exactly what this is meant to exercise.
func FuzzParse(f *testing.F) {
	seeds := []string{
		"(kicad_pcb)",
		"(kicad_pcb (version 1))",
		`(kicad_pcb (gr_text "a\"b\\c"))`,
		"(kicad_pcb (",
		"(kicad_pcb))",
		")(",
		"",
		"(",
		")",
		`(kicad_pcb (gr_text "unterminated)`,
		"(kicad_pcb " + string(make([]byte, 1000)),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	entries, err := os.ReadDir("../../testdata/boards")
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".kicad_pcb" {
				continue
			}
			src, err := os.ReadFile(filepath.Join("../../testdata/boards", e.Name()))
			if err == nil {
				f.Add(string(src))
			}
		}
	}

	f.Fuzz(func(_ *testing.T, src string) {
		_, _ = ParseAsPCB(context.Background(), src)
	})
}
