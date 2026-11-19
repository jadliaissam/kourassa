// Command lab is the M4-T09c lab load test: N students (60 by default) in a
// live lab of 2 hours, each saving an answer to one of its exercises about
// every 2 minutes, half of the saves with a phone photo (2 MB by default):
// the file is signed (POST /app/files), sent to the bucket (the presigned
// PUT) and named in the save (PUT …/submission). The professor watches the
// progress grid over the socket (lab.grid_watch) and counts the pushes. It
// measures each step's latency, errors, lost revisions (an acknowledged
// save the database does not hold), the pushes the grid received, the
// API's RSS and the database's lock waits, and prints a JSON report.
//
// Setup writes a throwaway org straight into the database (owner URL): a
// professor, N students, their memberships, signed-in sessions, an open
// attendance session and every student present in it. The course, class and
// the live lab (its exercises, opened, every exercise released) go through
// the API as the professor. Use it against a local or staging stack only:
// it creates N accounts and N × saves objects in the bucket.
//
//	go run . -base http://localhost:8093 -db postgres://… -pid <api pid>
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
	base, db    string
	n           int
	exercises   int
	duration    time.Duration
	every       time.Duration
	imageShare  float64
	imageBytes  int
	pid         int
	out         string
	startSpread time.Duration
	timeout     time.Duration
	pushGrace   time.Duration
	budget      time.Duration
}

func main() {
	var c config
	flag.StringVar(&c.base, "base", "http://localhost:8093", "the site (/app is the API)")
	flag.StringVar(&c.db, "db", os.Getenv("LOADTEST_DATABASE_URL"), "owner database URL for the setup")
	flag.IntVar(&c.n, "n", 60, "students")
	flag.IntVar(&c.exercises, "exercises", 6, "exercises in the lab")
	flag.DurationVar(&c.duration, "duration", 2*time.Hour, "how long the students work")
	flag.DurationVar(&c.every, "every", 2*time.Minute, "each student saves about this often")
	flag.Float64Var(&c.imageShare, "images", 0.5, "the share of saves that send a photo")
	flag.IntVar(&c.imageBytes, "size", 2<<20, "a photo's size in bytes (at most 10 MB)")
	flag.IntVar(&c.pid, "pid", 0, "the API's process id, for RSS samples (optional)")
	flag.StringVar(&c.out, "out", "", "write the JSON report here too")
	flag.DurationVar(&c.startSpread, "start", 60*time.Second, "students begin over this time")
	flag.DurationVar(&c.timeout, "timeout", 30*time.Second, "a step without an answer by then is an error")
	flag.DurationVar(&c.pushGrace, "grace", 5*time.Second, "after the last save, wait this long for the grid's pushes")
	flag.DurationVar(&c.budget, "budget", time.Second, "the p95 of each step (sign, upload, save) must stay under this")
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
	Exercises       int       `json:"exercises"`
	DurationSeconds float64   `json:"duration_seconds"`
	SaveEverySecond float64   `json:"save_every_seconds"`
	ImageShare      float64   `json:"image_share"`
	ImageBytes      int       `json:"image_bytes"`
	SavesSent       int64     `json:"saves_sent"`
	SavesAcked      int64     `json:"saves_acked"`
	ImagesSent      int64     `json:"images_sent"`
	// ImagesSaved: acknowledged saves naming a photo; ImagesStored: the
	// revisions' files in the database (must be equal).
	ImagesSaved  int64 `json:"images_saved"`
	ImagesStored int64 `json:"images_stored"`
	// GridDropped: the professor's socket closed during the run (its error).
	GridDropped     string   `json:"grid_dropped,omitempty"`
	BytesUploaded   int64    `json:"bytes_uploaded"`
	Errors          int64    `json:"errors"`
	ErrorCodes      []string `json:"error_codes,omitempty"`
	SignLatencyMs   Latency  `json:"sign_latency_ms"`
	UploadLatencyMs Latency  `json:"upload_latency_ms"`
	SaveLatencyMs   Latency  `json:"save_latency_ms"`
	// SaveWithImageMs: the save of an answer naming a photo (the server
	// checks the object in the bucket first).
	SaveWithImageMs Latency `json:"save_with_image_latency_ms"`
	// BudgetMs: the p95 each step must stay under (the pass rule).
	BudgetMs        float64  `json:"p95_budget_ms"`
	AnswersChecked  int      `json:"answers_checked"`
	LostRevisions   int      `json:"lost_revisions"`
	LostExamples    []string `json:"lost_examples,omitempty"`
	RevisionsStored int      `json:"revisions_stored"`
	GridPushes      int64    `json:"grid_pushes"`
	RSSBeforeMB     float64  `json:"api_rss_before_mb,omitempty"`
	RSSMaxMB        float64  `json:"api_rss_max_mb,omitempty"`
	LockWaitsMax    int      `json:"db_lock_waits_max"`
	ActiveConnsMax  int      `json:"db_active_max"`
	Deadlocks       int64    `json:"db_deadlocks"`
	Pass            bool     `json:"pass"`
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
	org, prof, class, session, lab uuid.UUID
	profToken                      string
	exercises                      []uuid.UUID
	students                       []student
}

