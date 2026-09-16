package session

import (
	"encoding/json"
	"fmt"

	"github.com/15b4t/pcb_design_ai/backend/internal/zonefill"
)

// currentFillAlgorithmVersion is a test-only comparison seam: replayOne's
// ActionCreateZone case compares a logged row's stored zonefill.FillAlgorithmVersion
// against this variable, not the constant directly, so a test can simulate
// "the zonefill algorithm has since changed" (TestReplayCreateZoneUsesStoredGeometryOnVersionMismatch,
// reconstruct_test.go) without needing an actual second Fill implementation
// -- there's no other way to fake a version bump from outside
// internal/zonefill. Production code never assigns to this; it always
// equals zonefill.FillAlgorithmVersion.
var currentFillAlgorithmVersion = zonefill.FillAlgorithmVersion

// ReplayEntry is one logged command, enough to reapply it deterministically
// (see docs/architecture/storage-and-revisions.md's "Replay purity"). It
// mirrors store.LoggedCommand but session doesn't import store
// (same domain/infra split as with ws -- see package doc comment), so
// callers convert.
type ReplayEntry struct {
	Action     string
	TargetUUID string
	Params     json.RawMessage
}

// Replay reapplies entries against s in order, exactly reproducing the
// doc_version and AST state a live session would have reached applying the
// same commands one at a time. Recovery is: re-parse the immutable source
// (or latest saved revision) into a fresh Session, then Replay the
// session_commands log to reach the recorded doc_version (see
// docs/architecture/storage-and-revisions.md's "Replay purity").
func Replay(s *Session, entries []ReplayEntry) error {
	for _, e := range entries {
		if err := replayOne(s, e); err != nil {
			return fmt.Errorf("session: replay seq for action %s: %w", e.Action, err)
		}
	}
	return nil
}

func replayOne(s *Session, e ReplayEntry) error {
	switch e.Action {
	case ActionMoveComponent:
		var p struct{ X, Y float64 }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, MoveCommand{X: p.X, Y: p.Y})
	case ActionRotateComponent:
		var p struct{ Angle float64 }
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.Apply(e.TargetUUID, RotateCommand{Angle: p.Angle})
	case ActionFlipComponent:
		return s.Apply(e.TargetUUID, FlipCommand{})
	case ActionCreateTrace:
		// e.TargetUUID is the server-assigned identity already recorded at
		// the time this was first applied -- replay
		// reuses it rather than generating a fresh one, so the
		// reconstructed tree is byte-identical to the original.
		var p CreateSegmentParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateSegment(e.TargetUUID, p)
	case ActionCreateVia:
		var p CreateViaParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateVia(e.TargetUUID, p)
	case ActionCreateFootprint:
		// Replay reuses e.TargetUUID (the footprint's own originally
		// server-assigned identity); CreateFootprint's sub-element
		// (pad/fp_text) identities are derived from that same UUID
		// (kicad.NewDeterministicUUID, restyleSubElementIdentities), not
		// randomly generated, so replay reproduces the exact same
		// sub-element UUIDs the original live call did. Previously these
		// were random per call (footprintlib.Instantiate never persists
		// them), which silently broke reconstructRevision's byte-for-byte
		// verification (cmd/server/handlers.go) for any project containing a
		// session-created footprint -- fixed, not merely disclosed, per
		// kicad.NewDeterministicUUID's own doc comment.
		var p CreateFootprintParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateFootprint(e.TargetUUID, p)
	case ActionCreateZone:
		// Replay-determinism fix (ISS-05): a logged CREATE_ZONE row carries
		// (since internal/ws/router.go's applyLocked started merging it in)
		// a "zone_fill" extension -- the zonefill.FillAlgorithmVersion that
		// computed the ORIGINAL live call's fill, plus the fill itself
		// (StoredZoneFill, create_zone.go). Only when that stored version
		// still matches THIS build's algorithm is it safe to just re-run
		// Fill() against whatever vias/segments exist in the document at
		// replay time (deterministic, because replay always reaches the
		// same intermediate board states in the same order for this
		// project's strictly linear session_commands log) -- see
		// docs/architecture/storage-and-revisions.md's "Replay purity"
		// section for why version-gating, not "replay is always linear", is the actual
		// safety argument. A row logged before this fix existed carries no
		// "zone_fill" field at all; that's treated the same as a version
		// match (recompute), since there is no stored geometry to fall
		// back to for it anyway.
		var p CreateZoneParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		var ext struct {
			ZoneFill *StoredZoneFill `json:"zone_fill"`
		}
		if err := json.Unmarshal(e.Params, &ext); err != nil {
			return err
		}
		if ext.ZoneFill != nil && ext.ZoneFill.Version != currentFillAlgorithmVersion {
			// The algorithm has moved on since this row's fill was
			// computed: recomputing now would silently reproduce DIFFERENT
			// geometry than what the user's board actually contained.
			// Reconstruct the zone node directly from the STORED geometry
			// instead -- zonefill.Fill is never called on this path.
			return s.createZoneWithGeometry(e.TargetUUID, p, ext.ZoneFill.toResult())
		}
		// Replay only needs to reconstruct the document; the degraded flag
		// this call recomputes is not re-persisted here (the original
		// live call already recorded it in this same log row's params_json,
		// see applyLocked/Fix 3) and replay does not append new log rows.
		_, err := s.CreateZoneWithFillResult(e.TargetUUID, p)
		return err
	case ActionCreateGraphic:
		var p CreateGraphicParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateGraphic(e.TargetUUID, p)
	case ActionCreateText:
		var p CreateTextParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.CreateText(e.TargetUUID, p)
	case ActionDeleteObject:
		return s.DeleteObject(e.TargetUUID)
	case ActionEditObject:
		var p EditObjectParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.EditObject(e.TargetUUID, p)
	case ActionSetLocked:
		var p SetLockedParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		return s.SetLocked(e.TargetUUID, p.Locked)
	case ActionDuplicateObject:
		// Replay reuses e.TargetUUID (the copy's own originally
		// server-assigned identity) as DuplicateObject's identity param,
		// not SourceUUID -- the source is a separate field inside p,
		// looked up fresh each replay (it must still exist at the point in
		// the log this entry replays to, same as any other reference to an
		// existing object).
		var p DuplicateObjectParams
		if err := json.Unmarshal(e.Params, &p); err != nil {
			return err
		}
		_, _, err := s.DuplicateObject(e.TargetUUID, p.SourceUUID, p.DX, p.DY)
		return err
	case ActionUndo:
		_, _, _, err := s.Undo()
		return err
	case ActionRedo:
		_, _, _, err := s.Redo()
		return err
	default:
		return fmt.Errorf("unknown action %q", e.Action)
	}
}
