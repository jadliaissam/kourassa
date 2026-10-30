package mailer

import (
	"bufio"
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

// session is what a fake server saw on one connection.
type session struct {
	Commands []string // verbs in order (EHLO, STARTTLS, AUTH, MAIL, RCPT, DATA, QUIT)
	TLS      bool     // the mail was transferred over TLS
	Auth     string   // decoded AUTH PLAIN credentials: "\x00user\x00pass"
	From     string
	Rcpts    []string
	Data     string // the message as received (CRLF line endings, dots unstuffed)
}

// fakeSMTP is a minimal in-process SMTP server for tests.
type fakeSMTP struct {
	t        *testing.T
	ln       net.Listener
	tlsCfg   *tls.Config // non-nil: STARTTLS is offered (or implicit TLS when implicit)
	implicit bool
	rcpt     string // reply to RCPT TO, default "250 ok"
	mailFrom string // reply to MAIL FROM, default "250 ok"

	mu       sync.Mutex
	sessions []*session
	wg       sync.WaitGroup
}

// newFakeSMTP listens on a loopback port. cert, when set, enables TLS.
func newFakeSMTP(t *testing.T, cert *tls.Certificate, implicit bool) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSMTP{t: t, ln: ln, implicit: implicit, rcpt: "250 ok", mailFrom: "250 ok"}
	if cert != nil {
		f.tlsCfg = &tls.Config{Certificates: []tls.Certificate{*cert}}
	}
	f.wg.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			f.wg.Go(func() { f.serve(conn) })
		}
	})
	t.Cleanup(func() { ln.Close(); f.wg.Wait() })
	return f
}

func (f *fakeSMTP) addr() string { return f.ln.Addr().String() }

func (f *fakeSMTP) port() int { return f.ln.Addr().(*net.TCPAddr).Port }

func (f *fakeSMTP) all() []*session {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*session(nil), f.sessions...)
}

func (f *fakeSMTP) serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	s := &session{}
	f.mu.Lock()
	f.sessions = append(f.sessions, s)
	f.mu.Unlock()
	isTLS := false
	if f.implicit {
		conn = tls.Server(conn, f.tlsCfg)
		isTLS = true
	}
	reply := func(w io.Writer, line string) { _, _ = io.WriteString(w, line+"\r\n") }
	r := textproto.NewReader(bufio.NewReader(conn))
	reply(conn, "220 fake ESMTP")
	for {
		line, err := r.ReadLine()
		if err != nil {
			return
		}
		verb, rest, _ := strings.Cut(line, " ")
		verb = strings.ToUpper(verb)
		f.mu.Lock()
		s.Commands = append(s.Commands, verb)
		f.mu.Unlock()
		switch verb {
		case "EHLO", "HELO":
			caps := []string{"250-fake"}
			if f.tlsCfg != nil && !isTLS {
				caps = append(caps, "250-STARTTLS")
			}
			caps = append(caps, "250-AUTH PLAIN", "250 8BITMIME")
			reply(conn, strings.Join(caps, "\r\n"))
		case "STARTTLS":
			reply(conn, "220 go ahead")
			conn = tls.Server(conn, f.tlsCfg)
			isTLS = true
			r = textproto.NewReader(bufio.NewReader(conn))
		case "AUTH":
			_, b64, _ := strings.Cut(rest, " ")
			raw, _ := base64.StdEncoding.DecodeString(b64)
			f.mu.Lock()
			s.Auth = string(raw)
			f.mu.Unlock()
			reply(conn, "235 ok")
		case "MAIL":
			s.From = angle(rest)
			reply(conn, f.mailFrom)
		case "RCPT":
			if strings.HasPrefix(f.rcpt, "250") {
				f.mu.Lock()
				s.Rcpts = append(s.Rcpts, angle(rest))
				f.mu.Unlock()
			}
			reply(conn, f.rcpt)
		case "DATA":
			reply(conn, "354 go")
			b, err := io.ReadAll(r.DotReader())
			if err != nil {
				return
			}
			f.mu.Lock()
			// DotReader returns LF line endings; restore the CRLF of the wire.
			s.Data = strings.ReplaceAll(string(b), "\n", "\r\n")
			s.TLS = isTLS
			f.mu.Unlock()
			reply(conn, "250 queued")
		case "RSET", "NOOP":
			reply(conn, "250 ok")
		case "QUIT":
			reply(conn, "221 bye")
			return
		default:
			reply(conn, "502 not implemented")
		}
	}
}

// angle extracts the address from "FROM:<a@b>" / "TO:<a@b> ...".
func angle(s string) string {
	i, j := strings.IndexByte(s, '<'), strings.IndexByte(s, '>')
	if i < 0 || j < i {
		return s
	}
	return s[i+1 : j]
}

// testCert returns a self-signed certificate for 127.0.0.1 and the pool that
// trusts it.
func testCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake smtp"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, DNSNames: []string{"mail.example.test"},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, pool
}
