package mail

import (
	"bufio"
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeSMTPServer is a minimal but real SMTP server: it speaks the actual
// wire protocol (greeting, EHLO, optional AUTH PLAIN, MAIL FROM, RCPT TO,
// DATA with dot-terminated body, QUIT) over a real TCP listener. It exists
// so SMTPSender.Send is exercised against genuine SMTP framing rather than
// a mocked Sender interface -- ISS-21 explicitly calls for testing the real
// protocol implementation, not a fake.
type fakeSMTPServer struct {
	addr string

	mu       chan struct{} // closes once a transaction has been recorded
	ehlo     string
	authLine string
	mailFrom string
	rcptTo   string
	data     string
}

func startFakeSMTPServer(t *testing.T) *fakeSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	srv := &fakeSMTPServer{
		addr: ln.Addr().String(),
		mu:   make(chan struct{}),
	}

	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		srv.serve(conn)
		close(srv.mu)
	}()

	return srv
}

// waitForTransaction blocks until one full SMTP transaction has been
// recorded, or fails the test after a timeout.
func (s *fakeSMTPServer) waitForTransaction(t *testing.T) {
	t.Helper()
	select {
	case <-s.mu:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for SMTP transaction")
	}
}

func (s *fakeSMTPServer) serve(conn net.Conn) {
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)
	writeLine := func(line string) {
		_, _ = w.WriteString(line + "\r\n")
		_ = w.Flush()
	}
	readLine := func() (string, bool) {
		line, err := r.ReadString('\n')
		if err != nil {
			return "", false
		}
		return strings.TrimRight(line, "\r\n"), true
	}

	writeLine("220 fake.test ESMTP ready")

	line, ok := readLine()
	if !ok || !strings.HasPrefix(strings.ToUpper(line), "EHLO") {
		return
	}
	s.ehlo = line
	writeLine("250-fake.test greets you")
	writeLine("250-8BITMIME")
	writeLine("250 AUTH PLAIN")

	line, ok = readLine()
	if !ok {
		return
	}
	if strings.HasPrefix(strings.ToUpper(line), "AUTH") {
		s.authLine = line
		writeLine("235 2.7.0 Authentication successful")
		line, ok = readLine()
		if !ok {
			return
		}
	}

	if !strings.HasPrefix(strings.ToUpper(line), "MAIL FROM") {
		writeLine("500 expected MAIL FROM")
		return
	}
	s.mailFrom = line
	writeLine("250 OK")

	line, ok = readLine()
	if !ok || !strings.HasPrefix(strings.ToUpper(line), "RCPT TO") {
		return
	}
	s.rcptTo = line
	writeLine("250 OK")

	line, ok = readLine()
	if !ok || strings.ToUpper(line) != "DATA" {
		return
	}
	writeLine("354 End data with <CR><LF>.<CR><LF>")

	var body strings.Builder
	for {
		l, ok := readLine()
		if !ok {
			return
		}
		if l == "." {
			break
		}
		// Undo dot-stuffing per RFC 5321 4.5.2.
		if strings.HasPrefix(l, "..") {
			l = l[1:]
		}
		body.WriteString(l)
		body.WriteString("\n")
	}
	s.data = body.String()
	writeLine("250 OK: queued")

	line, ok = readLine()
	if !ok || strings.ToUpper(line) != "QUIT" {
		return
	}
	writeLine("221 Bye")
}

func (s *fakeSMTPServer) hostPort(t *testing.T) (string, int) {
	t.Helper()
	host, portStr, err := net.SplitHostPort(s.addr)
	if err != nil {
		t.Fatalf("splitting listener addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parsing listener port: %v", err)
	}
	return host, port
}

func TestSMTPSender_Send_RealTransaction(t *testing.T) {
	srv := startFakeSMTPServer(t)
	host, port := srv.hostPort(t)

	sender := NewSMTPSender(SMTPConfig{
		Host: host,
		Port: port,
		From: "sender@example.com",
	})

	msg := Message{
		To:      "recipient@example.com",
		Subject: "Reset your password",
		Body:    "Reset your password: /api/auth/password-reset/confirm?token=abc123",
	}

	if err := sender.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}

	srv.waitForTransaction(t)

	if !strings.HasPrefix(strings.ToUpper(srv.ehlo), "EHLO") {
		t.Errorf("expected EHLO, got %q", srv.ehlo)
	}
	if !strings.Contains(srv.mailFrom, "sender@example.com") {
		t.Errorf("MAIL FROM missing sender address: %q", srv.mailFrom)
	}
	if !strings.Contains(srv.rcptTo, "recipient@example.com") {
		t.Errorf("RCPT TO missing recipient address: %q", srv.rcptTo)
	}
	if !strings.Contains(srv.data, "To: recipient@example.com") {
		t.Errorf("DATA missing To header: %q", srv.data)
	}
	if !strings.Contains(srv.data, "Subject: Reset your password") {
		t.Errorf("DATA missing Subject header: %q", srv.data)
	}
	if !strings.Contains(srv.data, "Reset your password: /api/auth/password-reset/confirm?token=abc123") {
		t.Errorf("DATA missing body: %q", srv.data)
	}
	if srv.authLine != "" {
		t.Errorf("expected no AUTH attempt without credentials, got %q", srv.authLine)
	}
}

func TestSMTPSender_Send_WithAuth(t *testing.T) {
	srv := startFakeSMTPServer(t)
	host, port := srv.hostPort(t)

	// PlainAuth refuses to authenticate over a non-TLS connection unless
	// the server name is recognized as localhost -- use 127.0.0.1
	// (host, above) so the real auth code path runs without needing a
	// real TLS certificate in this test.
	sender := NewSMTPSender(SMTPConfig{
		Host:     host,
		Port:     port,
		Username: "smtp-user",
		Password: "smtp-pass",
		From:     "sender@example.com",
	})

	msg := Message{To: "recipient@example.com", Subject: "hi", Body: "hello"}
	if err := sender.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}

	srv.waitForTransaction(t)

	if !strings.HasPrefix(strings.ToUpper(srv.authLine), "AUTH PLAIN") {
		t.Errorf("expected an AUTH PLAIN command, got %q", srv.authLine)
	}
}

func TestSMTPSender_Send_DialFailure(t *testing.T) {
	// Port 0 with no listener; use an address nothing is listening on to
	// force a real dial error, proving Send surfaces connection failures
	// rather than swallowing them.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close() // free the port immediately so nothing is listening

	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}

	sender := NewSMTPSender(SMTPConfig{
		Host:    host,
		Port:    port,
		From:    "sender@example.com",
		Timeout: 2 * time.Second,
	})

	err = sender.Send(context.Background(), Message{To: "x@example.com", Subject: "s", Body: "b"})
	if err == nil {
		t.Fatal("expected an error dialing a closed port, got nil")
	}
}
