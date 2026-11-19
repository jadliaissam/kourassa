// Command quiz is the M3-T20 quiz load test: N students (300 by default)
// take one quiz with a shared deadline (the quiz's close, no time limit),
// each holding a socket and saving an answer about every 10 s for the
// whole window (20 min by default), the way a lecture hall does during an
// exam. Nobody submits: at the deadline the sweeper (attempts.submit_due)
// submits and scores every attempt. It measures the save latency (send →
// ack), errors, lost answers (an acknowledged save the database does not
// hold), how long after the deadline every attempt is submitted and scored,
// the API's RSS and the database's lock waits, and prints a JSON report.
//
// Setup writes a throwaway org straight into the database (owner URL): a
// professor, N students, their memberships and signed-in sessions, and the
// course's questions. The course, class and quiz go through the API as the
// professor. Use it against a local or staging stack only: it creates N
// accounts.
//
//	go run . -base http://localhost:8092 -db postgres://… -pid <api pid>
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
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type config struct {
	base, db      string
	class         string
	n             int
	duration      time.Duration
	every         time.Duration
	pid           int
	out           string
	startSpread   time.Duration
	ackTimeout    time.Duration
	submitGoal    time.Duration
	submitTimeout time.Duration
}

func main() {
	var c config
	flag.StringVar(&c.base, "base", "http://localhost:8092", "the site (/app is the API)")
	flag.StringVar(&c.db, "db", os.Getenv("LOADTEST_DATABASE_URL"), "owner database URL for the setup")
	flag.StringVar(&c.class, "class", "", "an existing class's id: the test students join it and the quiz is made in it, as its professor (default: a throwaway org)")
	flag.IntVar(&c.n, "n", 300, "students")
	flag.DurationVar(&c.duration, "duration", 20*time.Minute, "from the setup to the shared deadline (rounded up to the minute: the window is set to the minute)")
	flag.DurationVar(&c.every, "every", 10*time.Second, "each student saves an answer about this often")
	flag.IntVar(&c.pid, "pid", 0, "the API's process id, for RSS samples (optional)")
	flag.StringVar(&c.out, "out", "", "write the JSON report here too")
	flag.DurationVar(&c.startSpread, "start", 60*time.Second, "students connect and start their attempt over this time")
	flag.DurationVar(&c.ackTimeout, "timeout", 10*time.Second, "a save without an answer by then is an error")
	flag.DurationVar(&c.submitGoal, "goal", 5*time.Second, "every attempt submitted and scored within this after the deadline (the acceptance)")
	flag.DurationVar(&c.submitTimeout, "wait", 60*time.Second, "stop waiting for the auto-submit after this")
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
	Questions       int       `json:"questions"`
	WindowSeconds   float64   `json:"window_seconds"`
	SaveEverySecond float64   `json:"save_every_seconds"`
	Started         int       `json:"attempts_started"`
	StartErrors     []string  `json:"start_errors,omitempty"`
	StartLatencyMs  Latency   `json:"start_latency_ms"`
	SavesSent       int64     `json:"saves_sent"`
	SavesAcked      int64     `json:"saves_acked"`
	SavesClosed     int64     `json:"saves_after_deadline"`
	Errors          int64     `json:"errors"`
	ErrorCodes      []string  `json:"error_codes,omitempty"`
	SaveLatencyMs   Latency   `json:"save_latency_ms"`
	AnswersChecked  int       `json:"answers_checked"`
	LostAnswers     int       `json:"lost_answers"`
	LostExamples    []string  `json:"lost_examples,omitempty"`
	Submitted       int       `json:"attempts_submitted"`
	Scored          int       `json:"attempts_scored"`
	AtDeadline      int       `json:"submitted_at_the_deadline"`
	AllSubmittedS   float64   `json:"all_submitted_after_deadline_s"`
	AllScoredS      float64   `json:"all_scored_after_deadline_s"`
	// Extended are the attempts given more time during the run (the
	// professor's "Plus de temps"): each is due at its own deadline.
	Extended       int     `json:"attempts_extended"`
	ExtendedScored int     `json:"attempts_extended_scored"`
	ExtendedLastS  float64 `json:"extended_scored_after_their_deadline_s"`
	RSSMaxMB       float64 `json:"api_rss_max_mb,omitempty"`
	RSSBeforeMB    float64 `json:"api_rss_before_mb,omitempty"`
	LockWaitsMax   int     `json:"db_lock_waits_max"`
	ActiveConnsMax int     `json:"db_active_max"`
	Deadlocks      int64   `json:"db_deadlocks"`
	Pass           bool    `json:"pass"`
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

func latency(v []float64) Latency {
	if len(v) == 0 {
		return Latency{}
	}
	slices.Sort(v)
	sum := 0.0
	for _, x := range v {
		sum += x
	}
	r := func(x float64) float64 { return math.Round(x*10) / 10 }
	return Latency{P50: r(percentile(v, 50)), P95: r(percentile(v, 95)), P99: r(percentile(v, 99)), Max: r(v[len(v)-1]), Mean: r(sum / float64(len(v)))}
}

type fixture struct {
	org, prof, class, quiz uuid.UUID
	profToken              string
	students               []student
	deadline               time.Time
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
	log.Printf("setup: org %s, class %s, quiz %s, %d students, deadline %s (in %s)", f.org, f.class, f.quiz, len(f.students),
		f.deadline.Format(time.RFC3339), time.Until(f.deadline).Round(time.Second))
	return load(ctx, c, pool, f)
}

// The quiz's questions, one of each kind and more of the common ones.
var questionBank = []struct{ kind, data, key string }{
	{"single", `{"choices":[{"id":"a","text":"O(n)"},{"id":"b","text":"O(n log n)"},{"id":"c","text":"O(n²)"},{"id":"d","text":"O(1)"}]}`, `{"correct":["b"]}`},
	{"single", `{"choices":[{"id":"a","text":"Pile"},{"id":"b","text":"File"},{"id":"c","text":"Tas"}]}`, `{"correct":["a"]}`},
	{"single", `{"choices":[{"id":"a","text":"2"},{"id":"b","text":"4"},{"id":"c","text":"8"}]}`, `{"correct":["c"]}`},
	{"multiple", `{"choices":[{"id":"a","text":"Fusion"},{"id":"b","text":"Rapide"},{"id":"c","text":"Insertion"}],"partial_credit":true}`, `{"correct":["a","c"]}`},
	{"multiple", `{"choices":[{"id":"a","text":"TCP"},{"id":"b","text":"UDP"},{"id":"c","text":"HTTP"},{"id":"d","text":"IP"}],"partial_credit":true}`, `{"correct":["a","b"]}`},
	{"true_false", `{}`, `{"value":true}`},
	{"true_false", `{}`, `{"value":false}`},
	{"numeric", `{}`, `{"number":3.14,"tolerance":0.01}`},
	{"short_text", `{}`, `{"accepted":["Dijkstra"]}`},
	{"word_bag", `{"blanks":2,"words":[{"id":"w1","text":"bulles"},{"id":"w2","text":"fusion"},{"id":"w3","text":"log"}]}`, `{"blanks":["w2","w3"]}`},
}

func setup(ctx context.Context, c config, pool *pgxpool.Pool) (*fixture, error) {
	if c.class != "" {
		return setupInClass(ctx, c, pool)
	}
	f := &fixture{org: uuid.New(), prof: uuid.New()}
	tag := f.org.String()[:8]
	exp := time.Now().Add(48 * time.Hour)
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

	// The course and class as the professor; members and questions straight in.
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
	items, err := addQuestions(ctx, tx, course.Course.ID, f.prof, tag)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return f, makeQuiz(ctx, c, f, tag, items)
}

// addQuestions writes the quiz's questions into the course's bank.
func addQuestions(ctx context.Context, tx pgx.Tx, course, prof uuid.UUID, tag string) ([]map[string]any, error) {
	items := make([]map[string]any, 0, len(questionBank))
	for i, q := range questionBank {
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb)`,
			id, course, prof, q.kind, fmt.Sprintf("Test de charge %s · question %d", tag, i+1), q.data, q.key); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"question_id": id, "points": 2})
	}
	return items, nil
}

// setupInClass uses an existing class: its org, professor (a new session
// of theirs) and course. N test students join it; the questions go into
// the course's bank and the quiz into the class.
func setupInClass(ctx context.Context, c config, pool *pgxpool.Pool) (*fixture, error) {
	class, err := uuid.Parse(c.class)
	if err != nil {
		return nil, fmt.Errorf("-class: %w", err)
	}
	f := &fixture{class: class}
	var course uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT org_id, owner_id, course_id FROM classes WHERE id = $1 AND archived_at IS NULL`, class).Scan(&f.org, &f.prof, &course); err != nil {
		return nil, fmt.Errorf("the class (not found or archived): %w", err)
	}
	tag := uuid.NewString()[:8]
	exp := time.Now().Add(48 * time.Hour)
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var hash []byte
	f.profToken, hash = newToken()
	if _, err := tx.Exec(ctx, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, $3, $4, $5)`, uuid.New(), f.prof, hash, exp, f.org); err != nil {
		return nil, err
	}
	for i := range c.n {
		s := student{id: uuid.New(), member: uuid.New()}
		s.token, hash = newToken()
		for _, x := range []struct {
			q    string
			args []any
		}{
			{`INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`,
				[]any{s.id, f.org, fmt.Sprintf("s%03d-%s@loadtest.invalid", i, tag), fmt.Sprintf("Charge %03d %s", i, tag)}},
			{`INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, $3, $4, $5)`, []any{uuid.New(), s.id, hash, exp, f.org}},
			{`INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, []any{s.member, f.org, class, s.id}},
		} {
			if _, err := tx.Exec(ctx, x.q, x.args...); err != nil {
				return nil, err
			}
		}
		f.students = append(f.students, s)
	}
	items, err := addQuestions(ctx, tx, course, f.prof, tag)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return f, makeQuiz(ctx, c, f, tag, items)
}

