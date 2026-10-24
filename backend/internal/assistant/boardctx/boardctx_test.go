package boardctx

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

func load(t *testing.T, name string) (*session.Session, string) {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/boards/" + name + ".kicad_pcb")
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(b))
	if err != nil {
		t.Fatal(err)
	}
	return session.New("c", "c", doc), string(b)
}

func TestSnapshotIdsAreRealAndTakeIsDeterministic(t *testing.T) {
	s, _ := load(t, "medium")
	a, b := Take(s), Take(s)
	ja, _ := json.Marshal(a.Components)
	jb, _ := json.Marshal(b.Components)
	if string(ja) != string(jb) {
		t.Fatal("two snapshots of an unchanged board differ")
	}
	if len(a.Components) == 0 || len(a.Segments) == 0 {
		t.Fatal("expected components and segments on medium")
	}
	check := func(id, kind, want string) {
		if h, _, ok := s.NodeInfo(id); !ok || h != want {
			t.Fatalf("%s id %q does not resolve to a %s (got %q ok=%v)", kind, id, want, h, ok)
		}
	}
	for _, c := range a.Components {
		check(c.ID, "component", "footprint")
	}
	for _, x := range a.Segments[:min(200, len(a.Segments))] {
		check(x.ID, "segment", "segment")
	}
	for _, x := range a.Vias[:min(200, len(a.Vias))] {
		check(x.ID, "via", "via")
	}
}

func TestSnapshotDoesNotHoldSessionLock(t *testing.T) {
	s, _ := load(t, "small")
	snap := Take(s)
	// A mutation right after Take must not block or alter the snapshot.
	for _, c := range snap.Components {
		if !c.Locked {
			if err := s.Apply(c.ID, session.MoveCommand{X: c.X + 1, Y: c.Y}); err != nil {
				t.Fatal(err)
			}
			got, _ := snap.Component(c.ID)
			if got.X != c.X {
				t.Fatal("snapshot changed after a later mutation")
			}
			return
		}
	}
}

func TestPaginationCoversEverythingOnce(t *testing.T) {
	s, _ := load(t, "medium")
	c := &Context{Snap: Take(s)}
	_, p := c.ListNets("", 0, 1)
	seen := map[string]bool{}
	for off := 0; off < p.Total; off += 7 {
		rows, pg := c.ListNets("", off, 7)
		if pg.Total != p.Total {
			t.Fatal("total changed between pages")
		}
		for _, r := range rows {
			if seen[r.Name] {
				t.Fatalf("net %q on two pages", r.Name)
			}
			seen[r.Name] = true
		}
	}
	if len(seen) != p.Total {
		t.Fatalf("paged %d nets, total says %d", len(seen), p.Total)
	}
	rows, pg := c.ListNets("", 0, 100000)
	if pg.Returned > MaxLimit || len(rows) > MaxLimit {
		t.Fatalf("limit not clamped: %d", len(rows))
	}
}

func TestFilterAndDetail(t *testing.T) {
	s, _ := load(t, "medium")
	c := &Context{Snap: Take(s)}
	nets := c.Snap.NetNames()
	if len(nets) == 0 {
		t.Skip("no nets")
	}
	d, ok := c.NetDetail(nets[0])
	if !ok || (len(d.Pads) == 0 && len(d.SegmentIDs) == 0 && len(d.ViaIDs) == 0 && len(d.ZoneIDs) == 0) {
		t.Fatalf("net %q has no contents: %+v", nets[0], d)
	}
	if _, ok := c.NetDetail("no-such-net"); ok {
		t.Fatal("unknown net must not be found")
	}
	rows, _ := c.ListNets(strings.ToUpper(nets[0]), 0, 10)
	if len(rows) == 0 {
		t.Fatal("filter must be case-insensitive")
	}
}

