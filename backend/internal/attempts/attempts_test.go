package attempts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// TestDeadline is the task's acceptance check on the formula
// deadline = min(start + limit, close) + extension.
func TestDeadline(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 4, 6, h, m, 0, 0, time.UTC) }
	limit := func(min int32) *int32 { s := min * 60; return &s }
	for name, tc := range map[string]struct {
		start  time.Time
		limit  *int32
		closes time.Time
		ext    int32
		want   time.Time
	}{
		"on time, the limit first":      {at(10, 0), limit(20), at(12, 0), 0, at(10, 20)},
		"a late start, the close first": {at(11, 50), limit(20), at(12, 0), 0, at(12, 0)},
		"no limit: the close":           {at(10, 0), nil, at(12, 0), 0, at(12, 0)},
		"an extension after the limit":  {at(10, 0), limit(20), at(12, 0), 600, at(10, 30)},
		"an extension past the close":   {at(11, 50), limit(20), at(12, 0), 1800, at(12, 30)},
		"no limit, an extension":        {at(10, 0), nil, at(12, 0), 900, at(12, 15)},
		"started in the extension":      {at(12, 10), limit(20), at(12, 0), 1800, at(12, 30)},
		"the limit ends at the close":   {at(11, 40), limit(20), at(12, 0), 0, at(12, 0)},
	} {
		if got := attempts.Deadline(tc.start, tc.limit, tc.closes, tc.ext); !got.Equal(tc.want) {
			t.Errorf("%s: %s, want %s", name, got.Format("15:04"), tc.want.Format("15:04"))
		}
	}
	if got := attempts.LatestStart(at(12, 0), 1800); !got.Equal(at(12, 30)) {
		t.Errorf("latest start: %s", got)
	}
}

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	w     *authztest.World
	authn *auth.Service
	now   *time.Time
	att   *attempts.Service
	quiz  *quizzes.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC) // 09:00 in Casablanca (UTC+1)
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), authn: authn, now: &now}
	clock := func() time.Time { return *f.now }
	quiz := quizzes.New(api).WithClock(clock)
	quiz.Routes(reg)
	f.quiz = quiz
	att := attempts.New(api).WithClock(clock).WithSeed(7, 11)
	f.att = att
	att.Routes(reg)
	// The answer saves come over the socket (M3-T08).
	hub := realtime.New(api, authn, nil, realtime.Options{})
	att.Socket(hub)
	quiz.WithPublisher(hub)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hub.Shutdown(ctx)
	})
	courses.New(api).WithClock(clock).Routes(reg)
	rubrics.New(api).Routes(reg)
	if _, err := owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Africa/Casablanca'`); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fixture) do(method, path, body string, c *http.Cookie, headers ...string) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c, headers...)
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func attempt(t *testing.T, rec *httptest.ResponseRecorder) attempts.Attempt {
	t.Helper()
	var v struct {
		Attempt attempts.Attempt `json:"attempt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v.Attempt
}

// world is a class of org A with student A as an active member, a course
// with four questions (single, multiple, true/false, word bag) and a quiz of
// them, published 10:00–12:00 local (09:00–11:00 UTC), 20 minutes, 2
// attempts.
type world struct {
	class, member, quiz, course uuid.UUID
	questions                   []uuid.UUID
	start                       string // the student's start route
}

// extra questions (kind, prompt, data; an empty key) join the quiz after the four.
func (f fixture) world(t *testing.T, shuffle bool, extra ...[3]string) world {
	t.Helper()
	return f.worldWith(t, shuffle, nil, extra...)
}

// worldWith is world with entries added to the quiz's layout after the
// items: layout gets the course's questions maker and returns the extra
// entries (JSON), e.g. draws (M10-T01a).
func (f fixture) worldWith(t *testing.T, shuffle bool, layout func(add func(kind, prompt, data, key string) uuid.UUID) []string, extra ...[3]string) world {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	prof, org := f.w.A.Professor.ID, f.w.A.Org.ID
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	question := func(kind, prompt, data, key string) uuid.UUID {
		id := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb)`,
			id, course.ID, prof, kind, prompt, data, key); err != nil {
			t.Fatal(err)
		}
		return id
	}
	qs := []uuid.UUID{
		question("single", "Complexité du tri fusion ?", `{"choices":[{"id":"a","text":"O(n)"},{"id":"b","text":"O(n log n)"},{"id":"c","text":"O(n²)"},{"id":"d","text":"O(1)"}]}`, `{"correct":["b"]}`),
		question("multiple", "Tris stables ?", `{"choices":[{"id":"a","text":"Fusion"},{"id":"b","text":"Rapide"},{"id":"c","text":"Insertion"}],"partial_credit":true}`, `{"correct":["a","c"]}`),
		question("true_false", "Un tas est complet.", `{}`, `{"value":true}`),
		question("word_bag", "Le tri [[1]] est en O(n [[2]] n).", `{"blanks":2,"words":[{"id":"w1","text":"bulles"},{"id":"w2","text":"fusion"},{"id":"w3","text":"log"}]}`, `{"blanks":["w2","w3"]}`),
	}
	for _, e := range extra {
		qs = append(qs, question(e[0], e[1], e[2], `{"guidance":"NOTES-PROF"}`))
	}
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: sem.ID, OwnerID: prof,
		Title: "L3", JoinCode: "ATABCDEF", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member := db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, cl.ID, f.w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	root := "/app/classes/" + cl.ID.String() + "/quizzes"
	var z struct{ Quiz quizzes.Quiz }
	_ = json.Unmarshal(f.do("POST", root, `{"title":"Quiz 1"}`, f.w.ProfA).Body.Bytes(), &z)
	one := root + "/" + z.Quiz.ID.String()
	items := []string{}
	for i, id := range qs {
		items = append(items, fmt.Sprintf(`{"question_id":%q,"points":%d}`, id, i+1))
	}
	if layout != nil {
		items = append(items, layout(question)...)
	}
	if rec := f.do("PUT", one+"/items", `{"items":[`+strings.Join(items, ",")+`]}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("PUT", one, fmt.Sprintf(`{"title":"Quiz 1","category_id":null,"opens_at":"2026-04-06T10:00","closes_at":"2026-04-06T12:00","time_limit_minutes":20,"max_attempts":2,"scoring_policy":"best","navigation":"free","shuffle_questions":%v,"shuffle_choices":%v}`, shuffle, shuffle), f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("POST", one+"/publish", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	return world{class: cl.ID, member: member, quiz: z.Quiz.ID, course: course.ID, questions: qs,
		start: "/app/me/classes/" + cl.ID.String() + "/quizzes/" + z.Quiz.ID.String() + "/attempts"}
}

func at(h, m int) time.Time { return time.Date(2026, 4, 6, h, m, 0, 0, time.UTC) }

func order(a attempts.Attempt) string {
	parts := []string{}
	for _, q := range a.Questions {
		ids := []string{q.QuestionID.String()[:8]}
		for _, c := range q.Choices {
			ids = append(ids, c.ID)
		}
		for _, c := range q.Words {
			ids = append(ids, c.ID)
		}
		parts = append(parts, strings.Join(ids, ","))
	}
	return strings.Join(parts, "|")
}

// TestStartAndResume: an attempt starts inside the window with its deadline
// and its own order; starting again resumes it in the same order (the
// acceptance check); the student never receives a key; the bank's later
// edits do not reach it.
func TestStartAndResume(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, true)
	// Before the window.
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "quiz_not_open" {
		t.Fatalf("before the window: %d %s", rec.Code, rec.Body)
	}
	*f.now = at(9, 5)
	rec := f.do("POST", x.start, "", w.StudentAC)
	a := attempt(t, rec)
	if rec.Code != http.StatusCreated || a.State != attempts.InProgress || a.AttemptNo != 1 || a.MaxAttempts != 2 || len(a.Questions) != 4 ||
		!a.StartedAt.Equal(at(9, 5)) || !a.DeadlineAt.Equal(at(9, 25)) || !a.ServerTime.Equal(at(9, 5)) || a.Title != "Quiz 1" {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, leak := range []string{`"correct"`, `"key"`, `"value"`, `"accepted"`, `"partial_credit"`, `"answer_key"`} {
		if strings.Contains(body, leak) {
			t.Errorf("the student receives %s: %s", leak, body)
		}
	}
	for _, q := range a.Questions {
		switch q.Kind {
		case "single":
			if len(q.Choices) != 4 || q.Points != 1 {
				t.Errorf("single: %+v", q)
			}
		case "word_bag":
			if q.Blanks != 2 || len(q.Words) != 3 || q.PromptMD != "Le tri [[1]] est en O(n [[2]] n)." {
				t.Errorf("word bag: %+v", q)
			}
		}
	}
	// The attempt's own IDs: not the bank's, and its key follows them.
	for _, q := range a.Questions {
		for _, c := range q.Choices {
			if len(c.ID) == 1 {
				t.Errorf("a bank choice id reached the student: %s", c.ID)
			}
		}
	}
	var keys []string
	rows, err := f.owner.Query(ctx, `SELECT snapshot->'data'->'choices', snapshot->'key' FROM attempt_questions WHERE attempt_id = $1 AND snapshot->>'kind' = 'single'`, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var choices, key string
		_ = rows.Scan(&choices, &key)
		keys = append(keys, key)
		var k struct{ Correct []string }
		_ = json.Unmarshal([]byte(key), &k)
		var cs []struct{ ID, Text string }
		_ = json.Unmarshal([]byte(choices), &cs)
		right := ""
		for _, c := range cs {
			if len(k.Correct) == 1 && c.ID == k.Correct[0] {
				right = c.Text
			}
		}
		if right != "O(n log n)" {
			t.Errorf("the snapshot's key does not name its right choice: %s %s", choices, key)
		}
	}
	rows.Close()
	if len(keys) != 1 {
		t.Errorf("single snapshots: %v", keys)
	}
	first := order(a)
	// The shuffles: with this seed, neither the questions nor the choices are in the bank's order.
	if strings.HasPrefix(first, x.questions[0].String()[:8]+",a,b,c,d") {
		t.Errorf("not shuffled: %s", first)
	}
	// Resume: the same attempt, in the same order, by POST and by GET.
	*f.now = at(9, 10)
	rec = f.do("POST", x.start, "", w.StudentAC)
	if b := attempt(t, rec); rec.Code != http.StatusOK || b.ID != a.ID || order(b) != first || !b.ServerTime.Equal(at(9, 10)) {
		t.Errorf("resume: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC)
	if b := attempt(t, rec); rec.Code != http.StatusOK || order(b) != first {
		t.Errorf("get: %d %s", rec.Code, rec.Body)
	}
	// The professor edits the question: the attempt keeps its copy.
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET prompt_md = 'Changé', data = '{"choices":[{"id":"z","text":"Autre"},{"id":"y","text":"Encore"}]}' WHERE id = $1`, x.questions[0]); err != nil {
		t.Fatal(err)
	}
	if b := attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC)); order(b) != first || strings.Contains(fmt.Sprint(b.Questions), "Changé") {
		t.Errorf("the bank's edit reached the attempt: %+v", b.Questions)
	}
	// Only its student reads it.
	for name, c := range map[string]*http.Cookie{"a professor": w.ProfA, "the admin": w.AdminC} {
		if rec := f.do("GET", "/app/attempts/"+a.ID.String(), "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", "/app/attempts/"+uuid.NewString(), "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("unknown attempt: %d", rec.Code)
	}

	// Past its deadline, the attempt is submitted as it stood when the next one starts.
	*f.now = at(9, 40)
	rec = f.do("POST", x.start, "", w.StudentAC)
	b := attempt(t, rec)
	if rec.Code != http.StatusCreated || b.AttemptNo != 2 || b.ID == a.ID {
		t.Fatalf("second attempt: %d %s", rec.Code, rec.Body)
	}
	var state string
	var submitted time.Time
	_ = f.owner.QueryRow(ctx, `SELECT state, submitted_at FROM attempts WHERE id = $1`, a.ID).Scan(&state, &submitted)
	if state != attempts.Submitted || !submitted.Equal(at(9, 25)) {
		t.Errorf("the expired attempt: %s at %s", state, submitted)
	}
	// Two attempts used: no third.
	*f.now = at(10, 10)
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "no_attempts_left" {
		t.Errorf("a third attempt: %d %s", rec.Code, rec.Body)
	}
}

