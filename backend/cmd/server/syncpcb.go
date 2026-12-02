// Update-PCB-from-schematic (Phase 3 slice 5, see
// docs/architecture/schematic-editor.md's "Schematic → PCB sync:
// forward-instantiation only"). Single-sheet-only scope (never formally
// decided as a recorded product decision -- see the original planning notes's
// OQ-2): a
// netlist component is matched against an existing board footprint by
// Reference alone -- a real, disclosed open question (a symbol
// placed twice via a shared sheet needs a sheet-instance-UUID path to
// disambiguate) does not arise with exactly one sheet, where a reference
// designator is already the platform's only meaningful identity a netlist
// and a board can agree on.
//
// This first cut implements forward instantiation only (see
// docs/architecture/schematic-editor.md's "Schematic → PCB sync:
// forward-instantiation only" -- this is documented there as the single
// biggest real gap in the whole editor): a netlist component missing from the board becomes a new
// CREATE_FOOTPRINT, placed in a simple staging grid (the netlist carries
// no placement hint at all -- real KiCad's own "Update PCB from Schematic"
// also drops new parts in an arbitrary cluster for the user to spread out
// manually). Net-reassignment on already-placed pads (an "additive
// re-sync" second step) is NOT implemented -- a disclosed, narrower scope,
// tracked in the original planning notes's backlog. A board footprint whose
// reference no longer appears in the netlist is reported, never silently
// removed (R-SCH-7's own explicit requirement).
package main

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
	"github.com/15b4t/pcb_design_ai/backend/internal/batch"
	"github.com/15b4t/pcb_design_ai/backend/internal/footprintlib"
	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
	"github.com/15b4t/pcb_design_ai/backend/internal/netlist"
	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
)

// syncComponentDiff is one netlist component's own sync status.
type syncComponentDiff struct {
	Ref         string `json:"ref"`
	Value       string `json:"value"`
	FootprintID string `json:"footprint_id,omitempty"`
	// Status is one of "add" (not on the board yet, and its footprint
	// resolves in the hosted library -- CREATE_FOOTPRINT would succeed),
	// "present" (a board footprint with this reference already exists),
	// or "unresolved_footprint" (missing from the board, but its
	// footprint isn't in the hosted library -- R-LIB-4's own "visible,
	// non-destructive gap," not silently skipped or substituted).
	Status string `json:"status"`
}

// syncDiffResponse is what both the preview and (before applying) the
// apply endpoint compute -- ToRemove is informational only in both cases,
// never acted on (R-SCH-7).
type syncDiffResponse struct {
	ToAdd      []syncComponentDiff `json:"to_add"`
	Present    []syncComponentDiff `json:"present"`
	Unresolved []syncComponentDiff `json:"unresolved"`
	ToRemove   []string            `json:"to_remove"` // board references with no matching netlist component
}

// computeSyncDiff classifies every netlist component against the board's
// current footprint references. lib may be nil (hosted library failed to
// load) -- treated the same as "nothing resolves," never a crash.
func computeSyncDiff(components []netlist.Component, boardRefs map[string]bool, lib *footprintlib.Library) syncDiffResponse {
	var out syncDiffResponse
	netlistRefs := make(map[string]bool, len(components))

	for _, c := range components {
		netlistRefs[c.Ref] = true
		if boardRefs[c.Ref] {
			out.Present = append(out.Present, syncComponentDiff{Ref: c.Ref, Value: c.Value, FootprintID: c.Footprint, Status: "present"})
			continue
		}
		if lib != nil && c.Footprint != "" {
			if _, err := lib.Get(c.Footprint); err == nil {
				out.ToAdd = append(out.ToAdd, syncComponentDiff{Ref: c.Ref, Value: c.Value, FootprintID: c.Footprint, Status: "add"})
				continue
			}
		}
		out.Unresolved = append(out.Unresolved, syncComponentDiff{Ref: c.Ref, Value: c.Value, FootprintID: c.Footprint, Status: "unresolved_footprint"})
	}
	for ref := range boardRefs {
		if !netlistRefs[ref] {
			out.ToRemove = append(out.ToRemove, ref)
		}
	}
	// Nil slices marshal to JSON null; the frontend iterates every one of
	// these unconditionally (same real bug class view.Project's own doc
	// comment already documents for FootprintMeta.Texts/PadNumbers).
	if out.ToAdd == nil {
		out.ToAdd = []syncComponentDiff{}
	}
	if out.Present == nil {
		out.Present = []syncComponentDiff{}
	}
	if out.Unresolved == nil {
		out.Unresolved = []syncComponentDiff{}
	}
	if out.ToRemove == nil {
		out.ToRemove = []string{}
	}
	return out
}

