package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// realSchematic reads a real, cited corpus file
// (backend/testdata/schematics/SOURCES.md) rather than a fabricated
// literal -- CLAUDE.md's "do not guess file-format facts" rule.
func realSchematic(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "schematics", name))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("test data not present; run scripts/fetch-test-boards.sh")
		}
		t.Fatalf("reading %s: %v", name, err)
	}
	return string(b)
}

func uploadTestSchematic(t *testing.T, srv *httptest.Server, token, projectID, src string) *http.Response {
	t.Helper()
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+projectID+"/schematic", strings.NewReader(src))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestGetSchematicOnProjectWithNoSchematic(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out schematicResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.HasSchematic {
		t.Error("HasSchematic = true for a project uploaded with no .kicad_sch")
	}
	if out.Schematic != nil {
		t.Error("Schematic payload should be nil when none has been uploaded")
	}
}

// TestUploadThenGetSchematicRoundTrip confirms the whole slice-1 path end to
// end against a real file: upload a board project, attach a real
// Arduino_Uno.kicad_sch, then GET it back and confirm the extracted counts
// match schview's own extraction tests (independently grep-verified against
// the same file).
func TestUploadThenGetSchematicRoundTrip(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)
	src := realSchematic(t, "Arduino_Uno.kicad_sch")

	uploadResp := uploadTestSchematic(t, srv, token, upload.ID, src)
	defer func() { _ = uploadResp.Body.Close() }()
	if uploadResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(uploadResp.Body)
		t.Fatalf("schematic upload status = %d, body = %s", uploadResp.StatusCode, body)
	}
	var uploaded uploadSchematicResponse
	if err := json.NewDecoder(uploadResp.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded.KicadVersion != "20221206" {
		t.Errorf("KicadVersion = %q, want 20221206", uploaded.KicadVersion)
	}
	if !uploaded.WriteAccess {
		t.Error("WriteAccess = false, want true for an allowlisted schematic version")
	}

	getResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = getResp.Body.Close() }()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("get status = %d, want 200", getResp.StatusCode)
	}
	var out schematicResponse
	if err := json.NewDecoder(getResp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.HasSchematic {
		t.Fatal("HasSchematic = false after a successful schematic upload")
	}
	if out.Schematic == nil {
		t.Fatal("Schematic payload is nil after a successful upload")
	}
	if len(out.Schematic.Symbols) != 9 {
		t.Errorf("len(Symbols) = %d, want 9", len(out.Schematic.Symbols))
	}
	if len(out.Schematic.Wires) != 37 {
		t.Errorf("len(Wires) = %d, want 37", len(out.Schematic.Wires))
	}
	if len(out.Schematic.Labels) != 26 {
		t.Errorf("len(Labels) = %d, want 26", len(out.Schematic.Labels))
	}
	def, ok := out.Schematic.SymbolDefs["Connector_Generic:Conn_01x06"]
	if !ok {
		t.Fatal("missing real symbol-def graphics for Connector_Generic:Conn_01x06 over the wire")
	}
	if len(def.Rectangles) != 7 || len(def.Pins) != 6 {
		t.Errorf("Conn_01x06 def = %d rectangles, %d pins; want 7, 6", len(def.Rectangles), len(def.Pins))
	}
}

func TestUploadSchematicRejectsGarbage(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := uploadTestSchematic(t, srv, token, upload.ID, "not a kicad file")
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestUploadSchematicRejectsWrongFileKind(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	// A real .kicad_pcb is syntactically valid s-expressions but the wrong
	// root head -- must be rejected, not silently accepted as a schematic.
	resp := uploadTestSchematic(t, srv, token, upload.ID, testBoard(t))
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (a .kicad_pcb body is not a valid .kicad_sch)", resp.StatusCode)
	}
}

