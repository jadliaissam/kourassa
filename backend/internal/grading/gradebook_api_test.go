package grading_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// The gradebook's route against the database (M3-T13). Grades and overrides
// are inserted through the owner connection: their routes come with M3-T14.

// maxBookQueries is the most statements one read of the gradebook sends on
// its transaction, whatever the class holds: the class, its categories,
// columns, students, attempts, extensions, grades, overrides, the
// assignments' submissions and their extensions (10), plus the
// transaction's own (begin, role and scope, commit).
const maxBookQueries = 13

type bookFixture struct {
	fixture
	queries *testdb.QueryCounter
	svc     *grading.Service
	now     time.Time
	org     uuid.UUID
	class   uuid.UUID
	n       int
}

func newBookFixture(t *testing.T) *bookFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	counted, queries := testdb.Counting(t, api)
	f := &bookFixture{queries: queries, now: time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)}
	f.svc = grading.New(counted).WithClock(func() time.Time { return f.now }).WithBaseURL("https://kourassa.test")
	f.svc.Routes(reg)
	f.fixture = fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner)}
	f.org = f.w.A.Org.ID
	f.class = f.class2(t)
	// The fixture's class lets its students be emailed about grades (off by
	// default, M7-T01d4); TestPublishGradesClassSwitch covers the default.
	f.exec(t, `UPDATE classes SET email_grades = true WHERE id = $1`, f.class)
	return f
}

func (f *bookFixture) class2(t *testing.T) uuid.UUID {
	return f.fixture.class(t, f.w.A.Org.ID, f.w.A.Professor.ID)
}

func (f *bookFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// member adds a student of the org to the class.
func (f *bookFixture) member(t *testing.T, name, status string) uuid.UUID {
	t.Helper()
	f.n++
	acc, m := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`, acc, f.org, uuid.NewString()+"@a.test", name)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, m, f.org, f.class, acc, status)
	// The fixture's students turned the grades email on (off by default,
	// M7-T01d3); TestPublishGradesEmailPref covers the default.
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'grades', true)`, acc)
	return m
}

func (f *bookFixture) category(t *testing.T, name string, weight float64, position int) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES ($1, $2, $3, $4, $5, $6)`, id, f.org, f.class, name, weight, position)
	return id
}

// quiz adds a quiz; state is the stored one. Columns are created a minute
// apart, in the order they are added.
func (f *bookFixture) quiz(t *testing.T, cat *uuid.UUID, state, policy string, rounding float64, closes time.Time) uuid.UUID {
	t.Helper()
	f.n++
	id := db.NewID()
	var opens, closesAt, published *time.Time
	if state != "draft" {
		o := f.now.Add(-48 * time.Hour)
		opens, closesAt, published = &o, &closes, &o
	}
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, opens_at, closes_at, scoring_policy, score_rounding, state, published_at, created_at, grades_final_at)
		VALUES ($1, $2, $3, $4, 'quiz', $5, 10, $6, $7, $8, $9, $10, $11, $12, $12)`,
		id, f.org, f.class, cat, "Quiz "+state, opens, closesAt, policy, rounding, state, published, f.now.Add(-100*time.Hour).Add(time.Duration(f.n)*time.Minute))
	return id
}

func (f *bookFixture) manual(t *testing.T, cat *uuid.UUID, max float64, closes *time.Time) uuid.UUID {
	t.Helper()
	f.n++
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, closes_at, created_at, grades_final_at) VALUES ($1, $2, $3, $4, 'manual', 'Examen écrit', $5, $6, $7, $7)`,
		id, f.org, f.class, cat, max, closes, f.now.Add(-100*time.Hour).Add(time.Duration(f.n)*time.Minute))
	return id
}

// attempt adds an attempt worth total points (its own copy of one question);
// state scored with score, or in_progress / submitted.
func (f *bookFixture) attempt(t *testing.T, quiz, member uuid.UUID, no int, state string, score, total float64) {
	t.Helper()
	id := db.NewID()
	start := f.now.Add(-30 * time.Hour)
	var submitted *time.Time
	var sc *float64
	if state != "in_progress" {
		s := start.Add(time.Minute)
		submitted = &s
	}
	if state == "scored" {
		sc = &score
	}
	f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, f.org, f.class, quiz, member, no, start, start.Add(time.Hour), state, submitted, sc)
	f.exec(t, `INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot) VALUES ($1, $2, 0, $3, $4, '{"key": "secret-key"}')`, id, f.org, db.NewID(), total)
}

func (f *bookFixture) grade(t *testing.T, col, member uuid.UUID, value float64) {
	t.Helper()
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (assessment_id, member_id) DO UPDATE SET value = EXCLUDED.value`, col, member, f.org, f.class, value, f.w.A.Professor.ID)
}

