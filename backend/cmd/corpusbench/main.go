// Command corpusbench sweeps the real board corpus
// (backend/testdata/boards/*.kicad_pcb) and records parse/serialize
// throughput, session memory footprint, and compaction cost as an
// append-only NDJSON log.
//
// This replaces the project's prior practice of hand-measuring one or two
// boards once and transcribing the number into a prose doc -- e.g. ISS-04's
// "~198MB steady state," ISS-03's "184ms at 50k commands," ISS-06's
// "373ms/483MB" (tmp/planning/track4_2_rematerialize_benchmark.md) were all
// real measurements, but none were repeatable, recorded, or run against
// more than one or two of the corpus's 31 real boards.
//
// Deliberately not part of `make verify`: this characterizes performance
// (slow -- an 85MB board parsed several times, 2000 create/delete cycles
// per board for the compaction measurement), it does not gate correctness.
// Run explicitly from backend/:
//
//	go run ./cmd/corpusbench
//
// Results append to bench_results/corpus_bench.ndjson (git-tracked, unlike
// the corpus itself -- see backend/testdata/boards/README.md -- so the
// numbers accumulate real history across commits even though the input
// files that produced them don't).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
)

// record is one line of the NDJSON output: one metric, for one board, at
// one git commit.
type record struct {
	Timestamp  string  `json:"timestamp"`
	GitCommit  string  `json:"git_commit"`
	Metric     string  `json:"metric"`
	Board      string  `json:"board,omitempty"`
	BoardBytes int64   `json:"board_bytes,omitempty"`
	Value      float64 `json:"value"`
	Unit       string  `json:"unit"`
	N          int     `json:"n,omitempty"`
	Note       string  `json:"note,omitempty"`
}

func main() {
	corpusDir := flag.String("corpus", "testdata/boards", "directory of .kicad_pcb corpus files")
	outPath := flag.String("out", "bench_results/corpus_bench.ndjson", "NDJSON file to append results to")
	flag.Parse()

	commit := gitCommit()
	files, err := corpusFiles(*corpusDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusbench:", err)
		os.Exit(1)
	}
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "corpusbench: no .kicad_pcb files found in", *corpusDir)
		os.Exit(1)
	}

	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "corpusbench:", err)
		os.Exit(1)
	}
	out, err := os.OpenFile(*outPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, "corpusbench:", err)
		os.Exit(1)
	}
	defer func() { _ = out.Close() }()

	enc := json.NewEncoder(out)
	emit := func(r record) {
		r.Timestamp = time.Now().UTC().Format(time.RFC3339)
		r.GitCommit = commit
		if err := enc.Encode(r); err != nil {
			fmt.Fprintln(os.Stderr, "corpusbench: write:", err)
		}
	}

	for _, path := range files {
		name := filepath.Base(path)
		fmt.Println("==>", name)
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, "  skip:", err)
			continue
		}
		src := string(raw)
		boardBytes := int64(len(raw))

		runParseSerialize(name, boardBytes, src, emit)
		runMemoryFootprint(name, boardBytes, src, emit)
		runCompaction(name, boardBytes, src, emit)
	}

	fmt.Println("results appended to", *outPath)
}

func corpusFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".kicad_pcb") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	sort.Strings(out)
	return out, nil
}

func gitCommit() string {
	b, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(b))
}

// repeatsFor picks how many timed iterations to run for a board this size,
// keeping a full corpus sweep's wall time reasonable: the corpus spans
// 3.3KB to 84.8MB, a ~25,000x range, so a fixed iteration count is either
// too slow on the largest boards or too noisy on the smallest.
func repeatsFor(size int64) int {
	switch {
	case size > 20_000_000:
		return 2
	case size > 2_000_000:
		return 5
	default:
		return 15
	}
}