func TestUploadSchematicRejectsUnauthenticated(t *testing.T) {
	srv := newTestServer(t)
	resp, err := http.Post(srv.URL+"/api/projects/does-not-matter/schematic", "application/octet-stream", strings.NewReader(realSchematic(t, "Arduino_Uno.kicad_sch"))) //nolint:noctx
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestUploadSchematicForbiddenForNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	otherToken := signupAndLogin(t, authSvc)
	resp := uploadTestSchematic(t, srv, otherToken, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

// TestUploadSchematicReplacesPrevious confirms a second upload becomes the
// project's new current schematic (mirrors saveProjectPro's checkpoint-
// replace discipline), not an additional revision -- this slice is
// deliberately not revisioned yet (tmp/phase-3/ROADMAP.md).
func TestUploadSchematicReplacesPrevious(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	firstResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	_ = firstResp.Body.Close()
	if firstResp.StatusCode != http.StatusCreated {
		t.Fatalf("first upload status = %d, want 201", firstResp.StatusCode)
	}

	secondResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "complex_hierarchy.kicad_sch"))
	defer func() { _ = secondResp.Body.Close() }()
	if secondResp.StatusCode != http.StatusCreated {
		t.Fatalf("second upload status = %d, want 201", secondResp.StatusCode)
	}
	var uploaded uploadSchematicResponse
	if err := json.NewDecoder(secondResp.Body).Decode(&uploaded); err != nil {
		t.Fatal(err)
	}
	if uploaded.KicadVersion != "20230121" {
		t.Errorf("KicadVersion = %q, want 20230121 (complex_hierarchy.kicad_sch's own version)", uploaded.KicadVersion)
	}

	getResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = getResp.Body.Close() }()
	var out schematicResponse
	if err := json.NewDecoder(getResp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Schematic.Symbols) != 27 {
		t.Errorf("len(Symbols) = %d, want 27 (complex_hierarchy.kicad_sch's count, not Arduino_Uno's)", len(out.Schematic.Symbols))
	}
	if len(out.Schematic.Sheets) != 2 {
		t.Errorf("len(Sheets) = %d, want 2 (complex_hierarchy.kicad_sch's own sheets)", len(out.Schematic.Sheets))
	}
}

// dialAndDrainSchematicLoad connects to projectID's schematic WS endpoint,
// reads and discards LEASE and SCHEMATIC_LOAD, and returns the open
// connection ready for mutation frames -- mirrors
// dialAndDrainBoardLoad (main_test.go) for the schematic route.
func dialAndDrainSchematicLoad(t *testing.T, srv *httptest.Server, token, projectID string) *websocket.Conn {
	t.Helper()
	headers := http.Header{}
	headers.Set("Authorization", "Bearer "+token)
	headers.Set("Origin", "http://allowed.example")
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws/projects/" + projectID + "/schematic"
	conn, wsResp, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		t.Fatalf("Dial: %v (resp %v)", err, wsResp)
	}
	t.Cleanup(func() { _ = conn.Close() })

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage (LEASE): %v", err)
	}
	var lease map[string]any
	if err := json.Unmarshal(msg, &lease); err != nil {
		t.Fatal(err)
	}
	if lease["type"] != "LEASE" {
		t.Fatalf("first frame = %v, want LEASE", lease)
	}

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, loadMsg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage (SCHEMATIC_LOAD): %v", err)
	}
	var load map[string]any
	if err := json.Unmarshal(loadMsg, &load); err != nil {
		t.Fatal(err)
	}
	if load["type"] != "SCHEMATIC_LOAD" {
		t.Fatalf("second frame = %v, want SCHEMATIC_LOAD", load)
	}
	return conn
}

// TestCreateSymbolThenSaveThenReload is Phase 3 slice 2's own end-to-end
// path: upload a project + a real schematic, connect over WS, place a real
// hosted-library symbol (CREATE_SYMBOL), save, and confirm a fresh GET
// (which re-parses the newly saved blob from scratch, not the live
// in-memory session) reports the new symbol -- proving the save path
// actually persisted the mutation, not just applied it in memory.
func TestCreateSymbolThenSaveThenReload(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	uploadResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	defer func() { _ = uploadResp.Body.Close() }()
	if uploadResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", uploadResp.StatusCode)
	}

	before := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = before.Body.Close() }()
	var beforeOut schematicResponse
	if err := json.NewDecoder(before.Body).Decode(&beforeOut); err != nil {
		t.Fatal(err)
	}
	symbolsBefore := len(beforeOut.Schematic.Symbols)

	conn := dialAndDrainSchematicLoad(t, srv, token, upload.ID)

	env := map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_SYMBOL",
		"parameters": map[string]any{"symbol_id": "Device:LED", "x": 100, "y": 100, "unit": 1},
	}
	b, _ := json.Marshal(env)
	if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, ackMsg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage (ACK): %v", err)
	}
	var ack map[string]any
	if err := json.Unmarshal(ackMsg, &ack); err != nil {
		t.Fatal(err)
	}
	if ack["type"] != "ACK" || ack["action"] != "CREATE_SYMBOL" {
		t.Fatalf("ACK = %v", ack)
	}

	saveReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/save", nil)
	saveResp, err := http.DefaultClient.Do(saveReq)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = saveResp.Body.Close() }()
	if saveResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(saveResp.Body)
		t.Fatalf("save status = %d, body = %s", saveResp.StatusCode, body)
	}

	after := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = after.Body.Close() }()
	var afterOut schematicResponse
	if err := json.NewDecoder(after.Body).Decode(&afterOut); err != nil {
		t.Fatal(err)
	}
	if len(afterOut.Schematic.Symbols) != symbolsBefore+1 {
		t.Fatalf("symbol count after save+reload = %d, want %d", len(afterOut.Schematic.Symbols), symbolsBefore+1)
	}
	found := false
	for _, sym := range afterOut.Schematic.Symbols {
		if sym.LibID == "Device:LED" {
			found = true
		}
	}
	if !found {
		t.Fatal("saved+reloaded schematic does not contain the newly placed Device:LED symbol")
	}
}

