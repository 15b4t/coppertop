package kicad

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// TestNodeRecStaysTwentyFourBytes pins the memory representation itself.
//
// A node's size is multiplied by ~5.9 million on a real large board, so this
// is the single number that decides whether a session costs 150MB or 530MB.
// It is asserted rather than merely measured because the regression is
// invisible in behaviour: adding one convenience field to nodeRec breaks no
// test, changes no output, and silently costs 23MB per open large board.
//
// If this fails, the fix is not to update the constant. See arena.go for why
// each field is there and what the alternatives cost.
func TestNodeRecStaysTwentyFourBytes(t *testing.T) {
	if got := unsafe.Sizeof(nodeRec{}); got != 24 {
		t.Fatalf("sizeof(nodeRec) = %d bytes, want 24 -- see arena.go before changing this", got)
	}
}

// TestArenaIsPointerFree pins the garbage-collection property, which is the
// other half of the memory win and just as easy to lose by accident.
//
// Because nodeRec contains only integers, a document's arena is a
// pointer-free span that Go's collector skips entirely. The previous
// representation left 19,250,999 pointers to trace on every GC cycle for a
// single open large board. Putting any pointer, string, slice, map or
// interface into nodeRec would silently reintroduce that cost -- tracing work
// proportional to the tree, per cycle, per open session -- while every
// functional test kept passing.
func TestArenaIsPointerFree(t *testing.T) {
	rt := reflect.TypeOf(nodeRec{})
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		switch f.Type.Kind() {
		case reflect.Uint32, reflect.Int32:
			// fine: plain integers, nothing for the GC to trace
		default:
			t.Errorf("nodeRec.%s is %s; the arena must stay pointer-free so the "+
				"GC does not trace the tree on every cycle (see arena.go)", f.Name, f.Type)
		}
	}
}

// TestCorpusMemoryFootprint pins what the representation actually costs on
// the real corpus, in bytes of resident heap per byte of source file.
//
// Measured before this representation existed, on the same three files:
// 12.63x (small), 11.81x (medium), 9.44x (large). The ceilings below are the
// current measurements with headroom, so an accidental regression toward the
// old cost fails here rather than showing up as a memory-exhausted server.
func TestCorpusMemoryFootprint(t *testing.T) {
	// Ceilings are generous: small files pay a fixed overhead (the arena's
	// spare capacity, the strings.Builder in Serialize) that matters less as
	// the file grows, which is why the large board's ceiling is tightest.
	for _, tc := range []struct {
		name     string
		maxRatio float64
	}{
		{"small", 4.5},
		{"medium", 4.5},
		{"large", 3.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile("../../testdata/boards/" + tc.name + ".kicad_pcb")
			if err != nil {
				t.Skipf("corpus board not available: %v", err)
			}
			src := string(raw)

			runtime.GC()
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			doc, err := ParseAsPCB(context.Background(), src)
			if err != nil {
				t.Fatal(err)
			}
			runtime.GC()
			runtime.ReadMemStats(&after)

			// The source string is counted deliberately: a session holds it
			// for as long as the tree, since every untouched span points into
			// it. This is the real per-session cost, not just the arena's.
			resident := after.HeapAlloc - before.HeapAlloc
			ratio := float64(resident) / float64(len(src))
			t.Logf("%s: %d source bytes, %d nodes, %d bytes resident (%.2fx source)",
				tc.name, len(src), doc.NumNodes(), resident, ratio)
			if ratio > tc.maxRatio {
				t.Errorf("resident heap is %.2fx the source file, want <= %.2fx", ratio, tc.maxRatio)
			}
			runtime.KeepAlive(doc)
		})
	}
}

