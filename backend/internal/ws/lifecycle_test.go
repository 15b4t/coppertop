package ws

import (
	"testing"
)

func createTraceEnvelope(seq, docVersion int) map[string]any {
	return map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "CREATE_TRACE",
		"parameters": map[string]any{
			"start_x": 1.0, "start_y": 2.0, "end_x": 3.0, "end_y": 4.0,
			"width": 0.25, "layer": "F.Cu", "net": 1,
		},
	}
}

func createViaEnvelope(seq, docVersion int) map[string]any {
	return map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "CREATE_VIA",
		"parameters": map[string]any{
			"x": 5.0, "y": 6.0, "size": 0.6, "drill": 0.3,
			"layer1": "F.Cu", "layer2": "B.Cu", "net": 1,
		},
	}
}

// TestCreateTraceEndToEnd exercises the object lifecycle protocol's
// (docs/architecture/session-and-protocol.md) core new mechanism
// over a real WS connection: the request carries no target_uuid (the
// client doesn't know it yet), the server assigns one and reports it back
// in ACK, and an observer's PATCH carries that same UUID.
func TestCreateTraceEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)

	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader) // LEASE
	drainBoardLoad(t, reader)

	sendEnvelope(t, writer, createTraceEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_TRACE" {
		t.Fatalf("ack = %v, want type ACK action CREATE_TRACE", ack)
	}
	newUUID, _ := ack["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
	if got := ack["doc_version"]; got != float64(1) {
		t.Errorf("doc_version = %v, want 1", got)
	}

	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "CREATE_TRACE" {
		t.Fatalf("patch = %v, want type PATCH action CREATE_TRACE", patch)
	}
	if patch["target_uuid"] != newUUID {
		t.Errorf("patch target_uuid = %v, want %v (same as ACK)", patch["target_uuid"], newUUID)
	}
}

// testFootprintID is a real footprint seeded into the hosted library
// (backend/internal/footprintlib/seed/Resistor_SMD.pretty/
// R_0805_2012Metric.kicad_mod) -- not a synthetic fixture.
const testFootprintID = "Resistor_SMD:R_0805_2012Metric"

func createFootprintEnvelope(seq, docVersion int) map[string]any {
	return map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "CREATE_FOOTPRINT",
		"parameters": map[string]any{
			"footprint_id": testFootprintID, "x": 50.0, "y": 60.0,
		},
	}
}

// TestCreateFootprintEndToEnd exercises S2-1's exit-gate action ("places a
// new footprint from the hosted library") over a real WS connection, same
// shape as TestCreateTraceEndToEnd: server-assigned identity in ACK,
// observer PATCH carrying the same UUID.
func TestCreateFootprintEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)

	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader) // LEASE
	drainBoardLoad(t, reader)

	sendEnvelope(t, writer, createFootprintEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_FOOTPRINT" {
		t.Fatalf("ack = %v, want type ACK action CREATE_FOOTPRINT", ack)
	}
	newUUID, _ := ack["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}

	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "CREATE_FOOTPRINT" {
		t.Fatalf("patch = %v, want type PATCH action CREATE_FOOTPRINT", patch)
	}
	if patch["target_uuid"] != newUUID {
		t.Errorf("patch target_uuid = %v, want %v (same as ACK)", patch["target_uuid"], newUUID)
	}
}

// TestCreateFootprintUnknownIDNacksInvalidParams confirms R-LIB-4's
// "missing-footprint state handled visibly" requirement holds over the
// wire, not just at the session layer -- a bad footprint_id gets a real
// NACK, never a silently-substituted or half-inserted footprint.
func TestCreateFootprintUnknownIDNacksInvalidParams(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn)
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_FOOTPRINT",
		"parameters": map[string]any{"footprint_id": "NoSuchLibrary:NoSuchFootprint", "x": 0.0, "y": 0.0},
	})
	nack := readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "invalid_params" {
		t.Fatalf("nack = %v, want type NACK reason invalid_params", nack)
	}
}

func createZoneEnvelope(seq, docVersion int) map[string]any {
	return map[string]any{
		"seq": seq, "doc_version": docVersion, "action": "CREATE_ZONE",
		"parameters": map[string]any{
			"layer": "F.Cu", "net": 0, "net_name": "",
			"outline": []map[string]any{
				{"x": 0.0, "y": 0.0}, {"x": 10.0, "y": 0.0}, {"x": 10.0, "y": 10.0}, {"x": 0.0, "y": 10.0},
			},
			"clearance": 0.2, "min_thickness": 0.1, "thermal_gap": 0.2, "thermal_bridge_width": 0.4,
		},
	}
}

