package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/15b4t/pcb_design_ai/backend/internal/mail"
	"github.com/15b4t/pcb_design_ai/backend/internal/store"
)

// testService skips unless DATABASE_URL points at a real Postgres (same
// pattern as internal/store's testPool), applies migrations, and returns a
// Service backed by a DevSender so tests can inspect exactly what would have
// been emailed.
func testService(t *testing.T) (*Service, *mail.DevSender) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres-backed auth test")
	}

	ctx := context.Background()
	pool, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := store.ApplyMigrations(ctx, pool); err != nil {
		t.Fatalf("ApplyMigrations: %v", err)
	}

	sender := mail.NewDevSender()
	return New(pool, sender), sender
}

// signupTestAccount is a small helper: unique email per call so tests don't
// collide with each other or with leftover rows from a previous run.
func signupTestAccount(t *testing.T, s *Service) (email, password, accountID string) {
	t.Helper()
	email = "user-" + newRandomSuffix(t) + "@example.com"
	password = "correct-horse-battery-staple"
	id, err := s.Signup(context.Background(), email, password)
	if err != nil {
		t.Fatalf("Signup: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM accounts WHERE id = $1`, id)
	})
	return email, password, id
}

func newRandomSuffix(t *testing.T) string {
	t.Helper()
	raw, _, err := newToken()
	if err != nil {
		t.Fatalf("newToken: %v", err)
	}
	return raw[:12]
}

// extractToken pulls the `token` query parameter out of a mail.Message body
// built by verificationMessage/RequestPasswordReset, mirroring how a real
// client would follow the link.
func extractToken(t *testing.T, body string) string {
	t.Helper()
	i := strings.Index(body, "?")
	if i < 0 {
		t.Fatalf("mail body has no query string: %q", body)
	}
	q, err := url.ParseQuery(body[i+1:])
	if err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}
	tok := q.Get("token")
	if tok == "" {
		t.Fatalf("mail body has no token: %q", body)
	}
	return tok
}

func TestSignupThenLogin(t *testing.T) {
	s, _ := testService(t)
	email, password, accountID := signupTestAccount(t, s)

	token, gotID, err := s.Login(context.Background(), email, password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if gotID != accountID {
		t.Errorf("Login accountID = %q, want %q", gotID, accountID)
	}
	if token == "" {
		t.Error("Login returned empty token")
	}
}

func TestLoginWrongPassword(t *testing.T) {
	s, _ := testService(t)
	email, _, _ := signupTestAccount(t, s)

	if _, _, err := s.Login(context.Background(), email, "totally-wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("Login(wrong password) err = %v, want ErrInvalidCredentials", err)
	}
}

func TestLoginUnknownEmail(t *testing.T) {
	s, _ := testService(t)
	if _, _, err := s.Login(context.Background(), "nobody@example.com", "whatever1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("Login(unknown email) err = %v, want ErrInvalidCredentials", err)
	}
}

func TestSignupDuplicateEmail(t *testing.T) {
	s, _ := testService(t)
	email, _, _ := signupTestAccount(t, s)

	if _, err := s.Signup(context.Background(), email, "another-password1"); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("Signup(duplicate email) err = %v, want ErrEmailTaken", err)
	}
}

func TestSignupInvalidEmail(t *testing.T) {
	s, _ := testService(t)
	if _, err := s.Signup(context.Background(), "not-an-email", "longenoughpassword"); !errors.Is(err, ErrInvalidEmail) {
		t.Errorf("Signup(invalid email) err = %v, want ErrInvalidEmail", err)
	}
}

func TestSignupWeakPassword(t *testing.T) {
	s, _ := testService(t)
	if _, err := s.Signup(context.Background(), "someone@example.com", "short"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("Signup(short password) err = %v, want ErrWeakPassword", err)
	}
}

func TestSignupIsCaseInsensitiveOnEmail(t *testing.T) {
	s, _ := testService(t)
	email, _, id := signupTestAccount(t, s)

	if _, err := s.Signup(context.Background(), strings.ToUpper(email), "another-password1"); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("Signup(same email, different case) err = %v, want ErrEmailTaken", err)
	}
	_ = id
}

