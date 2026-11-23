package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// skipIfNoDocker mirrors internal/convert's own real-invocation test
// convention: skip, don't fail, when Docker or the image isn't available.
func skipIfNoDocker(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not found on PATH; skipping cross-platform import tests")
	}
	if err := exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run(); err != nil {
		t.Skip("kicad/kicad:9.0 image not present locally; skipping")
	}
}

func realEasyEDAFixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "imports", "easyeda", "AVR-ZIF-programming-socket.json"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading fixture: %v", err)
	}
	return data
}

// TestImportEasyEDA_RealFileEndToEnd verifies the whole cross-platform
// import path against a real, MIT-licensed EasyEDA export (testdata/
// imports/easyeda/SOURCES.md): upload -> convert -> project created ->
// routerFor (the same path every other project uses) can load and connect
// to it, proving the converted board is a real, ordinary project from this
// endpoint onward, not a special case.
func TestImportEasyEDA_RealFileEndToEnd(t *testing.T) {
	skipIfNoDocker(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/import?format=easyeda", bytes.NewReader(realEasyEDAFixture(t)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("import status = %d, body = %s", resp.StatusCode, body)
	}

	var result importResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.ID == "" {
		t.Fatal("import response has no id")
	}
	if !result.WriteAccess {
		t.Errorf("WriteAccess = false, want true (converted board should use a supported KiCad version)")
	}
	if result.ImportFormat != "easyeda" {
		t.Errorf("ImportFormat = %q, want easyeda", result.ImportFormat)
	}
	// Real, measured counts (testdata/imports/easyeda/SOURCES.md): 34
	// footprints, 358 straight segments + 17 vias (pcbnew's own
	// board.Tracks() reports both together as 375).
	if result.FidelityReport.Footprints != 34 {
		t.Errorf("FidelityReport.Footprints = %d, want 34", result.FidelityReport.Footprints)
	}
	if result.FidelityReport.Traces != 358 {
		t.Errorf("FidelityReport.Traces = %d, want 358", result.FidelityReport.Traces)
	}
	if result.FidelityReport.Vias != 17 {
		t.Errorf("FidelityReport.Vias = %d, want 17", result.FidelityReport.Vias)
	}
	if len(result.FidelityReport.Notes) == 0 {
		t.Error("FidelityReport.Notes is empty, want a disclosed limitation note")
	}

	// The project this created must behave like any other: routerFor loads
	// it from source_uri (the converted board), not the original file.
	saveReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+result.ID+"/save", nil)
	saveResp, err := http.DefaultClient.Do(saveReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = saveResp.Body.Close() }()
	if saveResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(saveResp.Body)
		t.Fatalf("save status = %d, body = %s", saveResp.StatusCode, body)
	}
}

func TestImportRejectsUnsupportedFormat(t *testing.T) {
	skipIfNoDocker(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/import?format=altium", bytes.NewReader([]byte("whatever")))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 400, body = %s", resp.StatusCode, body)
	}
}

func TestImportRejectsGarbageFile(t *testing.T) {
	skipIfNoDocker(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/import?format=easyeda", bytes.NewReader([]byte("not a real easyeda file")))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, want 422, body = %s", resp.StatusCode, body)
	}
}

func TestImportRejectsUnauthenticated(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Post(srv.URL+"/api/projects/import?format=easyeda", "application/octet-stream", bytes.NewReader([]byte("whatever"))) //nolint:noctx
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}