// TestInternLRUDedupsRepeatedStrings is the direct, white-box proof for
// intern's dedup cache (see Document.internCache, this file's package):
// interning the same small set of distinct strings many times -- the real
// shape of a user repeatedly moving the same handful of footprints among
// the same handful of coordinates -- must not grow the pool once every
// distinct value has already been seen. Contrasted against genuinely
// distinct values, which must each still get their own entry: the cache
// dedups repeats, it does not silently drop or merge unrelated content.
func TestInternLRUDedupsRepeatedStrings(t *testing.T) {
	d := NewDocument()

	const distinctValues = 4
	const repeats = 5000
	values := make([]string, distinctValues)
	for i := range values {
		values[i] = fmt.Sprintf("%d.5", i)
	}

	for i := 0; i < repeats; i++ {
		d.intern(values[i%distinctValues])
	}
	if got := len(d.pool); got != distinctValues {
		t.Fatalf("pool has %d entries after %d repeats of only %d distinct strings, want exactly %d (bounded, not linear in interning count)",
			got, repeats, distinctValues, distinctValues)
	}

	// Every offset for a given string must still resolve back to that
	// exact string -- a dedup cache that returned the wrong offset would
	// silently corrupt unrelated node text.
	seen := map[string]uint32{}
	for i := 0; i < repeats; i++ {
		s := values[i%distinctValues]
		start, end := d.intern(s)
		if prev, ok := seen[s]; ok && prev != start {
			t.Fatalf("intern(%q) returned offset %d, want the same offset %d it returned before", s, start, prev)
		}
		seen[s] = start
		if got := d.text(start, end); got != s {
			t.Fatalf("d.text(intern(%q)) = %q", s, got)
		}
	}

	d2 := NewDocument()
	for i := 0; i < repeats; i++ {
		d2.intern(fmt.Sprintf("%d.999", i))
	}
	if got := len(d2.pool); got != repeats {
		t.Fatalf("pool has %d entries after %d genuinely distinct interns, want %d (every distinct value must still get its own entry)",
			got, repeats, repeats)
	}
}

// TestInternLRUBoundsRepeatedMoveGrowth exercises the same cache through a
// realistic mutation path (kicad.SetPosition against a real footprint on a
// real corpus board, not intern() called directly): dragging the same
// footprint back and forth between the same two coordinate pairs many
// times must not grow the pool by one entry per drag.
func TestInternLRUBoundsRepeatedMoveGrowth(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/boards/medium.kicad_pcb")
	if err != nil {
		t.Skipf("corpus board not available: %v", err)
	}
	doc, err := ParseAsPCB(context.Background(), string(raw))
	if err != nil {
		t.Fatal(err)
	}
	root := doc.Root()
	var footprint Node
	for c := range root.ChildrenFrom(1) {
		if c.Head() == "footprint" {
			footprint = c
			break
		}
	}
	if footprint.IsNil() {
		t.Fatal("board has no footprint")
	}

	poolBefore := len(doc.pool)
	const cycles = 5000
	for i := 0; i < cycles; i++ {
		x, y := 10.0, 20.0
		if i%2 == 1 {
			x, y = 30.0, 40.0
		}
		if _, _, err := SetPosition(footprint, x, y); err != nil {
			t.Fatalf("SetPosition cycle %d: %v", i, err)
		}
	}
	poolGrowth := len(doc.pool) - poolBefore

	t.Logf("medium.kicad_pcb: pool grew by %d entries after %d repeated moves between 2 coordinate pairs (pool before=%d, after=%d)",
		poolGrowth, cycles, poolBefore, len(doc.pool))
	if poolGrowth > internLRUSize {
		t.Fatalf("pool grew by %d entries after %d repeated moves between only 2 coordinate pairs, want <= %d (internLRUSize) -- growth looks linear in mutation count, not bounded",
			poolGrowth, cycles, internLRUSize)
	}
}