// makeQuiz creates and publishes the quiz as the professor: open now,
// closing at the shared deadline (no time limit), one attempt each.
func makeQuiz(ctx context.Context, c config, f *fixture, tag string, items []map[string]any) error {

	// The window is the org's wall clock, to the minute.
	var quiz struct {
		Quiz struct {
			ID       uuid.UUID
			ClosesAt time.Time `json:"closes_at"`
		}
	}
	root := "/app/classes/" + f.class.String() + "/quizzes"
	if err := apiJSON(ctx, c.base, f.profToken, "POST", root, map[string]any{"title": "Examen " + tag}, &quiz); err != nil {
		return err
	}
	f.quiz = quiz.Quiz.ID
	one := root + "/" + f.quiz.String()
	if err := apiJSON(ctx, c.base, f.profToken, "PUT", one+"/items", map[string]any{"items": items}, nil); err != nil {
		return err
	}
	var tz string
	if err := pgxQueryTZ(ctx, c, f.org, &tz); err != nil {
		return err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return err
	}
	now := time.Now().In(loc)
	opens := now.Add(-time.Minute).Truncate(time.Minute)
	closes := now.Add(c.duration).Add(time.Minute - time.Nanosecond).Truncate(time.Minute)
	if err := apiJSON(ctx, c.base, f.profToken, "PUT", one, map[string]any{
		"title": "Examen " + tag, "category_id": nil, "opens_at": opens.Format("2006-01-02T15:04"), "closes_at": closes.Format("2006-01-02T15:04"),
		"time_limit_minutes": nil, "max_attempts": 1, "scoring_policy": "best", "navigation": "free", "shuffle_questions": true, "shuffle_choices": true,
	}, nil); err != nil {
		return err
	}
	if err := apiJSON(ctx, c.base, f.profToken, "POST", one+"/publish", nil, &quiz); err != nil {
		return err
	}
	f.deadline = quiz.Quiz.ClosesAt
	if f.deadline.IsZero() {
		f.deadline = closes
	}
	return nil
}

