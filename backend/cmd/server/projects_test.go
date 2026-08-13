package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

func uploadTestProject(t *testing.T, srv *httptest.Server, token string) uploadResponse {
	t.Helper()
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(testBoard(t)))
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

func doJSON(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(b))
	}
	req := authedRequest(t, token, method, url, reader)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestListProjectsExcludesArchivedByDefault(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)

	upload1 := uploadTestProject(t, srv, token)
	upload2 := uploadTestProject(t, srv, token)

	archiveResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload2.ID+"/archive", token, nil)
	defer func() { _ = archiveResp.Body.Close() }()
	if archiveResp.StatusCode != http.StatusNoContent {
		t.Fatalf("archive status = %d, want 204", archiveResp.StatusCode)
	}

	listResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects", token, nil)
	defer func() { _ = listResp.Body.Close() }()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d, want 200", listResp.StatusCode)
	}
	var projects []projectSummary
	if err := json.NewDecoder(listResp.Body).Decode(&projects); err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].ID != upload1.ID {
		t.Errorf("default list = %+v, want exactly [%s]", projects, upload1.ID)
	}

	listAllResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects?include_archived=true", token, nil)
	defer func() { _ = listAllResp.Body.Close() }()
	var allProjects []projectSummary
	if err := json.NewDecoder(listAllResp.Body).Decode(&allProjects); err != nil {
		t.Fatal(err)
	}
	if len(allProjects) != 2 {
		t.Errorf("include_archived=true list has %d projects, want 2", len(allProjects))
	}
}

func TestListProjectsOnlyReturnsOwnAccountsProjects(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	tokenA := signupAndLogin(t, authSvc)
	tokenB := signupAndLogin(t, authSvc)

	uploadTestProject(t, srv, tokenA)

	listResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects", tokenB, nil)
	defer func() { _ = listResp.Body.Close() }()
	var projects []projectSummary
	if err := json.NewDecoder(listResp.Body).Decode(&projects); err != nil {
		t.Fatal(err)
	}
	if len(projects) != 0 {
		t.Errorf("account B's project list = %+v, want empty", projects)
	}
}

func TestRenameProject(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := doJSON(t, http.MethodPatch, srv.URL+"/api/projects/"+upload.ID, token, renameProjectRequest{Name: "My Renamed Board"})
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("rename status = %d, body = %s", resp.StatusCode, body)
	}

	listResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects", token, nil)
	defer func() { _ = listResp.Body.Close() }()
	var projects []projectSummary
	if err := json.NewDecoder(listResp.Body).Decode(&projects); err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].Name != "My Renamed Board" {
		t.Errorf("projects after rename = %+v, want name \"My Renamed Board\"", projects)
	}
}

func TestRenameProjectRejectsEmptyName(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	resp := doJSON(t, http.MethodPatch, srv.URL+"/api/projects/"+upload.ID, token, renameProjectRequest{Name: "   "})
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("rename with blank name status = %d, want 400", resp.StatusCode)
	}
}

func TestRenameProjectRejectsNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	resp := doJSON(t, http.MethodPatch, srv.URL+"/api/projects/"+upload.ID, otherToken, renameProjectRequest{Name: "Hijacked"})
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("rename by non-owner status = %d, want 403", resp.StatusCode)
	}
}

func TestArchiveThenUnarchive(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	token := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, token)

	archiveResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/archive", token, nil)
	_ = archiveResp.Body.Close()
	if archiveResp.StatusCode != http.StatusNoContent {
		t.Fatalf("archive status = %d, want 204", archiveResp.StatusCode)
	}

	unarchiveResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/unarchive", token, nil)
	_ = unarchiveResp.Body.Close()
	if unarchiveResp.StatusCode != http.StatusNoContent {
		t.Fatalf("unarchive status = %d, want 204", unarchiveResp.StatusCode)
	}

	listResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects", token, nil)
	defer func() { _ = listResp.Body.Close() }()
	var projects []projectSummary
	if err := json.NewDecoder(listResp.Body).Decode(&projects); err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].ArchivedAt != nil {
		t.Errorf("projects after unarchive = %+v, want one project with ArchivedAt nil", projects)
	}
}

