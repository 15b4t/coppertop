package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/session"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
	"github.com/15b4t/pcb_design_ai/backend/internal/view"
)

// rateLimitPerSecond is the per-connection WebSocket mutation limit (see
// docs/architecture/storage-and-revisions.md's "Per-account storage
// accounting is a deliberate over-count, not a bug" -- the two-tier
// rate-limiting paragraph there).
const rateLimitPerSecond = 20

// compactionNodeGrowthThreshold is how many nodes a session's arena may
// grow (internal/kicad/arena.go's nodeRec allocations from CREATE_*/
// DELETE_OBJECT/EDIT_OBJECT -- DELETE_OBJECT in particular leaves the
// deleted subtree's records resident forever, per RemoveChild's own doc
// comment: "Only the links change") since the session was created or last
// compacted, before applyLocked triggers Session.Compact to reclaim them.
//
// arena.go pins nodeRec at exactly 24 bytes, so 1,000,000 nodes of pure
// growth is ~24MB of dead nodeRec alone -- before counting whatever those
// dead subtrees' own interned strings added to pool on top, which only
// makes the real avoidable cost higher, never lower. That's a
// conservative, bounded amount of wasted resident memory we're willing to
// let one session accumulate in exchange for keeping Compact rare: a
// single structural mutation typically leaves behind on the order of a
// few to a few dozen dead nodes (one deleted footprint's whole subtree,
// say), so crossing this threshold takes on the order of tens of
// thousands of mutations, not a handful -- "periodic, not per-mutation"
// (see Compact's own doc comment), same as Reconstruct's re-materialize
// cost (373ms/~483MB on testdata/boards/large.kicad_pcb,
// internal/overlay/rematerialize_bench_test.go) explicitly requires.
const compactionNodeGrowthThreshold = 1_000_000

// rateLimiter is a fixed-window limiter: coarser than a sliding window or
// token bucket, but enough to enforce "20 mutations/sec/connection" for
// Phase 1.
type rateLimiter struct {
	mu     sync.Mutex
	window time.Time
	count  int
}

func (r *rateLimiter) allow(now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if now.Sub(r.window) >= time.Second {
		r.window = now
		r.count = 0
	}
	if r.count >= rateLimitPerSecond {
		return false
	}
	r.count++
	return true
}

// connState is per-connection bookkeeping the router needs beyond what Conn
// itself carries.
type connState struct {
	lastSeq  uint64
	writable bool
	limiter  rateLimiter
}

// SessionRouter serves one project's Session over WebSocket: it enforces
// the write lease, applies mutations in the fixed order (see
// docs/architecture/session-and-protocol.md's "Mutation order is fixed,
// and the order matters": validate -> capture inverse -> patch ->
// doc_version++ -> append to session_commands -> ACK), and broadcasts
// PATCH to every other attached connection.
//
// Known limitation: duplicate-seq idempotency is tracked per live Conn,
// not per logical client, so it only catches replays within one
// connection's lifetime. A reconnect is a fresh Conn (fresh ID) with no
// memory of the old one's seq history; this project hasn't designed a
// reconnect-spanning client identity to fix that yet.
type SessionRouter struct {
	ProjectID string
	LeaseTTL  time.Duration
	// ForceReadOnly makes every connection read-only regardless of lease
	// state (docs/architecture/kicad-format-and-parsing.md's "Version
	// support: a real, cited allowlist, not a guess": an unrecognized
	// (version ...) loads read-only -- render, don't risk a corrupting
	// write).
	ForceReadOnly bool

	// AccountID is the owning account of ProjectID's project, and Quota is
	// where that account's quota counters live -- both set by the caller
	// (cmd/server's ProjectRegistry.routerFor) after NewSessionRouter,
	// mirroring how ForceReadOnly is also set post-construction rather than
	// threaded through the constructor. Either may be left zero-valued
	// (Quota nil): every call site that uses them (applyLocked,
	// LogSyncedMutation) treats a nil Quota as "counter tracking not wired
	// for this router" and skips the increment, so existing tests that
	// construct a SessionRouter directly (without setting these) are
	// unaffected (ISS-10).
	AccountID string
	Quota     *store.QuotaStore

	sess  *session.Session
	lease *store.LeaseStore
	log   *store.CommandLog
	// forcedIdentity is set only by ServerApply (under r.mu) for the one create command it is about to run.
	forcedIdentity string

	mu    sync.Mutex
	conns map[*Conn]*connState
	// currentFenceToken (ISS-09) mirrors this project's write lease's own
	// fence token, updated under mu every time Acquire grants (or re-grants)
	// it to any connection -- an in-memory cache so applyLocked can reject a
	// mutation from a connection that's been fenced out by a later Acquire
	// without an extra DB round-trip per mutation (a per-mutation lease read
	// would be a real hot-path cost; see the ISS-09 review). See
	// store.LeaseInfo.FenceToken's doc comment for exactly when this value
	// changes.
	currentFenceToken uint64

	// lastCompactNodes is this session's Doc.NumNodes() as of session
	// construction or its last successful Compact, whichever is more
	// recent -- the baseline maybeCompactLocked measures growth against.
	// Only ever read/written from applyLocked, which already holds mu for
	// the whole request (see handleEnvelopeLocked), so it needs no lock of
	// its own beyond that.
	lastCompactNodes int
}

// NewSessionRouter builds a router around an already-parsed session.
func NewSessionRouter(sess *session.Session, lease *store.LeaseStore, log *store.CommandLog, leaseTTL time.Duration) *SessionRouter {
	return &SessionRouter{
		ProjectID:        sess.ProjectID,
		LeaseTTL:         leaseTTL,
		sess:             sess,
		lease:            lease,
		log:              log,
		conns:            make(map[*Conn]*connState),
		lastCompactNodes: sess.Doc.NumNodes(),
	}
}