// TestChildRingSurgery exercises the circular child list directly: every
// structural edit must leave the ring's order and its tail invariant intact,
// which is verified by re-serializing rather than by inspecting links.
//
// The ring is the one genuinely subtle part of the representation (arena.go
// explains why it earns that), and its failure mode -- a corrupted child
// order or a lost tail -- would silently rewrite a user's board file, so it
// is tested on its own rather than only through the corpus round-trip.
func TestChildRingSurgery(t *testing.T) {
	const src = `(root (a 1) (b 2) (c 3))`
	doc, err := Parse(context.Background(), src, "root")
	if err != nil {
		t.Fatal(err)
	}
	root := doc.Root()

	if n := root.NumChildren(); n != 4 {
		t.Fatalf("NumChildren = %d, want 4 (the head atom plus three lists)", n)
	}
	if h := root.Head(); h != "root" {
		t.Fatalf("Head = %q, want root", h)
	}
	var heads []string
	for c := range root.ChildrenFrom(1) {
		heads = append(heads, c.Head())
	}
	if got := strings.Join(heads, ","); got != "a,b,c" {
		t.Fatalf("ChildrenFrom(1) = %q, want a,b,c", got)
	}
	if got := root.ChildAt(2).Head(); got != "b" {
		t.Fatalf("ChildAt(2) = %q, want b", got)
	}
	if !root.ChildAt(9).IsNil() {
		t.Fatal("ChildAt past the end must return the zero Node")
	}
	if got := root.LastChild().Head(); got != "c" {
		t.Fatalf("LastChild = %q, want c", got)
	}

	// Removing and re-inserting at the reported index must reproduce the
	// original bytes exactly -- this is what DELETE_OBJECT's undo relies on.
	for _, want := range []struct {
		head     string
		index    int
		afterRem string
	}{
		{"b", 2, `(root (a 1) (c 3))`}, // middle
		{"c", 3, `(root (a 1) (b 2))`}, // last
		{"a", 1, `(root (b 2) (c 3))`}, // first
	} {
		n := root.Child(want.head)
		idx, ok := root.RemoveChild(n)
		if !ok || idx != want.index {
			t.Fatalf("RemoveChild(%s) = %d,%v want %d,true", want.head, idx, ok, want.index)
		}
		if got := Serialize(doc); got != want.afterRem {
			t.Fatalf("after removing %s: %q want %q", want.head, got, want.afterRem)
		}
		root.InsertChildAt(n, idx)
		if got := Serialize(doc); got != src {
			t.Fatalf("after re-inserting %s at %d: %q want %q", want.head, idx, got, src)
		}
	}

	// Append then truncate back must also be exactly reversible: this is the
	// SetAngle/RestoreAngle pair's underlying operation.
	root.AppendChild(doc.List(" ", doc.Atom("", "d"), doc.Atom(" ", "4")))
	if got := Serialize(doc); got != `(root (a 1) (b 2) (c 3) (d 4))` {
		t.Fatalf("after AppendChild: %q", got)
	}
	root.TruncateChildren(4)
	if got := Serialize(doc); got != src {
		t.Fatalf("after TruncateChildren: %q want %q", got, src)
	}

	// Emptying a list entirely must leave a valid, queryable empty list --
	// the ring's tail has to be cleared, not left pointing at a detached node.
	a := root.Child("a")
	if _, ok := a.RemoveChild(a.ChildAt(0)); !ok {
		t.Fatal("removing the head atom of (a 1)")
	}
	if _, ok := a.RemoveChild(a.ChildAt(0)); !ok {
		t.Fatal("removing the only remaining child of (a 1)")
	}
	if got := Serialize(doc); got != `(root () (b 2) (c 3))` {
		t.Fatalf("after emptying (a 1): %q", got)
	}
	if a.NumChildren() != 0 || a.Head() != "" || !a.Child("x").IsNil() || !a.LastChild().IsNil() {
		t.Fatal("an emptied list must report no children, no head and no last child")
	}
}

