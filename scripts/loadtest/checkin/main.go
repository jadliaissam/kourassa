// Command checkin is the M1-T15 check-in load test: N students (300 by
// default) hold a socket each and check in within a window (20 s), the way
// a lecture hall does when the professor projects the code. It measures the
// confirm latency (send → ack), errors, lost check-ins, the API's RSS and
// the database's lock waits, and prints a JSON report.
//
// Setup writes a throwaway org straight into the database (owner URL): a
// professor, N students, their memberships and signed-in sessions (the
// session token is stored as its SHA-256). The course, class and attendance
// session go through the API as the professor. Use it against a local or
// staging stack only: it creates N accounts.
//
//	go run . -base http://localhost:8090 -db postgres://… -pid <api pid>
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type config struct {
	base, db       string
	n              int
	window         time.Duration
	restShare      float64
	tokenShare     float64
	pid            int
	out            string
	connectSpread  time.Duration
	confirmTimeout time.Duration
}

func main() {
	var c config
	flag.StringVar(&c.base, "base", "http://localhost:8090", "the site (web origin; /app is proxied to the API)")
	flag.StringVar(&c.db, "db", os.Getenv("LOADTEST_DATABASE_URL"), "owner database URL for the setup")
	flag.IntVar(&c.n, "n", 300, "students")
	flag.DurationVar(&c.window, "window", 20*time.Second, "the check-ins are spread over this window")
	flag.Float64Var(&c.restShare, "rest", 0.1, "share of students that check in over REST (no socket)")
	flag.Float64Var(&c.tokenShare, "token", 0.3, "share of check-ins with the QR token (the rest type the code)")
	flag.IntVar(&c.pid, "pid", 0, "the API's process id, for RSS samples (optional)")
	flag.StringVar(&c.out, "out", "", "write the JSON report here too")
	flag.DurationVar(&c.connectSpread, "connect", 5*time.Second, "sockets connect over this time, before the window")
	flag.DurationVar(&c.confirmTimeout, "timeout", 10*time.Second, "a check-in without an answer by then is an error")
	flag.Parse()
	if c.db == "" {
		log.Fatal("set -db or LOADTEST_DATABASE_URL (owner database URL)")
	}
	rep, err := run(context.Background(), c)
	if err != nil {
		log.Fatal(err)
	}
	b, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(b))
	if c.out != "" {
		if err := os.WriteFile(c.out, append(b, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	if !rep.Pass {
		os.Exit(1)
	}
}

// Report is the result.
type Report struct {
	When            time.Time `json:"when"`
	Base            string    `json:"base"`
	Students        int       `json:"students"`
	WindowSeconds   float64   `json:"window_seconds"`
	OverSocket      int       `json:"over_socket"`
	OverREST        int       `json:"over_rest"`
	Confirmed       int       `json:"confirmed"`
	Errors          int       `json:"errors"`
	ErrorCodes      []string  `json:"error_codes,omitempty"`
	Retries         int       `json:"retries_code_expired"`
	RecordsInDB     int       `json:"records_in_db"`
	RosterPushes    int64     `json:"roster_pushes"`
	ProjectorPushes int64     `json:"projector_pushes"`
	LatencyMs       Latency   `json:"confirm_latency_ms"`
	RSSMaxMB        float64   `json:"api_rss_max_mb,omitempty"`
	RSSBeforeMB     float64   `json:"api_rss_before_mb,omitempty"`
	LockWaitsMax    int       `json:"db_lock_waits_max"`
	ActiveConnsMax  int       `json:"db_active_max"`
	Deadlocks       int64     `json:"db_deadlocks"`
	P95GoalMet      bool      `json:"p95_under_300ms"`
	Pass            bool      `json:"pass"`
}

// Latency is a distribution in milliseconds.
type Latency struct {
	P50, P95, P99, Max, Mean float64
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(math.Ceil(p/100*float64(len(sorted)))) - 1
	return sorted[max(0, min(i, len(sorted)-1))]
}

type fixture struct {
	org, prof, class, session uuid.UUID
	profToken                 string
	students                  []student
}

type student struct {
	id     uuid.UUID
	token  string
	member uuid.UUID
}

func newToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	t := base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(t))
	return t, h[:]
}

func run(ctx context.Context, c config) (*Report, error) {
	pool, err := pgxpool.New(ctx, c.db)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	f, err := setup(ctx, c, pool)
	if err != nil {
		return nil, fmt.Errorf("setup: %w", err)
	}
	log.Printf("setup: org %s, class %s, session %s, %d students", f.org, f.class, f.session, len(f.students))
	return load(ctx, c, pool, f)
}

