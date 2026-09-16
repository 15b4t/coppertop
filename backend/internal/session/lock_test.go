package session

import (
	"errors"
	"testing"

	"github.com/15b4t/pcb_design_ai/backend/internal/kicad"
)

func TestSetLockedTogglesAndGatesMove(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.SetLocked(testUUID, true); err != nil {
		t.Fatal(err)
	}
	if !kicad.FootprintLocked(s.Index[testUUID]) {
		t.Error("expected footprint to be locked")
	}
	if s.DocVersion != 1 {
		t.Errorf("DocVersion = %d, want 1", s.DocVersion)
	}

	// A locked footprint still refuses MOVE/ROTATE/FLIP.
	if err := s.Apply(testUUID, MoveCommand{X: 1, Y: 1}); !errors.Is(err, ErrLocked) {
		t.Errorf("Apply(Move) on a locked footprint = %v, want ErrLocked", err)
	}

	// But SetLocked itself must work regardless of current state --
	// unlocking it is the one mutation allowed on an already-locked
	// footprint.
	if err := s.SetLocked(testUUID, false); err != nil {
		t.Fatal(err)
	}
	if kicad.FootprintLocked(s.Index[testUUID]) {
		t.Error("expected footprint to be unlocked")
	}

	// Now MOVE should succeed.
	if err := s.Apply(testUUID, MoveCommand{X: 5, Y: 5}); err != nil {
		t.Errorf("Apply(Move) after unlocking: %v", err)
	}
}

func TestSetLockedUndoRedo(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.SetLocked(testUUID, true); err != nil {
		t.Fatal(err)
	}

	if _, _, _, err := s.Undo(); err != nil {
		t.Fatal(err)
	}
	if kicad.FootprintLocked(s.Index[testUUID]) {
		t.Error("expected unlocked after undoing the lock")
	}

	if _, _, _, err := s.Redo(); err != nil {
		t.Fatal(err)
	}
	if !kicad.FootprintLocked(s.Index[testUUID]) {
		t.Error("expected locked again after redoing")
	}
}

func TestSetLockedRejectsUnknownTarget(t *testing.T) {
	s := newTestSession(t, testBoard())

	if err := s.SetLocked("not-a-real-uuid", true); !errors.Is(err, ErrUnknownTarget) {
		t.Errorf("SetLocked(unknown uuid) = %v, want ErrUnknownTarget", err)
	}
}

func TestSetLockedRejectsNonFootprint(t *testing.T) {
	s := newTestSession(t, `(kicad_pcb (net 0 "") (segment (start 0 0) (end 1 1) (width 0.25) (net 0)
		(uuid "`+testUUID+`")))`)

	if err := s.SetLocked(testUUID, true); !errors.Is(err, ErrNotAFootprint) {
		t.Errorf("SetLocked(segment) = %v, want ErrNotAFootprint", err)
	}
}
