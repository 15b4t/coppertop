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
// allowlist and the corpus drifting apart. A version in LegacyExcludedVersions
// is a known, permanent, documented exclusion (legacy (module ...) node
// shape), not a gap -- flagged via t.Logf so it's visible, not silently
// skipped, but it must not fail the build the way a genuinely new,
// unlisted version should.
func TestCorpusVersionsAreAllowlisted(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/boards")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading testdata/boards: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || len(e.Name()) < len(".kicad_pcb") || e.Name()[len(e.Name())-len(".kicad_pcb"):] != ".kicad_pcb" {
			continue
		}
		src, err := os.ReadFile("../../testdata/boards/" + e.Name())
		if err != nil {
			if os.IsNotExist(err) {
				t.Skip("test data not present; run scripts/fetch-test-boards.sh")
			}
			t.Fatal(err)
		}
		doc, err := ParseAsPCB(context.Background(), string(src))
		if err != nil {
			t.Fatalf("%s: Parse: %v", e.Name(), err)
		}
		versionNode := doc.Root().Child("version")
		if versionNode.IsNil() || versionNode.NumChildren() < 2 {
			t.Fatalf("%s: no (version ...) node", e.Name())
		}
		version := versionNode.ChildAt(1).Raw()
		if IsSupportedVersion(version) {
			continue
		}
		if LegacyExcludedVersions[version] {
			t.Logf("%s: version %q is a known, permanent exclusion (legacy (module ...) shape), not a gap", e.Name(), version)
			continue
		}
		t.Errorf("%s: version %q is not on the allowlist and not a documented exclusion", e.Name(), version)
	}
}
