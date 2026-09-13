package ws

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// outboundBufferSize is the buffered outbound channel capacity (see
	// docs/architecture/session-and-protocol.md's "The envelope, and the
	// closed NACK set").
	outboundBufferSize = 64
	// readLimitBytes bounds a single inbound frame.
	readLimitBytes = 1 << 20 // 1 MB
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	writeWait      = 10 * time.Second
	// policyViolation is the close code used when a connection's outbound
	// buffer overflows (docs/architecture/session-and-protocol.md's "The
	// envelope, and the closed NACK set": "Overflow closes the connection
	// with 1013").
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

	// ID identifies this connection as a write-lease holder candidate; it
	// is generated fresh per connection, so a reconnect is a new identity.
	// UserID and ProjectID are set by the caller that accepts the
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
// connection is closed with 1013 rather than blocking the caller.
func (c *Conn) Send(msg []byte) {
	c.enqueue(websocket.TextMessage, msg)
}

// SendBinary queues a binary frame (geometry buffers) the same way.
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

// SendBlocking and SendBinaryBlocking are Send/SendBinary's counterparts for
// BOARD_LOAD's bulk transfer, which sends one frame per geometry
// buffer plus one per filled zone polygon -- for a board with many zone
// pours this routinely exceeds outboundBufferSize, as ordinary steady-state
// protocol traffic (one ACK/PATCH at a time) never does. Enqueuing that
// burst through the fail-fast Send/SendBinary above races the write-pump's
// drain rate against the producer's enqueue rate: on a real board with
// dozens of zone buffers, the channel reliably fills before the pump can
// write even a handful of frames to the socket, closing the connection
// with 1013 before BOARD_LOAD_END ever arrives -- intermittently, since the
// exact frame count that fits before overflow depends on scheduling and
// how fast the socket drains. The bulk transfer isn't a slow/stuck client;
// it's a large, legitimate, one-time payload, so it should wait for room
// instead of being treated as backpressure abuse. Blocks until the
// outbound channel has space or the connection is closing (<-c.done),
// returning false in the latter case so the caller can stop early rather
// than queuing more work for a dead connection.
func (c *Conn) SendBlocking(msg []byte) bool {
	return c.enqueueBlocking(websocket.TextMessage, msg)
}

// SendBinaryBlocking is SendBlocking's binary-frame counterpart.
func (c *Conn) SendBinaryBlocking(msg []byte) bool {
	return c.enqueueBlocking(websocket.BinaryMessage, msg)
}

func (c *Conn) enqueueBlocking(kind int, data []byte) bool {
	select {
	case c.outbound <- wireMessage{kind: kind, data: data}:
		return true
	case <-c.done:
		return false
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
		// Closes done on every exit path, not just the overflow case (which
		// already calls closeDone itself) -- a plain write failure (e.g. the
		// client vanished mid-BOARD_LOAD) must also unblock anything waiting
		// in enqueueBlocking on this connection, or that goroutine leaks
		// forever waiting for outbound channel space that will never open up.
		c.closeDone()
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