// Session returns the underlying session, e.g. for a save endpoint outside
// the WS protocol to call Session().Save(...) directly.
func (r *SessionRouter) Session() *session.Session { return r.sess }

// LogSyncedMutation appends one already-applied mutation to this router's
// own command log, for a plain-HTTP batch caller (Phase 3 slice 5's
// update-PCB-from-schematic sync, cmd/server/syncpcb.go) that calls
// Session().CreateFootprint(...) directly rather than going through
// HandleEnvelope -- CLAUDE.md's fixed mutation order and
// docs/architecture/schematic-editor.md's "Schematic → PCB sync:
// forward-instantiation only" section's own "sync is not a special,
// unaudited code path that bypasses the command log" requirement both
// still apply to a mutation that happened to
// arrive over HTTP instead of a WS envelope. docVersion should be
// Session's own DocVersion read immediately after the mutation call that
// produced it, matching the "docVersion is the state *after* applying this
// command" contract CommandLog.Append already documents.
//
// seq is caller-supplied rather than an internally tracked counter (unlike
// every WS-originated log entry, whose seq comes from that connection's
// own monotonic counter) -- session_commands' primary key is
// (project_id, seq), so the caller must supply a value that has never been
// used for this project before (e.g. querying MAX(seq)+1 once before a
// whole batch of synced mutations and incrementing locally per entry).
// Reusing seq=0 (or any fixed value) for every call would collide on the
// second synced mutation in a batch -- the exact same class of real bug
// already found and fixed for schematic_commands' own seq handling
// earlier in this phase (frontend/src/engine/schematic/engine.ts's
// refreshFromServer doc comment); do not repeat it here.
//
// This deliberately does NOT broadcast a PATCH to any attached WS
// connection (unlike applyLocked) -- a disclosed limitation: a client with
// an open WS session won't see a sync-applied change reflected live; it
// needs to reload to pick up the new state, the same way it would after
// another user's Save from an entirely different tab.
func (r *SessionRouter) LogSyncedMutation(ctx context.Context, seq uint64, action, targetUUID string, params json.RawMessage, docVersion uint64) error {
	if _, err := r.log.Append(ctx, r.ProjectID, seq, action, targetUUID, params, docVersion); err != nil {
		return err
	}
	r.incrementCommandRows(ctx)
	return nil
}

// incrementCommandRows bumps r.AccountID's command_rows_used by one
// (ISS-10) after a command has already been durably appended to
// session_commands -- best-effort: a failure here is logged, not returned,
// since it would otherwise fail an already-committed mutation over a
// billing-visibility counter (QuotaStore.IncrementCommandRows's own doc
// comment). No-op if Quota was never wired up for this router.
// newIdentityLocked returns the identity a CREATE_* command in applyLocked should use: normally a fresh
// server-assigned UUID, but when a server-initiated merge (ServerApply) replays an assistant proposal it is
// that proposal's pre-assigned id, so the merged board is byte-identical to the fork real DRC checked.
func (r *SessionRouter) newIdentityLocked() string {
	if r.forcedIdentity != "" {
		id := r.forcedIdentity
		r.forcedIdentity = ""
		return id
	}
	return session.NewUUID()
}

func (r *SessionRouter) incrementCommandRows(ctx context.Context) {
	if r.Quota == nil {
		return
	}
	if err := r.Quota.IncrementCommandRows(ctx, r.AccountID, 1); err != nil {
		log.Printf("ws: failed to increment command_rows_used for account %s (project %s): %v", r.AccountID, r.ProjectID, err)
	}
}

// Attach registers c with the router and attempts to acquire the write
// lease for it, sending the initial LEASE frame. The first connection to
// attach normally gets write access; later connections are read-only until
// the lease is released or expires.
func (r *SessionRouter) Attach(ctx context.Context, c *Conn) {
	r.mu.Lock()
	r.conns[c] = &connState{}
	r.mu.Unlock()

	if r.ForceReadOnly {
		r.setWritable(c, false)
		r.send(c, LeaseFrame{Type: "LEASE", WriteAccess: false})
		r.sendBoardLoad(c, false)
		return
	}

	info, previousHolder, err := r.lease.Acquire(ctx, r.ProjectID, c.ID, r.LeaseTTL)
	writable := err == nil
	r.setWritable(c, writable)

	holder := c.ID
	if !writable {
		holder = info.Holder
	}
	frame := LeaseFrame{
		Type:        "LEASE",
		WriteAccess: writable,
		Holder:      holder,
		ExpiresAt:   info.ExpiresAt.UTC().Format(time.RFC3339),
	}
	if writable {
		frame.FenceToken = info.FenceToken
		r.mu.Lock()
		r.currentFenceToken = info.FenceToken
		r.mu.Unlock()

		// ISS-07: a real write-lease handoff -- this Acquire granted the
		// lease to c, and someone ELSE (a non-empty, different session)
		// held it immediately before. The undo/redo stacks are session-
		// wide, not scoped to whichever connection actually pushed each
		// entry, so without this c could Undo an edit the previous holder
		// made that c never asked to reverse. See
		// session.Session.ClearUndoHistory's doc comment for the full
		// rationale. Deliberately not checked in renewLeaseUntilClosed:
		// that path always re-Acquires for THIS SAME c.ID, which can never
		// itself be "a different session," so it can never observe a real
		// handoff -- only Attach (a fresh connection) can.
		if previousHolder != "" && previousHolder != c.ID {
			r.sess.ClearUndoHistory()
		}
	}
	r.send(c, frame)
	r.sendBoardLoad(c, writable)
	if writable {
		go r.renewLeaseUntilClosed(c)
	}
}

