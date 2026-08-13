package ws

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// recordingHandler collects every message it receives and every Conn it
// sees closed, safe for concurrent access from a Conn's read-pump goroutine.
type recordingHandler struct {
	mu       sync.Mutex
	messages [][]byte
	closed   []*Conn
	received chan struct{}
}

func newRecordingHandler() *recordingHandler {
	return &recordingHandler{received: make(chan struct{}, 100)}
}

func (h *recordingHandler) HandleConnect(*Conn) {}

func (h *recordingHandler) HandleMessage(_ *Conn, msg []byte) {
	h.mu.Lock()
	h.messages = append(h.messages, msg)
	h.mu.Unlock()
	h.received <- struct{}{}
}

func (h *recordingHandler) HandleClose(c *Conn) {
	h.mu.Lock()
	h.closed = append(h.closed, c)
	h.mu.Unlock()
}

func (h *recordingHandler) waitForMessage(t *testing.T) {
	t.Helper()
	select {
	case <-h.received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for message")
	}
}

func newTestHub(t *testing.T, allowedOrigins []string) (*Hub, *recordingHandler, *httptest.Server) {
	t.Helper()
	t.Setenv("DEV_API_KEY", "test-key")

	handler := newRecordingHandler()
	hub := NewHub(allowedOrigins, handler, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, "proj-1")
	}))
	t.Cleanup(srv.Close)
	return hub, handler, srv
}

func dialWS(t *testing.T, srv *httptest.Server, headers http.Header) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	url := "ws" + strings.TrimPrefix(srv.URL, "http")
	return websocket.DefaultDialer.Dial(url, headers)
}

func TestUpgradeSucceedsWithValidAuthAndOrigin(t *testing.T) {
	_, handler, srv := newTestHub(t, []string{"http://allowed.example"})

	headers := http.Header{}
	headers.Set("Authorization", "Bearer test-key")
	headers.Set("Origin", "http://allowed.example")
	conn, resp, err := dialWS(t, srv, headers)
	if err != nil {
		t.Fatalf("Dial: %v (status %v)", err, resp)
	}
	defer func() { _ = conn.Close() }()

	if err := conn.WriteMessage(websocket.TextMessage, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	handler.waitForMessage(t)

	handler.mu.Lock()
	defer handler.mu.Unlock()
	if len(handler.messages) != 1 || string(handler.messages[0]) != "hello" {
		t.Errorf("messages = %v, want [hello]", handler.messages)
	}
}

func TestUpgradeRejectsMissingAuth(t *testing.T) {
	_, _, srv := newTestHub(t, []string{"http://allowed.example"})

	headers := http.Header{}
	headers.Set("Origin", "http://allowed.example")
	_, resp, err := dialWS(t, srv, headers)
	if err == nil {
		t.Fatal("expected Dial to fail without auth")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %v, want 401", resp)
	}
}

func TestUpgradeRejectsDisallowedOrigin(t *testing.T) {
	_, _, srv := newTestHub(t, []string{"http://allowed.example"})

	headers := http.Header{}
	headers.Set("Authorization", "Bearer test-key")
	headers.Set("Origin", "http://evil.example")
	_, _, err := dialWS(t, srv, headers)
	if err == nil {
		t.Fatal("expected Dial to fail for a disallowed Origin")
	}
}

func TestServerSendReachesClient(t *testing.T) {
	t.Setenv("DEV_API_KEY", "test-key")
	hub := NewHub([]string{"http://allowed.example"}, echoHandler{}, testAuthorizer{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.Upgrade(w, r, "proj-1")
	}))
	t.Cleanup(srv.Close)

	headers := http.Header{}
	headers.Set("Authorization", "Bearer test-key")
	headers.Set("Origin", "http://allowed.example")
	conn, _, err := dialWS(t, srv, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()

	// The handler's HandleMessage pushes a reply via Send for every
	// inbound message; this exercises the full Conn.Send -> outbound
	// channel -> writePump -> real socket path, not just direct calls.
	if err := conn.WriteMessage(websocket.TextMessage, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if string(msg) != "pong:ping" {
		t.Errorf("got %q, want %q", msg, "pong:ping")
	}
}

type echoHandler struct{}

func (echoHandler) HandleConnect(*Conn)               {}
func (echoHandler) HandleMessage(c *Conn, msg []byte) { c.Send([]byte("pong:" + string(msg))) }
func (echoHandler) HandleClose(*Conn)                 {}

func TestSendOverflowClosesWithPolicyViolation(t *testing.T) {
	_, _, srv := newTestHub(t, []string{"http://allowed.example"})

	headers := http.Header{}
	headers.Set("Authorization", "Bearer test-key")
	headers.Set("Origin", "http://allowed.example")
	clientConn, _, err := dialWS(t, srv, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = clientConn.Close() }()

	// Wrap the real dialed connection in our own Conn, but deliberately
	// never start writePump, so nothing drains c.outbound. That lets the
	// overflow branch be forced deterministically instead of racing a live
	// drain loop against a real connection. WriteControl still runs
	// against a genuine, live socket, matching production behavior.
	c := newConn(clientConn, "u", "p")
	for i := 0; i < outboundBufferSize; i++ {
		c.outbound <- wireMessage{kind: websocket.TextMessage, data: []byte("x")}
	}

	c.Send([]byte("overflow"))

	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
		t.Error("done channel was not closed after Send overflow")
	}
}