// TestCreateBlankSchematic covers the "New blank schematic" project-flow
// gap this session's own review flagged: before handleCreateBlankSchematic,
// a project with no .kicad_sch yet could only ever get one via upload --
// there was no way to start a schematic from true scratch, unlike the PCB
// side's "New blank project".
func TestCreateBlankSchematic(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/blank", nil)
	blankResp, err := http.DefaultClient.Do(resp)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = blankResp.Body.Close() }()
	if blankResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(blankResp.Body)
		t.Fatalf("create blank schematic status = %d, body = %s", blankResp.StatusCode, body)
	}
	var created uploadSchematicResponse
	if err := json.NewDecoder(blankResp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if !created.WriteAccess {
		t.Error("WriteAccess = false for a freshly created blank schematic")
	}

	getResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/schematic", token, nil)
	defer func() { _ = getResp.Body.Close() }()
	var out schematicResponse
	if err := json.NewDecoder(getResp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if !out.HasSchematic {
		t.Fatal("HasSchematic = false after creating a blank schematic")
	}
	if out.Schematic == nil {
		t.Fatal("Schematic payload is nil after creating a blank schematic")
	}
	if len(out.Schematic.Symbols) != 0 || len(out.Schematic.Wires) != 0 {
		t.Errorf("blank schematic has %d symbols, %d wires; want 0, 0", len(out.Schematic.Symbols), len(out.Schematic.Wires))
	}
}

// TestCreateBlankSchematicConflictsWithExisting confirms this endpoint
// refuses to silently overwrite a schematic the project already has
// (blank or uploaded) -- re-upload is the only sanctioned way to replace
// one, per handleCreateBlankSchematic's own doc comment.
func TestCreateBlankSchematicConflictsWithExisting(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	uploadResp := uploadTestSchematic(t, srv, token, upload.ID, realSchematic(t, "Arduino_Uno.kicad_sch"))
	_ = uploadResp.Body.Close()
	if uploadResp.StatusCode != http.StatusCreated {
		t.Fatalf("schematic upload status = %d, want 201", uploadResp.StatusCode)
	}

	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/blank", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("status = %d, want 409 (project already has a schematic)", resp.StatusCode)
	}
}

func TestCreateBlankSchematicForbiddenForNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	otherToken := signupAndLogin(t, authSvc)
	req := authedRequest(t, otherToken, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/blank", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

// TestCreateBlankSchematicThenAuthorOverWS is the full "start from true
// scratch" flow: create a blank schematic (no upload at all), connect over
// WS, and place a real symbol -- the same authoring path
// TestCreateSymbolThenSaveThenReload already proves against an uploaded
// file, exercised here against one this codebase generated itself.
func TestCreateBlankSchematicThenAuthorOverWS(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	blankReq := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/schematic/blank", nil)
	blankResp, err := http.DefaultClient.Do(blankReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = blankResp.Body.Close()
	if blankResp.StatusCode != http.StatusCreated {
		t.Fatalf("create blank schematic status = %d, want 201", blankResp.StatusCode)
	}

	conn := dialAndDrainSchematicLoad(t, srv, token, upload.ID)
	env := map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_SYMBOL",
		"parameters": map[string]any{"symbol_id": "Device:R", "x": 50, "y": 50, "unit": 1},
	}
	b, _ := json.Marshal(env)
	if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, ackMsg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage (ACK): %v", err)
	}
	var ack map[string]any
	if err := json.Unmarshal(ackMsg, &ack); err != nil {
		t.Fatal(err)
	}
	if ack["type"] != "ACK" || ack["action"] != "CREATE_SYMBOL" {
		t.Fatalf("placing a symbol against a blank schematic did not ACK: %v", ack)
	}
}