// renewLeaseUntilClosed re-Acquires c's write lease every LeaseTTL/3 for as
// long as c stays open, so a real editing session -- almost always longer
// than the 30s TTL -- doesn't silently lose write access out from
// under itself. Before this existed, Acquire only ever ran once, at
// Attach: once 30s had passed, the lease store considered the lease
// expired even though this connection was still the one legitimately using
// it, so a second connection for the same project (a page reload racing
// its own not-yet-closed predecessor, a second tab, or Detach's Release
// simply losing a race with a fresh Attach) could successfully steal write
// access while THIS connection's own cached st.writable flag never learned
// it lost anything -- two connections both silently believing they alone
// held the write lease, each free to mutate the same in-memory session
// with no cross-check between them (nothing here revalidates st.writable
// against the lease store per mutation, only against this cached flag).
// That's a real "two writers, no coordination" risk this project's central
// concern (never silently corrupt a user's board) can't tolerate, not
// hypothetical: the write-lease model's whole point is exactly one writer
// at a time. LeaseStore.Acquire's own doc comment already says a heartbeat
// renewal is just Acquire called again -- this is that heartbeat. If a
// renewal ever fails (this connection somehow no longer holds the lease),
// demote it locally too, so a NACK{no_write_lease} follows immediately
// instead of this connection carrying on under a stale belief.
func (r *SessionRouter) renewLeaseUntilClosed(c *Conn) {
	interval := r.LeaseTTL / 3
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
			info, _, err := r.lease.Acquire(ctx, r.ProjectID, c.ID, r.LeaseTTL)
			cancel()
			if err != nil {
				r.setWritable(c, false)
				r.send(c, LeaseFrame{Type: "LEASE", WriteAccess: false})
				return
			}
			// Renewing (this same c.ID re-Acquiring its own lease) never
			// bumps the fence token (store.LeaseInfo.FenceToken's doc
			// comment), so this is normally a no-op write of the same
			// value -- kept anyway so the cache is never stale if it ever
			// did change out from under an assumption here.
			r.mu.Lock()
			r.currentFenceToken = info.FenceToken
			r.mu.Unlock()
		}
	}
}

// sendBoardLoad sends BOARD_LOAD_META, the binary geometry buffers, and
// BOARD_LOAD_END. Buffer IDs are assigned sequentially here, in a
// fixed role order, since view.Project/Traces/Vias/Arcs/Graphics/ZoneFills
// each build one role's values independently and don't know about each
// other's buffer_id.
func (r *SessionRouter) sendBoardLoad(c *Conn, writable bool) {
	r.mu.Lock()
	// The session's own id map, not ids re-derived from the live document:
	// a derived-path id is a load-time position, and a delete would shift
	// every later one (docs/history/spikes/pre_phase_6_findings.md, pre6-8).
	ids := r.sess.NodeIdentities()
	meta, geo := view.ProjectIdentified(r.sess.Doc, r.sess.NetTable, ids)
	traces, traceUUIDs := view.TracesIdentified(r.sess.Doc.Root(), r.sess.NetTable, ids)
	vias, viaUUIDs := view.ViasIdentified(r.sess.Doc.Root(), r.sess.NetTable, ids)
	arcs := view.Arcs(r.sess.Doc.Root(), r.sess.NetTable)
	graphics := view.Graphics(r.sess.Doc.Root())
	zonePolys := view.ZoneFills(r.sess.Doc.Root(), r.sess.NetTable)
	docVersion := r.sess.DocVersion
	r.mu.Unlock()

	// Best-effort: a failed lookup shouldn't block sending the rest of
	// BOARD_LOAD (the client's own drag/undo flow doesn't depend on this
	// field at all), so LastCommandID just stays 0 on error rather than
	// aborting the whole send.
	maxCmdCtx, maxCmdCancel := context.WithTimeout(context.Background(), dbTimeout)
	lastCommandID, err := r.log.MaxCommandID(maxCmdCtx, r.ProjectID)
	maxCmdCancel()
	if err != nil {
		log.Printf("ws: MaxCommandID(%s): %v", r.ProjectID, err)
	}

	meta.WriteAccess = writable
	meta.DocVersion = docVersion
	meta.LastCommandID = lastCommandID
	if traceUUIDs == nil {
		traceUUIDs = []string{} // nil marshals to JSON null; keep the frontend's `for (const u of meta.trace_uuids)` simple
	}
	if viaUUIDs == nil {
		viaUUIDs = []string{}
	}
	meta.TraceUUIDs = traceUUIDs
	meta.ViaUUIDs = viaUUIDs
	meta.Buffers = []view.BufferManifestEntry{
		{ID: 1, Role: view.RoleTraces, Stride: 7, Count: len(traces) / 7},
		{ID: 2, Role: view.RoleVias, Stride: 6, Count: len(vias) / 6},
		{ID: 3, Role: view.RolePads, Layer: nil, Stride: 12, Count: len(geo.Pads) / 12},
		{ID: 4, Role: view.RoleSilk, Layer: nil, Stride: 6, Count: len(geo.Silk) / 6},
		{ID: 5, Role: view.RoleArcs, Stride: 8, Count: len(arcs) / 8},
		{ID: 6, Role: view.RoleGraphics, Layer: edgeCutsLayer(), Stride: 6, Count: len(graphics) / 6},
		{ID: 7, Role: view.RoleCourtyard, Layer: nil, Stride: 6, Count: len(geo.Courtyard) / 6},
	}

	// Zone buffer IDs continue on from the fixed roles above. Each filled
	// zone polygon gets its own buffer_id/manifest entry/Zone metadata
	// entry (see ZoneFills's doc comment); this must be built before meta
	// is sent, since the manifest is part of that single JSON frame.
	nextID := 8
	var zones []view.Zone
	for _, zp := range zonePolys {
		if zp.Unfilled {
			zones = append(zones, view.Zone{Layer: zp.Layer, NetID: zp.NetID, RuleArea: zp.RuleArea, Unfilled: true})
			continue
		}
		id := nextID
		nextID++
		layer := zp.Layer
		zones = append(zones, view.Zone{BufferID: id, Layer: layer, NetID: zp.NetID, RuleArea: zp.RuleArea})
		meta.Buffers = append(meta.Buffers, view.BufferManifestEntry{
			ID: id, Role: view.RoleZoneFill, Layer: &layer, Stride: 2, Count: len(zp.Values) / 2,
		})
	}
	if zones == nil {
		zones = []view.Zone{} // nil marshals to JSON null; the frontend does `for (const zone of meta.zones)`
	}
	meta.Zones = zones

	// Blocking sends, not the fail-fast Send/SendBinary steady-state protocol
	// traffic uses: BOARD_LOAD_META + one buffer per fixed role + one per
	// filled zone polygon can easily be 90+ frames for a real board, which
	// routinely exceeds outboundBufferSize well before the write-pump
	// can drain it -- see Conn.SendBlocking's doc comment. If the connection
	// dies mid-transfer, each blocking send returns false and the remaining
	// sends become harmless no-ops (still false), so bail out early instead
	// of building buffers no one will receive.
	if !r.sendBlocking(c, meta) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(1, 7, traces)) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(2, 6, vias)) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(3, 12, geo.Pads)) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(4, 6, geo.Silk)) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(5, 8, arcs)) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(6, 6, graphics)) {
		return
	}
	if !c.SendBinaryBlocking(view.EncodeBuffer(7, 6, geo.Courtyard)) {
		return
	}
	for i, zp := range zones {
		if zp.Unfilled {
			continue
		}
		if !c.SendBinaryBlocking(view.EncodeBuffer(uint32(zp.BufferID), 2, zonePolys[i].Values)) {
			return
		}
	}

	r.sendBlocking(c, map[string]any{"type": "BOARD_LOAD_END", "doc_version": docVersion})
}

