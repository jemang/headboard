package notify

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// TLS modes for the SMTP connection.
const (
	TLSStartTLS = "starttls" // plain connect, then STARTTLS (required); port 587
	TLSImplicit = "implicit" // TLS from the first byte; port 465
	TLSNone     = "none"     // no encryption: development and tests only
)

// SMTP is a mail relay. Password is a secret: it is used for AUTH and nowhere
// else, never logged and never part of an error.
type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	TLS      string
	Timeout  time.Duration

	// tlsConfig overrides the TLS client settings; tests use it to trust a
	// throwaway certificate.
	tlsConfig *tls.Config
}

// Mailer sends one plain-text message.
type Mailer interface {
	Send(ctx context.Context, to []string, subject, body string) error
}

// Send delivers a plain-text message through the relay.
func (m SMTP) Send(ctx context.Context, to []string, subject, body string) error {
	if len(to) == 0 {
		return errors.New("no recipients")
	}

	from, err := mail.ParseAddress(m.From)
	if err != nil {
		return fmt.Errorf("HEADBOARD_SMTP_FROM: %w", err)
	}

	for _, rcpt := range to {
		if _, err := mail.ParseAddress(rcpt); err != nil {
			return fmt.Errorf("recipient %q: %w", rcpt, err)
		}
	}

	timeout := m.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	tlsConf := m.tlsConfig
	if tlsConf == nil {
		tlsConf = &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}
	}

	dialer := &net.Dialer{}
	var conn net.Conn
	if m.TLS == TLSImplicit {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConf}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp greeting from %s: %w", addr, err)
	}
	defer c.Close()

	if m.TLS == TLSStartTLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fmt.Errorf("%s does not offer STARTTLS", addr)
		}
		if err := c.StartTLS(tlsConf); err != nil {
			return fmt.Errorf("starttls with %s: %w", addr, err)
		}
	}

	if m.Username != "" {
		// PlainAuth refuses to send the password over an unencrypted link
		// unless the server is localhost.
		if err := c.Auth(smtp.PlainAuth("", m.Username, m.Password, m.Host)); err != nil {
			return fmt.Errorf("smtp auth as %s failed", m.Username)
		}
	}

	if err := c.Mail(from.Address); err != nil {
		return fmt.Errorf("MAIL FROM: %w", err)
	}
	for _, rcpt := range to {
		addr, _ := mail.ParseAddress(rcpt)
		if err := c.Rcpt(addr.Address); err != nil {
			return fmt.Errorf("RCPT TO %s: %w", addr.Address, err)
		}
	}

	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("DATA: %w", err)
	}
	if _, err := w.Write([]byte(message(from.String(), to, subject, body, m.Host))); err != nil {
		return fmt.Errorf("writing message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("ending message: %w", err)
	}

	return c.Quit()
}

// message builds an RFC 5322 plain-text message. Header values lose any CR or
// LF, so nothing in a subject can add a header.
func message(from string, to []string, subject, body, host string) string {
	clean := func(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

	var id [12]byte
	_, _ = rand.Read(id[:])

	var b strings.Builder
	b.WriteString("From: " + clean(from) + "\r\n")
	b.WriteString("To: " + clean(strings.Join(to, ", ")) + "\r\n")
	b.WriteString("Subject: " + encodeSubject(clean(subject)) + "\r\n")
	b.WriteString("Date: " + time.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + hex.EncodeToString(id[:]) + "@" + clean(host) + ">\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("Auto-Submitted: auto-generated\r\n\r\n")

	// net/smtp's DATA writer does the dot-stuffing.
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		b.WriteString(line + "\r\n")
	}

	return b.String()
}

// encodeSubject encodes a non-ASCII subject as an RFC 2047 word.
func encodeSubject(s string) string { return mime.BEncoding.Encode("utf-8", s) }