// TestWindowAndExtension: after the close, no start; an extension lets a
// student start until close + extension, and carries the deadline past the
// close. No time limit: the close plus the extension.
func TestWindowAndExtension(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, false)
	// A second quiz without a time limit, published while its window is ahead.
	y := f.world2(t)
	*f.now = at(11, 0) // the close (12:00 local)
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "quiz_closed" {
		t.Fatalf("after the close: %d %s", rec.Code, rec.Body)
	}
	// An extension is given before or during the quiz (M3-T05), and works after the close.
	*f.now = at(10, 50)
	quiz := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String()
	if rec := f.do("PUT", quiz+"/extensions/"+x.member.String(), `{"minutes":30}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	*f.now = at(11, 10)
	rec := f.do("POST", x.start, "", w.StudentAC)
	a := attempt(t, rec)
	// min(11:10 + 20 min, 11:00) + 30 min = 11:30.
	if rec.Code != http.StatusCreated || !a.DeadlineAt.Equal(at(11, 30)) {
		t.Fatalf("start in the extension: %d %s", rec.Code, rec.Body)
	}
	var ext int
	_ = f.owner.QueryRow(ctx, `SELECT extension_s FROM attempts WHERE id = $1`, a.ID).Scan(&ext)
	if ext != 1800 {
		t.Errorf("extension kept on the attempt: %d", ext)
	}
	// Without a time limit: the close plus the extension.
	*f.now = at(9, 30)
	if b := attempt(t, f.do("POST", y, "", w.StudentAC)); !b.DeadlineAt.Equal(at(10, 0)) {
		t.Errorf("no limit: %s", b.DeadlineAt)
	}
	// With the questions in the quiz's order and the choices as stored.
	if b := attempt(t, f.do("POST", x.start, "", w.StudentAC)); b.Questions[0].QuestionID != x.questions[0] || b.Questions[0].Choices[0].Text != "O(n)" || b.Questions[0].Choices[3].Text != "O(1)" {
		t.Errorf("shuffles off: %s", order(b))
	}
}

// world2 is a second quiz of the same class, with no time limit, 09:00–11:00
// local (08:00–10:00 UTC): its start route.
func (f fixture) world2(t *testing.T) string {
	t.Helper()
	var class string
	_ = f.owner.QueryRow(context.Background(), `SELECT id::text FROM classes ORDER BY created_at DESC LIMIT 1`).Scan(&class)
	var question string
	_ = f.owner.QueryRow(context.Background(), `SELECT id::text FROM questions WHERE kind = 'true_false' LIMIT 1`).Scan(&question)
	root := "/app/classes/" + class + "/quizzes"
	var z struct{ Quiz quizzes.Quiz }
	_ = json.Unmarshal(f.do("POST", root, `{"title":"Sans limite"}`, f.w.ProfA).Body.Bytes(), &z)
	one := root + "/" + z.Quiz.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, question), f.w.ProfA)
	f.do("PUT", one, `{"title":"Sans limite","category_id":null,"opens_at":"2026-04-06T09:00","closes_at":"2026-04-06T11:00","time_limit_minutes":null,"max_attempts":1,"scoring_policy":"best","navigation":"free","shuffle_questions":true,"shuffle_choices":true}`, f.w.ProfA)
	if rec := f.do("POST", one+"/publish", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	return "/app/me/classes/" + class + "/quizzes/" + z.Quiz.ID.String() + "/attempts"
}

// TestStartRefused: a draft, a pending or removed member, a read-only class,
// another class's route; an impersonation reads but never starts or writes.
func TestStartRefused(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, true)
	*f.now = at(9, 5)
	// Another class's route.
	wrong := "/app/me/classes/" + uuid.NewString() + "/quizzes/" + x.quiz.String() + "/attempts"
	if rec := f.do("POST", wrong, "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("another class: %d", rec.Code)
	}
	// A professor cannot start; nor a student of another org.
	if rec := f.do("POST", x.start, "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("a professor: %d", rec.Code)
	}
	// A pending member.
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'pending' WHERE id = $1`, x.member); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("a pending member: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'active' WHERE id = $1`, x.member); err != nil {
		t.Fatal(err)
	}
	// An impersonation: no start; a read writes nothing.
	imp := "imp-student-" + uuid.NewString()
	if _, err := f.owner.Exec(ctx, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`, db.NewID(), w.StudentA.ID, imp, w.A.Org.ID, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	impC := &http.Cookie{Name: auth.CookieName, Value: imp}
	if rec := f.do("POST", x.start, "", impC); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
		t.Errorf("an impersonation starts: %d %s", rec.Code, rec.Body)
	}
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC, "User-Agent", "phone"))
	var before string
	_ = f.owner.QueryRow(ctx, `SELECT device_log::text FROM attempts WHERE id = $1`, a.ID).Scan(&before)
	if rec := f.do("GET", "/app/attempts/"+a.ID.String(), "", impC, "User-Agent", "admin laptop"); rec.Code != http.StatusOK {
		t.Errorf("an impersonation reads: %d %s", rec.Code, rec.Body)
	}
	var after string
	_ = f.owner.QueryRow(ctx, `SELECT device_log::text FROM attempts WHERE id = $1`, a.ID).Scan(&after)
	if after != before {
		t.Errorf("an impersonation wrote the device log: %s", after)
	}
	// A read-only class reads its attempt and refuses a start.
	if _, err := f.owner.Exec(ctx, `UPDATE attempts SET state = 'submitted', submitted_at = now() WHERE id = $1`, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, x.class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("a read-only class: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("read in a read-only class: %d", rec.Code)
	}
	// A draft quiz is not there for students.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, x.class); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET state = 'draft', published_at = NULL WHERE id = $1`, x.quiz); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", x.start, "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("a draft: %d %s", rec.Code, rec.Body)
	}
	// The snapshot's definer answers only for its own account.
	var n int
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM app_attempt_questions($1, $2, $3)`, x.quiz, w.A.Org.ID, w.StudentA.ID).Scan(&n)
	}); err != nil || n != 0 {
		t.Errorf("another account reads the questions through the definer: %d (%v)", n, err)
	}
}

// TestDeviceLog: a new device joins the log once; the same one does not.
func TestDeviceLog(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, true)
	*f.now = at(9, 5)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC, "User-Agent", "phone", attempts.DeviceHeader, "p1"))
	get := func(ua, dev string) {
		f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC, "User-Agent", ua, attempts.DeviceHeader, dev)
	}
	get("phone", "p1")
	get("laptop", "l1")
	get("laptop", "l1")
	get("phone", "p1")
	var log []struct{ FP string }
	var raw string
	_ = f.owner.QueryRow(ctx, `SELECT device_log::text FROM attempts WHERE id = $1`, a.ID).Scan(&raw)
	_ = json.Unmarshal([]byte(raw), &log)
	if len(log) != 3 || log[0].FP != log[2].FP || log[0].FP == log[1].FP || strings.Contains(raw, "phone") {
		t.Errorf("device log: %s", raw)
	}
}

// TestConcurrentStarts: a double tap starts one attempt.
func TestConcurrentStarts(t *testing.T) {
	f := newFixture(t)
	w := f.w
	x := f.world(t, true)
	*f.now = at(9, 5)
	var wg sync.WaitGroup
	codes := make([]int, 6)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i] = f.do("POST", x.start, "", w.StudentAC).Code
		}(i)
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		switch c {
		case http.StatusCreated:
			created++
		case http.StatusOK:
		default:
			t.Errorf("a start answered %d", c)
		}
	}
	var n int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM attempts`).Scan(&n)
	if created != 1 || n != 1 {
		t.Errorf("%d created, %d rows; want 1 and 1", created, n)
	}
}