type student struct {
	id, member uuid.UUID
	token      string
}

func newToken() (string, []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	t := base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(t))
	return t, h[:]
}

func run(ctx context.Context, c config) (*Report, error) {
	if c.imageBytes <= 0 || c.imageBytes > 10<<20 {
		return nil, fmt.Errorf("-size: 1 byte to 10 MB")
	}
	pool, err := pgxpool.New(ctx, c.db)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	f, err := setup(ctx, c, pool)
	if err != nil {
		return nil, fmt.Errorf("setup: %w", err)
	}
	log.Printf("setup: org %s, class %s, lab %s, %d students, %d exercises; working for %s", f.org, f.class, f.lab, len(f.students), len(f.exercises), c.duration)
	return load(ctx, c, pool, f)
}

func setup(ctx context.Context, c config, pool *pgxpool.Pool) (*fixture, error) {
	f := &fixture{org: uuid.New(), prof: uuid.New()}
	tag := f.org.String()[:8]
	exp := time.Now().Add(c.duration + 24*time.Hour)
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
		s := student{id: uuid.New(), member: uuid.New()}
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

	// The course and class as the professor; the members, the open session
	// and everyone present straight in.
	var course struct{ Course struct{ ID uuid.UUID } }
	if err := apiJSON(ctx, c.base, f.profToken, "POST", "/app/courses", map[string]any{"title": "Load", "language": "fr"}, &course); err != nil {
		return nil, err
	}
	var class struct{ Class struct{ ID uuid.UUID } }
	if err := apiJSON(ctx, c.base, f.profToken, "POST", "/app/classes", map[string]any{"title": "TP " + tag, "course_id": course.Course.ID, "semester_id": sem}, &class); err != nil {
		return nil, err
	}
	f.class, f.session = class.Class.ID, uuid.New()
	tx, err = pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, 'open', now(), $4, 10, decode(repeat('ab', 32), 'hex'), $5)`, f.session, f.org, f.class, time.Now().Add(c.duration+time.Hour), f.prof); err != nil {
		return nil, err
	}
	for _, s := range f.students {
		if _, err := tx.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, s.member, f.org, f.class, s.id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, checked_in_at, source) VALUES ($1, $2, $3, $4, 'present', now(), 'qr')`,
			f.session, s.member, f.class, f.org); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// The live lab: its exercises, opened, each released.
	root := "/app/classes/" + f.class.String() + "/labs"
	var lab struct {
		Lab struct {
			ID    uuid.UUID
			Items []struct{ ID uuid.UUID } `json:"exercises_list"`
		}
	}
	if err := apiJSON(ctx, c.base, f.profToken, "POST", root, map[string]any{"title": "TP chargé " + tag, "kind": "live", "session_id": f.session}, &lab); err != nil {
		return nil, err
	}
	f.lab = lab.Lab.ID
	one := root + "/" + f.lab.String()
	for i := range c.exercises {
		if err := apiJSON(ctx, c.base, f.profToken, "POST", one+"/exercises", map[string]any{"title": fmt.Sprintf("Exercice %d", i+1), "body_md": "Faites une capture d’écran du résultat."}, &lab); err != nil {
			return nil, err
		}
	}
	if err := apiJSON(ctx, c.base, f.profToken, "POST", one+"/open", nil, nil); err != nil {
		return nil, err
	}
	for _, e := range lab.Lab.Items {
		if err := apiJSON(ctx, c.base, f.profToken, "POST", one+"/exercises/"+e.ID.String()+"/release", nil, nil); err != nil {
			return nil, err
		}
		f.exercises = append(f.exercises, e.ID)
	}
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

