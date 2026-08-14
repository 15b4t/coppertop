package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSearchFootprintsRequiresAuth(t *testing.T) {
	srv, _ := newTestServerWithAuth(t)
	resp, err := http.Get(srv.URL + "/api/footprints/search?q=resistor")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestSearchFootprintsByQuery(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/footprints/search?q=resistor", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var results []footprintSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("expected at least one result for query \"resistor\"")
	}
	for _, r := range results {
		if r.ID == "" || r.Library == "" || r.Name == "" {
			t.Errorf("incomplete result: %+v", r)
		}
	}
}

func TestSearchFootprintsEmptyQueryReturnsBrowseList(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/footprints/search", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var results []footprintSearchResult
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || len(results) > searchResultLimit {
		t.Errorf("len(results) = %d, want (0, %d]", len(results), searchResultLimit)
	}
}
