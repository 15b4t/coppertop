package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
)

// Every auth endpoint reads a small JSON body and never leaks *which* field
// was wrong to a degree that would help an attacker (ErrInvalidCredentials/
// ErrInvalidToken are already the same error for multiple distinct causes,
// per internal/auth's own doc comments); handlers here just map errors to
// HTTP status, they don't add new ambiguity or new leakage.

type signupRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func handleSignup(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req signupRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		accountID, err := authSvc.Signup(r.Context(), req.Email, req.Password)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrEmailTaken):
				http.Error(w, err.Error(), http.StatusConflict)
			case errors.Is(err, auth.ErrInvalidEmail), errors.Is(err, auth.ErrWeakPassword):
				http.Error(w, err.Error(), http.StatusBadRequest)
			case accountID != "":
				// Account was created but the verification email failed to
				// send -- not the client's fault, and not something to hide
				// as a generic 400. Signup itself succeeded.
				log.Printf("signup: sending verification email: %v", err)
				writeJSON(w, http.StatusCreated, map[string]any{"id": accountID})
			default:
				log.Printf("signup: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
			return
		}

		writeJSON(w, http.StatusCreated, map[string]any{"id": accountID})
	}
}

type verifyEmailRequest struct {
	Token string `json:"token"`
}

func handleVerifyEmail(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		if token == "" {
			var req verifyEmailRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			token = req.Token
		}

		if err := authSvc.VerifyEmail(r.Context(), token); err != nil {
			if errors.Is(err, auth.ErrInvalidToken) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			log.Printf("verify-email: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func handleLogin(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req loginRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}

		token, accountID, err := authSvc.Login(r.Context(), req.Email, req.Password)
		if err != nil {
			if errors.Is(err, auth.ErrInvalidCredentials) {
				http.Error(w, err.Error(), http.StatusUnauthorized)
				return
			}
			log.Printf("login: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"token": token, "account_id": accountID})
	}
}

func handleLogout(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		h := r.Header.Get("Authorization")
		var token string
		if len(h) > len(prefix) && h[:len(prefix)] == prefix {
			token = h[len(prefix):]
		}
		if err := authSvc.Logout(r.Context(), token); err != nil {
			log.Printf("logout: %v", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type passwordResetRequestBody struct {
	Email string `json:"email"`
}

func handlePasswordResetRequest(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req passwordResetRequestBody
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if err := authSvc.RequestPasswordReset(r.Context(), req.Email); err != nil {
			log.Printf("password-reset request: %v", err)
			// Deliberately still 204: RequestPasswordReset already hides
			// whether the email exists, and this handler must not
			// re-introduce that distinction via a differing status code.
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

type passwordResetConfirmBody struct {
	Token       string `json:"token"`
	NewPassword string `json:"new_password"`
}

func handlePasswordResetConfirm(authSvc *auth.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req passwordResetConfirmBody
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid request body", http.StatusBadRequest)
			return
		}
		if err := authSvc.ResetPassword(r.Context(), req.Token, req.NewPassword); err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidToken), errors.Is(err, auth.ErrWeakPassword):
				http.Error(w, err.Error(), http.StatusBadRequest)
			default:
				log.Printf("password-reset confirm: %v", err)
				http.Error(w, "internal error", http.StatusInternalServerError)
			}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