func TestRegionQuery(t *testing.T) {
	s, _ := load(t, "medium")
	c := &Context{Snap: Take(s)}
	comp := c.Snap.Components[0]
	r := c.ObjectsInRegion(comp.BBox, 0, 50)
	found := false
	for _, x := range r.Components {
		found = found || x.ID == comp.ID
	}
	if !found {
		t.Fatal("a component must intersect its own bbox")
	}
	if e := c.ObjectsInRegion([4]float64{1e9, 1e9, 1e9 + 1, 1e9 + 1}, 0, 50); e.Page.Total != 0 {
		t.Fatal("far-away region must be empty")
	}
}

func TestCallStrictAndCapped(t *testing.T) {
	s, _ := load(t, "medium")
	c := &Context{Snap: Take(s)}
	if _, err := c.Call("nope", nil); err == nil {
		t.Fatal("unknown tool must error")
	}
	if _, err := c.Call("list_nets", json.RawMessage(`{"bogus":1}`)); err == nil {
		t.Fatal("unknown arg must error")
	}
	if _, err := c.Call("component_detail", json.RawMessage(`{"id":"R1"}`)); err == nil {
		t.Fatal("a ref must not resolve as an id")
	}
	for _, name := range []string{"board_summary", "list_nets", "list_components", "stackup_and_rules"} {
		out, err := c.Call(name, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(out) > MaxResponseBytes {
			t.Fatalf("%s response %d bytes exceeds cap", name, len(out))
		}
	}
	out, _ := c.Call("list_components", json.RawMessage(`{"limit":200}`))
	var got struct {
		Page Page `json:"page"`
	}
	_ = json.Unmarshal(out, &got)
	if got.Page.Returned == 0 || len(out) > MaxResponseBytes {
		t.Fatalf("capped list wrong: %+v len=%d", got.Page, len(out))
	}
}

func TestDRCQueriesRefuseWithoutReport(t *testing.T) {
	s, _ := load(t, "small")
	c := &Context{Snap: Take(s)}
	if _, err := c.Call("drc_violations", nil); err == nil {
		t.Fatal("drc_violations without a report must error, not guess")
	}
	if sm := c.BoardSummary(); sm.DRC != nil || len(sm.Notes) == 0 {
		t.Fatal("summary must say no DRC is attached")
	}
}

func TestToolSchemasAreValidJSON(t *testing.T) {
	for _, tool := range Tools() {
		if _, err := json.Marshal(tool.Schema); err != nil {
			t.Errorf("%s: %v", tool.Name, err)
		}
		if tool.Schema["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties must be false", tool.Name)
		}
	}
}

// With a REAL DRC report on a real board: violation ids resolve, the neighborhood is non-trivial, and the
// categories come from kicad-cli, not from this package.
func TestRealDRCContext(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	if exec.Command("docker", "image", "inspect", "kicad/kicad:9.0").Run() != nil {
		t.Skip("no kicad image")
	}
	s, text := load(t, "medium")
	b := batch.KiCadBuild{Name: "k9", DockerImage: "kicad/kicad:9.0", Supports: map[batch.Operation]bool{batch.OpDRC: true}, MaxOpenableFormatVersion: 20241229}
	rep, err := drc.SandboxRunner{Sandbox: batch.NewSandbox([]batch.KiCadBuild{b}, t.TempDir(), 1, 120*time.Second, 2_000_000)}.Run(context.Background(), text, 20221018)
	if err != nil {
		t.Fatal(err)
	}
	c := &Context{Snap: Take(s), DRC: &rep}
	sm := c.BoardSummary()
	if sm.DRC == nil || sm.DRC.Errors != rep.ErrorCount() {
		t.Fatalf("summary DRC mismatch: %+v", sm.DRC)
	}
	rows, pg, err := c.DRCViolations(drc.CatClearance, "error", 0, 5)
	if err != nil || len(rows) == 0 || pg.Total == 0 {
		t.Fatalf("no clearance errors on medium? %v %+v", err, pg)
	}
	d, err := c.ViolationDetail(rows[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if d.Hint == "" || len(d.Items) == 0 || d.Nearby.Page.Total == 0 {
		t.Fatalf("detail incomplete: %+v", d.Nearby.Page)
	}
	if _, err := c.ViolationDetail("v999999"); err == nil {
		t.Fatal("unknown violation id must error")
	}
}
