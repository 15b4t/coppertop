package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestHandleKicadVersionsMatchesAllowlist(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/kicad-versions", nil)
	rec := httptest.NewRecorder()
	handleKicadVersions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	var body struct {
		Supported []string `json:"supported"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decoding response: %v", err)
	}

	if len(body.Supported) != len(kicad.SupportedVersions) {
		t.Fatalf("got %d versions, want %d", len(body.Supported), len(kicad.SupportedVersions))
	}
	for _, v := range body.Supported {
		if !kicad.SupportedVersions[v] {
			t.Errorf("response contains %q, not in kicad.SupportedVersions", v)
		}
	}
}
