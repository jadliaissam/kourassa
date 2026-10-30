package mailer

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// recorder is a Mailer that keeps what it was asked to send.
type recorder struct {
	mu   sync.Mutex
	sent []Message
	err  error
}

func (r *recorder) Send(_ context.Context, m Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return r.err
	}
	r.sent = append(r.sent, m)
	return nil
}

func jobWith(t *testing.T, p any) jobs.Job {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return jobs.Job{Kind: KindSendEmail, Payload: b, Attempt: 1, MaxAttempts: 8}
}

func TestHandlerRendersInTheRecipientsLocale(t *testing.T) {
	for _, c := range []struct{ locale, wantLang, subject string }{
		{"fr", `lang="fr"`, "e-mail de test"},
		{"ar", `lang="ar"`, "رسالة تجريبية"},
		{"en", `lang="fr"`, "e-mail de test"}, // unknown locale: French
	} {
		rec := &recorder{}
		err := Handler(rec)(ctx, jobWith(t, Payload{Template: "test", To: "a@example.test", Locale: c.locale, Data: map[string]string{"name": "N"}}))
		if err != nil || len(rec.sent) != 1 {
			t.Fatalf("%s: err %v, sent %d", c.locale, err, len(rec.sent))
		}
		m := rec.sent[0]
		if m.To != "a@example.test" || !strings.Contains(m.Subject, c.subject) || !strings.Contains(m.HTML, c.wantLang) || m.Text == "" || m.Template != "test" {
			t.Errorf("%s: %+v", c.locale, m)
		}
	}
}

func TestHandlerErrorClassification(t *testing.T) {
	transient := errors.New("smtp connect: connection refused")
	for name, c := range map[string]struct {
		job       jobs.Job
		sendErr   error
		permanent bool
		wantErr   bool
	}{
		"ok":                {jobWith(t, Payload{Template: "test", To: "a@example.test"}), nil, false, false},
		"garbage payload":   {jobs.Job{Payload: []byte(`"x"`)}, nil, true, true},
		"unknown template":  {jobWith(t, Payload{Template: "gone", To: "a@example.test"}), nil, true, true},
		"rejected by smtp":  {jobWith(t, Payload{Template: "test", To: "a@example.test"}), &PermanentError{errors.New("550")}, true, true},
		"connection failed": {jobWith(t, Payload{Template: "test", To: "a@example.test"}), transient, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			err := Handler(&recorder{err: c.sendErr})(ctx, c.job)
			if (err != nil) != c.wantErr || jobs.IsPermanent(err) != c.permanent {
				t.Fatalf("err = %v, permanent = %v; want error %v permanent %v", err, jobs.IsPermanent(err), c.wantErr, c.permanent)
			}
		})
	}
}

func TestEnqueueValidatesBeforeTouchingTheDatabase(t *testing.T) {
	for name, p := range map[string]Payload{
		"unknown template": {Template: "nope", To: "a@example.test"},
		"bad address":      {Template: "test", To: "a@example.test\r\nBcc: x@example.test"},
		"no address":       {Template: "test"},
	} {
		if _, err := Enqueue(ctx, nil, p); err == nil { // nil DBTX: would panic if reached
			t.Errorf("%s: accepted", name)
		}
	}
}

// The whole path on the restricted API role: enqueue in a transaction, a worker
// claims the send_email job, the message is rendered and sent, the job is gone.
func TestEmailJobEndToEnd(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	rec := &recorder{}
	w := jobs.NewWorker(api, jobs.Options{})
	w.Register(KindSendEmail, Handler(rec))

	err := db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error {
		_, err := Enqueue(ctx, tx, Payload{Template: "test", To: "student@example.test", Locale: "ar-MA", Data: map[string]string{"name": "سارة"}})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var payload string
	if err := owner.QueryRow(ctx, `SELECT payload::text FROM jobs WHERE kind = 'send_email'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, `"locale": "ar"`) {
		t.Errorf("locale was not normalized in the payload: %s", payload)
	}
	if ran, err := w.RunOnce(ctx); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	if len(rec.sent) != 1 || !strings.Contains(rec.sent[0].HTML, `dir="rtl"`) {
		t.Fatalf("sent: %+v", rec.sent)
	}
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d jobs left, %v", n, err)
	}

	// A permanent failure (the server rejects the recipient) is dead after one attempt.
	rec.err = &PermanentError{errors.New("smtp rcpt to: 550 no such user")}
	if err := db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error {
		_, err := Enqueue(ctx, tx, Payload{Template: "test", To: "nobody@example.test"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var state, last string
	var attempts int
	if err := owner.QueryRow(ctx, `SELECT state, attempts, last_error FROM jobs`).Scan(&state, &attempts, &last); err != nil {
		t.Fatal(err)
	}
	if state != "dead" || attempts != 1 || !strings.Contains(last, "550") {
		t.Fatalf("state %s attempts %d last_error %q", state, attempts, last)
	}
}
