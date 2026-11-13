package quizzes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	w     *authztest.World
	now   *time.Time
	svc   *quizzes.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	// 2026-04-06 09:00 in Casablanca (UTC+1 then).
	now := time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), now: &now}
	f.svc = quizzes.New(api).WithClock(func() time.Time { return *f.now })
	f.svc.Routes(reg)
	classes.New(api).Routes(reg)
	courses.New(api).Routes(reg)
	grading.New(api).Routes(reg)
	if _, err := owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Africa/Casablanca'`); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

type quizResp struct {
	Quiz quizzes.Quiz `json:"quiz"`
}

func quiz(t *testing.T, rec *httptest.ResponseRecorder) quizzes.Quiz {
	t.Helper()
	var v quizResp
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v.Quiz
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// setup makes, for professor A in org A: a course with three questions, a
// second course with one, a class of the first course with an active
// student. It returns the class and the questions (the last one of the other
// course).
func (f fixture) setup(t *testing.T) (class uuid.UUID, member uuid.UUID, qs []uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	prof, org := f.w.A.Professor.ID, f.w.A.Org.ID
	course := func() uuid.UUID {
		c, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "Algo", Language: "fr"})
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	c1, c2 := course(), course()
	question := func(c uuid.UUID, prompt string) uuid.UUID {
		id := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key) VALUES ($1, $2, $3, 'true_false', $4, '{"value":true}')`, id, c, prof, prompt); err != nil {
			t.Fatal(err)
		}
		return id
	}
	qs = []uuid.UUID{question(c1, "Q1"), question(c1, "Q2"), question(c1, "Q3"), question(c2, "Autre cours")}
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: c1, SemesterID: sem.ID, OwnerID: prof,
		Title: "L3", JoinCode: "QZABCDEF", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member = db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, cl.ID, f.w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	return cl.ID, member, qs
}

const settings = `{"title":%q,"category_id":%s,"opens_at":%q,"closes_at":%q,"time_limit_minutes":%s,"max_attempts":%d,"scoring_policy":"best","navigation":"sequential","shuffle_questions":true,"shuffle_choices":true}`

func body(title, category, opens, closes, limit string, attempts int) string {
	return fmt.Sprintf(settings, title, category, opens, closes, limit, attempts)
}

// TestQuizBuilder: a quiz is created as a draft, takes questions of the
// class's course only, its settings, and cannot be published without
// questions; its states follow the window.
func TestQuizBuilder(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	root := "/app/classes/" + class.String() + "/quizzes"
	rec := f.do("POST", root, `{"title":" Quiz 1 : tris "}`, w.ProfA)
	z := quiz(t, rec)
	if rec.Code != http.StatusCreated || z.ScoreRounding != 0 || z.Title != "Quiz 1 : tris" || z.State != quizzes.Draft || z.MaxAttempts != 1 || !z.ShuffleQuestions || !z.ShuffleChoices ||
		z.ScoringPolicy != "best" || z.Navigation != "free" || len(z.Items) != 0 || z.OpensAt != nil {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	one := root + "/" + z.ID.String()

	// The acceptance check: no publishing without questions.
	if rec := f.do("PUT", one, body("Quiz 1", "null", "2026-04-06T10:00", "2026-04-06T12:00", "20", 2), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "no_questions" {
		t.Errorf("publish without questions: %d %s", rec.Code, rec.Body)
	}

	// Questions: of the class's course only, each once, with their points.
	items := func(entries ...string) *httptest.ResponseRecorder {
		return f.do("PUT", one+"/items", `{"items":[`+strings.Join(entries, ",")+`]}`, w.ProfA)
	}
	item := func(q uuid.UUID, points float64) string {
		return fmt.Sprintf(`{"question_id":%q,"points":%v}`, q, points)
	}
	for name, tc := range map[string]struct {
		rec  *httptest.ResponseRecorder
		code string
	}{
		"another course's question": {items(item(qs[0], 1), item(qs[3], 1)), "invalid_items"},
		"an unknown question":       {items(item(uuid.New(), 1)), "invalid_items"},
		"a question twice":          {items(item(qs[0], 1), item(qs[0], 2)), "invalid_items"},
		"zero points":               {items(item(qs[0], 0)), "invalid_points"},
		"fine points":               {items(item(qs[0], 0.125)), "invalid_points"},
	} {
		if tc.rec.Code != http.StatusBadRequest || errCode(tc.rec) != tc.code {
			t.Errorf("%s: %d %s", name, tc.rec.Code, tc.rec.Body)
		}
	}
	rec = items(item(qs[2], 2), item(qs[0], 1.5), item(qs[1], 1))
	z = quiz(t, rec)
	if rec.Code != http.StatusOK || len(z.Items) != 3 || z.Items[0].QuestionID != qs[2] || z.Items[1].Points != 1.5 || z.MaxPoints != 4.5 || z.Questions != 3 || z.Items[0].Excerpt != "Q3" {
		t.Fatalf("items: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "value") || strings.Contains(rec.Body.String(), "answer") {
		t.Errorf("the builder shows a key: %s", rec.Body)
	}
	// A question a quiz uses cannot leave the bank.
	course := ""
	_ = f.owner.QueryRow(ctx, `SELECT course_id::text FROM classes WHERE id = $1`, class).Scan(&course)
	if rec := f.do("DELETE", "/app/courses/"+course+"/questions/"+qs[0].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "question_in_use" {
		t.Errorf("deleting a used question: %d %s", rec.Code, rec.Body)
	}

	// Settings checks.
	for name, tc := range map[string]struct{ body, code string }{
		"no title":     {body(" ", "null", "", "", "null", 1), "invalid_title"},
		"attempts 0":   {body("Q", "null", "", "", "null", 0), "invalid_attempts"},
		"attempts 11":  {body("Q", "null", "", "", "null", 11), "invalid_attempts"},
		"limit 0":      {body("Q", "null", "", "", "0", 1), "invalid_time_limit"},
		"limit 481":    {body("Q", "null", "", "", "481", 1), "invalid_time_limit"},
		"a bad date":   {body("Q", "null", "02/03/2026 10:00", "", "null", 1), "invalid_window"},
		"closes first": {body("Q", "null", "2026-04-06T12:00", "2026-04-06T10:00", "null", 1), "invalid_window"},
		"category":     {body("Q", fmt.Sprintf("%q", uuid.New()), "", "", "null", 1), "invalid_category"},
		"policy":       {strings.Replace(body("Q", "null", "", "", "null", 1), `"best"`, `"first"`, 1), "invalid_scoring_policy"},
		"navigation":   {strings.Replace(body("Q", "null", "", "", "null", 1), `"sequential"`, `"random"`, 1), "invalid_navigation"},
		"rounding":     {strings.Replace(body("Q", "null", "", "", "null", 1), `"shuffle_choices":true`, `"shuffle_choices":true,"score_rounding":0.1`, 1), "invalid_rounding"},
	} {
		if rec := f.do("PUT", one, tc.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A category of the class.
	g := f.do("POST", "/app/classes/"+class.String()+"/grade-categories", `{"name":"Quiz","weight":30}`, w.ProfA)
	var gv grading.View
	_ = json.Unmarshal(g.Body.Bytes(), &gv)
	cat := gv.Categories[0].ID
	rec = f.do("PUT", one, body("Quiz 1", fmt.Sprintf("%q", cat), "2026-04-06T10:00", "2026-04-06T12:00", "20", 2), w.ProfA)
	z = quiz(t, rec)
	// The window is the org's wall clock: 10:00 in Casablanca is 09:00 UTC.
	if rec.Code != http.StatusOK || z.CategoryID == nil || *z.CategoryID != cat || z.OpensAt == nil || !z.OpensAt.Equal(time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC)) ||
		*z.TimeLimit != 20 || z.MaxAttempts != 2 || z.Navigation != "sequential" {
		t.Fatalf("settings: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", "/app/classes/"+class.String()+"/grade-categories/"+cat.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "category_in_use" {
		t.Errorf("deleting a used category: %d %s", rec.Code, rec.Body)
	}

	// Publish: scheduled before the window; unpublish back to draft.
	rec = f.do("POST", one+"/publish", "", w.ProfA)
	if z = quiz(t, rec); rec.Code != http.StatusOK || z.State != quizzes.Scheduled || z.PublishedAt == nil {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("publish twice: %d", rec.Code)
	}
	// A scheduled quiz keeps a question and a future window.
	if rec := items(); rec.Code != http.StatusConflict || errCode(rec) != "no_questions" {
		t.Errorf("emptying a scheduled quiz: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one, body("Quiz 1", "null", "", "", "20", 2), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_window" {
		t.Errorf("a scheduled quiz without a window: %d %s", rec.Code, rec.Body)
	}
	if z = quiz(t, f.do("POST", one+"/unpublish", "", w.ProfA)); z.State != quizzes.Draft || z.PublishedAt != nil {
		t.Errorf("unpublish: %+v", z)
	}
	f.do("POST", one+"/publish", "", w.ProfA)

	// Inside the window: open. What attempts rest on is locked; the title,
	// the category and a later close may still change.
	*f.now = time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC)
	if z = quiz(t, f.do("GET", one, "", w.ProfA)); z.State != quizzes.Open {
		t.Fatalf("open: %+v", z)
	}
	if rec := items(item(qs[0], 1)); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("questions of an open quiz: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one, body("Quiz 1", "null", "2026-04-06T10:00", "2026-04-06T12:00", "30", 2), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("a new time limit while open: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", one, body("Quiz 1 (rattrapage)", "null", "2026-04-06T10:00", "2026-04-06T13:00", "20", 2), w.ProfA)
	if z = quiz(t, rec); rec.Code != http.StatusOK || z.Title != "Quiz 1 (rattrapage)" || !z.ClosesAt.Equal(time.Date(2026, 4, 6, 12, 0, 0, 0, time.UTC)) {
		t.Errorf("title and close while open: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("deleting an open quiz: %d", rec.Code)
	}
	// Closed by hand (at a time with seconds): its close is now.
	*f.now = time.Date(2026, 4, 6, 9, 30, 17, 400_000_000, time.UTC)
	rec = f.do("POST", one+"/close", "", w.ProfA)
	if z = quiz(t, rec); rec.Code != http.StatusOK || z.State != quizzes.Closed || !z.ClosesAt.Equal(*f.now) {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_open" {
		t.Errorf("close twice: %d", rec.Code)
	}
	// A closed quiz is renamed with the window the form gives back (to the minute: 10:30 local).
	rec = f.do("PUT", one, body("Quiz 1 (corrigé)", "null", "2026-04-06T10:00", "2026-04-06T10:30", "20", 2), w.ProfA)
	if z = quiz(t, rec); rec.Code != http.StatusOK || z.Title != "Quiz 1 (corrigé)" || !z.ClosesAt.Equal(*f.now) {
		t.Errorf("rename a closed quiz: %d %s", rec.Code, rec.Body)
	}
	// Its window does not move.
	if rec := f.do("PUT", one, body("Quiz 1", "null", "2026-04-06T10:00", "2026-04-06T10:45", "20", 2), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("move a closed quiz's close: %d %s", rec.Code, rec.Body)
	}
	// The class's course no longer changes (issue 18): its quizzes come from its bank.
	var cls struct {
		Class map[string]any `json:"class"`
	}
	_ = json.Unmarshal(f.do("GET", "/app/classes/"+class.String(), "", w.ProfA).Body.Bytes(), &cls)
	var other string
	_ = f.owner.QueryRow(ctx, `SELECT id::text FROM courses WHERE owner_id = $1 AND id <> $2 LIMIT 1`, w.A.Professor.ID, cls.Class["course_id"]).Scan(&other)
	settings := map[string]any{}
	for _, k := range []string{"title", "semester_id", "join_enabled", "join_auto_approve", "projector_show_names", "default_session_minutes", "default_late_after_minutes", "qr_step_seconds", "grade_release"} {
		settings[k] = cls.Class[k]
	}
	settings["course_id"] = other
	moved, _ := json.Marshal(settings)
	if rec := f.do("PUT", "/app/classes/"+class.String(), string(moved), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "course_locked" {
		t.Errorf("course change with quizzes: %d %s", rec.Code, rec.Body)
	}
	// The list shows the state that counts.
	var list struct{ Quizzes []quizzes.Summary }
	_ = json.Unmarshal(f.do("GET", root, "", w.ProfA).Body.Bytes(), &list)
	if len(list.Quizzes) != 1 || list.Quizzes[0].State != quizzes.Closed || list.Quizzes[0].Questions != 3 || list.Quizzes[0].MaxPoints != 4.5 {
		t.Errorf("list: %+v", list)
	}

	// A draft goes; its items with it.
	d := quiz(t, f.do("POST", root, `{"title":"Brouillon"}`, w.ProfA))
	f.do("PUT", root+"/"+d.ID.String()+"/items", `{"items":[`+item(qs[1], 1)+`]}`, w.ProfA)
	if rec := f.do("DELETE", root+"/"+d.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete a draft: %d", rec.Code)
	}
	var left int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM assessment_items WHERE assessment_id = $1`, d.ID).Scan(&left)
	if left != 0 {
		t.Errorf("%d items left after the delete", left)
	}
	for _, action := range []string{"quiz.created", "quiz.updated", "quiz.items_set", "quiz.publish", "quiz.unpublish", "quiz.close", "quiz.deleted"} {
		var n int
		_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n)
		if n == 0 {
			t.Errorf("no %s audit", action)
		}
	}
}

