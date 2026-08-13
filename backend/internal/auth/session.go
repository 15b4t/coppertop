package auth

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Login validates email/password and creates a new session, returning the
// raw bearer token (never stored -- only its hash is, per tokens.go).
func (s *Service) Login(ctx context.Context, email, password string) (token string, accountID string, err error) {
	email = normalizeEmail(email)

	var hash string
	err = s.pool.QueryRow(ctx,
		`SELECT id, password_hash FROM accounts WHERE email = $1`, email,
	).Scan(&accountID, &hash)
	if err != nil {
		return "", "", ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return "", "", ErrInvalidCredentials
	}

	raw, hashed, err := newToken()
	if err != nil {
		return "", "", fmt.Errorf("generating session token: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO sessions (token_hash, account_id, expires_at) VALUES ($1, $2, $3)
	`, hashed, accountID, time.Now().Add(sessionTTL))
	if err != nil {
		return "", "", fmt.Errorf("creating session: %w", err)
	}
	return raw, accountID, nil
}

// Logout deletes the session identified by the request's bearer token, if
// any. It never errors on an already-absent session -- logging out twice is
// not a failure.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hashToken(token))
	return err
}
