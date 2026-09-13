// Command spiketier2 is throwaway measurement scaffolding for the Phase 2
// tier-2 latency spike (docs/plan/phase_02.md §2.4, docs/plan/phase_07.md's
// RK-3/obstacle-index open questions, both resolved by this spike's report).
// It is NOT a feature: it exists only to produce the real,
// measured round-trip numbers docs/spikes/phase02_tier2_latency_spike.md
// reports, against the real backend, real WS protocol, and the real `large`
// corpus board. It is safe to delete once that report is written and
// reviewed; nothing else in the codebase depends on it.
//
// It deliberately does not modify internal/ws, internal/session, or
// internal/kicad -- it is an ordinary HTTP+WS client of the existing,
// unmodified protocol (see docs/architecture/session-and-protocol.md),
// reusing
// internal/ws's and internal/view's already-exported wire types rather than
// adding a new server-side query path. Three request shapes are measured,
// all through the real, already-shipped protocol:
//
//   - M1 "no_write_lease": a second, read-only connection's mutation attempt
//     is rejected before the session mutex ever touches the AST/index --
//     the cheapest possible real round trip through this protocol, a floor
//     on pure transport+dispatch cost.
//   - M2 "unknown_target": the write-holding connection's mutation targets a
//     UUID absent from the session's index -- this exercises the same
//     O(1) UUID index lookup (see docs/architecture/session-and-protocol.md's
//     "The object model: UUID is identity, `ref` is a label") a real
//     future clearance query would need, with no Postgres write on the
//     rejection path. This is the primary proxy for "a clearance-query-
//     shaped request/response pair" the spike report is built on.
//   - M3 "full_move": an ordinary, valid MOVE_COMPONENT against a real
//     footprint UUID -- the full mutation-application path (validate,
//     patch, doc_version++, append to session_commands in Postgres, ACK),
//     for context on what the existing protocol's heaviest small command
//     costs today, not itself claimed as a query proxy.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/15b4t/pcb_design_ai/backend/internal/view"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

func main() {
	server := flag.String("server", "http://127.0.0.1:8091", "backend base URL")
	board := flag.String("board", "testdata/boards/large.kicad_pcb", "path to the .kicad_pcb to upload")
	outDir := flag.String("out", ".", "directory to write bboxes.json and summary.json into")
	samples := flag.Int("samples", 600, "round-trip samples to collect per phase")
	paceMs := flag.Int("pace_ms", 60, "sleep between round trips, ms (stays under the 20/sec/connection WS mutation rate limit -- 1000/20=50ms floor)")
	flag.Parse()

	if err := run(*server, *board, *outDir, *samples, *paceMs); err != nil {
		log.Fatalf("spiketier2: %v", err)
	}
}

