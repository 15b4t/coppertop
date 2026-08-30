package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSearchSymbolsRequiresAuth(t *testing.T) {
	srv, _ := newTestServerWithAuth(t)
	resp, err := http.Get(srv.URL + "/api/symbols/search?q=resistor")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestSearchSymbolsByQuery(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/symbols/search?q=resistor", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var results []symbolSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range results {
		if r.ID == "" || r.Library == "" || r.Name == "" {
			t.Errorf("incomplete result: %+v", r)
		}
		if r.ID == "Device:R" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected Device:R among results for query \"resistor\", got %+v", results)
	}
}

func TestSearchSymbolsEmptyQueryReturnsBrowseList(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/symbols/search", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var results []symbolSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || len(results) > searchResultLimit {
		t.Errorf("len(results) = %d, want (0, %d]", len(results), searchResultLimit)
	}
}

// Uses an unqualified "GND" query rather than "lib:power" -- power.kicad_sym
// alone seeds hundreds of "+NNV"-style power-flag symbols that also match
// lib:power and sort ahead of "GND" alphabetically once capped at
// searchResultLimit, which isn't a real defect (a real UI would let a user
// type a name), just the wrong query shape for a robust assertion here. An
// unqualified exact-name match scores highest regardless of any cap.
func TestSearchSymbolsFindsPowerSymbol(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/symbols/search?q=GND", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var results []symbolSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range results {
		if r.ID == "power:GND" {
			if !r.IsPower {
				t.Error("power:GND result has IsPower = false")
			}
			found = true
		}
	}
	if !found {
		t.Fatal("expected power:GND among lib:power results")
	}
}
