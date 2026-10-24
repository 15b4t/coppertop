package proposal

import (
	"fmt"
	"strings"
)

// UnifiedDiff returns a unified-style line diff of a -> b with ctx lines of context, using Myers' O(ND)
// algorithm so cost scales with the size of the change, not the 50 MB board. Output is capped at maxLines
// lines (truncated reports whether it was cut). It shows the actual .kicad_pcb text change: the byte-exact
// diff is a headline strength of the editor, so the review UI surfaces it verbatim.
func UnifiedDiff(a, b string, ctx, maxLines int) (diff string, truncated bool) {
	al, bl := strings.Split(a, "\n"), strings.Split(b, "\n")
	// Trim the common prefix/suffix first: it is free and shrinks Myers' working set.
	pre := 0
	for pre < len(al) && pre < len(bl) && al[pre] == bl[pre] {
		pre++
	}
	suf := 0
	for suf < len(al)-pre && suf < len(bl)-pre && al[len(al)-1-suf] == bl[len(bl)-1-suf] {
		suf++
	}
	am, bm := al[pre:len(al)-suf], bl[pre:len(bl)-suf]
	type edit struct {
		op   byte // ' ', '-', '+'
		line string
	}
	script := myers(am, bm)
	// Re-materialize the whole file as ops only around changes: prefix/suffix are context.
	var edits []edit
	for i := 0; i < pre; i++ {
		edits = append(edits, edit{' ', al[i]})
	}
	ai, bi := 0, 0
	for _, op := range script {
		switch op {
		case '=':
			edits = append(edits, edit{' ', am[ai]})
			ai++
			bi++
		case '-':
			edits = append(edits, edit{'-', am[ai]})
			ai++
		case '+':
			edits = append(edits, edit{'+', bm[bi]})
			bi++
		}
	}
	for i := len(al) - suf; i < len(al); i++ {
		edits = append(edits, edit{' ', al[i]})
	}

	var out []string
	lastShown := -1
	i := 0
	for i < len(edits) {
		if edits[i].op == ' ' {
			i++
			continue
		}
		start := max(i-ctx, lastShown+1)
		end := i
		for end < len(edits) {
			// extend the hunk while another change lies within 2*ctx lines
			j := end
			for j < len(edits) && edits[j].op != ' ' {
				j++
			}
			k := j
			for k < len(edits) && edits[k].op == ' ' && k-j < 2*ctx+1 {
				k++
			}
			if k < len(edits) && edits[k].op != ' ' {
				end = k
				continue
			}
			end = min(j+ctx, len(edits))
			break
		}
		out = append(out, fmt.Sprintf("@@ line %d @@", start+1))
		for _, e := range edits[start:end] {
			out = append(out, string(e.op)+e.line)
		}
		lastShown = end - 1
		i = end
	}
	if len(out) > maxLines {
		return strings.Join(out[:maxLines], "\n"), true
	}
	return strings.Join(out, "\n"), false
}

// myers returns the shortest edit script turning a into b as a sequence of '=', '-', '+' ops.
func myers(a, b []string) []byte {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil
	}
	limit := n + m
	off := limit
	v := make([]int, 2*limit+2)
	var trace [][]int
	for d := 0; d <= limit; d++ {
		snap := make([]int, len(v))
		copy(snap, v)
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				return backtrack(trace, a, b, d, off)
			}
		}
	}
	return nil
}

func backtrack(trace [][]int, a, b []string, d, off int) []byte {
	x, y := len(a), len(b)
	var rev []byte
	for ; d > 0; d-- {
		v := trace[d]
		k := x - y
		var pk int
		if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := v[off+pk]
		py := px - pk
		for x > px && y > py {
			rev = append(rev, '=')
			x--
			y--
		}
		if x == px {
			rev = append(rev, '+')
			y--
		} else {
			rev = append(rev, '-')
			x--
		}
	}
	for x > 0 && y > 0 {
		rev = append(rev, '=')
		x--
		y--
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}
