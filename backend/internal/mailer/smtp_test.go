package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

var ctx = context.Background()

const fixedFrom = "Kourassa <no-reply@mail.example.test>"

func fixedNow() time.Time { return time.Date(2030, 5, 6, 7, 8, 9, 0, time.UTC) }

// newTestSMTP is an SMTP client for server: loopback host, no TLS unless cert.
func newTestSMTP(t *testing.T, srv *fakeSMTP, cfg SMTPConfig) *SMTP {
	t.Helper()
	cfg.Host, cfg.Port, cfg.From = "127.0.0.1", srv.port(), fixedFrom
	m, err := NewSMTP(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m.now = fixedNow
	return m
}

func sampleMessage() Message {
	return Message{
		To:      "student@example.test",
		Subject: "Réinitialisation du mot de passe : كوراسا",
		Text:    "Bonjour,\nLe lien : https://app.example.test/reset?t=abc\n.a line starting with a dot\n\nشكرًا",
		HTML:    "<p>Bonjour,</p>\n<p><a href=\"https://app.example.test/reset?t=abc\">Lien</a></p>\n<p>شكرًا</p>",
	}
}

// Plain SMTP to a loopback server that has no STARTTLS ("local" mode).
func TestSendLocalWithoutTLS(t *testing.T) {
	srv := newFakeSMTP(t, nil, false)
	m := newTestSMTP(t, srv, SMTPConfig{})
	msg := sampleMessage()
	if err := m.Send(ctx, msg); err != nil {
		t.Fatal(err)
	}
	ss := srv.all()
	if len(ss) != 1 {
		t.Fatalf("%d sessions", len(ss))
	}
	s := ss[0]
	if s.From != "no-reply@mail.example.test" || len(s.Rcpts) != 1 || s.Rcpts[0] != "student@example.test" {
		t.Fatalf("envelope: from %q rcpt %v", s.From, s.Rcpts)
	}
	if s.Auth != "" || s.TLS {
		t.Fatalf("auth %q tls %v on a plain local connection", s.Auth, s.TLS)
	}
	if got := strings.Join(s.Commands, " "); got != "EHLO MAIL RCPT DATA QUIT" {
		t.Fatalf("commands: %s", got)
	}

	// Wire format: CRLF only.
	if strings.Contains(strings.ReplaceAll(s.Data, "\r\n", ""), "\n") || strings.Contains(strings.ReplaceAll(s.Data, "\r\n", ""), "\r") {
		t.Fatal("message has a bare CR or LF")
	}
	parsed, err := mail.ReadMessage(strings.NewReader(s.Data))
	if err != nil {
		t.Fatal(err)
	}
	h := parsed.Header
	if from, err := mail.ParseAddress(h.Get("From")); err != nil || from.Name != "Kourassa" || from.Address != "no-reply@mail.example.test" {
		t.Errorf("From = %q, %v", h.Get("From"), err)
	}
	if got := h.Get("To"); got != "student@example.test" {
		t.Errorf("To = %q", got)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
	if err != nil || subject != msg.Subject {
		t.Errorf("Subject = %q, %v", subject, err)
	}
	if strings.ContainsAny(h.Get("Subject"), "éك") {
		t.Errorf("Subject is not RFC 2047 encoded: %q", h.Get("Subject"))
	}
	if d, err := h.Date(); err != nil || !d.Equal(fixedNow()) {
		t.Errorf("Date = %v, %v", d, err)
	}
	if id := h.Get("Message-ID"); !strings.HasPrefix(id, "<") || !strings.HasSuffix(id, "@mail.example.test>") {
		t.Errorf("Message-ID = %q", id)
	}
	if h.Get("MIME-Version") != "1.0" {
		t.Errorf("MIME-Version = %q", h.Get("MIME-Version"))
	}
	for _, k := range []string{"Bcc", "Cc", "Reply-To"} {
		if h.Get(k) != "" {
			t.Errorf("unexpected header %s", k)
		}
	}
	mt, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || mt != "multipart/alternative" {
		t.Fatalf("Content-Type = %q, %v", h.Get("Content-Type"), err)
	}
	mr := multipart.NewReader(parsed.Body, params["boundary"])
	var got []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.Header.Get("Content-Type"), "utf-8") {
			t.Errorf("part headers: %v", p.Header)
		}
		// multipart.Reader removes the header and decodes quoted-printable itself.
		b, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, p.Header.Get("Content-Type")[:strings.IndexByte(p.Header.Get("Content-Type"), ';')], string(b))
	}
	if strings.Count(s.Data, "Content-Transfer-Encoding: quoted-printable") != 2 || strings.Contains(s.Data, "كوراسا") {
		t.Error("parts are not quoted-printable encoded")
	}
	// quoted-printable decoding yields CRLF; compare line by line.
	norm := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if len(got) != 4 || got[0] != "text/plain" || norm(got[1]) != msg.Text || got[2] != "text/html" || norm(got[3]) != msg.HTML {
		t.Fatalf("parts: %q", got)
	}
}