// override sets a cell's override: a value, or an excusal when value is nil.
func (f *bookFixture) override(t *testing.T, col, member uuid.UUID, value *float64, reason string) {
	t.Helper()
	f.exec(t, `INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, excused, reason, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (assessment_id, member_id) DO UPDATE SET value = EXCLUDED.value, excused = EXCLUDED.excused, reason = EXCLUDED.reason`,
		col, member, f.org, f.class, value, value == nil, reason, f.w.A.Professor.ID)
}

func (f *bookFixture) path() string { return "/app/classes/" + f.class.String() + "/gradebook" }

// read reads the gradebook as the class's owner and tells how many
// statements it took.
func (f *bookFixture) read(t *testing.T) (grading.GradebookView, int64) {
	t.Helper()
	before := f.queries.Count()
	rec := f.do("GET", f.path(), "", f.w.ProfA)
	took := f.queries.Count() - before
	if rec.Code != http.StatusOK {
		t.Fatalf("gradebook: %d %s", rec.Code, rec.Body)
	}
	var v grading.GradebookView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v, took
}

func cellIs(c grading.Cell, status string, value float64) bool {
	return c.Status == status && same(c.Value, value)
}

// TestGradebookRoute: the values against rows written directly, the access
// rules, and the same number of statements whatever the class holds.
func TestGradebookRoute(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	ctx := context.Background()
	f.exec(t, `UPDATE classes SET grading_config = '{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.5}' WHERE id = $1`, f.class)

	// An empty class: empty lists, the rules, the server's time.
	empty, baseline := f.read(t)
	if len(empty.Categories) != 0 || len(empty.Columns) != 0 || len(empty.Students) != 0 || empty.Rules.FinalRounding != 0.5 || !empty.ServerTime.Equal(f.now) {
		t.Fatalf("empty: %+v", empty)
	}
	if baseline > maxBookQueries {
		t.Errorf("an empty gradebook took %d statements, more than %d", baseline, maxBookQueries)
	}

	exam, cc := f.category(t, "Examen", 60, 1), f.category(t, "CC", 40, 0)
	past, future := f.now.Add(-time.Hour), f.now.Add(time.Hour)
	q1 := f.quiz(t, &cc, "scheduled", "best", 0, past)         // over
	q2 := f.quiz(t, &cc, "scheduled", "average", 0.25, future) // open
	m1 := f.manual(t, &exam, 40, &past)                        // past its date
	m2 := f.manual(t, nil, 10, nil)                            // no category, no date
	draft := f.quiz(t, &cc, "draft", "best", 0, past)
	amina, bilal := f.member(t, "amina", "active"), f.member(t, "Bilal", "active")
	removed, pending := f.member(t, "Chadia", "removed"), f.member(t, "Driss", "pending")

	f.attempt(t, q1, amina, 1, "scored", 6, 10)     // 12
	f.attempt(t, q1, amina, 2, "scored", 8, 10)     // 16: the best
	f.attempt(t, q2, amina, 1, "scored", 5, 8)      // 12.5
	f.attempt(t, q2, amina, 2, "scored", 5.5, 8)    // 13.75: the average is 13.125, 13.25 at the quarter
	f.attempt(t, q2, amina, 3, "in_progress", 0, 8) // a later one running changes nothing
	f.grade(t, m1, amina, 30)                       // 15
	f.grade(t, m2, amina, 7)                        // 14, not counted
	f.attempt(t, q2, bilal, 1, "in_progress", 0, 8)
	f.attempt(t, q1, removed, 1, "scored", 10, 10)
	f.grade(t, m1, removed, 40)
	f.grade(t, m1, pending, 40)

	v, took := f.read(t)
	if took != baseline {
		t.Errorf("statements: %d with data, %d empty", took, baseline)
	}
	if len(v.Categories) != 2 || v.Categories[0].ID != cc || v.Categories[1].ID != exam || v.Categories[0].Weight != 40 {
		t.Fatalf("categories: %+v", v.Categories)
	}
	// CC's columns by creation, then Examen's, then the one without a category; the draft is out.
	if len(v.Columns) != 4 || v.Columns[0].ID != q1 || v.Columns[1].ID != q2 || v.Columns[2].ID != m1 || v.Columns[3].ID != m2 {
		t.Fatalf("columns: %+v (draft %s)", v.Columns, draft)
	}
	if c := v.Columns; c[0].State != "closed" || c[1].State != "open" || c[2].State != "closed" || c[3].State != "open" ||
		c[0].Kind != "quiz" || c[2].Kind != "manual" || c[2].MaxPoints != 40 || c[3].CategoryID != nil || c[2].ClosesAt == nil || !c[2].ClosesAt.Equal(past) {
		t.Errorf("columns: %+v", c)
	}
	if len(v.Students) != 2 || v.Students[0].MemberID != amina || v.Students[0].Name != "amina" || v.Students[1].MemberID != bilal {
		t.Fatalf("students: %+v", v.Students)
	}
	a, b := v.Students[0], v.Students[1]
	if !cellIs(a.Cells[0], "graded", 16) || !cellIs(a.Cells[1], "graded", 13.25) || !cellIs(a.Cells[2], "graded", 15) || !cellIs(a.Cells[3], "graded", 14) ||
		!same(a.Cells[2].Points, 30) || a.Cells[0].Points != nil {
		t.Errorf("amina's cells: %s", mustJSON(a.Cells))
	}
	// CC (16 + 13.25) / 2 = 14.625; final 0.4 × 14.625 + 0.6 × 15 = 14.85, 15 at the half.
	if !same(a.Averages[0], 14.625) || !same(a.Averages[1], 15) || !same(a.Final, 14.85) || !same(a.FinalRounded, 15) || a.Passed == nil || !*a.Passed {
		t.Errorf("amina: %s", mustJSON(a))
	}
	// Bilal: the closed quiz missing (0), the open one pending (an attempt running), the exam missing, nothing in the last.
	if !cellIs(b.Cells[0], "missing", 0) || !cellIs(b.Cells[1], "pending", null) || !cellIs(b.Cells[2], "missing", 0) || !cellIs(b.Cells[3], "pending", null) {
		t.Errorf("bilal's cells: %s", mustJSON(b.Cells))
	}
	if !same(b.Averages[0], 0) || !same(b.Averages[1], 0) || !same(b.Final, 0) || !same(b.FinalRounded, 0) || b.Passed == nil || *b.Passed {
		t.Errorf("bilal: %s", mustJSON(b))
	}
	// The columns' numbers: graded cells of the listed students (the removed member's are out).
	for i, want := range []struct {
		graded int
		mean   float64
	}{{1, 16}, {1, 13.25}, {1, 15}, {1, 14}} {
		if c := v.Columns[i]; c.Graded != want.graded || !same(c.Mean, want.mean) {
			t.Errorf("column %d: %d %v", i, c.Graded, deref(c.Mean))
		}
	}

	// Overrides: a value on a quiz (on 20), on a manual column (its points), an excusal; an extension still running.
	eighteen, thirtySix := 18.0, 36.0
	f.override(t, q1, amina, &eighteen, "erreur de barème")
	f.override(t, m1, amina, &thirtySix, "recompté")
	f.override(t, m1, bilal, nil, "certificat médical")
	f.exec(t, `INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 7200, $5)`, q1, f.org, f.class, bilal, w.A.Professor.ID)
	v, took = f.read(t)
	if took != baseline {
		t.Errorf("statements: %d with overrides, %d empty", took, baseline)
	}
	a, b = v.Students[0], v.Students[1]
	if c := a.Cells[0]; !cellIs(c, "graded", 18) || !c.Overridden || !same(c.Raw, 16) || c.Reason != "erreur de barème" {
		t.Errorf("override on a quiz: %s", mustJSON(c))
	}
	if c := a.Cells[2]; !cellIs(c, "graded", 18) || !c.Overridden || !same(c.Raw, 15) || !same(c.Points, 36) {
		t.Errorf("override on a manual column: %s", mustJSON(c))
	}
	// CC (18 + 13.25) / 2 = 15.625; final 0.4 × 15.625 + 0.6 × 18 = 17.05, 17 at the half.
	if !same(a.Final, 17.05) || !same(a.FinalRounded, 17) {
		t.Errorf("amina after overrides: %s", mustJSON(a))
	}
	// Bilal: the closed quiz pending again (his extension runs two hours past the close), the exam excused: nothing counted.
	if !cellIs(b.Cells[0], "pending", null) || !cellIs(b.Cells[2], "excused", null) || b.Cells[2].Reason != "certificat médical" || !same(b.Cells[2].Raw, 0) ||
		b.Averages[0] != nil || b.Final != nil || b.FinalRounded != nil || b.Passed != nil {
		t.Errorf("bilal after overrides: %s", mustJSON(b))
	}
	// The clock: once his extension is over, the quiz is missing; a submitted attempt not scored yet keeps a cell pending.
	f.now = f.now.Add(90 * time.Minute)
	v, _ = f.read(t)
	if b = v.Students[1]; !cellIs(b.Cells[0], "missing", 0) || !cellIs(b.Cells[1], "pending", null) || v.Columns[1].State != "closed" || !same(b.Final, 0) {
		t.Errorf("bilal later: %s", mustJSON(b))
	}
	f.exec(t, `UPDATE attempts SET state = 'submitted', submitted_at = deadline_at WHERE assessment_id = $1 AND member_id = $2`, q2, bilal)
	if v, _ = f.read(t); !cellIs(v.Students[1].Cells[1], "pending", null) {
		t.Errorf("a submitted attempt: %s", mustJSON(v.Students[1].Cells[1]))
	}
	f.exec(t, `UPDATE attempts SET state = 'scored', score = 2 WHERE assessment_id = $1 AND member_id = $2`, q2, bilal)
	if v, _ = f.read(t); !cellIs(v.Students[1].Cells[1], "graded", 5) {
		t.Errorf("once scored: %s", mustJSON(v.Students[1].Cells[1]))
	}

	// The same statements for a larger class: 40 more students, 12 more columns, attempts and grades for all.
	f.exec(t, `WITH s AS (SELECT gen_random_uuid() AS acc, gen_random_uuid() AS mem, g FROM generate_series(1, 40) g),
		a AS (INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT acc, 'student', $1, 'more-' || g || '@a.test', 'Zed ' || g FROM s)
		INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT mem, $1, $2, acc, 'active' FROM s`, f.org, f.class)
	for i := range 6 {
		q := f.quiz(t, &cc, "scheduled", "last", 0, past)
		m := f.manual(t, &exam, 20, nil)
		f.exec(t, `WITH t AS (INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
				SELECT gen_random_uuid(), m.org_id, m.class_id, $1, m.id, n, $3::timestamptz, $3::timestamptz + interval '1 hour', 'scored', $3::timestamptz + interval '1 minute', 5
				FROM class_members m, generate_series(1, 2) n WHERE m.class_id = $2 AND m.status = 'active' RETURNING id, org_id)
			INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot) SELECT id, org_id, 0, gen_random_uuid(), 10, '{}' FROM t`,
			q, f.class, f.now.Add(-30*time.Hour))
		f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) SELECT $1, m.id, m.org_id, m.class_id, $3, $4 FROM class_members m WHERE m.class_id = $2 AND m.status = 'active'`,
			m, f.class, 10+i, w.A.Professor.ID)
	}
	v, took = f.read(t)
	if len(v.Students) != 42 || len(v.Columns) != 16 || len(v.Students[41].Cells) != 16 {
		t.Fatalf("the larger class: %d students, %d columns", len(v.Students), len(v.Columns))
	}
	if took != baseline || took > maxBookQueries {
		t.Errorf("statements: %d for the larger class, %d empty, %d at most", took, baseline, maxBookQueries)
	}
	if c := v.Columns[2]; c.Graded != 42 || !same(c.Mean, 10) { // the first added quiz: 5 / 10 for all
		t.Errorf("an added quiz: %s", mustJSON(c))
	}

	// Nothing of the questions leaves: no key, no snapshot, no per-question detail.
	rec := f.do("GET", f.path(), "", w.ProfA)
	if body := rec.Body.String(); strings.Contains(body, "secret-key") || strings.Contains(body, "snapshot") || strings.Contains(body, "answer") {
		t.Error("the gradebook carries question content")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: %q", got)
	}

	// Access: the class's owner only, in the class's org.
	for name, req := range map[string]struct {
		c    *http.Cookie
		path string
		code int
	}{
		"another professor": {w.ProfB, f.path(), http.StatusNotFound},
		"a student":         {w.StudentAC, f.path(), http.StatusForbidden},
		"the admin":         {w.AdminC, f.path(), http.StatusForbidden},
		"signed out":        {nil, f.path(), http.StatusUnauthorized},
		"an unknown class":  {w.ProfA, "/app/classes/" + uuid.NewString() + "/gradebook", http.StatusNotFound},
		"not an id":         {w.ProfA, "/app/classes/x/gradebook", http.StatusNotFound},
		"an impersonation":  {w.ImpersonatingA, f.path(), http.StatusOK},
	} {
		if rec := f.do("GET", req.path, "", req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another professor of the same org does not read it either (ownership, not only the org).
	var colleague uuid.UUID
	if err := f.owner.QueryRow(ctx, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', 'colleague@a.test', 'Colleague') RETURNING id`, db.NewID()).Scan(&colleague); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.org, colleague)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, sha256('colleague-token'::bytea), now() + interval '1 hour', $3)`, db.NewID(), colleague, f.org)
	if rec := f.do("GET", f.path(), "", &http.Cookie{Name: auth.CookieName, Value: "colleague-token"}); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague of the same org: %d %s", rec.Code, rec.Body)
	}
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

// TestGradeTables: org RLS, the app role's grants and the database's own
// checks on grades and grade_overrides.
func TestGradeTables(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	ctx := context.Background()
	col := f.manual(t, nil, 20, nil)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	ten := 10.0
	f.grade(t, col, amina, 12)
	f.override(t, col, amina, &ten, "r")
	profA := db.Scope{AccountID: w.A.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor}
	profB := db.Scope{AccountID: w.B.Professor.ID, OrgID: w.B.Org.ID, Role: db.RoleProfessor}

	for _, table := range []string{"grades", "grade_overrides"} {
		// Another org's scope, and no scope, see and change nothing.
		for name, scope := range map[string]db.Scope{"org B's professor": profB, "no scope": {}} {
			seen, touched, deleted := -1, int64(-1), int64(-1)
			err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&seen); err != nil {
					return err
				}
				tag, err := tx.Exec(ctx, `UPDATE `+table+` SET updated_at = now()`)
				if err != nil {
					return err
				}
				touched = tag.RowsAffected()
				tag, err = tx.Exec(ctx, `DELETE FROM `+table)
				deleted = tag.RowsAffected()
				return err
			})
			if err != nil || seen != 0 || touched != 0 || deleted != 0 {
				t.Errorf("%s, %s: sees %d, changes %d, deletes %d (%v)", table, name, seen, touched, deleted, err)
			}
		}
		// The class's org sees its row.
		seen := -1
		if err := db.InTx(ctx, f.api, profA, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&seen)
		}); err != nil || seen != 1 {
			t.Errorf("%s, org A: sees %d (%v)", table, seen, err)
		}
		// The app role moves no cell to another column, member, class or org.
		for _, column := range []string{"assessment_id", "member_id", "class_id", "org_id"} {
			err := db.InTx(ctx, f.api, profA, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `UPDATE `+table+` SET `+column+` = `+column)
				return err
			})
			if !testdb.IsPermissionDenied(err) {
				t.Errorf("%s: the app role updated %s (%v)", table, column, err)
			}
		}
	}
	// Org B writes no cell into org A's class, under either org id.
	for _, org := range []uuid.UUID{w.A.Org.ID, w.B.Org.ID} {
		for name, sql := range map[string]string{
			"grades":          `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 5, $5)`,
			"grade_overrides": `INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, reason, updated_by) VALUES ($1, $2, $3, $4, 5, 'r', $5)`,
		} {
			err := db.InTx(ctx, f.api, profB, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql, col, bilal, org, f.class, w.B.Professor.ID)
				return err
			})
			if err == nil {
				t.Errorf("org B wrote into org A's %s (org %s)", name, org)
			}
		}
	}
	// The app role, in the class's org, writes a cell and changes its value (what M3-T14's routes will do).
	if err := db.InTx(ctx, f.api, profA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 5, $5)`, col, bilal, f.org, f.class, w.A.Professor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE grades SET value = 6.125, updated_at = now() WHERE assessment_id = $1 AND member_id = $2 AND org_id = $3`, col, bilal, f.org); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, excused, reason, updated_by) VALUES ($1, $2, $3, $4, true, 'r', $5)`, col, bilal, f.org, f.class, w.A.Professor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE grade_overrides SET value = 7, excused = false, reason = 'autre' WHERE assessment_id = $1 AND member_id = $2 AND org_id = $3`, col, bilal, f.org); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM grade_overrides WHERE assessment_id = $1 AND member_id = $2 AND org_id = $3`, col, bilal, f.org)
		return err
	}); err != nil {
		t.Errorf("the app role's own writes: %v", err)
	}
	var kept float64
	if err := f.owner.QueryRow(ctx, `SELECT value::float8 FROM grades WHERE assessment_id = $1 AND member_id = $2`, col, bilal).Scan(&kept); err != nil || kept != 6.125 {
		t.Errorf("a grade keeps three decimals: %v (%v)", kept, err)
	}

	// The database's own checks.
	// A second class of the same org (same course and semester).
	otherClass := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		SELECT $1, org_id, course_id, semester_id, owner_id, 'Autre', 'BCDFGHJK', default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release FROM classes WHERE id = $2`, otherClass, f.class)
	otherCol, charlie := db.NewID(), f.member(t, "Charlie", "active")
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) VALUES ($1, $2, $3, 'manual', 'Autre', 20)`, otherCol, f.org, otherClass)
	long := strings.Repeat("x", 501)
	for name, c := range map[string]struct {
		sql  string
		args []any
	}{
		"a negative grade":                        {`UPDATE grades SET value = -1 WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina}},
		"a grade without a value":                 {`UPDATE grades SET value = NULL WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina}},
		"a second grade in a cell":                {`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 5, $5)`, []any{col, amina, f.org, f.class, w.A.Professor.ID}},
		"a grade in another class's column":       {`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 5, $5)`, []any{otherCol, charlie, f.org, f.class, w.A.Professor.ID}},
		"a grade for another class's member":      {`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 5, $5)`, []any{otherCol, charlie, f.org, otherClass, w.A.Professor.ID}},
		"an override with a value and an excusal": {`UPDATE grade_overrides SET excused = true WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina}},
		"an override with neither":                {`UPDATE grade_overrides SET value = NULL WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina}},
		"a negative override":                     {`UPDATE grade_overrides SET value = -0.5 WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina}},
		"an override without a reason":            {`UPDATE grade_overrides SET reason = '' WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina}},
		"an override with a long reason":          {`UPDATE grade_overrides SET reason = $3 WHERE assessment_id = $1 AND member_id = $2`, []any{col, amina, long}},
		"an override for another class's member":  {`INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, reason, updated_by) VALUES ($1, $2, $3, $4, 5, 'r', $5)`, []any{otherCol, charlie, f.org, otherClass, w.A.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, c.sql, c.args...); err == nil {
			t.Errorf("the database took %s", name)
		}
	}
	// A column's cells go with it; a member's are a record.
	if _, err := f.owner.Exec(ctx, `DELETE FROM class_members WHERE id = $1`, amina); err == nil {
		t.Error("a member with grades was deleted")
	}
	f.exec(t, `DELETE FROM assessments WHERE id = $1`, col)
	var left int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM grades) + (SELECT count(*) FROM grade_overrides)`).Scan(&left); err != nil || left != 0 {
		t.Errorf("cells left after their column: %d (%v)", left, err)
	}
}

// TestGradebookLargeClass: 500 students × 60 columns (40 quizzes with two
// scored attempts each, 20 manual columns) are read in the same statements,
// well within a few seconds (loose: the race detector and a busy machine).
func TestGradebookLargeClass(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 40,000 attempts")
	}
	f := newBookFixture(t)
	_, baseline := f.read(t)
	cc, exam := f.category(t, "CC", 40, 0), f.category(t, "Examen", 60, 1)
	f.exec(t, `WITH s AS (SELECT gen_random_uuid() AS acc, gen_random_uuid() AS mem, g FROM generate_series(1, 500) g),
		a AS (INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT acc, 'student', $1, 'big-' || g || '@a.test', 'Étudiant ' || g FROM s)
		INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT mem, $1, $2, acc, 'active' FROM s`, f.org, f.class)
	at := f.now.Add(-200 * time.Hour)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, opens_at, closes_at, scoring_policy, state, published_at, created_at, grades_final_at)
		SELECT gen_random_uuid(), $1, $2, $3, 'quiz', 'Quiz ' || g, 10, $4::timestamptz, $4::timestamptz + interval '1 hour', 'average', 'scheduled', $4::timestamptz, $4::timestamptz + g * interval '1 minute', $4::timestamptz
		FROM generate_series(1, 40) g`, f.org, f.class, cc, at)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, category_id, kind, title, max_points, created_at, grades_final_at)
		SELECT gen_random_uuid(), $1, $2, $3, 'manual', 'Examen ' || g, 40, $4::timestamptz + g * interval '1 minute', $4::timestamptz FROM generate_series(41, 60) g`, f.org, f.class, exam, at)
	f.exec(t, `WITH t AS (INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
			SELECT gen_random_uuid(), m.org_id, m.class_id, a.id, m.id, n, $2::timestamptz, $2::timestamptz + interval '1 hour', 'scored', $2::timestamptz + interval '1 minute', 4 + n
			FROM class_members m JOIN assessments a ON a.class_id = m.class_id AND a.kind = 'quiz', generate_series(1, 2) n
			WHERE m.class_id = $1 AND m.status = 'active' RETURNING id, org_id)
		INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
		SELECT t.id, t.org_id, p, gen_random_uuid(), 5, '{}' FROM t, generate_series(0, 1) p`, f.class, at)
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by)
		SELECT a.id, m.id, m.org_id, m.class_id, 30, $2 FROM class_members m JOIN assessments a ON a.class_id = m.class_id AND a.kind = 'manual'
		WHERE m.class_id = $1 AND m.status = 'active'`, f.class, f.w.A.Professor.ID)
	f.exec(t, `ANALYZE`)

	start := time.Now()
	v, took := f.read(t)
	elapsed := time.Since(start)
	if len(v.Students) != 500 || len(v.Columns) != 60 {
		t.Fatalf("%d students, %d columns", len(v.Students), len(v.Columns))
	}
	// Each quiz (5 + 6) / 2 over 10: 11; each exam 30 / 40: 15; final 0.4 × 11 + 0.6 × 15 = 13.4.
	for _, s := range []grading.BookRow{v.Students[0], v.Students[499]} {
		if !cellIs(s.Cells[0], "graded", 11) || !cellIs(s.Cells[59], "graded", 15) || !same(s.Final, 13.4) {
			t.Fatalf("a line of the large class: %s", mustJSON(s)[:300])
		}
	}
	if took != baseline || took > maxBookQueries {
		t.Errorf("statements: %d for 500 × 60, %d empty, %d at most", took, baseline, maxBookQueries)
	}
	if elapsed > 10*time.Second {
		t.Errorf("500 × 60 took %v", elapsed)
	}
	t.Logf("500 × 60: %d statements, %v", took, elapsed)
}
