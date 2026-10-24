package ops

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

const board = "../../../testdata/boards/small.kicad_pcb"

func loadSession(t *testing.T) *session.Session {
	t.Helper()
	src, err := os.ReadFile(board)
	if err != nil {
		t.Skip("corpus board not on disk")
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatal(err)
	}
	return session.New("ops", "ops", doc)
}

// ids returns one id per requested head, found via the session's own index.
func idOf(t *testing.T, s *session.Session, head string, locked bool) string {
	t.Helper()
	for id := range s.Index {
		if h, l, ok := s.NodeInfo(id); ok && h == head && l == locked {
			return id
		}
	}
	t.Skipf("no %s (locked=%v) on board", head, locked)
	return ""
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func refusal(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *ops.Error, got %v", err)
	}
	return e
}

func TestVocabularyIsClosed(t *testing.T) {
	r := Default()
	got := strings.Join(r.Names(), ",")
	want := "create_footprint,create_graphic,create_text,create_trace,create_via,create_zone,delete_object,edit_object,flip_component,move_component,rotate_component"
	if got != want {
		t.Fatalf("vocabulary changed:\n got %s\nwant %s", got, want)
	}
	for _, banned := range []string{"set_locked", "duplicate_object", "undo", "redo"} {
		if _, ok := r.Spec(banned); ok {
			t.Errorf("%s must not be agent-callable", banned)
		}
	}
	_, err := r.Validate(loadSession(t), Op{Name: "set_locked", Target: "x", Params: raw(`{"locked":false}`)})
	if refusal(t, err).Kind != KindUnknownOp {
		t.Fatal("set_locked must be unknown_op")
	}
}

// Schema must describe exactly the json fields of the real session params structs: derived, so it cannot drift.
func TestSchemaMatchesParamStructs(t *testing.T) {
	r := Default()
	for _, name := range r.Names() {
		s, _ := r.Spec(name)
		sch, _ := r.Schema(name)
		if sch["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties must be false", name)
		}
		if s.Params == nil {
			continue
		}
		props := sch["properties"].(map[string]any)["params"].(map[string]any)["properties"].(map[string]any)
		rt := reflect.TypeOf(s.Params)
		if len(props) != rt.NumField() {
			t.Errorf("%s: schema has %d props, struct has %d fields", name, len(props), rt.NumField())
		}
		for i := 0; i < rt.NumField(); i++ {
			if _, ok := props[jsonName(rt.Field(i))]; !ok {
				t.Errorf("%s: field %s missing from schema", name, rt.Field(i).Name)
			}
		}
		if _, err := json.Marshal(sch); err != nil {
			t.Errorf("%s: schema not serializable: %v", name, err)
		}
	}
}

func TestStrictDecoding(t *testing.T) {
	r := Default()
	s := loadSession(t)
	fp := idOf(t, s, "footprint", false)
	cases := []struct {
		name string
		op   Op
	}{
		{"unknown field", Op{Name: "move_component", Target: fp, Params: raw(`{"x":1,"y":2,"z":3}`)}},
		{"missing field", Op{Name: "move_component", Target: fp, Params: raw(`{"x":1}`)}},
		{"wrong type", Op{Name: "move_component", Target: fp, Params: raw(`{"x":"1","y":2}`)}},
		{"not an object", Op{Name: "move_component", Target: fp, Params: raw(`[1,2]`)}},
		{"no params", Op{Name: "move_component", Target: fp}},
		{"trailing data", Op{Name: "move_component", Target: fp, Params: raw(`{"x":1,"y":2} {}`)}},
		{"params on paramless op", Op{Name: "flip_component", Target: fp, Params: raw(`{"x":1}`)}},
		{"target on create", Op{Name: "create_via", Target: "abc", Params: raw(`{"x":1,"y":1,"size":0.8,"drill":0.4,"layer1":"F.Cu","layer2":"B.Cu","net":0}`)}},
		{"empty edit", Op{Name: "edit_object", Target: fp, Params: raw(`{}`)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := r.Validate(s, c.op)
			if err == nil {
				t.Fatal("expected refusal")
			}
			_ = refusal(t, err)
		})
	}
}

func TestTargetRules(t *testing.T) {
	r := Default()
	s := loadSession(t)
	mv := raw(`{"x":1,"y":2}`)

	if e := func() *Error {
		_, err := r.Validate(s, Op{Name: "move_component", Target: "nope", Params: mv})
		return refusal(t, err)
	}(); e.Kind != KindUnknownTarget {
		t.Fatalf("unknown id: %v", e)
	}
	// A reference designator is a label, not an identity: it must not resolve.
	if _, err := r.Validate(s, Op{Name: "move_component", Target: "R1", Params: mv}); refusal(t, err).Kind != KindUnknownTarget {
		t.Fatal("a ref must not address an object")
	}
	if seg := idOf(t, s, "segment", false); true {
		if _, err := r.Validate(s, Op{Name: "move_component", Target: seg, Params: mv}); refusal(t, err).Kind != KindWrongTarget {
			t.Fatal("move on a segment must be wrong_target_type")
		}
	}
	for id := range s.Index {
		if h, _, _ := s.NodeInfo(id); h == "gr_line" {
			if _, err := r.Validate(s, Op{Name: "delete_object", Target: id}); refusal(t, err).Kind != KindTargetNotAllow {
				t.Fatal("gr_line (possible outline) must not be deletable by the agent")
			}
			break
		}
	}
}