func edgeCutsLayer() *string {
	l := "Edge.Cuts"
	return &l
}

// Detach releases the write lease if c held it and stops tracking c. Call
// this from Handler.HandleClose.
func (r *SessionRouter) Detach(ctx context.Context, c *Conn) {
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
	_ = r.lease.Release(ctx, r.ProjectID, c.ID)
}

func (r *SessionRouter) setWritable(c *Conn, writable bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st, ok := r.conns[c]; ok {
		st.writable = writable
	}
}

// HandleEnvelope processes one decoded client->server command (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol (real action set, verified against code)"). It is the
// ws.Handler.HandleMessage counterpart once the raw bytes are known
// to be a valid Envelope; callers that also need to accept malformed JSON
// gracefully should decode first and call SendError on failure.
func (r *SessionRouter) HandleEnvelope(ctx context.Context, c *Conn, env Envelope) {
	r.mu.Lock()
	st, ok := r.conns[c]
	r.mu.Unlock()
	if !ok {
		return // Detach raced HandleEnvelope; nothing to do.
	}

	if !st.limiter.allow(time.Now()) {
		r.sendNack(c, env.Seq, NackRateLimited, "")
		return
	}

	// resync, if true, means the locked section below hit a stale
	// doc_version and already sent NACK+RESYNC; the actual BOARD_LOAD that
	// RESYNC promises ("client state discarded and rebuilt") must be
	// sent here, after r.mu is released -- sendBoardLoad takes r.mu itself
	// (it's normally called from Attach, which isn't holding it either),
	// so calling it from inside handleEnvelopeLocked's own locked section
	// would deadlock on a plain sync.Mutex.
	resync, writable := r.handleEnvelopeLocked(ctx, c, env, st)
	if resync {
		r.sendBoardLoad(c, writable)
	}
}

// handleEnvelopeLocked does the actual state-checking/mutating work under
// r.mu and returns whether the caller must follow up with sendBoardLoad
// once the lock is released (see HandleEnvelope's doc comment).
func (r *SessionRouter) handleEnvelopeLocked(ctx context.Context, c *Conn, env Envelope, st *connState) (resync, writable bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if env.Seq != 0 && env.Seq <= st.lastSeq {
		// Idempotent replay of an already-applied command: the client
		// already has the resulting state from the first time this seq
		// was processed, so there's nothing new to report.
		r.sendAck(c, env.Seq, "", "", nil, 0)
		return false, false
	}

	if !st.writable {
		r.sendNack(c, env.Seq, NackNoWriteLease, "")
		return false, false
	}
	// ISS-09: st.writable only reflects what THIS connection last learned
	// about its own lease state, which can be stale -- a later Acquire may
	// have already fenced it out (a real handoff, or its own renewal
	// failing) without this connection having processed that yet (e.g. a
	// delayed/reordered network packet sent before the fence-out, arriving
	// after). r.currentFenceToken is this router's own live view, updated
	// under this same lock by every successful Acquire (Attach,
	// renewLeaseUntilClosed) regardless of which connection made it, so this
	// check catches a fenced-out connection immediately rather than waiting
	// for its own next renewal tick to notice. no_write_lease is reused
	// (the closed NACK set, CLAUDE.md) rather than inventing a new reason:
	// semantically this connection no longer has a valid write lease, even
	// though its own cached st.writable hasn't caught up yet -- same
	// client-side rollback as any other no_write_lease NACK.
	if env.FenceToken != r.currentFenceToken {
		r.sendNack(c, env.Seq, NackNoWriteLease, "stale fence token")
		return false, false
	}
	if env.DocVersion != r.sess.DocVersion {
		r.sendNack(c, env.Seq, NackStaleVersion, "")
		r.send(c, ResyncFrame{Type: "RESYNC", DocVersion: r.sess.DocVersion})
		return true, st.writable
	}

	resolved, commandID, err := r.applyLocked(ctx, env)
	if err != nil {
		st.lastSeq = env.Seq
		r.nackForError(c, env.Seq, err)
		return false, false
	}
	st.lastSeq = env.Seq

	r.sendAck(c, env.Seq, resolved.Action, resolved.TargetUUID, resolved.Parameters, commandID)
	r.broadcastPatchLocked(c, resolved, commandID)
	return false, false
}