func code(err error) string {
	if ae, ok := err.(*apiError); ok {
		var b struct{ Error struct{ Code string } }
		_ = json.Unmarshal([]byte(ae.body), &b)
		if b.Error.Code != "" {
			return b.Error.Code
		}
		return strconv.Itoa(ae.status)
	}
	return err.Error()
}

// presigned is the signed upload of a file.
type presigned struct {
	File   struct{ ID uuid.UUID }
	Upload struct {
		Method  string
		URL     string
		Headers map[string]string
	}
}

// upload signs a photo as the student and sends its bytes to the bucket.
func upload(ctx context.Context, c config, token string, img []byte) (uuid.UUID, float64, float64, error) {
	t := time.Now()
	var p presigned
	if err := apiJSON(ctx, c.base, token, "POST", "/app/files", map[string]any{"purpose": "lab_submission", "name": "capture.jpg", "size": len(img)}, &p); err != nil {
		return uuid.Nil, 0, 0, fmt.Errorf("sign: %w", err)
	}
	sign := float64(time.Since(t).Microseconds()) / 1000
	t = time.Now()
	req, err := http.NewRequestWithContext(ctx, p.Upload.Method, p.Upload.URL, bytes.NewReader(img))
	if err != nil {
		return uuid.Nil, 0, 0, err
	}
	for k, v := range p.Upload.Headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return uuid.Nil, 0, 0, fmt.Errorf("put: %w", err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	_ = res.Body.Close()
	if res.StatusCode >= 300 {
		return uuid.Nil, 0, 0, fmt.Errorf("put: HTTP %d", res.StatusCode)
	}
	return p.File.ID, sign, float64(time.Since(t).Microseconds()) / 1000, nil
}

// watch attaches the professor's socket to the lab's grid and counts the
// lab.submission_updated pushes until ctx ends.
func watch(ctx context.Context, c config, f *fixture, pushes *atomic.Int64, dropped *atomic.Value) (func(), error) {
	u := "ws" + strings.TrimPrefix(c.base, "http") + "/app/ws?v=1"
	ws, _, err := websocket.Dial(ctx, u, &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie(f.profToken)}, "Origin": {c.base}}})
	if err != nil {
		return nil, err
	}
	ws.SetReadLimit(1 << 20)
	acked := make(chan bool, 1)
	subscribed := make(chan struct{})
	go func() {
		var once sync.Once
		for {
			_, b, err := ws.Read(context.Background())
			if err != nil {
				if ctx.Err() == nil {
					dropped.Store(err.Error())
					log.Printf("the professor's grid socket closed: %v", err)
				}
				return
			}
			var m struct {
				Type string
				ID   string
				OK   *bool
			}
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			switch m.Type {
			case "subscribed":
				once.Do(func() { close(subscribed) })
			case "ack":
				if m.ID == "watch" {
					acked <- m.OK != nil && *m.OK
				}
			case "lab.submission_updated":
				pushes.Add(1)
			}
		}
	}()
	select {
	case <-subscribed:
	case <-time.After(10 * time.Second):
		_ = ws.CloseNow()
		return nil, fmt.Errorf("no subscribed message")
	}
	b, _ := json.Marshal(map[string]any{"id": "watch", "type": "lab.grid_watch", "data": map[string]any{"lab_id": f.lab}})
	if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
		return nil, err
	}
	select {
	case ok := <-acked:
		if !ok {
			return nil, fmt.Errorf("lab.grid_watch refused")
		}
	case <-time.After(10 * time.Second):
		return nil, fmt.Errorf("lab.grid_watch: no ack")
	}
	return func() { _ = ws.Close(websocket.StatusNormalClosure, "") }, nil
}

