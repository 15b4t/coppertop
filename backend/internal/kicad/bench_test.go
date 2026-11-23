package kicad

import (
	"context"
	"os"
	"testing"
)

// BenchmarkParse and BenchmarkSerialize measure backend throughput against
// the real corpus (CLAUDE.md: "go test ./... -bench=. -benchmem"). This is
// the backend half of the performance acceptance gates
// (docs/history/plan/phase_01.md §10.3); the client-side render/interaction gates in
// that section need a real browser and reference hardware this sandboxed
// environment doesn't have -- see the final status report for what's
// actually measured versus provisional.
func benchmarkParse(b *testing.B, filename string) {
	src, err := os.ReadFile("../../testdata/boards/" + filename)
	if err != nil {
		b.Skipf("corpus file %s not present: %v", filename, err)
	}
	s := string(src)
	b.SetBytes(int64(len(s)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		if _, err := ParseAsPCB(context.Background(), s); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParseSmall(b *testing.B)  { benchmarkParse(b, "small.kicad_pcb") }
func BenchmarkParseMedium(b *testing.B) { benchmarkParse(b, "medium.kicad_pcb") }
func BenchmarkParseLarge(b *testing.B)  { benchmarkParse(b, "large.kicad_pcb") }

func benchmarkSerialize(b *testing.B, filename string) {
	src, err := os.ReadFile("../../testdata/boards/" + filename)
	if err != nil {
		b.Skipf("corpus file %s not present: %v", filename, err)
	}
	doc, err := ParseAsPCB(context.Background(), string(src))
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(src)))
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		Serialize(doc)
	}
}

func BenchmarkSerializeSmall(b *testing.B)  { benchmarkSerialize(b, "small.kicad_pcb") }
func BenchmarkSerializeMedium(b *testing.B) { benchmarkSerialize(b, "medium.kicad_pcb") }
func BenchmarkSerializeLarge(b *testing.B)  { benchmarkSerialize(b, "large.kicad_pcb") }
