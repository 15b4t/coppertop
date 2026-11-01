package agent

import (
	"math"
	"testing"
)

func TestNarrowedTo(t *testing.T) {
	cases := []struct {
		name               string
		cur, short, maxRed float64
		want               float64
		ok                 bool
	}{
		{"closes the gap with margin", 0.345, 0.023, 0.25, 0.279, true},
		{"reduction is twice the shortfall plus margin", 0.8, 0.016, 0.25, 0.748, true},
		{"refuses beyond the allowed fraction", 0.25, 0.061, 0.25, 0, false},
		{"refuses a reduction past zero", 0.1, 0.2, 1, 0, false},
		{"no shortfall means no edit", 0.25, 0, 0.25, 0, false},
		{"zero allowed reduction means no edit", 0.25, 0.02, 0, 0, false},
		{"unknown size means no edit", 0, 0.02, 0.25, 0, false},
	}
	for _, c := range cases {
		got, ok := narrowedTo(c.cur, c.short, c.maxRed)
		if ok != c.ok || (ok && math.Abs(got-c.want) > 1e-9) {
			t.Errorf("%s: got (%v, %v), want (%v, %v)", c.name, got, ok, c.want, c.ok)
		}
	}
}
