package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// realSmallBoard returns the real small.kicad_pcb corpus file -- a real,
// structurally-complete KiCad-9-format (`(version 20241229)`) board, unlike
// testBoard(t)'s synthetic minimal fixture (a bare footprint with no
// general/paper/layers/setup nodes), which a real kicad-cli genuinely
// refuses to load at all ("Failed to load board", exit 3 -- confirmed by
// hand, not assumed) since it's missing structure no real .kicad_pcb file
// lacks. DRC needs a file real enough to actually open, not just one whose
// (version ...) integer matches.
func realSmallBoard(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", "small.kicad_pcb"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading small.kicad_pcb: %v", err)
	}
	return string(data)
}

// requireDockerKiCad9 skips unless Docker and the kicad/kicad:9.0 image are
// actually usable, the same "verify, don't guess" environment-capability
// skip internal/batch's own tests use.
func requireDockerKiCad9(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping DRC endpoint test")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present locally; skipping DRC endpoint test")
	}
}

// TestDRCEndpointAgainstRealBoard is S2-3's exit-gate proof end to end over
// real HTTP: upload a real board with known, pre-existing violations
// (medium.kicad_pcb, confirmed by hand to have over a thousand), request
// DRC, and confirm at least one violation comes back with a uuid this
// project's own live session Index recognizes as a real on-canvas node --
// not just a well-formed report.
func TestDRCEndpointAgainstRealBoard(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(realMediumBoard(t)))
	uploadResp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uploadResp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	drcReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/drc", nil)
	drcResp, err := http.DefaultClient.Do(drcReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = drcResp.Body.Close() }()
	if drcResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(drcResp.Body)
		t.Fatalf("drc status = %d, body = %s", drcResp.StatusCode, body)
	}

	var report drcResponse
	if err := json.NewDecoder(drcResp.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	// Either real DRC-capable build is acceptable here -- kicad-9.0-docker
	// when no local KiCad 10 is set up (see export.go's kicad10CLIPath), or
	// kicad-10.0.6-local when it is, which selectBuild prefers once
	// available (by design: "once a newer build is registered, it's chosen
	// over an older one," export.go). This test's own point is that a real
	// build actually ran and produced a real report, not which one.
	if report.BuildUsed != "kicad-9.0-docker" && report.BuildUsed != "kicad-10.0.6-local" {
		t.Errorf("BuildUsed = %q, want kicad-9.0-docker or kicad-10.0.6-local", report.BuildUsed)
	}
	if len(report.Violations) == 0 {
		t.Fatal("expected at least one violation against medium.kicad_pcb (known to have real clearance violations)")
	}
	foundOnCanvas := false
	for _, v := range report.Violations {
		for _, item := range v.Items {
			if item.UUID == "" {
				t.Error("violation item has empty uuid")
			}
			if item.OnCanvas {
				foundOnCanvas = true
			}
		}
	}
	if !foundOnCanvas {
		t.Error("no violation item was marked on_canvas=true against the live session Index -- S2-3 requires at least one real mapped UUID")
	}
}

// TestDRCEndpointRejectsNonOwner mirrors TestExportSVGRejectsNonOwner --
// tenant isolation (R-ACC-4) must hold for this endpoint too, not just
// export.
func TestDRCEndpointRejectsNonOwner(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	drcReq := authedRequest(t, otherToken, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/drc", nil)
	drcResp, err := http.DefaultClient.Do(drcReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = drcResp.Body.Close() }()
	if drcResp.StatusCode != http.StatusForbidden {
		t.Errorf("drc by non-owner status = %d, want 403", drcResp.StatusCode)
	}
}

// TestDRCEndpointOpensKiCad9FormatBoard confirms the version-split finding
// is resolved end to end via HTTP too: a real KiCad-9-format board
// (small.kicad_pcb, which TestExportSVGRejectsTooNewVersion's sibling
// version shows 7.0.11 refuses for export) succeeds for DRC via the
// Docker-backed 9.0 build.
func TestDRCEndpointOpensKiCad9FormatBoard(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(realSmallBoard(t)))
	uploadResp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uploadResp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}
	if upload.KicadVersion != "20241229" {
		t.Fatalf("uploaded board kicad_version = %q, want 20241229 (small.kicad_pcb's real version)", upload.KicadVersion)
	}

	drcReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/drc", nil)
	drcResp, err := http.DefaultClient.Do(drcReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = drcResp.Body.Close() }()
	if drcResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(drcResp.Body)
		t.Fatalf("drc status = %d, body = %s", drcResp.StatusCode, body)
	}
}
