// Package ops is the assistant's closed, typed operation vocabulary (Phase 6 Track A1). Every op the agent
// may propose is one registry entry mapping to an ordinary session command; the registry is the only way an
// agent op becomes a session.ReplayEntry. There is no raw field write, no board-outline edit and no locked
// item (CLAUDE.md AI non-negotiable 4), and objects are addressed by UUID or derived-path identity, never by
// `ref` (non-negotiable 3).
//
// Schemas are derived by reflection from the session *Params structs, so the schema the model sees and the
// decoder that validates it cannot drift apart.
package ops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

// Op is one agent-proposed operation. Target is the object to act on (UUID or derived-path identity); it
// must be empty for create ops, whose identity the server assigns.
type Op struct {
	Name   string          `json:"name"`
	Target string          `json:"target,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

// ErrorKind is the closed set of reasons an op is refused. The text goes back to the model as structured
// feedback, never as a panic or a raw Go error.
type ErrorKind string

// Refusal reasons.
const (
	KindUnknownOp      ErrorKind = "unknown_op"
	KindNotPermitted   ErrorKind = "not_permitted"
	KindInvalidParams  ErrorKind = "invalid_params"
	KindUnknownTarget  ErrorKind = "unknown_target"
	KindWrongTarget    ErrorKind = "wrong_target_type"
	KindLocked         ErrorKind = "locked"
	KindTargetNotAllow ErrorKind = "target_not_allowed"
)

// Error is a validation refusal.
type Error struct {
	Kind   ErrorKind
	Op     string
	Detail string
}

func (e *Error) Error() string { return fmt.Sprintf("op %q refused (%s): %s", e.Op, e.Kind, e.Detail) }

// Board is the read-only view of the session an op is validated against.
type Board interface {
	// NodeInfo returns the node's head, whether it is a locked footprint, and whether it exists.
	NodeInfo(id string) (head string, locked, ok bool)
}

type targetRule int

const (
	targetNone      targetRule = iota // create: server assigns identity
	targetFootprint                   // must be an unlocked footprint
	targetAny                         // any addressable node whose head is in allowHeads
)

// Spec is one registry entry.
type Spec struct {
	Name        string
	Action      string
	Description string
	// Params is a zero value of the session params struct, nil if the op takes none.
	Params     any
	target     targetRule
	allowHeads []string
	// check runs extra semantic rules on the decoded params; nil if none.
	check func(params any) string
}

// Registry maps op names to specs.
type Registry struct {
	specs map[string]*Spec
	newID func() string
}

// Default returns the agent's vocabulary. Deliberately absent: SET_LOCKED (locking is a human decision),
// DUPLICATE_OBJECT, UNDO/REDO (the human owns the undo stack), and anything touching the board outline.
func Default() *Registry {
	r := &Registry{specs: map[string]*Spec{}, newID: session.NewUUID}
	for _, s := range []*Spec{
		{Name: "move_component", Action: session.ActionMoveComponent, Description: "Move a footprint to an absolute position (mm).", Params: moveParams{}, target: targetFootprint},
		{Name: "rotate_component", Action: session.ActionRotateComponent, Description: "Set a footprint's rotation (degrees).", Params: rotateParams{}, target: targetFootprint},
		{Name: "flip_component", Action: session.ActionFlipComponent, Description: "Flip a footprint to the other board side.", target: targetFootprint},
		{Name: "create_trace", Action: session.ActionCreateTrace, Description: "Create a copper trace segment.", Params: session.CreateSegmentParams{}, target: targetNone},
		{Name: "create_via", Action: session.ActionCreateVia, Description: "Create a via.", Params: session.CreateViaParams{}, target: targetNone},
		{Name: "create_footprint", Action: session.ActionCreateFootprint, Description: "Place a library footprint.", Params: session.CreateFootprintParams{}, target: targetNone},
		{Name: "create_zone", Action: session.ActionCreateZone, Description: "Create a copper zone.", Params: session.CreateZoneParams{}, target: targetNone},
		{Name: "create_graphic", Action: session.ActionCreateGraphic, Description: "Create a graphic line (not on Edge.Cuts).", Params: session.CreateGraphicParams{}, target: targetNone, check: noOutline},
		{Name: "create_text", Action: session.ActionCreateText, Description: "Create board-level text.", Params: session.CreateTextParams{}, target: targetNone},
		{Name: "delete_object", Action: session.ActionDeleteObject, Description: "Delete a trace, via, zone, text or unlocked footprint.", target: targetAny, allowHeads: []string{"segment", "via", "zone", "gr_text", "footprint"}},
		{Name: "edit_object", Action: session.ActionEditObject, Description: "Edit fields of a trace, via, zone or text.", Params: session.EditObjectParams{}, target: targetAny, allowHeads: []string{"segment", "via", "zone", "gr_text"}, check: nonEmptyEdit},
	} {
		r.specs[s.Name] = s
	}
	return r
}

type moveParams struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type rotateParams struct {
	Angle float64 `json:"angle"`
}

func noOutline(p any) string {
	if g, ok := p.(*session.CreateGraphicParams); ok && g.Layer == "Edge.Cuts" {
		return "the board outline (Edge.Cuts) may not be edited by the assistant"
	}
	return ""
}

func nonEmptyEdit(p any) string {
	if e, ok := p.(*session.EditObjectParams); ok && *e == (session.EditObjectParams{}) {
		return "edit_object needs at least one field"
	}
	return ""
}

// Names returns the op names in sorted order.
func (r *Registry) Names() []string {
	out := make([]string, 0, len(r.specs))
	for n := range r.specs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Spec returns the entry for name.
func (r *Registry) Spec(name string) (*Spec, bool) { s, ok := r.specs[name]; return s, ok }

// Schema returns the JSON Schema of an op's argument object: {target?, params?}. Derived from the params
// struct; additionalProperties is always false.
func (r *Registry) Schema(name string) (map[string]any, bool) {
	s, ok := r.specs[name]
	if !ok {
		return nil, false
	}
	props := map[string]any{}
	var required []string
	if s.target != targetNone {
		props["target"] = map[string]any{"type": "string", "description": "UUID or derived-path identity of the object; never a reference designator."}
		required = append(required, "target")
	}
	if s.Params != nil {
		props["params"] = structSchema(reflect.TypeOf(s.Params))
		required = append(required, "params")
	}
	out := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		out["required"] = required
	}
	return out, true
}

// Validate checks op against the vocabulary and board, and returns the session replay entry that applies it.
// Create ops get a fresh server-assigned identity. A returned error is always *Error.
func (r *Registry) Validate(b Board, op Op) (session.ReplayEntry, error) {
	s, ok := r.specs[op.Name]
	if !ok {
		return session.ReplayEntry{}, &Error{KindUnknownOp, op.Name, "not in the assistant's operation vocabulary"}
	}
	fail := func(k ErrorKind, f string, a ...any) (session.ReplayEntry, error) {
		return session.ReplayEntry{}, &Error{k, op.Name, fmt.Sprintf(f, a...)}
	}

	var params json.RawMessage
	if s.Params != nil {
		decoded, raw, msg := decodeStrict(s.Params, op.Params)
		if msg != "" {
			return fail(KindInvalidParams, "%s", msg)
		}
		if s.check != nil {
			if msg := s.check(decoded); msg != "" {
				return fail(KindNotPermitted, "%s", msg)
			}
		}
		params = raw
	} else if len(bytes.TrimSpace(op.Params)) > 0 && string(bytes.TrimSpace(op.Params)) != "null" && string(bytes.TrimSpace(op.Params)) != "{}" {
		return fail(KindInvalidParams, "this op takes no params")
	}

	target := op.Target
	switch s.target {
	case targetNone:
		if target != "" {
			return fail(KindInvalidParams, "create ops must not name a target; the server assigns identity")
		}
		target = r.newID()
	case targetFootprint, targetAny:
		if target == "" {
			return fail(KindInvalidParams, "target is required")
		}
		head, locked, found := b.NodeInfo(target)
		if !found {
			return fail(KindUnknownTarget, "no addressable object %q", target)
		}
		if s.target == targetFootprint && head != "footprint" {
			return fail(KindWrongTarget, "target is a %s, not a footprint", head)
		}
		if s.target == targetAny && !contains(s.allowHeads, head) {
			return fail(KindTargetNotAllow, "a %s may not be targeted by %s", head, op.Name)
		}
		if locked {
			return fail(KindLocked, "target footprint is locked")
		}
	}
	return session.ReplayEntry{Action: s.Action, TargetUUID: target, Params: params}, nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// decodeStrict decodes raw into a fresh value of proto's type, rejecting unknown fields, trailing data,
// missing required fields and non-finite numbers. It returns the decoded pointer and the canonical params
// JSON (re-marshalled from the typed value, so no model-supplied bytes reach the command log verbatim).
func decodeStrict(proto any, raw json.RawMessage) (decoded any, canonical json.RawMessage, msg string) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, "params is required"
	}
	t := reflect.TypeOf(proto)
	var present map[string]json.RawMessage
	if err := json.Unmarshal(raw, &present); err != nil || present == nil {
		return nil, nil, "params must be a JSON object"
	}
	for _, name := range requiredFields(t) {
		if _, ok := present[name]; !ok {
			return nil, nil, fmt.Sprintf("missing required field %q", name)
		}
	}
	ptr := reflect.New(t)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(ptr.Interface()); err != nil {
		return nil, nil, err.Error()
	}
	if dec.More() {
		return nil, nil, "trailing data after params object"
	}
	if f := firstNonFinite(ptr.Elem()); f != "" {
		return nil, nil, fmt.Sprintf("field %q is not a finite number", f)
	}
	out, err := json.Marshal(ptr.Interface())
	if err != nil {
		return nil, nil, err.Error()
	}
	return ptr.Interface(), out, ""
}

func firstNonFinite(v reflect.Value) string {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := v.Field(i)
		for f.Kind() == reflect.Pointer && !f.IsNil() {
			f = f.Elem()
		}
		if f.Kind() == reflect.Float64 && (math.IsNaN(f.Float()) || math.IsInf(f.Float(), 0)) {
			return jsonName(t.Field(i))
		}
	}
	return ""
}

func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" {
		return f.Name
	}
	return name
}

func requiredFields(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if isOptional(f) {
			continue
		}
		out = append(out, jsonName(f))
	}
	return out
}

func isOptional(f reflect.StructField) bool {
	_, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
	return f.Type.Kind() == reflect.Pointer || strings.Contains(opts, "omitempty")
}

func structSchema(t reflect.Type) map[string]any {
	props := map[string]any{}
	var required []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		props[jsonName(f)] = typeSchema(f.Type)
		if !isOptional(f) {
			required = append(required, jsonName(f))
		}
	}
	out := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func typeSchema(t reflect.Type) map[string]any {
	switch t.Kind() {
	case reflect.Pointer:
		return typeSchema(t.Elem())
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Int, reflect.Int32, reflect.Int64:
		return map[string]any{"type": "integer"}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Slice:
		return map[string]any{"type": "array", "items": typeSchema(t.Elem())}
	case reflect.Struct:
		return structSchema(t)
	}
	panic("ops: unsupported param field type " + t.String())
}
