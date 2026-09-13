// Package ws implements the WebSocket session hub: one write-pump goroutine
// per connection, the read-pump, and the envelope codec. See
// docs/architecture/session-and-protocol.md for the wire contract.
package ws

import (
	"context"
	"net/http"

	"github.com/gorilla/websocket"
)

// Authorizer decouples the ws package from internal/auth's concrete type,
// the same way Handler already decouples it from cmd/server's registry.
// internal/auth.Service satisfies this interface.
type Authorizer interface {
	FromWSRequest(r *http.Request) (accountID string, ok bool)
	Owns(ctx context.Context, accountID, projectID string) bool
}

// Hub upgrades authorized HTTP requests to WebSocket connections. Origin is
// checked against an explicit allowlist -- gorilla/websocket's default
// CheckOrigin is permissive for same-origin, and must be set explicitly
// (CLAUDE.md "Backend conventions"). There is no special case for a missing
// Origin header: it must be present in the allowlist too if it should be
// accepted.
type Hub struct {
	allowedOrigins map[string]bool
	handler        Handler
	auth           Authorizer
	upgrader       websocket.Upgrader
}

// NewHub builds a Hub. allowedOrigins is the exact set of Origin header
// values that may complete a WS handshake.
func NewHub(allowedOrigins []string, handler Handler, authz Authorizer) *Hub {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[o] = true
	}
	h := &Hub{allowedOrigins: allowed, handler: handler, auth: authz}
	h.upgrader = websocket.Upgrader{CheckOrigin: h.checkOrigin}
	return h
}

func (h *Hub) checkOrigin(r *http.Request) bool {
	return h.allowedOrigins[r.Header.Get("Origin")]
}

// Upgrade authenticates the request and, only on success, upgrades it to a
// WebSocket connection and starts its read/write pumps
// (docs/architecture/session-and-protocol.md's "Authorization and
// tenancy": authorize before upgrade, not after -- an unauthenticated or
// wrong-project request never reaches websocket.Upgrader).
func (h *Hub) Upgrade(w http.ResponseWriter, r *http.Request, projectID string) {
	userID, ok := h.auth.FromWSRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !h.auth.Owns(r.Context(), userID, projectID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	wsConn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade already wrote an HTTP error response.
	}

	c := newConn(wsConn, userID, projectID)
	go c.writePump()
	h.handler.HandleConnect(c)
	go c.readPump(h.handler)
}
