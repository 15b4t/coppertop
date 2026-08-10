package ws

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// outboundBufferSize is the buffered outbound channel capacity (§5.7).
	outboundBufferSize = 64
	// readLimitBytes bounds a single inbound frame (§5.7).
	readLimitBytes = 1 << 20 // 1 MB
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	writeWait      = 10 * time.Second
	// policyViolation is the close code used when a connection's outbound
	// buffer overflows (§5.7: "Overflow closes the connection with 1013").
	policyViolation = 1013
)

// Handler processes messages for a Conn. HandleConnect runs once, right
// after the connection is accepted and before its pumps start. HandleMessage
// is always called from that Conn's own read-pump goroutine, never
// concurrently with itself for the same connection. HandleClose runs once,
// after the read loop exits for any reason.
type Handler interface {
	HandleConnect(c *Conn)
	HandleMessage(c *Conn, msg []byte)
	HandleClose(c *Conn)
}

// wireMessage is one queued outbound frame: kind is a
// gorilla/websocket.*Message constant (TextMessage or BinaryMessage).
type wireMessage struct {
	kind int
	data []byte
}

// Conn is one WebSocket connection. Exactly one goroutine (writePump) ever
// calls ws.WriteMessage or ws.Close -- gorilla/websocket panics on
// concurrent writes to one connection (CLAUDE.md "Mistakes already made
// once"). Every other goroutine that wants to send must go through Send,
// which only ever touches the buffered outbound channel or WriteControl
// (documented safe to call concurrently by gorilla/websocket).
type Conn struct {
	ws       *websocket.Conn
	outbound chan wireMessage
	done     chan struct{}
	closeOne sync.Once

	// ID identifies this connection as a write-lease holder candidate
	// (§5.4); it is generated fresh per connection, so a reconnect is a new
	// identity. UserID and ProjectID are set by the caller that accepts the
	// connection (see Hub.Upgrade); ws itself doesn't interpret them.
	ID        string
	UserID    string
	ProjectID string
}

func newConnID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newConn(wsConn *websocket.Conn, userID, projectID string) *Conn {
	return &Conn{
		ws:        wsConn,
		outbound:  make(chan wireMessage, outboundBufferSize),
		done:      make(chan struct{}),
		ID:        newConnID(),
		UserID:    userID,
		ProjectID: projectID,
	}
}

// Send queues a text frame (JSON control/envelope traffic) on the outbound
// channel. If the channel is full -- a slow or stuck client -- the
// connection is closed with 1013 rather than blocking the caller (§5.7).
func (c *Conn) Send(msg []byte) {
	c.enqueue(websocket.TextMessage, msg)
}

// SendBinary queues a binary frame (geometry buffers, §6.1) the same way.
func (c *Conn) SendBinary(msg []byte) {
	c.enqueue(websocket.BinaryMessage, msg)
}

func (c *Conn) enqueue(kind int, data []byte) {
	select {
	case c.outbound <- wireMessage{kind: kind, data: data}:
	default:
		c.closeWithPolicyViolation()
	}
}

// Close closes the connection cleanly, e.g. on server shutdown.
func (c *Conn) Close() {
	c.closeDone()
}

func (c *Conn) closeWithPolicyViolation() {
	deadline := time.Now().Add(writeWait)
	_ = c.ws.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(policyViolation, "try again later"), deadline)
	c.closeDone()
}

// closeDone signals shutdown to writePump, which is the sole owner of
// ws.Close(). Guarded by sync.Once because both the read-pump's own exit
// and an overflow-triggered close from another goroutine call this.
func (c *Conn) closeDone() {
	c.closeOne.Do(func() { close(c.done) })
}

func (c *Conn) readPump(h Handler) {
	defer func() {
		c.closeDone()
		h.HandleClose(c)
	}()

	c.ws.SetReadLimit(readLimitBytes)
	_ = c.ws.SetReadDeadline(time.Now().Add(pongWait))
	c.ws.SetPongHandler(func(string) error {
		return c.ws.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		_, msg, err := c.ws.ReadMessage()
		if err != nil {
			return
		}
		h.HandleMessage(c, msg)
	}
}

func (c *Conn) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.ws.Close()
	}()

	for {
		select {
		case wm, ok := <-c.outbound:
			if !ok {
				return
			}
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.ws.WriteMessage(wm.kind, wm.data); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.ws.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.done:
			return
		}
	}
}
