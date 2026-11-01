package boardctx

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant"
	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicadpro"
)

// Limits on every response.
const (
	DefaultLimit = 50
	MaxLimit     = 200
	// MaxResponseBytes caps one tool response; items are dropped from the tail (Page.Truncated is set) until
	// it fits, so a pathological board cannot flood the model's context.
	MaxResponseBytes = 24 * 1024
)

// Page describes a window onto an ordered result.
type Page struct {
	Total     int  `json:"total"`
	Offset    int  `json:"offset"`
	Returned  int  `json:"returned"`
	Truncated bool `json:"truncated"` // more items exist after this window (by limit or by the byte cap)
}

// Rules is the project-level rule context, supplied by the caller from the .kicad_pro (nil if none).
type Rules struct {
	NetClasses []kicadpro.NetClass
	Patterns   []kicadpro.NetClassPattern
}

// Context is the read-only view an assistant run queries. DRC is the latest real DRC report for the same
// document version (nil if none has been run -- queries that need it say so rather than guessing).
type Context struct {
	Snap  *Snapshot
	DRC   *drc.Report
	Rules *Rules
}

func clamp(offset, limit, total int) (int, int) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return offset, end
}

// ---- board_summary ----

// Summary is the stable block that opens every run.
type Summary struct {
	DocVersion uint64         `json:"doc_version"`
	Components int            `json:"components"`
	Segments   int            `json:"segments"`
	Vias       int            `json:"vias"`
	Zones      int            `json:"zones"`
	Nets       int            `json:"nets"`
	Layers     []string       `json:"layers"`
	BBox       *[4]float64    `json:"bbox,omitempty"` // of all component bodies
	DRC        *DRCSummary    `json:"drc,omitempty"`
	Notes      []string       `json:"notes,omitempty"`
	ByCategory map[string]int `json:"-"`
}

// DRCSummary counts the latest report. Clean means zero errors (warnings are shown, not counted).
type DRCSummary struct {
	Errors     int            `json:"errors"`
	Warnings   int            `json:"warnings"`
	Unrouted   int            `json:"unrouted"`
	Clean      bool           `json:"clean"`
	ByCategory map[string]int `json:"by_category"`
	Build      string         `json:"build"`
}

// BoardSummary returns counts and, if a DRC report is attached, its totals.
func (c *Context) BoardSummary() Summary {
	s := Summary{DocVersion: c.Snap.DocVersion, Components: len(c.Snap.Components), Segments: len(c.Snap.Segments),
		Vias: len(c.Snap.Vias), Zones: len(c.Snap.Zones), Nets: len(c.Snap.NetNames())}
	for _, l := range c.Snap.Layers {
		s.Layers = append(s.Layers, l.Name)
	}
	for i, comp := range c.Snap.Components {
		if i == 0 {
			b := comp.BBox
			s.BBox = &b
			continue
		}
		b := s.BBox
		b[0] = min(b[0], comp.BBox[0])
		b[1] = min(b[1], comp.BBox[1])
		b[2] = max(b[2], comp.BBox[2])
		b[3] = max(b[3], comp.BBox[3])
	}
	if c.DRC != nil {
		d := &DRCSummary{ByCategory: map[string]int{}, Build: c.DRC.BuildUsed}
		for _, v := range c.DRC.Violations {
			switch v.Severity {
			case "error":
				d.Errors++
			case "warning":
				d.Warnings++
			}
			if v.Unrouted {
				d.Unrouted++
			}
			d.ByCategory[v.Category]++
		}
		d.Clean = d.Errors == 0
		s.DRC = d
	} else {
		s.Notes = append(s.Notes, "no DRC report attached: connectivity and violation questions cannot be answered until DRC is run")
	}
	return s
}

// ---- list_nets / net_detail ----

// NetRow is one net in a list.
type NetRow struct {
	Name     string `json:"name"`
	Pads     int    `json:"pads"`
	Segments int    `json:"segments"`
	Vias     int    `json:"vias"`
	Zones    int    `json:"zones"`
}

