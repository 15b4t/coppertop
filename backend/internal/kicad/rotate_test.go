package kicad

import "testing"

func angleOf(t *testing.T, n Node) float64 {
	t.Helper()
	_, _, a, err := AtPosition(n)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRotateTurnsPadAndTextAnglesWithTheFootprint(t *testing.T) {
	doc, fp := mustParseFlipBoard(t)
	before := Serialize(doc)

	// 30 -> 120: every absolute pad/text angle gains 90.
	edits, err := Rotate(fp, 120)
	if err != nil {
		t.Fatal(err)
	}
	if got := angleOf(t, fp); got != 120 {
		t.Errorf("footprint angle = %v, want 120", got)
	}
	var pads, props []Node
	for c := range fp.Children() {
		switch {
		case c.Kind() == KindList && c.Head() == "pad":
			pads = append(pads, c)
		case c.Kind() == KindList && c.Head() == "property":
			props = append(props, c)
		}
	}
	if got := angleOf(t, pads[0]); got != 135 { // 45 + 90
		t.Errorf("pad 1 angle = %v, want 135", got)
	}
	if got := angleOf(t, pads[1]); got != 90 { // no angle (0) + 90
		t.Errorf("pad 2 angle = %v, want 90 (appended)", got)
	}
	if got := angleOf(t, props[0]); got != 105 { // 15 + 90
		t.Errorf("Reference angle = %v, want 105", got)
	}
	if got := angleOf(t, props[1]); got != 90 {
		t.Errorf("Value angle = %v, want 90 (appended)", got)
	}

	// Undo restores the exact prior bytes; redo reapplies.
	redo := RestoreFlipEdits(edits)
	if got := Serialize(doc); got != before {
		t.Errorf("undo did not restore the original bytes:\n%s", got)
	}
	_ = RestoreFlipEdits(redo)
	if got := angleOf(t, pads[1]); got != 90 {
		t.Errorf("redo pad 2 angle = %v, want 90", got)
	}
}

func TestRotateNormalizesPadAnglesIntoZeroTo360(t *testing.T) {
	_, fp := mustParseFlipBoard(t)
	if _, err := Rotate(fp, -60); err != nil { // 30 -> -60: delta -90
		t.Fatal(err)
	}
	for c := range fp.Children() {
		if c.Kind() == KindList && c.Head() == "pad" {
			if a := angleOf(t, c); a < 0 || a >= 360 {
				t.Errorf("pad angle %v outside [0, 360)", a)
			}
		}
	}
}
