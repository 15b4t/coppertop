package main

import (
	"net/http"
	"net/url"
	"testing"
)

func TestProjectNameOr(t *testing.T) {
	tests := []struct {
		name  string
		query string
		def   string
		want  string
	}{
		{"uses provided name", "name=My+Board", "uploaded-board", "My Board"},
		{"trims whitespace", "name=%20%20Spaced%20%20", "uploaded-board", "Spaced"},
		{"falls back when absent", "", "uploaded-board", "uploaded-board"},
		{"falls back when blank", "name=%20%20", "uploaded-board", "uploaded-board"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &http.Request{URL: &url.URL{RawQuery: tt.query}}
			if got := projectNameOr(r, tt.def); got != tt.want {
				t.Errorf("projectNameOr() = %q, want %q", got, tt.want)
			}
		})
	}
}
