package footprintlib

import "testing"

func TestNew_LoadsRealSeedLibrary(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if lib.Len() < 900 {
		t.Fatalf("expected at least 900 real footprints loaded, got %d", lib.Len())
	}
	if lib.SourceVersion() != SourceVersion {
		t.Fatalf("SourceVersion() = %q, want %q", lib.SourceVersion(), SourceVersion)
	}
	t.Logf("loaded %d real footprints, source version %q", lib.Len(), lib.SourceVersion())
}

func TestGet_RealResistorFootprint(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	fp, err := lib.Get("Resistor_SMD:R_0805_2012Metric")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if fp.Library != "Resistor_SMD" {
		t.Errorf("Library = %q, want Resistor_SMD", fp.Library)
	}
	if fp.Name != "R_0805_2012Metric" {
		t.Errorf("Name = %q, want R_0805_2012Metric", fp.Name)
	}
	if fp.Description == "" {
		t.Error("expected a non-empty description from the real (descr ...) node")
	}
	if len(fp.Tags) == 0 || fp.Tags[0] != "resistor" {
		t.Errorf("Tags = %v, want [\"resistor\"]", fp.Tags)
	}
	if len(fp.Attrs) == 0 || fp.Attrs[0] != "smd" {
		t.Errorf("Attrs = %v, want [\"smd\"]", fp.Attrs)
	}
	if fp.PadCount != 2 {
		t.Errorf("PadCount = %d, want 2", fp.PadCount)
	}
}

// TestGet_RealFootprintWithoutTagsOrDescr verifies the loader tolerates
// real files that omit (descr ...) or (tags ...) entirely -- confirmed
// present in the real seed (Package_SO.pretty's older-generation files) --
// rather than assuming every real file has both.
func TestGet_RealFootprintWithoutTagsOrDescr(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, fp := range lib.All() {
		if fp.Description == "" || len(fp.Tags) == 0 {
			found = true
			break
		}
	}
	if !found {
		t.Skip("no real seed file without descr/tags was found in this seed set -- not a bug, just nothing to exercise here")
	}
}

func TestGet_NotFound(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	fp, err := lib.Get("Nonexistent_Library:NoSuchFootprint")
	if err != ErrNotFound {
		t.Fatalf("Get(missing) error = %v, want ErrNotFound", err)
	}
	if fp != nil {
		t.Fatalf("Get(missing) footprint = %v, want nil", fp)
	}
}

func TestAll_EveryIDIsUnique(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool, lib.Len())
	for _, fp := range lib.All() {
		if seen[fp.ID] {
			t.Fatalf("duplicate ID in All(): %s", fp.ID)
		}
		seen[fp.ID] = true
	}
}
