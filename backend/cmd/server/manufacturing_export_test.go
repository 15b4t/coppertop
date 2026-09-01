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

// TestExportPositionAgainstRealBoard verifies handleExportPosition end to
// end over real HTTP, mirroring TestExportGerbersAgainstRealBoard's own
// real-kicad-cli discipline (Track 2.1, tmp/planning/
// architecture_and_ai_feature_build_checklist.md).
func TestExportPositionAgainstRealBoard(t *testing.T) {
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

	exportReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/position", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResp.Body)
		t.Fatalf("export status = %d, body = %s", exportResp.StatusCode, body)
	}
	if ct := exportResp.Header.Get("Content-Type"); ct != "text/csv" {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}

	body, err := io.ReadAll(exportResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(body), "Ref,Val,Package,PosX,PosY,Rot,Side") {
		t.Errorf("position file does not start with the real header, got %q", string(body[:min(len(body), 60)]))
	}
	if !strings.Contains(string(body), "C_0402") {
		t.Error("position file does not contain a real footprint name from medium.kicad_pcb")
	}
}

// TestExportFabDrawingAgainstRealBoard verifies handleExportFabDrawing end
// to end over real HTTP.
func TestExportFabDrawingAgainstRealBoard(t *testing.T) {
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

	exportReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/fab-drawing", nil)
	exportResp, err := http.DefaultClient.Do(exportReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exportResp.Body.Close() }()
	if exportResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(exportResp.Body)
		t.Fatalf("export status = %d, body = %s", exportResp.StatusCode, body)
	}
	if ct := exportResp.Header.Get("Content-Type"); ct != "application/pdf" {
		t.Errorf("Content-Type = %q, want application/pdf", ct)
	}

	body, err := io.ReadAll(exportResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(body, []byte("%PDF-")) {
		t.Errorf("body does not start with the real PDF magic bytes, got %q", body[:min(len(body), 10)])
	}
}

// TestExportBOMAgainstRealSchematic verifies handleExportBOM end to end,
// reading from the schematic session (not the PCB one) -- mirroring
// TestNetlistEndpointAgainstRealSchematic's own real-schematic discipline.
func TestExportBOMAgainstRealSchematic(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	schResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = schResp.Body.Close() }()
	if schResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", schResp.StatusCode)
	}

	bomReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/bom", nil)
	bomResp, err := http.DefaultClient.Do(bomReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bomResp.Body.Close() }()
	if bomResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(bomResp.Body)
		t.Fatalf("bom export status = %d, body = %s", bomResp.StatusCode, body)
	}
	if ct := bomResp.Header.Get("Content-Type"); ct != "text/csv" {
		t.Errorf("Content-Type = %q, want text/csv", ct)
	}

	body, err := io.ReadAll(bomResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	bomBody := string(body)
	if !strings.Contains(bomBody, `"Refs","Value","Footprint","Qty","DNP"`) {
		t.Errorf("BOM does not contain the real, fixed header row, got %q", bomBody[:min(len(bomBody), 80)])
	}
	for _, want := range []string{"J1", "J2", "J3", "J4"} {
		if !strings.Contains(bomBody, want) {
			t.Errorf("BOM missing real reference designator %q", want)
		}
	}
}

func TestExportBOMNoSchematicYet(t *testing.T) {
	requireDockerKiCad9(t)
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	req := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/export/bom", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("bom export with no schematic status = %d, want 404", resp.StatusCode)
	}
}

// TestGenerateManufacturingPackageAgainstRealBoard verifies
// handleGenerateManufacturingPackage end to end: real Gerbers/drill/
// position/fab-drawing (this project has no schematic, so no bom.csv is
// expected) zipped into one real download.
func TestGenerateManufacturingPackageAgainstRealBoard(t *testing.T) {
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

	pkgReq := authedRequest(t, token, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/manufacturing/package", nil)
	pkgResp, err := http.DefaultClient.Do(pkgReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pkgResp.Body.Close() }()
	if pkgResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(pkgResp.Body)
		t.Fatalf("generate package status = %d, body = %s", pkgResp.StatusCode, body)
	}

	body, err := io.ReadAll(pkgResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("response body is not a valid zip: %v", err)
	}
	var hasGerber, hasDrill, hasPosition, hasFabDrawing, hasBOM bool
	for _, f := range zr.File {
		switch {
		case strings.HasPrefix(f.Name, "gerbers/"):
			hasGerber = true
		case strings.HasPrefix(f.Name, "drill/"):
			hasDrill = true
		case f.Name == "position.csv":
			hasPosition = true
		case f.Name == "fab-drawing.pdf":
			hasFabDrawing = true
		case f.Name == "bom.csv":
			hasBOM = true
		}
	}
	if !hasGerber || !hasDrill || !hasPosition || !hasFabDrawing {
		t.Errorf("package missing expected entries: gerber=%v drill=%v position=%v fabDrawing=%v (names: %v)",
			hasGerber, hasDrill, hasPosition, hasFabDrawing, zipNames(zr))
	}
	if hasBOM {
		t.Error("package contains bom.csv for a project with no schematic")
	}
}

func zipNames(zr *zip.Reader) []string {
	names := make([]string, len(zr.File))
	for i, f := range zr.File {
		names[i] = f.Name
	}
	return names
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