func load(ctx context.Context, c config, pool *pgxpool.Pool, f *fixture) (*Report, error) {
	rep := &Report{When: time.Now().UTC(), Base: c.base, Students: c.n, Exercises: len(f.exercises), SaveEverySecond: c.every.Seconds(),
		ImageShare: c.imageShare, ImageBytes: c.imageBytes}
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
		for t := time.NewTicker(200 * time.Millisecond); ; {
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

	var pushes atomic.Int64
	var dropped atomic.Value
	stopWatch, err := watch(ctx, c, f, &pushes, &dropped)
	if err != nil {
		return nil, fmt.Errorf("the professor's grid: %w", err)
	}
	defer stopWatch()

	// One photo's bytes, shared (JPEG magic, random body: not compressible).
	img := make([]byte, c.imageBytes)
	_, _ = rand.Read(img)
	copy(img, []byte{0xff, 0xd8, 0xff, 0xe0})

	var (
		sent, acked, images, imagesSaved, uploaded, errs atomic.Int64
		mu                                               sync.Mutex
		signLat, upLat, saveLat, saveImgLat              []float64
		codes                                            = map[string]int{}
	)
	fail := func(c string) {
		errs.Add(1)
		mu.Lock()
		codes[c]++
		mu.Unlock()
	}
	type key struct{ member, exercise uuid.UUID }
	acks := make([]map[uuid.UUID]int, c.n) // per student: exercise → last acknowledged rev
	end := time.Now().Add(c.duration)
	var wg sync.WaitGroup
	for i := range c.n {
		wg.Go(func() {
			s := f.students[i]
			acks[i] = map[uuid.UUID]int{}
			time.Sleep(time.Duration(mrand.Int64N(int64(c.startSpread) + 1)))
			next := time.Now()
			for n := 0; ; n++ {
				if next.After(end) {
					return
				}
				time.Sleep(time.Until(next))
				next = next.Add(time.Duration(float64(c.every) * (0.8 + 0.4*mrand.Float64())))
				ex := f.exercises[mrand.IntN(len(f.exercises))]
				fileIDs := []uuid.UUID{}
				withImage := mrand.Float64() < c.imageShare
				sctx, scancel := context.WithTimeout(ctx, c.timeout)
				if withImage {
					id, sign, up, err := upload(sctx, c, s.token, img)
					if err != nil {
						scancel()
						fail("upload: " + code(err))
						continue
					}
					images.Add(1)
					uploaded.Add(int64(len(img)))
					fileIDs = append(fileIDs, id)
					mu.Lock()
					signLat, upLat = append(signLat, sign), append(upLat, up)
					mu.Unlock()
				}
				rev := acks[i][ex]
				var ans struct {
					Answer struct{ Rev int }
				}
				// A 409 carries the stored answer: its rev is the base of the next
				// save, as in the form (one late commit is one error, not many).
				var conflict struct {
					Answer struct{ Rev int }
				}
				t := time.Now()
				err := apiJSON(sctx, c.base, s.token, "PUT", "/app/me/classes/"+f.class.String()+"/labs/"+f.lab.String()+"/exercises/"+ex.String()+"/submission",
					map[string]any{"rev": rev, "text_md": fmt.Sprintf("Réponse %d de l’étudiant %d :\n\n```sql\nSELECT * FROM t%d;\n```", n, i, n), "file_ids": fileIDs}, &ans)
				ms := float64(time.Since(t).Microseconds()) / 1000
				scancel()
				sent.Add(1)
				if err != nil {
					if ae, ok := err.(*apiError); ok && ae.status == http.StatusConflict && json.Unmarshal([]byte(ae.body), &conflict) == nil && conflict.Answer.Rev > rev {
						acks[i][ex] = conflict.Answer.Rev
					}
					fail("save: " + code(err))
					continue
				}
				if ans.Answer.Rev != rev+1 {
					fail(fmt.Sprintf("save: rev %d after %d", ans.Answer.Rev, rev))
				}
				acks[i][ex] = ans.Answer.Rev
				acked.Add(1)
				if withImage {
					imagesSaved.Add(1)
				}
				mu.Lock()
				if withImage {
					saveImgLat = append(saveImgLat, ms)
				} else {
					saveLat = append(saveLat, ms)
				}
				mu.Unlock()
			}
		})
	}
	go func() {
		for t := time.NewTicker(time.Minute); ; {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				log.Printf("saves sent %d, acked %d (%d photos), errors %d, grid pushes %d; %s left", sent.Load(), acked.Load(), images.Load(), errs.Load(), pushes.Load(), time.Until(end).Round(time.Second))
			}
		}
	}()
	wg.Wait()
	// The grid's last pushes.
	for until := time.Now().Add(c.pushGrace); time.Now().Before(until) && pushes.Load() < acked.Load(); {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-samplerDone

	// No lost revisions: each answer's stored rev is the last acknowledged.
	bg := context.Background()
	rows, err := pool.Query(bg, `SELECT member_id, exercise_id, rev FROM lab_submissions WHERE lab_id = $1`, f.lab)
	if err != nil {
		return nil, err
	}
	stored := map[key]int{}
	for rows.Next() {
		var k key
		var rev int
		if err := rows.Scan(&k.member, &k.exercise, &rev); err != nil {
			return nil, err
		}
		stored[k] = rev
	}
	rows.Close()
	for i, m := range acks {
		for ex, rev := range m {
			rep.AnswersChecked++
			if got := stored[key{f.students[i].member, ex}]; got != rev {
				rep.LostRevisions++
				if len(rep.LostExamples) < 5 {
					rep.LostExamples = append(rep.LostExamples, fmt.Sprintf("student %d exercise %s: acked rev %d, stored %d", i, ex, rev, got))
				}
			}
		}
	}
	_ = pool.QueryRow(bg, `SELECT count(*) FROM lab_revisions r JOIN lab_submissions s ON s.id = r.submission_id WHERE s.lab_id = $1`, f.lab).Scan(&rep.RevisionsStored)
	_ = pool.QueryRow(bg, `SELECT count(*) FROM lab_revision_files rf JOIN lab_revisions r ON r.id = rf.revision_id JOIN lab_submissions s ON s.id = r.submission_id WHERE s.lab_id = $1`, f.lab).Scan(&rep.ImagesStored)
	_ = pool.QueryRow(bg, `SELECT coalesce(sum(deadlocks), 0) FROM pg_stat_database`).Scan(&deadAf)
	rep.Deadlocks = deadAf - deadlocksBefore
	rep.DurationSeconds = math.Round(time.Since(rep.When).Seconds())
	rep.SavesSent, rep.SavesAcked, rep.ImagesSent, rep.BytesUploaded, rep.Errors = sent.Load(), acked.Load(), images.Load(), uploaded.Load(), errs.Load()
	rep.GridPushes, rep.ImagesSaved, rep.BudgetMs = pushes.Load(), imagesSaved.Load(), float64(c.budget.Milliseconds())
	if d, ok := dropped.Load().(string); ok {
		rep.GridDropped = d
	}
	for c, n := range codes {
		rep.ErrorCodes = append(rep.ErrorCodes, fmt.Sprintf("%s ×%d", c, n))
	}
	slices.Sort(rep.ErrorCodes)
	rep.SignLatencyMs, rep.UploadLatencyMs, rep.SaveLatencyMs, rep.SaveWithImageMs = latency(signLat), latency(upLat), latency(saveLat), latency(saveImgLat)
	rep.RSSMaxMB, rep.LockWaitsMax, rep.ActiveConnsMax = math.Round(rssMax*10)/10, lockMax, activeMax
	// Pass: no error, nothing lost, one revision and one grid push per
	// acknowledged save, every acknowledged photo in its revision, and each
	// step's p95 under the budget.
	b := float64(c.budget.Milliseconds())
	inBudget := rep.SignLatencyMs.P95 < b && rep.UploadLatencyMs.P95 < b && rep.SaveLatencyMs.P95 < b && rep.SaveWithImageMs.P95 < b
	rep.Pass = rep.Errors == 0 && rep.LostRevisions == 0 && int64(rep.RevisionsStored) == rep.SavesAcked && rep.GridPushes == rep.SavesAcked &&
		rep.ImagesStored == rep.ImagesSaved && rep.GridDropped == "" && inBudget && rep.SavesAcked > 0
	log.Printf("done: %d saves acked (%d photos, %.0f MB), %d errors, %d lost, %d grid pushes; p95 save %.1f ms, with a photo %.1f ms, upload %.1f ms",
		rep.SavesAcked, rep.ImagesSent, float64(rep.BytesUploaded)/(1<<20), rep.Errors, rep.LostRevisions, rep.GridPushes, rep.SaveLatencyMs.P95, rep.SaveWithImageMs.P95, rep.UploadLatencyMs.P95)
	return rep, nil
}
