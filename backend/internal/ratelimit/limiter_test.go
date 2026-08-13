package ratelimit

import (
	"testing"
	"time"
)

func TestAllowWithinLimit(t *testing.T) {
	l := New(3, time.Second)
	for i := 0; i < 3; i++ {
		if !l.Allow("acct-1") {
			t.Errorf("Allow call %d = false, want true", i)
		}
	}
	if l.Allow("acct-1") {
		t.Error("Allow after limit exhausted = true, want false")
	}
}

func TestAllowIsPerKey(t *testing.T) {
	l := New(1, time.Second)
	if !l.Allow("acct-1") {
		t.Fatal("first Allow(acct-1) = false, want true")
	}
	if !l.Allow("acct-2") {
		t.Error("Allow(acct-2) = false, want true -- limiter must not share budget across keys")
	}
	if l.Allow("acct-1") {
		t.Error("second Allow(acct-1) = true, want false")
	}
}

func TestAllowResetsAfterWindow(t *testing.T) {
	l := New(1, 10*time.Millisecond)
	now := time.Now()
	if !l.allowAt("acct-1", now) {
		t.Fatal("first call = false, want true")
	}
	if l.allowAt("acct-1", now) {
		t.Fatal("second call within window = true, want false")
	}
	if !l.allowAt("acct-1", now.Add(11*time.Millisecond)) {
		t.Error("call after window elapsed = false, want true")
	}
}