// TestSpanWritesLeaveNeighboursAlone is T-2's discipline at the
// representation level: patching one atom's text must not disturb any
// adjacent span, since that is what keeps a patched save to a one-line diff.
func TestSpanWritesLeaveNeighboursAlone(t *testing.T) {
	doc, err := Parse(context.Background(), "(at 1.5 2.5)\n", "at")
	if err != nil {
		t.Fatal(err)
	}
	at := doc.Root()
	x := at.ChildAt(1)
	if x.Raw() != "1.5" || x.Leading() != " " {
		t.Fatalf("x = %q with leading %q", x.Raw(), x.Leading())
	}

	x.SetRaw("99.125")
	if got := Serialize(doc); got != "(at 99.125 2.5)\n" {
		t.Fatalf("after SetRaw: %q", got)
	}
	if x.Leading() != " " {
		t.Fatalf("SetRaw disturbed Leading: %q", x.Leading())
	}
	// Restoring the exact previous text must restore the exact bytes: this is
	// how every undo in the system is guaranteed to be byte-exact.
	x.SetRaw("1.5")
	if got := Serialize(doc); got != "(at 1.5 2.5)\n" {
		t.Fatalf("after restoring the previous raw text: %q", got)
	}

	if doc.Trailing() != "\n" {
		t.Fatalf("Trailing = %q, want a newline", doc.Trailing())
	}
	at.SetTrailing("  ")
	if got := Serialize(doc); got != "(at 1.5 2.5  )\n" {
		t.Fatalf("after SetTrailing: %q", got)
	}
}

// TestScratchDocumentInternsEverySpan covers the pool-only addressing path:
// a document built from nothing has no source text, so every span is an
// interned string and the src/pool boundary logic is exercised at its edge.
func TestScratchDocumentInternsEverySpan(t *testing.T) {
	d := NewDocument()
	root := d.List("",
		d.Atom("", "kicad_pcb"),
		d.List(" ", d.Atom("", "version"), d.Atom(" ", "20221018")),
	)
	if err := d.SetRoot(root); err != nil {
		t.Fatal(err)
	}
	d.SetTrailingBytes("\n")

	const want = "(kicad_pcb (version 20221018))\n"
	if got := Serialize(d); got != want {
		t.Fatalf("scratch document = %q want %q", got, want)
	}
	// The very first interned string must not collide with the empty span,
	// which shares the same offset boundary (see Document.intern).
	if got := root.ChildAt(0).Raw(); got != "kicad_pcb" {
		t.Fatalf("first interned atom = %q, want kicad_pcb", got)
	}
	if got := root.ChildAt(0).Leading(); got != "" {
		t.Fatalf("empty leading span = %q, want the empty string", got)
	}

	reparsed, err := ParseAsPCB(context.Background(), want)
	if err != nil {
		t.Fatal(err)
	}
	if got := Serialize(reparsed); got != want {
		t.Fatalf("re-parsed scratch document = %q", got)
	}
}

// TestCopyFromCrossesDocuments covers the one operation that spans two
// arenas: a Node is a cursor into one Document, so a library footprint has to
// be copied into a board's own arena rather than linked across.
func TestCopyFromCrossesDocuments(t *testing.T) {
	lib, err := ParseAsFootprint(context.Background(), `(footprint "R_0805" (pad "1" smd) )`)
	if err != nil {
		t.Fatal(err)
	}
	board, err := ParseAsPCB(context.Background(), "(kicad_pcb)\n")
	if err != nil {
		t.Fatal(err)
	}

	copied := board.CopyFrom(lib.Root())
	board.Root().AppendChild(copied)

	const want = `(kicad_pcb(footprint "R_0805" (pad "1" smd) ))` + "\n"
	if got := Serialize(board); got != want {
		t.Fatalf("after CopyFrom = %q want %q", got, want)
	}
	if got := copied.Child("pad").ChildAt(1).Raw(); got != `"1"` {
		t.Fatalf("copied subtree lost content: pad arg = %q", got)
	}
	// The copy must be independent: mutating it cannot reach the source.
	copied.ChildAt(1).SetRaw(`"changed"`)
	if got := lib.Root().ChildAt(1).Raw(); got != `"R_0805"` {
		t.Fatalf("mutating the copy reached the source document: %q", got)
	}
}
