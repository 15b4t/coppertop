package symbollib

import (
	"sort"
	"strings"
)

// Search returns symbols matching query, most-relevant first (R-LIB-6:
// search by name, keyword, and field) -- same term/scoring algorithm as
// footprintlib.Library.Search one phase earlier, with "tags" renamed to
// "keywords" (Keywords, matching this format's own (property "ki_keywords"
// ...) field name) and footprint-only fields (attr, descr's pad count)
// dropped in favor of this format's own (lib, name, keyword, descr).
func (lib *Library) Search(query string) []*Symbol {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return nil
	}

	type scored struct {
		sym   *Symbol
		score int
	}
	var results []scored

	for _, sym := range lib.symbols {
		total := 0
		matchedAll := true
		for _, term := range terms {
			s, ok := matchTerm(sym, term)
			if !ok {
				matchedAll = false
				break
			}
			total += s
		}
		if matchedAll {
			results = append(results, scored{sym, total})
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		return results[i].sym.ID < results[j].sym.ID
	})

	out := make([]*Symbol, len(results))
	for i, r := range results {
		out[i] = r.sym
	}
	return out
}

func matchTerm(sym *Symbol, term string) (score int, ok bool) {
	if field, value, isField := splitFieldTerm(term); isField {
		return matchField(sym, field, value)
	}

	lower := strings.ToLower(term)

	if strings.EqualFold(sym.Name, term) {
		return 5, true
	}
	if strings.Contains(strings.ToLower(sym.Name), lower) {
		return 3, true
	}
	for _, kw := range sym.Keywords {
		if strings.EqualFold(kw, term) {
			return 4, true
		}
		if strings.Contains(strings.ToLower(kw), lower) {
			return 2, true
		}
	}
	if strings.Contains(strings.ToLower(sym.Library), lower) {
		return 2, true
	}
	if strings.Contains(strings.ToLower(sym.Description), lower) {
		return 1, true
	}
	return 0, false
}

// splitFieldTerm recognizes a "field:value" term for one of the known
// field names. Anything else is treated as an ordinary unqualified term.
func splitFieldTerm(term string) (field, value string, ok bool) {
	idx := strings.Index(term, ":")
	if idx <= 0 || idx == len(term)-1 {
		return "", "", false
	}
	field = strings.ToLower(term[:idx])
	switch field {
	case "lib", "name", "keyword", "descr":
		return field, term[idx+1:], true
	default:
		return "", "", false
	}
}

func matchField(sym *Symbol, field, value string) (int, bool) {
	lower := strings.ToLower(value)
	switch field {
	case "lib":
		if strings.Contains(strings.ToLower(sym.Library), lower) {
			return 3, true
		}
	case "name":
		if strings.Contains(strings.ToLower(sym.Name), lower) {
			return 3, true
		}
	case "keyword":
		for _, kw := range sym.Keywords {
			if strings.Contains(strings.ToLower(kw), lower) {
				return 3, true
			}
		}
	case "descr":
		if strings.Contains(strings.ToLower(sym.Description), lower) {
			return 3, true
		}
	}
	return 0, false
}