func run(server, boardPath, outDir string, samples, paceMs int) error {
	origin := "http://spike.local" // must be in WS_ALLOWED_ORIGINS for this run

	email := "spike-" + randHex(8) + "@example.com"
	const password = "correcthorsebatterystaple123"
	if err := httpSignup(server, email, password); err != nil {
		return fmt.Errorf("signup: %w", err)
	}
	token, err := httpLogin(server, email, password)
	if err != nil {
		return fmt.Errorf("login: %w", err)
	}
	boardBytes, err := os.ReadFile(boardPath)
	if err != nil {
		return fmt.Errorf("reading board: %w", err)
	}
	projectID, err := httpUpload(server, token, boardBytes)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	log.Printf("uploaded %s (%d bytes) as project %s", boardPath, len(boardBytes), projectID)

	wsBase := strings.Replace(server, "http://", "ws://", 1)
	wsBase = strings.Replace(wsBase, "https://", "wss://", 1)
	wsURL := fmt.Sprintf("%s/ws/projects/%s?session_token=%s", wsBase, projectID, url.QueryEscape(token))

	// Primary connection: first to attach, so it holds the write lease.
	writeConn, err := dialWS(wsURL, origin)
	if err != nil {
		return fmt.Errorf("dial write conn: %w", err)
	}
	defer func() { _ = writeConn.Close() }()

	meta, err := drainBoardLoad(writeConn)
	if err != nil {
		return fmt.Errorf("draining write conn board load: %w", err)
	}
	if !meta.WriteAccess {
		return fmt.Errorf("primary connection did not get write access -- unexpected")
	}
	log.Printf("BOARD_LOAD_META: doc_version=%d footprints=%d buffers=%d",
		meta.DocVersion, len(meta.Footprints), len(meta.Buffers))

	if err := writeBBoxes(filepath.Join(outDir, "bboxes.json"), meta.Footprints); err != nil {
		return fmt.Errorf("writing bboxes.json: %w", err)
	}

	if len(meta.Footprints) == 0 {
		return fmt.Errorf("board has no footprints -- cannot pick a target for M3")
	}
	target := meta.Footprints[0]

	pace := time.Duration(paceMs) * time.Millisecond

	// The second, read-only connection must attach *now*, while the write
	// lease is still fresh (30s TTL, no
	// heartbeat-renewal path exists anywhere in this codebase yet -- a real,
	// pre-existing gap this harness ran into and works around rather than
	// fixes, since internal/ws/internal/store are out of this spike's scope).
	// M2/M3 below each take tens of seconds at a paced rate, so if this dial
	// happened after them, the lease would already be expired and Acquire
	// would wrongly hand this "read-only" connection write access.
	readConn, err := dialWS(wsURL, origin)
	if err != nil {
		return fmt.Errorf("dial read conn: %w", err)
	}
	defer func() { _ = readConn.Close() }()
	roMeta, err := drainBoardLoad(readConn)
	if err != nil {
		return fmt.Errorf("draining read conn board load: %w", err)
	}
	if roMeta.WriteAccess {
		return fmt.Errorf("second connection unexpectedly got write access")
	}

	// --- M1: no_write_lease NACK round trip (second, read-only connection) ---
	log.Printf("M1 (no_write_lease NACK, %d samples, pace=%s)...", samples, pace)
	m1, err := measureRoundTrips(readConn, samples, pace, func(seq uint64) ws.Envelope {
		return ws.Envelope{
			Seq:        seq,
			DocVersion: 0,
			Action:     ws.ActionMoveComponent,
			TargetUUID: target.UUID,
			Parameters: mustRaw(ws.MoveComponentParams{X: target.Pos[0], Y: target.Pos[1]}),
		}
	}, expectNackReason(ws.NackNoWriteLease))
	if err != nil {
		return fmt.Errorf("M1: %w", err)
	}

	// --- M2: unknown_target NACK round trip (primary proxy) ---
	log.Printf("M2 (unknown_target NACK, %d samples, pace=%s)...", samples, pace)
	m2, err := measureRoundTrips(writeConn, samples, pace, func(seq uint64) ws.Envelope {
		return ws.Envelope{
			Seq:        seq,
			DocVersion: meta.DocVersion, // never advances on the reject path
			Action:     ws.ActionMoveComponent,
			TargetUUID: "00000000-0000-0000-0000-000000000000",
			Parameters: mustRaw(ws.MoveComponentParams{X: target.Pos[0], Y: target.Pos[1]}),
		}
	}, expectNackReason(ws.NackUnknownTarget))
	if err != nil {
		return fmt.Errorf("M2: %w", err)
	}

	// --- M3: full valid MOVE_COMPONENT round trip (context, not a proxy) ---
	log.Printf("M3 (full valid MOVE_COMPONENT, %d samples, pace=%s)...", samples, pace)
	docVersion := meta.DocVersion
	m3, err := measureRoundTrips(writeConn, samples, pace, func(seq uint64) ws.Envelope {
		return ws.Envelope{
			Seq:        seq,
			DocVersion: docVersion,
			Action:     ws.ActionMoveComponent,
			TargetUUID: target.UUID,
			Parameters: mustRaw(ws.MoveComponentParams{X: target.Pos[0], Y: target.Pos[1]}),
		}
	}, func(raw []byte) (bool, error) {
		var probe struct {
			Type       string `json:"type"`
			DocVersion uint64 `json:"doc_version"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil {
			return false, err
		}
		if probe.Type != "ACK" {
			return false, fmt.Errorf("M3: expected ACK, got %s: %s", probe.Type, raw)
		}
		docVersion = probe.DocVersion
		return true, nil
	})
	if err != nil {
		return fmt.Errorf("M3: %w", err)
	}

	summary := map[string]any{
		"board":                     boardPath,
		"board_bytes":               len(boardBytes),
		"footprint_count":           len(meta.Footprints),
		"samples_per_phase":         samples,
		"pace_ms":                   paceMs,
		"m1_no_write_lease_nack_ms": statsOf(m1),
		"m2_unknown_target_nack_ms": statsOf(m2),
		"m3_full_move_roundtrip_ms": statsOf(m3),
	}
	b, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "summary.json"), b, 0o644); err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func expectNackReason(want ws.NackReason) func([]byte) (bool, error) {
	return func(raw []byte) (bool, error) {
		var probe struct {
			Type   string        `json:"type"`
			Reason ws.NackReason `json:"reason"`
		}
		if err := json.Unmarshal(raw, &probe); err != nil {
			return false, err
		}
		if probe.Type != "NACK" || probe.Reason != want {
			return false, fmt.Errorf("expected NACK{%s}, got %s: %s", want, probe.Type, raw)
		}
		return true, nil
	}
}

// measureRoundTrips sends samples envelopes one at a time (no pipelining --
// this measures real round-trip latency, matching how a per-pointer-move
// query would actually be issued), pacing pace between the reply and the
// next send to stay under the existing 20/sec/connection WS mutation rate
// limit (see docs/architecture/storage-and-revisions.md's "Per-account
// storage accounting is a deliberate over-count, not a bug"). build
// constructs the envelope
// for a given seq; check validates the reply's shape and returns an error if
// it wasn't the expected one (a bug in this harness, not a latency data
// point).
func measureRoundTrips(conn *websocket.Conn, samples int, pace time.Duration, build func(seq uint64) ws.Envelope, check func([]byte) (bool, error)) ([]time.Duration, error) {
	out := make([]time.Duration, 0, samples)
	var seq uint64 = 1_000_000 // well above anything else sent on this connection so far
	for i := 0; i < samples; i++ {
		env := build(seq)
		b, err := json.Marshal(env)
		if err != nil {
			return nil, err
		}
		start := time.Now()
		if err := conn.WriteMessage(websocket.TextMessage, b); err != nil {
			return nil, fmt.Errorf("write: %w", err)
		}
		_, reply, err := conn.ReadMessage()
		if err != nil {
			return nil, fmt.Errorf("read: %w", err)
		}
		elapsed := time.Since(start)
		if ok, err := check(reply); !ok {
			return nil, err
		}
		out = append(out, elapsed)
		seq++
		time.Sleep(pace)
	}
	return out, nil
}

type stats struct {
	N      int     `json:"n"`
	MinMs  float64 `json:"min_ms"`
	P50Ms  float64 `json:"p50_ms"`
	P90Ms  float64 `json:"p90_ms"`
	P99Ms  float64 `json:"p99_ms"`
	MaxMs  float64 `json:"max_ms"`
	MeanMs float64 `json:"mean_ms"`
}

func statsOf(d []time.Duration) stats {
	if len(d) == 0 {
		return stats{}
	}
	sorted := make([]time.Duration, len(d))
	copy(sorted, d)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p*float64(len(sorted)))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sorted) {
			idx = len(sorted) - 1
		}
		return float64(sorted[idx]) / float64(time.Millisecond)
	}
	var sum time.Duration
	for _, v := range sorted {
		sum += v
	}
	return stats{
		N:      len(sorted),
		MinMs:  float64(sorted[0]) / float64(time.Millisecond),
		P50Ms:  pct(0.50),
		P90Ms:  pct(0.90),
		P99Ms:  pct(0.99),
		MaxMs:  float64(sorted[len(sorted)-1]) / float64(time.Millisecond),
		MeanMs: float64(sum) / float64(len(sorted)) / float64(time.Millisecond),
	}
}

func dialWS(wsURL, origin string) (*websocket.Conn, error) {
	header := http.Header{}
	header.Set("Origin", origin)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, header)
	return conn, err
}

// drainBoardLoad reads frames from conn until BOARD_LOAD_END (LEASE, then
// BOARD_LOAD_META, then N binary buffers, then BOARD_LOAD_END), returning
// the decoded meta frame.
func drainBoardLoad(conn *websocket.Conn) (view.BoardLoadMeta, error) {
	var meta view.BoardLoadMeta
	var binBytes int
	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			return meta, err
		}
		if msgType == websocket.BinaryMessage {
			binBytes += len(payload)
			continue
		}
		var probe struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(payload, &probe); err != nil {
			return meta, fmt.Errorf("decoding frame: %w", err)
		}
		switch probe.Type {
		case "LEASE":
			// nothing needed beyond what BOARD_LOAD_META.write_access already tells us
		case "BOARD_LOAD_META":
			if err := json.Unmarshal(payload, &meta); err != nil {
				return meta, fmt.Errorf("decoding BOARD_LOAD_META: %w", err)
			}
		case "BOARD_LOAD_END":
			log.Printf("drained BOARD_LOAD: %d binary bytes", binBytes)
			return meta, nil
		default:
			return meta, fmt.Errorf("unexpected frame during board load: %s", probe.Type)
		}
	}
}

func writeBBoxes(path string, footprints []view.FootprintMeta) error {
	type entry struct {
		UUID string     `json:"uuid"`
		BBox [4]float64 `json:"bbox"`
		// Layer feeds hittest.ts's layerOrder tie-break; 1 for F.Cu-side, 0
		// otherwise, matching the ordering direction (top-most wins), not a
		// literal KiCad layer index -- good enough for this benchmark, which
		// only exercises the grid bucket/candidate-scan cost, not real
		// tie-break correctness.
		LayerOrder int `json:"layer_order"`
	}
	out := make([]entry, 0, len(footprints))
	for _, fp := range footprints {
		lo := 0
		if fp.Layer == "F.Cu" {
			lo = 1
		}
		out = append(out, entry{UUID: fp.UUID, BBox: fp.BBox, LayerOrder: lo})
	}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func mustRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func randHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}

func httpSignup(server, email, password string) error {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	resp, err := http.Post(server+"/api/auth/signup", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("status %d: %s", resp.StatusCode, b)
	}
	return nil
}

func httpLogin(server, email, password string) (string, error) {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	resp, err := http.Post(server+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("status %d: %s", resp.StatusCode, b)
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Token, nil
}

func httpUpload(server, token string, board []byte) (string, error) {
	req, err := http.NewRequest(http.MethodPost, server+"/api/projects", bytes.NewReader(board))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("status %d: %s", resp.StatusCode, b)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.ID, nil
}
