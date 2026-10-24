package drc

// Categories an agent reasons about (agent contract 3.5).
const (
	CatClearance = "clearance"
	CatShort     = "short"
	CatWidth     = "width"
	CatAnnular   = "annular"
	CatUnrouted  = "unrouted"
	CatOther     = "other"
)

// typeCategory maps kicad-cli violation types observed in real reports (see TestObservedTypes) onto
// categories. A type not listed is CatOther: it is never guessed into a category.
//
// Only types seen in real reports are mapped: clearance, hole_clearance, shorting_items. Width/annular types
// (track_width, annular_width) were not produced by any corpus board tried and are deliberately not guessed.
var typeCategory = map[string]string{
	"clearance":      CatClearance,
	"hole_clearance": CatClearance,
	"shorting_items": CatShort,
}

// FixHint is a static, category-level pointer for the agent. It is advice about which operations tend to
// matter, never a claim that applying them clears the violation -- only a real DRC run decides that.
func FixHint(category string) string {
	switch category {
	case CatClearance:
		return "Increase the gap between the two named objects: move a footprint, shift or reroute a trace or via. Re-run DRC; moving one object can create a violation elsewhere."
	case CatShort:
		return "Two different nets touch. Separate the named objects (reroute or delete the offending copper); do not change net assignments."
	case CatUnrouted:
		return "A connection is missing. Check whether a zone fill already connects the pads before routing; connectivity truth comes from DRC, not the ratsnest."
	case CatWidth, CatAnnular:
		return "Adjust the named trace width or via size/drill within the net class limits."
	}
	return "No category-level hint; inspect the named items."
}

// Categorize returns the category for a kicad-cli violation type.
func Categorize(typ string, unrouted bool) string {
	if unrouted {
		return CatUnrouted
	}
	if c, ok := typeCategory[typ]; ok {
		return c
	}
	return CatOther
}