func TestVerifyEmail(t *testing.T) {
	s, sender := testService(t)
	_, _, accountID := signupTestAccount(t, s)

	msg, ok := sender.Last()
	if !ok {
		t.Fatal("no verification email recorded")
	}
	token := extractToken(t, msg.Body)

	if err := s.VerifyEmail(context.Background(), token); err != nil {
		t.Fatalf("VerifyEmail: %v", err)
	}

	var verifiedAt *time.Time
	if err := s.pool.QueryRow(context.Background(),
		`SELECT email_verified_at FROM accounts WHERE id = $1`, accountID,
	).Scan(&verifiedAt); err != nil {
		t.Fatalf("querying account: %v", err)
	}
	if verifiedAt == nil {
		t.Error("email_verified_at not set after VerifyEmail")
	}
}

func TestVerifyEmailTokenNotReusable(t *testing.T) {
	s, sender := testService(t)
	signupTestAccount(t, s)

	msg, _ := sender.Last()
	token := extractToken(t, msg.Body)

	if err := s.VerifyEmail(context.Background(), token); err != nil {
		t.Fatalf("first VerifyEmail: %v", err)
	}
	if err := s.VerifyEmail(context.Background(), token); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("second VerifyEmail err = %v, want ErrInvalidToken", err)
	}
}

func TestVerifyEmailInvalidToken(t *testing.T) {
	s, _ := testService(t)
	if err := s.VerifyEmail(context.Background(), "not-a-real-token"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("VerifyEmail(garbage) err = %v, want ErrInvalidToken", err)
	}
}