// ListNets returns nets sorted by name, optionally filtered by case-insensitive substring.
func (c *Context) ListNets(filter string, offset, limit int) ([]NetRow, Page) {
	rows := map[string]*NetRow{}
	get := func(n string) *NetRow {
		if n == "" {
			return nil
		}
		r, ok := rows[n]
		if !ok {
			r = &NetRow{Name: n}
			rows[n] = r
		}
		return r
	}
	for _, comp := range c.Snap.Components {
		for _, p := range comp.Pads {
			if r := get(p.Net); r != nil {
				r.Pads++
			}
		}
	}
	for _, x := range c.Snap.Segments {
		if r := get(x.Net); r != nil {
			r.Segments++
		}
	}
	for _, x := range c.Snap.Vias {
		if r := get(x.Net); r != nil {
			r.Vias++
		}
	}
	for _, x := range c.Snap.Zones {
		if r := get(x.Net); r != nil {
			r.Zones++
		}
	}
	var all []NetRow
	f := strings.ToLower(filter)
	for _, r := range rows {
		if f == "" || strings.Contains(strings.ToLower(r.Name), f) {
			all = append(all, *r)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	lo, hi := clamp(offset, limit, len(all))
	return all[lo:hi], Page{Total: len(all), Offset: lo, Returned: hi - lo, Truncated: hi < len(all)}
}

// NetPad names a pad on a net by component id (identity) with the ref as a label.
type NetPad struct {
	Component string `json:"component"`
	Ref       string `json:"ref"`
	Pad       string `json:"pad"`
}

// NetDetail is everything attached to one net.
type NetDetail struct {
	Name        string   `json:"name"`
	Pads        []NetPad `json:"pads"`
	SegmentIDs  []string `json:"segment_ids"`
	ViaIDs      []string `json:"via_ids"`
	ZoneIDs     []string `json:"zone_ids"`
	TraceLength float64  `json:"trace_length_mm"`
	Truncated   bool     `json:"truncated"`
	Unrouted    []string `json:"unrouted_violation_ids,omitempty"` // DRC unconnected items naming an object on this net
}

const detailCap = 100

// NetDetail returns the net's contents (id lists capped at 100 each; Truncated says so).
func (c *Context) NetDetail(name string) (NetDetail, bool) {
	d := NetDetail{Name: name}
	found := false
	capped := func(n int) bool {
		if n >= detailCap {
			d.Truncated = true
			return true
		}
		return false
	}
	onNet := map[string]bool{}
	for _, comp := range c.Snap.Components {
		for _, p := range comp.Pads {
			if p.Net == name {
				found = true
				if !capped(len(d.Pads)) {
					d.Pads = append(d.Pads, NetPad{Component: comp.ID, Ref: comp.Ref, Pad: p.Number})
				}
			}
		}
		onNet[comp.ID] = false
	}
	for _, x := range c.Snap.Segments {
		if x.Net == name {
			found = true
			onNet[x.ID] = true
			d.TraceLength += hypot(x.X2-x.X1, x.Y2-x.Y1)
			if !capped(len(d.SegmentIDs)) {
				d.SegmentIDs = append(d.SegmentIDs, x.ID)
			}
		}
	}
	for _, x := range c.Snap.Vias {
		if x.Net == name {
			found = true
			onNet[x.ID] = true
			if !capped(len(d.ViaIDs)) {
				d.ViaIDs = append(d.ViaIDs, x.ID)
			}
		}
	}
	for _, x := range c.Snap.Zones {
		if x.Net == name {
			found = true
			onNet[x.ID] = true
			if !capped(len(d.ZoneIDs)) {
				d.ZoneIDs = append(d.ZoneIDs, x.ID)
			}
		}
	}
	if c.DRC != nil {
		for _, v := range c.DRC.Violations {
			if !v.Unrouted {
				continue
			}
			for _, it := range v.Items {
				if onNet[it.UUID] {
					d.Unrouted = append(d.Unrouted, v.ID)
					break
				}
			}
		}
	}
	return d, found
}

// ---- components ----

// ListComponents filters by case-insensitive substring of ref or value, in document order.
func (c *Context) ListComponents(filter string, offset, limit int) ([]Component, Page) {
	f := strings.ToLower(filter)
	var all []Component
	for _, comp := range c.Snap.Components {
		if f == "" || strings.Contains(strings.ToLower(comp.Ref), f) || strings.Contains(strings.ToLower(comp.Value), f) {
			slim := comp
			slim.Pads = nil // pads only in component_detail
			all = append(all, slim)
		}
	}
	lo, hi := clamp(offset, limit, len(all))
	return all[lo:hi], Page{Total: len(all), Offset: lo, Returned: hi - lo, Truncated: hi < len(all)}
}

// ComponentDetail returns one component including its pads.
func (c *Context) ComponentDetail(id string) (Component, bool) { return c.Snap.Component(id) }

// ---- region ----

// Region is the result of objects_in_region.
type Region struct {
	Components []Component `json:"components"`
	Segments   []Segment   `json:"segments"`
	Vias       []Via       `json:"vias"`
	Page       Page        `json:"page"`
}

// ObjectsInRegion returns objects whose bounds intersect bbox ([minX, minY, maxX, maxY]), at most limit in
// total across kinds (components first, then segments, then vias, each in document order).
func (c *Context) ObjectsInRegion(bbox [4]float64, offset, limit int) Region {
	type item struct {
		kind int
		i    int
	}
	var hits []item
	for i, x := range c.Snap.Components {
		if overlaps(x.BBox, bbox) {
			hits = append(hits, item{0, i})
		}
	}
	for i, x := range c.Snap.Segments {
		if overlaps(segBounds(x), bbox) {
			hits = append(hits, item{1, i})
		}
	}
	for i, x := range c.Snap.Vias {
		if overlaps(viaBounds(x), bbox) {
			hits = append(hits, item{2, i})
		}
	}
	lo, hi := clamp(offset, limit, len(hits))
	r := Region{Page: Page{Total: len(hits), Offset: lo, Returned: hi - lo, Truncated: hi < len(hits)}}
	for _, h := range hits[lo:hi] {
		switch h.kind {
		case 0:
			slim := c.Snap.Components[h.i]
			slim.Pads = nil
			r.Components = append(r.Components, slim)
		case 1:
			r.Segments = append(r.Segments, c.Snap.Segments[h.i])
		case 2:
			r.Vias = append(r.Vias, c.Snap.Vias[h.i])
		}
	}
	return r
}

// ---- DRC ----

// ErrNoDRC says a DRC query was made with no report attached.
var ErrNoDRC = fmt.Errorf("no DRC report is attached to this context; run DRC first (connectivity and violations are never inferred from geometry)")

// ViolationRow is a violation without its neighborhood.
type ViolationRow struct {
	drc.Violation
	Hint string `json:"hint"`
}

// DRCViolations lists violations filtered by category and severity ("" = any), report order.
func (c *Context) DRCViolations(category, severity string, offset, limit int) ([]ViolationRow, Page, error) {
	if c.DRC == nil {
		return nil, Page{}, ErrNoDRC
	}
	var all []ViolationRow
	for _, v := range c.DRC.Violations {
		if (category == "" || v.Category == category) && (severity == "" || v.Severity == severity) {
			all = append(all, ViolationRow{Violation: v, Hint: drc.FixHint(v.Category)})
		}
	}
	lo, hi := clamp(offset, limit, len(all))
	return all[lo:hi], Page{Total: len(all), Offset: lo, Returned: hi - lo, Truncated: hi < len(all)}, nil
}

// ViolationDetail is one violation plus the objects near it.
type ViolationDetail struct {
	ViolationRow
	Gap    *Gap   `json:"gap,omitempty"`
	Nearby Region `json:"nearby"`
}

// Gap is the clearance shortfall parsed from kicad-cli's own description, so the model does not have to
// infer how far to move. Direction is set only when both items are pads (their positions are pad centres);
// a zone's or track's reported position is not its nearest point, so no direction is offered for those.
type Gap struct {
	RequiredMM  float64     `json:"required_mm"`
	ActualMM    float64     `json:"actual_mm"`
	ShortfallMM float64     `json:"shortfall_mm"`
	AwayFrom    *[2]float64 `json:"unit_vector_from_second_item_to_first,omitempty"`
}

var gapRe = regexp.MustCompile(`clearance ([0-9.]+) mm; actual ([0-9.]+) mm`)

// GapOf returns the shortfall for a clearance violation, or nil when the description has no figures.
func GapOf(v drc.Violation) *Gap {
	m := gapRe.FindStringSubmatch(v.Description)
	if m == nil {
		return nil
	}
	req, err1 := strconv.ParseFloat(m[1], 64)
	act, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || act >= req {
		return nil
	}
	g := &Gap{RequiredMM: req, ActualMM: act, ShortfallMM: math.Round((req-act)*1e4) / 1e4}
	if len(v.Items) == 2 && strings.HasPrefix(v.Items[0].Description, "Pad ") && strings.HasPrefix(v.Items[1].Description, "Pad ") {
		dx, dy := v.Items[0].X-v.Items[1].X, v.Items[0].Y-v.Items[1].Y
		if n := math.Hypot(dx, dy); n > 0 {
			g.AwayFrom = &[2]float64{math.Round(dx/n*1e3) / 1e3, math.Round(dy/n*1e3) / 1e3}
		}
	}
	return g
}

// SizeRule is a minimum-size shortfall parsed from kicad-cli's description of an annular_width or via_diameter
// violation.
type SizeRule struct {
	Kind        string // "annular" or "diameter"
	MinMM       float64
	ActualMM    float64
	ShortfallMM float64
}

var sizeRe = regexp.MustCompile(`min (annular width|diameter) ([0-9.]+) mm; actual ([0-9.]+) mm`)

// SizeRuleOf returns the size shortfall for an annular_width or via_diameter violation, or nil when the
// description has no figures or no shortfall.
func SizeRuleOf(v drc.Violation) *SizeRule {
	m := sizeRe.FindStringSubmatch(v.Description)
	if m == nil {
		return nil
	}
	lo, err1 := strconv.ParseFloat(m[2], 64)
	act, err2 := strconv.ParseFloat(m[3], 64)
	if err1 != nil || err2 != nil || act >= lo {
		return nil
	}
	kind := "diameter"
	if m[1] == "annular width" {
		kind = "annular"
	}
	return &SizeRule{Kind: kind, MinMM: lo, ActualMM: act, ShortfallMM: math.Round((lo-act)*1e4) / 1e4}
}

// NeighborhoodMM is the half-width of the box around each violation item used for "nearby".
const NeighborhoodMM = 3.0

// ViolationDetail returns the violation with objects within NeighborhoodMM of any of its items.
func (c *Context) ViolationDetail(id string) (ViolationDetail, error) {
	if c.DRC == nil {
		return ViolationDetail{}, ErrNoDRC
	}
	for _, v := range c.DRC.Violations {
		if v.ID != id {
			continue
		}
		out := ViolationDetail{ViolationRow: ViolationRow{Violation: v, Hint: drc.FixHint(v.Category)}, Gap: GapOf(v)}
		seen := map[string]bool{}
		for _, it := range v.Items {
			box := [4]float64{it.X - NeighborhoodMM, it.Y - NeighborhoodMM, it.X + NeighborhoodMM, it.Y + NeighborhoodMM}
			r := c.ObjectsInRegion(box, 0, MaxLimit)
			for _, x := range r.Components {
				if !seen[x.ID] {
					seen[x.ID] = true
					out.Nearby.Components = append(out.Nearby.Components, x)
				}
			}
			for _, x := range r.Segments {
				if !seen[x.ID] {
					seen[x.ID] = true
					out.Nearby.Segments = append(out.Nearby.Segments, x)
				}
			}
			for _, x := range r.Vias {
				if !seen[x.ID] {
					seen[x.ID] = true
					out.Nearby.Vias = append(out.Nearby.Vias, x)
				}
			}
		}
		out.Nearby.Page = Page{Total: len(seen), Returned: len(seen)}
		return out, nil
	}
	return ViolationDetail{}, fmt.Errorf("no violation %q in the attached report", id)
}

// ---- rules ----

// StackupAndRules returns layers and (if a project file was supplied) net classes and patterns.
type StackupAndRules struct {
	Layers     []string                   `json:"layers"`
	NetClasses []kicadpro.NetClass        `json:"net_classes,omitempty"`
	Patterns   []kicadpro.NetClassPattern `json:"net_class_patterns,omitempty"`
	Notes      []string                   `json:"notes,omitempty"`
}

// StackupAndRules implements stackup_and_rules.
func (c *Context) StackupAndRules() StackupAndRules {
	out := StackupAndRules{}
	for _, l := range c.Snap.Layers {
		out.Layers = append(out.Layers, l.Name)
	}
	if c.Rules == nil {
		out.Notes = append(out.Notes, "no project rules available")
	} else {
		out.NetClasses, out.Patterns = c.Rules.NetClasses, c.Rules.Patterns
	}
	return out
}

// ---- tool surface ----

type queryArgs struct {
	Filter   string     `json:"filter"`
	Name     string     `json:"name"`
	ID       string     `json:"id"`
	Category string     `json:"category"`
	Severity string     `json:"severity"`
	BBox     [4]float64 `json:"bbox"`
	Offset   int        `json:"offset"`
	Limit    int        `json:"limit"`
}

func props(kv ...string) map[string]any {
	m := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		typ := kv[i+1]
		if typ == "bbox" {
			m[kv[i]] = map[string]any{"type": "array", "items": map[string]any{"type": "number"}, "minItems": 4, "maxItems": 4,
				"description": "[minX, minY, maxX, maxY] in mm"}
		} else {
			m[kv[i]] = map[string]any{"type": typ}
		}
	}
	return m
}

func schema(required []string, kv ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props(kv...), "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// Tools returns the read-only query tools. They write nothing; the analysis-only assistant (Track B) gets
// exactly these.
func Tools() []assistant.ToolSpec {
	page := []string{"offset", "integer", "limit", "integer"}
	cat := func(kv ...string) []string { return append(kv, page...) }
	return []assistant.ToolSpec{
		{Name: "board_summary", Description: "Counts, layers and DRC totals for the board. Call first.", Schema: schema(nil)},
		{Name: "list_nets", Description: "List nets (name, pad/trace/via/zone counts), optionally filtered by substring.", Schema: schema(nil, cat("filter", "string")...)},
		{Name: "net_detail", Description: "Everything attached to one net, by id.", Schema: schema([]string{"name"}, "name", "string")},
		{Name: "list_components", Description: "List components (id, ref label, value, position), optionally filtered by ref/value substring. Use the id, never the ref, to refer to a component.", Schema: schema(nil, cat("filter", "string")...)},
		{Name: "component_detail", Description: "One component with its pads and nets.", Schema: schema([]string{"id"}, "id", "string")},
		{Name: "objects_in_region", Description: "Components, traces and vias intersecting a bounding box (mm).", Schema: schema([]string{"bbox"}, cat("bbox", "bbox")...)},
		{Name: "drc_violations", Description: "List DRC violations from the latest real DRC run, filtered by category (clearance, short, width, annular, unrouted, other) and severity (error, warning).", Schema: schema(nil, cat("category", "string", "severity", "string")...)},
		{Name: "violation_detail", Description: "One violation by id with the objects near it.", Schema: schema([]string{"id"}, "id", "string")},
		{Name: "stackup_and_rules", Description: "Layers and net class rules.", Schema: schema(nil)},
	}
}

// Call runs a query tool by name with untrusted model arguments, returning compact JSON no larger than
// MaxResponseBytes. Unknown tools, unknown/mistyped args and unknown ids return an error the caller feeds
// back to the model as text.
func (c *Context) Call(name string, raw json.RawMessage) (json.RawMessage, error) {
	var a queryArgs
	if t := bytes.TrimSpace(raw); len(t) > 0 && string(t) != "null" {
		dec := json.NewDecoder(bytes.NewReader(t))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&a); err != nil {
			return nil, fmt.Errorf("invalid arguments for %s: %v", name, err)
		}
	}
	var out any
	switch name {
	case "board_summary":
		out = c.BoardSummary()
	case "list_nets":
		rows, p := c.ListNets(a.Filter, a.Offset, a.Limit)
		return capList("nets", rows, p)
	case "net_detail":
		d, ok := c.NetDetail(a.Name)
		if !ok {
			return nil, fmt.Errorf("no net named %q", a.Name)
		}
		out = d
	case "list_components":
		rows, p := c.ListComponents(a.Filter, a.Offset, a.Limit)
		return capList("components", rows, p)
	case "component_detail":
		d, ok := c.ComponentDetail(a.ID)
		if !ok {
			return nil, fmt.Errorf("no component with id %q (ids, not reference designators)", a.ID)
		}
		out = d
	case "objects_in_region":
		out = c.ObjectsInRegion(a.BBox, a.Offset, a.Limit)
	case "drc_violations":
		rows, p, err := c.DRCViolations(a.Category, a.Severity, a.Offset, a.Limit)
		if err != nil {
			return nil, err
		}
		return capList("violations", rows, p)
	case "violation_detail":
		d, err := c.ViolationDetail(a.ID)
		if err != nil {
			return nil, err
		}
		out = d
	case "stackup_and_rules":
		out = c.StackupAndRules()
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(b) > MaxResponseBytes {
		return json.Marshal(map[string]any{"error": "response too large; narrow the query (use filters, objects_in_region with a smaller bbox, or pagination)"})
	}
	return b, nil
}

// capList marshals {key: rows, page} dropping rows from the tail until it fits MaxResponseBytes.
func capList[T any](key string, rows []T, p Page) (json.RawMessage, error) {
	for {
		p.Returned = len(rows)
		b, err := json.Marshal(map[string]any{key: rows, "page": p})
		if err != nil {
			return nil, err
		}
		if len(b) <= MaxResponseBytes || len(rows) <= 1 {
			return b, nil
		}
		rows = rows[:len(rows)/2]
		p.Truncated = true
	}
}
