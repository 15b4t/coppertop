package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthenticate(t *testing.T) {
	t.Setenv("DEV_API_KEY", "secret-key")

	if userID, ok := Authenticate("secret-key"); !ok || userID != DevUserID {
		t.Errorf("Authenticate(correct) = %q,%v, want %q,true", userID, ok, DevUserID)
	}
	if _, ok := Authenticate("wrong-key"); ok {
		t.Error("Authenticate(wrong) = true, want false")
	}
	if _, ok := Authenticate(""); ok {
		t.Error("Authenticate(\"\") = true, want false")
	}
}

func TestAuthenticateUnconfigured(t *testing.T) {
	t.Setenv("DEV_API_KEY", "")
	if _, ok := Authenticate("anything"); ok {
		t.Error("Authenticate must fail closed when DEV_API_KEY is unset")
	}
}

func TestFromRequest(t *testing.T) {
	t.Setenv("DEV_API_KEY", "secret-key")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer secret-key")
	if userID, ok := FromRequest(req); !ok || userID != DevUserID {
		t.Errorf("FromRequest(valid bearer) = %q,%v, want %q,true", userID, ok, DevUserID)
	}

	noAuth := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, ok := FromRequest(noAuth); ok {
		t.Error("FromRequest with no Authorization header should fail")
	}

	malformed := httptest.NewRequest(http.MethodGet, "/", nil)
	malformed.Header.Set("Authorization", "secret-key")
	if _, ok := FromRequest(malformed); ok {
		t.Error("FromRequest without Bearer prefix should fail")
	}
}

func TestOwns(t *testing.T) {
	if !Owns(DevUserID, "any-project-id") {
		t.Error("Owns(DevUserID, ...) = false, want true")
	}
	if Owns("someone-else", "any-project-id") {
		t.Error("Owns(other user, ...) = true, want false")
	}
}
