package ws

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/schsession"
	"github.com/15b4t/pcb_design_ai/backend/internal/schview"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// schConnState is per-connection bookkeeping the schematic router needs --
// identical shape to connState, kept separate since SchematicRouter never
// shares a Conn's bookkeeping with SessionRouter (a connection is either a
// board connection or a schematic connection, never both -- they connect
// over two different WS routes).
type schConnState struct {
	lastSeq  uint64
	writable bool
	limiter  rateLimiter
}

// SchematicRouter serves one project's schsession.Session over WebSocket --
// SessionRouter's schematic-side counterpart, same fixed mutation order
// (validate -> capture inverse -> patch -> doc_version++ -> append to
// schematic_commands -> ACK) and same write-lease/broadcast-PATCH
// discipline, against an entirely separate session/lease/log from the
// board's (see migration 0007_schematic_session.sql's own comment for why
// these must never share state).
type SchematicRouter struct {
	ProjectID     string
	LeaseTTL      time.Duration
	ForceReadOnly bool

	// AccountID/Quota mirror SessionRouter's own fields exactly (same
	// ISS-10 counter, same schematic_commands log this router owns) -- see
	// SessionRouter's doc comment on these fields for the nil-Quota /
	// post-construction-set rationale.
	AccountID string
	Quota     *store.QuotaStore

	sess  *schsession.Session
	lease *store.LeaseStore
	log   *store.SchematicCommandLog

	mu    sync.Mutex
	conns map[*Conn]*schConnState
	// currentFenceToken (ISS-09) mirrors SessionRouter.currentFenceToken --
	// see that field's doc comment.
	currentFenceToken uint64
}

// NewSchematicRouter builds a router around an already-parsed schematic
// session. lease must have been built with store.NewSchematicLeaseStore so
// it acts against the schematic's own lease columns, not the board's.
func NewSchematicRouter(sess *schsession.Session, lease *store.LeaseStore, log *store.SchematicCommandLog, leaseTTL time.Duration) *SchematicRouter {
	return &SchematicRouter{
		ProjectID: sess.ProjectID,
		LeaseTTL:  leaseTTL,
		sess:      sess,
		lease:     lease,
		log:       log,
		conns:     make(map[*Conn]*schConnState),
	}
}

// Session returns the underlying session, e.g. for a save endpoint outside
// the WS protocol to call Session().Snapshot() directly.
func (r *SchematicRouter) Session() *schsession.Session { return r.sess }

// Attach registers c with the router, attempts to acquire the write lease,
// and sends LEASE followed by a single SCHEMATIC_LOAD JSON frame -- unlike
// the board's BOARD_LOAD (binary buffers, needed at PCB geometry scale),
// this platform's own schematic scale (hundreds of symbols, per
// docs/history/plan/phase_03.md §4's own "200 symbols <= 1.0s" target) doesn't
// need a binary buffer protocol, so the whole view model is one JSON frame,
// reusing internal/schview.Extract exactly as the render-only viewer
// (Slice 1) already does over plain HTTP.
func (r *SchematicRouter) Attach(ctx context.Context, c *Conn) {
	r.mu.Lock()
	r.conns[c] = &schConnState{}
	r.mu.Unlock()

	if r.ForceReadOnly {
		r.setWritable(c, false)
		r.send(c, LeaseFrame{Type: "LEASE", WriteAccess: false})
		r.sendSchematicLoad(c)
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

		// ISS-07 (see ws.SessionRouter.Attach's identical comment for the
		// full rationale): a real handoff to c from a different, non-empty
		// previous holder must clear the schematic session's own undo/redo
		// history too.
		if previousHolder != "" && previousHolder != c.ID {
			r.sess.ClearUndoHistory()
		}
	}
	r.send(c, frame)
	r.sendSchematicLoad(c)
	if writable {
		go r.renewLeaseUntilClosed(c)
	}
}

// renewLeaseUntilClosed is SessionRouter's own renewLeaseUntilClosed,
// mirrored here against this router's own SchematicLeaseStore -- see that
// method's doc comment for the real "two silent writers" risk this closes.
func (r *SchematicRouter) renewLeaseUntilClosed(c *Conn) {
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
			r.mu.Lock()
			r.currentFenceToken = info.FenceToken
			r.mu.Unlock()
		}
	}
}

