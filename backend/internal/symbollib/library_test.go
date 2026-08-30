package symbollib

import "testing"

func TestNew_LoadsRealSeedLibrary(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	// 5 real .kicad_sym files, several thousand symbols expected (Device
	// alone has 2000+ top-level entries -- see the grep count in this
	// package's design notes); a low floor here just guards against the
	// loader silently finding zero.
	if lib.Len() < 1000 {
		t.Fatalf("expected at least 1000 real symbols loaded, got %d", lib.Len())
	}
	if lib.SourceVersion() != SourceVersion {
		t.Fatalf("SourceVersion() = %q, want %q", lib.SourceVersion(), SourceVersion)
	}
	t.Logf("loaded %d real symbols, source version %q", lib.Len(), lib.SourceVersion())
}

func TestGet_RealResistorSymbol(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	sym, err := lib.Get("Device:R")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if sym.Library != "Device" {
		t.Errorf("Library = %q, want Device", sym.Library)
	}
	if sym.ReferencePrefix != "R" {
		t.Errorf("ReferencePrefix = %q, want R", sym.ReferencePrefix)
	}
	if sym.IsPower {
		t.Error("Device:R should not be a power symbol")
	}
	if sym.PinCount != 2 {
		t.Errorf("PinCount = %d, want 2", sym.PinCount)
	}
	if sym.Def() == nil || len(sym.Def().Pins) != 2 {
		t.Fatalf("Def().Pins = %v, want 2 real pins", sym.Def())
	}
}

func TestGet_RealPowerSymbol(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	sym, err := lib.Get("power:GND")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !sym.IsPower {
		t.Error("power:GND should have IsPower = true")
	}
	if sym.ReferencePrefix != "#PWR" {
		t.Errorf("ReferencePrefix = %q, want #PWR", sym.ReferencePrefix)
	}
	if sym.PinCount != 1 {
		t.Errorf("PinCount = %d, want 1 (a power symbol's single implicit-net pin)", sym.PinCount)
	}
}

// TestGet_RealMultiUnitSymbol verifies UnitCount against a known real
// multi-unit part -- an op-amp package with more than one gate per package,
// the same real fact this project's own render-only viewer already
// verified for complex_hierarchy.kicad_sch's embedded LM358N definition
// (2 units). LM358 itself is seeded here from Amplifier_Operational.kicad_sym.
func TestGet_RealMultiUnitSymbol(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	sym, err := lib.Get("Amplifier_Operational:LM358")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if sym.UnitCount < 2 {
		t.Errorf("UnitCount = %d, want >= 2 for a dual op-amp package", sym.UnitCount)
	}
}

func TestGet_NotFound(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	sym, err := lib.Get("Nonexistent_Library:NoSuchSymbol")
	if err != ErrNotFound {
		t.Fatalf("Get(missing) error = %v, want ErrNotFound", err)
	}
	if sym != nil {
		t.Fatalf("Get(missing) symbol = %v, want nil", sym)
	}
}

func TestAll_EveryIDIsUnique(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool, lib.Len())
	for _, sym := range lib.All() {
		if seen[sym.ID] {
			t.Fatalf("duplicate ID in All(): %s", sym.ID)
		}
		seen[sym.ID] = true
	}
}

func TestSearch_FindsResistorByKeyword(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	results := lib.Search("resistor")
	found := false
	for _, sym := range results {
		if sym.ID == "Device:R" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Search(%q) did not find Device:R among %d results", "resistor", len(results))
	}
}

func TestSearch_FieldQualifiedLibrary(t *testing.T) {
	lib, err := New()
	if err != nil {
		t.Fatal(err)
	}
	results := lib.Search("lib:power")
	if len(results) == 0 {
		t.Fatal("Search(\"lib:power\") returned no results")
	}
	for _, sym := range results {
		if sym.Library != "power" {
			t.Fatalf("Search(\"lib:power\") returned a non-power-library symbol: %s", sym.ID)
		}
	}
}
