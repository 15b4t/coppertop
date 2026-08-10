// Package ws implements the WebSocket session hub: one write-pump goroutine
// per connection, the read-pump, and the envelope codec. See
// docs/architecture_phase_01.md §5.7 and §6 for the wire contract.
package ws

import (
	"net/http"

	"github.com/gorilla/websocket"

	"github.com/15b4t/pcb_design_ai/backend/internal/auth"
)

// Hub upgrades authorized HTTP requests to WebSocket connections. Origin is
// checked against an explicit allowlist -- gorilla/websocket's default
// CheckOrigin is permissive for same-origin, and must be set explicitly
// (CLAUDE.md "Backend conventions"). There is no special case for a missing
// Origin header: it must be present in the allowlist too if it should be
// accepted.
type Hub struct {
	allowedOrigins map[string]bool
	handler        Handler
	upgrader       websocket.Upgrader
}

// NewHub builds a Hub. allowedOrigins is the exact set of Origin header
// values that may complete a WS handshake.
func NewHub(allowedOrigins []string, handler Handler) *Hub {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[o] = true
	}
	h := &Hub{allowedOrigins: allowed, handler: handler}
	h.upgrader = websocket.Upgrader{CheckOrigin: h.checkOrigin}
	return h
}

func (h *Hub) checkOrigin(r *http.Request) bool {
	return h.allowedOrigins[r.Header.Get("Origin")]
}

// Upgrade authenticates the request and, only on success, upgrades it to a
// WebSocket connection and starts its read/write pumps (§7.3: authorize
// before upgrade, not after -- an unauthenticated or wrong-project request
// never reaches websocket.Upgrader).
func (h *Hub) Upgrade(w http.ResponseWriter, r *http.Request, projectID string) {
	userID, ok := auth.FromWSRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if !auth.Owns(userID, projectID) {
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