func (r *SchematicRouter) sendSchematicLoad(c *Conn) {
	r.mu.Lock()
	serialized, docVersion := r.sess.Snapshot()
	r.mu.Unlock()

	doc, err := schview.ParseSource(context.Background(), serialized)
	if err != nil {
		r.send(c, ErrorFrame{Type: "ERROR", Code: "internal_error", Detail: "failed to build schematic load frame", Fatal: true})
		return
	}
	sch, err := schview.Extract(doc)
	if err != nil {
		r.send(c, ErrorFrame{Type: "ERROR", Code: "internal_error", Detail: "failed to build schematic load frame", Fatal: true})
		return
	}

	// Best-effort, same rationale as SessionRouter.sendBoardLoad's own
	// MaxCommandID lookup: a failure here shouldn't block SCHEMATIC_LOAD
	// itself, so last_command_id just stays 0 on error.
	maxCmdCtx, maxCmdCancel := context.WithTimeout(context.Background(), dbTimeout)
	lastCommandID, err := r.log.MaxCommandID(maxCmdCtx, r.ProjectID)
	maxCmdCancel()
	if err != nil {
		log.Printf("ws: MaxCommandID(%s): %v", r.ProjectID, err)
	}

	r.send(c, map[string]any{
		"type":            "SCHEMATIC_LOAD",
		"doc_version":     docVersion,
		"schematic":       sch,
		"last_command_id": lastCommandID,
	})
}

// Detach releases the write lease if c held it and stops tracking c.
func (r *SchematicRouter) Detach(ctx context.Context, c *Conn) {
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
	_ = r.lease.Release(ctx, r.ProjectID, c.ID)
}

func (r *SchematicRouter) setWritable(c *Conn, writable bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if st, ok := r.conns[c]; ok {
		st.writable = writable
	}
}

// HandleEnvelope processes one decoded client->server schematic command --
// same locked-section/resync-after-unlock structure as
// SessionRouter.HandleEnvelope (see that method's own doc comment for why
// sendSchematicLoad, like sendBoardLoad, must run after r.mu is released).
func (r *SchematicRouter) HandleEnvelope(ctx context.Context, c *Conn, env SchEnvelope) {
	r.mu.Lock()
	st, ok := r.conns[c]
	r.mu.Unlock()
	if !ok {
		return
	}

	if !st.limiter.allow(time.Now()) {
		r.sendNack(c, env.Seq, NackRateLimited, "")
		return
	}

	resync := r.handleEnvelopeLocked(ctx, c, env, st)
	if resync {
		r.sendSchematicLoad(c)
	}
}

func (r *SchematicRouter) handleEnvelopeLocked(ctx context.Context, c *Conn, env SchEnvelope, st *schConnState) (resync bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if env.Seq != 0 && env.Seq <= st.lastSeq {
		r.sendAck(c, env.Seq, "", "", nil, 0)
		return false
	}

	if !st.writable {
		r.sendNack(c, env.Seq, NackNoWriteLease, "")
		return false
	}
	// ISS-09: see SessionRouter.handleEnvelopeLocked's identical check for
	// the full rationale.
	if env.FenceToken != r.currentFenceToken {
		r.sendNack(c, env.Seq, NackNoWriteLease, "stale fence token")
		return false
	}
	if env.DocVersion != r.sess.DocVersion {
		r.sendNack(c, env.Seq, NackStaleVersion, "")
		r.send(c, SchResyncFrame{Type: "RESYNC", DocVersion: r.sess.DocVersion})
		return true
	}

	resolved, commandID, err := r.applyLocked(ctx, env)
	if err != nil {
		st.lastSeq = env.Seq
		r.nackForError(c, env.Seq, err)
		return false
	}
	st.lastSeq = env.Seq

	r.sendAck(c, env.Seq, resolved.Action, resolved.TargetUUID, resolved.Parameters, commandID)
	r.broadcastPatchLocked(c, resolved, commandID)
	return false
}

