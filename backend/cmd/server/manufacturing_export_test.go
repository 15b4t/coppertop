package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestExportGerbersAgainstRealBoard verifies the already-tested
// internal/batch OpPCBExportGerbers mechanism (batch_test.go's
// TestPCBExportGerbersAgainstRealBoard) end to end over HTTP, mirroring
// TestExportSVGAgainstRealBoard's own real-kicad-cli discipline.
func TestExportGerbersAgainstRealBoard(t *testing.T) {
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

	exportReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/gerbers", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResp.Body)
		t.Fatalf("export status = %d, body = %s", exportResp.StatusCode, body)
	}
	if ct := exportResp.Header.Get("Content-Type"); ct != "application/zip" {
		t.Errorf("Content-Type = %q, want application/zip", ct)
	}

	body, err := io.ReadAll(exportResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("response body is not a valid zip: %v", err)
	}
	if len(zr.File) < 10 {
		t.Errorf("zip contains %d files, want at least 10 (one per layer, matching the batch-level test)", len(zr.File))
	}
}

func TestExportDrillAgainstRealBoard(t *testing.T) {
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

	exportReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/drill", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResp.Body)
		t.Fatalf("export status = %d, body = %s", exportResp.StatusCode, body)
	}

	body, err := io.ReadAll(exportResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("response body is not a valid zip: %v", err)
	}
	if len(zr.File) == 0 {
		t.Error("zip contains no files")
	}
}

func TestExportGerbersRejectsNonOwner(t *testing.T) {
	requireKiCadCLI(t)
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, ownerToken, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(realMediumBoard(t)))
	uploadResp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uploadResp.Body.Close() }()
	var upload uploadResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	exportReq := authedRequest(t, otherToken, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/gerbers", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", exportResp.StatusCode)
	}
}
