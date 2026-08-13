package ws

import (
	"context"
	"net/http"
	"strings"
)

// testAuthorizer is a minimal Authorizer stand-in for tests that exercise
// hub/conn transport plumbing, not real account/ownership logic (that lives
// in internal/auth's own tests and cmd/server's end-to-end tests). It
// accepts exactly "Bearer test-key" and grants ownership of every project to
// the resulting fixed account, mirroring the shape Phase 1's dev-stub auth
// package used to provide directly.
type testAuthorizer struct{}

func (testAuthorizer) FromWSRequest(r *http.Request) (accountID string, ok bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, prefix) && strings.TrimPrefix(h, prefix) == "test-key" {
		return "test-account", true
	}
	return "", false
}

func (testAuthorizer) Owns(_ context.Context, accountID, _ string) bool {
	return accountID == "test-account"
}