// applyLocked applies env to the session and appends it to the log before
// returning -- the caller sends ACK only after this succeeds, matching the
// fixed order (docs/architecture/session-and-protocol.md's "Mutation
// order is fixed, and the order matters"): patch -> doc_version++ ->
// append to session_commands -> ACK.
//
// Returns the envelope to actually report to clients (ACK to the sender,
// PATCH to observers), which for MOVE/ROTATE/FLIP is just env itself --
// the client already knows what it asked for -- but for UNDO/REDO is a
// *different* envelope carrying what actually changed (built from
// Session.Undo/Redo's own report), since neither the sender nor any
// observer has any other way to learn that. The log always records the
// original env.Action ("UNDO"/"REDO"), never the resolved one: replay.go
// dispatches on the logged action to decide whether to call Session.Apply
// or Session.Undo/Redo, and logging "MOVE_COMPONENT" instead of "UNDO"
// would silently corrupt the undo/redo stacks on recovery replay (T-6).
//
// CREATE_TRACE/CREATE_VIA are a third shape (see
// docs/architecture/session-and-protocol.md): the request
// carries no target_uuid (the client doesn't know it yet), so a fresh one
// is server-assigned here and reported back two ways -- in resolved's
// TargetUUID (ACK/PATCH, so clients learn it) and in logTargetUUID (the
// session_commands row), so replay reconstructs the identical UUID instead
// of inventing a new one each time the log is replayed.
//
// Also returns the log row's server-assigned command_id (migration
// 0009_command_id.sql, ISS-01), 0 on any error path -- the caller reports
// this in ACK/PATCH alongside resolved so clients learn the real per-project
// row identity, independent of env.Seq.
func (r *SessionRouter) applyLocked(ctx context.Context, env Envelope) (Envelope, uint64, error) {
	resolved := env
	logTargetUUID := env.TargetUUID
	// logParamsOverride, when set, replaces env.Parameters as the value
	// persisted to session_commands (and mirrored into resolved.Parameters
	// for ACK/PATCH) -- currently used only by ActionCreateZone to carry a
	// "degraded" flag (ISS-02 Fix 3) into the log row without ever
	// mutating env.Parameters itself, which must stay exactly what the
	// client sent (a client's own optimistic-apply may compare against it).
	var logParamsOverride json.RawMessage
	rollbackKind := session.RollbackForward
	switch env.Action {
	case ActionUndo:
		rollbackKind = session.RollbackUndo
		targetUUID, action, params, err := r.sess.Undo()
		if err != nil {
			return Envelope{}, 0, err
		}
		resolved = Envelope{Seq: env.Seq, DocVersion: env.DocVersion, Action: Action(action), TargetUUID: targetUUID, Parameters: params}
	case ActionRedo:
		rollbackKind = session.RollbackRedo
		targetUUID, action, params, err := r.sess.Redo()
		if err != nil {
			return Envelope{}, 0, err
		}
		resolved = Envelope{Seq: env.Seq, DocVersion: env.DocVersion, Action: Action(action), TargetUUID: targetUUID, Parameters: params}
	case ActionMoveComponent:
		var p MoveComponentParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		if err := r.sess.Apply(env.TargetUUID, session.MoveCommand{X: p.X, Y: p.Y}); err != nil {
			return Envelope{}, 0, err
		}
	case ActionRotateComponent:
		var p RotateComponentParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		if err := r.sess.Apply(env.TargetUUID, session.RotateCommand{Angle: p.Angle}); err != nil {
			return Envelope{}, 0, err
		}
	case ActionFlipComponent:
		if err := r.sess.Apply(env.TargetUUID, session.FlipCommand{}); err != nil {
			return Envelope{}, 0, err
		}
	case ActionCreateTrace:
		var p CreateTraceParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		newUUID := r.newIdentityLocked()
		if err := r.sess.CreateSegment(newUUID, session.CreateSegmentParams{
			StartX: p.StartX, StartY: p.StartY, EndX: p.EndX, EndY: p.EndY, Width: p.Width, Layer: p.Layer, Net: p.Net,
		}); err != nil {
			return Envelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case ActionCreateVia:
		var p CreateViaParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		newUUID := r.newIdentityLocked()
		if err := r.sess.CreateVia(newUUID, session.CreateViaParams{
			X: p.X, Y: p.Y, Size: p.Size, Drill: p.Drill, Layer1: p.Layer1, Layer2: p.Layer2, Net: p.Net,
		}); err != nil {
			return Envelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case ActionCreateFootprint:
		var p CreateFootprintParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		newUUID := r.newIdentityLocked()
		if err := r.sess.CreateFootprint(newUUID, session.CreateFootprintParams{
			FootprintID: p.FootprintID, X: p.X, Y: p.Y, Angle: p.Angle, Layer: p.Layer,
		}); err != nil {
			return Envelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case ActionCreateZone:
		var p CreateZoneParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		outline := make([]session.ZonePoint, len(p.Outline))
		for i, pt := range p.Outline {
			outline[i] = session.ZonePoint{X: pt.X, Y: pt.Y}
		}
		newUUID := r.newIdentityLocked()
		result, err := r.sess.CreateZoneWithFillResult(newUUID, session.CreateZoneParams{
			Layer: p.Layer, Net: p.Net, NetName: p.NetName, Outline: outline,
			ConnectPadsSolid: p.ConnectPadsSolid, Clearance: p.Clearance, MinThickness: p.MinThickness,
			ThermalGap: p.ThermalGap, ThermalBridgeWidth: p.ThermalBridgeWidth, MinIslandArea: p.MinIslandArea,
			HatchEdge: p.HatchEdge, Priority: p.Priority,
		})
		if err != nil {
			return Envelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID

		// Persist the fill-algorithm version that computed this fill, plus
		// the fill itself, into the PERSISTED log row -- unconditionally,
		// not just when degraded, since ANY CREATE_ZONE's geometry (not
		// only an already-degraded one) can silently diverge if
		// zonefill.FillAlgorithmVersion is ever bumped and this row is
		// later replayed (ISS-05; internal/session/replay.go's
		// ActionCreateZone case reads this back). Never mirrored into
		// resolved.Parameters/ACK -- the client already has (or can
		// re-derive) this geometry from its own view of the created zone,
		// and it's the largest single addition CREATE_ZONE's log row has
		// ever carried (see StoredZoneFill's doc comment).
		if merged, err := mergeJSONField(env.Parameters, "zone_fill", session.ZoneFillLogExtension(result)); err == nil {
			logParamsOverride = merged
		} else {
			log.Printf("ws: could not merge CREATE_ZONE fill geometry into log params: %v", err)
		}
		if result.Degraded {
			// Surface the degraded fill outcome (ISS-02 Fix 3) into the
			// PERSISTED log row -- cmd/server/manufacturing_readiness.go's
			// gateDegradedZones (Fix 4) reads this back from
			// session_commands to gate manufacturing export. Also mirrored
			// into resolved.Parameters (sent in ACK/PATCH) so the client
			// gets an immediate signal for its own UI -- a reasonable,
			// separate use of the same fact; env.Parameters itself (the
			// original client request) is never touched. Merges onto
			// logParamsOverride (not env.Parameters) so this doesn't clobber
			// the zone_fill merge just above when both apply.
			base := env.Parameters
			if logParamsOverride != nil {
				base = logParamsOverride
			}
			if merged, err := mergeJSONField(base, "degraded", true); err == nil {
				logParamsOverride = merged
				resolved.Parameters = merged
			} else {
				log.Printf("ws: could not merge degraded flag into CREATE_ZONE params for logging: %v", err)
			}
		}
	case ActionCreateGraphic:
		var p CreateGraphicParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		newUUID := r.newIdentityLocked()
		if err := r.sess.CreateGraphic(newUUID, session.CreateGraphicParams{
			StartX: p.StartX, StartY: p.StartY, EndX: p.EndX, EndY: p.EndY, Width: p.Width, Layer: p.Layer,
		}); err != nil {
			return Envelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case ActionCreateText:
		var p CreateTextParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		newUUID := r.newIdentityLocked()
		if err := r.sess.CreateText(newUUID, session.CreateTextParams{
			Text: p.Text, X: p.X, Y: p.Y, Angle: p.Angle, Layer: p.Layer, Height: p.Height, Thickness: p.Thickness,
		}); err != nil {
			return Envelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case ActionDeleteObject:
		if err := r.sess.DeleteObject(env.TargetUUID); err != nil {
			return Envelope{}, 0, err
		}
	case ActionEditObject:
		var p EditObjectParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		if err := r.sess.EditObject(env.TargetUUID, session.EditObjectParams{
			Width: p.Width, Size: p.Size, Drill: p.Drill,
			Text: p.Text, Height: p.Height, Thickness: p.Thickness, Clearance: p.Clearance,
		}); err != nil {
			return Envelope{}, 0, err
		}
	case ActionSetLocked:
		var p SetLockedParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		if err := r.sess.SetLocked(env.TargetUUID, p.Locked); err != nil {
			return Envelope{}, 0, err
		}
	case ActionDuplicateObject:
		var p DuplicateObjectParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return Envelope{}, 0, errInvalidParams
		}
		newUUID := r.newIdentityLocked()
		resultAction, resultParams, err := r.sess.DuplicateObject(newUUID, p.SourceUUID, p.DX, p.DY)
		if err != nil {
			return Envelope{}, 0, err
		}
		// Reports the resulting object's own CREATE_*-shaped action/params
		// (see DuplicateObject's own doc comment) -- CREATE_FOOTPRINT/
		// CREATE_ZONE already trigger requestFreshBoardLoad() client-side
		// below; every other CREATE_* already has a session-tracked local
		// apply path (applyPatchToLocalMeta), so a duplicated segment/via/
		// gr_line/gr_text renders immediately with no new client code.
		resolved.Action = Action(resultAction)
		resolved.Parameters = resultParams
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
		// The PERSISTED log row must stay DUPLICATE_OBJECT's own replayable
		// {source_uuid, dx, dy} shape (env.Action/env.Parameters, untouched
		// below) -- only the ACK/PATCH sent to clients uses the resolved
		// CREATE_*-shaped report above; replay.go's own ActionDuplicateObject
		// case re-derives the same resolved shape itself, from the logged
		// source_uuid/dx/dy, every time it replays.
	default:
		return Envelope{}, 0, errInvalidParams
	}

	params := env.Parameters
	if logParamsOverride != nil {
		params = logParamsOverride
	}
	if params == nil {
		params = json.RawMessage("{}")
	}
	commandID, err := r.log.Append(ctx, r.ProjectID, env.Seq, string(env.Action), logTargetUUID, params, r.sess.DocVersion)
	if err != nil {
		// The mutation above already committed to the live session (patched
		// the AST, bumped DocVersion, pushed an undo entry) before this log
		// write was attempted -- undo exactly that now, so the NACK this
		// error triggers (nackForError, below in the caller) reflects
		// reality: the client is told nothing happened, and nothing did.
		// Without this, the mutation would stick in-memory while the client
		// retries with a fresh seq, risking a duplicate CREATE_* (only the
		// duplicate ever recoverable from session_commands) -- see BUG-001.
		if rbErr := r.sess.RollbackLastMutation(rollbackKind); rbErr != nil {
			log.Printf("ws: CRITICAL: session %s rollback after log-append failure also failed (session/log now diverged): log error=%v rollback error=%v", r.ProjectID, err, rbErr)
		}
		return Envelope{}, 0, err
	}
	r.incrementCommandRows(ctx)
	r.maybeCompactLocked(ctx)
	return resolved, commandID, nil
}

// maybeCompactLocked runs Session.Compact if the arena has grown by at
// least compactionNodeGrowthThreshold nodes since the session was created
// or last compacted. Called from applyLocked, at the very end of a
// mutation that has already been durably logged and is about to be
// ACK'd/broadcast -- if Compact were to fail, the mutation itself must not
// be affected, which is exactly what happens here: a failure is logged and
// otherwise ignored, leaving the (uncompacted, but still fully correct)
// document in place for the next attempt.
//
// Synchronous, not async: compaction runs on this same call, inside the
// same r.mu critical section every other mutation on this router already
// serializes through. That is a deliberate choice, not an oversight --
// see compactionNodeGrowthThreshold's doc comment for why this triggers
// rarely, and Compact's own doc comment for why splitting its lock (to let
// it run outside of it) would risk silently losing a concurrent mutation.
// Worst case, per internal/overlay/rematerialize_bench_test.go, is 373ms
// on testdata/boards/large.kicad_pcb (56MB source, ~5.9M nodes) -- the
// single largest, most expensive board in the corpus and therefore this
// call's ceiling. At a once-per-~1,000,000-node cadence, every other
// connection on this router blocks for that one stall at most once per
// several thousand mutations even on that board; smaller, more typical
// boards cost proportionally less and cross the threshold far less often
// per session besides. Moving this off the hot path would need either a
// second, larger snapshot of s.Doc taken before releasing the lock (on top
// of the one Compact itself already makes via Serialize), or blocking new
// mutations for the async pass's entire duration anyway to keep its read
// of s.Doc consistent -- neither is simpler or cheaper than paying the
// cost inline, this rarely. Revisit only if real usage shows this cadence
// tighter than assumed here.
func (r *SessionRouter) maybeCompactLocked(ctx context.Context) {
	n := r.sess.Doc.NumNodes()
	if n-r.lastCompactNodes < compactionNodeGrowthThreshold {
		return
	}
	if err := r.sess.Compact(ctx); err != nil {
		log.Printf("ws: compaction failed for project %s (continuing uncompacted, will retry on the next qualifying mutation): %v", r.ProjectID, err)
		return
	}
	r.lastCompactNodes = r.sess.Doc.NumNodes()
}

var errInvalidParams = errors.New("ws: invalid parameters")

// mergeJSONField returns raw's JSON object with field set to value, leaving
// every other key untouched. Used only to build the log-row/ACK params
// variant that additionally carries CREATE_ZONE's "degraded" flag (ISS-02
// Fix 3) -- never to mutate the original client-sent envelope parameters
// themselves. raw is expected to already be a valid JSON object (it was
// just successfully unmarshalled into a params struct by the caller); a nil
// or empty raw is treated as an empty object.
func mergeJSONField(raw json.RawMessage, field string, value any) (json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	m[field] = encoded
	return json.Marshal(m)
}

func (r *SessionRouter) nackForError(c *Conn, seq uint64, err error) {
	switch {
	case errors.Is(err, session.ErrUnknownTarget):
		r.sendNack(c, seq, NackUnknownTarget, "")
	case errors.Is(err, session.ErrLocked):
		r.sendNack(c, seq, NackLocked, "")
	case errors.Is(err, session.ErrNothingToUndo), errors.Is(err, session.ErrNothingToRedo):
		r.sendNack(c, seq, NackInvalidParams, err.Error())
	case errors.Is(err, errInvalidParams):
		r.sendNack(c, seq, NackInvalidParams, "")
	default:
		r.sendNack(c, seq, NackInvalidParams, err.Error())
	}
}

// broadcastPatchLocked sends a PATCH to every attached connection except
// the one that made the change (see docs/architecture/session-and-protocol.md's
// "Mutation order is fixed, and the order matters" and "The envelope, and
// the closed NACK set"). Must be called with r.mu held.
// commandID is the just-appended session_commands row's server-assigned
// identity (0 for the idempotent-replay case, which never calls this).
func (r *SessionRouter) broadcastPatchLocked(origin *Conn, env Envelope, commandID uint64) {
	patch := PatchFrame{
		Type:       "PATCH",
		DocVersion: r.sess.DocVersion,
		Action:     env.Action,
		TargetUUID: env.TargetUUID,
		Parameters: env.Parameters,
		CommandID:  commandID,
	}
	for c := range r.conns {
		if c == origin {
			continue
		}
		r.send(c, patch)
	}
}

// sendAck acknowledges seq, optionally reporting what actually changed
// (action/targetUUID/parameters) -- MOVE/ROTATE/FLIP's own sender already
// applied its mutation optimistically and doesn't need to hear it back,
// but UNDO/REDO's sender never applied anything and has no other way to
// learn what the server actually restored (ACK is extended for exactly
// this case). action is empty for the idempotent-replay short-circuit, which
// has nothing new to report (commandID is 0 in that case too).
func (r *SessionRouter) sendAck(c *Conn, seq uint64, action Action, targetUUID string, parameters json.RawMessage, commandID uint64) {
	r.send(c, AckFrame{Type: "ACK", Seq: seq, DocVersion: r.sess.DocVersion, Action: action, TargetUUID: targetUUID, Parameters: parameters, CommandID: commandID})
}

func (r *SessionRouter) sendNack(c *Conn, seq uint64, reason NackReason, detail string) {
	r.send(c, NackFrame{Type: "NACK", Seq: seq, Reason: reason, Detail: detail})
}

// dbTimeout bounds each envelope's lease/log database calls so a stuck
// Postgres connection can't block a connection's read-pump forever.
const dbTimeout = 5 * time.Second

// HandleConnect implements ws.Handler.
func (r *SessionRouter) HandleConnect(c *Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	r.Attach(ctx, c)
}

// HandleMessage implements ws.Handler: decode the raw frame and dispatch.
func (r *SessionRouter) HandleMessage(c *Conn, msg []byte) {
	// RELOAD is a lightweight, lease-free client->server request: "resend
	// the current live board on this same connection" -- mirrors
	// ws.SchematicRouter's own RELOAD (schematic_router.go's doc comment)
	// exactly, for the identical reason: engine.ts's reconnectForFreshData
	// used to disconnect and reconnect to pick up a fresh BOARD_LOAD after
	// CREATE_FOOTPRINT/CREATE_ZONE (their real rendering depends on
	// server-computed buffer data an ACK's scalars can't carry), but a full
	// reconnect hands the client's ProtocolClient a brand-new seq counter
	// starting at 1, colliding with session_commands' (project_id, seq)
	// primary key against the seq the very mutation that triggered the
	// reconnect already logged -- a real bug caught by browser verification,
	// not reasoning about the design alone: drawing a zone (or placing a
	// second footprint) right after a first CREATE_FOOTPRINT NACK'd
	// "invalid_params" with a raw Postgres unique-violation as its detail,
	// every single time. RELOAD sidesteps this exactly like the schematic
	// side does: no new connection, no seq reset, no lease re-acquired.
	// Checked before decoding as an Envelope, which has no "type" field of
	// its own on the wire (only server->client frames do).
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(msg, &probe); err == nil && probe.Type == "RELOAD" {
		r.mu.Lock()
		st, ok := r.conns[c]
		r.mu.Unlock()
		if ok {
			r.sendBoardLoad(c, st.writable)
		}
		return
	}

	var env Envelope
	if err := json.Unmarshal(msg, &env); err != nil {
		r.send(c, ErrorFrame{Type: "ERROR", Code: "invalid_params", Detail: "malformed envelope", Fatal: false})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	r.HandleEnvelope(ctx, c, env)
}

// HandleClose implements ws.Handler.
func (r *SessionRouter) HandleClose(c *Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	r.Detach(ctx, c)
}

func (r *SessionRouter) send(c *Conn, frame any) {
	b, err := json.Marshal(frame)
	if err != nil {
		return
	}
	c.Send(b)
}

// sendBlocking is send's counterpart for sendBoardLoad's bulk transfer --
// see Conn.SendBlocking's doc comment for why BOARD_LOAD can't use the
// fail-fast send above.
func (r *SessionRouter) sendBlocking(c *Conn, frame any) bool {
	b, err := json.Marshal(frame)
	if err != nil {
		return false
	}
	return c.SendBlocking(b)
}

// ServerOps is the set of operations available to a server-initiated batch (see WithServerBatch).
type ServerOps struct {
	r   *SessionRouter
	ctx context.Context
}

// DocVersion returns the live doc_version.
func (o ServerOps) DocVersion() uint64 { return o.r.sess.DocVersion }

// Apply runs one command through the same applyLocked pipeline a WS command takes (validate, capture inverse,
// patch, doc_version++, append to session_commands, quota counter) and broadcasts the PATCH to every attached
// connection, so open editors update live. For create actions e.TargetUUID is honored as the new object's
// identity. Server-initiated commands take the next free seq (as sync-pcb does) and are undoable through the
// normal undo stack.
func (o ServerOps) Apply(e session.ReplayEntry) error {
	r := o.r
	maxSeq, err := r.log.MaxSeq(o.ctx, r.ProjectID)
	if err != nil {
		return err
	}
	env := Envelope{Seq: maxSeq + 1, DocVersion: r.sess.DocVersion, Action: Action(e.Action), TargetUUID: e.TargetUUID, Parameters: e.Params}
	r.forcedIdentity = ""
	switch e.Action {
	case session.ActionCreateTrace, session.ActionCreateVia, session.ActionCreateFootprint, session.ActionCreateZone,
		session.ActionCreateGraphic, session.ActionCreateText:
		r.forcedIdentity = e.TargetUUID
		env.TargetUUID = ""
	}
	resolved, commandID, err := r.applyLocked(o.ctx, env)
	r.forcedIdentity = ""
	if err != nil {
		return err
	}
	r.broadcastPatchLocked(nil, resolved, commandID)
	return nil
}

// Undo reverts the most recent command through the normal undo path, logged and broadcast like any UNDO.
func (o ServerOps) Undo() error {
	r := o.r
	maxSeq, err := r.log.MaxSeq(o.ctx, r.ProjectID)
	if err != nil {
		return err
	}
	resolved, commandID, err := r.applyLocked(o.ctx, Envelope{Seq: maxSeq + 1, DocVersion: r.sess.DocVersion, Action: ActionUndo})
	if err != nil {
		return err
	}
	r.broadcastPatchLocked(nil, resolved, commandID)
	return nil
}

// WithServerBatch runs fn holding the router lock, so no WS command can interleave with a multi-command
// server-initiated change such as merging an assistant proposal.
func (r *SessionRouter) WithServerBatch(ctx context.Context, fn func(ServerOps) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return fn(ServerOps{r: r, ctx: ctx})
}
