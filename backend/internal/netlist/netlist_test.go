package netlist

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "netlists", name))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(b)
}

// TestParseAndExtract_ArduinoUno verifies against a real, unmodified
// kicad-cli netlist export (testdata/netlists/SOURCES.md) -- counts
// independently grep-verified against the same file, not just re-derived
// from this package's own parsing.
func TestParseAndExtract_ArduinoUno(t *testing.T) {
	src := readFixture(t, "Arduino_Uno.net")
	doc, err := ParseSource(context.Background(), src)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	nl, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if len(nl.Components) != 4 {
		t.Errorf("len(Components) = %d, want 4 (J1-J4; power-flag symbols correctly excluded)", len(nl.Components))
	}
	if len(nl.Nets) != 28 {
		t.Errorf("len(Nets) = %d, want 28", len(nl.Nets))
	}

	j1, ok := findComponent(nl.Components, "J1")
	if !ok {
		t.Fatal("component J1 not found")
	}
	if j1.Value != "Power" {
		t.Errorf("J1.Value = %q, want Power", j1.Value)
	}
	if j1.Footprint != "Connector_PinSocket_2.54mm:PinSocket_1x08_P2.54mm_Vertical" {
		t.Errorf("J1.Footprint = %q, want the real PinSocket_1x08 footprint", j1.Footprint)
	}

	threeV3, ok := findNet(nl.Nets, "+3V3")
	if !ok {
		t.Fatal("net +3V3 not found")
	}
	if threeV3.Code != "1" {
		t.Errorf("+3V3 net code = %q, want 1", threeV3.Code)
	}
	if len(threeV3.Nodes) != 1 || threeV3.Nodes[0].Ref != "J1" || threeV3.Nodes[0].Pin != "4" {
		t.Errorf("+3V3 nodes = %+v, want one node {J1, pin 4}", threeV3.Nodes)
	}
}

// TestExtractEmptyNetlistNormalizesSlices guards the real bug this class of
// mistake already caused once (cmd/server/syncpcb.go's ToAdd field): Go's
// json.Marshal renders a nil slice as `null`, not `[]`, and every consumer
// of this endpoint reads .components.length/.nets.length unconditionally.
// Asserts the raw JSON body, not a decoded Go struct -- decoding back into
// []Component/[]Net would silently accept either `null` or `[]` and never
// catch this the way a real frontend fetch does.
func TestExtractEmptyNetlistNormalizesSlices(t *testing.T) {
	doc, err := ParseSource(context.Background(), `(export (version "E") (design) (components) (nets))`)
	if err != nil {
		t.Fatalf("ParseSource: %v", err)
	}
	nl, err := Extract(doc)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	b, err := json.Marshal(nl)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	body := string(b)
	if !strings.Contains(body, `"components":[]`) {
		t.Errorf("body = %s, want \"components\":[] (not null)", body)
	}
	if !strings.Contains(body, `"nets":[]`) {
		t.Errorf("body = %s, want \"nets\":[] (not null)", body)
	}
}

func findComponent(cs []Component, ref string) (Component, bool) {
	for _, c := range cs {
		if c.Ref == ref {
			return c, true
		}
	}
	return Component{}, false
}

func findNet(ns []Net, name string) (Net, bool) {
	for _, n := range ns {
		if n.Name == name {
			return n, true
		}
	}
	return Net{}, false
}

func TestExtract_RejectsWrongRoot(t *testing.T) {
	doc, err := ParseSource(context.Background(), `(kicad_sch (version 1))`)
	if err == nil {
		_, err = Extract(doc)
	}
	if err == nil {
		t.Fatal("expected an error parsing/extracting a non-netlist document")
	}
}