// applyLocked applies env to the session and appends it to the log before
// returning -- same fixed-order/rollback-on-log-failure discipline as
// SessionRouter.applyLocked (see that method's own doc comment for BUG-001,
// the specific failure this rollback exists to prevent). Also returns the
// log row's server-assigned command_id (0 on any error path), same
// rationale as SessionRouter.applyLocked's own doc comment.
func (r *SchematicRouter) applyLocked(ctx context.Context, env SchEnvelope) (SchEnvelope, uint64, error) {
	resolved := env
	logTargetUUID := env.TargetUUID
	rollbackKind := schsession.RollbackForward

	switch env.Action {
	case SchActionUndo:
		rollbackKind = schsession.RollbackUndo
		targetUUID, action, params, err := r.sess.Undo()
		if err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved = SchEnvelope{Seq: env.Seq, DocVersion: env.DocVersion, Action: SchAction(action), TargetUUID: targetUUID, Parameters: params}
	case SchActionRedo:
		rollbackKind = schsession.RollbackRedo
		targetUUID, action, params, err := r.sess.Redo()
		if err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved = SchEnvelope{Seq: env.Seq, DocVersion: env.DocVersion, Action: SchAction(action), TargetUUID: targetUUID, Parameters: params}
	case SchActionMoveSymbol:
		var p MoveSymbolParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		if err := r.sess.Apply(env.TargetUUID, schsession.MoveCommand{X: p.X, Y: p.Y}); err != nil {
			return SchEnvelope{}, 0, err
		}
	case SchActionRotateSymbol:
		var p RotateSymbolParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		if err := r.sess.Apply(env.TargetUUID, schsession.RotateCommand{Angle: p.Angle}); err != nil {
			return SchEnvelope{}, 0, err
		}
	case SchActionMirrorSymbol:
		var p MirrorSymbolParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		if err := r.sess.Apply(env.TargetUUID, schsession.MirrorCommand{Axis: p.Axis}); err != nil {
			return SchEnvelope{}, 0, err
		}
	case SchActionCreateWire:
		var p CreateWireParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		newUUID := schsession.NewUUID()
		if err := r.sess.CreateWire(newUUID, schsession.CreateWireParams{StartX: p.StartX, StartY: p.StartY, EndX: p.EndX, EndY: p.EndY}); err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case SchActionCreateJunction:
		var p CreateJunctionParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		newUUID := schsession.NewUUID()
		if err := r.sess.CreateJunction(newUUID, schsession.CreateJunctionParams{X: p.X, Y: p.Y}); err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case SchActionCreateLabel:
		var p CreateLabelParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		newUUID := schsession.NewUUID()
		if err := r.sess.CreateLabel(newUUID, schsession.CreateLabelParams{Text: p.Text, X: p.X, Y: p.Y, Angle: p.Angle}); err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case SchActionCreateNoConnect:
		var p CreateNoConnectParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		newUUID := schsession.NewUUID()
		if err := r.sess.CreateNoConnect(newUUID, schsession.CreateNoConnectParams{X: p.X, Y: p.Y}); err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case SchActionCreateSymbol:
		var p CreateSymbolParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		newUUID := schsession.NewUUID()
		if err := r.sess.CreateSymbol(newUUID, schsession.CreateSymbolParams{
			SymbolID: p.SymbolID, X: p.X, Y: p.Y, Angle: p.Angle, Mirror: p.Mirror, Unit: p.Unit, Reference: p.Reference,
		}); err != nil {
			return SchEnvelope{}, 0, err
		}
		resolved.TargetUUID = newUUID
		logTargetUUID = newUUID
	case SchActionDeleteObject:
		if err := r.sess.DeleteObject(env.TargetUUID); err != nil {
			return SchEnvelope{}, 0, err
		}
	case SchActionEditObject:
		var p SchEditObjectParams
		if err := json.Unmarshal(env.Parameters, &p); err != nil {
			return SchEnvelope{}, 0, errSchInvalidParams
		}
		if err := r.sess.EditObject(env.TargetUUID, schsession.EditObjectParams{
			Reference: p.Reference, Value: p.Value, Footprint: p.Footprint, Datasheet: p.Datasheet, Text: p.Text,
		}); err != nil {
			return SchEnvelope{}, 0, err
		}
	default:
		return SchEnvelope{}, 0, errSchInvalidParams
	}

	params := env.Parameters
	if params == nil {
		params = json.RawMessage("{}")
	}
	commandID, err := r.log.Append(ctx, r.ProjectID, env.Seq, string(env.Action), logTargetUUID, params, r.sess.DocVersion)
	if err != nil {
		if rbErr := r.sess.RollbackLastMutation(rollbackKind); rbErr != nil {
			log.Printf("ws: CRITICAL: schematic session %s rollback after log-append failure also failed (session/log now diverged): log error=%v rollback error=%v", r.ProjectID, err, rbErr)
		}
		return SchEnvelope{}, 0, err
	}
	r.incrementCommandRows(ctx)
	return resolved, commandID, nil
}