func TestLockedFootprintRefused(t *testing.T) {
	r := Default()
	s := loadSession(t)
	fp := idOf(t, s, "footprint", false)
	if err := s.SetLocked(fp, true); err != nil {
		t.Fatal(err)
	}
	for _, op := range []Op{
		{Name: "move_component", Target: fp, Params: raw(`{"x":1,"y":2}`)},
		{Name: "flip_component", Target: fp},
		{Name: "delete_object", Target: fp},
	} {
		if _, err := r.Validate(s, op); refusal(t, err).Kind != KindLocked {
			t.Errorf("%s on a locked footprint must be refused as locked", op.Name)
		}
	}
}

func TestBoardOutlineIsOffLimits(t *testing.T) {
	_, err := Default().Validate(loadSession(t), Op{Name: "create_graphic", Params: raw(`{"start_x":0,"start_y":0,"end_x":1,"end_y":1,"width":0.1,"layer":"Edge.Cuts"}`)})
	if refusal(t, err).Kind != KindNotPermitted {
		t.Fatal("Edge.Cuts creation must be refused")
	}
}

// Every vocabulary entry must apply through the real session replay path and keep the document consistent.
func TestEveryOpAppliesThroughSession(t *testing.T) {
	r := Default()
	s := loadSession(t)
	fp := idOf(t, s, "footprint", false)
	seg := idOf(t, s, "segment", false)

	steps := []Op{
		{Name: "move_component", Target: fp, Params: raw(`{"x":10,"y":10}`)},
		{Name: "rotate_component", Target: fp, Params: raw(`{"angle":90}`)},
		{Name: "flip_component", Target: fp},
		{Name: "create_trace", Params: raw(`{"start_x":1,"start_y":1,"end_x":5,"end_y":1,"width":0.25,"layer":"F.Cu","net":0}`)},
		{Name: "create_via", Params: raw(`{"x":3,"y":3,"size":0.8,"drill":0.4,"layer1":"F.Cu","layer2":"B.Cu","net":0}`)},
		{Name: "create_graphic", Params: raw(`{"start_x":0,"start_y":0,"end_x":2,"end_y":2,"width":0.12,"layer":"F.SilkS"}`)},
		{Name: "create_text", Params: raw(`{"text":"hi","x":1,"y":1,"angle":0,"layer":"F.SilkS","height":1,"thickness":0.15}`)},
		{Name: "edit_object", Target: seg, Params: raw(`{"width":0.3}`)},
		{Name: "delete_object", Target: seg},
	}
	var entries []session.ReplayEntry
	for _, op := range steps {
		e, err := r.Validate(s, op)
		if err != nil {
			t.Fatalf("%s: %v", op.Name, err)
		}
		entries = append(entries, e)
	}
	before := s.DocVersion
	if err := session.Replay(s, entries); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if got := s.DocVersion - before; got != uint64(len(steps)) {
		t.Fatalf("doc_version advanced by %d, want %d", got, len(steps))
	}
	// Created objects exist under the server-assigned ids; the result still parses.
	for _, e := range entries[3:7] {
		if _, _, ok := s.NodeInfo(e.TargetUUID); !ok {
			t.Errorf("%s: created id %s not addressable", e.Action, e.TargetUUID)
		}
	}
	out, _ := s.Snapshot()
	if _, err := kicad.ParseAsPCB(context.Background(), out); err != nil {
		t.Fatalf("result does not re-parse: %v", err)
	}
}

func TestCreateGetsFreshIdentity(t *testing.T) {
	r := Default()
	s := loadSession(t)
	op := Op{Name: "create_via", Params: raw(`{"x":1,"y":1,"size":0.8,"drill":0.4,"layer1":"F.Cu","layer2":"B.Cu","net":0}`)}
	a, _ := r.Validate(s, op)
	b, _ := r.Validate(s, op)
	if a.TargetUUID == "" || a.TargetUUID == b.TargetUUID {
		t.Fatalf("create ids must be fresh and distinct: %q %q", a.TargetUUID, b.TargetUUID)
	}
}

// Model-supplied bytes must not reach the command log verbatim: params are re-marshalled from the typed value.
func TestParamsAreCanonicalized(t *testing.T) {
	r := Default()
	s := loadSession(t)
	fp := idOf(t, s, "footprint", false)
	e, err := r.Validate(s, Op{Name: "move_component", Target: fp, Params: raw(`{ "y" : 2.0 ,"x":1 }`)})
	if err != nil {
		t.Fatal(err)
	}
	if string(e.Params) != `{"x":1,"y":2}` {
		t.Fatalf("params not canonical: %s", e.Params)
	}
}
