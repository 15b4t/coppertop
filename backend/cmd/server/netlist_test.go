package main

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// TestNetlistEndpointAgainstRealSchematic is Phase 3 slice 4's own exit-gate
// proof end to end over real HTTP: upload a real schematic (Arduino_Uno,
// which testdata/netlists/SOURCES.md already confirms produces 4 real
// components / 28 real nets via kicad-cli directly), request a netlist, and
// confirm the same real counts come back through this project's own
// handler.
func TestNetlistEndpointAgainstRealSchematic(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	schResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = schResp.Body.Close() }()
	if schResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", schResp.StatusCode)
	}

	netReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/netlist", nil)
	netResp, err := http.DefaultClient.Do(netReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = netResp.Body.Close() }()
	if netResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(netResp.Body)
		t.Fatalf("netlist status = %d, body = %s", netResp.StatusCode, body)
	}

	var report netlistResponse
	if err := json.NewDecoder(netResp.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	// Either real netlist-export-capable build is acceptable -- see
	// drc_test.go's identical comment for why.
	if report.BuildUsed != "kicad-9.0-docker" && report.BuildUsed != "kicad-10.0.6-local" {
		t.Errorf("BuildUsed = %q, want kicad-9.0-docker or kicad-10.0.6-local", report.BuildUsed)
	}
	if len(report.Components) != 4 {
		t.Errorf("len(Components) = %d, want 4", len(report.Components))
	}
	if len(report.Nets) != 28 {
		t.Errorf("len(Nets) = %d, want 28", len(report.Nets))
	}
}

func TestNetlistEndpointRejectsNonOwner(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	req := authedRequest(t, otherToken, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/netlist", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("netlist by non-owner status = %d, want 403", resp.StatusCode)
	}
}

func TestNetlistEndpointNoSchematicYet(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/netlist", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("netlist with no schematic status = %d, want 404", resp.StatusCode)
	}
}

// TestERCEndpointAgainstRealSchematic verifies handleERC end to end:
// Arduino_Uno.kicad_sch is confirmed (by direct kicad-cli invocation,
// internal/batch/args.go's own OpERC doc comment) to have real ERC
// violations, and at least one item's uuid must be recognized as a live,
// on-canvas node in this project's own session Index.
func TestERCEndpointAgainstRealSchematic(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	schResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = schResp.Body.Close() }()
	if schResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", schResp.StatusCode)
	}

	ercReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/erc", nil)
	ercResp, err := http.DefaultClient.Do(ercReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ercResp.Body.Close() }()
	if ercResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(ercResp.Body)
		t.Fatalf("erc status = %d, body = %s", ercResp.StatusCode, body)
	}

	var report ercResponse
	if err := json.NewDecoder(ercResp.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if len(report.Sheets) == 0 {
		t.Fatal("expected at least one sheet in the ERC report")
	}
	foundViolation := false
	foundOnCanvas := false
	for _, sheet := range report.Sheets {
		for _, v := range sheet.Violations {
			foundViolation = true
			for _, item := range v.Items {
				if item.UUID == "" {
					t.Error("violation item has empty uuid")
				}
				if item.OnCanvas {
					foundOnCanvas = true
				}
			}
		}
	}
	if !foundViolation {
		t.Fatal("expected at least one real ERC violation against Arduino_Uno.kicad_sch")
	}
	if !foundOnCanvas {
		t.Error("no violation item was marked on_canvas=true against the live session Index")
	}
}
