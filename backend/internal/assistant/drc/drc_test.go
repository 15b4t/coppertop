package drc

import "testing"

const sample = `{"kicad_version":"9.0.0","violations":[
 {"type":"clearance","severity":"error","description":"c","items":[{"description":"a","uuid":"u1","pos":{"x":1,"y":2}},{"description":"b","uuid":"u2","pos":{"x":3,"y":4}}]},
 {"type":"silk_overlap","severity":"warning","description":"s","items":[{"uuid":"u3"}]},
 {"type":"shorting_items","severity":"error","description":"x","items":[{"uuid":"u4"},{"uuid":"u5"}]}],
 "unconnected_items":[{"type":"unconnected_items","severity":"error","description":"u","items":[{"uuid":"u6"},{"uuid":"u7"}]}]}`

func TestParseCategoriesAndCounts(t *testing.T) {
	r, err := Parse([]byte(sample), "b")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{CatClearance, CatOther, CatShort, CatUnrouted}
	for i, v := range r.Violations {
		if v.Category != want[i] {
			t.Errorf("violation %d (%s): category %s, want %s", i, v.Type, v.Category, want[i])
		}
	}
	if !r.Violations[3].Unrouted || r.Violations[0].Unrouted {
		t.Error("unrouted flag wrong")
	}
	if r.ErrorCount() != 3 || r.Counts()["warning"] != 1 {
		t.Errorf("counts %+v", r.Counts())
	}
	if r.Violations[0].ID != "v1" || r.Violations[3].ID != "v4" {
		t.Error("ids not sequential in report order")
	}
	if r.Violations[0].Items[1].X != 3 {
		t.Error("item position lost")
	}
}

func TestFingerprintIgnoresItemOrderAndPosition(t *testing.T) {
	a := Violation{Type: "clearance", Items: []Item{{UUID: "a", X: 1}, {UUID: "b"}}}
	b := Violation{Type: "clearance", Items: []Item{{UUID: "b"}, {UUID: "a", X: 99}}}
	c := Violation{Type: "shorting_items", Items: []Item{{UUID: "a"}, {UUID: "b"}}}
	if fingerprint(a) != fingerprint(b) {
		t.Error("same objects must fingerprint equal regardless of order/position")
	}
	if fingerprint(a) == fingerprint(c) {
		t.Error("different type must differ")
	}
}

func TestCompareMultiset(t *testing.T) {
	mk := func(typ string, ids ...string) Violation {
		v := Violation{Type: typ}
		for _, id := range ids {
			v.Items = append(v.Items, Item{UUID: id})
		}
		v.Fingerprint = fingerprint(v)
		return v
	}
	before := Report{Violations: []Violation{mk("clearance", "a", "b"), mk("clearance", "a", "b"), mk("shorting_items", "c", "d")}}
	after := Report{Violations: []Violation{mk("clearance", "a", "b"), mk("clearance", "e", "f")}}
	d := Compare(before, after)
	if len(d.Unchanged) != 1 || len(d.Introduced) != 1 || len(d.Cleared) != 2 {
		t.Fatalf("unchanged=%d introduced=%d cleared=%d", len(d.Unchanged), len(d.Introduced), len(d.Cleared))
	}
}

func TestParseRejectsGarbage(t *testing.T) {
	if _, err := Parse([]byte("not json"), ""); err == nil {
		t.Fatal("want error")
	}
}

func TestUnroutedFingerprintIsPerNetNotPerPairing(t *testing.T) {
	mk := func(typ string, items ...Item) Violation { return Violation{Type: typ, Unrouted: true, Items: items} }
	a := mk("unconnected_items", Item{UUID: "p1", Description: "Pad 2 [/GRN+] of Q2 on F.Cu"}, Item{UUID: "t1", Description: "Track [/GRN+] on F.Cu, length 1.5 mm"})
	b := mk("unconnected_items", Item{UUID: "p9", Description: "Pad 5 [/GRN+] of Q7 on F.Cu"}, Item{UUID: "t9", Description: "Track [/GRN+] on F.Cu, length 3 mm"})
	c := mk("unconnected_items", Item{UUID: "p1", Description: "Pad 2 [/RED+] of Q2 on F.Cu"}, Item{UUID: "t1", Description: "Track [/RED+] on F.Cu, length 1.5 mm"})
	if fingerprint(a) != fingerprint(b) {
		t.Error("the same net's gap with a different pad pairing must fingerprint equal")
	}
	if fingerprint(a) == fingerprint(c) {
		t.Error("a different net must differ")
	}
	// A second gap on the same net still shows up as introduced (multiset count).
	for _, v := range []*Violation{&a, &b} {
		v.Fingerprint = fingerprint(*v)
	}
	d := Compare(Report{Violations: []Violation{a}}, Report{Violations: []Violation{a, b}})
	if len(d.Introduced) != 1 || len(d.Unchanged) != 1 {
		t.Fatalf("a second gap on the same net must be introduced: %+v", d)
	}
	// No net in the descriptions: fall back to the uuid pair rather than collapsing everything.
	x := mk("unconnected_items", Item{UUID: "a"}, Item{UUID: "b"})
	y := mk("unconnected_items", Item{UUID: "a"}, Item{UUID: "c"})
	if fingerprint(x) == fingerprint(y) {
		t.Error("without net names the fingerprint must still distinguish uuid pairs")
	}
}
