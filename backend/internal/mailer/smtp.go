package mailer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// ImplicitTLSPort is the SMTPS port: TLS from the first byte. Every other
// port speaks plain SMTP and upgrades with STARTTLS.
const ImplicitTLSPort = 465

// DefaultSMTPTimeout bounds one whole delivery: connect, TLS, login, send.
const DefaultSMTPTimeout = 30 * time.Second

// SMTPConfig is the SMTP server and sender.
type SMTPConfig struct {
	Host     string
	Port     int
	Username string // with Password: AUTH PLAIN, only ever sent over TLS or to a loopback address
	Password string
	From     string        // "addr" or "Name <addr>"
	Timeout  time.Duration // default DefaultSMTPTimeout
}

// SMTP delivers over a fresh connection per message. Certificates are always
// verified. Unless the server is on a loopback address, a connection that
// cannot be encrypted (no STARTTLS offered) is refused rather than used in
// clear text.
type SMTP struct {
	cfg  SMTPConfig
	from *mail.Address

	// Tests: trust a test CA, dial a fake server while Host stays the name the
	// certificate and the loopback rule are checked against, force implicit
	// TLS on any port, and fix the clock.
	tlsConfig     *tls.Config
	dialAddr      string
	forceImplicit bool
	now           func() time.Time
}

// NewSMTP validates cfg.
func NewSMTP(cfg SMTPConfig) (*SMTP, error) {
	if cfg.Host == "" || cfg.Port < 1 || cfg.Port > 65535 {
		return nil, errors.New("mailer: SMTP host and port are required")
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, errors.New("mailer: SMTP username and password go together")
	}
	if strings.ContainsAny(cfg.From, "\r\n") {
		return nil, errors.New("mailer: invalid sender")
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, fmt.Errorf("mailer: invalid sender: %w", err)
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultSMTPTimeout
	}
	return &SMTP{cfg: cfg, from: from, now: time.Now}, nil
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Send implements Mailer. A failure that happens because ctx ended (shutdown)
// is reported as ctx's error, so the job queue releases the job instead of
// counting a failed attempt. Server replies often repeat the recipient's
// address; it is redacted from every returned error, because errors end up in
// logs and jobs.last_error.
func (m *SMTP) Send(ctx context.Context, msg Message) error {
	err := m.send(ctx, msg)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return fmt.Errorf("smtp: %w", ctx.Err())
	}
	return redactRecipient(err, msg.To)
}

func (m *SMTP) send(ctx context.Context, msg Message) error {
	to, err := ParseRecipient(msg.To)
	if err != nil {
		return &PermanentError{err}
	}
	if err := cleanSubject(msg.Subject); err != nil {
		return &PermanentError{err}
	}
	if msg.Text == "" {
		return permanent("message has no text body")
	}
	data, err := m.format(msg, to)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, m.cfg.Timeout)
	defer cancel()
	addr := m.dialAddr
	if addr == "" {
		addr = net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	}
	tlsCfg := m.tlsConfig
	if tlsCfg == nil {
		tlsCfg = &tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}
	}
	implicit := m.forceImplicit || m.cfg.Port == ImplicitTLSPort

	var conn net.Conn
	if implicit {
		conn, err = (&tls.Dialer{Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp connect: %w", err)
	}
	defer conn.Close()
	// net/smtp has no context: a deadline bounds every read and write, and
	// closing the connection aborts a call when ctx ends first.
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	defer context.AfterFunc(ctx, func() { _ = conn.Close() })()

	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		return fmt.Errorf("smtp greeting: %w", err)
	}
	defer c.Close()
	if err := c.Hello(helloName(m.from.Address)); err != nil {
		return fmt.Errorf("smtp hello: %w", err)
	}
	if !implicit {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		} else if !isLoopback(m.cfg.Host) {
			return errors.New("smtp: the server does not offer STARTTLS; refusing to send unencrypted")
		}
	}
	if m.cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(m.from.Address); err != nil {
		return rejected("smtp mail from", err)
	}
	if err := c.Rcpt(to); err != nil {
		return rejected("smtp rcpt to", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp data: %w", err)
	}
	_ = c.Quit()
	return nil
}

// rejected wraps a failed envelope command: a 5xx reply (the sender or the
// recipient is refused for good) is permanent, anything else is retried. A 5xx
// after DATA is not treated this way: by then the message content, not the
// envelope, is in question.
func rejected(what string, err error) error {
	var te *textproto.Error
	if errors.As(err, &te) && te.Code >= 500 {
		return &PermanentError{fmt.Errorf("%s: %w", what, err)}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// redactedError carries the message with the recipient removed, and still
// unwraps to the original so errors.As finds *PermanentError and
// *textproto.Error.
type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// redactRecipient replaces the address (and its local part) in err's text with
// "<redacted>@domain" / "<redacted>".
func redactRecipient(err error, to string) error {
	at := strings.LastIndexByte(to, '@')
	if at <= 0 {
		return err
	}
	local, domain := to[:at], to[at+1:]
	msg := replaceFold(err.Error(), to, "<redacted>@"+domain)
	if len(local) >= 3 {
		msg = replaceFold(msg, local, "<redacted>")
	}
	if msg == err.Error() {
		return err
	}
	return &redactedError{msg, err}
}

// replaceFold replaces every case-insensitive occurrence of old in s.
func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	ls, lo := strings.ToLower(s), strings.ToLower(old)
	if len(ls) != len(s) { // case folding changed byte lengths: fall back to exact matching
		return strings.ReplaceAll(s, old, repl)
	}
	var b strings.Builder
	for {
		i := strings.Index(ls, lo)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i] + repl)
		s, ls = s[i+len(old):], ls[i+len(old):]
	}
}

// helloName is the EHLO argument: the sender's domain.
func helloName(from string) string {
	if d := domainOf(from); d != "" {
		return d
	}
	return "localhost"
}

// format builds the RFC 5322 message with CRLF line endings: headers, then
// text/plain (and text/html when present) in quoted-printable UTF-8. The only
// header values that come from callers are the subject and the recipient, both
// validated by the caller to carry no line break; the subject is also
// RFC 2047 encoded.
func (m *SMTP) format(msg Message, to string) ([]byte, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", m.from.String())
	h("To", to)
	h("Subject", mime.QEncoding.Encode("utf-8", msg.Subject))
	h("Date", m.now().UTC().Format(time.RFC1123Z))
	h("Message-ID", "<"+hex.EncodeToString(id[:])+"@"+helloName(m.from.Address)+">")
	h("MIME-Version", "1.0")
	h("Auto-Submitted", "auto-generated")

	if msg.HTML == "" {
		h("Content-Type", `text/plain; charset="utf-8"`)
		h("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		if err := writeQP(&b, msg.Text); err != nil {
			return nil, err
		}
		return b.Bytes(), nil
	}
	mw := multipart.NewWriter(&b)
	h("Content-Type", "multipart/alternative; boundary="+mw.Boundary())
	b.WriteString("\r\n")
	for _, p := range []struct{ typ, body string }{{"text/plain", msg.Text}, {"text/html", msg.HTML}} {
		w, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.typ + `; charset="utf-8"`},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		if err := writeQP(w, p.body); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func writeQP(w interface{ Write([]byte) (int, error) }, s string) error {
	qp := quotedprintable.NewWriter(w)
	if _, err := qp.Write([]byte(s)); err != nil {
		return err
	}
	return qp.Close()
}
