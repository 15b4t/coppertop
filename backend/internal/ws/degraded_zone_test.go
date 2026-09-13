package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// newDegradedZoneTestServer is the same wiring as newRouterTestServerWithBoard
// (router_test.go), but also returns the pool and projectID so this file's
// test can read back the real session_commands row CREATE_ZONE wrote (Fix 3,
// ISS-02) -- the shared helper doesn't expose either, and changing its
// signature would touch every other test in this package for no reason.
func newDegradedZoneTestServer(t *testing.T, pcbSource string) (*httptest.Server, *pgxpool.Pool, string) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed router test")
	}
	t.Setenv("DEV_API_KEY", "test-key")

	ctx := context.Background()
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)

	var projectID string
	err = pool.QueryRow(ctx, `
		INSERT INTO projects (name, source_uri, kicad_version, generator)
		VALUES ('router-test-degraded-zone', 'file:///dev/null', '20241229', 'pcbnew')
		RETURNING id
	`).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	doc, err := kicad.ParseAsPCB(ctx, pcbSource)
	if err != nil {
		t.Fatal(err)
	}
	sess := session.New("sess-1", projectID, doc)
	router := NewSessionRouter(sess, store.NewLeaseStore(pool), store.NewCommandLog(pool), 30*time.Second)

	hub := NewHub([]string{"http://allowed.example"}, router, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, projectID)
	}))
	t.Cleanup(srv.Close)
	return srv, pool, projectID
}

// TestCreateZoneDegradedSurfacesInAckAndLog is the end-to-end proof for Fix
// 3 (ISS-02): a CREATE_ZONE whose fill genuinely degraded (here, a same-net
// via too small for the configured thermal spoke count to fit around
// without overlapping -- the real, frequently-hit fallback documented in
// zonefill's fill_test.go and internal/session/create_zone_test.go) must
// surface degraded=true both in the ACK's parameters (an immediate client
// signal) AND in the persisted session_commands row's params_json (what
// cmd/server/manufacturing_readiness.go's gateDegradedZones actually reads,
// Fix 4) -- not just one or the other.
func TestCreateZoneDegradedSurfacesInAckAndLog(t *testing.T) {
	board := `(kicad_pcb
	(footprint "R1" (uuid "` + routerTestUUID + `") (at 30 30 90))
	(via (at 5 5) (size 0.45) (drill 0.2) (layers "F.Cu" "B.Cu") (net 1) (uuid "11111111-1111-4111-8111-111111111111"))
)`
	srv, pool, projectID := newDegradedZoneTestServer(t, board)

	conn := connectClient(t, srv)
	readFrame(t, conn) // LEASE
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_ZONE",
		"parameters": map[string]any{
			"layer": "F.Cu", "net": 1, "net_name": "GND",
			"outline": []map[string]any{
				{"x": 0.0, "y": 0.0}, {"x": 10.0, "y": 0.0}, {"x": 10.0, "y": 10.0}, {"x": 0.0, "y": 10.0},
			},
			// connect_pads_solid omitted (false) -> thermal relief attempted
			// on the via -> ThermalReliefHoles rejects 4 spokes of this
			// width around a 0.225mm-radius via -> degrades to a solid
			// clearance ring, which is exactly the disclosed, real
			// degradation this test targets.
			"clearance": 0.2, "min_thickness": 0.15, "thermal_gap": 0.2, "thermal_bridge_width": 0.4,
		},
	})
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_ZONE" {
		t.Fatalf("ack = %v, want type ACK action CREATE_ZONE", ack)
	}
	newUUID, _ := ack["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
	ackParams, _ := ack["parameters"].(map[string]any)
	if degraded, _ := ackParams["degraded"].(bool); !degraded {
		t.Fatalf("ACK parameters = %v, want a degraded:true field", ack["parameters"])
	}

	log := store.NewCommandLog(pool)
	rows, err := log.Fetch(context.Background(), projectID)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	var found store.LoggedCommand
	foundOK := false
	for i := range rows {
		if rows[i].Action == "CREATE_ZONE" && rows[i].TargetUUID == newUUID {
			found = rows[i]
			foundOK = true
		}
	}
	if !foundOK {
		t.Fatalf("no CREATE_ZONE row logged for target_uuid %s (rows: %+v)", newUUID, rows)
	}
	var loggedParams map[string]json.RawMessage
	if err := json.Unmarshal(found.Params, &loggedParams); err != nil {
		t.Fatalf("params_json is not valid JSON: %v", err)
	}
	degradedRaw, ok := loggedParams["degraded"]
	if !ok || strings.TrimSpace(string(degradedRaw)) != "true" {
		t.Fatalf("logged session_commands params_json = %s, want a degraded:true field", found.Params)
	}
	if _, ok := loggedParams["layer"]; !ok {
		t.Fatal("degraded-flag merge should not drop the original client fields (layer missing)")
	}
}
