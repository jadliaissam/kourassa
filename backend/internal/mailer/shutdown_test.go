package mailer

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// Shutdown while an email is being sent (here the SMTP server goes quiet after
// its greeting) must release the job with its attempt given back, not count a
// failed attempt or bury it.
func TestShutdownMidSendReleasesTheJob(t *testing.T) {
	owner, api := testdb.NewAPI(t)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	connected := make(chan struct{}, 4)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte("220 hello\r\n")) // then silence
			connected <- struct{}{}
		}
	}()
	m, err := NewSMTP(SMTPConfig{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, From: fixedFrom})
	if err != nil {
		t.Fatal(err)
	}

	w := jobs.NewWorker(api, jobs.Options{Concurrency: 1, PollInterval: 10 * time.Millisecond, ShutdownGrace: 200 * time.Millisecond})
	w.Register(KindSendEmail, Handler(m))
	if err := db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error {
		_, err := Enqueue(ctx, tx, Payload{Template: "test", To: "student@example.test", Locale: "fr"})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = w.Run(rctx); close(done) }()
	select {
	case <-connected:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker never connected to the SMTP server")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return")
	}

	var state string
	var attempts int
	var lastError *string
	var lockedUntil *time.Time
	if err := owner.QueryRow(ctx, `SELECT state, attempts, last_error, locked_until FROM jobs`).Scan(&state, &attempts, &lastError, &lockedUntil); err != nil {
		t.Fatal(err)
	}
	if state != "queued" || attempts != 0 || lastError != nil || lockedUntil != nil {
		t.Fatalf("job not released: state %s attempts %d last_error %v locked_until %v", state, attempts, lastError, lockedUntil)
	}
}
