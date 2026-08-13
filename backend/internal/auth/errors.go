package auth

import "errors"

var (
	// ErrEmailTaken is returned by Signup when the email is already registered.
	ErrEmailTaken = errors.New("email already registered")
	// ErrWeakPassword is returned by Signup/ResetPassword for a too-short password.
	ErrWeakPassword = errors.New("password must be at least 8 characters")
	// ErrInvalidEmail is returned by Signup for a malformed email address.
	ErrInvalidEmail = errors.New("invalid email address")
	// ErrInvalidCredentials is returned by Login for an unknown email or wrong password.
	// Deliberately the same error for both cases -- distinguishing them lets
	// an attacker enumerate registered emails.
	ErrInvalidCredentials = errors.New("invalid email or password")
	// ErrInvalidToken is returned by VerifyEmail/ResetPassword for a token
	// that doesn't exist, was already consumed, or has expired. Deliberately
	// one error for all three cases, for the same enumeration reason as
	// ErrInvalidCredentials.
	ErrInvalidToken = errors.New("invalid or expired token")
)
