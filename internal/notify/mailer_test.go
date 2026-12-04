package notify

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSMTP is a tiny SMTP server for tests only: EHLO, optional STARTTLS or
// implicit TLS, AUTH PLAIN, MAIL, RCPT, DATA, QUIT. It never relays anything.
type fakeSMTP struct {
	ln       net.Listener
	tlsConf  *tls.Config
	mode     string
	mu       sync.Mutex
	auth     string // decoded AUTH PLAIN payload
	from     string
	rcpts    []string
	data     string
	tlsUsed  bool
	sessions int
}

func selfSigned(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:    x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}}}, pool
}

func startFakeSMTP(t *testing.T, mode string, serverTLS *tls.Config) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if mode == TLSImplicit {
		ln = tls.NewListener(ln, serverTLS)
	}
	f := &fakeSMTP{ln: ln, tlsConf: serverTLS, mode: mode}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	f.mu.Lock()
	f.sessions++
	f.tlsUsed = f.mode == TLSImplicit
	f.mu.Unlock()

	tp := textproto.NewConn(c)
	_ = tp.PrintfLine("220 fake ESMTP")
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		switch cmd {
		case "EHLO", "HELO":
			if f.mode == TLSStartTLS && !f.tlsUsedNow() {
				_ = tp.PrintfLine("250-fake")
				_ = tp.PrintfLine("250 STARTTLS")
			} else {
				_ = tp.PrintfLine("250-fake")
				_ = tp.PrintfLine("250 AUTH PLAIN")
			}
		case "STARTTLS":
			_ = tp.PrintfLine("220 go ahead")
			tc := tls.Server(c, f.tlsConf)
			if err := tc.Handshake(); err != nil {
				return
			}
			c = tc
			tp = textproto.NewConn(tc)
			f.mu.Lock()
			f.tlsUsed = true
			f.mu.Unlock()
		case "AUTH":
			parts := strings.Fields(line)
			if len(parts) == 3 {
				b, _ := base64.StdEncoding.DecodeString(parts[2])
				f.mu.Lock()
				f.auth = string(b)
				f.mu.Unlock()
			}
			_ = tp.PrintfLine("235 ok")
		case "MAIL":
			f.mu.Lock()
			f.from = line
			f.mu.Unlock()
			_ = tp.PrintfLine("250 ok")
		case "RCPT":
			f.mu.Lock()
			f.rcpts = append(f.rcpts, line)
			f.mu.Unlock()
			_ = tp.PrintfLine("250 ok")
		case "DATA":
			_ = tp.PrintfLine("354 go")
			b, err := io.ReadAll(tp.DotReader())
			if err != nil {
				return
			}
			f.mu.Lock()
			f.data = string(b)
			f.mu.Unlock()
			_ = tp.PrintfLine("250 queued")
		case "QUIT":
			_ = tp.PrintfLine("221 bye")
			return
		default:
			_ = tp.PrintfLine("502 no")
		}
	}
}

func (f *fakeSMTP) tlsUsedNow() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tlsUsed
}

const testPassword = "fake-smtp-password-for-tests"

func TestSMTPDeliversThroughEachTLSMode(t *testing.T) {
	serverTLS, pool := selfSigned(t)
	for _, mode := range []string{TLSNone, TLSStartTLS, TLSImplicit} {
		t.Run(mode, func(t *testing.T) {
			f := startFakeSMTP(t, mode, serverTLS)
			m := SMTP{
				Host: "127.0.0.1", Port: f.port(), Username: "headboard", Password: testPassword,
				From: "Headboard <headboard@example.com>", TLS: mode, Timeout: 5 * time.Second,
				tlsConfig: &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12},
			}
			if err := m.Send(t.Context(), []string{"ops@example.com"}, "Key ünicode\r\nBcc: evil@example.com", "line one\n.dot line"); err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if mode != TLSNone && !f.tlsUsed {
				t.Error("mail went out without TLS")
			}
			if !strings.Contains(f.auth, "headboard") {
				t.Errorf("auth = %q", f.auth)
			}
			if len(f.rcpts) != 1 || !strings.Contains(f.rcpts[0], "ops@example.com") {
				t.Errorf("rcpts = %q", f.rcpts)
			}
			if strings.Contains(f.data, "\nBcc:") || !strings.Contains(f.data, "Subject: =?utf-8?") {
				t.Errorf("header injection or bad subject:\n%s", f.data)
			}
			if !strings.Contains(f.data, "\n.dot line\n") {
				t.Errorf("dot line not preserved:\n%s", f.data)
			}
			if strings.Contains(f.data, testPassword) {
				t.Error("the SMTP password is in the message")
			}
		})
	}
}

func TestSTARTTLSRequiredWhenAsked(t *testing.T) {
	serverTLS, _ := selfSigned(t)
	f := startFakeSMTP(t, TLSNone, serverTLS) // offers no STARTTLS
	m := SMTP{Host: "127.0.0.1", Port: f.port(), From: "headboard@example.com", TLS: TLSStartTLS, Timeout: 5 * time.Second}
	err := m.Send(t.Context(), []string{"ops@example.com"}, "s", "b")
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("err = %v, want refusal without STARTTLS", err)
	}
}

func TestSMTPErrorsDoNotCarryThePassword(t *testing.T) {
	m := SMTP{Host: "127.0.0.1", Port: 1, Username: "u", Password: testPassword, From: "headboard@example.com", TLS: TLSNone, Timeout: time.Second}
	err := m.Send(t.Context(), []string{"ops@example.com"}, "s", "b")
	if err == nil || strings.Contains(err.Error(), testPassword) {
		t.Errorf("err = %v", err)
	}
}
