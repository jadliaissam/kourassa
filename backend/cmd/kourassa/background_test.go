package main

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/ai"
	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/engagement"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
	"github.com/jadliaissam/kourassa/backend/internal/push"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// The worker and the sweeper start with the server's request pool, do their
// work, and stop when the context ends.
func TestBackgroundRunsAndStops(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	ctx := context.Background()
	authn := auth.New(config.Default(), api)
	bg, err := newBackground(api, api, mailer.Log{}, authn, realtime.New(api, authn, nil, realtime.Options{}), attendance.New(api, attendance.Config{}), datarights.New(api, datarights.Config{}), materials.New(api), courses.New(api), quizzes.New(api), attempts.New(api), grading.New(api), classes.New(api), files.New(api, nil, files.Limits{}), labs.New(api), notify.New(api), announcements.New(api), ai.New(api, nil), engagement.New(api), surveys.New(api, surveys.Config{}), oauth.New(config.Default(), api), mcp.New(config.Default(), api, authn, oauth.New(config.Default(), api)), push.New(config.Default(), api, nil), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// A dead job older than the retention: the sweeper prunes it on its first tick.
	if _, err := owner.Exec(ctx, `INSERT INTO jobs (id, kind, state, run_at, attempts, updated_at) VALUES ($1, 'old', 'dead', now(), 8, now() - interval '40 days')`, db.NewID()); err != nil {
		t.Fatal(err)
	}
	if err := db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error {
		_, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "test", To: "x@example.test", Locale: "ar"})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	bctx, cancel := context.WithCancel(ctx)
	done := bg.start(bctx)
	deadline := time.Now().Add(15 * time.Second)
	for {
		var n int
		if err := owner.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break // the email job was sent (logged) and the old dead job pruned
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d jobs still in the table after 15 s", n)
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("background did not stop after cancel")
	}
}

// miniSMTP accepts one message at a time and keeps what it received.
type miniSMTP struct {
	ln   net.Listener
	mu   sync.Mutex
	data []string
}

func newMiniSMTP(t *testing.T) *miniSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &miniSMTP{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *miniSMTP) serve(c net.Conn) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(c)
	say := func(l string) { _, _ = c.Write([]byte(l + "\r\n")) }
	say("220 mini")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch verb := strings.ToUpper(strings.Fields(line + " ")[0]); verb {
		case "DATA":
			say("354 go")
			var b bytes.Buffer
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = append(s.data, b.String())
			s.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func TestSendTestEmailCommand(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://unused/x") // required by config, not used for a direct send
	ctx := context.Background()
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := runSendTestEmail(ctx, args, &out)
		return out.String(), err
	}

	for name, args := range map[string][]string{
		"no recipient":    {},
		"bad recipient":   {"--to", "a@example.test\r\nBcc: x@example.test"},
		"display name":    {"--to", "A <a@example.test>"},
		"bad locale":      {"--to", "a@example.test", "--locale", "en"},
		"stray argument":  {"--to", "a@example.test", "extra"},
		"unknown flag":    {"--to", "a@example.test", "--bogus"},
		"empty locale":    {"--to", "a@example.test", "--locale", ""},
		"locale in caps":  {"--to", "a@example.test", "--locale", "AR"},
		"locale in other": {"--to", "a@example.test", "--locale", "ar-MA"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := run(args...); err == nil {
				t.Fatal("accepted")
			}
		})
	}

	t.Run("log mailer says nothing is delivered", func(t *testing.T) {
		t.Setenv("MAILER", "log")
		out, err := run("--to", "a@example.test")
		if err != nil || !strings.Contains(out, "nothing was delivered") || strings.Contains(out, "accepted") {
			t.Fatalf("out %q, err %v", out, err)
		}
	})

	t.Run("smtp", func(t *testing.T) {
		srv := newMiniSMTP(t)
		t.Setenv("MAILER", "smtp")
		t.Setenv("PUBLIC_BASE_URL", "https://kourassa.example.test")
		t.Setenv("SMTP_HOST", "127.0.0.1")
		t.Setenv("SMTP_PORT", strconv.Itoa(srv.ln.Addr().(*net.TCPAddr).Port))
		t.Setenv("SMTP_FROM", "Kourassa <no-reply@example.test>")
		out, err := run("--to", "a@example.test", "--locale", "ar")
		if err != nil || strings.Contains(out, "nothing was delivered") || !strings.Contains(out, "accepted by the SMTP server") {
			t.Fatalf("out %q, err %v", out, err)
		}
		srv.mu.Lock()
		defer srv.mu.Unlock()
		if len(srv.data) != 1 {
			t.Fatalf("%d messages", len(srv.data))
		}
		msg := srv.data[0]
		if !strings.Contains(msg, "To: a@example.test\r\n") || !strings.Contains(msg, "Subject: =?utf-8?q?") || !strings.Contains(msg, "multipart/alternative") {
			t.Fatalf("message:\n%s", msg)
		}
	})
}
