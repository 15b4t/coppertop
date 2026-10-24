package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/budget"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/eval"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/ops"
	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

func dockerRunner(t *testing.T) drc.Runner {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	if exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run() != nil {
		t.Skip("no kicad image")
	}
	b := batch.KiCadBuild{Name: "k9", DockerImage: "kicad/kicad:9.0", Supports: map[batch.Operation]bool{batch.OpDRC: true}, MaxOpenableFormatVersion: 20241229}
	return drc.SandboxRunner{Sandbox: batch.NewSandbox([]batch.KiCadBuild{b}, t.TempDir(), 2, 120*time.Second, 2_000_000)}
}

type proposeEnv struct {
	srv   *httptest.Server
	ad    *assistantDeps
	token string
	other string
	pid   string
	c     eval.Case
}

func proposeSetup(t *testing.T) *proposeEnv {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	runner := dockerRunner(t)
	raw, err := os.ReadFile("../../testdata/boards/small.kicad_pcb")
	if err != nil {
		t.Skip("small board missing")
	}
	c, err := eval.Generate(context.Background(), runner, "small", string(raw), 20241229, eval.NudgeFootprint, 1, 12)
	if err != nil {
		t.Fatal(err)
	}
	ad := fakeDeps(&eval.ScriptedModel{Ops: c.Truth})
	ad.proposals = newProposalStore()
	ad.ceilings = budget.DefaultCeilings()

	pool, err := store.Open(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := store.ApplyMigrations(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	ad.runs = store.NewAssistantRunStore(pool)
	authSvc := auth.New(pool, mail.NewDevSender())
	mux := newMuxWithAssistant(pool, &store.LocalDiskStore{Root: t.TempDir()}, []string{"http://allowed.example"}, authSvc, t.TempDir(),
		RetentionConfig{PromotionBytes: defaultCheckpointPromotionBytes, RetentionDepth: defaultCheckpointRetentionDepth},
		EvictionConfig{IdleTimeout: defaultEvictionIdleTimeout, MaxResidentSessions: defaultEvictionMaxResident}, ad)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	token := signupAndLogin(t, authSvc)
	resp, err := http.DefaultClient.Do(authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects", strings.NewReader(c.Board)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var up uploadResponse
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil || up.ID == "" {
		t.Fatalf("upload: %v", err)
	}
	return &proposeEnv{srv: srv, ad: ad, token: token, other: signupAndLogin(t, authSvc), pid: up.ID, c: c}
}

func (e *proposeEnv) do(t *testing.T, token, method, path, body string) (int, string) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	resp, err := http.DefaultClient.Do(authedRequest(t, token, method, e.srv.URL+"/api/projects/"+e.pid+"/assistant"+path, rd))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func proposalFromSSE(t *testing.T, body string) map[string]any {
	t.Helper()
	i := strings.Index(body, "event: proposal\ndata: ")
	if i < 0 {
		t.Fatalf("no proposal event: %s", body)
	}
	line := body[i+len("event: proposal\ndata: "):]
	line = line[:strings.Index(line, "\n")]
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestProposalLifecycleEndToEndWithRealDRC(t *testing.T) {
	e := proposeSetup(t)
	ids, _ := json.Marshal(map[string]any{"violation_ids": e.c.Targets})

	if code, _ := e.do(t, "", http.MethodPost, "/propose", string(ids)); code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated propose: %d", code)
	}
	if code, _ := e.do(t, e.other, http.MethodPost, "/propose", string(ids)); code != http.StatusNotFound {
		t.Fatalf("non-owner propose: %d", code)
	}

	code, body := e.do(t, e.token, http.MethodPost, "/propose", string(ids))
	if code != http.StatusOK {
		t.Fatalf("propose: %d %s", code, body)
	}
	res := proposalFromSSE(t, body)
	if res["outcome"] != "cleared" || res["introduced_errors"].(float64) != 0 {
		t.Fatalf("oracle on its own perturbation must clear it: %v", res)
	}
	pid := res["proposal_id"].(string)

	// Nothing has touched the live board yet.
	router, err := e.liveRouter(t)
	if err != nil {
		t.Fatal(err)
	}
	before, v0 := router.Session().Snapshot()
	if before != e.c.Board {
		t.Fatal("live board changed before merge")
	}

	// Review surface: text diff + delta.
	code, body = e.do(t, e.token, http.MethodGet, "/proposals/"+pid, "")
	if code != http.StatusOK || !strings.Contains(body, `"diff_text"`) || !strings.Contains(body, "\\n+") {
		t.Fatalf("view: %d %s", code, body)
	}
	if code, _ := e.do(t, e.other, http.MethodGet, "/proposals/"+pid, ""); code != http.StatusNotFound {
		t.Fatalf("non-owner view: %d", code)
	}
	if code, _ := e.do(t, e.other, http.MethodPost, "/proposals/"+pid+"/merge", ""); code != http.StatusNotFound {
		t.Fatalf("non-owner merge: %d", code)
	}

	// Merge: ordinary logged, versioned, undoable command.
	code, body = e.do(t, e.token, http.MethodPost, "/proposals/"+pid+"/merge", "")
	if code != http.StatusOK {
		t.Fatalf("merge: %d %s", code, body)
	}
	after, v1 := router.Session().Snapshot()
	want := expectedAfter(t, e.c)
	if after != want {
		t.Fatal("merged board must be byte-identical to the fork that real DRC checked")
	}
	if v1 != v0+uint64(len(e.c.Truth)) {
		t.Fatalf("doc_version %d -> %d", v0, v1)
	}
	var rows int
	if err := e.ad.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM session_commands WHERE project_id = $1 AND action = 'MOVE_COMPONENT'`, e.pid).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("merge must be logged as an ordinary command: rows=%d err=%v", rows, err)
	}
	// G6: undoable by the normal undo stack, restoring the pre-merge bytes.
	if _, _, _, err := router.Session().Undo(); err != nil {
		t.Fatal(err)
	}
	if got, _ := router.Session().Snapshot(); got != before {
		t.Fatal("undoing the merged proposal must restore the original board byte-exactly")
	}
	if code, _ := e.do(t, e.token, http.MethodPost, "/proposals/"+pid+"/merge", ""); code != http.StatusNotFound {
		t.Fatalf("a merged proposal is gone: %d", code)
	}
	var kind string
	if err := e.ad.pool.QueryRow(context.Background(), `SELECT kind FROM assistant_runs WHERE project_id = $1`, e.pid).Scan(&kind); err != nil || kind != "proposal" {
		t.Fatalf("run not recorded: %v %s", err, kind)
	}
}

func TestStaleProposalMergeRefusedAndRejectFreesIt(t *testing.T) {
	e := proposeSetup(t)
	ids, _ := json.Marshal(map[string]any{"violation_ids": e.c.Targets})
	_, body := e.do(t, e.token, http.MethodPost, "/propose", string(ids))
	pid := proposalFromSSE(t, body)["proposal_id"].(string)

	router, _ := e.liveRouter(t)
	// The human edits something first (any command moves doc_version).
	for id := range router.Session().Index {
		if h, locked, ok := router.Session().NodeInfo(id); ok && h == "footprint" && !locked && id != e.c.Truth[0].Target {
			if err := router.Session().Apply(id, session.MoveCommand{X: 1, Y: 1}); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	before, _ := router.Session().Snapshot()
	code, body := e.do(t, e.token, http.MethodPost, "/proposals/"+pid+"/merge", "")
	if code != http.StatusConflict || !strings.Contains(body, "STALE_PROPOSAL") {
		t.Fatalf("stale merge: %d %s", code, body)
	}
	if got, _ := router.Session().Snapshot(); got != before {
		t.Fatal("a refused stale merge touched the live board")
	}
	if code, _ := e.do(t, e.token, http.MethodPost, "/proposals/"+pid+"/reject", ""); code != http.StatusNoContent {
		t.Fatalf("reject: %d", code)
	}
	if code, _ := e.do(t, e.token, http.MethodGet, "/proposals/"+pid, ""); code != http.StatusNotFound {
		t.Fatalf("rejected proposal should be gone: %d", code)
	}
}

func TestProposeRouteAbsentWithoutProposalFlag(t *testing.T) {
	ad := fakeDeps(&eval.ScriptedModel{})
	srv, _, tp := assistantServer(t, ad)
	token, id, _ := strings.Cut(tp, "|")
	req := authedRequest(t, token, http.MethodPost, srv.URL+"/api/projects/"+id+"/assistant/propose", strings.NewReader("{}"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("propose must not exist unless ASSISTANT_PROPOSALS_ENABLED: %d", resp.StatusCode)
	}
}

// liveRouter reaches the in-memory router the server holds for the project.
func (e *proposeEnv) liveRouter(t *testing.T) (interface {
	Session() *session.Session
}, error) {
	t.Helper()
	r, err := e.ad.registry.routerFor(context.Background(), e.pid)
	return r, err
}

// expectedAfter applies the case's truth ops to the perturbed board independently, with no server involved.
func expectedAfter(t *testing.T, c eval.Case) string {
	t.Helper()
	doc, err := kicad.ParseAsPCB(context.Background(), c.Board)
	if err != nil {
		t.Fatal(err)
	}
	s := session.New("x", "x", doc)
	for _, op := range c.Truth {
		var p struct{ X, Y float64 }
		if err := json.Unmarshal(op.Params, &p); err != nil {
			t.Fatal(err)
		}
		if err := s.Apply(op.Target, session.MoveCommand{X: p.X, Y: p.Y}); err != nil {
			t.Fatal(err)
		}
	}
	out, _ := s.Snapshot()
	return out
}

// Server-initiated merge must honor a create op's pre-assigned identity for EVERY create action, so the merged
// bytes equal the fork real DRC saw (the uuid is in the file), and each must log + undo like a WS command.
func TestServerApplyHonorsCreateIdentities(t *testing.T) {
	e := proposeSetup(t)
	router, err := e.ad.registry.routerFor(context.Background(), e.pid)
	if err != nil {
		t.Fatal(err)
	}
	reg := ops.Default()
	sess := router.Session()
	mk := func(name, params string) session.ReplayEntry {
		entry, err := reg.Validate(sess, ops.Op{Name: name, Params: json.RawMessage(params)})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return entry
	}
	entries := []session.ReplayEntry{
		mk("create_trace", `{"start_x":1,"start_y":1,"end_x":5,"end_y":1,"width":0.25,"layer":"F.Cu","net":0}`),
		mk("create_via", `{"x":3,"y":3,"size":0.8,"drill":0.4,"layer1":"F.Cu","layer2":"B.Cu","net":0}`),
		mk("create_graphic", `{"start_x":0,"start_y":0,"end_x":2,"end_y":2,"width":0.12,"layer":"F.SilkS"}`),
		mk("create_text", `{"text":"hi","x":1,"y":1,"angle":0,"layer":"F.SilkS","height":1,"thickness":0.15}`),
		mk("create_zone", `{"layer":"F.Cu","net":0,"net_name":"","outline":[{"x":0,"y":0},{"x":4,"y":0},{"x":4,"y":4}],"connect_pads_solid":false,"clearance":0.2,"min_thickness":0.2,"thermal_gap":0.3,"thermal_bridge_width":0.3,"min_island_area":0,"hatch_edge":0.5,"priority":0}`),
	}
	before, v0 := sess.Snapshot()
	err = router.WithServerBatch(context.Background(), func(o ws.ServerOps) error {
		for _, en := range entries {
			if err := o.Apply(en); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if _, _, ok := sess.NodeInfo(en.TargetUUID); !ok {
			t.Errorf("%s: pre-assigned id %s was not used", en.Action, en.TargetUUID)
		}
	}
	var rows int
	if err := e.ad.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM session_commands WHERE project_id = $1 AND target_uuid = ANY($2::uuid[])`, e.pid, ids(entries)).Scan(&rows); err != nil || rows != len(entries) {
		t.Fatalf("logged rows with the pre-assigned ids: %d err=%v", rows, err)
	}
	if sess.CurrentDocVersion() != v0+uint64(len(entries)) {
		t.Fatal("doc_version must advance once per command")
	}
	for range entries {
		if err := router.WithServerBatch(context.Background(), func(o ws.ServerOps) error { return o.Undo() }); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := sess.Snapshot(); got != before {
		t.Fatal("undoing every server-applied create must restore the board byte-exactly")
	}
}

func ids(es []session.ReplayEntry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.TargetUUID)
	}
	return out
}
