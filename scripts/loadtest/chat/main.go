// Command chat is the M8-T06b chat fan-out load test: N students (300 by
// default) and their professor hold a socket each on one class whose
// channel is on; one message at a time is sent over a socket (chat.send),
// alternately by the professor and by a student, and every socket waits for
// its chat.message event and then fetches the message the way the web does
// (GET …/messages?after=<its last id>). It measures, per message, the time
// from the send to the last socket's event and to the last socket's fetch,
// the send's ack, errors and lost deliveries, the API's RSS and the
// database's active backends, and prints a JSON report.
//
// Setup writes a throwaway org straight into the database (owner URL): a
// professor, N students, their memberships and signed-in sessions (the
// session token is stored as its SHA-256). The course and class go through
// the API as the professor, who turns the class channel on. Use it against
// a local or staging stack only: it creates N accounts.
//
//	go run . -base http://localhost:8094 -db postgres://… -pid <api pid>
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
	base, db      string
	n             int
	rounds        int
	gap           time.Duration
	fetch         bool
	pid           int
	out           string
	connectSpread time.Duration
	timeout       time.Duration
}

func main() {
	var c config
	flag.StringVar(&c.base, "base", "http://localhost:8094", "the site (web origin; /app is proxied to the API)")
	flag.StringVar(&c.db, "db", os.Getenv("LOADTEST_DATABASE_URL"), "owner database URL for the setup")
	flag.IntVar(&c.n, "n", 300, "students (each holds a socket; the professor holds one more)")
	flag.IntVar(&c.rounds, "rounds", 10, "messages sent, one at a time")
	flag.DurationVar(&c.gap, "gap", 2*time.Second, "pause between two messages, after the last delivery")
	flag.BoolVar(&c.fetch, "fetch", true, "every socket fetches the message after its event, as the web does")
	flag.IntVar(&c.pid, "pid", 0, "the API's process id, for RSS samples (optional)")
	flag.StringVar(&c.out, "out", "", "write the JSON report here too")
	flag.DurationVar(&c.connectSpread, "connect", 5*time.Second, "sockets connect over this time, before the first message")
	flag.DurationVar(&c.timeout, "timeout", 15*time.Second, "a delivery missing by then is lost")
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
	When      time.Time `json:"when"`
	Base      string    `json:"base"`
	Students  int       `json:"students"`
	Sockets   int       `json:"sockets"`
	Rounds    int       `json:"rounds"`
	Fetch     bool      `json:"fetch_after_event"`
	Errors    int       `json:"errors"`
	ErrorList []string  `json:"error_list,omitempty"`
	// Deliveries expected (sockets × rounds) and seen.
	EventsExpected  int `json:"events_expected"`
	EventsSeen      int `json:"events_seen"`
	FetchesExpected int `json:"fetches_expected,omitempty"`
	FetchesSeen     int `json:"fetches_seen,omitempty"`
	// Per message: send → ack, send → the last socket's event, send → the last socket's fetch.
	AckMs       Latency `json:"ack_ms"`
	LastEventMs Latency `json:"last_event_ms"`
	LastFetchMs Latency `json:"last_fetch_ms,omitzero"`
	// Every socket and message: send → event, send → fetch.
	EventMs     Latency       `json:"event_ms"`
	FetchMs     Latency       `json:"fetch_ms,omitzero"`
	PerRound    []RoundResult `json:"per_round"`
	RSSBeforeMB float64       `json:"api_rss_before_mb,omitempty"`
	RSSMaxMB    float64       `json:"api_rss_max_mb,omitempty"`
	ActiveMax   int           `json:"db_active_max"`
	Pass        bool          `json:"pass"`
}

// RoundResult is one message.
type RoundResult struct {
	Sender      string  `json:"sender"`
	AckMs       float64 `json:"ack_ms"`
	LastEventMs float64 `json:"last_event_ms"`
	LastFetchMs float64 `json:"last_fetch_ms,omitempty"`
	Events      int     `json:"events"`
	Fetches     int     `json:"fetches,omitempty"`
}

// Latency is a distribution in milliseconds.
type Latency struct {
	P50, P95, P99, Max, Mean float64
}

func (l Latency) IsZero() bool { return l == Latency{} }

