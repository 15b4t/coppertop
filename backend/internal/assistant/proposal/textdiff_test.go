package proposal

import (
	"math/rand"
	"strings"
	"testing"
)

func TestMyersReconstructs(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for trial := 0; trial < 300; trial++ {
		a := make([]string, rng.Intn(12))
		for i := range a {
			a[i] = string(rune('a' + rng.Intn(4)))
		}
		b := append([]string(nil), a...)
		for e := 0; e < rng.Intn(5); e++ {
			if len(b) > 0 && rng.Intn(2) == 0 {
				i := rng.Intn(len(b))
				b = append(b[:i], b[i+1:]...)
			} else {
				i := rng.Intn(len(b) + 1)
				b = append(b[:i], append([]string{string(rune('a' + rng.Intn(4)))}, b[i:]...)...)
			}
		}
		script := myers(a, b)
		var got []string
		ai, bi := 0, 0
		for _, op := range script {
			switch op {
			case '=':
				got = append(got, a[ai])
				ai++
				bi++
			case '-':
				ai++
			case '+':
				got = append(got, b[bi])
				bi++
			}
		}
		if strings.Join(got, "|") != strings.Join(b, "|") || ai != len(a) || bi != len(b) {
			t.Fatalf("trial %d: a=%v b=%v script=%s got=%v", trial, a, b, script, got)
		}
	}
}

func TestUnifiedDiffShowsOnlyChanges(t *testing.T) {
	var a, b []string
	for i := 0; i < 200; i++ {
		l := "line " + strings.Repeat("x", i%7)
		a = append(a, l)
		b = append(b, l)
	}
	b[50] = "CHANGED"
	b = append(b[:120], append([]string{"ADDED"}, b[120:]...)...)
	d, trunc := UnifiedDiff(strings.Join(a, "\n"), strings.Join(b, "\n"), 2, 1000)
	if trunc {
		t.Fatal("not truncated")
	}
	if !strings.Contains(d, "-"+a[50]) || !strings.Contains(d, "+CHANGED") || !strings.Contains(d, "+ADDED") {
		t.Fatalf("diff missing changes:\n%s", d)
	}
	if strings.Count(d, "@@ line") != 2 || len(strings.Split(d, "\n")) > 20 {
		t.Fatalf("expected two small hunks:\n%s", d)
	}
	if d2, _ := UnifiedDiff("same", "same", 2, 10); d2 != "" {
		t.Fatalf("identical input must diff empty, got %q", d2)
	}
}

func TestUnifiedDiffTruncates(t *testing.T) {
	a := strings.Repeat("a\n", 100)
	b := strings.Repeat("b\n", 100)
	d, trunc := UnifiedDiff(a, b, 1, 10)
	if !trunc || len(strings.Split(d, "\n")) != 10 {
		t.Fatalf("trunc=%v lines=%d", trunc, len(strings.Split(d, "\n")))
	}
}