// pgxQueryTZ reads the org's time zone (the quiz window is its wall clock).
func pgxQueryTZ(ctx context.Context, c config, org uuid.UUID, tz *string) error {
	pool, err := pgxpool.New(ctx, c.db)
	if err != nil {
		return err
	}
	defer pool.Close()
	return pool.QueryRow(ctx, `SELECT timezone FROM orgs WHERE id = $1`, org).Scan(tz)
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

func dial(ctx context.Context, base, token string) (*wsConn, error) {
	u := "ws" + strings.TrimPrefix(base, "http") + "/app/ws?v=1"
	ws, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie(token)}, "Origin": {base}}})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(1 << 20)
	c := &wsConn{ws: ws, pending: map[string]chan wsMsg{}}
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
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return wsMsg{}, ctx.Err()
	}
}

// submittedAllDue: every attempt was submitted and scored, each at its own
// deadline (submitted_at = deadline_at).
func submittedAllDue(r *Report) bool {
	return r.Scored == r.Started && r.AtDeadline == r.Started
}

// question is an attempt's question as the student reads it.
type question struct {
	QuestionID uuid.UUID `json:"question_id"`
	Kind       string    `json:"kind"`
	Choices    []struct {
		ID string `json:"id"`
	} `json:"choices"`
	Blanks int `json:"blanks"`
	Words  []struct {
		ID string `json:"id"`
	} `json:"words"`
}

