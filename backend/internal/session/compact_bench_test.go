package session

import (
	"context"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// BenchmarkCompactOnLargeBoard is compact_test.go's TestCompactReclaimsDeadNodes
// scenario run against the corpus's largest board instead of medium.kicad_pcb,
// to get the real, worst-case Compact cost and node-reclamation numbers
// cited in compact.go's and internal/ws/router.go's own doc comments (373ms/
// ~483MB/604,586 allocs is internal/overlay/rematerialize_bench_test.go's
// number for one serialize+reparse on this same board; Compact does exactly
// that sequence).
//
// A Benchmark, not a Test, on purpose: this board is ~56MB/~5.9M nodes, too
// slow to run on every default `go test ./...` invocation (the same reason
// arena_test.go's TestCorpusMemoryFootprint and
// internal/overlay/rematerialize_bench_test.go's own large-board coverage
// use this same file-size split). Run explicitly:
//
//	go test ./internal/session/... -run=^$ -bench=CompactOnLargeBoard -benchtime=3x -v
func BenchmarkCompactOnLargeBoard(b *testing.B) {
	raw, err := os.ReadFile("../../testdata/boards/large.kicad_pcb")
	if err != nil {
		b.Skipf("corpus board not available: %v", err)
	}
	doc, err := kicad.ParseAsPCB(context.Background(), string(raw))
	if err != nil {
		b.Fatalf("Parse: %v", err)
	}
	s := New("bench-compact-large", "bench-compact-large", doc)
	startNodes := s.Doc.NumNodes()

	const cycles = 2000
	for i := 0; i < cycles; i++ {
		id := NewUUID()
		if err := s.CreateVia(id, CreateViaParams{
			X: 1, Y: 2, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1,
		}); err != nil {
			b.Fatalf("CreateVia cycle %d: %v", i, err)
		}
		if err := s.DeleteObject(id); err != nil {
			b.Fatalf("DeleteObject cycle %d: %v", i, err)
		}
	}
	dirtyNodes := s.Doc.NumNodes()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := s.Compact(context.Background()); err != nil {
			b.Fatalf("Compact: %v", err)
		}
	}
	b.StopTimer()

	b.Logf("large.kicad_pcb (%d source bytes): start=%d nodes, +%d create/delete cycles -> %d nodes before first compact, %d nodes after (reclaimed %d)",
		len(raw), startNodes, cycles, dirtyNodes, s.Doc.NumNodes(), dirtyNodes-s.Doc.NumNodes())
}
