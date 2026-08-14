package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestGetNetClassesOnProjectWithNoProjectFile(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/net-classes", token, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out netClassesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out.HasProjectFile {
		t.Error("HasProjectFile = true for a project uploaded with no .kicad_pro")
	}
	if len(out.Classes) != 0 {
		t.Errorf("Classes = %v, want empty (no fabricated Default class)", out.Classes)
	}
}

func TestCreateEditDeleteNetClassLifecycle(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	createResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/net-classes", token, createNetClassRequest{
		Name:   "Default",
		Fields: map[string]float64{"clearance": 0.2, "track_width": 0.25},
	})
	defer func() { _ = createResp.Body.Close() }()
	if createResp.StatusCode != http.StatusOK {
		t.Fatalf("create status = %d, want 200", createResp.StatusCode)
	}
	var afterCreate netClassesResponse
	if err := json.NewDecoder(createResp.Body).Decode(&afterCreate); err != nil {
		t.Fatal(err)
	}
	if !afterCreate.HasProjectFile || len(afterCreate.Classes) != 1 {
		t.Fatalf("after create = %+v", afterCreate)
	}
	if afterCreate.Classes[0].Clearance != 0.2 || afterCreate.Classes[0].TrackWidth != 0.25 {
		t.Errorf("created class = %+v", afterCreate.Classes[0])
	}

	newClearance := 0.35
	editResp := doJSON(t, http.MethodPatch, srv.URL+"/api/projects/"+upload.ID+"/net-classes/Default", token, editNetClassRequest{
		Clearance: &newClearance,
	})
	defer func() { _ = editResp.Body.Close() }()
	if editResp.StatusCode != http.StatusOK {
		t.Fatalf("edit status = %d, want 200", editResp.StatusCode)
	}
	var afterEdit netClassesResponse
	if err := json.NewDecoder(editResp.Body).Decode(&afterEdit); err != nil {
		t.Fatal(err)
	}
	if afterEdit.Classes[0].Clearance != 0.35 {
		t.Errorf("clearance after edit = %v, want 0.35", afterEdit.Classes[0].Clearance)
	}
	if afterEdit.Classes[0].TrackWidth != 0.25 {
		t.Errorf("track_width should be untouched by editing clearance, got %v", afterEdit.Classes[0].TrackWidth)
	}

	deleteResp := doJSON(t, http.MethodDelete, srv.URL+"/api/projects/"+upload.ID+"/net-classes/Default", token, nil)
	defer func() { _ = deleteResp.Body.Close() }()
	if deleteResp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", deleteResp.StatusCode)
	}
	var afterDelete netClassesResponse
	if err := json.NewDecoder(deleteResp.Body).Decode(&afterDelete); err != nil {
		t.Fatal(err)
	}
	if len(afterDelete.Classes) != 0 {
		t.Errorf("classes after delete = %v, want empty", afterDelete.Classes)
	}
}

func TestCreateNetClassDuplicateNameConflict(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	req := createNetClassRequest{Name: "Default"}
	first := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/net-classes", token, req)
	_ = first.Body.Close()
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first create status = %d", first.StatusCode)
	}

	second := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/net-classes", token, req)
	defer func() { _ = second.Body.Close() }()
	if second.StatusCode != http.StatusConflict {
		t.Errorf("second create status = %d, want 409", second.StatusCode)
	}
}

func TestEditUnknownNetClassNotFound(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	newClearance := 0.2
	resp := doJSON(t, http.MethodPatch, srv.URL+"/api/projects/"+upload.ID+"/net-classes/nope", token, editNetClassRequest{Clearance: &newClearance})
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestNetClassPatternCreateAndDelete(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	addResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/net-class-patterns", token, createPatternRequest{
		NetClass: "pwr", Pattern: "+12V",
	})
	defer func() { _ = addResp.Body.Close() }()
	if addResp.StatusCode != http.StatusOK {
		t.Fatalf("add pattern status = %d", addResp.StatusCode)
	}
	var afterAdd netClassesResponse
	if err := json.NewDecoder(addResp.Body).Decode(&afterAdd); err != nil {
		t.Fatal(err)
	}
	if len(afterAdd.Patterns) != 1 || afterAdd.Patterns[0].Pattern != "+12V" {
		t.Fatalf("patterns after add = %+v", afterAdd.Patterns)
	}

	delResp := doJSON(t, http.MethodDelete, srv.URL+"/api/projects/"+upload.ID+"/net-class-patterns/0", token, nil)
	defer func() { _ = delResp.Body.Close() }()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete pattern status = %d", delResp.StatusCode)
	}
	var afterDelete netClassesResponse
	if err := json.NewDecoder(delResp.Body).Decode(&afterDelete); err != nil {
		t.Fatal(err)
	}
	if len(afterDelete.Patterns) != 0 {
		t.Errorf("patterns after delete = %v, want empty", afterDelete.Patterns)
	}
}

func TestSetDesignRulePresets(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := doJSON(t, http.MethodPut, srv.URL+"/api/projects/"+upload.ID+"/design-rule-presets", token, setPresetsRequest{
		TrackWidths: []float64{0, 0.15, 0.25},
	})
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out netClassesResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.TrackWidthPresets) != 3 || out.TrackWidthPresets[1] != 0.15 {
		t.Errorf("track width presets = %v", out.TrackWidthPresets)
	}
}

func TestNetClassesRejectsNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	otherToken := signupAndLogin(t, authSvc)
	resp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/net-classes", otherToken, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}

func TestDeleteProjectReleasesProKicadBlob(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	createResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/net-classes", token, createNetClassRequest{Name: "Default"})
	_ = createResp.Body.Close()
	if createResp.StatusCode != http.StatusOK {
		t.Fatalf("create status = %d", createResp.StatusCode)
	}

	delResp := doJSON(t, http.MethodDelete, srv.URL+"/api/projects/"+upload.ID, token, nil)
	defer func() { _ = delResp.Body.Close() }()
	if delResp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete project status = %d, want 204", delResp.StatusCode)
	}
}
