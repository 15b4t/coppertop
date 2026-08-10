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

func TestFromWSRequest(t *testing.T) {
	t.Setenv("DEV_API_KEY", "secret-key")

	byHeader := httptest.NewRequest(http.MethodGet, "/ws/projects/1", nil)
	byHeader.Header.Set("Authorization", "Bearer secret-key")
	if userID, ok := FromWSRequest(byHeader); !ok || userID != DevUserID {
		t.Errorf("FromWSRequest(header) = %q,%v, want %q,true", userID, ok, DevUserID)
	}

	byQuery := httptest.NewRequest(http.MethodGet, "/ws/projects/1?api_key=secret-key", nil)
	if userID, ok := FromWSRequest(byQuery); !ok || userID != DevUserID {
		t.Errorf("FromWSRequest(query) = %q,%v, want %q,true", userID, ok, DevUserID)
	}

	wrongQuery := httptest.NewRequest(http.MethodGet, "/ws/projects/1?api_key=wrong", nil)
	if _, ok := FromWSRequest(wrongQuery); ok {
		t.Error("FromWSRequest(wrong query key) = true, want false")
	}

	neither := httptest.NewRequest(http.MethodGet, "/ws/projects/1", nil)
	if _, ok := FromWSRequest(neither); ok {
		t.Error("FromWSRequest with neither header nor query = true, want false")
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
