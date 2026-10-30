package mailer

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/config"
)

func TestParseRecipient(t *testing.T) {
	for _, ok := range []string{"a@example.test", "first.last+tag@sub.example.test", "x_y-z@e.co", "a@b.co", "u@x-y.example.test", "u@xn--p1ai.test", "u@123.example.test"} {
		if got, err := ParseRecipient(ok); err != nil || got != ok {
			t.Errorf("ParseRecipient(%q) = %q, %v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "a", "@example.test", "a@", "A B <a@example.test>", "a@example.test\n", " a@example.test", "a@example.test ", strings.Repeat("a", 250) + "@e.test",
		"a@b", "a@localhost", "a@[127.0.0.1]", "a@127.0.0.1]", "a@exa_mple.test", "a@-x.test", "a@x-.test", "a@x..test", "a@x.test.", "a@.x.test",
		"a@exa%mple.test", "a@ex|ample.test", "a@ex/ample.test", "a@ex!ample.test", "a@" + strings.Repeat("x", 64) + ".test",
		"a@" + strings.Repeat("x.", 130) + "test"} {
		if _, err := ParseRecipient(bad); err == nil {
			t.Errorf("ParseRecipient(%q) accepted", bad)
		}
	}
}

func TestNewSelectsMailer(t *testing.T) {
	m, err := New(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.(Log); !ok {
		t.Fatalf("default mailer is %T, want Log", m)
	}
	cfg := config.Default()
	cfg.Mailer, cfg.SMTPHost, cfg.SMTPFrom = config.MailerSMTP, "mail.example.test", "no-reply@example.test"
	if m, err = New(cfg); err != nil {
		t.Fatal(err)
	} else if _, ok := m.(*SMTP); !ok {
		t.Fatalf("smtp mailer is %T", m)
	}
	cfg.Mailer = "nope"
	if _, err := New(cfg); err == nil {
		t.Error("unknown mailer accepted")
	}
}

// MAILER=log reports what it would send without putting the address, subject
// or body (links, tokens) in the application log.
func TestLogMailerDoesNotLogBodies(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	err := Log{}.Send(context.Background(), Message{
		To: "Jane.Student@Example.Test", Subject: "Reset for jane", Template: "reset", Locale: "ar",
		Text: "Open https://app.example.test/reset?token=SECRET-TOKEN-123",
		HTML: "<a href=\"https://app.example.test/reset?token=SECRET-TOKEN-123\">",
	})
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{`"to_domain":"example.test"`, `"template":"reset"`, `"locale":"ar"`} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %s: %s", want, out)
		}
	}
	for _, leak := range []string{"SECRET-TOKEN", "Jane", "jane", "Student", "Reset for", "https://"} {
		if strings.Contains(out, leak) {
			t.Errorf("log leaks %q: %s", leak, out)
		}
	}
	// The log mailer validates like the real one, so dev catches bad input.
	var pe *PermanentError
	if err := (Log{}).Send(context.Background(), Message{To: "a@example.test\r\nBcc: x@example.test"}); !errors.As(err, &pe) {
		t.Errorf("log mailer accepted an injected recipient: %v", err)
	}
}