// TestCreateZoneEndToEnd exercises CREATE_ZONE (OQ-3
// resolved) over a real WS connection, same shape as
// TestCreateTraceEndToEnd.
func TestCreateZoneEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)

	writer := connectClient(t, srv)
	readFrame(t, writer) // LEASE
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader) // LEASE
	drainBoardLoad(t, reader)

	sendEnvelope(t, writer, createZoneEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_ZONE" {
		t.Fatalf("ack = %v, want type ACK action CREATE_ZONE", ack)
	}
	newUUID, _ := ack["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}

	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "CREATE_ZONE" {
		t.Fatalf("patch = %v, want type PATCH action CREATE_ZONE", patch)
	}
	if patch["target_uuid"] != newUUID {
		t.Errorf("patch target_uuid = %v, want %v (same as ACK)", patch["target_uuid"], newUUID)
	}
}

// TestCreateGraphicEndToEnd exercises CREATE_GRAPHIC (board outline
// editing on Edge.Cuts uses this same action) over a real WS connection.
func TestCreateGraphicEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn)
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_GRAPHIC",
		"parameters": map[string]any{"start_x": 0.0, "start_y": 0.0, "end_x": 10.0, "end_y": 0.0, "width": 0.1, "layer": "Edge.Cuts"},
	})
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_GRAPHIC" {
		t.Fatalf("ack = %v, want type ACK action CREATE_GRAPHIC", ack)
	}
	if ack["target_uuid"] == "" || ack["target_uuid"] == nil {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
}

// TestCreateTextEndToEnd exercises CREATE_TEXT over a real WS connection.
func TestCreateTextEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn)
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_TEXT",
		"parameters": map[string]any{"text": "REV B", "x": 10.0, "y": 5.0, "layer": "F.SilkS", "height": 1.5, "thickness": 0.2},
	})
	ack := readFrame(t, conn)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_TEXT" {
		t.Fatalf("ack = %v, want type ACK action CREATE_TEXT", ack)
	}
	if ack["target_uuid"] == "" || ack["target_uuid"] == nil {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
}

func TestCreateViaEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)
	writer := connectClient(t, srv)
	readFrame(t, writer)
	drainBoardLoad(t, writer)

	sendEnvelope(t, writer, createViaEnvelope(1, 0))
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" || ack["action"] != "CREATE_VIA" {
		t.Fatalf("ack = %v, want type ACK action CREATE_VIA", ack)
	}
	if ack["target_uuid"] == "" || ack["target_uuid"] == nil {
		t.Fatal("ACK did not carry a server-assigned target_uuid")
	}
}

// TestCreateTraceThenUndoThenRedoOverTheWire exercises the full undo/redo
// cycle across the wire protocol: undoing a create reports as a
// DELETE_OBJECT (the node is gone), redoing it reports as CREATE_TRACE
// again with the original fields and the same UUID.
func TestCreateTraceThenUndoThenRedoOverTheWire(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn)
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, createTraceEnvelope(1, 0))
	createAck := readFrame(t, conn)
	newUUID, _ := createAck["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("create ACK missing target_uuid")
	}

	sendEnvelope(t, conn, map[string]any{"seq": 2, "doc_version": 1, "action": "UNDO", "parameters": map[string]any{}})
	undoAck := readFrame(t, conn)
	if undoAck["type"] != "ACK" || undoAck["action"] != "DELETE_OBJECT" {
		t.Fatalf("undo ack = %v, want type ACK action DELETE_OBJECT", undoAck)
	}
	if undoAck["target_uuid"] != newUUID {
		t.Errorf("undo ack target_uuid = %v, want %v", undoAck["target_uuid"], newUUID)
	}

	sendEnvelope(t, conn, map[string]any{"seq": 3, "doc_version": 2, "action": "REDO", "parameters": map[string]any{}})
	redoAck := readFrame(t, conn)
	if redoAck["type"] != "ACK" || redoAck["action"] != "CREATE_TRACE" {
		t.Fatalf("redo ack = %v, want type ACK action CREATE_TRACE", redoAck)
	}
	if redoAck["target_uuid"] != newUUID {
		t.Errorf("redo ack target_uuid = %v, want %v (same identity restored)", redoAck["target_uuid"], newUUID)
	}
}

