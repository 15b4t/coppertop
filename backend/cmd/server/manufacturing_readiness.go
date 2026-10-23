// Manufacturing pre-flight readiness aggregation (Track 2.4, tmp/planning/
// architecture_and_ai_feature_build_checklist.md). Deliberately does not
// reimplement DRC/ERC/sync-diff logic: every gate below calls the exact
// same batch.Sandbox operation or computeSyncDiff/view.ZoneFills function
// the existing DRC/ERC/sync-preview endpoints already use, just without
// writing a terminal HTTP response on a per-gate failure -- this endpoint's
// whole point is to report all five gates in one response even when some
// are "unknown" (no schematic yet, batch tooling unavailable) rather than
// failing the entire request because one gate couldn't run.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/netlist"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
	"github.com/15b4t/pcb_design_ai/backend/internal/ws"
)

// gateResult is one pre-flight gate's outcome. Status is one of "pass",
// "fail", or "unknown" -- "unknown" covers both "batch tooling unavailable"
// and "this gate needs a schematic that doesn't exist yet." Never silently
// reported as "pass": the frontend's own bare "—" (not-yet-checked) is a
// separate, client-side-only state this response never produces on its own
// (this handler always actually runs the checks when called).
type gateResult struct {
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// readinessResponse is GET /api/projects/{id}/manufacturing/readiness's
// full body: one gateResult per row ManufacturingScreen.tsx's own
// pre-flight list already shows.
type readinessResponse struct {
	DRCClean           gateResult `json:"drc_clean"`
	ERCClean           gateResult `json:"erc_clean"`
	FootprintsAssigned gateResult `json:"footprints_assigned"`
	ZonesFilled        gateResult `json:"zones_filled"`
	ZonesDegraded      gateResult `json:"zones_degraded"`
	SchematicPCBInSync gateResult `json:"schematic_pcb_in_sync"`
}

// handleManufacturingReadiness runs all five pre-flight gates against a
// project's current live state and returns them in one response. Not
// automatic on every Manufacturing screen open (a DRC run isn't free) --
// the frontend calls this only from an explicit "Run checks" action.
func handleManufacturingReadiness(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := authSvc.FromRequest(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		projectID := r.PathValue("id")
		if !authSvc.Owns(r.Context(), accountID, projectID) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !limits.allowBatch(accountID) {
			writeError(w, http.StatusTooManyRequests, "RATE_LIMITED")
			return
		}

		ctx := r.Context()

		var pcbVersionStr string
		if err := pool.QueryRow(ctx, `SELECT kicad_version FROM projects WHERE id = $1`, projectID).Scan(&pcbVersionStr); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		pcbVersion, err := strconv.Atoi(pcbVersionStr)
		if err != nil {
			log.Printf("manufacturing readiness: parsing kicad_version %q: %v", pcbVersionStr, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		pcbRouter, err := reg.routerFor(ctx, projectID)
		if err != nil {
			log.Printf("manufacturing readiness: loading board for project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		resp := readinessResponse{
			DRCClean:      gateRunDRC(ctx, sandbox, pcbRouter, pcbVersion),
			ZonesFilled:   gateZonesFilled(pcbRouter),
			ZonesDegraded: gateDegradedZones(ctx, pool, projectID, pcbRouter),
		}

		var schVersionStr *string
		if err := pool.QueryRow(ctx, `SELECT sch_kicad_version FROM projects WHERE id = $1`, projectID).Scan(&schVersionStr); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if schVersionStr == nil || *schVersionStr == "" {
			noSchematic := gateResult{Status: "unknown", Detail: "no schematic uploaded yet"}
			resp.ERCClean = noSchematic
			resp.FootprintsAssigned = noSchematic
			resp.SchematicPCBInSync = noSchematic
			writeJSON(w, http.StatusOK, resp)
			return
		}
		schVersion, err := strconv.Atoi(*schVersionStr)
		if err != nil {
			log.Printf("manufacturing readiness: parsing sch_kicad_version %q: %v", *schVersionStr, err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		schRouter, err := schRegistry.routerFor(ctx, projectID)
		if err != nil {
			log.Printf("manufacturing readiness: loading schematic for project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		resp.ERCClean = gateRunERC(ctx, sandbox, schRouter, schVersion)

		nl, netErr := gateRunNetlist(ctx, sandbox, schRouter, schVersion)
		if netErr != nil {
			unknown := gateResult{Status: "unknown", Detail: netErr.Error()}
			resp.FootprintsAssigned = unknown
			resp.SchematicPCBInSync = unknown
		} else {
			resp.FootprintsAssigned = gateFootprintsAssigned(nl)
			boardRefs := boardFootprintRefs(pcbRouter.Session().Doc)
			lib, _ := loadedFootprintLibrary() // nil lib is fine -- computeSyncDiff already handles it
			resp.SchematicPCBInSync = gateSyncStatus(computeSyncDiff(nl.Components, boardRefs, lib))
		}

		writeJSON(w, http.StatusOK, resp)
	}
}

func gateRunDRC(ctx context.Context, sandbox *batch.Sandbox, pcbRouter *ws.SessionRouter, fileFormatVersion int) gateResult {
	if sandbox == nil {
		return gateResult{Status: "unknown", Detail: "batch tooling unavailable"}
	}
	serialized, _ := pcbRouter.Session().Snapshot()
	result, err := sandbox.Run(ctx, batch.Request{
		Operation:         batch.OpDRC,
		InputFilename:     "board.kicad_pcb",
		Input:             []byte(serialized),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		return gateResult{Status: "unknown", Detail: "DRC unavailable: " + err.Error()}
	}
	if result.TimedOut {
		return gateResult{Status: "unknown", Detail: "DRC run timed out"}
	}
	if result.ExitCode != 0 {
		return gateResult{Status: "unknown", Detail: fmt.Sprintf("DRC run failed (exit %d)", result.ExitCode)}
	}
	reportBytes, ok := result.OutputFiles["board.json"]
	if !ok {
		return gateResult{Status: "unknown", Detail: "DRC run produced no report"}
	}
	var raw drcRawReport
	if err := json.Unmarshal(reportBytes, &raw); err != nil {
		return gateResult{Status: "unknown", Detail: "could not parse DRC report"}
	}
	n := len(raw.Violations) + len(raw.UnconnectedItems)
	if n == 0 {
		return gateResult{Status: "pass", Detail: "0 violations"}
	}
	return gateResult{Status: "fail", Detail: fmt.Sprintf("%d violation(s)", n)}
}

func gateRunERC(ctx context.Context, sandbox *batch.Sandbox, schRouter *ws.SchematicRouter, fileFormatVersion int) gateResult {
	if sandbox == nil {
		return gateResult{Status: "unknown", Detail: "batch tooling unavailable"}
	}
	serialized, _ := schRouter.Session().Snapshot()
	result, err := sandbox.Run(ctx, batch.Request{
		Operation:         batch.OpERC,
		InputFilename:     "schematic.kicad_sch",
		Input:             []byte(serialized),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		return gateResult{Status: "unknown", Detail: "ERC unavailable: " + err.Error()}
	}
	if result.TimedOut {
		return gateResult{Status: "unknown", Detail: "ERC run timed out"}
	}
	if result.ExitCode != 0 {
		return gateResult{Status: "unknown", Detail: fmt.Sprintf("ERC run failed (exit %d)", result.ExitCode)}
	}
	reportBytes, ok := result.OutputFiles["schematic.json"]
	if !ok {
		return gateResult{Status: "unknown", Detail: "ERC run produced no report"}
	}
	var raw ercRawReport
	if err := json.Unmarshal(reportBytes, &raw); err != nil {
		return gateResult{Status: "unknown", Detail: "could not parse ERC report"}
	}
	n := 0
	for _, sheet := range raw.Sheets {
		n += len(sheet.Violations)
	}
	if n == 0 {
		return gateResult{Status: "pass", Detail: "0 violations"}
	}
	return gateResult{Status: "fail", Detail: fmt.Sprintf("%d violation(s)", n)}
}

// gateZonesFilled needs no batch invocation: view.ZoneFills is the same
// already-computed extraction the live WS load path uses
// (internal/ws/router.go), read directly off the session's already-parsed
// AST -- Unfilled is only ever set for a real copper zone with no
// (filled_polygon) child (a rule area is never reported unfilled, matching
// view.ZoneFills' own doc comment).
func gateZonesFilled(pcbRouter *ws.SessionRouter) gateResult {
	sess := pcbRouter.Session()
	polys := view.ZoneFills(sess.Doc.Root(), sess.NetTable)
	unfilled := 0
	for _, p := range polys {
		if p.Unfilled {
			unfilled++
		}
	}
	if unfilled == 0 {
		return gateResult{Status: "pass", Detail: fmt.Sprintf("%d zone(s), all filled", len(polys))}
	}
	return gateResult{Status: "fail", Detail: fmt.Sprintf("%d of %d zone(s) unfilled", unfilled, len(polys))}
}

// liveZoneUUIDs returns the identity of every current top-level, non-keepout
// (zone ...) node in root -- copper-pour zones only, matching
// gateZonesFilled's own convention that a keepout/rule-area zone is never
// fill-checked either way (view.ZoneFills never marks one Unfilled).
func liveZoneUUIDs(root kicad.Node) []string {
	var out []string
	for c := range root.Children() {
		if c.Kind() != kicad.KindList || c.Head() != "zone" {
			continue
		}
		if !c.Child("keepout").IsNil() {
			continue
		}
		if id := kicad.NodeIdentity(c); id != "" {
			out = append(out, id)
		}
	}
	return out
}

// gateDegradedZones is Fix 4 (ISS-02): reports "fail" if any LIVE copper
// zone's own CREATE_ZONE command (internal/ws/router.go's applyLocked, Fix
// 3) was logged with degraded=true -- a real, disclosed precision
// compromise in that zone's fill (internal/zonefill's package doc) that may
// leave a genuine clearance gap (a non-convex boundary-straddling hole
// skipped entirely, or a thermal-relief request solid-connected/plain-
// clearance-ringed instead of spoked).
//
// A CREATE_ZONE command only ever assigns a fresh, server-generated UUID
// once (internal/ws/router.go's applyLocked); undo/redo of a zone creation
// logs action "UNDO"/"REDO", never a second "CREATE_ZONE" row for the same
// target_uuid (see applyLocked's own doc comment on why the log always
// records the original env.Action). So a plain per-UUID lookup is enough
// here -- there is no "most recent of several CREATE_ZONE rows" case to
// handle for a single live zone.
//
// Real, disclosed limitation, not hidden: a zone's degraded status is only
// knowable for zones actually created via CREATE_ZONE after this fix
// landed -- a zone that existed in the originally-uploaded .kicad_pcb file,
// or one created before this fix shipped, has no CREATE_ZONE row at all and
// can't be classified either way. Rather than silently treating "can't
// tell" as "pass" -- which would be exactly the silent-false-confidence
// failure mode this gate exists to prevent -- this gate reports the WHOLE
// gate "unknown" the moment any live zone can't be classified, matching
// this file's own established convention for every other "can't determine"
// case (gateRunDRC/gateRunERC/gateRunNetlist's callers above all mark their
// gates "unknown" rather than guess).
func gateDegradedZones(ctx context.Context, pool *pgxpool.Pool, projectID string, pcbRouter *ws.SessionRouter) gateResult {
	uuids := liveZoneUUIDs(pcbRouter.Session().Doc.Root())
	if len(uuids) == 0 {
		return gateResult{Status: "pass", Detail: "no zones"}
	}

	rows, err := pool.Query(ctx, `
		SELECT target_uuid, params_json
		FROM session_commands
		WHERE project_id = $1 AND action = 'CREATE_ZONE' AND target_uuid = ANY($2)
	`, projectID, uuids)
	if err != nil {
		return gateResult{Status: "unknown", Detail: "could not query zone creation history: " + err.Error()}
	}
	defer rows.Close()

	degradedByUUID := make(map[string]bool, len(uuids))
	for rows.Next() {
		var uuid string
		var paramsJSON []byte
		if err := rows.Scan(&uuid, &paramsJSON); err != nil {
			return gateResult{Status: "unknown", Detail: "could not read zone creation history: " + err.Error()}
		}
		var p struct {
			Degraded bool `json:"degraded"`
		}
		// A malformed or missing "degraded" key decodes as false -- the
		// safe default for a row that DOES exist (a real CREATE_ZONE was
		// logged; only the flag itself, added by Fix 3, might predate it).
		_ = json.Unmarshal(paramsJSON, &p)
		degradedByUUID[uuid] = p.Degraded
	}
	if err := rows.Err(); err != nil {
		return gateResult{Status: "unknown", Detail: "could not read zone creation history: " + err.Error()}
	}

	degradedCount, unclassified := 0, 0
	for _, id := range uuids {
		degraded, ok := degradedByUUID[id]
		if !ok {
			unclassified++
			continue
		}
		if degraded {
			degradedCount++
		}
	}
	if unclassified > 0 {
		return gateResult{Status: "unknown", Detail: fmt.Sprintf(
			"can't tell for %d of %d zone(s): they came from the imported file, so their fill quality isn't known", unclassified, len(uuids))}
	}
	if degradedCount == 0 {
		return gateResult{Status: "pass", Detail: fmt.Sprintf("%d zone(s), none degraded", len(uuids))}
	}
	return gateResult{Status: "fail", Detail: fmt.Sprintf(
		"%d of %d zone(s) have a degraded fill (possible clearance gap)", degradedCount, len(uuids))}
}

// gateRunNetlist runs OpSchExportNetlist and parses it, the same mechanism
// generateNetlistForDiff (syncpcb.go) uses -- reimplemented here rather than
// called directly since that function writes a terminal HTTP response on
// failure, which this aggregator must not do (a netlist failure should only
// mark the two netlist-dependent gates "unknown," not abort DRC/zones-filled
// which have already been computed).
func gateRunNetlist(ctx context.Context, sandbox *batch.Sandbox, schRouter *ws.SchematicRouter, fileFormatVersion int) (*netlist.Netlist, error) {
	if sandbox == nil {
		return nil, fmt.Errorf("batch tooling unavailable")
	}
	serialized, _ := schRouter.Session().Snapshot()
	result, err := sandbox.Run(ctx, batch.Request{
		Operation:         batch.OpSchExportNetlist,
		InputFilename:     "schematic.kicad_sch",
		Input:             []byte(serialized),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		return nil, fmt.Errorf("netlist unavailable: %w", err)
	}
	if result.TimedOut {
		return nil, fmt.Errorf("netlist generation timed out")
	}
	if result.ExitCode != 0 {
		return nil, fmt.Errorf("netlist generation failed (exit %d)", result.ExitCode)
	}
	netBytes, ok := result.OutputFiles["schematic.net"]
	if !ok {
		return nil, fmt.Errorf("netlist generation produced no output")
	}
	doc, err := netlist.ParseSource(ctx, string(netBytes))
	if err != nil {
		return nil, fmt.Errorf("could not parse netlist: %w", err)
	}
	nl, err := netlist.Extract(doc)
	if err != nil {
		return nil, fmt.Errorf("could not extract netlist: %w", err)
	}
	return nl, nil
}

func gateFootprintsAssigned(nl *netlist.Netlist) gateResult {
	missing := 0
	for _, c := range nl.Components {
		if c.Footprint == "" {
			missing++
		}
	}
	if missing == 0 {
		return gateResult{Status: "pass", Detail: fmt.Sprintf("%d component(s), all assigned", len(nl.Components))}
	}
	return gateResult{Status: "fail", Detail: fmt.Sprintf("%d of %d component(s) missing a footprint", missing, len(nl.Components))}
}

func gateSyncStatus(diff syncDiffResponse) gateResult {
	if len(diff.ToAdd) == 0 && len(diff.Unresolved) == 0 && len(diff.ToRemove) == 0 {
		return gateResult{Status: "pass", Detail: "schematic and board agree"}
	}
	return gateResult{Status: "fail", Detail: fmt.Sprintf("%d to add, %d unresolved, %d on board but not in schematic",
		len(diff.ToAdd), len(diff.Unresolved), len(diff.ToRemove))}
}
