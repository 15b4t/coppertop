// Package auth implements Phase 2's real account system (docs/history/plan/phase_02.md),
// replacing Phase 1's single-dev-user
// stub. It owns signup, email verification, login/logout session tokens, and
// password reset, all behind the FromRequest/FromWSRequest/Owns interface
// shape the rest of the codebase (internal/ws, cmd/server) already depends
// on -- the shape that Phase 1's stub doc comment flagged as the contract
// to preserve.
//
// Passwords are hashed with bcrypt. Session, email-verification, and
// password-reset tokens are all high-entropy random bearer tokens; only
// their SHA-256 digest is ever persisted (tokens.go), so a database read
// alone cannot recover a usable token.
package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
)

// Session tokens last 30 days with no sliding renewal in this phase -- a
// user is asked to log in again after expiry, matching how Phase 1's write
// lease already accepted a simple, fixed expiry rather than building
// refresh-token machinery no requirement asked for.
const sessionTTL = 30 * 24 * time.Hour

// Email verification and password reset links are short-lived: 24h and 1h
// respectively -- the reset token is tighter since it grants a password
// change, not just an unlock of an already-created account.
const (
	emailVerificationTTL = 24 * time.Hour
	passwordResetTTL     = 1 * time.Hour
)

// Service is the account system's entry point. One Service is shared across
// every request; it holds no per-request state.
type Service struct {
	pool *pgxpool.Pool
	mail mail.Sender
}

// New builds a Service backed by pool for storage and sender for outbound
// verification/reset email.
func New(pool *pgxpool.Pool, sender mail.Sender) *Service {
	return &Service{pool: pool, mail: sender}
}

// FromRequest extracts and validates a bearer session token from r's
// Authorization header (docs/architecture/session-and-protocol.md's
// "Authorization and tenancy": validated before WS upgrade, not after --
// this function is also the HTTP-handler path, which enforces the same
// rule for every REST endpoint).
func (s *Service) FromRequest(r *http.Request) (accountID string, ok bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	return s.authenticate(r.Context(), strings.TrimPrefix(h, prefix))
}

// FromWSRequest is FromRequest plus a fallback to a session_token query
// parameter. Browsers cannot set arbitrary headers on a WebSocket handshake
// -- only the URL and cookies are available -- so the engine's WS client has
// no way to send an Authorization header at all. This is the standard,
// documented workaround for that constraint, used only for the WS upgrade
// route; every other endpoint stays header-only.
func (s *Service) FromWSRequest(r *http.Request) (accountID string, ok bool) {
	if accountID, ok := s.FromRequest(r); ok {
		return accountID, ok
	}
	return s.authenticate(r.Context(), r.URL.Query().Get("session_token"))
}

// authenticate validates a raw bearer token against the sessions table,
// rejecting expired sessions.
func (s *Service) authenticate(ctx context.Context, token string) (accountID string, ok bool) {
	if token == "" {
		return "", false
	}
	err := s.pool.QueryRow(ctx, `
		SELECT account_id FROM sessions
		WHERE token_hash = $1 AND expires_at > now()
	`, hashToken(token)).Scan(&accountID)
	if err != nil {
		return "", false
	}
	return accountID, true
}

// Owns reports whether accountID may access projectID. Enforced at the
// storage layer (a direct query), not by convention (R-ACC-4, S2-6) --
// callers must not substitute a cached or client-supplied ownership claim.
func (s *Service) Owns(ctx context.Context, accountID, projectID string) bool {
	var exists bool
	err := s.pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1 AND account_id = $2)
	`, projectID, accountID).Scan(&exists)
	return err == nil && exists
}
