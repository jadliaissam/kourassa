package mailer

import (
	"context"
	"log/slog"
)

// Log is the MAILER=log mailer: it sends nothing. It logs the recipient's
// domain, the template and the locale, and deliberately not the address, the
// subject or the body: bodies carry invite links, reset tokens and codes, and
// application logs (CapRover) are not a place for them. To see a real email in
// development, point MAILER=smtp at a local catcher (docs/ops/email.md).
type Log struct{}

// Send implements Mailer.
func (Log) Send(ctx context.Context, msg Message) error {
	if _, err := ParseRecipient(msg.To); err != nil {
		return &PermanentError{err}
	}
	slog.InfoContext(ctx, "email not sent (MAILER=log)",
		"to_domain", domainOf(msg.To), "template", msg.Template, "locale", msg.Locale)
	return nil
}