// answerFor gives a random answer that fits the question.
func answerFor(q question) any {
	pick := func(n int) int { return mrand.IntN(max(n, 1)) }
	switch q.Kind {
	case "single":
		return q.Choices[pick(len(q.Choices))].ID
	case "multiple":
		var out []string
		for _, ch := range q.Choices {
			if mrand.IntN(2) == 0 {
				out = append(out, ch.ID)
			}
		}
		if len(out) == 0 {
			out = []string{q.Choices[0].ID}
		}
		return out
	case "true_false":
		return []string{"true", "false"}[pick(2)]
	case "numeric":
		return fmt.Sprintf("3,%02d", mrand.IntN(100))
	case "short_text":
		return []string{"Dijkstra", "dijkstra", "Prim", "Kruskal", "Bellman-Ford"}[pick(5)]
	case "word_bag":
		// Each word at most once (a repeated word is refused), a blank
		// sometimes left empty.
		words := make([]string, len(q.Words))
		for i, w := range q.Words {
			words[i] = w.ID
		}
		mrand.Shuffle(len(words), func(i, j int) { words[i], words[j] = words[j], words[i] })
		out := make([]string, q.Blanks)
		for i := range out {
			if i < len(words) && mrand.IntN(4) > 0 {
				out[i] = words[i]
			}
		}
		return out
	}
	return nil
}

// saved is the last acknowledged save of a question.
type saved struct {
	rev    int64
	answer any
}

