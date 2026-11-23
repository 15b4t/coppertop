package kicad

import (
	"context"
	"os"
	"testing"
)

func TestIsSupportedSchematicVersion(t *testing.T) {
	if !IsSupportedSchematicVersion("20221206") {
		t.Error("20221206 (KiCad 7, Arduino_Uno.kicad_sch) should be supported")
	}
	if !IsSupportedSchematicVersion("20230121") {
		t.Error("20230121 (KiCad 7, complex_hierarchy/ampli_ht.kicad_sch) should be supported")
	}
	if IsSupportedSchematicVersion("99999999") {
		t.Error("an unrecognized version must not be supported")
	}
}

// TestSchematicCorpusVersionsAreAllowlisted mirrors versions_test.go's
// TestCorpusVersionsAreAllowlisted for the schematic corpus -- catches the
// allowlist and testdata/schematics drifting apart.
func TestSchematicCorpusVersionsAreAllowlisted(t *testing.T) {
	entries, err := os.ReadDir("../../testdata/schematics")
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading testdata/schematics: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || len(e.Name()) < len(".kicad_sch") || e.Name()[len(e.Name())-len(".kicad_sch"):] != ".kicad_sch" {
			continue
		}
		src, err := os.ReadFile("../../testdata/schematics/" + e.Name())
		if err != nil {
			if os.IsNotExist(err) {
				t.Skip("test data not present; run scripts/fetch-test-boards.sh")
			}
			t.Fatal(err)
		}
		doc, err := ParseAsSchematic(context.Background(), string(src))
		if err != nil {
			t.Fatalf("%s: ParseAsSchematic: %v", e.Name(), err)
		}
		versionNode := doc.Root().Child("version")
		if versionNode.IsNil() || versionNode.NumChildren() < 2 {
			t.Fatalf("%s: no (version ...) node", e.Name())
		}
		version := versionNode.ChildAt(1).Raw()
		if !IsSupportedSchematicVersion(version) {
			t.Errorf("%s: version %q is not on the schematic allowlist", e.Name(), version)
		}
	}
}
