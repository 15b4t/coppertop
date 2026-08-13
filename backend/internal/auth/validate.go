package auth

import (
	"net/mail"
	"strings"
)

const minPasswordLength = 8

// normalizeEmail lowercases and trims an email address so "User@Example.com"
// and "user@example.com " collide on the accounts.email uniqueness
// constraint instead of silently creating two accounts.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validateEmail(email string) error {
	if _, err := mail.ParseAddress(email); err != nil {
		return ErrInvalidEmail
	}
	return nil
}

func validatePassword(password string) error {
	if len(password) < minPasswordLength {
		return ErrWeakPassword
	}
	return nil
}
