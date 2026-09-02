package overlay_test

import (
	"context"
	"os"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/overlay"
)

// This file is Track 4.2's decision-support benchmark (tmp/planning/
// architecture_and_ai_feature_build_checklist.md Track 4, tmp/planning/
// track4_2_rematerialize_benchmark.md for the write-up these numbers feed):
// does "re-parse into a fresh *kicad.Document after every mutation" (the
// option that keeps every existing live-Doc reader in internal/session,
// internal/ws, and cmd/server working unchanged, per this session's own
// survey of that surface) cost too much to be viable for the create/
// delete-heavy AI-routing scenario Track 4 exists for? Kept, not deleted --
// real evidence, cheap to keep, same precedent as internal/kicad/
// overlayspike and cmd/spiketier2.
//
// Run: go test ./internal/overlay/... -bench=. -benchmem -run=^$

// BenchmarkTodayAppendTopLevel measures today's real per-mutation cost:
// appending one via directly onto the live in-memory arena
// (kicad.AppendTopLevel), the O(1) baseline every MOVE/CREATE/DELETE call
// pays today, with no re-parse involved.
func BenchmarkTodayAppendTopLevel(b *testing.B) {
	for _, board := range []string{"medium.kicad_pcb", "large.kicad_pcb"} {
		b.Run(board, func(b *testing.B) {
			src, err := os.ReadFile(boardsDir + "/" + board)
			if err != nil {
				b.Skipf("corpus board %s not present locally: %v", board, err)
			}
			doc, err := kicad.Parse(context.Background(), string(src))
			if err != nil {
				b.Fatalf("Parse(%s): %v", board, err)
			}
			root := doc.Root()
			style := kicad.DetectIdentityStyle(root)
			shape := kicad.DetectNodeShape(root)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				via := doc.NewVia(float64(i%100), float64(i%100), 0.6, 0.3, "F.Cu", "B.Cu", 1, "", false, kicad.NewUUID(), style, shape)
				kicad.AppendTopLevel(root, via)
			}
		})
	}
}

// BenchmarkRematerializePerMutation measures the cost Track 4.2's
// re-materialize option would pay for every single mutation: build a
// one-CreatedSubtree overlay over the ORIGINAL parsed base (held fixed
// across b.N iterations, so this measures per-mutation cost at a given
// document size, the same thing BenchmarkTodayAppendTopLevel measures --
// not cumulative growth across repeated mutations, which
// BenchmarkArenaGrowthVsRematerialize covers separately), serialize
// base+overlay to text, then re-parse that text into a fresh
// *kicad.Document -- what keeps s.Doc/s.Index live-read-compatible for
// every existing reader without rewriting each one, at the cost of a full
// document walk+re-parse per mutation.
func BenchmarkRematerializePerMutation(b *testing.B) {
	for _, board := range []string{"medium.kicad_pcb", "large.kicad_pcb"} {
		b.Run(board, func(b *testing.B) {
			src, err := os.ReadFile(boardsDir + "/" + board)
			if err != nil {
				b.Skipf("corpus board %s not present locally: %v", board, err)
			}
			doc, err := kicad.Parse(context.Background(), string(src))
			if err != nil {
				b.Fatalf("Parse(%s): %v", board, err)
			}
			root := doc.Root()
			base := overlay.Base{Root: root}
			style := kicad.DetectIdentityStyle(root)
			shape := kicad.DetectNodeShape(root)

			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				id := kicad.NewUUID()
				ov := overlay.Overlay{
					Creates: []overlay.CreatedSubtree{{
						Parent:           overlay.RootIdentity,
						SequencePosition: "0001",
						Build: func() kicad.Node {
							d := kicad.NewDocument()
							return d.NewVia(float64(i%100), float64(i%100), 0.6, 0.3, "F.Cu", "B.Cu", 1, "", false, id, style, shape)
						},
					}},
				}
				text := overlay.Serialize(base, ov)
				newDoc, err := kicad.Parse(context.Background(), text)
				if err != nil {
					b.Fatalf("re-parse failed: %v", err)
				}
				_ = newDoc
			}
		})
	}
}

