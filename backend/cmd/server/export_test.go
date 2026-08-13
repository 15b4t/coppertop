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

// requireKiCadCLI skips the test unless a real kicad-cli is on PATH, the
// same guard internal/batch's own tests use -- this test exercises the real
// sandbox end to end via HTTP, not a mock.
func requireKiCadCLI(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("kicad-cli"); err != nil {
		t.Skip("kicad-cli not found on PATH; skipping real-invocation export test")
	}
}

// realMediumBoard returns the real medium.kicad_pcb corpus file, the one
// tier the installed kicad-cli 7.0.11 can actually open (KiCad-7-era
// format) -- testBoard's synthetic minimal content is deliberately
// KiCad-9-format (matching this project's other tests' needs), which the
// sandbox would correctly refuse via ErrFileVersionTooNew.
func realMediumBoard(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "boards", "medium.kicad_pcb"))
	if err != nil {
		t.Fatalf("reading medium.kicad_pcb: %v", err)
	}
	return string(data)
}

func TestExportSVGAgainstRealBoard(t *testing.T) {
	requireKiCadCLI(t)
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
	if upload.KicadVersion != "20221018" {
		t.Fatalf("uploaded board kicad_version = %q, want 20221018 (medium.kicad_pcb's real version)", upload.KicadVersion)
	}

	exportReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/svg?layers=F.Cu,B.Cu,Edge.Cuts", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResp.Body)
		t.Fatalf("export status = %d, body = %s", exportResp.StatusCode, body)
	}
	if ct := exportResp.Header.Get("Content-Type"); ct != "image/svg+xml" {
		t.Errorf("Content-Type = %q, want image/svg+xml", ct)
	}
	svg, err := io.ReadAll(exportResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(svg), "<svg") {
		t.Errorf("export body does not look like an SVG (first 200 bytes: %q)", svg[:min(200, len(svg))])
	}
}

// TestExportSVGRejectsTooNewVersion confirms the version-capability model
// is actually wired to the HTTP path, not just internal/batch's own tests:
// uploading a real KiCad-9-format board and requesting an export gets a
// specific, distinguishable error, not a hung or generic-500 kicad-cli
// invocation.
func TestExportSVGRejectsTooNewVersion(t *testing.T) {
	requireKiCadCLI(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token) // testBoard(t): KiCad-9-format

	exportReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/svg", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusUnprocessableEntity {
		body, _ := io.ReadAll(exportResp.Body)
		t.Fatalf("export status = %d, want 422; body = %s", exportResp.StatusCode, body)
	}
}

func TestExportSVGRejectsNonOwner(t *testing.T) {
	requireKiCadCLI(t)
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	exportReq := authedRequest(t, otherToken, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/svg", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusForbidden {
		t.Errorf("export by non-owner status = %d, want 403", exportResp.StatusCode)
	}
}