// TestDeadlineFollowsTheQuiz: the students who already started follow the
// quiz when its close is pushed back or brought forward, when it is closed
// by hand, and when one of them is given extra time during it.
func TestDeadlineFollowsTheQuiz(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, false) // 10:00–12:00 local (09:00–11:00 UTC), 20 minutes
	y := f.world2(t)       // 09:00–11:00 local (08:00–10:00 UTC), no limit
	deadline := func(start string) time.Time {
		t.Helper()
		var id string
		_ = f.owner.QueryRow(ctx, `SELECT t.id::text FROM attempts t JOIN assessments a ON a.id = t.assessment_id WHERE t.state = 'in_progress' AND $1 LIKE '%' || a.id::text || '%'`, start).Scan(&id)
		var d time.Time
		_ = f.owner.QueryRow(ctx, `SELECT deadline_at FROM attempts WHERE id = $1`, id).Scan(&d)
		return d
	}
	quizOf := func(start string) string {
		return strings.TrimSuffix(strings.Replace(start, "/app/me/classes/", "/app/classes/", 1), "/attempts")
	}
	settings := func(title, opens, closes, limit string) string {
		// The rules as each quiz was published: only the close changes.
		quiz1 := title == "Quiz 1"
		return fmt.Sprintf(`{"title":%q,"category_id":null,"opens_at":%q,"closes_at":%q,"time_limit_minutes":%s,"max_attempts":%d,"scoring_policy":"best","navigation":"free","shuffle_questions":%v,"shuffle_choices":%v}`,
			title, opens, closes, limit, map[bool]int{true: 2, false: 1}[quiz1], !quiz1, !quiz1)
	}

	// No time limit: the deadline is the close.
	*f.now = at(9, 30)
	if a := attempt(t, f.do("POST", y, "", w.StudentAC)); !a.DeadlineAt.Equal(at(10, 0)) {
		t.Fatalf("start: %s", a.DeadlineAt)
	}
	// The close pushed back an hour (a network problem): the started student follows.
	if rec := f.do("PUT", quizOf(y), settings("Sans limite", "2026-04-06T09:00", "2026-04-06T12:00", "null"), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("push the close: %d %s", rec.Code, rec.Body)
	}
	if d := deadline(y); !d.Equal(at(11, 0)) {
		t.Errorf("after the close moved: %s, want 11:00", d)
	}
	// Extra time during the quiz reaches the attempt at once.
	if rec := f.do("PUT", quizOf(y)+"/extensions/"+x.member.String(), `{"minutes":15}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	if d := deadline(y); !d.Equal(at(11, 15)) {
		t.Errorf("after the extension: %s, want 11:15", d)
	}
	// Closed by hand: now, plus the student's extension.
	*f.now = at(9, 45)
	if rec := f.do("POST", quizOf(y)+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	if d := deadline(y); !d.Equal(at(10, 0)) {
		t.Errorf("after the hand close: %s, want 10:00", d)
	}
	// The extension taken away: the attempt ends at the close.
	f.do("PUT", quizOf(y)+"/extensions/"+x.member.String(), `{"minutes":0}`, w.ProfA)
	if rec := f.do("PUT", quizOf(y)+"/extensions/"+x.member.String(), `{"minutes":0}`, w.ProfA); rec.Code != http.StatusConflict && rec.Code != http.StatusOK {
		t.Errorf("remove an extension after the close: %d", rec.Code)
	}

	// With a time limit: the limit stays the bound when the close moves away.
	*f.now = at(9, 50)
	if a := attempt(t, f.do("POST", x.start, "", w.StudentAC)); !a.DeadlineAt.Equal(at(10, 10)) {
		t.Fatalf("start with a limit: %s", a.DeadlineAt)
	}
	if rec := f.do("PUT", quizOf(x.start), settings("Quiz 1", "2026-04-06T10:00", "2026-04-06T13:00", "20"), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("push the close away: %d %s", rec.Code, rec.Body)
	}
	if d := deadline(x.start); !d.Equal(at(10, 10)) {
		t.Errorf("the limit first: %s, want 10:10", d)
	}
	// Brought forward to before the limit ends: the close first.
	if rec := f.do("PUT", quizOf(x.start), settings("Quiz 1", "2026-04-06T10:00", "2026-04-06T11:00", "20"), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("bring the close forward: %d %s", rec.Code, rec.Body)
	}
	if d := deadline(x.start); !d.Equal(at(10, 0)) {
		t.Errorf("the close first: %s, want 10:00", d)
	}
	var meta string
	_ = f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'quiz.updated' ORDER BY at DESC LIMIT 1`).Scan(&meta)
	if !strings.Contains(meta, `"attempts": 1`) {
		t.Errorf("audit of the moved close: %s", meta)
	}
}

