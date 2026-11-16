package announcements_test

// The fan-out check of M7-T08b (docs/perf/announcement-fanout.md): an
// announcement published at once to a class of 300 students, both email
// switches on for everyone, through the route. One request, one
// transaction; the statements it sends do not grow with the class (the same
// count for 3 and for 300 students: no N+1); 300 notifications, 300 email
// jobs and 300 stored events. The timings are logged (go test -v -run
// TestPublishFanOut), not asserted.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

// timing records each statement sent on a pool with its duration, and
// the transactions begun.
type timing struct {
	mu    sync.Mutex
	on    bool
	stmts []stmtTime
}

type stmtTime struct {
	sql string
	d   time.Duration
}

type startKey struct{}

func (c *timing) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, startKey{}, stmtTime{sql: d.SQL, d: time.Duration(time.Now().UnixNano())})
}

func (c *timing) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	s, ok := ctx.Value(startKey{}).(stmtTime)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.on {
		c.stmts = append(c.stmts, stmtTime{sql: s.sql, d: time.Duration(time.Now().UnixNano()) - s.d})
	}
}

func (c *timing) start() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.on, c.stmts = true, nil
}

func (c *timing) stop() []stmtTime {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.on = false
	return c.stmts
}

// label is a statement's sqlc name (its "-- name:" line) or its first words.
func label(sql string) string {
	sql = strings.TrimSpace(sql)
	if strings.HasPrefix(sql, "-- name: ") {
		return strings.Fields(sql)[2]
	}
	if i := strings.IndexAny(sql, "\n("); i > 0 {
		sql = sql[:i]
	}
	if len(sql) > 48 {
		sql = sql[:48]
	}
	return strings.TrimSpace(sql)
}

// fanOut publishes one announcement now to a class of n active students
// whose announcements email is on (and the class's), and returns the
// request's duration and its statements.
func fanOut(t *testing.T, n int) (time.Duration, []stmtTime) {
	t.Helper()
	f := newFixture(t)
	org := f.w.A.Org.ID
	code := "FNSMALLA"
	if n > 100 {
		code = "FNLARGEA"
	}
	class := f.class(t, code)
	f.exec(t, `WITH s AS (SELECT gen_random_uuid() AS acc, gen_random_uuid() AS m FROM generate_series(1, $3::int)),
		a AS (INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT acc, 'student', $1, acc::text || '@fan.test', 'S' FROM s)
		INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT m, $1, $2, acc, 'active' FROM s`, org, class, n)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email)
		SELECT account_id, 'announcements', true FROM class_members WHERE class_id = $1`, class)
	nt.ClassEmail(t, f.owner, class, true, notify.CatAnnouncements)

	// The routes on a pool whose statements are timed.
	tr := &timing{}
	cfg := f.api.Config()
	cfg.ConnConfig.Tracer = tr
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, auth.New(config.Default(), pool))
	announcements.New(pool).Routes(reg)
	// Warm the pool's connection (its setup statements are not the request's).
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}

	path := "/app/classes/" + class.String() + "/announcements"
	tr.start()
	began := time.Now()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(`{"title":"Examen déplacé","body_md":"L'examen a lieu **lundi** en amphi A."}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(f.w.ProfA)
	mux.ServeHTTP(rec, req)
	took := time.Since(began)
	stmts := tr.stop()
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	if got := f.count(t, `SELECT count(*) FROM notifications WHERE class_id = $1 AND kind = $2`, class, notify.AnnouncementPublished); got != n {
		t.Errorf("%d notifications for %d students", got, n)
	}
	if got := f.count(t, `SELECT count(*) FROM jobs WHERE payload->>'template' = 'notification' AND payload->'data'->>'kind' = $1`, notify.AnnouncementPublished); got != n {
		t.Errorf("%d emails queued for %d students", got, n)
	}
	if got := f.count(t, `SELECT count(DISTINCT topic) FROM events WHERE type = $1`, notify.Created); got != n {
		t.Errorf("%d students told live for %d", got, n)
	}
	return took, stmts
}

func TestPublishFanOut(t *testing.T) {
	small, smallStmts := fanOut(t, 3)
	took, stmts := fanOut(t, 300)
	for range 2 {
		again, _ := fanOut(t, 300)
		t.Logf("300 students again: %v", again.Round(time.Microsecond))
	}
	// No N+1: the statements are the same for 3 and for 300 students.
	if len(stmts) != len(smallStmts) {
		t.Errorf("%d statements for 300 students, %d for 3", len(stmts), len(smallStmts))
	}
	begins := 0
	for _, s := range stmts {
		if strings.EqualFold(strings.TrimSpace(s.sql), "begin") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(s.sql)), "begin ") {
			begins++
		}
	}
	// Two: the session's check (auth), then the action (create, publish,
	// the fan-out, the emails, the events), with nothing committed between.
	if begins != 2 {
		t.Errorf("%d transactions, want 2 (the session's, the action's)", begins)
	}

	// The report (docs/perf/announcement-fanout.md).
	t.Logf("3 students: %v, %d statements; 300 students: %v, %d statements", small.Round(time.Microsecond), len(smallStmts), took.Round(time.Microsecond), len(stmts))
	slow := append([]stmtTime(nil), stmts...)
	sort.SliceStable(slow, func(i, j int) bool { return slow[i].d > slow[j].d })
	var sum time.Duration
	for _, s := range stmts {
		sum += s.d
	}
	t.Logf("in the database: %v over %d statements; the slowest:", sum.Round(time.Microsecond), len(stmts))
	for _, s := range slow[:min(8, len(slow))] {
		t.Logf("  %-40s %v", label(s.sql), s.d.Round(time.Microsecond))
	}
}
