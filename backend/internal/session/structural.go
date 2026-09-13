package session

import (
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

// structuralOp is the inverse of a node insertion or removal (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol"). Unlike the session_commands log (which
// reconstructs equivalent state by replaying the original CREATE_*/
// DELETE_OBJECT commands again with their originally-assigned identity --
// see docs/architecture/storage-and-revisions.md's "Replay purity"), this holds a live kicad.Node pointer -- valid only within this
// process's lifetime, never serialized -- because the live undo/redo stack
// never needs to survive a restart; replay rebuilds it fresh by
// re-executing history from source.
type structuralOp struct {
	// insert is true if applying this op means re-inserting node (undoing
	// a delete, or redoing a create); false means removing it (undoing a
	// create, or redoing a delete).
	insert bool
	node   kicad.Node
	index  int // root.Children position to re-insert at; valid when insert is true
}

// NewUUID returns a fresh server-assigned identity for a CREATE_* action
// (see docs/architecture/session-and-protocol.md). Thin wrapper so callers (internal/ws) don't need to
// import internal/kicad directly, matching this package's existing
// boundary (ws only ever talks to session, never kicad, elsewhere too).
func NewUUID() string { return kicad.NewUUID() }

// CreateSegmentParams is the client-facing (and replay-facing) shape for
// CREATE_TRACE.
type CreateSegmentParams struct {
	StartX float64 `json:"start_x"`
	StartY float64 `json:"start_y"`
	EndX   float64 `json:"end_x"`
	EndY   float64 `json:"end_y"`
	Width  float64 `json:"width"`
	Layer  string  `json:"layer"`
	Net    int     `json:"net"`
}

// CreateSegment creates a new copper trace segment under identity (the
// server-assigned UUID): the live caller generates a fresh
// one via kicad.NewUUID(); replay instead passes the identity already
// recorded in session_commands (target_uuid), so the reconstructed tree is
// byte-identical to the original rather than inventing a new one.
func (s *Session) CreateSegment(identity string, p CreateSegmentParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectIdentityStyle(s.Doc.Root())
	shape := kicad.DetectNodeShape(s.Doc.Root())
	node := s.Doc.NewSegment(p.StartX, p.StartY, p.EndX, p.EndY, p.Width, p.Layer, p.Net, s.NetTable.Name(p.Net), s.NetTable.Synthesized(), identity, style, shape)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node
	s.recordAppearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateViaParams is the client-facing (and replay-facing) shape for
// CREATE_VIA.
type CreateViaParams struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Size   float64 `json:"size"`
	Drill  float64 `json:"drill"`
	Layer1 string  `json:"layer1"`
	Layer2 string  `json:"layer2"`
	Net    int     `json:"net"`
}

// CreateVia creates a new via under identity, same discipline as
// CreateSegment.
func (s *Session) CreateVia(identity string, p CreateViaParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectIdentityStyle(s.Doc.Root())
	shape := kicad.DetectNodeShape(s.Doc.Root())
	node := s.Doc.NewVia(p.X, p.Y, p.Size, p.Drill, p.Layer1, p.Layer2, p.Net, s.NetTable.Name(p.Net), s.NetTable.Synthesized(), identity, style, shape)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node
	s.recordAppearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateGraphicParams is the client-facing (and replay-facing) shape for
// CREATE_GRAPHIC. This first cut covers straight segments only (a
// (gr_line ...) node) -- board outline editing on Edge.Cuts uses this same
// action, since an outline segment is just a gr_line on that layer.
// Curved outline segments (gr_arc) are a disclosed, not-yet-built gap.
type CreateGraphicParams struct {
	StartX float64 `json:"start_x"`
	StartY float64 `json:"start_y"`
	EndX   float64 `json:"end_x"`
	EndY   float64 `json:"end_y"`
	Width  float64 `json:"width"`
	Layer  string  `json:"layer"`
}

// CreateGraphic creates a new board-level graphic line (a gr_line, e.g. an
// Edge.Cuts board-outline segment or silkscreen line) under identity, same
// discipline as CreateSegment.
func (s *Session) CreateGraphic(identity string, p CreateGraphicParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectIdentityStyle(s.Doc.Root())
	shape := kicad.DetectNodeShape(s.Doc.Root())
	node := s.Doc.NewGraphic(p.StartX, p.StartY, p.EndX, p.EndY, p.Width, p.Layer, identity, style, shape)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node
	s.recordAppearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// CreateTextParams is the client-facing (and replay-facing) shape for
// CREATE_TEXT (a board-level gr_text -- e.g. a silkscreen label, not a
// footprint's own reference/value field).
type CreateTextParams struct {
	Text      string  `json:"text"`
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Angle     float64 `json:"angle"`
	Layer     string  `json:"layer"`
	Height    float64 `json:"height"`
	Thickness float64 `json:"thickness"`
}

// CreateText creates a new board-level text object under identity, same
// discipline as CreateSegment. Text content is escaped via
// kicad.QuoteString -- arbitrary user text may contain quotes/backslashes/
// newlines, verified against a real multi-line gr_text in the corpus
// (kicad/create.go's QuoteString doc comment).
func (s *Session) CreateText(identity string, p CreateTextParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	style := kicad.DetectIdentityStyle(s.Doc.Root())
	shape := kicad.DetectNodeShape(s.Doc.Root())
	node := s.Doc.NewText(p.Text, p.X, p.Y, p.Angle, p.Layer, p.Height, p.Thickness, identity, style, shape)
	kicad.AppendTopLevel(s.Doc.Root(), node)
	s.Index[identity] = node
	s.recordAppearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: identity, structural: &structuralOp{insert: false, node: node}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// DeleteObject removes the node identified by targetUUID -- any of
// footprint, segment, or via (see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol" for the generic delete; more types
// join as CREATE_ZONE/CREATE_TEXT/CREATE_GRAPHIC land). Locked footprints
// are refused, matching Phase 1's existing rule;
// segment/via locking is not yet a verified file-format fact, so it isn't
// checked for those types.
func (s *Session) DeleteObject(targetUUID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	node, ok := s.Index[targetUUID]
	if !ok {
		return ErrUnknownTarget
	}
	if node.Head() == "footprint" && kicad.FootprintLocked(node) {
		return ErrLocked
	}

	index, ok := kicad.RemoveChild(s.Doc.Root(), node)
	if !ok {
		return ErrUnknownTarget
	}
	delete(s.Index, targetUUID)
	s.recordDisappearLocked(node)

	s.undoStack = append(s.undoStack, undoEntry{targetUUID: targetUUID, structural: &structuralOp{insert: true, node: node, index: index}})
	s.redoStack = nil
	s.DocVersion++
	return nil
}

// applyStructuralLocked applies entry.structural and returns its reverse
// plus what to report: a CREATE_* action + params when the outcome is "a
// node now exists" (redo of a create, or undo of a delete), DELETE_OBJECT
// when the outcome is "a node is now gone" (undo of a create, or redo of a
// delete) -- deliberately based on what actually happened, not on the
// original command's name, the same way restorePositionCommand still
// reports ActionMoveComponent for an undo (an existing convention -- see
// docs/architecture/session-and-protocol.md's "The object lifecycle
// protocol").
// Must be called with s.mu held.
func (s *Session) applyStructuralLocked(entry undoEntry) (reverse undoEntry, action, targetUUID string, params json.RawMessage, err error) {
	st := entry.structural
	if st.insert {
		kicad.InsertChildAt(s.Doc.Root(), st.node, st.index)
		s.Index[entry.targetUUID] = st.node
		s.recordAppearLocked(st.node)
		s.DocVersion++

		action, params, err = createActionAndParams(st.node, s.NetTable)
		if err != nil {
			return undoEntry{}, "", "", nil, err
		}
		return undoEntry{targetUUID: entry.targetUUID, structural: &structuralOp{insert: false, node: st.node}},
			action, entry.targetUUID, params, nil
	}

	index, ok := kicad.RemoveChild(s.Doc.Root(), st.node)
	if !ok {
		return undoEntry{}, "", "", nil, ErrUnknownTarget
	}
	delete(s.Index, entry.targetUUID)
	s.recordDisappearLocked(st.node)
	s.DocVersion++

	return undoEntry{targetUUID: entry.targetUUID, structural: &structuralOp{insert: true, node: st.node, index: index}},
		ActionDeleteObject, entry.targetUUID, json.RawMessage("{}"), nil
}

// createActionAndParams reports a re-inserted node the same way its
// original CREATE_* request would have, so a client's ACK/PATCH for "this
// node exists again" looks identical whether it arrived via a fresh
// CREATE_TRACE/CREATE_VIA or via an undo-of-delete/redo-of-create.
func createActionAndParams(node kicad.Node, nt *kicad.NetTable) (action string, params json.RawMessage, err error) {
	switch node.Head() {
	case "segment":
		startX, startY, endX, endY, width, layer, net, err := kicad.SegmentFields(node, nt)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateSegmentParams{StartX: startX, StartY: startY, EndX: endX, EndY: endY, Width: width, Layer: layer, Net: net})
		return ActionCreateTrace, b, err
	case "via":
		x, y, size, drill, l1, l2, net, err := kicad.ViaFields(node, nt)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateViaParams{X: x, Y: y, Size: size, Drill: drill, Layer1: l1, Layer2: l2, Net: net})
		return ActionCreateVia, b, err
	case "footprint":
		p, err := footprintFields(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(p)
		return ActionCreateFootprint, b, err
	case "zone":
		p, err := zoneFields(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(p)
		return ActionCreateZone, b, err
	case "gr_line":
		startX, startY, endX, endY, width, layer, err := kicad.GraphicFields(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateGraphicParams{StartX: startX, StartY: startY, EndX: endX, EndY: endY, Width: width, Layer: layer})
		return ActionCreateGraphic, b, err
	case "gr_text":
		text, x, y, angle, layer, height, thickness, err := kicad.TextFields(node)
		if err != nil {
			return "", nil, err
		}
		b, err := json.Marshal(CreateTextParams{Text: text, X: x, Y: y, Angle: angle, Layer: layer, Height: height, Thickness: thickness})
		return ActionCreateText, b, err
	default:
		return "", nil, fmt.Errorf("session: unsupported node kind %q for structural re-insertion", node.Head())
	}
}