func median(xs []time.Duration) time.Duration {
	sorted := append([]time.Duration(nil), xs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	return sorted[len(sorted)/2]
}

func runParseSerialize(name string, boardBytes int64, src string, emit func(record)) {
	n := repeatsFor(boardBytes)

	parseTimes := make([]time.Duration, 0, n)
	var doc *kicad.Document
	for i := 0; i < n; i++ {
		start := time.Now()
		d, err := kicad.ParseAsPCB(context.Background(), src)
		elapsed := time.Since(start)
		if err != nil {
			fmt.Fprintln(os.Stderr, "  parse:", err)
			return
		}
		parseTimes = append(parseTimes, elapsed)
		doc = d
	}
	pt := median(parseTimes)
	emit(record{Metric: "parse_time_ns", Board: name, BoardBytes: boardBytes, Value: float64(pt.Nanoseconds()), Unit: "ns", N: n})
	emit(record{Metric: "parse_bytes_per_sec", Board: name, BoardBytes: boardBytes, Value: float64(boardBytes) / pt.Seconds(), Unit: "bytes/sec", N: n})
	emit(record{Metric: "node_count", Board: name, BoardBytes: boardBytes, Value: float64(doc.NumNodes()), Unit: "nodes"})

	serTimes := make([]time.Duration, 0, n)
	for i := 0; i < n; i++ {
		start := time.Now()
		_ = kicad.Serialize(doc)
		serTimes = append(serTimes, time.Since(start))
	}
	st := median(serTimes)
	emit(record{Metric: "serialize_time_ns", Board: name, BoardBytes: boardBytes, Value: float64(st.Nanoseconds()), Unit: "ns", N: n})
	emit(record{Metric: "serialize_bytes_per_sec", Board: name, BoardBytes: boardBytes, Value: float64(boardBytes) / st.Seconds(), Unit: "bytes/sec", N: n})
}

// runMemoryFootprint measures resident heap growth from each of the three
// steps session.New performs (Parse, BuildFullIndex, BuildNetTable)
// separately, not just their sum. ISS-20 flagged the UUID->node index
// specifically as unmeasured (estimated 350-450MB) and conflated with the
// architecture review's own ~198MB whole-session figure; separating the
// three answers that directly instead of guessing which part of the total
// each accounts for.
func runMemoryFootprint(name string, boardBytes int64, src string, emit func(record)) {
	runtime.GC()
	var m0, m1, m2, m3 runtime.MemStats

	runtime.ReadMemStats(&m0)
	doc, err := kicad.ParseAsPCB(context.Background(), src)
	if err != nil {
		fmt.Fprintln(os.Stderr, "  memory/parse:", err)
		return
	}
	runtime.GC()
	runtime.ReadMemStats(&m1)

	idx := kicad.BuildFullIndex(doc.Root())
	runtime.GC()
	runtime.ReadMemStats(&m2)

	nt := kicad.BuildNetTable(doc.Root())
	runtime.GC()
	runtime.ReadMemStats(&m3)

	parseBytes := heapDelta(m0, m1)
	indexBytes := heapDelta(m1, m2)
	nettableBytes := heapDelta(m2, m3)
	total := parseBytes + indexBytes + nettableBytes

	emit(record{Metric: "parse_resident_bytes", Board: name, BoardBytes: boardBytes, Value: float64(parseBytes), Unit: "bytes"})
	emit(record{Metric: "index_resident_bytes", Board: name, BoardBytes: boardBytes, Value: float64(indexBytes), Unit: "bytes", Note: fmt.Sprintf("%d entries", len(idx))})
	emit(record{Metric: "nettable_resident_bytes", Board: name, BoardBytes: boardBytes, Value: float64(nettableBytes), Unit: "bytes"})
	emit(record{Metric: "session_resident_bytes_total", Board: name, BoardBytes: boardBytes, Value: float64(total), Unit: "bytes"})
	emit(record{Metric: "session_resident_bytes_per_source_byte", Board: name, BoardBytes: boardBytes, Value: float64(total) / float64(boardBytes), Unit: "ratio"})

	runtime.KeepAlive(doc)
	runtime.KeepAlive(idx)
	runtime.KeepAlive(nt)
}

func heapDelta(before, after runtime.MemStats) int64 {
	if after.HeapAlloc < before.HeapAlloc {
		return 0
	}
	return int64(after.HeapAlloc - before.HeapAlloc)
}

// runCompaction reproduces internal/session/compact_bench_test.go's own
// scenario (2000 create/delete via cycles, then Compact) on every corpus
// board instead of just large.kicad_pcb, so the "373ms/483MB on the
// largest board" figure gets neighbors across the size range instead of
// standing alone.
func runCompaction(name string, boardBytes int64, src string, emit func(record)) {
	doc, err := kicad.ParseAsPCB(context.Background(), src)
	if err != nil {
		fmt.Fprintln(os.Stderr, "  compaction/parse:", err)
		return
	}
	s := session.New("corpusbench", "corpusbench", doc)
	startNodes := s.Doc.NumNodes()

	const cycles = 2000
	for i := 0; i < cycles; i++ {
		id := session.NewUUID()
		if err := s.CreateVia(id, session.CreateViaParams{
			X: 1, Y: 2, Size: 0.6, Drill: 0.3, Layer1: "F.Cu", Layer2: "B.Cu", Net: 1,
		}); err != nil {
			fmt.Fprintln(os.Stderr, "  compaction/create:", err)
			return
		}
		if err := s.DeleteObject(id); err != nil {
			fmt.Fprintln(os.Stderr, "  compaction/delete:", err)
			return
		}
	}
	dirtyNodes := s.Doc.NumNodes()

	start := time.Now()
	if err := s.Compact(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "  compaction/compact:", err)
		return
	}
	elapsed := time.Since(start)

	emit(record{
		Metric: "compact_time_ns", Board: name, BoardBytes: boardBytes,
		Value: float64(elapsed.Nanoseconds()), Unit: "ns",
		Note: fmt.Sprintf("%d cycles, %d->%d->%d nodes", cycles, startNodes, dirtyNodes, s.Doc.NumNodes()),
	})
	emit(record{
		Metric: "compact_nodes_reclaimed", Board: name, BoardBytes: boardBytes,
		Value: float64(dirtyNodes - s.Doc.NumNodes()), Unit: "nodes",
	})
}
