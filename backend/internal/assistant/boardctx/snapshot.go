// Package boardctx is Phase 6 Track A3: the query layer the assistant uses to look at a board. Context is
// queried, never dumped (AI non-negotiable 5): every response is size-capped, paginated, deterministically
// ordered and carries stable ids. A Snapshot is copied out of the session in one short read-locked call, so
// no query, and no LLM call built on one, ever runs inside a session lock.
//
// Connectivity ("unrouted") comes only from a real DRC report, never from geometry here or the client
// ratsnest, which ignores zone fills.
package boardctx

import (
	"math"
	"sort"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
)

// Pad is one pad of a footprint. Net is "" for an unconnected pad.
type Pad struct {
	Number string `json:"number"`
	Net    string `json:"net"`
}

// Component is a footprint. Ref is a display label only; ID is the identity to use in ops.
type Component struct {
	ID      string     `json:"id"`
	Ref     string     `json:"ref"`
	Value   string     `json:"value"`
	Layer   string     `json:"layer"`
	X       float64    `json:"x"`
	Y       float64    `json:"y"`
	Angle   float64    `json:"angle"`
	Locked  bool       `json:"locked"`
	BBox    [4]float64 `json:"bbox"` // minX, minY, maxX, maxY
	Pads    []Pad      `json:"pads"`
	Flipped bool       `json:"flipped"`
}

// Segment is a copper trace segment.
type Segment struct {
	ID    string  `json:"id"`
	X1    float64 `json:"x1"`
	Y1    float64 `json:"y1"`
	X2    float64 `json:"x2"`
	Y2    float64 `json:"y2"`
	Width float64 `json:"width"`
	Layer string  `json:"layer"`
	Net   string  `json:"net"`
}

// Via is a via.
type Via struct {
	ID     string  `json:"id"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Size   float64 `json:"size"`
	Drill  float64 `json:"drill"`
	Layer1 string  `json:"layer1"`
	Layer2 string  `json:"layer2"`
	Net    string  `json:"net"`
}

// Zone is a copper zone (no geometry: outline/fill are not needed for context and would blow the size cap).
type Zone struct {
	ID    string `json:"id"`
	Layer string `json:"layer"`
	Net   string `json:"net"`
}

// Snapshot is an immutable, lock-free copy of the board facts the queries need.
type Snapshot struct {
	DocVersion uint64
	Layers     []view.Layer
	Components []Component // document order
	Segments   []Segment
	Vias       []Via
	Zones      []Zone

	compByID map[string]int
}

// Take copies the facts out of s in one read-locked pass.
func Take(s *session.Session) *Snapshot {
	snap := &Snapshot{compByID: map[string]int{}}
	s.Read(func(root kicad.Node, ids map[kicad.Node]string, nt *kicad.NetTable, v uint64) {
		snap.DocVersion = v
		meta, _ := view.ProjectIdentified(root.Doc(), nt, ids)
		snap.Layers = meta.Layers
		byID := map[string]view.FootprintMeta{}
		for _, fm := range meta.Footprints {
			byID[fm.UUID] = fm
		}
		for c := range root.Children() {
			if c.Kind() != kicad.KindList {
				continue
			}
			switch c.Head() {
			case "footprint":
				id := ids[c]
				fm := byID[id]
				comp := Component{ID: id, Ref: fm.Ref, Value: fm.Value, Layer: fm.Layer, X: fm.Pos[0], Y: fm.Pos[1],
					Angle: fm.Pos[2], Locked: fm.Locked, BBox: fm.BBox, Flipped: fm.Flipped}
				for p := range c.Children() {
					if p.Kind() == kicad.KindList && p.Head() == "pad" && p.NumChildren() > 1 {
						comp.Pads = append(comp.Pads, Pad{Number: p.ChildAt(1).Raw(), Net: netName(p.Child("net"), nt)})
					}
				}
				snap.compByID[id] = len(snap.Components)
				snap.Components = append(snap.Components, comp)
			case "segment":
				x1, y1, x2, y2, w, layer, net, err := kicad.SegmentFields(c, nt)
				if err == nil {
					snap.Segments = append(snap.Segments, Segment{ID: ids[c], X1: x1, Y1: y1, X2: x2, Y2: y2, Width: w, Layer: layer, Net: nt.Name(net)})
				}
			case "via":
				x, y, size, drill, l1, l2, net, err := kicad.ViaFields(c, nt)
				if err == nil {
					snap.Vias = append(snap.Vias, Via{ID: ids[c], X: x, Y: y, Size: size, Drill: drill, Layer1: l1, Layer2: l2, Net: nt.Name(net)})
				}
			case "zone":
				z := Zone{ID: ids[c], Net: netName(c.Child("net"), nt)}
				if l := c.Child("layer"); !l.IsNil() && l.NumChildren() > 1 {
					z.Layer = unquote(l.ChildAt(1).Raw())
				}
				snap.Zones = append(snap.Zones, z)
			}
		}
	})
	return snap
}

func netName(n kicad.Node, nt *kicad.NetTable) string {
	f, ok := kicad.ReadNetField(n)
	if !ok {
		return ""
	}
	if f.Name != "" {
		return f.Name
	}
	return nt.Name(nt.Code(n))
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// Component returns the component with the given id.
func (s *Snapshot) Component(id string) (Component, bool) {
	i, ok := s.compByID[id]
	if !ok {
		return Component{}, false
	}
	return s.Components[i], true
}

// NetNames returns every net name that appears on a pad, trace, via or zone, sorted, excluding "".
func (s *Snapshot) NetNames() []string {
	set := map[string]bool{}
	for _, c := range s.Components {
		for _, p := range c.Pads {
			set[p.Net] = true
		}
	}
	for _, x := range s.Segments {
		set[x.Net] = true
	}
	for _, x := range s.Vias {
		set[x.Net] = true
	}
	for _, x := range s.Zones {
		set[x.Net] = true
	}
	delete(set, "")
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func segBounds(g Segment) [4]float64 {
	h := g.Width / 2
	return [4]float64{math.Min(g.X1, g.X2) - h, math.Min(g.Y1, g.Y2) - h, math.Max(g.X1, g.X2) + h, math.Max(g.Y1, g.Y2) + h}
}

func viaBounds(v Via) [4]float64 {
	r := v.Size / 2
	return [4]float64{v.X - r, v.Y - r, v.X + r, v.Y + r}
}

func overlaps(a, b [4]float64) bool {
	return a[0] <= b[2] && b[0] <= a[2] && a[1] <= b[3] && b[1] <= a[3]
}

func hypot(dx, dy float64) float64 { return math.Hypot(dx, dy) }
