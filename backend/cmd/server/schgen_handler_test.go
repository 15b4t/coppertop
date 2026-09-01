package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// realFootprintBoard is a small, hand-crafted (but real-shaped) board with
// one resolvable resistor footprint (real "Resistor_SMD:..." library id,
// two numbered pads, a shared net -- schgen's own conservative mapping
// should resolve this to Device:R) and one unresolvable footprint (an
// unrecognized library prefix), giving this endpoint test a precise,
// assertable resolved/generic split rather than depending on the large
// real corpus board's exact, subject-to-change composition (that deeper
// resolution/ERC correctness is already covered by
// internal/schgen's own tests against the real corpus).
func realFootprintBoard(t *testing.T) string {
	t.Helper()
	return `(kicad_pcb
	(version 20241229)
	(generator "pcbnew")
	(footprint "Resistor_SMD:R_0805_2012Metric" (layer "F.Cu")
		(uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e001")
		(at 10 20)
		(property "Reference" "R1" (at 0 0 0) (layer "F.SilkS") (uuid "a1111111-0000-0000-0000-000000000001") (effects (font (size 1 1) (thickness 0.15))))
		(property "Value" "10k" (at 0 0 0) (layer "F.Fab") (uuid "a1111111-0000-0000-0000-000000000002") (effects (font (size 1 1) (thickness 0.15))))
		(pad "1" smd rect (at -0.9 0) (size 1 1) (layers "F.Cu" "F.Paste" "F.Mask") (net 1 "Net-A") (uuid "a1111111-0000-0000-0000-000000000003"))
		(pad "2" smd rect (at 0.9 0) (size 1 1) (layers "F.Cu" "F.Paste" "F.Mask") (net 2 "Net-B") (uuid "a1111111-0000-0000-0000-000000000004"))
	)
	(footprint "Package_SO:SOIC-8_3.9x4.9mm_P1.27mm" (layer "F.Cu")
		(uuid "8f14e45f-ea3d-4b1f-9a2c-77b0c1d9e005")
		(at 30 20)
		(property "Reference" "U1" (at 0 0 0) (layer "F.SilkS") (uuid "a1111111-0000-0000-0000-000000000006") (effects (font (size 1 1) (thickness 0.15))))
		(property "Value" "SN74HC00" (at 0 0 0) (layer "F.Fab") (uuid "a1111111-0000-0000-0000-000000000007") (effects (font (size 1 1) (thickness 0.15))))
		(pad "1" smd rect (at -1 0) (size 1 1) (layers "F.Cu" "F.Paste" "F.Mask") (net 1 "Net-A") (uuid "a1111111-0000-0000-0000-000000000008"))
		(pad "2" smd rect (at 1 0) (size 1 1) (layers "F.Cu" "F.Paste" "F.Mask") (net 3 "Net-C") (uuid "a1111111-0000-0000-0000-000000000009"))
	)
	(test_nonce "` + randomSuffix(t) + `")
)`
}

// TestGenerateSchematicFromPCB confirms the real endpoint end to end:
// upload a PCB-only project, generate a schematic from it, and confirm
// both the resolved/generic split (the response's own report) and the
// stored result (via GET .../schematic) are real and correct -- not just
// that the call returns 201.
func TestGenerateSchematicFromPCB(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	uploadReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(realFootprintBoard(t)))
	uploadResp, err := http.DefaultClient.Do(uploadReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = uploadResp.Body.Close() }()
	if uploadResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(uploadResp.Body)
		t.Fatalf("upload status = %d, body = %s", uploadResp.StatusCode, body)
	}
	var upload uploadResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&upload); err != nil {
		t.Fatal(err)
	}

	genReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/generate-from-pcb", nil)
	genResp, err := http.DefaultClient.Do(genReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = genResp.Body.Close() }()
	if genResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(genResp.Body)
		t.Fatalf("generate-from-pcb status = %d, body = %s", genResp.StatusCode, body)
	}
	var generated generateSchematicResponse
	if err := json.NewDecoder(genResp.Body).Decode(&generated); err != nil {
		t.Fatal(err)
	}
	if !generated.WriteAccess {
		t.Error("WriteAccess = false for a freshly generated schematic")
	}
	if generated.Report.TotalFootprints != 2 {
		t.Errorf("TotalFootprints = %d, want 2", generated.Report.TotalFootprints)
	}
	if generated.Report.ResolvedCount != 1 {
		t.Errorf("ResolvedCount = %d, want 1 (the real Resistor_SMD footprint)", generated.Report.ResolvedCount)
	}
	if generated.Report.GenericCount != 1 {
		t.Errorf("GenericCount = %d, want 1 (the unrecognized Package_SO footprint)", generated.Report.GenericCount)
	}
	foundResolved, foundGeneric := false, false
	for _, res := range generated.Report.Resolutions {
		switch res.Ref {
		case "R1":
			if !res.Resolved || res.SymbolLibID != "Device:R" {
				t.Errorf("R1 resolution = %+v, want Resolved=true SymbolLibID=Device:R", res)
			}
			foundResolved = true
		case "U1":
			if res.Resolved {
				t.Errorf("U1 resolution = %+v, want Resolved=false (Package_SO has no safe generic mapping)", res)
			}
			foundGeneric = true
		}
	}
	if !foundResolved || !foundGeneric {
		t.Fatalf("did not find both expected resolutions in report: %+v", generated.Report.Resolutions)
	}

	// The stored result must actually be fetchable and non-empty -- not
	// just that the endpoint claimed success.
	getResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = getResp.Body.Close() }()
	var out schematicResponse
	if err := json.NewDecoder(getResp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.HasSchematic || out.Schematic == nil {
		t.Fatal("HasSchematic = false (or nil payload) after a successful generate-from-pcb")
	}
	if len(out.Schematic.Symbols) != 2 {
		t.Errorf("stored schematic has %d symbols, want 2", len(out.Schematic.Symbols))
	}
}

// TestGenerateSchematicFromPCBConflictsWithExisting mirrors
// TestCreateBlankSchematicConflictsWithExisting -- this endpoint is
// another way to create a project's first schematic, so it must refuse
// exactly the same way once one already exists.
func TestGenerateSchematicFromPCBConflictsWithExisting(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	blankReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/blank", nil)
	blankResp, err := http.DefaultClient.Do(blankReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blankResp.Body.Close() }()
	if blankResp.StatusCode != http.StatusCreated {
		t.Fatalf("blank schematic status = %d", blankResp.StatusCode)
	}

	genReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/generate-from-pcb", nil)
	genResp, err := http.DefaultClient.Do(genReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = genResp.Body.Close() }()
	if genResp.StatusCode != http.StatusConflict {
		body, _ := io.ReadAll(genResp.Body)
		t.Fatalf("generate-from-pcb status = %d, want 409, body = %s", genResp.StatusCode, body)
	}
}

// TestGenerateSchematicFromPCBForbiddenForNonOwner mirrors
// TestCreateBlankSchematicForbiddenForNonOwner -- same tenant-isolation
// discipline (R-ACC-4) every other schematic-creation endpoint already has.
func TestGenerateSchematicFromPCBForbiddenForNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	otherToken := signupAndLogin(t, authSvc)
	req := authedRequest(t, otherToken, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/generate-from-pcb", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", resp.StatusCode)
	}
}
