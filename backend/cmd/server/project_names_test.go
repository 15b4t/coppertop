package main

import "testing"

func TestUniqueNameNumbered(t *testing.T) {
	taken := map[string]bool{}
	if got := uniqueName(taken, numberedName("Untitled Project")); got != "Untitled Project" {
		t.Fatalf("first = %q", got)
	}
	taken["untitled project"] = true
	if got := uniqueName(taken, numberedName("Untitled Project")); got != "Untitled Project (1)" {
		t.Fatalf("second = %q", got)
	}
	taken["untitled project (1)"] = true
	if got := uniqueName(taken, numberedName("Untitled Project")); got != "Untitled Project (2)" {
		t.Fatalf("third = %q", got)
	}
}

func TestUniqueNameCopy(t *testing.T) {
	tests := []struct {
		base  string
		taken []string
		want  string
	}{
		{"Board", nil, "Board (copy)"},
		{"Board", []string{"board (copy)"}, "Board (copy 2)"},
		{"Board (copy)", []string{"board (copy)"}, "Board (copy 2)"},
		{"Board (copy 2)", []string{"board (copy)", "board (copy 2)"}, "Board (copy 3)"},
		{"Untitled Project (1)", nil, "Untitled Project (copy)"},
	}
	for _, tt := range tests {
		taken := map[string]bool{}
		for _, n := range tt.taken {
			taken[n] = true
		}
		if got := uniqueName(taken, copyName(tt.base)); got != tt.want {
			t.Errorf("copyName(%q) = %q, want %q", tt.base, got, tt.want)
		}
	}
}