// TestOtherStudents: another student, of the same class, another class of
// the org or another org, neither reads nor resumes someone's attempt; each
// gets their own order.
func TestOtherStudents(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.world(t, true)
	*f.now = at(9, 5)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	session := func(account, org uuid.UUID) *http.Cookie {
		token := "student-" + uuid.NewString()
		if _, err := f.owner.Exec(ctx, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4)`,
			db.NewID(), account, token, org); err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: auth.CookieName, Value: token}
	}
	student := func(org uuid.UUID, email string) uuid.UUID {
		acc, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: email, DisplayName: email})
		if err != nil {
			t.Fatal(err)
		}
		return acc.ID
	}
	// A classmate: their own attempt, their own IDs; never the other's.
	mate := student(w.A.Org.ID, "mate@a.test")
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, db.NewID(), w.A.Org.ID, x.class, mate); err != nil {
		t.Fatal(err)
	}
	mateC := session(mate, w.A.Org.ID)
	if rec := f.do("GET", "/app/attempts/"+a.ID.String(), "", mateC); rec.Code != http.StatusNotFound {
		t.Errorf("a classmate reads the attempt: %d", rec.Code)
	}
	b := attempt(t, f.do("POST", x.start, "", mateC))
	if b.ID == a.ID || b.AttemptNo != 1 || b.Questions[0].Choices != nil && a.Questions[0].Choices != nil && b.Questions[0].Choices[0].ID == a.Questions[0].Choices[0].ID {
		t.Errorf("the classmate's attempt: %+v", b)
	}
	// A student of the org outside the class: no start, no read.
	outsider := session(student(w.A.Org.ID, "out@a.test"), w.A.Org.ID)
	if rec := f.do("POST", x.start, "", outsider); rec.Code != http.StatusNotFound {
		t.Errorf("a student outside the class starts: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/attempts/"+a.ID.String(), "", outsider); rec.Code != http.StatusNotFound {
		t.Errorf("a student outside the class reads: %d", rec.Code)
	}
	// A student of another org.
	far := session(student(w.B.Org.ID, "far@b.test"), w.B.Org.ID)
	if rec := f.do("POST", x.start, "", far); rec.Code != http.StatusNotFound {
		t.Errorf("another org's student starts: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/attempts/"+a.ID.String(), "", far); rec.Code != http.StatusNotFound {
		t.Errorf("another org's student reads: %d", rec.Code)
	}
}

func myQuizzes(t *testing.T, rec *httptest.ResponseRecorder) []attempts.MyQuiz {
	t.Helper()
	var v struct {
		Quizzes []attempts.MyQuiz `json:"quizzes"`
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Quizzes
}

// TestMyQuizzes: the class page lists the quizzes a student may take or
// will soon (M3-T07), with the attempt in progress to resume; never a draft,
// nor a quiz closed for them, nor anything for someone outside the class.
func TestMyQuizzes(t *testing.T) {
	f := newFixture(t)
	w := f.w
	x := f.world(t, false)
	list := "/app/me/classes/" + x.class.String() + "/quizzes"
	// A draft is not listed.
	root := "/app/classes/" + x.class.String() + "/quizzes"
	f.do("POST", root, `{"title":"Brouillon"}`, w.ProfA)
	// 09:00 local: opens at 10:00.
	got := myQuizzes(t, f.do("GET", list, "", w.StudentAC))
	if len(got) != 1 || got[0].ID != x.quiz || got[0].State != "scheduled" || got[0].Questions != 4 || got[0].MaxAttempts != 2 || got[0].AttemptsUsed != 0 ||
		got[0].TimeLimitMinutes == nil || *got[0].TimeLimitMinutes != 20 || got[0].AttemptID != nil || !got[0].ClosesAt.Equal(at(11, 0)) {
		t.Fatalf("scheduled: %+v", got)
	}
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	got = myQuizzes(t, f.do("GET", list, "", w.StudentAC))
	if len(got) != 1 || got[0].State != "open" || got[0].AttemptsUsed != 1 || got[0].AttemptID == nil || *got[0].AttemptID != a.ID || !got[0].AttemptDeadlineAt.Equal(a.DeadlineAt) {
		t.Fatalf("in progress: %+v", got)
	}
	// Past the attempt's deadline: nothing to resume.
	*f.now = at(9, 55)
	if got = myQuizzes(t, f.do("GET", list, "", w.StudentAC)); len(got) != 1 || got[0].AttemptID != nil {
		t.Fatalf("expired: %+v", got)
	}
	// An extension: past the close, still there; closed by hand, gone once the attempt ends.
	if rec := f.do("PUT", root+"/"+x.quiz.String()+"/extensions/"+x.member.String(), `{"minutes":30}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	// Closed by hand while a second attempt runs: it keeps its extension
	// (until 11:26), and the quiz stays listed, to resume.
	*f.now = at(9, 55)
	b := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	*f.now = at(9, 56)
	if rec := f.do("POST", root+"/"+x.quiz.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	*f.now = at(10, 10)
	if got = myQuizzes(t, f.do("GET", list, "", w.StudentAC)); len(got) != 1 || got[0].AttemptID == nil || *got[0].AttemptID != b.ID || got[0].ExtensionMinutes != 30 {
		t.Fatalf("closed by hand, attempt running: %+v", got)
	}
	// Without the attempt, the extension alone keeps it listed: the student may still start (M3-T06).
	if _, err := f.owner.Exec(context.Background(), `UPDATE attempts SET state = 'submitted', submitted_at = deadline_at WHERE id = $1`, b.ID); err != nil {
		t.Fatal(err)
	}
	if got = myQuizzes(t, f.do("GET", list, "", w.StudentAC)); len(got) != 1 || got[0].AttemptID != nil {
		t.Fatalf("closed by hand, extension running: %+v", got)
	}
	*f.now = at(10, 27)
	if got = myQuizzes(t, f.do("GET", list, "", w.StudentAC)); len(got) != 0 {
		t.Fatalf("closed: %+v", got)
	}
	// A professor is refused; a pending member, or another class, gets nothing.
	if rec := f.do("GET", list, "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor: %d", rec.Code)
	}
	if got = myQuizzes(t, f.do("GET", "/app/me/classes/"+uuid.NewString()+"/quizzes", "", w.StudentAC)); len(got) != 0 {
		t.Errorf("another class: %+v", got)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE class_members SET status = 'pending' WHERE id = $1`, x.member); err != nil {
		t.Fatal(err)
	}
	if got = myQuizzes(t, f.do("GET", list, "", w.StudentAC)); len(got) != 0 {
		t.Errorf("pending: %+v", got)
	}
}