func load(ctx context.Context, c config, pool *pgxpool.Pool, f *fixture) (*Report, error) {
	rep := &Report{When: time.Now().UTC(), Base: c.base, Students: c.n, Questions: len(questionBank), SaveEverySecond: c.every.Seconds()}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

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
	rep.RSSBeforeMB = math.Round(rss()*10) / 10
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

	var (
		sent, acked, closed, errs atomic.Int64
		mu                        sync.Mutex
		saveLat, startLat         []float64
		codes                     = map[string]int{}
	)
	fail := func(code string) {
		errs.Add(1)
		mu.Lock()
		codes[code]++
		mu.Unlock()
	}
	attempts := make([]uuid.UUID, c.n)
	acks := make([]map[uuid.UUID]saved, c.n)
	// Students stop saving just before the deadline, as the quiz screen does.
	stopAt := f.deadline.Add(-200 * time.Millisecond)
	start := "/app/me/classes/" + f.class.String() + "/quizzes/" + f.quiz.String() + "/attempts"
	var wg sync.WaitGroup
	for i := range c.n {
		wg.Go(func() {
			time.Sleep(time.Duration(mrand.Int64N(int64(c.startSpread) + 1)))
			ws, err := dial(ctx, c.base, f.students[i].token)
			if err != nil {
				fail("dial: " + err.Error())
				return
			}
			defer func() { _ = ws.ws.Close(websocket.StatusNormalClosure, "") }()
			var at struct {
				Attempt struct {
					ID        uuid.UUID  `json:"id"`
					Questions []question `json:"questions"`
				}
			}
			t0 := time.Now()
			if err := apiJSON(ctx, c.base, f.students[i].token, "POST", start, nil, &at); err != nil {
				code := err.Error()
				if ae, ok := err.(*apiError); ok {
					code = ae.code()
				}
				mu.Lock()
				rep.StartErrors = append(rep.StartErrors, code)
				mu.Unlock()
				fail("start: " + code)
				return
			}
			ms := float64(time.Since(t0).Microseconds()) / 1000
			mu.Lock()
			startLat = append(startLat, ms)
			mu.Unlock()
			attempts[i] = at.Attempt.ID
			qs := at.Attempt.Questions
			revs := map[uuid.UUID]int64{}
			acks[i] = map[uuid.UUID]saved{}
			next := time.Now().Add(time.Duration(mrand.Int64N(int64(c.every) + 1)))
			for {
				// The next save about `every` later (±20 %), until the deadline.
				if next.After(stopAt) {
					return
				}
				time.Sleep(time.Until(next))
				next = next.Add(time.Duration(float64(c.every) * (0.8 + 0.4*mrand.Float64())))
				q := qs[mrand.IntN(len(qs))]
				revs[q.QuestionID]++
				rev, ans := revs[q.QuestionID], answerFor(q)
				sctx, scancel := context.WithTimeout(ctx, c.ackTimeout)
				t := time.Now()
				m, err := ws.send(sctx, "attempt.answer_save", map[string]any{"attempt_id": at.Attempt.ID, "question_id": q.QuestionID, "rev": rev, "answer": ans})
				ms := float64(time.Since(t).Microseconds()) / 1000
				scancel()
				sent.Add(1)
				switch {
				case err != nil:
					fail("transport: " + err.Error())
					continue
				case m.OK == nil || !*m.OK:
					code := "refused"
					if m.Error != nil {
						code = m.Error.Code
					}
					if code == "attempt_closed" && time.Now().After(f.deadline.Add(-time.Second)) {
						closed.Add(1) // raced the deadline: refused, not lost
						continue
					}
					fail(code)
					continue
				}
				var a struct {
					Rev int64 `json:"rev"`
				}
				_ = json.Unmarshal(m.Data, &a)
				if a.Rev != rev {
					fail(fmt.Sprintf("ack rev %d for %d", a.Rev, rev))
					continue
				}
				acked.Add(1)
				acks[i][q.QuestionID] = saved{rev: rev, answer: ans}
				mu.Lock()
				saveLat = append(saveLat, ms)
				mu.Unlock()
			}
		})
	}
	// Progress, every minute.
	go func() {
		for t := time.NewTicker(time.Minute); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				log.Printf("saves sent %d, acked %d, errors %d; deadline in %s", sent.Load(), acked.Load(), errs.Load(), time.Until(f.deadline).Round(time.Second))
			}
		}
	}()
	wg.Wait()

	// The deadline: nobody submits; the sweeper must submit and score all.
	for _, a := range attempts {
		if a != uuid.Nil {
			rep.Started++
		}
	}
	time.Sleep(time.Until(f.deadline))
	// The attempts due at the shared deadline (not those given more time).
	waitUntil := f.deadline.Add(c.submitTimeout)
	rep.AllSubmittedS, rep.AllScoredS = -1, -1 // -1: not reached within the wait
	submittedSeen := false
	for time.Now().Before(waitUntil) {
		var due, submitted, scored int
		_ = pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE state <> 'in_progress'), count(*) FILTER (WHERE state = 'scored')
			FROM attempts WHERE assessment_id = $1 AND deadline_at <= $2`, f.quiz, f.deadline).Scan(&due, &submitted, &scored)
		since := time.Since(f.deadline).Seconds()
		if submitted == due && !submittedSeen {
			submittedSeen = true
			rep.AllSubmittedS = math.Round(since*100) / 100
		}
		if scored == due {
			rep.AllScoredS = math.Round(since*100) / 100
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-samplerDone

	bg := context.Background()
	// Attempts given more time: each submitted and scored after its own
	// deadline (the latest one bounds the wait).
	var last time.Time
	_ = pool.QueryRow(bg, `SELECT count(*), coalesce(max(deadline_at), $2) FROM attempts WHERE assessment_id = $1 AND deadline_at > $2`, f.quiz, f.deadline).Scan(&rep.Extended, &last)
	if rep.Extended > 0 {
		rep.ExtendedLastS = -1
		log.Printf("%d attempt(s) given more time, the last due at %s: waiting for them", rep.Extended, last.Format(time.RFC3339))
		time.Sleep(time.Until(last))
		for until := last.Add(c.submitTimeout); time.Now().Before(until); time.Sleep(50 * time.Millisecond) {
			_ = pool.QueryRow(bg, `SELECT count(*) FILTER (WHERE state = 'scored') FROM attempts WHERE assessment_id = $1 AND deadline_at > $2`, f.quiz, f.deadline).Scan(&rep.ExtendedScored)
			if rep.ExtendedScored == rep.Extended {
				rep.ExtendedLastS = math.Round(time.Since(last).Seconds()*100) / 100
				break
			}
		}
	}
	_ = pool.QueryRow(bg, `SELECT count(*) FILTER (WHERE state <> 'in_progress'), count(*) FILTER (WHERE state = 'scored'), count(*) FILTER (WHERE submitted_at = deadline_at)
		FROM attempts WHERE assessment_id = $1`, f.quiz).Scan(&rep.Submitted, &rep.Scored, &rep.AtDeadline)

	// No lost answers: every acknowledged save is what the database holds
	// (or a later rev of it, whose ack timed out).
	rows, err := pool.Query(bg, `SELECT w.attempt_id, w.question_id, w.rev, w.answer::text FROM attempt_answers w JOIN attempts t ON t.id = w.attempt_id WHERE t.assessment_id = $1`, f.quiz)
	if err != nil {
		return nil, err
	}
	type key struct{ attempt, question uuid.UUID }
	stored := map[key]saved{}
	for rows.Next() {
		var k key
		var rev int64
		var text string
		if err := rows.Scan(&k.attempt, &k.question, &rev, &text); err != nil {
			return nil, err
		}
		var v any
		_ = json.Unmarshal([]byte(text), &v)
		stored[k] = saved{rev: rev, answer: v}
	}
	rows.Close()
	for i, a := range attempts {
		for q, s := range acks[i] {
			rep.AnswersChecked++
			got, ok := stored[key{a, q}]
			var want any
			b, _ := json.Marshal(s.answer)
			_ = json.Unmarshal(b, &want)
			if !ok || got.rev < s.rev || (got.rev == s.rev && !reflect.DeepEqual(got.answer, want)) {
				rep.LostAnswers++
				if len(rep.LostExamples) < 5 {
					rep.LostExamples = append(rep.LostExamples, fmt.Sprintf("attempt %s question %s: acked rev %d %v, stored %v rev %d %v", a, q, s.rev, want, ok, got.rev, got.answer))
				}
			}
		}
	}

	_ = pool.QueryRow(bg, `SELECT coalesce(sum(deadlocks), 0) FROM pg_stat_database`).Scan(&deadAf)
	rep.Deadlocks = deadAf - deadlocksBefore
	rep.WindowSeconds = math.Round(time.Since(rep.When).Seconds())
	rep.SavesSent, rep.SavesAcked, rep.SavesClosed, rep.Errors = sent.Load(), acked.Load(), closed.Load(), errs.Load()
	for code, n := range codes {
		rep.ErrorCodes = append(rep.ErrorCodes, fmt.Sprintf("%s ×%d", code, n))
	}
	slices.Sort(rep.ErrorCodes)
	rep.SaveLatencyMs, rep.StartLatencyMs = latency(saveLat), latency(startLat)
	rep.RSSMaxMB, rep.LockWaitsMax, rep.ActiveConnsMax = math.Round(rssMax*10)/10, lockMax, activeMax
	scoredInTime := rep.AllScoredS >= 0 && rep.AllScoredS <= c.submitGoal.Seconds() && submittedAllDue(rep) &&
		(rep.Extended == 0 || (rep.ExtendedScored == rep.Extended && rep.ExtendedLastS >= 0 && rep.ExtendedLastS <= c.submitGoal.Seconds()))
	rep.Pass = rep.Errors == 0 && rep.LostAnswers == 0 && rep.Started == c.n && scoredInTime
	log.Printf("done: %d saves acked, %d errors, %d lost; all submitted %.2f s and scored %.2f s after the deadline; p95 save %.1f ms",
		rep.SavesAcked, rep.Errors, rep.LostAnswers, rep.AllSubmittedS, rep.AllScoredS, rep.SaveLatencyMs.P95)
	return rep, nil
}