func TestPasswordResetFlow(t *testing.T) {
	s, sender := testService(t)
	email, oldPassword, _ := signupTestAccount(t, s)

	oldToken, _, err := s.Login(context.Background(), email, oldPassword)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	if err := s.RequestPasswordReset(context.Background(), email); err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	msg, ok := sender.Last()
	if !ok {
		t.Fatal("no reset email recorded")
	}
	resetToken := extractToken(t, msg.Body)

	const newPassword = "brand-new-password1"
	if err := s.ResetPassword(context.Background(), resetToken, newPassword); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}

	if _, _, err := s.Login(context.Background(), email, oldPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("Login(old password) err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := s.Login(context.Background(), email, newPassword); err != nil {
		t.Errorf("Login(new password): %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+oldToken)
	if _, ok := s.FromRequest(req); ok {
		t.Error("old session token still valid after password reset, want invalidated")
	}
}

func TestPasswordResetTokenNotReusable(t *testing.T) {
	s, sender := testService(t)
	email, _, _ := signupTestAccount(t, s)

	if err := s.RequestPasswordReset(context.Background(), email); err != nil {
		t.Fatalf("RequestPasswordReset: %v", err)
	}
	msg, _ := sender.Last()
	token := extractToken(t, msg.Body)

	if err := s.ResetPassword(context.Background(), token, "first-new-password1"); err != nil {
		t.Fatalf("first ResetPassword: %v", err)
	}
	if err := s.ResetPassword(context.Background(), token, "second-new-password1"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("second ResetPassword err = %v, want ErrInvalidToken", err)
	}
}

func TestRequestPasswordResetUnknownEmailDoesNotError(t *testing.T) {
	s, sender := testService(t)
	if err := s.RequestPasswordReset(context.Background(), "nobody-at-all@example.com"); err != nil {
		t.Fatalf("RequestPasswordReset(unknown email) = %v, want nil (must not leak existence)", err)
	}
	if _, ok := sender.Last(); ok {
		t.Error("RequestPasswordReset(unknown email) sent an email, want none")
	}
}

func TestFromRequest(t *testing.T) {
	s, _ := testService(t)
	email, password, accountID := signupTestAccount(t, s)
	token, _, err := s.Login(context.Background(), email, password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if got, ok := s.FromRequest(req); !ok || got != accountID {
		t.Errorf("FromRequest = %q,%v, want %q,true", got, ok, accountID)
	}

	noAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, ok := s.FromRequest(noAuth); ok {
		t.Error("FromRequest with no Authorization header should fail")
	}

	malformed := httptest.NewRequest(http.MethodGet, "/", nil)
	malformed.Header.Set("Authorization", token) // missing "Bearer " prefix
	if _, ok := s.FromRequest(malformed); ok {
		t.Error("FromRequest without Bearer prefix should fail")
	}

	wrongToken := httptest.NewRequest(http.MethodGet, "/", nil)
	wrongToken.Header.Set("Authorization", "Bearer not-a-real-session-token")
	if _, ok := s.FromRequest(wrongToken); ok {
		t.Error("FromRequest with an unknown token should fail")
	}
}

func TestFromWSRequest(t *testing.T) {
	s, _ := testService(t)
	email, password, accountID := signupTestAccount(t, s)
	token, _, err := s.Login(context.Background(), email, password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	byHeader := httptest.NewRequest(http.MethodGet, "/ws/projects/1", nil)
	byHeader.Header.Set("Authorization", "Bearer "+token)
	if got, ok := s.FromWSRequest(byHeader); !ok || got != accountID {
		t.Errorf("FromWSRequest(header) = %q,%v, want %q,true", got, ok, accountID)
	}

	byQuery := httptest.NewRequest(http.MethodGet, "/ws/projects/1?session_token="+token, nil)
	if got, ok := s.FromWSRequest(byQuery); !ok || got != accountID {
		t.Errorf("FromWSRequest(query) = %q,%v, want %q,true", got, ok, accountID)
	}

	wrongQuery := httptest.NewRequest(http.MethodGet, "/ws/projects/1?session_token=wrong", nil)
	if _, ok := s.FromWSRequest(wrongQuery); ok {
		t.Error("FromWSRequest(wrong query token) = true, want false")
	}

	neither := httptest.NewRequest(http.MethodGet, "/ws/projects/1", nil)
	if _, ok := s.FromWSRequest(neither); ok {
		t.Error("FromWSRequest with neither header nor query = true, want false")
	}
}

func TestSessionExpiryIsEnforced(t *testing.T) {
	s, _ := testService(t)
	email, password, _ := signupTestAccount(t, s)
	token, _, err := s.Login(context.Background(), email, password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	// Force the session into the past rather than sleeping past a real TTL.
	_, err = s.pool.Exec(context.Background(),
		`UPDATE sessions SET expires_at = now() - interval '1 second' WHERE token_hash = $1`,
		hashToken(token))
	if err != nil {
		t.Fatalf("expiring session: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if _, ok := s.FromRequest(req); ok {
		t.Error("FromRequest succeeded with an expired session token")
	}
}

func TestLogout(t *testing.T) {
	s, _ := testService(t)
	email, password, _ := signupTestAccount(t, s)
	token, _, err := s.Login(context.Background(), email, password)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	if err := s.Logout(context.Background(), token); err != nil {
		t.Fatalf("Logout: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if _, ok := s.FromRequest(req); ok {
		t.Error("FromRequest succeeded after Logout")
	}

	// Logging out an already-gone session is not an error.
	if err := s.Logout(context.Background(), token); err != nil {
		t.Errorf("second Logout = %v, want nil", err)
	}
	if err := s.Logout(context.Background(), ""); err != nil {
		t.Errorf("Logout(\"\") = %v, want nil", err)
	}
}

func TestOwns(t *testing.T) {
	s, _ := testService(t)
	_, _, accountA := signupTestAccount(t, s)
	_, _, accountB := signupTestAccount(t, s)

	var projectID string
	err := s.pool.QueryRow(context.Background(), `
		INSERT INTO projects (name, source_uri, kicad_version, generator, account_id)
		VALUES ('owns-test', 'file:///dev/null', '20241229', 'pcbnew', $1)
		RETURNING id
	`, accountA).Scan(&projectID)
	if err != nil {
		t.Fatalf("insert test project: %v", err)
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, projectID)
	})

	if !s.Owns(context.Background(), accountA, projectID) {
		t.Error("Owns(owner, project) = false, want true")
	}
	if s.Owns(context.Background(), accountB, projectID) {
		t.Error("Owns(non-owner, project) = true, want false")
	}
	if s.Owns(context.Background(), accountA, "00000000-0000-0000-0000-000000000099") {
		t.Error("Owns(owner, nonexistent project) = true, want false")
	}
}