// boardFootprintRefs reads every top-level footprint's own reference
// designator from a live PCB session's current document.
func boardFootprintRefs(doc *kicad.Document) map[string]bool {
	refs := make(map[string]bool)
	for c := range doc.Root().Children() {
		if c.Kind() != kicad.KindList || c.Head() != "footprint" {
			continue
		}
		if ref, _ := view.FootprintRefValue(c); ref != "" {
			refs[ref] = true
		}
	}
	return refs
}

// generateNetlistForDiff runs OpSchExportNetlist against the schematic's
// live session and parses the result -- shared by both the preview and
// apply handlers so they compute against identical, freshly-generated
// data rather than one trusting a client-supplied snapshot.
func generateNetlistForDiff(w http.ResponseWriter, r *http.Request, sandbox *batch.Sandbox, pool *pgxpool.Pool, schRegistry *SchematicRegistry, projectID string) (*netlist.Netlist, bool) {
	if sandbox == nil {
		writeError(w, http.StatusServiceUnavailable, "BATCH_TOOLING_UNAVAILABLE")
		return nil, false
	}
	fileFormatVersion, ok := schematicFileFormatVersion(w, r, pool, projectID)
	if !ok {
		return nil, false
	}
	schRouter, err := schRegistry.routerFor(r.Context(), projectID)
	if err != nil {
		log.Printf("syncpcb: loading schematic for project %s: %v", projectID, err)
		http.Error(w, "not found", http.StatusNotFound)
		return nil, false
	}
	serialized, _ := schRouter.Session().Snapshot()

	result, err := sandbox.Run(r.Context(), batch.Request{
		Operation:         batch.OpSchExportNetlist,
		InputFilename:     "schematic.kicad_sch",
		Input:             []byte(serialized),
		FileFormatVersion: fileFormatVersion,
	})
	if err != nil {
		writeBatchRunError(w, "syncpcb", err)
		return nil, false
	}
	if result.TimedOut {
		writeError(w, http.StatusGatewayTimeout, "BATCH_TIMEOUT")
		return nil, false
	}
	if result.ExitCode != 0 {
		log.Printf("syncpcb: kicad-cli exited %d: %s", result.ExitCode, result.Stderr)
		writeError(w, http.StatusBadGateway, "BATCH_FAILED")
		return nil, false
	}
	netBytes, ok := result.OutputFiles["schematic.net"]
	if !ok {
		log.Printf("syncpcb: no schematic.net in output files (%d files returned)", len(result.OutputFiles))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	doc, err := netlist.ParseSource(r.Context(), string(netBytes))
	if err != nil {
		log.Printf("syncpcb: parsing kicad-cli output: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	nl, err := netlist.Extract(doc)
	if err != nil {
		log.Printf("syncpcb: extracting: %v", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return nil, false
	}
	return nl, true
}

// handleSyncPreview computes (without applying) the diff between the
// schematic's current netlist and the board's current footprint set
// (R-SCH-7's "reviewable change preview before it is applied").
func handleSyncPreview(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		nl, ok := generateNetlistForDiff(w, r, sandbox, pool, schRegistry, projectID)
		if !ok {
			return
		}
		pcbRouter, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("syncpcb: loading board for project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		boardRefs := boardFootprintRefs(pcbRouter.Session().Doc)

		lib, err := loadedFootprintLibrary()
		if err != nil {
			log.Printf("syncpcb: loading footprint library: %v", err)
			lib = nil
		}
		writeJSON(w, http.StatusOK, computeSyncDiff(nl.Components, boardRefs, lib))
	}
}

// syncApplyResponse reports what actually happened per component this
// call attempted to add -- a diff computed moments earlier could still
// fail per-item (e.g. a concurrent edit locked the board), so this is not
// just an echo of the preview.
type syncApplyResponse struct {
	Added   []string          `json:"added"`
	Failed  map[string]string `json:"failed"`  // ref -> error detail
	Skipped syncDiffResponse  `json:"skipped"` // present/unresolved/to_remove, unchanged by this call
}

// handleSyncApply re-computes the SAME diff handleSyncPreview would (never
// trusting a client-supplied snapshot -- avoids acting on stale data), then
// creates one real, undoable, logged CREATE_FOOTPRINT per "to add"
// component via the board's own live session -- "sync is not a special,
// unaudited code path that bypasses the command
// log" requirement (ws.SessionRouter.LogSyncedMutation's own doc comment).
func handleSyncApply(sandbox *batch.Sandbox, pool *pgxpool.Pool, reg *ProjectRegistry, schRegistry *SchematicRegistry, authSvc *auth.Service, limits *Limits) http.HandlerFunc {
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

		nl, ok := generateNetlistForDiff(w, r, sandbox, pool, schRegistry, projectID)
		if !ok {
			return
		}
		pcbRouter, err := reg.routerFor(r.Context(), projectID)
		if err != nil {
			log.Printf("syncpcb: loading board for project %s: %v", projectID, err)
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		boardRefs := boardFootprintRefs(pcbRouter.Session().Doc)

		lib, err := loadedFootprintLibrary()
		if err != nil {
			log.Printf("syncpcb: loading footprint library: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		diff := computeSyncDiff(nl.Components, boardRefs, lib)

		cmdLog := store.NewCommandLog(pool)
		nextSeq, err := cmdLog.MaxSeq(r.Context(), projectID)
		if err != nil {
			log.Printf("syncpcb: MaxSeq: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}

		resp := syncApplyResponse{Failed: map[string]string{}}
		// Simple staging grid: 10 columns, 15mm pitch, starting well clear
		// of typical existing board content -- the netlist carries no
		// placement hint at all (Δ4's own documented limitation), so new
		// parts always need manual spreading-out afterward.
		const gridPitch = 15.0
		const gridCols = 10
		const gridOriginX, gridOriginY = 200.0, 200.0

		for i, c := range diff.ToAdd {
			identity := session.NewUUID()
			x := gridOriginX + float64(i%gridCols)*gridPitch
			y := gridOriginY + float64(i/gridCols)*gridPitch
			params := session.CreateFootprintParams{FootprintID: c.FootprintID, X: x, Y: y, Angle: 0, Layer: "F.Cu", Reference: c.Ref}

			if err := pcbRouter.Session().CreateFootprint(identity, params); err != nil {
				resp.Failed[c.Ref] = err.Error()
				continue
			}
			nextSeq++
			paramsJSON, _ := json.Marshal(params)
			if err := pcbRouter.LogSyncedMutation(r.Context(), nextSeq, "CREATE_FOOTPRINT", identity, paramsJSON, pcbRouter.Session().DocVersion); err != nil {
				// The mutation already committed in-memory; a log-append
				// failure here is the same real risk BUG-001 (ws/router.go)
				// documents for the WS path, but this package has no
				// RollbackLastMutation-equivalent wired for a batch HTTP
				// caller yet. Logged loudly rather than silently continuing,
				// a disclosed gap for a future hardening pass.
				log.Printf("syncpcb: CRITICAL: CreateFootprint for %s applied but log append failed (session/log now diverged): %v", c.Ref, err)
				resp.Failed[c.Ref] = "internal error recording this change"
				continue
			}
			resp.Added = append(resp.Added, c.Ref)
		}
		if resp.Added == nil {
			resp.Added = []string{}
		}
		// ToAdd is deliberately omitted here -- those components were just
		// applied, not skipped -- but syncDiffResponse's own zero value
		// leaves it a nil slice, which (unlike Present/Unresolved/ToRemove
		// below) went unnormalized: a real bug, caught by a real browser
		// session, not code review -- SyncPcbPanel.tsx unconditionally reads
		// diff.to_add.length, and a nil slice marshals to JSON null, so
		// every real Apply crashed the whole sidebar right after a
		// successful sync ("Cannot read properties of null (reading
		// 'length')"), same real bug class view.Project's own doc comment
		// already documents for FootprintMeta.Texts/PadNumbers.
		resp.Skipped = syncDiffResponse{
			ToAdd: []syncComponentDiff{}, Present: diff.Present, Unresolved: diff.Unresolved, ToRemove: diff.ToRemove,
		}
		if resp.Skipped.Present == nil {
			resp.Skipped.Present = []syncComponentDiff{}
		}
		if resp.Skipped.Unresolved == nil {
			resp.Skipped.Unresolved = []syncComponentDiff{}
		}
		if resp.Skipped.ToRemove == nil {
			resp.Skipped.ToRemove = []string{}
		}

		writeJSON(w, http.StatusOK, resp)
	}
}
