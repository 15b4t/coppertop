// Package mail is the outbound-email boundary for account verification and
// password reset. DevSender is the dev-transport stub from
// docs/history/plan/phase_02.md's "stub as a dev transport" decision: it never
// contacts a real mail provider, it logs the message and records it so
// callers/tests can inspect exactly what would have been sent. SMTPSender
// (backend/internal/mail/smtp.go) is a real provider, speaking actual SMTP
// over the standard library's net/smtp and crypto/tls -- no third-party
// mail package, per CLAUDE.md's no-cgo/no-bindings rule. Both implement
// Sender, so cmd/server selects between them at startup (MAIL_PROVIDER env
// var) without any call site caring which one it got. A future provider
// (SES, a Postgres-backed queue, ...) implements the same interface the
// same way.
package mail

import (
	"context"
	"log"
	"sync"
)

// Message is a single outbound email. Body is plain text; there is no HTML
// templating in this phase.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Sender delivers a Message. Implementations must be safe for concurrent use.
type Sender interface {
	Send(ctx context.Context, msg Message) error
}

// DevSender logs every message and keeps an in-memory record of everything
// "sent" so far, capped at maxRecorded to bound memory in a long-running
// dev process. It never actually contacts a mail provider.
type DevSender struct {
	mu   sync.Mutex
	sent []Message
}

const maxRecorded = 1000

// NewDevSender returns a ready-to-use DevSender.
func NewDevSender() *DevSender {
	return &DevSender{}
}

// Send implements Sender by logging msg and recording it.
func (d *DevSender) Send(_ context.Context, msg Message) error {
	log.Printf("[dev-mail] to=%s subject=%q body=%q", msg.To, msg.Subject, msg.Body)

	d.mu.Lock()
	defer d.mu.Unlock()
	d.sent = append(d.sent, msg)
	if len(d.sent) > maxRecorded {
		d.sent = d.sent[len(d.sent)-maxRecorded:]
	}
	return nil
}

// Sent returns a snapshot of every message recorded so far, oldest first.
func (d *DevSender) Sent() []Message {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]Message, len(d.sent))
	copy(out, d.sent)
	return out
}

// Last returns the most recently sent message, or false if none have been
// sent yet.
func (d *DevSender) Last() (Message, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.sent) == 0 {
		return Message{}, false
	}
	return d.sent[len(d.sent)-1], true
}