func setup(ctx context.Context, c config, pool *pgxpool.Pool) (*fixture, error) {
	f := &fixture{org: uuid.New(), prof: uuid.New()}
	tag := f.org.String()[:8]
	exp := time.Now().Add(24 * time.Hour)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ex := func(sql string, args ...any) error { _, err := tx.Exec(ctx, sql, args...); return err }
	if err := ex(`INSERT INTO orgs (id, name, slug, timezone, locale_default) VALUES ($1, $2, $3, 'Africa/Casablanca', 'fr')`,
		f.org, "Load test "+tag, "loadtest-"+tag); err != nil {
		return nil, err
	}
	if err := ex(`INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Load Prof')`, f.prof, "loadprof-"+tag+"@loadtest.invalid"); err != nil {
		return nil, err
	}
	if err := ex(`INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.org, f.prof); err != nil {
		return nil, err
	}
	year, sem := uuid.New(), uuid.New()
	start := time.Now().AddDate(0, -1, 0)
	if err := ex(`INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, 'LT', $3, $4)`, year, f.org, start, start.AddDate(1, 0, 0)); err != nil {
		return nil, err
	}
	if err := ex(`INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S', $4, $5)`, sem, f.org, year, start, start.AddDate(0, 6, 0)); err != nil {
		return nil, err
	}
	var hash []byte
	f.profToken, hash = newToken()
	if err := ex(`INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, $3, $4, $5)`, uuid.New(), f.prof, hash, exp, f.org); err != nil {
		return nil, err
	}
	for i := range c.n {
		s := student{id: uuid.New()}
		s.token, hash = newToken()
		if err := ex(`INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`,
			s.id, f.org, fmt.Sprintf("s%03d-%s@loadtest.invalid", i, tag), fmt.Sprintf("Étudiant %03d Test", i)); err != nil {
			return nil, err
		}
		if err := ex(`INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, $3, $4, $5)`, uuid.New(), s.id, hash, exp, f.org); err != nil {
			return nil, err
		}
		f.students = append(f.students, s)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// The course, class and session as the professor, through the API.
	var course struct{ Course struct{ ID uuid.UUID } }
	if err := apiJSON(ctx, c.base, f.profToken, "POST", "/app/courses", map[string]any{"title": "Load", "language": "fr"}, &course); err != nil {
		return nil, err
	}
	var class struct{ Class struct{ ID uuid.UUID } }
	if err := apiJSON(ctx, c.base, f.profToken, "POST", "/app/classes", map[string]any{"title": "Amphi " + tag, "course_id": course.Course.ID, "semester_id": sem}, &class); err != nil {
		return nil, err
	}
	f.class = class.Class.ID
	tx, err = pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	for i := range f.students {
		f.students[i].member = uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`,
			f.students[i].member, f.org, f.class, f.students[i].id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	var sess struct{ Session struct{ ID uuid.UUID } }
	if err := apiJSON(ctx, c.base, f.profToken, "POST", "/app/classes/"+f.class.String()+"/attendance/sessions",
		map[string]any{"minutes": 60, "late_after_minutes": 60}, &sess); err != nil {
		return nil, err
	}
	f.session = sess.Session.ID
	return f, nil
}

// cookie carries the session under both of its names (M8-T09): the API
// reads __Host-kourassa_session (COOKIE_SECURE on) or kourassa_session (the plain-http name
// these runs use with COOKIE_SECURE=false), so the token works whichever the
// API was started with. The sessions are made in the database, not by a
// login, so there is no Set-Cookie to take the name from.
func cookie(token string) string {
	return "__Host-kourassa_session=" + token + "; kourassa_session=" + token
}

// apiJSON calls the API as the account of token and decodes the answer.
func apiJSON(ctx context.Context, base, token, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", cookie(token))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return &apiError{status: res.StatusCode, body: string(b)}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

type apiError struct {
	status int
	body   string
}

func (e *apiError) Error() string { return fmt.Sprintf("%d %s", e.status, e.body) }

func (e *apiError) code() string {
	var b struct{ Error struct{ Code string } }
	_ = json.Unmarshal([]byte(e.body), &b)
	if b.Error.Code == "" {
		return strconv.Itoa(e.status)
	}
	return b.Error.Code
}

type wsConn struct {
	ws      *websocket.Conn
	mu      sync.Mutex
	pending map[string]chan wsMsg
	onPush  func(typ string)
}

type wsMsg struct {
	Type  string          `json:"type"`
	ID    string          `json:"id"`
	OK    *bool           `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func dial(ctx context.Context, base, token string, onPush func(string)) (*wsConn, error) {
	u := "ws" + strings.TrimPrefix(base, "http") + "/app/ws?v=1"
	ws, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie(token)}, "Origin": {base}}})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(1 << 20)
	c := &wsConn{ws: ws, pending: map[string]chan wsMsg{}, onPush: onPush}
	subscribed := make(chan struct{})
	go func() {
		var once sync.Once
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			var m wsMsg
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			switch m.Type {
			case "subscribed":
				once.Do(func() { close(subscribed) })
			case "ack":
				c.mu.Lock()
				ch := c.pending[m.ID]
				delete(c.pending, m.ID)
				c.mu.Unlock()
				if ch != nil {
					ch <- m
				}
			default:
				if c.onPush != nil {
					c.onPush(m.Type)
				}
			}
		}
	}()
	select {
	case <-subscribed:
		return c, nil
	case <-time.After(10 * time.Second):
		_ = ws.CloseNow()
		return nil, fmt.Errorf("no subscribed message")
	}
}

