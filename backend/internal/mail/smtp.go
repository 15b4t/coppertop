package mail

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// SMTPConfig configures SMTPSender. Host/Port/From are always required;
// Username/Password are optional (some relays accept unauthenticated
// connections from an allow-listed host).
type SMTPConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string

	// ImplicitTLS dials straight into TLS (the "SMTPS" convention, usually
	// port 465) instead of connecting in plaintext and opportunistically
	// upgrading via STARTTLS (the usual convention on 587 or 25). Most
	// providers today want STARTTLS; set this only for one that requires
	// implicit TLS.
	ImplicitTLS bool

	// Timeout bounds the whole Send call: dial, TLS handshake, and the
	// full SMTP transaction. Defaults to 30s if zero or negative.
	Timeout time.Duration
}

// SMTPSender delivers Messages over a real SMTP connection using only the
// Go standard library (net, crypto/tls, net/smtp) -- no third-party mail
// package, no cgo, per CLAUDE.md's non-negotiable #1. Send is synchronous
// and performs no retry or queueing, matching the Sender contract.
type SMTPSender struct {
	cfg SMTPConfig
}

// NewSMTPSender returns a ready-to-use SMTPSender. It does not dial
// anything until Send is called.
func NewSMTPSender(cfg SMTPConfig) *SMTPSender {
	return &SMTPSender{cfg: cfg}
}

// Send implements Sender: it dials the configured SMTP server, upgrades to
// TLS (implicit or STARTTLS, per config), authenticates if credentials are
// configured, and runs one MAIL FROM / RCPT TO / DATA / QUIT transaction
// carrying msg.
func (s *SMTPSender) Send(ctx context.Context, msg Message) error {
	timeout := s.cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}

	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))

	dialer := &net.Dialer{Deadline: deadline}
	var conn net.Conn
	var err error
	if s.cfg.ImplicitTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: s.cfg.Host})
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("dialing smtp server %s: %w", addr, err)
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("setting connection deadline: %w", err)
	}

	client, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return fmt.Errorf("establishing smtp session: %w", err)
	}
	defer func() { _ = client.Close() }()

	if !s.cfg.ImplicitTLS {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: s.cfg.Host}); err != nil {
				return fmt.Errorf("starttls: %w", err)
			}
		}
	}

	if s.cfg.Username != "" {
		if ok, _ := client.Extension("AUTH"); ok {
			auth := smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
			if err := client.Auth(auth); err != nil {
				return fmt.Errorf("smtp auth: %w", err)
			}
		}
	}

	if err := client.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("MAIL FROM: %w", err)
	}
	if err := client.Rcpt(msg.To); err != nil {
		return fmt.Errorf("RCPT TO: %w", err)
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	if _, err := w.Write(buildMIME(s.cfg.From, msg)); err != nil {
		_ = w.Close()
		return fmt.Errorf("writing message body: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("closing DATA: %w", err)
	}

	return client.Quit()
}

// buildMIME renders msg as a minimal, valid RFC 5322 message: From/To/
// Subject/Date headers plus a plain-text body. Lines are CRLF-terminated
// per SMTP convention; net/smtp's DATA writer (textproto.DotWriter)
// handles dot-stuffing, so buildMIME does not need to.
func buildMIME(from string, msg Message) []byte {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + msg.To + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", msg.Subject) + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("\r\n")
	// Body may use bare "\n"; normalize to CRLF for wire correctness.
	body := strings.ReplaceAll(msg.Body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\n", "\r\n")
	b.WriteString(body)
	if !strings.HasSuffix(body, "\r\n") {
		b.WriteString("\r\n")
	}
	return []byte(b.String())
}