func TestSendTextOnly(t *testing.T) {
	srv := newFakeSMTP(t, nil, false)
	m := newTestSMTP(t, srv, SMTPConfig{})
	if err := m.Send(ctx, Message{To: "a@example.test", Subject: "Hi", Text: "Hello"}); err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(srv.all()[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	if ct := parsed.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if b, _ := io.ReadAll(quotedprintable.NewReader(parsed.Body)); strings.TrimSpace(string(b)) != "Hello" {
		t.Fatalf("body %q", b)
	}
}

// Port != 465: STARTTLS is used when offered, and AUTH only follows it.
func TestSendSTARTTLSAndAuth(t *testing.T) {
	cert, pool := testCert(t)
	srv := newFakeSMTP(t, &cert, false)
	m := newTestSMTP(t, srv, SMTPConfig{Username: "mailer", Password: "s3cret"})
	m.tlsConfig = &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
	if err := m.Send(ctx, sampleMessage()); err != nil {
		t.Fatal(err)
	}
	s := srv.all()[0]
	if !s.TLS || s.Auth != "\x00mailer\x00s3cret" {
		t.Fatalf("tls %v auth %q", s.TLS, s.Auth)
	}
	if got := strings.Join(s.Commands, " "); got != "EHLO STARTTLS EHLO AUTH MAIL RCPT DATA QUIT" {
		t.Fatalf("commands: %s", got)
	}
}

func TestSendRejectsUntrustedCertificate(t *testing.T) {
	cert, _ := testCert(t)
	srv := newFakeSMTP(t, &cert, false)
	m := newTestSMTP(t, srv, SMTPConfig{Username: "mailer", Password: "s3cret"}) // default config: system roots
	err := m.Send(ctx, sampleMessage())
	if err == nil || !strings.Contains(err.Error(), "starttls") {
		t.Fatalf("err = %v", err)
	}
	if s := srv.all()[0]; s.Auth != "" || s.Data != "" {
		t.Fatalf("credentials or mail sent over an unverified connection: %+v", s)
	}
}

// Implicit TLS (the 465 convention), forced on the random test port.
func TestSendImplicitTLS(t *testing.T) {
	cert, pool := testCert(t)
	srv := newFakeSMTP(t, &cert, true)
	m := newTestSMTP(t, srv, SMTPConfig{Username: "mailer", Password: "s3cret"})
	m.forceImplicit = true
	m.tlsConfig = &tls.Config{RootCAs: pool, ServerName: "127.0.0.1", MinVersion: tls.VersionTLS12}
	if err := m.Send(ctx, sampleMessage()); err != nil {
		t.Fatal(err)
	}
	s := srv.all()[0]
	if !s.TLS || s.Auth == "" || strings.Contains(strings.Join(s.Commands, " "), "STARTTLS") {
		t.Fatalf("%+v", s)
	}
}

// A remote host that cannot encrypt is refused: no credentials, no mail.
func TestSendRefusesPlaintextToRemoteHost(t *testing.T) {
	srv := newFakeSMTP(t, nil, false)
	m := newTestSMTP(t, srv, SMTPConfig{Username: "mailer", Password: "s3cret"})
	m.cfg.Host = "mail.example.test" // not loopback; still dials the fake server
	m.dialAddr = srv.addr()
	err := m.Send(ctx, sampleMessage())
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v", err)
	}
	if s := srv.all()[0]; s.Auth != "" || s.From != "" {
		t.Fatalf("sent in clear text: %+v", s)
	}
}

func TestRejectedRecipient(t *testing.T) {
	for reply, permanent := range map[string]bool{
		"550 5.1.1 no such user":  true,
		"553 5.1.3 bad address":   true,
		"451 4.3.0 try again":     false,
		"452 4.2.2 mailbox full":  false,
		"421 4.3.2 shutting down": false,
	} {
		srv := newFakeSMTP(t, nil, false)
		srv.rcpt = reply
		err := newTestSMTP(t, srv, SMTPConfig{}).Send(ctx, sampleMessage())
		var pe *PermanentError
		if err == nil || errors.As(err, &pe) != permanent {
			t.Errorf("%q: err = %v, permanent = %v, want %v", reply, err, errors.As(err, &pe), permanent)
		}
	}
}

// A 5xx at MAIL FROM (the sender is refused) is permanent too; 4xx is retried.
func TestRejectedSender(t *testing.T) {
	for reply, permanent := range map[string]bool{
		"553 5.7.1 sender not allowed": true,
		"550 5.7.0 relay denied":       true,
		"451 4.3.0 try again":          false,
	} {
		srv := newFakeSMTP(t, nil, false)
		srv.mailFrom = reply
		err := newTestSMTP(t, srv, SMTPConfig{}).Send(ctx, sampleMessage())
		var pe *PermanentError
		if err == nil || errors.As(err, &pe) != permanent {
			t.Errorf("%q: err = %v, permanent = %v, want %v", reply, err, errors.As(err, &pe), permanent)
		}
	}
}

// Server replies repeat the recipient; the address must not reach the error
// text (logs, jobs.last_error), while the error keeps its type.
func TestRecipientIsRedactedFromErrors(t *testing.T) {
	srv := newFakeSMTP(t, nil, false)
	srv.rcpt = "550 5.1.1 <Student@Example.test>: Recipient address rejected: user student unknown (STUDENT@example.test)"
	msg := sampleMessage()
	msg.To = "student@example.test"
	err := newTestSMTP(t, srv, SMTPConfig{}).Send(ctx, msg)
	var pe *PermanentError
	var te *textproto.Error
	if !errors.As(err, &pe) || !errors.As(err, &te) || te.Code != 550 {
		t.Fatalf("error lost its type: %v", err)
	}
	if low := strings.ToLower(err.Error()); strings.Contains(low, "student") || !strings.Contains(low, "example.test") || !strings.Contains(low, "<redacted>@example.test") {
		t.Fatalf("recipient not redacted: %q", err)
	}

	// A reply that does not mention the recipient is left alone.
	srv = newFakeSMTP(t, nil, false)
	srv.rcpt = "554 5.7.1 blocked"
	if err := newTestSMTP(t, srv, SMTPConfig{}).Send(ctx, msg); err == nil || !strings.Contains(err.Error(), "5.7.1 blocked") {
		t.Fatalf("err = %v", err)
	}
}

// When the context ends (shutdown) mid-send, the error is the context's, so the
// job queue releases the job instead of counting a failure.
func TestSendFailureAfterCancelIsACancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("220 hello\r\n")) // then silence
		}
	}()
	m, err := NewSMTP(SMTPConfig{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, From: fixedFrom})
	if err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithCancel(ctx)
	time.AfterFunc(100*time.Millisecond, cancel)
	err = m.Send(cctx, sampleMessage())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want it to wrap context.Canceled", err)
	}
	var pe *PermanentError
	if errors.As(err, &pe) {
		t.Fatal("a cancel must not be permanent")
	}
}

