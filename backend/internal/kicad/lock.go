package kicad

// SetFootprintLocked adds or removes a footprint's own (locked ...)
// attribute -- the write-side counterpart to FootprintLocked, which reads
// two real corpus forms (a `(locked yes)` child list, KiCad 9; a bare
// `locked` atom in the footprint's own header argument list, the older
// 20221018-era format). Setting true always normalizes to the modern
// child-list form, inserted as the footprint's first field -- verified
// against a real corpus file (backend/testdata/boards/small.kicad_pcb):
// `(footprint "MountingHole:..." (locked yes) (layer "F.Cu") (uuid ...)
// ...)`, i.e. immediately after the footprint's own library-id argument and
// before everything else, not after (layer ...) the way this package's
// other footprint-field insertions go (that convention is for different
// fields entirely; the locked attribute's real position was checked
// directly, not assumed). This is new data being added, not a preserved
// value, so normalizing regardless of which form (if either) the footprint
// previously used is correct. Setting false removes whichever
// representation is present, matching the real corpus fact that an
// unlocked footprint carries no locked attribute at all.
func (d *Document) SetFootprintLocked(footprint Node, locked bool) {
	var kept []Node
	for c := range footprint.Children() {
		if c.Kind() == KindList && c.Head() == "locked" {
			continue
		}
		if c.Kind() == KindAtom && c.Raw() == "locked" {
			continue
		}
		kept = append(kept, c)
	}
	footprint.SetChildren(kept)
	if !locked {
		return
	}

	child := d.singleValue("locked", "yes")
	for i, c := range footprint.ChildrenIdx() {
		if c.Kind() == KindList {
			InsertChildAt(footprint, child, i)
			return
		}
	}
	footprint.AppendChild(child)
}
