// Package mailer sends the app's email: fr/ar templates rendered in the
// recipient's locale, delivered by SMTP or, with MAILER=log, only logged
// (docs/ops/email.md, docs/specs/jobs.md).
//
// Emails normally go out through the job queue: Enqueue (in the caller's
// transaction) and Handler (registered on the worker) wrap Render and Send in
// a `send_email` job, so a slow or down SMTP server never blocks a request and
// failures are retried.
package mailer

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/jadliaissam/kourassa/backend/internal/config"
)

// Message is one email to one recipient. Text is required; HTML is optional
// and sent as the alternative part.
type Message struct {
	To      string // a bare address such as student@example.test
	Subject string
	Text    string
	HTML    string

	// Template and Locale say how the message was made. They are not sent;
	// they exist so the log mailer can say what it would have sent without
	// printing the body.
	Template string
	Locale   string
}

// Mailer delivers a message. Implementations must be safe for concurrent use.
type Mailer interface {
	Send(ctx context.Context, msg Message) error
}

// PermanentError wraps a failure that retrying cannot fix: an address or
// subject that is not valid, or a recipient the server rejects (SMTP 5xx at
// RCPT TO). The send_email job is marked dead at once.
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

func permanent(format string, args ...any) error {
	return &PermanentError{fmt.Errorf(format, args...)}
}

// New builds the mailer chosen by cfg.Mailer.
func New(cfg config.Config) (Mailer, error) {
	switch cfg.Mailer {
	case config.MailerLog:
		return Log{}, nil
	case config.MailerDir:
		return NewDir(cfg.MailerDir)
	case config.MailerSMTP:
		return NewSMTP(SMTPConfig{
			Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername,
			Password: cfg.SMTPPassword, From: cfg.SMTPFrom,
		})
	}
	return nil, fmt.Errorf("mailer: unknown MAILER %q", cfg.Mailer)
}

// ParseRecipient validates a recipient address and returns it. Only a bare
// ASCII address is accepted: no display name, quoting, comments, list or
// control characters, so nothing in it can add a header or an SMTP command.
func ParseRecipient(s string) (string, error) {
	if s == "" || len(s) > 254 {
		return "", errors.New("recipient address is empty or too long")
	}
	for _, r := range s {
		if r <= ' ' || r >= 0x7f {
			return "", errors.New("recipient address has spaces, control or non-ASCII characters")
		}
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return "", errors.New("recipient is not a plain email address")
	}
	at := strings.LastIndexByte(s, '@')
	if strings.ContainsAny(s[:at], `"(),:;<>[\]`) || strings.IndexByte(s, '@') != at {
		return "", errors.New("recipient is not a plain email address")
	}
	if !validDomain(s[at+1:]) {
		return "", errors.New("recipient domain is not a valid host name")
	}
	return s, nil
}

// validDomain accepts a dotted host name: labels of letters, digits and inner
// hyphens, at most 63 bytes each, 253 in total, at least two labels. IP
// literals, brackets, underscores and other punctuation are refused.
func validDomain(d string) bool {
	if len(d) > 253 || !strings.Contains(d, ".") {
		return false
	}
	for label := range strings.SplitSeq(d, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range []byte(label) {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

// cleanSubject rejects a subject that could break out of its header line.
func cleanSubject(s string) error {
	if strings.TrimSpace(s) == "" {
		return errors.New("subject is empty")
	}
	if len(s) > 500 || !utf8.ValidString(s) {
		return errors.New("subject is too long or not valid UTF-8")
	}
	for _, r := range s {
		if r < ' ' || r == 0x7f || r == 0x2028 || r == 0x2029 || r == 0x85 {
			return errors.New("subject has a control or line-break character")
		}
	}
	return nil
}

// domainOf returns the part after the last @, lower-cased ("" if none).
func domainOf(addr string) string {
	if i := strings.LastIndexByte(addr, '@'); i >= 0 {
		return strings.ToLower(addr[i+1:])
	}
	return ""
}
