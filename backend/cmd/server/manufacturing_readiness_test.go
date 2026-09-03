package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// uploadRealBoardForReadiness uploads medium.kicad_pcb -- a real,
// DRC-loadable board, unlike uploadTestProject's synthetic testBoard()
// fixture (a bare, incomplete footprint stub that's fine for lossless
// round-trip tests but that real kicad-cli DRC refuses to load at all,
// exit code 3, discovered while writing this test -- the same "don't
// assume, verify against a real file" lesson export_test.go's own
// realMediumBoard already exists to teach).
func uploadRealBoardForReadiness(t *testing.T, srv *httptest.Server, token string) uploadResponse {
	t.Helper()
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(realMediumBoard(t)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("upload status = %d, body = %s", resp.StatusCode, body)
	}
	var upload uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}
	return upload
}

// TestManufacturingReadinessNoSchematic confirms the three schematic-
// dependent gates report "unknown" (never a silently-wrong "pass") when a
// project has no schematic yet, while the two PCB-only gates still run for
// real. requireDockerKiCad9 because DRC itself needs the Docker build too
// -- kicad-cli 7.0.11 has no drc subcommand at all (batch_test.go's
// TestUnsupportedOperationIsRefused).
func TestManufacturingReadinessNoSchematic(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadRealBoardForReadiness(t, srv, token)

	req := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/readiness", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("readiness status = %d, body = %s", resp.StatusCode, body)
	}
	var got readinessResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}

	for name, gate := range map[string]gateResult{
		"erc_clean":             got.ERCClean,
		"footprints_assigned":   got.FootprintsAssigned,
		"schematic_pcb_in_sync": got.SchematicPCBInSync,
	} {
		if gate.Status != "unknown" {
			t.Errorf("%s.Status = %q, want %q (no schematic uploaded)", name, gate.Status, "unknown")
		}
	}
	if got.DRCClean.Status == "unknown" {
		t.Errorf("drc_clean.Status = unknown, want a real pass/fail; detail = %q", got.DRCClean.Detail)
	}
	if got.ZonesFilled.Status == "unknown" {
		t.Errorf("zones_filled.Status = unknown, want a real pass/fail; detail = %q", got.ZonesFilled.Detail)
	}
	// medium.kicad_pcb's own real zones predate CREATE_ZONE degraded-fill
	// tracking (Fix 3/4, ISS-02) -- see
	// TestManufacturingReadinessZonesDegradedUnknownForPreexistingZone for
	// the dedicated test; asserted here too since this is the same board.
	if got.ZonesDegraded.Status != "unknown" {
		t.Errorf("zones_degraded.Status = %q, want unknown (real pre-existing zones have no CREATE_ZONE history); detail = %q",
			got.ZonesDegraded.Status, got.ZonesDegraded.Detail)
	}
}

// TestManufacturingReadinessWithSchematic confirms all five gates run for
// real once a schematic exists, and that a board/schematic with no
// matching references (testBoard's lone "R1" vs. Arduino_Uno's J1-J4)
// correctly reports the sync gate as failing -- computeSyncDiff is the
// same function handleSyncPreview already uses, so this also indirectly
// exercises that it was wired correctly.
func TestManufacturingReadinessWithSchematic(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadRealBoardForReadiness(t, srv, token)

	schResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = schResp.Body.Close() }()
	if schResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", schResp.StatusCode)
	}

	req := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/readiness", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("readiness status = %d, body = %s", resp.StatusCode, body)
	}
	var got readinessResponse
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}

	if got.DRCClean.Status == "unknown" {
		t.Errorf("drc_clean.Status = unknown, want a real pass/fail; detail = %q", got.DRCClean.Detail)
	}
	if got.ZonesFilled.Status == "unknown" {
		t.Errorf("zones_filled.Status = unknown, want a real pass/fail; detail = %q", got.ZonesFilled.Detail)
	}
	if got.ERCClean.Status == "unknown" {
		t.Errorf("erc_clean.Status = unknown, want a real pass/fail; detail = %q", got.ERCClean.Detail)
	}
	// Arduino_Uno.kicad_sch's 4 connectors all have a real Footprint field
	// (confirmed by TestExportBOMAgainstRealSchematic's own real output).
	if got.FootprintsAssigned.Status != "pass" {
		t.Errorf("footprints_assigned.Status = %q, want pass; detail = %q", got.FootprintsAssigned.Status, got.FootprintsAssigned.Detail)
	}
	// medium.kicad_pcb's real footprint references (real component refs
	// from a real board) match none of Arduino_Uno's J1-J4 -- real mismatch.
	if got.SchematicPCBInSync.Status != "fail" {
		t.Errorf("schematic_pcb_in_sync.Status = %q, want fail (medium.kicad_pcb refs vs J1-J4 mismatch); detail = %q",
			got.SchematicPCBInSync.Status, got.SchematicPCBInSync.Detail)
	}
}

func TestManufacturingReadinessRejectsNonOwner(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadRealBoardForReadiness(t, srv, ownerToken)

	req := authedRequest(t, otherToken, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/readiness", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}
