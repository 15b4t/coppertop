package auth

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
)

// RequestPasswordReset sends a reset link if email belongs to an account,
// and returns nil either way -- the caller must not be able to distinguish
// "sent" from "no such account" (that distinction is exactly how account
// enumeration attacks work), so a lookup miss is deliberately not an error.
func (s *Service) RequestPasswordReset(ctx context.Context, email string) error {
	email = normalizeEmail(email)

	var accountID string
	err := s.pool.QueryRow(ctx, `SELECT id FROM accounts WHERE email = $1`, email).Scan(&accountID)
	if err != nil {
		return nil // no such account; behave identically to the success path
	}

	raw, hash, err := newToken()
	if err != nil {
		return fmt.Errorf("generating reset token: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO password_resets (token_hash, account_id, expires_at)
		VALUES ($1, $2, $3)
	`, hash, accountID, time.Now().Add(passwordResetTTL))
	if err != nil {
		return fmt.Errorf("recording reset token: %w", err)
	}

	return s.mail.Send(ctx, mail.Message{
		To:      email,
		Subject: "Reset your password",
		Body:    fmt.Sprintf("Reset your password: /api/auth/password-reset/confirm?token=%s", raw),
	})
}

// ResetPassword consumes a reset token and sets newPassword. Every existing
// session for the account is invalidated (DELETE FROM sessions) -- a
// password reset is exactly the moment an attacker who had an old session
// alive should be logged out, not left holding a still-valid token.
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string) error {
	if token == "" {
		return ErrInvalidToken
	}
	if err := validatePassword(newPassword); err != nil {
		return err
	}

	var accountID string
	err := s.pool.QueryRow(ctx, `
		SELECT account_id FROM password_resets
		WHERE token_hash = $1 AND expires_at > now() AND consumed_at IS NULL
	`, hashToken(token)).Scan(&accountID)
	if err != nil {
		return ErrInvalidToken
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hashing password: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("beginning tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `UPDATE accounts SET password_hash = $1 WHERE id = $2`, string(hash), accountID); err != nil {
		return fmt.Errorf("updating password: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE password_resets SET consumed_at = now() WHERE token_hash = $1`, hashToken(token)); err != nil {
		return fmt.Errorf("consuming reset token: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE account_id = $1`, accountID); err != nil {
		return fmt.Errorf("invalidating sessions: %w", err)
	}
	return tx.Commit(ctx)
}