func dist(v []float64) Latency {
	if len(v) == 0 {
		return Latency{}
	}
	s := slices.Clone(v)
	slices.Sort(s)
	sum := 0.0
	for _, x := range s {
		sum += x
	}
	p := func(q float64) float64 {
		i := int(math.Ceil(q/100*float64(len(s)))) - 1
		return round1(s[max(0, min(i, len(s)-1))])
	}
	return Latency{P50: p(50), P95: p(95), P99: p(99), Max: round1(s[len(s)-1]), Mean: round1(sum / float64(len(s)))}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

type fixture struct {
	org, prof, class, channel uuid.UUID
	profToken                 string
	students                  []string // session tokens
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
	log.Printf("setup: org %s, class %s, channel %s, %d students", f.org, f.class, f.channel, len(f.students))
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
	ids := make([]uuid.UUID, c.n)
	for i := range c.n {
		ids[i] = uuid.New()
		var token string
		token, hash = newToken()
		if err := ex(`INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`,
			ids[i], f.org, fmt.Sprintf("s%03d-%s@loadtest.invalid", i, tag), fmt.Sprintf("Étudiant %03d Test", i)); err != nil {
			return nil, err
		}
		if err := ex(`INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, $3, $4, $5)`, uuid.New(), ids[i], hash, exp, f.org); err != nil {
			return nil, err
		}
		f.students = append(f.students, token)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// The course and class as the professor, through the API.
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
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`,
			uuid.New(), f.org, f.class, id); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	// The class channel on, as the professor.
	var chat struct {
		Chat struct {
			Channels []struct {
				ID   uuid.UUID
				Kind string
			}
		}
	}
	if err := apiJSON(ctx, c.base, f.profToken, "PUT", "/app/classes/"+f.class.String()+"/chat-settings", map[string]any{"class_enabled": true}, &chat); err != nil {
		return nil, err
	}
	for _, ch := range chat.Chat.Channels {
		if ch.Kind == "class" {
			f.channel = ch.ID
		}
	}
	if f.channel == uuid.Nil {
		return nil, fmt.Errorf("no class channel after turning it on")
	}
	return f, nil
}

// cookie carries the session under both of its names (M8-T09), as the other
// load tests do: the sessions are made in the database, not by a login.
func cookie(token string) string {
	return "__Host-kourassa_session=" + token + "; kourassa_session=" + token
}

// The fetches of 300 sockets go out at once: keep their connections.
var client = &http.Client{Transport: &http.Transport{MaxIdleConns: 1000, MaxIdleConnsPerHost: 1000, IdleConnTimeout: time.Minute}}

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
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, b)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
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

type wsConn struct {
	ws      *websocket.Conn
	mu      sync.Mutex
	pending map[string]chan wsMsg
	onPush  func(m wsMsg, at time.Time)
}

func dial(ctx context.Context, base, token string, onPush func(wsMsg, time.Time)) (*wsConn, error) {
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
			at := time.Now()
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
					c.onPush(m, at)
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

// reader is one socket's side: when its chat.message events arrived and
// when its fetch held each message.
type reader struct {
	token   string
	conn    *wsConn
	mu      sync.Mutex
	events  map[string]time.Time
	fetched map[string]time.Time
	last    string // the largest message id fetched (the web's cursor)
	fetchMu sync.Mutex
}

func load(ctx context.Context, c config, pool *pgxpool.Pool, f *fixture) (*Report, error) {
	rep := &Report{When: time.Now().UTC(), Base: c.base, Students: c.n, Sockets: c.n + 1, Rounds: c.rounds, Fetch: c.fetch}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var emu sync.Mutex
	fail := func(s string) {
		emu.Lock()
		rep.Errors++
		if len(rep.ErrorList) < 20 {
			rep.ErrorList = append(rep.ErrorList, s)
		}
		emu.Unlock()
	}

	channel := f.channel.String()
	fetch := func(r *reader) {
		r.fetchMu.Lock() // one fetch in flight per channel, as the web
		defer r.fetchMu.Unlock()
		q := "?limit=50"
		if r.last != "" {
			q += "&after=" + r.last
		}
		var page struct{ Messages []struct{ ID string } }
		if err := apiJSON(ctx, c.base, r.token, "GET", "/app/chat/channels/"+channel+"/messages"+q, nil, &page); err != nil {
			if ctx.Err() == nil {
				fail("fetch: " + err.Error())
			}
			return
		}
		at := time.Now()
		r.mu.Lock()
		for _, m := range page.Messages {
			if _, ok := r.fetched[m.ID]; !ok {
				r.fetched[m.ID] = at
			}
			if m.ID > r.last {
				r.last = m.ID
			}
		}
		r.mu.Unlock()
	}

	readers := make([]*reader, 0, c.n+1)
	readers = append(readers, &reader{token: f.profToken})
	for _, t := range f.students {
		readers = append(readers, &reader{token: t})
	}
	for _, r := range readers {
		r.events, r.fetched = map[string]time.Time{}, map[string]time.Time{}
	}

	// Samplers: RSS and the database's active backends.
	var (
		smu       sync.Mutex
		rssMax    float64
		activeMax int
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
	rep.RSSBeforeMB = round1(rss())
	samplerDone := make(chan struct{})
	go func() {
		defer close(samplerDone)
		for t := time.NewTicker(100 * time.Millisecond); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			var active int
			_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state = 'active')
				FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`).Scan(&active)
			r := rss()
			smu.Lock()
			activeMax, rssMax = max(activeMax, active), max(rssMax, r)
			smu.Unlock()
		}
	}()

	// Connect every socket over connectSpread.
	var cwg sync.WaitGroup
	var connectErr atomic.Value
	for _, r := range readers {
		cwg.Go(func() {
			time.Sleep(time.Duration(mrand.Int64N(int64(c.connectSpread) + 1)))
			ws, err := dial(ctx, c.base, r.token, func(m wsMsg, at time.Time) {
				if m.Type != "chat.message" {
					return
				}
				var d struct{ Channel, ID string }
				if json.Unmarshal(m.Data, &d) != nil || d.Channel != channel {
					return
				}
				r.mu.Lock()
				r.events[d.ID] = at
				r.mu.Unlock()
				if c.fetch {
					go fetch(r)
				}
			})
			if err != nil {
				connectErr.Store(err)
				return
			}
			r.conn = ws
		})
	}
	cwg.Wait()
	if err, _ := connectErr.Load().(error); err != nil {
		return nil, fmt.Errorf("socket: %w", err)
	}
	log.Printf("%d sockets connected (%d students + the professor); %d messages", len(readers), c.n, c.rounds)
	// Each reader's first page (empty), as the web reads when the channel opens.
	if c.fetch {
		var wg sync.WaitGroup
		for _, r := range readers {
			wg.Go(func() { fetch(r) })
		}
		wg.Wait()
	}

	var acks, lastEvents, lastFetches, events, fetches []float64
	for round := range c.rounds {
		// Alternately the professor and the first student send.
		sender, who := readers[0], "professor"
		if round%2 == 1 {
			sender, who = readers[1], "student"
		}
		sctx, scancel := context.WithTimeout(ctx, c.timeout)
		t0 := time.Now()
		m, err := sender.conn.send(sctx, "chat.send", map[string]any{
			"channel_id": f.channel, "client_id": uuid.NewString(), "body": fmt.Sprintf("Message %d de la charge", round+1),
		})
		ackMs := float64(time.Since(t0).Microseconds()) / 1000
		scancel()
		if err != nil || m.OK == nil || !*m.OK {
			code := "refused"
			if err != nil {
				code = err.Error()
			} else if m.Error != nil {
				code = m.Error.Code
			}
			fail(fmt.Sprintf("send %d: %s", round+1, code))
			continue
		}
		var ack struct{ Message struct{ ID string } }
		if err := json.Unmarshal(m.Data, &ack); err != nil || ack.Message.ID == "" {
			fail(fmt.Sprintf("send %d: no message in the ack", round+1))
			continue
		}
		id := ack.Message.ID

		// Wait for every socket's event (and fetch), or the timeout.
		deadline := time.Now().Add(c.timeout)
		var ev, fe []float64
		for {
			ev, fe = ev[:0], fe[:0]
			for _, r := range readers {
				r.mu.Lock()
				if at, ok := r.events[id]; ok {
					ev = append(ev, float64(at.Sub(t0).Microseconds())/1000)
				}
				if at, ok := r.fetched[id]; ok {
					fe = append(fe, float64(at.Sub(t0).Microseconds())/1000)
				}
				r.mu.Unlock()
			}
			done := len(ev) == len(readers) && (!c.fetch || len(fe) == len(readers))
			if done || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		rr := RoundResult{Sender: who, AckMs: round1(ackMs), Events: len(ev), Fetches: len(fe)}
		if len(ev) > 0 {
			rr.LastEventMs = round1(slices.Max(ev))
			lastEvents = append(lastEvents, slices.Max(ev))
		}
		if len(fe) > 0 {
			rr.LastFetchMs = round1(slices.Max(fe))
			lastFetches = append(lastFetches, slices.Max(fe))
		}
		acks = append(acks, ackMs)
		events = append(events, ev...)
		fetches = append(fetches, fe...)
		rep.EventsSeen += len(ev)
		rep.FetchesSeen += len(fe)
		rep.PerRound = append(rep.PerRound, rr)
		log.Printf("message %d (%s): ack %.1f ms, last event %.1f ms (%d/%d), last fetch %.1f ms (%d)", round+1, who, rr.AckMs, rr.LastEventMs, len(ev), len(readers), rr.LastFetchMs, len(fe))
		if round < c.rounds-1 {
			time.Sleep(c.gap)
		}
	}
	cancel()
	<-samplerDone

	rep.EventsExpected = len(readers) * c.rounds
	if c.fetch {
		rep.FetchesExpected = rep.EventsExpected
	}
	rep.AckMs, rep.LastEventMs, rep.LastFetchMs = dist(acks), dist(lastEvents), dist(lastFetches)
	rep.EventMs, rep.FetchMs = dist(events), dist(fetches)
	rep.RSSMaxMB, rep.ActiveMax = round1(rssMax), activeMax
	rep.Pass = rep.Errors == 0 && rep.EventsSeen == rep.EventsExpected && rep.FetchesSeen == rep.FetchesExpected
	for _, r := range readers {
		if r.conn != nil {
			_ = r.conn.ws.Close(websocket.StatusNormalClosure, "")
		}
	}
	return rep, nil
}