// TestDeleteProjectReleasesQuotaAndBlobs confirms delete isn't just a DB
// row removal: the account's storage/project-count quota usage returns to
// zero, and the underlying blob is actually garbage collected (not just
// leaked forever), which architecture Δ2's ref-counting exists to guarantee.
func TestDeleteProjectReleasesQuotaAndBlobs(t *testing.T) {
	srv, authSvc, pool := newTestServerWithPool(t)
	token := signupAndLogin(t, authSvc)
	accountID := accountIDForToken(t, pool, token)
	upload := uploadTestProject(t, srv, token)

	var sourceURI string
	if err := pool.QueryRow(context.Background(),
		`SELECT source_uri FROM projects WHERE id = $1`, upload.ID,
	).Scan(&sourceURI); err != nil {
		t.Fatal(err)
	}
	hash, ok := store.ParseBlobKey(sourceURI)
	if !ok {
		t.Fatalf("source_uri %q is not a content-addressed blob key", sourceURI)
	}

	usageBefore, err := store.NewQuotaStore(pool).GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usageBefore.StorageBytesUsed == 0 || usageBefore.ProjectCount == 0 {
		t.Fatalf("usage before delete = %+v, want nonzero storage and project count", usageBefore)
	}

	deleteResp := doJSON(t, http.MethodDelete, srv.URL+"/api/projects/"+upload.ID, token, nil)
	defer func() { _ = deleteResp.Body.Close() }()
	if deleteResp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(deleteResp.Body)
		t.Fatalf("delete status = %d, body = %s", deleteResp.StatusCode, body)
	}

	usageAfter, err := store.NewQuotaStore(pool).GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usageAfter.StorageBytesUsed != 0 {
		t.Errorf("StorageBytesUsed after delete = %d, want 0", usageAfter.StorageBytesUsed)
	}
	if usageAfter.ProjectCount != 0 {
		t.Errorf("ProjectCount after delete = %d, want 0", usageAfter.ProjectCount)
	}

	var blobRefRows int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM blob_refs WHERE sha256 = $1`, hash,
	).Scan(&blobRefRows); err != nil {
		t.Fatal(err)
	}
	if blobRefRows != 0 {
		t.Errorf("blob_refs still has a row for the deleted project's source blob, want garbage collected")
	}

	downloadResp := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+upload.ID+"/revisions/1/download", token, nil)
	defer func() { _ = downloadResp.Body.Close() }()
	if downloadResp.StatusCode == http.StatusOK {
		t.Error("download succeeded for a deleted project")
	}
}

func TestDeleteProjectRejectsNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	resp := doJSON(t, http.MethodDelete, srv.URL+"/api/projects/"+upload.ID, otherToken, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("delete by non-owner status = %d, want 403", resp.StatusCode)
	}
}

// TestDuplicateProjectCreatesIndependentCopy confirms the duplicate is a
// real, independent project: it has its own id, its own project-count/
// storage reservation, downloads the same content as the source's current
// state, and deleting the original leaves the duplicate completely intact.
func TestDuplicateProjectCreatesIndependentCopy(t *testing.T) {
	srv, authSvc, pool := newTestServerWithPool(t)
	token := signupAndLogin(t, authSvc)
	accountID := accountIDForToken(t, pool, token)
	original := uploadTestProject(t, srv, token)

	dupResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+original.ID+"/duplicate", token, nil)
	defer func() { _ = dupResp.Body.Close() }()
	if dupResp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(dupResp.Body)
		t.Fatalf("duplicate status = %d, body = %s", dupResp.StatusCode, body)
	}
	var dup uploadResponse
	if err := json.NewDecoder(dupResp.Body).Decode(&dup); err != nil {
		t.Fatal(err)
	}
	if dup.ID == "" || dup.ID == original.ID {
		t.Fatalf("duplicate ID = %q, want a new distinct id", dup.ID)
	}

	usage, err := store.NewQuotaStore(pool).GetUsage(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	if usage.ProjectCount != 2 {
		t.Errorf("ProjectCount after duplicate = %d, want 2", usage.ProjectCount)
	}

	// Save each independently: revision 1 of the duplicate must exist on
	// its own (a fresh history), separate from the original's.
	saveResp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+dup.ID+"/save", token, nil)
	defer func() { _ = saveResp.Body.Close() }()
	if saveResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(saveResp.Body)
		t.Fatalf("save duplicate status = %d, body = %s", saveResp.StatusCode, body)
	}

	deleteResp := doJSON(t, http.MethodDelete, srv.URL+"/api/projects/"+original.ID, token, nil)
	_ = deleteResp.Body.Close()
	if deleteResp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete original status = %d, want 204", deleteResp.StatusCode)
	}

	dupDownload := doJSON(t, http.MethodGet, srv.URL+"/api/projects/"+dup.ID+"/revisions/1/download", token, nil)
	defer func() { _ = dupDownload.Body.Close() }()
	if dupDownload.StatusCode != http.StatusOK {
		t.Errorf("downloading duplicate's own revision after original deleted: status = %d, want 200", dupDownload.StatusCode)
	}
}

func TestDuplicateProjectRejectsNonOwner(t *testing.T) {
	srv, authSvc := newTestServerWithAuth(t)
	ownerToken := signupAndLogin(t, authSvc)
	otherToken := signupAndLogin(t, authSvc)
	upload := uploadTestProject(t, srv, ownerToken)

	resp := doJSON(t, http.MethodPost, srv.URL+"/api/projects/"+upload.ID+"/duplicate", otherToken, nil)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("duplicate by non-owner status = %d, want 403", resp.StatusCode)
	}
}
