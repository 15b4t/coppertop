package session

import (
	"context"
	"os"
	"runtime"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// This file measures R-AI-3 step 1's actual real-world cost, per this
// project's own practice of reporting real before/after numbers for any
// structural change rather than just "tests pass" -- see
// backend/internal/overlay/rematerialize_bench_test.go for the sibling
// benchmark this compares against (BenchmarkTodayAppendTopLevel there is
// the ~1.6-1.8microsecond, zero-dual-write baseline for a bare
// kicad.AppendTopLevel).
//
// Run: go test ./internal/session/... -bench=. -benchmem -run=^$

func readCorpusBoard(b *testing.B, name string) *kicad.Document {
	b.Helper()
	src, err := os.ReadFile("../../testdata/boards/" + name)
	if err != nil {
		b.Skipf("corpus board %s not present locally: %v", name, err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		b.Fatalf("Parse(%s): %v", name, err)
	}
	return doc
}

// BenchmarkDualWriteFieldPatch measures EditObject's real per-call cost
// with dual-write's recordFieldOverlayLocked hook included (a single map
// upsert in the common case -- no CopyFrom, no rebase) against a fixed
// existing segment, repeated b.N times.
func BenchmarkDualWriteFieldPatch(b *testing.B) {
	for _, board := range []string{"medium.kicad_pcb", "large.kicad_pcb"} {
		b.Run(board, func(b *testing.B) {
			doc := readCorpusBoard(b, board)
			s := New("bench", "bench", doc)

			var segID string
			for id, n := range s.Index {
				if n.Head() == "segment" {
					segID = id
					break
				}
			}
			if segID == "" {
				b.Skipf("%s has no segment to edit", board)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if err := s.EditObject(segID, EditObjectParams{Width: float64Ptr(0.1 + float64(i%100)/1000)}); err != nil {
					b.Fatalf("EditObject: %v", err)
				}
			}
		})
	}
}

// BenchmarkDualWriteCreatedSubtree measures CreateVia's real per-call cost
// with dual-write's recordAppearLocked hook included (one CopyFrom of the
// single newly-created via node into a scratch document -- not the whole
// board). Compare against BenchmarkTodayAppendTopLevel in internal/overlay
// (the same operation with zero dual-write) for the actual overhead this
// step adds.
func BenchmarkDualWriteCreatedSubtree(b *testing.B) {
	for _, board := range []string{"medium.kicad_pcb", "large.kicad_pcb"} {
		b.Run(board, func(b *testing.B) {
			doc := readCorpusBoard(b, board)
			s := New("bench", "bench", doc)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				id := kicad.NewUUID()
				if err := s.CreateVia(id, CreateViaParams{
					X: float64(i % 100), Y: float64(i % 100),
					Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 0,
				}); err != nil {
					b.Fatalf("CreateVia: %v", err)
				}
			}
		})
	}
}

// BenchmarkSessionNewBaseConstruction isolates newBaseFrom's one-time cost
// at session-open, separately from kicad.ParseAsPCB itself -- this is the cost
// EVERY session pays once (and every rebase pays again), not a per-mutation
// cost.
func BenchmarkSessionNewBaseConstruction(b *testing.B) {
	for _, board := range []string{"medium.kicad_pcb", "large.kicad_pcb"} {
		b.Run(board, func(b *testing.B) {
			doc := readCorpusBoard(b, board)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = newBaseFrom(doc)
			}
		})
	}
}

// BenchmarkCompactWithRebase measures Compact's real cost now that it also
// calls rebaseOverlayLocked (one more CopyFrom on top of Compact's existing
// serialize+reparse) -- the incremental cost this step adds to an already
// expensive, deliberately-rare operation.
func BenchmarkCompactWithRebase(b *testing.B) {
	for _, board := range []string{"medium.kicad_pcb", "large.kicad_pcb"} {
		b.Run(board, func(b *testing.B) {
			src, err := os.ReadFile("../../testdata/boards/" + board)
			if err != nil {
				b.Skipf("corpus board %s not present locally: %v", board, err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				doc, err := kicad.ParseAsPCB(context.Background(), string(src))
				if err != nil {
					b.Fatalf("Parse: %v", err)
				}
				s := New("bench", "bench", doc)
				b.StartTimer()

				if err := s.Compact(context.Background()); err != nil {
					b.Fatalf("Compact: %v", err)
				}
			}
		})
	}
}

// TestNewBaseFromMemoryFootprint measures newBaseFrom's real resident
// memory cost on the large board -- flagged as a real, unmeasured risk
// during this step's design: CopyFrom's destination is a fresh Document
// with zero shared source text, so every span it copies is interned as its
// own string (arena.go's intern), unlike the original parse's zero-copy
// spans into the shared source buffer. This could mean holding Base
// alongside a live s.Doc costs meaningfully more than a naive "2x estimate"
// -- measured here rather than assumed.
func TestNewBaseFromMemoryFootprint(t *testing.T) {
	src, err := os.ReadFile("../../testdata/boards/large.kicad_pcb")
	if err != nil {
		t.Skipf("large.kicad_pcb not present locally: %v", err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)

	base := newBaseFrom(doc)

	runtime.GC()
	var after runtime.MemStats
	runtime.ReadMemStats(&after)

	// base must stay reachable through the measurement above -- without
	// this, Go's liveness analysis can consider base collectible as soon as
	// its last real use (inside newBaseFrom's own CopyFrom calls) passes,
	// letting the runtime.GC() calls above free it BEFORE ReadMemStats runs
	// and silently under-report its real retained size. Confirmed this
	// mattered here: without KeepAlive, the measured delta was ~22KB for a
	// document with 5.9M nodes -- implausibly small, and wrong.
	runtime.KeepAlive(base)

	t.Logf("large.kicad_pcb: source file %d bytes, %d nodes in original doc", len(src), doc.NumNodes())
	t.Logf("HeapAlloc before newBaseFrom: %d bytes", before.HeapAlloc)
	t.Logf("HeapAlloc after newBaseFrom:  %d bytes (delta +%d bytes, %.1fx source file size)",
		after.HeapAlloc, after.HeapAlloc-before.HeapAlloc, float64(after.HeapAlloc-before.HeapAlloc)/float64(len(src)))
}