// TestDeleteObjectEndToEnd confirms the generic delete path over the wire,
// targeting a footprint that already exists on load (routerTestUUID).
func TestDeleteObjectEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)
	writer := connectClient(t, srv)
	readFrame(t, writer)
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader)
	drainBoardLoad(t, reader)

	sendEnvelope(t, writer, map[string]any{
		"seq": 1, "doc_version": 0, "action": "DELETE_OBJECT", "target_uuid": routerTestUUID, "parameters": map[string]any{},
	})
	ack := readFrame(t, writer)
	if ack["type"] != "ACK" {
		t.Fatalf("ack = %v, want type ACK", ack)
	}

	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "DELETE_OBJECT" || patch["target_uuid"] != routerTestUUID {
		t.Fatalf("patch = %v, want type PATCH action DELETE_OBJECT target_uuid %s", patch, routerTestUUID)
	}
}

// TestEditObjectEndToEnd creates a trace, then edits its width over the
// wire, confirming the ACK reports the new width and an observer sees a
// matching PATCH.
func TestEditObjectEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)
	writer := connectClient(t, srv)
	readFrame(t, writer)
	drainBoardLoad(t, writer)

	reader := connectClient(t, srv)
	readFrame(t, reader)
	drainBoardLoad(t, reader)

	sendEnvelope(t, writer, createTraceEnvelope(1, 0))
	createAck := readFrame(t, writer)
	newUUID, _ := createAck["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("create ACK missing target_uuid")
	}
	readFrame(t, reader) // drain the CREATE_TRACE patch

	sendEnvelope(t, writer, map[string]any{
		"seq": 2, "doc_version": 1, "action": "EDIT_OBJECT",
		"target_uuid": newUUID, "parameters": map[string]any{"width": 0.5},
	})
	editAck := readFrame(t, writer)
	if editAck["type"] != "ACK" || editAck["action"] != "EDIT_OBJECT" {
		t.Fatalf("edit ack = %v, want type ACK action EDIT_OBJECT", editAck)
	}

	patch := readFrame(t, reader)
	if patch["type"] != "PATCH" || patch["action"] != "EDIT_OBJECT" || patch["target_uuid"] != newUUID {
		t.Fatalf("patch = %v, want type PATCH action EDIT_OBJECT target_uuid %s", patch, newUUID)
	}
}

// TestEditObjectTextFieldsEndToEnd is a regression test for a real gap this
// session found: ws.EditObjectParams originally mirrored only session.
// EditObjectParams's ORIGINAL (segment/via-only) field set, silently
// dropping Text/Height/Thickness/Clearance even after session.EditObject
// gained gr_line/gr_text/zone support -- every EDIT_OBJECT over the wire
// for those kinds NACK'd invalid_params (session/edit.go's gr_text case
// requires at least one of the three) despite the feature being fully
// built and tested one layer down. Exercises the exact path a browser
// client would use.
func TestEditObjectTextFieldsEndToEnd(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn)
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{
		"seq": 1, "doc_version": 0, "action": "CREATE_TEXT",
		"parameters": map[string]any{"text": "REV A", "x": 1.0, "y": 2.0, "layer": "F.SilkS", "height": 1.0, "thickness": 0.1},
	})
	createAck := readFrame(t, conn)
	newUUID, _ := createAck["target_uuid"].(string)
	if newUUID == "" {
		t.Fatal("create ACK missing target_uuid")
	}

	sendEnvelope(t, conn, map[string]any{
		"seq": 2, "doc_version": 1, "action": "EDIT_OBJECT",
		"target_uuid": newUUID,
		"parameters":  map[string]any{"text": "REV B", "height": 1.5, "thickness": 0.2},
	})
	editAck := readFrame(t, conn)
	if editAck["type"] != "ACK" || editAck["action"] != "EDIT_OBJECT" {
		t.Fatalf("edit ack = %v, want type ACK action EDIT_OBJECT (was this NACK'd? that's the regression)", editAck)
	}
	params, _ := editAck["parameters"].(map[string]any)
	if params["text"] != "REV B" {
		t.Errorf("ack parameters = %v, want text REV B", params)
	}
}

func TestDeleteObjectUnknownTargetNacks(t *testing.T) {
	srv := newRouterTestServer(t)
	conn := connectClient(t, srv)
	readFrame(t, conn)
	drainBoardLoad(t, conn)

	sendEnvelope(t, conn, map[string]any{
		"seq": 1, "doc_version": 0, "action": "DELETE_OBJECT",
		"target_uuid": "00000000-0000-0000-0000-000000000000", "parameters": map[string]any{},
	})
	nack := readFrame(t, conn)
	if nack["type"] != "NACK" || nack["reason"] != "unknown_target" {
		t.Fatalf("frame = %v, want type NACK reason unknown_target", nack)
	}
}
