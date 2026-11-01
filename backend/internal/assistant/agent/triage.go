package agent

import (
	"fmt"
	"sort"

	"github.com/15b4t/pcb_design_ai/backend/internal/assistant/drc"
)

// Fixability of a violation group for the v1 proposer.
type Fixability string

// Fixability classes.
const (
	FixAuto  Fixability = "auto_fixable"
	FixHuman Fixability = "needs_human"
)

// Group is violations that share a category (a coarse root-cause proxy: the same rule failing).
type Group struct {
	Category   string     `json:"category"`
	Fixability Fixability `json:"fixability"`
	Reason     string     `json:"reason"`
	Violations []string   `json:"violation_ids"`
	Errors     int        `json:"errors"`
}

// NotAttempted is the first-class "what I did not try, and why" record (plan §7.4).
type NotAttempted struct {
	Category string `json:"category"`
	Count    int    `json:"count"`
	Reason   string `json:"reason"`
}

// Triage groups a report's error-severity violations by category, ranks them by fixability then size, and
// says which the v1 proposer will attempt. Warnings are never targeted. Pure and deterministic.
func Triage(r drc.Report) (groups []Group, skipped []NotAttempted) {
	by := map[string]*Group{}
	for _, v := range r.Violations {
		if v.Severity != "error" {
			continue
		}
		g := by[v.Category]
		if g == nil {
			g = &Group{Category: v.Category}
			g.Fixability, g.Reason = classify(v.Category)
			by[v.Category] = g
		}
		g.Violations = append(g.Violations, v.ID)
		g.Errors++
	}
	for _, g := range by {
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Fixability != groups[j].Fixability {
			return groups[i].Fixability == FixAuto
		}
		if groups[i].Errors != groups[j].Errors {
			return groups[i].Errors > groups[j].Errors
		}
		return groups[i].Category < groups[j].Category
	})
	for _, g := range groups {
		if g.Fixability != FixAuto {
			skipped = append(skipped, NotAttempted{Category: g.Category, Count: g.Errors, Reason: g.Reason})
		}
	}
	return groups, skipped
}

func classify(category string) (Fixability, string) {
	switch category {
	case drc.CatClearance:
		return FixAuto, "gap between named objects can be widened by moving or rerouting"
	case drc.CatShort:
		return FixAuto, "touching objects on different nets can be separated"
	case drc.CatUnrouted:
		return FixHuman, "routing missing connections is not attempted in v1 (needs the Phase 7 router); connectivity must be confirmed against zone fills first"
	case drc.CatAnnular:
		return FixAuto, "a via below the minimum diameter or annular ring can be enlarged (real DRC rejects an enlargement that crowds a neighbour)"
	case drc.CatEdge:
		return FixAuto, "a track or via too close to the outline can be narrowed (pads and outline are not editable)"
	case drc.CatWidth:
		return FixHuman, "width fixes depend on net-class rules the proposer does not yet reason about"
	}
	return FixHuman, fmt.Sprintf("violation category %q has no v1 fix strategy", category)
}