// incrementCommandRows is SessionRouter's own method, mirrored here against
// this router's AccountID/Quota (ISS-10) -- see that method's doc comment.
func (r *SchematicRouter) incrementCommandRows(ctx context.Context) {
	if r.Quota == nil {
		return
	}
	if err := r.Quota.IncrementCommandRows(ctx, r.AccountID, 1); err != nil {
		log.Printf("ws: failed to increment command_rows_used for account %s (project %s): %v", r.AccountID, r.ProjectID, err)
	}
}

var errSchInvalidParams = errors.New("ws: invalid schematic parameters")

func (r *SchematicRouter) nackForError(c *Conn, seq uint64, err error) {
	switch {
	case errors.Is(err, schsession.ErrUnknownTarget):
		r.sendNack(c, seq, NackUnknownTarget, "")
	case errors.Is(err, schsession.ErrNothingToUndo), errors.Is(err, schsession.ErrNothingToRedo):
		r.sendNack(c, seq, NackInvalidParams, err.Error())
	case errors.Is(err, schsession.ErrUnknownSymbol):
		r.sendNack(c, seq, NackInvalidParams, err.Error())
	case errors.Is(err, errSchInvalidParams):
		r.sendNack(c, seq, NackInvalidParams, "")
	default:
		r.sendNack(c, seq, NackInvalidParams, err.Error())
	}
}

func (r *SchematicRouter) broadcastPatchLocked(origin *Conn, env SchEnvelope, commandID uint64) {
	patch := SchPatchFrame{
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

func (r *SchematicRouter) sendAck(c *Conn, seq uint64, action SchAction, targetUUID string, parameters json.RawMessage, commandID uint64) {
	r.send(c, SchAckFrame{Type: "ACK", Seq: seq, DocVersion: r.sess.DocVersion, Action: action, TargetUUID: targetUUID, Parameters: parameters, CommandID: commandID})
}

func (r *SchematicRouter) sendNack(c *Conn, seq uint64, reason NackReason, detail string) {
	r.send(c, SchNackFrame{Type: "NACK", Seq: seq, Reason: reason, Detail: detail})
}

// HandleConnect implements Handler.
func (r *SchematicRouter) HandleConnect(c *Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	r.Attach(ctx, c)
}

// HandleMessage implements Handler.
func (r *SchematicRouter) HandleMessage(c *Conn, msg []byte) {
	// RELOAD is a lightweight, lease-free client->server request: "resend
	// the current live view model on this same connection," used by the
	// frontend after any CREATE_*/DELETE_OBJECT/EDIT_OBJECT/UNDO/REDO
	// mutation (schematic engine.ts's own refreshFromServer). It exists
	// specifically so that path doesn't have to reconnect (acquire/release
	// the write lease again) just to see its own just-applied mutation
	// reflected in the view model -- an earlier draft did reconnect for
	// this, which raced the old connection's asynchronous lease release
	// (HandleClose -> Detach) against the new connection's lease Acquire,
	// intermittently leaving the client stuck read-only after its own
	// successful mutation (caught by real browser verification: the
	// Select tool went permanently disabled after a CREATE_SYMBOL).
	// Checked before decoding as a mutation SchEnvelope, which has no
	// "type" field of its own on the wire (only server->client frames do).
	var probe struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(msg, &probe); err == nil && probe.Type == "RELOAD" {
		r.sendSchematicLoad(c)
		return
	}

	var env SchEnvelope
	if err := json.Unmarshal(msg, &env); err != nil {
		r.send(c, ErrorFrame{Type: "ERROR", Code: "invalid_params", Detail: "malformed envelope", Fatal: false})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	r.HandleEnvelope(ctx, c, env)
}

// HandleClose implements Handler.
func (r *SchematicRouter) HandleClose(c *Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()
	r.Detach(ctx, c)
}

func (r *SchematicRouter) send(c *Conn, frame any) {
	b, err := json.Marshal(frame)
	if err != nil {
		return
	}
	c.Send(b)
}