// TestArenaGrowthVsRematerialize is the other half of the decision: does
// re-materializing actually fix the arena's own monotonic-growth problem
// (docs/architecture.md §2.4)? Simulates N create+delete cycles two ways
// on the same starting board and reports each approach's final
// Document.NumNodes() -- today's arena (kicad.AppendTopLevel +
// kicad.RemoveChild, no free list, per arena.go's own doc comment) versus
// re-materializing after every cycle (re-parse a fresh Document from
// overlay.Serialize(base, overlay-with-both-a-create-and-its-tombstone),
// which nets to zero live change each cycle).
func TestArenaGrowthVsRematerialize(t *testing.T) {
	const cycles = 2000
	src, err := os.ReadFile(boardsDir + "/medium.kicad_pcb")
	if err != nil {
		t.Skipf("medium.kicad_pcb not present locally: %v", err)
	}

	// Today: mutate one live arena in place, N create+delete cycles.
	todayDoc, err := kicad.Parse(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	startNodes := todayDoc.NumNodes()
	style := kicad.DetectIdentityStyle(todayDoc.Root())
	shape := kicad.DetectNodeShape(todayDoc.Root())
	for i := 0; i < cycles; i++ {
		via := todayDoc.NewVia(1, 2, 0.6, 0.3, "F.Cu", "B.Cu", 1, "", false, kicad.NewUUID(), style, shape)
		kicad.AppendTopLevel(todayDoc.Root(), via)
		if _, ok := kicad.RemoveChild(todayDoc.Root(), via); !ok {
			t.Fatal("RemoveChild did not find the just-appended via")
		}
	}
	todayFinalNodes := todayDoc.NumNodes()

	// Re-materialize: after every mutation, serialize+re-parse into a
	// fresh Document, discarding the old one -- this is what a real
	// Session would do under the re-materialize option. A create and its
	// matching delete are two separate mutations (two separate
	// serialize+re-parse round trips), same as a real session: Serialize's
	// own Tombstone check only applies to nodes already present in Base
	// (see writeNode), so a create can only be tombstoned once it has
	// actually round-tripped into a fresh Base -- matching how a real
	// Session's own create-then-delete would actually happen (the delete
	// targets a node the *previous* mutation's re-materialization already
	// made real).
	rematDoc, err := kicad.Parse(context.Background(), string(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	rematerialize := func(ov overlay.Overlay) {
		text := overlay.Serialize(overlay.Base{Root: rematDoc.Root()}, ov)
		newDoc, err := kicad.Parse(context.Background(), text)
		if err != nil {
			t.Fatalf("re-parse failed: %v", err)
		}
		rematDoc = newDoc
	}
	for i := 0; i < cycles; i++ {
		id := kicad.NewUUID()
		rematerialize(overlay.Overlay{
			Creates: []overlay.CreatedSubtree{{
				Parent:           overlay.RootIdentity,
				SequencePosition: "0001",
				Build: func() kicad.Node {
					d := kicad.NewDocument()
					return d.NewVia(1, 2, 0.6, 0.3, "F.Cu", "B.Cu", 1, "", false, id, style, shape)
				},
			}},
		})
		rematerialize(overlay.Overlay{
			Deletes: []overlay.Tombstone{{Target: overlay.NodeIdentity(id)}},
		})
	}
	rematFinalNodes := rematDoc.NumNodes()

	t.Logf("medium.kicad_pcb, %d create+delete cycles:", cycles)
	t.Logf("  start nodes:                    %d", startNodes)
	t.Logf("  today (live arena, no free list): %d nodes after (+%d, %.1f/cycle)",
		todayFinalNodes, todayFinalNodes-startNodes, float64(todayFinalNodes-startNodes)/float64(cycles))
	t.Logf("  re-materialize (fresh parse):    %d nodes after (+%d)", rematFinalNodes, rematFinalNodes-startNodes)

	if todayFinalNodes <= startNodes {
		t.Errorf("expected today's arena to grow monotonically (no free list) -- got %d final vs %d start", todayFinalNodes, startNodes)
	}
	if rematFinalNodes != startNodes {
		t.Errorf("expected re-materialize to net back to exactly the starting node count (net-zero live change) -- got %d vs start %d", rematFinalNodes, startNodes)
	}
}
