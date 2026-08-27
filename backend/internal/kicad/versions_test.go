package kicad

import (
	"context"
	"os"
	"testing"
)

func TestIsSupportedVersion(t *testing.T) {
	if !IsSupportedVersion("20241229") {
		t.Error("20241229 (KiCad 9.0) should be supported")
	}
	if IsSupportedVersion("99999999") {
		t.Error("an unrecognized version must not be supported")
	}
}

// TestCorpusVersionsAreAllowlisted checks that every sourced corpus file's
// own (version ...) value is actually on the allowlist -- catches the
// allowlist and the corpus drifting apart.
func TestCorpusVersionsAreAllowlisted(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/boards")
	if err != nil {
		t.Fatalf("reading testdata/boards: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || len(e.Name()) < len(".kicad_pcb") || e.Name()[len(e.Name())-len(".kicad_pcb"):] != ".kicad_pcb" {
			continue
		}
		src, err := os.ReadFile("../../testdata/boards/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		doc, err := Parse(context.Background(), string(src))
		if err != nil {
			t.Fatalf("%s: Parse: %v", e.Name(), err)
		}
		versionNode := doc.Root().Child("version")
		if versionNode.IsNil() || versionNode.NumChildren() < 2 {
			t.Fatalf("%s: no (version ...) node", e.Name())
		}
		version := versionNode.ChildAt(1).Raw()
		if !IsSupportedVersion(version) {
			t.Errorf("%s: version %q is not on the allowlist", e.Name(), version)
		}
	}
}
