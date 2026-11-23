package schview

import (
	"fmt"
	"io"
)

// WriteSVG renders a Schematic as a minimal SVG: wires as lines, symbols as
// labeled circles at their placed position, junctions as filled dots, and
// sheets as labeled boxes. It is not a KiCad-fidelity renderer (no real
// symbol graphics, no pin shapes, no line styles) -- it exists to prove
// this spike's extracted data is positionally correct and end-to-end
// usable for a render, which is this spike's bar
// (docs/history/plan/phase_02.md §2.4's schematic-format-spike bullet:
// "faithfully... symbols, wires, at minimum"), not to be a production
// schematic view.
//
// Coordinates are millimetres in the source file; this writer scales by a
// fixed factor into SVG user units and does not flip any axis (matching
// this project's Y-is-down convention, carried over from the PCB side per
// CLAUDE.md's frontend conventions).
func WriteSVG(w io.Writer, sch *Schematic, title string) error {
	const scale = 8.0
	minX, minY, maxX, maxY := bounds(sch)
	width := (maxX-minX)*scale + 40
	height := (maxY-minY)*scale + 40
	tx := func(x float64) float64 { return (x-minX)*scale + 20 }
	ty := func(y float64) float64 { return (y-minY)*scale + 20 }

	if _, err := fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="%.1f" height="%.1f" viewBox="0 0 %.1f %.1f">`+"\n", width, height, width, height); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, `<rect width="100%%" height="100%%" fill="white"/>`+"\n"); err != nil {
		return err
	}
	if title != "" {
		if _, err := fmt.Fprintf(w, `<text x="10" y="14" font-size="12" fill="black">%s</text>`+"\n", escapeXML(title)); err != nil {
			return err
		}
	}

	for _, s := range sch.Sheets {
		x1, y1 := tx(s.X), ty(s.Y)
		x2, y2 := tx(s.X+s.W), ty(s.Y+s.H)
		if _, err := fmt.Fprintf(w, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="none" stroke="darkgoldenrod" stroke-width="1.5"/>`+"\n", x1, y1, x2-x1, y2-y1); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, `<text x="%.1f" y="%.1f" font-size="8" fill="darkgoldenrod">%s</text>`+"\n", x1+2, y1-2, escapeXML(s.Name)); err != nil {
			return err
		}
	}

	for _, wr := range sch.Wires {
		if _, err := fmt.Fprintf(w, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="darkgreen" stroke-width="1"/>`+"\n",
			tx(wr.X1), ty(wr.Y1), tx(wr.X2), ty(wr.Y2)); err != nil {
			return err
		}
	}

	for _, j := range sch.Junctions {
		if _, err := fmt.Fprintf(w, `<circle cx="%.1f" cy="%.1f" r="2" fill="darkgreen"/>`+"\n", tx(j.X), ty(j.Y)); err != nil {
			return err
		}
	}

	for _, s := range sch.Symbols {
		cx, cy := tx(s.X), ty(s.Y)
		if _, err := fmt.Fprintf(w, `<circle cx="%.1f" cy="%.1f" r="4" fill="none" stroke="firebrick" stroke-width="1"/>`+"\n", cx, cy); err != nil {
			return err
		}
		label := s.Reference
		if label == "" {
			label = s.LibID
		}
		if _, err := fmt.Fprintf(w, `<text x="%.1f" y="%.1f" font-size="6" fill="firebrick">%s</text>`+"\n", cx+5, cy-5, escapeXML(label)); err != nil {
			return err
		}
	}

	_, err := fmt.Fprintln(w, `</svg>`)
	return err
}

func bounds(sch *Schematic) (minX, minY, maxX, maxY float64) {
	first := true
	consider := func(x, y float64) {
		if first {
			minX, maxX, minY, maxY = x, x, y, y
			first = false
			return
		}
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
	}
	for _, s := range sch.Symbols {
		consider(s.X, s.Y)
	}
	for _, wr := range sch.Wires {
		consider(wr.X1, wr.Y1)
		consider(wr.X2, wr.Y2)
	}
	for _, j := range sch.Junctions {
		consider(j.X, j.Y)
	}
	for _, sh := range sch.Sheets {
		consider(sh.X, sh.Y)
		consider(sh.X+sh.W, sh.Y+sh.H)
	}
	if first {
		return 0, 0, 100, 100
	}
	return
}

func escapeXML(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			out = append(out, "&amp;"...)
		case '<':
			out = append(out, "&lt;"...)
		case '>':
			out = append(out, "&gt;"...)
		case '"':
			out = append(out, "&quot;"...)
		default:
			out = append(out, s[i])
		}
	}
	return string(out)
}