func (c *wsConn) send(ctx context.Context, typ string, data any) (wsMsg, error) {
	id := uuid.NewString()
	ch := make(chan wsMsg, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": data})
	if err := c.ws.Write(ctx, websocket.MessageText, b); err != nil {
		return wsMsg{}, err
	}
	select {
	case m := <-ch:
		return m, nil
	case <-ctx.Done():
		return wsMsg{}, ctx.Err()
	}
}

// code is the projector's current token and code, refreshed every second.
type code struct {
	mu          sync.RWMutex
	token, code string
}

func (c *code) get() (string, string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token, c.code
}

func load(ctx context.Context, c config, pool *pgxpool.Pool, f *fixture) (*Report, error) {
	rep := &Report{When: time.Now().UTC(), Base: c.base, Students: c.n, WindowSeconds: c.window.Seconds()}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var cur code
	refresh := func() error {
		var r struct {
			Code struct{ Token, Code string }
		}
		if err := apiJSON(ctx, c.base, f.profToken, "GET", "/app/classes/"+f.class.String()+"/attendance/sessions/"+f.session.String()+"/code", nil, &r); err != nil {
			return err
		}
		cur.mu.Lock()
		cur.token, cur.code = r.Code.Token, r.Code.Code
		cur.mu.Unlock()
		return nil
	}
	if err := refresh(); err != nil {
		return nil, err
	}
	go func() {
		for t := time.NewTicker(time.Second); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = refresh()
			}
		}
	}()

	// The professor's screens: the projector and the live roster count the
	// pushes (no lost check-ins).
	var projPushes, rosterPushes atomic.Int64
	proj, err := dial(ctx, c.base, f.profToken, func(t string) {
		if t == "attendance.checked_in" {
			projPushes.Add(1)
		}
	})
	if err != nil {
		return nil, fmt.Errorf("projector socket: %w", err)
	}
	if m, err := proj.send(ctx, "attendance.projector", map[string]any{"session_id": f.session}); err != nil || m.OK == nil || !*m.OK {
		return nil, fmt.Errorf("projector: %v %+v", err, m.Error)
	}
	roster, err := dial(ctx, c.base, f.profToken, func(t string) {
		if t == "attendance.roster_update" {
			rosterPushes.Add(1)
		}
	})
	if err != nil {
		return nil, fmt.Errorf("roster socket: %w", err)
	}
	if m, err := roster.send(ctx, "attendance.roster", map[string]any{"session_id": f.session}); err != nil || m.OK == nil || !*m.OK {
		return nil, fmt.Errorf("roster: %v %+v", err, m.Error)
	}

	// Samplers: RSS and database lock waits.
	var (
		smu                     sync.Mutex
		rssMax                  float64
		lockMax, activeMax      int
		deadlocksBefore, deadAf int64
	)
	rss := func() float64 {
		if c.pid == 0 {
			return 0
		}
		out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(c.pid)).Output()
		if err != nil {
			return 0
		}
		kb, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
		return kb / 1024
	}
	rep.RSSBeforeMB = rss()
	_ = pool.QueryRow(ctx, `SELECT coalesce(sum(deadlocks), 0) FROM pg_stat_database`).Scan(&deadlocksBefore)
	samplerDone := make(chan struct{})
	go func() {
		defer close(samplerDone)
		for t := time.NewTicker(100 * time.Millisecond); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			var locks, active int
			_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE wait_event_type = 'Lock'), count(*) FILTER (WHERE state = 'active')
				FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`).Scan(&locks, &active)
			r := rss()
			smu.Lock()
			lockMax, activeMax, rssMax = max(lockMax, locks), max(activeMax, active), max(rssMax, r)
			smu.Unlock()
		}
	}()

	// Connect the socket students over connectSpread.
	nREST := int(math.Round(c.restShare * float64(c.n)))
	conns := make([]*wsConn, c.n)
	var cwg sync.WaitGroup
	var connectErr atomic.Value
	for i := nREST; i < c.n; i++ {
		cwg.Go(func() {
			time.Sleep(time.Duration(mrand.Int64N(int64(c.connectSpread) + 1)))
			ws, err := dial(ctx, c.base, f.students[i].token, nil)
			if err != nil {
				connectErr.Store(err)
				return
			}
			conns[i] = ws
		})
	}
	cwg.Wait()
	if err, _ := connectErr.Load().(error); err != nil {
		return nil, fmt.Errorf("student socket: %w", err)
	}
	log.Printf("%d sockets connected (+2 professor); %d students over REST; checking in over %s", c.n-nREST, nREST, c.window)

	type result struct {
		ms      float64
		err     string
		retried bool
	}
	results := make([]result, c.n)
	var wg sync.WaitGroup
	t0 := time.Now()
	for i := range c.n {
		wg.Go(func() {
			time.Sleep(time.Duration(mrand.Int64N(int64(c.window) + 1)))
			useToken := mrand.Float64() < c.tokenShare
			attempt := func() (float64, string) {
				tok, cd := cur.get()
				body := map[string]any{"session_id": f.session}
				if useToken {
					body["token"] = tok
				} else {
					body["code"] = cd
				}
				cctx, ccancel := context.WithTimeout(ctx, c.confirmTimeout)
				defer ccancel()
				start := time.Now()
				if conns[i] == nil {
					err := apiJSON(cctx, c.base, f.students[i].token, "POST", "/app/attendance/check-in", body, nil)
					ms := float64(time.Since(start).Microseconds()) / 1000
					if ae, ok := err.(*apiError); ok {
						return ms, ae.code()
					} else if err != nil {
						return ms, "transport: " + err.Error()
					}
					return ms, ""
				}
				m, err := conns[i].send(cctx, "attendance.check_in", body)
				ms := float64(time.Since(start).Microseconds()) / 1000
				switch {
				case err != nil:
					return ms, "transport: " + err.Error()
				case m.OK == nil || !*m.OK:
					if m.Error != nil {
						return ms, m.Error.Code
					}
					return ms, "refused"
				}
				return ms, ""
			}
			ms, code := attempt()
			// A code that rotated between the read and the send: the student
			// types the new one (as in the room).
			if code == "code_expired" || code == "wrong_code" {
				results[i].retried = true
				ms, code = attempt()
			}
			results[i].ms, results[i].err = ms, code
		})
	}
	wg.Wait()
	elapsed := time.Since(t0)
	time.Sleep(500 * time.Millisecond) // the last pushes
	cancel()
	<-samplerDone

	var lat []float64
	for _, r := range results {
		if r.retried {
			rep.Retries++
		}
		if r.err != "" {
			rep.Errors++
			rep.ErrorCodes = append(rep.ErrorCodes, r.err)
			continue
		}
		rep.Confirmed++
		lat = append(lat, r.ms)
	}
	slices.Sort(lat)
	sum := 0.0
	for _, v := range lat {
		sum += v
	}
	if len(lat) > 0 {
		rep.LatencyMs = Latency{P50: percentile(lat, 50), P95: percentile(lat, 95), P99: percentile(lat, 99), Max: lat[len(lat)-1], Mean: sum / float64(len(lat))}
	}
	rep.OverREST, rep.OverSocket = nREST, c.n-nREST
	bg := context.Background()
	_ = pool.QueryRow(bg, `SELECT count(*) FROM attendance_records WHERE session_id = $1 AND status = 'present'`, f.session).Scan(&rep.RecordsInDB)
	_ = pool.QueryRow(bg, `SELECT coalesce(sum(deadlocks), 0) FROM pg_stat_database`).Scan(&deadAf)
	rep.Deadlocks = deadAf - deadlocksBefore
	rep.RosterPushes, rep.ProjectorPushes = rosterPushes.Load(), projPushes.Load()
	rep.RSSMaxMB, rep.LockWaitsMax, rep.ActiveConnsMax = math.Round(rssMax*10)/10, lockMax, activeMax
	rep.P95GoalMet = rep.LatencyMs.P95 < 300
	rep.Pass = rep.Errors == 0 && rep.RecordsInDB == c.n && rep.RosterPushes == int64(c.n) && rep.ProjectorPushes == int64(c.n)
	log.Printf("done in %s: %d confirmed, %d errors, p95 %.1f ms", elapsed.Round(time.Millisecond), rep.Confirmed, rep.Errors, rep.LatencyMs.P95)
	for _, w := range conns {
		if w != nil {
			_ = w.ws.Close(websocket.StatusNormalClosure, "")
		}
	}
	_ = proj.ws.Close(websocket.StatusNormalClosure, "")
	_ = roster.ws.Close(websocket.StatusNormalClosure, "")
	return rep, nil
}
