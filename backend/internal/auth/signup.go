package auth

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
)

// Signup creates a new account, hashes password with bcrypt, and sends a
// verification email (via the dev-stub or real mail.Sender). It returns the
// new account's ID. The account can log in immediately -- verification
// gates nothing functionally in this phase beyond accounts.email_verified_at
// being set for future use, matching the plan's minimal Phase 2 scope.
func (s *Service) Signup(ctx context.Context, email, password string) (accountID string, err error) {
	email = normalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return "", err
	}
	if err := validatePassword(password); err != nil {
		return "", err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hashing password: %w", err)
	}

	err = s.pool.QueryRow(ctx, `
		INSERT INTO accounts (email, password_hash) VALUES ($1, $2)
		RETURNING id
	`, email, string(hash)).Scan(&accountID)
	if err != nil {
		if isUniqueViolation(err) {
			return "", ErrEmailTaken
		}
		return "", fmt.Errorf("inserting account: %w", err)
	}

	if err := s.sendVerificationEmail(ctx, accountID, email); err != nil {
		// The account is already created; a failed send is not fatal to
		// signup (the user can request another verification email later,
		// once that endpoint exists) -- but it must not be silently lost,
		// so it's returned to the caller to log.
		return accountID, fmt.Errorf("account created but sending verification email failed: %w", err)
	}
	return accountID, nil
}

func (s *Service) sendVerificationEmail(ctx context.Context, accountID, email string) error {
	raw, hash, err := newToken()
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO email_verifications (token_hash, account_id, expires_at)
		VALUES ($1, $2, $3)
	`, hash, accountID, time.Now().Add(emailVerificationTTL))
	if err != nil {
		return err
	}
	return s.mail.Send(ctx, verificationMessage(email, raw))
}

func verificationMessage(email, token string) mail.Message {
	return mail.Message{
		To:      email,
		Subject: "Verify your email",
		Body:    fmt.Sprintf("Verify your account: /api/auth/verify-email?token=%s", token),
	}
}

// VerifyEmail consumes a verification token, marking the owning account
// verified. A token can only ever be consumed once (consumed_at set on
// success); re-presenting it, or presenting an expired or unknown token,
// returns ErrInvalidToken.
func (s *Service) VerifyEmail(ctx context.Context, token string) error {
	if token == "" {
		return ErrInvalidToken
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE accounts SET email_verified_at = now()
		WHERE id = (
			SELECT account_id FROM email_verifications
			WHERE token_hash = $1 AND expires_at > now() AND consumed_at IS NULL
		)
	`, hashToken(token))
	if err != nil {
		return fmt.Errorf("verifying email: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidToken
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE email_verifications SET consumed_at = now() WHERE token_hash = $1
	`, hashToken(token))
	return err
}
