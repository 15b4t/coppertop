package assistant

import (
	"context"
	"fmt"
	"sync"
)

// FakeModel replays scripted responses, for deterministic CI of everything above the provider seam. It is
// never a stand-in for DRC or for measuring AI quality (AI non-negotiable 8).
type FakeModel struct {
	mu       sync.Mutex
	Name     string
	Script   []Response
	Requests []Request // every request received, in order
	next     int
}

// ID implements Model.
func (f *FakeModel) ID() string {
	if f.Name == "" {
		return "fake/scripted"
	}
	return f.Name
}

// Generate implements Model.
func (f *FakeModel) Generate(ctx context.Context, req Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, req)
	if f.next >= len(f.Script) {
		return Response{}, &Error{Class: ErrClassOther, Err: fmt.Errorf("fake model script exhausted after %d responses", len(f.Script))}
	}
	r := f.Script[f.next]
	f.next++
	return r, nil
}
