package mailer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

// KindSendEmail is the job kind of an email.
const KindSendEmail = "send_email"

// Payload is the data of a send_email job. It sits in the jobs table until the
// email is sent (or, when it cannot be sent, for the dead-job retention), so
// put in Data only what the template needs, and prefer short-lived tokens.
type Payload struct {
	Template string            `json:"template"`
	To       string            `json:"to"`
	Locale   string            `json:"locale"` // the recipient's UI language; unknown means fr
	Data     map[string]string `json:"data,omitempty"`
}

// Enqueue queues an email. Call it with the pgx.Tx of the transaction that
// causes the email (an invite row, a reset token), so the email exists only if
// that transaction commits. It checks the template and the address now, so a
// programming error fails in the caller and not hours later in the worker.
func Enqueue(ctx context.Context, q dbq.DBTX, p Payload, opts ...jobs.EnqueueOption) (uuid.UUID, error) {
	if !HasTemplate(p.Template) {
		return uuid.Nil, fmt.Errorf("mailer: unknown template %q", p.Template)
	}
	if _, err := ParseRecipient(p.To); err != nil {
		return uuid.Nil, fmt.Errorf("mailer: %w", err)
	}
	for _, k := range RequiredData[p.Template] {
		if p.Data[k] == "" {
			return uuid.Nil, fmt.Errorf("mailer: template %q needs data %q", p.Template, k)
		}
	}
	p.Locale = NormalizeLocale(p.Locale)
	return jobs.Enqueue(ctx, q, KindSendEmail, p, opts...)
}

// Handler is the jobs.Handler of send_email jobs: render the template in the
// recipient's locale and send it. Failures the next attempt cannot fix (an
// unreadable payload, an unknown template, an invalid or rejected recipient)
// are permanent; everything else (connection, timeout, a 4xx reply) is retried.
func Handler(m Mailer) jobs.Handler {
	return func(ctx context.Context, j jobs.Job) error {
		var p Payload
		if err := json.Unmarshal(j.Payload, &p); err != nil {
			return jobs.Permanent(fmt.Errorf("send_email payload: %w", err))
		}
		r, err := Render(p.Template, p.Locale, p.Data)
		if err != nil {
			return jobs.Permanent(err)
		}
		err = m.Send(ctx, Message{
			To: p.To, Subject: r.Subject, Text: r.Text, HTML: r.HTML,
			Template: p.Template, Locale: NormalizeLocale(p.Locale),
		})
		var perm *PermanentError
		if errors.As(err, &perm) {
			return jobs.Permanent(err)
		}
		return err
	}
}