// TestPublishWindow: a window in the past cannot be published; one already
// begun publishes as open.
func TestPublishWindow(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, qs := f.setup(t)
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Q"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
	f.do("PUT", one, body("Q", "null", "", "", "null", 1), w.ProfA)
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_window" {
		t.Errorf("publish without a window: %d %s", rec.Code, rec.Body)
	}
	f.do("PUT", one, body("Q", "null", "2026-04-05T10:00", "2026-04-05T11:00", "null", 1), w.ProfA)
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_window" {
		t.Errorf("publish a past window: %d %s", rec.Code, rec.Body)
	}
	f.do("PUT", one, body("Q", "null", "2026-04-06T08:00", "2026-04-06T18:00", "null", 1), w.ProfA)
	if z := quiz(t, f.do("POST", one+"/publish", "", w.ProfA)); z.State != quizzes.Open {
		t.Errorf("publish a begun window: %+v", z)
	}
}

// TestExtensions: one active student of the class, before or during the
// quiz; 0 takes it away; not on a closed quiz.
func TestExtensions(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member, _ := f.setup(t)
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Q"}`, w.ProfA))
	ext := root + "/" + z.ID.String() + "/extensions/"
	rec := f.do("PUT", ext+member.String(), `{"minutes":15}`, w.ProfA)
	if z = quiz(t, rec); rec.Code != http.StatusOK || len(z.Extensions) != 1 || z.Extensions[0].Minutes != 15 || z.Extensions[0].MemberID != member || z.Extensions[0].Name == "" {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	if z = quiz(t, f.do("PUT", ext+member.String(), `{"minutes":30}`, w.ProfA)); z.Extensions[0].Minutes != 30 {
		t.Errorf("changed: %+v", z.Extensions)
	}
	for name, tc := range map[string]struct {
		path, body string
		code       int
	}{
		"negative":        {ext + member.String(), `{"minutes":-5}`, http.StatusBadRequest},
		"too long":        {ext + member.String(), `{"minutes":481}`, http.StatusBadRequest},
		"not a member":    {ext + uuid.NewString(), `{"minutes":5}`, http.StatusNotFound},
		"not a member id": {ext + "x", `{"minutes":5}`, http.StatusNotFound},
	} {
		if rec := f.do("PUT", tc.path, tc.body, w.ProfA); rec.Code != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A removed member gets none.
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'removed' WHERE id = $1`, member); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("PUT", ext+member.String(), `{"minutes":10}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("a removed member: %d", rec.Code)
	}
	if z = quiz(t, f.do("PUT", ext+member.String(), `{"minutes":0}`, w.ProfA)); len(z.Extensions) != 0 {
		t.Errorf("removed: %+v", z.Extensions)
	}
	var n int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'quiz.extension_set'`).Scan(&n)
	if n != 3 {
		t.Errorf("%d extension audits, want 3", n)
	}
}

// TestQuizAccess: the class's owner only; org RLS on the three tables.
func TestQuizAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member, qs := f.setup(t)
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Q"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
	f.do("PUT", one+"/extensions/"+member.String(), `{"minutes":5}`, w.ProfA)
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor lists":    {w.ProfB, "GET", root, http.StatusNotFound},
		"another professor reads":    {w.ProfB, "GET", one, http.StatusNotFound},
		"another professor creates":  {w.ProfB, "POST", root, http.StatusNotFound},
		"another professor deletes":  {w.ProfB, "DELETE", one, http.StatusNotFound},
		"a student":                  {w.StudentAC, "GET", one, http.StatusForbidden},
		"the admin":                  {w.AdminC, "GET", root, http.StatusForbidden},
		"an impersonation writes":    {w.ImpersonatingA, "POST", root, http.StatusForbidden},
		"an impersonation publishes": {w.ImpersonatingA, "POST", one + "/publish", http.StatusForbidden},
		"signed out":                 {nil, "GET", root, http.StatusUnauthorized},
	} {
		if rec := f.do(req.method, req.path, `{"title":"x"}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do("GET", one, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("an impersonation reads: %d", rec.Code)
	}
	for _, table := range []string{"assessments", "assessment_items", "assessment_extensions"} {
		seen := -1
		if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, OrgID: w.B.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&seen)
		}); err != nil || seen != 0 {
			t.Errorf("org B sees %d rows of %s (%v)", seen, table, err)
		}
	}
	// The database keeps a published quiz's window and the app role off the class link.
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET state = 'scheduled' WHERE id = $1`, z.ID); err == nil {
		t.Error("the database took a scheduled quiz without a window")
	}
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.A.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE assessments SET class_id = $1 WHERE id = $2`, uuid.New(), z.ID)
		return err
	}); err == nil {
		t.Error("the app role moved a quiz to another class")
	}
	// An archived class reads its quizzes and refuses changes.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", one, "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("read an archived class's quiz: %d", rec.Code)
	}
	if rec := f.do("POST", root, `{"title":"x"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("create in an archived class: %d %s", rec.Code, rec.Body)
	}
}

func TestEffective(t *testing.T) {
	at := func(h int) *time.Time { v := time.Date(2026, 4, 6, h, 0, 0, 0, time.UTC); return &v }
	now := *at(10)
	for _, tc := range []struct {
		state         string
		opens, closes *time.Time
		want          string
	}{
		{quizzes.Draft, nil, nil, quizzes.Draft},
		{quizzes.Draft, at(9), at(11), quizzes.Draft},
		{quizzes.Scheduled, at(11), at(12), quizzes.Scheduled},
		{quizzes.Scheduled, at(10), at(12), quizzes.Open},
		{quizzes.Scheduled, at(8), at(10), quizzes.Closed},
		{quizzes.Open, at(8), at(11), quizzes.Open},
		{quizzes.Open, at(8), at(9), quizzes.Closed},
		{quizzes.Closed, at(8), at(12), quizzes.Closed},
	} {
		if got := quizzes.Effective(tc.state, tc.opens, tc.closes, now); got != tc.want {
			t.Errorf("Effective(%s, %v, %v) = %s, want %s", tc.state, tc.opens, tc.closes, got, tc.want)
		}
	}
}

// TestRetiredQuestions (M3-T05a): a question an opened quiz used can be
// retired and restored, never deleted; a retired one leaves the bank's list,
// joins no quiz, and stays in a quiz that has it; the uses say which quizzes
// hold it; a quiz not yet open gives it back.
func TestRetiredQuestions(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	var course string
	_ = f.owner.QueryRow(ctx, `SELECT course_id::text FROM classes WHERE id = $1`, class).Scan(&course)
	bank := "/app/courses/" + course + "/questions"
	root := "/app/classes/" + class.String() + "/quizzes"
	q0, q2 := bank+"/"+qs[0].String(), bank+"/"+qs[2].String()
	ids := func(path string) []uuid.UUID {
		var v struct {
			Questions []struct{ ID uuid.UUID }
		}
		_ = json.Unmarshal(f.do("GET", path, "", w.ProfA).Body.Bytes(), &v)
		out := []uuid.UUID{}
		for _, x := range v.Questions {
			out = append(out, x.ID)
		}
		return out
	}
	uses := func(path string) []courses.QuestionUse {
		var v struct{ Uses []courses.QuestionUse }
		rec := f.do("GET", path+"/uses", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("uses: %d %s", rec.Code, rec.Body)
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return v.Uses
	}
	items := func(one string, list ...uuid.UUID) *httptest.ResponseRecorder {
		parts := []string{}
		for _, q := range list {
			parts = append(parts, fmt.Sprintf(`{"question_id":%q,"points":1}`, q))
		}
		return f.do("PUT", one+"/items", `{"items":[`+strings.Join(parts, ",")+`]}`, w.ProfA)
	}
	z := quiz(t, f.do("POST", root, `{"title":"Examen"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	if rec := items(one, qs[0], qs[1]); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Which quizzes use it, and they have not opened.
	if u := uses(q0); len(u) != 1 || u[0].QuizID != z.ID || u[0].Title != "Examen" || u[0].ClassTitle != "L3" || u[0].ClassID != class || u[0].OrgID != w.A.Org.ID || u[0].Opened {
		t.Fatalf("uses: %+v", u)
	}
	if u := uses(q2); len(u) != 0 {
		t.Errorf("an unused question: %+v", u)
	}

	// Retired: out of the bank, into the retired list; twice is once.
	rec := f.do("POST", q0+"/retire", "", w.ProfA)
	var got struct {
		Question courses.Question `json:"question"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.Question.RetiredAt == nil {
		t.Fatalf("retire: %d %s", rec.Code, rec.Body)
	}
	f.do("POST", q0+"/retire", "", w.ProfA)
	var audits int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'course.question_retired'`).Scan(&audits)
	if audits != 1 {
		t.Errorf("%d retire audits, want 1", audits)
	}
	if got := ids(bank); len(got) != 2 || got[0] == qs[0] || got[1] == qs[0] {
		t.Errorf("active list: %v", got)
	}
	if got := ids(bank + "?retired=1"); len(got) != 1 || got[0] != qs[0] {
		t.Errorf("retired list: %v", got)
	}
	// It stays in the quiz that has it (a reorder keeps it) and joins no other.
	if rec := items(one, qs[1], qs[0]); rec.Code != http.StatusOK {
		t.Errorf("reorder a quiz holding a retired question: %d %s", rec.Code, rec.Body)
	}
	other := quiz(t, f.do("POST", root, `{"title":"Autre"}`, w.ProfA))
	if rec := items(root+"/"+other.ID.String(), qs[0]); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_items" {
		t.Errorf("a retired question into another quiz: %d %s", rec.Code, rec.Body)
	}

	// Once the quiz has opened it keeps the question: no delete, no taking
	// out; retire and restore still work.
	f.do("PUT", one, body("Examen", "null", "2026-04-06T10:00", "2026-04-06T12:00", "null", 1), w.ProfA)
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET opens_at = now() - interval '1 hour', closes_at = now() + interval '1 hour' WHERE id = $1`, z.ID); err != nil {
		t.Fatal(err)
	}
	*f.now = time.Now()
	if u := uses(q0); len(u) != 1 || !u[0].Opened {
		t.Errorf("uses of an opened quiz: %+v", u)
	}
	if rec := f.do("DELETE", q0, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "question_in_use" {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/items/"+qs[0].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("take out of an opened quiz: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", q0+"/restore", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("restore: %d %s", rec.Code, rec.Body)
	}
	if got := ids(bank); len(got) != 3 {
		t.Errorf("after restore: %v", got)
	}

	// A quiz not yet open gives a question back, then the delete goes through.
	d := quiz(t, f.do("POST", root, `{"title":"Brouillon"}`, w.ProfA))
	draft := root + "/" + d.ID.String()
	items(draft, qs[2], qs[1])
	rec = f.do("DELETE", draft+"/items/"+qs[2].String(), "", w.ProfA)
	if d = quiz(t, rec); rec.Code != http.StatusOK || len(d.Items) != 1 || d.Items[0].QuestionID != qs[1] || d.MaxPoints != 1 {
		t.Fatalf("take out: %d %s", rec.Code, rec.Body)
	}
	var removed int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'quiz.item_removed' AND target_id = $1 AND org_id IS NOT NULL`, d.ID).Scan(&removed); err != nil || removed != 1 {
		t.Errorf("item_removed audits: %d %v", removed, err)
	}
	var pos int
	_ = f.owner.QueryRow(ctx, `SELECT position FROM assessment_items WHERE assessment_id = $1`, d.ID).Scan(&pos)
	if pos != 0 {
		t.Errorf("position after the gap closed: %d", pos)
	}
	if rec := f.do("DELETE", draft+"/items/"+qs[2].String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("take out twice: %d", rec.Code)
	}
	if rec := f.do("DELETE", q2, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete once free: %d %s", rec.Code, rec.Body)
	}

	// A scheduled quiz keeps its last question.
	s := quiz(t, f.do("POST", root, `{"title":"Programmé"}`, w.ProfA))
	sched := root + "/" + s.ID.String()
	items(sched, qs[1])
	day := time.Now().Add(48 * time.Hour).Format("2006-01-02")
	f.do("PUT", sched, body("Programmé", "null", day+"T10:00", day+"T12:00", "null", 1), w.ProfA)
	if rec := f.do("POST", sched+"/publish", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", sched+"/items/"+qs[1].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "no_questions" {
		t.Errorf("the last question of a scheduled quiz: %d %s", rec.Code, rec.Body)
	}

	// Access: uses and retire are the owner's; the definer answers only for its own account.
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor's uses":    {w.ProfB, "GET", q0 + "/uses", http.StatusNotFound},
		"another professor retires":   {w.ProfB, "POST", q0 + "/retire", http.StatusNotFound},
		"a student retires":           {w.StudentAC, "POST", q0 + "/retire", http.StatusForbidden},
		"an impersonation retires":    {w.ImpersonatingA, "POST", q0 + "/retire", http.StatusForbidden},
		"another professor takes out": {w.ProfB, "DELETE", one + "/items/" + qs[0].String(), http.StatusNotFound},
	} {
		if rec := f.do(req.method, req.path, "", req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	seen := -1
	if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM app_question_quizzes($1, $2, now())`, qs[0], w.A.Professor.ID).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Errorf("professor B asking as A sees %d quizzes (%v)", seen, err)
	}
}

// TestRetiredCap: retired questions leave the bank's cap; restoring past it
// is refused.
func TestRetiredCap(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	var course string
	_ = f.owner.QueryRow(ctx, `SELECT course_id::text FROM classes WHERE id = $1`, class).Scan(&course)
	bank := "/app/courses/" + course + "/questions"
	if rec := f.do("POST", bank+"/"+qs[0].String()+"/retire", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Two active remain: fill up to the cap.
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key)
		SELECT gen_random_uuid(), $1, $2, 'true_false', 'x', '{"value":true}' FROM generate_series(1, $3::integer)`, course, w.A.Professor.ID, courses.MaxQuestions-2); err != nil {
		t.Fatal(err)
	}
	create := `{"kind":"true_false","prompt_md":"x","value":true}`
	if rec := f.do("POST", bank, create, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("past the cap: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", bank+"/"+qs[0].String()+"/restore", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("restore past the cap: %d %s", rec.Code, rec.Body)
	}
	// Retiring one frees a place.
	if rec := f.do("POST", bank+"/"+qs[1].String()+"/retire", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("POST", bank, create, w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("a freed place: %d %s", rec.Code, rec.Body)
	}
}

// TestScoreRounding: a quiz's score is rounded to two decimals unless its
// professor chooses another rounding (owner, Round 103); locked once open.
func TestScoreRounding(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, qs := f.setup(t)
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Q"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA)
	quarter := strings.Replace(body("Q", "null", "2026-04-06T10:00", "2026-04-06T12:00", "null", 1), `"shuffle_choices":true`, `"shuffle_choices":true,"score_rounding":0.25`, 1)
	if z = quiz(t, f.do("PUT", one, quarter, w.ProfA)); z.ScoreRounding != 0.25 {
		t.Fatalf("a quarter: %+v", z)
	}
	f.do("POST", one+"/publish", "", w.ProfA)
	*f.now = time.Date(2026, 4, 6, 9, 30, 0, 0, time.UTC)
	// Open: the rounding is one of the rules attempts rest on.
	if rec := f.do("PUT", one, body("Q", "null", "2026-04-06T10:00", "2026-04-06T12:00", "null", 1), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("change the rounding of an open quiz: %d %s", rec.Code, rec.Body)
	}
	// Closed: still locked.
	*f.now = time.Date(2026, 4, 6, 13, 0, 0, 0, time.UTC)
	if rec := f.do("PUT", one, body("Q", "null", "2026-04-06T10:00", "2026-04-06T12:00", "null", 1), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("change the rounding of a closed quiz: %d %s", rec.Code, rec.Body)
	}
}

// TestManualQuestionsRefused (M5-T01a): an essay or a code question of the
// bank cannot join a quiz until its grading comes (M5-T01b); the quiz is
// left as it was.
func TestManualQuestionsRefused(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	var course uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT course_id FROM questions WHERE id = $1`, qs[0]).Scan(&course); err != nil {
		t.Fatal(err)
	}
	essay, code := db.NewID(), db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key) VALUES
		($1, $3, $4, 'essay', 'Discutez.', '{"max_words":200}', '{}'), ($2, $3, $4, 'code', 'Écrivez tri().', '{"language":"python"}', '{}')`, essay, code, course, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Q"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	if rec := f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1}]}`, qs[0]), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("a true/false question: %d %s", rec.Code, rec.Body)
	}
	for name, id := range map[string]uuid.UUID{"essay": essay, "code": code} {
		rec := f.do("PUT", one+"/items", fmt.Sprintf(`{"items":[{"question_id":%q,"points":1},{"question_id":%q,"points":2}]}`, qs[0], id), w.ProfA)
		if rec.Code != http.StatusConflict || errCode(rec) != "manual_question" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if got := quiz(t, f.do("GET", one, "", w.ProfA)); len(got.Items) != 1 || got.Items[0].QuestionID != qs[0] {
		t.Errorf("the quiz changed: %+v", got.Items)
	}
}