func TestSendTimeoutAndCancel(t *testing.T) {
	// A server that accepts and never says a word.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	m, err := NewSMTP(SMTPConfig{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, From: fixedFrom, Timeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m.Send(ctx, sampleMessage()); err == nil {
		t.Fatal("send to a silent server succeeded")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("send did not honour its timeout")
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := m.Send(cctx, sampleMessage()); err == nil {
		t.Fatal("send with a cancelled context succeeded")
	}
}

// Nothing a caller controls may add a header or an SMTP command: invalid
// recipients and subjects are refused before any connection is made.
func TestHeaderAndCommandInjection(t *testing.T) {
	srv := newFakeSMTP(t, nil, false)
	m := newTestSMTP(t, srv, SMTPConfig{})
	good := Message{To: "student@example.test", Subject: "Hello", Text: "body"}
	cases := map[string]func(*Message){
		"CRLF in recipient":            func(m *Message) { m.To = "a@example.test\r\nBcc: evil@example.test" },
		"LF in recipient":              func(m *Message) { m.To = "a@example.test\nBcc: evil@example.test" },
		"CR in recipient":              func(m *Message) { m.To = "a@example.test\rBcc: evil@example.test" },
		"SMTP command in recipient":    func(m *Message) { m.To = "a@example.test>\r\nRCPT TO:<evil@example.test" },
		"second recipient":             func(m *Message) { m.To = "a@example.test, evil@example.test" },
		"display name":                 func(m *Message) { m.To = "Evil <evil@example.test>" },
		"angle brackets":               func(m *Message) { m.To = "<a@example.test>" },
		"space":                        func(m *Message) { m.To = "a b@example.test" },
		"quoted local part":            func(m *Message) { m.To = `"a\r\nBcc: x"@example.test` },
		"comment":                      func(m *Message) { m.To = "a@example.test (Bcc: evil@example.test)" },
		"non-ASCII":                    func(m *Message) { m.To = "é@example.test" },
		"empty recipient":              func(m *Message) { m.To = "" },
		"no domain":                    func(m *Message) { m.To = "a" },
		"two at signs":                 func(m *Message) { m.To = "a@b@example.test" },
		"CRLF in subject":              func(m *Message) { m.Subject = "Hi\r\nBcc: evil@example.test" },
		"LF in subject":                func(m *Message) { m.Subject = "Hi\nBcc: evil@example.test" },
		"CR in subject":                func(m *Message) { m.Subject = "Hi\rBcc: evil@example.test" },
		"NUL in subject":               func(m *Message) { m.Subject = "Hi\x00" },
		"unicode line separator":       func(m *Message) { m.Subject = "Hi Bcc: evil@example.test" },
		"unicode paragraph separator":  func(m *Message) { m.Subject = "Hi Bcc: evil@example.test" },
		"NEL in subject":               func(m *Message) { m.Subject = "Hi\u0085Bcc: evil@example.test" },
		"empty subject":                func(m *Message) { m.Subject = " " },
		"no text":                      func(m *Message) { m.Text = "" },
		"Bcc via recipient with colon": func(m *Message) { m.To = "a@example.test:Bcc" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			msg := good
			mutate(&msg)
			err := m.Send(ctx, msg)
			var pe *PermanentError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want a PermanentError", err)
			}
		})
	}
	if n := len(srv.all()); n != 0 {
		t.Fatalf("%d connections were made for invalid messages", n)
	}

	// The sender comes from configuration; it is validated too.
	for _, from := range []string{"Kourassa <a@example.test>\r\nBcc: evil@example.test", "not an address", ""} {
		if _, err := NewSMTP(SMTPConfig{Host: "h", Port: 25, From: from}); err == nil {
			t.Errorf("NewSMTP accepted sender %q", from)
		}
	}

	// A valid message goes through and carries exactly the headers we wrote.
	if err := m.Send(ctx, good); err != nil {
		t.Fatal(err)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(srv.all()[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	for k := range parsed.Header {
		switch k {
		case "From", "To", "Subject", "Date", "Message-Id", "Mime-Version", "Auto-Submitted", "Content-Type", "Content-Transfer-Encoding":
		default:
			t.Errorf("unexpected header %s", k)
		}
	}
}

// A long non-ASCII subject is folded by RFC 2047 encoding, never emitted raw,
// and a body line that is a lone dot is dot-stuffed on the wire.
func TestLongSubjectAndDotStuffing(t *testing.T) {
	srv := newFakeSMTP(t, nil, false)
	m := newTestSMTP(t, srv, SMTPConfig{})
	subject := strings.Repeat("مرحبا بكم في كوراسا ", 10)
	msg := Message{To: "a@example.test", Subject: strings.TrimSpace(subject), Text: "line\n.\nend"}
	if err := m.Send(ctx, msg); err != nil {
		t.Fatal(err)
	}
	s := srv.all()[0]
	parsed, err := mail.ReadMessage(strings.NewReader(s.Data))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := new(mime.WordDecoder).DecodeHeader(parsed.Header.Get("Subject")); err != nil || got != msg.Subject {
		t.Fatalf("subject round trip: %q, %v", got, err)
	}
	b, _ := io.ReadAll(quotedprintable.NewReader(parsed.Body))
	if !bytes.Contains(b, []byte("\n.\n")) && !bytes.Contains(b, []byte("\r\n.\r\n")) {
		t.Fatalf("body lost its lone dot line: %q", b)
	}
}
