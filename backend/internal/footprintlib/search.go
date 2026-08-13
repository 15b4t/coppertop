package footprintlib

import (
	"sort"
	"strings"
)

// Search returns footprints matching query, most-relevant first (R-LIB-2:
// search by name, keyword/tag, and field).
//
// query is split into whitespace-separated terms; a footprint must match
// every term (AND across terms) to be included. A term of the form
// "field:value" restricts that term to one field -- "lib:", "name:",
// "tag:", "attr:", or "descr:" -- matched as a case-insensitive substring
// against only that field. An unqualified term matches as a
// case-insensitive substring against name, tags, library, description, or
// attrs, in that priority order, and scores higher for an exact/whole-word
// match than a partial substring match.
func (lib *Library) Search(query string) []*Footprint {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return nil
	}

	type scored struct {
		fp    *Footprint
		score int
	}
	var results []scored

	for _, fp := range lib.footprints {
		total := 0
		matchedAll := true
		for _, term := range terms {
			s, ok := matchTerm(fp, term)
			if !ok {
				matchedAll = false
				break
			}
			total += s
		}
		if matchedAll {
			results = append(results, scored{fp, total})
		}
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].score != results[j].score {
			return results[i].score > results[j].score
		}
		return results[i].fp.ID < results[j].fp.ID
	})

	out := make([]*Footprint, len(results))
	for i, r := range results {
		out[i] = r.fp
	}
	return out
}

func matchTerm(fp *Footprint, term string) (score int, ok bool) {
	if field, value, isField := splitFieldTerm(term); isField {
		return matchField(fp, field, value)
	}

	lower := strings.ToLower(term)

	if strings.EqualFold(fp.Name, term) {
		return 5, true
	}
	if strings.Contains(strings.ToLower(fp.Name), lower) {
		return 3, true
	}
	for _, tag := range fp.Tags {
		if strings.EqualFold(tag, term) {
			return 4, true
		}
		if strings.Contains(strings.ToLower(tag), lower) {
			return 2, true
		}
	}
	if strings.Contains(strings.ToLower(fp.Library), lower) {
		return 2, true
	}
	if strings.Contains(strings.ToLower(fp.Description), lower) {
		return 1, true
	}
	for _, a := range fp.Attrs {
		if strings.Contains(strings.ToLower(a), lower) {
			return 1, true
		}
	}
	return 0, false
}

// splitFieldTerm recognizes a "field:value" term for one of the known
// field names. Anything else (including a bare "foo:" with no field match,
// or a value containing ":" with no recognized prefix) is treated as an
// ordinary unqualified term, not a field query.
func splitFieldTerm(term string) (field, value string, ok bool) {
	idx := strings.Index(term, ":")
	if idx <= 0 || idx == len(term)-1 {
		return "", "", false
	}
	field = strings.ToLower(term[:idx])
	switch field {
	case "lib", "name", "tag", "attr", "descr":
		return field, term[idx+1:], true
	default:
		return "", "", false
	}
}

func matchField(fp *Footprint, field, value string) (int, bool) {
	lower := strings.ToLower(value)
	switch field {
	case "lib":
		if strings.Contains(strings.ToLower(fp.Library), lower) {
			return 3, true
		}
	case "name":
		if strings.Contains(strings.ToLower(fp.Name), lower) {
			return 3, true
		}
	case "tag":
		for _, tag := range fp.Tags {
			if strings.Contains(strings.ToLower(tag), lower) {
				return 3, true
			}
		}
	case "attr":
		for _, a := range fp.Attrs {
			if strings.Contains(strings.ToLower(a), lower) {
				return 3, true
			}
		}
	case "descr":
		if strings.Contains(strings.ToLower(fp.Description), lower) {
			return 3, true
		}
	}
	return 0, false
}
