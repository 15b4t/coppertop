// Package auth is a Phase 1 stub, not a design to build on: a single fixed
// dev user, authenticated by a shared API key, standing in for the real
// session authentication and per-project membership that §7.3
// (docs/architecture/phase_01.md) assumes exist but never designs. It
// exists so the WS-upgrade authorization step and project ownership checks
// have something real to call, letting the lease/session/protocol work be
// built and tested end-to-end. Replacing this with real auth is an
// explicit, tracked follow-up, not an afterthought -- it is Phase 2's R-ACC
// requirements (docs/plan/phase_02.md §5.5), not yet implemented as of this
// comment. The interface shape here (FromRequest/FromWSRequest, Owns)
// is what a real implementation needs to preserve.
package auth

import (
	"crypto/subtle"
	"net/http"
	"os"
	"strings"
)

// DevUserID is the one and only user this stub recognizes.
const DevUserID = "dev-user"

// expectedAPIKey reads the configured dev key. There is no compiled-in
// default: an unset DEV_API_KEY means authentication always fails, so a
// misconfigured deployment fails closed instead of accepting a well-known
// key baked into the source.
func expectedAPIKey() (string, bool) {
	key := os.Getenv("DEV_API_KEY")
	return key, key != ""
}

// Authenticate validates presented against the configured dev API key
// in constant time and returns DevUserID on success.
func Authenticate(presented string) (userID string, ok bool) {
	expected, configured := expectedAPIKey()
	if !configured || presented == "" {
		return "", false
	}
	if subtle.ConstantTimeCompare([]byte(presented), []byte(expected)) == 1 {
		return DevUserID, true
	}
	return "", false
}

// FromRequest extracts and validates a bearer token from r's Authorization
// header (§7.3: validated before WS upgrade, not after).
func FromRequest(r *http.Request) (userID string, ok bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	return Authenticate(strings.TrimPrefix(h, prefix))
}

// FromWSRequest is FromRequest plus a fallback to an api_key query
// parameter. Browsers cannot set arbitrary headers on a WebSocket
// handshake -- only the URL and cookies are available -- so the engine's
// WS client has no way to send an Authorization header at all. This is the
// standard, documented workaround for that constraint, used only for the
// WS upgrade route; every other endpoint stays header-only.
func FromWSRequest(r *http.Request) (userID string, ok bool) {
	if userID, ok := FromRequest(r); ok {
		return userID, ok
	}
	return Authenticate(r.URL.Query().Get("api_key"))
}

// Owns reports whether userID may access a project. Every project is owned
// by DevUserID in this stub; real per-project membership (§7.3) replaces
// this check later without changing call sites' shape.
func Owns(userID, _ string) bool {
	return userID == DevUserID
}
