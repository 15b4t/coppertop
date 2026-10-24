package boardctx

import (
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
)

// The description string is verbatim from a real kicad-cli 9 report (eval seed 202 on testdata small).
func TestGapOf(t *testing.T) {
	v := drc.Violation{
		Description: "Clearance violation (zone clearance 0.5080 mm; actual 0.2122 mm)",
		Items: []drc.Item{
			{Description: "Pad 2 [/RED+] of Q4 on F.Cu", X: 97.322, Y: 52.535},
			{Description: "Zone [GLV-] on F.Cu, priority 0", X: 90, Y: 50},
		},
	}
	g := gapOf(v)
	if g == nil || g.ShortfallMM != 0.2958 || g.RequiredMM != 0.508 || g.ActualMM != 0.2122 {
		t.Fatalf("gap = %+v", g)
	}
	if g.AwayFrom != nil {
		t.Fatalf("a zone's position is not its nearest point; no direction expected, got %v", *g.AwayFrom)
	}

	v.Items[1] = drc.Item{Description: "Pad 1 of R1 on F.Cu", X: 97.322, Y: 50.535}
	if g = gapOf(v); g == nil || g.AwayFrom == nil || *g.AwayFrom != [2]float64{0, 1} {
		t.Fatalf("pad-pad gap = %+v", g)
	}

	for _, d := range []string{"Items shorting two nets", "Clearance violation (zone clearance 0.2 mm; actual 0.3 mm)"} {
		if gapOf(drc.Violation{Description: d}) != nil {
			t.Errorf("%q should give no gap", d)
		}
	}
}
