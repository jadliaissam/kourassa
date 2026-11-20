package engagement_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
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
	"github.com/jadliaissam/kourassa/backend/internal/engagement"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
	authn *auth.Service
	sem   uuid.UUID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	classes.New(api).Routes(reg)
	courses.New(api).Routes(reg)
	engagement.New(api).Routes(reg)
	w := authztest.NewWorld(t, authn, owner)
	f := fixture{h: mux, owner: owner, api: api, world: w, authn: authn}
	ctx := context.Background()
	q := dbq.New(owner)
	for _, org := range []uuid.UUID{w.A.Org.ID, w.B.Org.ID} {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		if org == w.A.Org.ID {
			f.sem = sem.ID
		}
	}
	return f
}

// newClass creates a class of the professor of c in org A.
func (f fixture) newClass(t *testing.T, c *http.Cookie) uuid.UUID {
	t.Helper()
	course := decode[struct{ Course struct{ ID uuid.UUID } }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, c)).Course.ID
	return decode[struct{ Class struct{ ID uuid.UUID } }](t, f.do("POST", "/app/classes", fmt.Sprintf(`{"title":"L3","course_id":%q,"semester_id":%q}`, course, f.sem), c)).Class.ID
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// student adds a signed-in student of org to the class with status.
func (f fixture) student(t *testing.T, org, class uuid.UUID, status string) (*http.Cookie, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: uuid.NewString() + "@test", DisplayName: "Amina Benali"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class, AccountID: acct.ID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}, m.ID
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seeder writes a class's records as the owner and keeps the same records
// as engagement.Facts, so the SQL can be checked against Count.
type seeder struct {
	f       fixture
	org     uuid.UUID
	class   uuid.UUID
	prof    uuid.UUID
	facts   engagement.Facts
	section uuid.UUID
	pos     int
}

func (f fixture) seeder(org, class, prof uuid.UUID) *seeder {
	return &seeder{f: f, org: org, class: class, prof: prof}
}

func (s *seeder) member(id uuid.UUID, status string) {
	s.facts.Members = append(s.facts.Members, engagement.Member{ID: id, Status: status})
}

var t0 = time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)

func (s *seeder) session(t *testing.T) uuid.UUID {
	t.Helper()
	id := db.NewID()
	s.pos++
	at := t0.Add(time.Duration(s.pos) * 24 * time.Hour)
	s.f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		VALUES ($1, $2, $3, 'closed', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6, $5)`, id, s.org, s.class, at, at.Add(2*time.Hour), s.prof)
	return id
}

func (s *seeder) record(t *testing.T, session, member uuid.UUID, status string) {
	t.Helper()
	s.f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, $5, 'manual')`,
		session, member, s.class, s.org, status)
	s.facts.Attendance = append(s.facts.Attendance, engagement.AttendanceRecord{MemberID: member, Status: status})
}

func (s *seeder) mark(t *testing.T, member uuid.UUID, value int) {
	t.Helper()
	s.f.exec(t, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		db.NewID(), s.org, s.class, member, value, s.prof)
	s.facts.Marks = append(s.facts.Marks, engagement.Mark{MemberID: member, Value: value})
}

func (s *seeder) quiz(t *testing.T, published bool) uuid.UUID {
	t.Helper()
	id := db.NewID()
	var pub *time.Time
	if published {
		pub = &t0
	}
	s.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, grades_published_at)
		VALUES ($1, $2, $3, 'quiz', 'Quiz', 'closed', $4, $5, $6)`, id, s.org, s.class, t0, t0.Add(time.Hour), pub)
	return id
}

// attempt writes an attempt; a scored one has questions worth total and the
// score given.
func (s *seeder) attempt(t *testing.T, quiz, member uuid.UUID, no int, state string, score, total float64, published bool) {
	t.Helper()
	id := db.NewID()
	var submitted *time.Time
	if state != "in_progress" {
		submitted = &t0
	}
	var sc *float64
	if state == "scored" {
		sc = &score
	}
	s.f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, s.org, s.class, quiz, member, no, t0, t0.Add(time.Hour), state, submitted, sc)
	if total > 0 {
		// Two questions sharing the total.
		s.f.exec(t, `INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
			VALUES ($1, $2, 0, gen_random_uuid(), $3, '{}'), ($1, $2, 1, gen_random_uuid(), $3, '{}')`, id, s.org, total/2)
	}
	s.facts.Attempts = append(s.facts.Attempts, engagement.Attempt{MemberID: member, QuizID: quiz, State: state, Score: score, Total: total, Published: published})
}

type labRef struct {
	id, ex1, ex2 uuid.UUID
	due          *time.Time
}

// lab writes a normal lab with two exercises: open with a due date, or
// closed (closed_at) with or without one.
func (s *seeder) lab(t *testing.T, closesAt, closedAt *time.Time) labRef {
	t.Helper()
	l := labRef{id: db.NewID(), ex1: db.NewID(), ex2: db.NewID()}
	state := "open"
	if closedAt != nil {
		state = "closed"
	}
	s.f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, opens_at, closes_at, state, closed_at) VALUES ($1, $2, $3, 'normal', 'TP', $4, $5, $6, $7)`,
		l.id, s.org, s.class, t0.Add(-time.Hour), closesAt, state, closedAt)
	s.f.exec(t, `INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) VALUES ($1, $3, $4, $5, 0, 'Ex 1'), ($2, $3, $4, $5, 1, 'Ex 2')`,
		l.ex1, l.ex2, s.org, s.class, l.id)
	switch {
	case closesAt == nil:
		l.due = closedAt
	case closedAt == nil || closesAt.Before(*closedAt):
		l.due = closesAt
	default:
		l.due = closedAt
	}
	return l
}

func (s *seeder) labSave(t *testing.T, l labRef, ex, member uuid.UUID, at time.Time, until *time.Time) {
	t.Helper()
	s.f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7)`,
		db.NewID(), s.org, s.class, l.id, ex, member, at)
	s.facts.Labs = append(s.facts.Labs, engagement.Submission{MemberID: member, WorkID: l.id, At: at, Due: l.due, Until: until})
}

func (s *seeder) labReopen(t *testing.T, l labRef, member uuid.UUID, until time.Time) {
	t.Helper()
	s.f.exec(t, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		l.id, member, s.org, s.class, until, s.prof)
}

func (s *seeder) assignment(t *testing.T, due time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	s.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', 'Devoir', 20, $4)`, id, s.org, s.class, due)
	s.f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, 'open')`, id, s.org, s.class)
	return id
}

func (s *seeder) assignmentSave(t *testing.T, a uuid.UUID, due time.Time, member uuid.UUID, at time.Time, until *time.Time) {
	t.Helper()
	if until != nil {
		s.f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			a, member, s.org, s.class, *until, s.prof)
	}
	s.f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, 1, $6, $6)`,
		db.NewID(), s.org, s.class, a, member, at)
	s.facts.Assignments = append(s.facts.Assignments, engagement.Submission{MemberID: member, WorkID: a, At: at, Due: &due, Until: until})
}

func (s *seeder) item(t *testing.T) uuid.UUID {
	t.Helper()
	if s.section == uuid.Nil {
		s.section = db.NewID()
		s.f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, title, position) SELECT $1, c.course_id, c.owner_id, 'Chapitre', 0 FROM classes c WHERE c.id = $2`, s.section, s.class)
	}
	id := db.NewID()
	s.pos++
	s.f.exec(t, `INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) SELECT $1, s.course_id, s.owner_id, s.id, 'page', 'Page', $3 FROM course_sections s WHERE s.id = $2`,
		id, s.section, s.pos)
	return id
}

func (s *seeder) done(t *testing.T, member, item uuid.UUID) {
	t.Helper()
	s.f.exec(t, `INSERT INTO item_progress (member_id, item_id, class_id, org_id) VALUES ($1, $2, $3, $4)`, member, item, s.class, s.org)
	s.facts.Materials = append(s.facts.Materials, engagement.Done{MemberID: member, ItemID: item})
}

type pointsBody struct {
	Enabled bool               `json:"enabled"`
	Rules   engagement.Rules   `json:"rules"`
	Members []memberPointsBody `json:"members"`
}

type memberPointsBody struct {
	MemberID  uuid.UUID         `json:"member_id"`
	Total     int               `json:"total"`
	Breakdown []engagement.Line `json:"breakdown"`
}

type mineBody struct {
	Engagement struct {
		Enabled   bool              `json:"enabled"`
		Total     *int              `json:"total"`
		Breakdown []engagement.Line `json:"breakdown"`
	} `json:"engagement"`
}

func put(t *testing.T, f fixture, class uuid.UUID, c *http.Cookie, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do("PUT", "/app/classes/"+class.String()+"/engagement", body, c)
}

func rulesJSON(r engagement.Rules) string {
	b, _ := json.Marshal(r)
	return string(b)
}

// classCounts runs the loader under the professor's scope.
func classCounts(t *testing.T, f fixture, class uuid.UUID) map[uuid.UUID]engagement.Counts {
	t.Helper()
	ctx := context.Background()
	w := f.world
	var out map[uuid.UUID]engagement.Counts
	err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := classes.Owned(ctx, q, auth.Actor{AccountID: w.A.Professor.ID, ActiveOrgID: w.A.Org.ID, Kind: db.RoleProfessor}, class)
		if err != nil {
			return err
		}
		out, err = engagement.LoadCounts(ctx, q, c)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestSQLEqualsCompute (acceptance): on a seeded class with every event and
// its edges, the one statement's counts equal Count over the same records,
// for every member, and the professor's route gives Compute's points.
func TestSQLEqualsCompute(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	// Pass mark 12/20 for this class.
	f.exec(t, `UPDATE classes SET grading_config = grading_config || '{"pass_mark": 12}' WHERE id = $1`, class)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	var ids []uuid.UUID
	var cookies []*http.Cookie
	for _, st := range []string{"active", "active", "active", "removed", "pending"} {
		c, id := f.student(t, w.A.Org.ID, class, st)
		s.member(id, st)
		ids, cookies = append(ids, id), append(cookies, c)
	}
	a, b, c, gone := ids[0], ids[1], ids[2], ids[3]

	// Attendance: a present twice and late once, b absent and excused, the
	// removed member present (counts for nobody).
	s1, s2, s3 := s.session(t), s.session(t), s.session(t)
	s.record(t, s1, a, "present")
	s.record(t, s2, a, "present")
	s.record(t, s3, a, "late")
	s.record(t, s1, b, "absent")
	s.record(t, s2, b, "excused")
	s.record(t, s1, gone, "present")
	s.record(t, s1, c, "late")
	// Quizzes: q1 published, a exactly at 12/20 on her second attempt; b
	// just under; c in progress only. q2 not published: a 20/20 is no pass.
	q1, q2 := s.quiz(t, true), s.quiz(t, false)
	s.attempt(t, q1, a, 1, "scored", 2, 10, true)
	s.attempt(t, q1, a, 2, "scored", 6, 10, true)
	s.attempt(t, q1, b, 1, "scored", 5.99, 10, true)
	s.attempt(t, q1, c, 1, "in_progress", 0, 0, true)
	s.attempt(t, q2, a, 1, "scored", 10, 10, false)
	s.attempt(t, q2, b, 1, "grading", 0, 0, false)
	s.attempt(t, q2, gone, 1, "scored", 10, 10, false)
	// Labs: l1 due, a on time (two exercises: once), b late, c late but
	// reopened; l2 closed without a due date: a after the close (late);
	// l3 open without a due date: on time.
	due := t0.Add(48 * time.Hour)
	closed := due.Add(24 * time.Hour)
	l1 := s.lab(t, &due, nil)
	l2 := s.lab(t, nil, &closed)
	l3 := s.lab(t, nil, nil)
	s.labSave(t, l1, l1.ex1, a, due.Add(-time.Hour), nil)
	s.labSave(t, l1, l1.ex2, a, due.Add(time.Hour), nil)
	s.labSave(t, l1, l1.ex1, b, due.Add(time.Second), nil)
	reopen := due.Add(5 * time.Hour)
	s.labReopen(t, l1, c, reopen)
	s.labSave(t, l1, l1.ex1, c, due.Add(4*time.Hour), &reopen)
	s.labSave(t, l2, l2.ex1, a, closed.Add(time.Minute), nil)
	s.labSave(t, l3, l3.ex1, b, due.Add(1000*time.Hour), nil)
	// Assignments: a at the due date exactly, b late, c late but extended.
	asgDue := t0.Add(72 * time.Hour)
	asg := s.assignment(t, asgDue)
	ext := asgDue.Add(time.Hour)
	s.assignmentSave(t, asg, asgDue, a, asgDue, nil)
	s.assignmentSave(t, asg, asgDue, b, asgDue.Add(time.Minute), nil)
	s.assignmentSave(t, asg, asgDue, c, asgDue.Add(30*time.Minute), &ext)
	// Materials and marks.
	i1, i2 := s.item(t), s.item(t)
	s.done(t, a, i1)
	s.done(t, a, i2)
	s.done(t, b, i1)
	s.mark(t, a, 1)
	s.mark(t, a, 1)
	for range 4 {
		s.mark(t, b, -1)
	}
	s.mark(t, c, 1)
	s.mark(t, gone, 1)

	want := engagement.Count(s.facts, 12)
	got := classCounts(t, f, class)
	if len(got) != 3 || len(want) != 3 {
		t.Fatalf("members: SQL %d, Count %d, want the 3 active ones", len(got), len(want))
	}
	for id, wc := range want {
		for _, k := range engagement.Kinds {
			if got[id][k] != wc[k] {
				t.Errorf("member %s %s: SQL %d, Count %d", id, k, got[id][k], wc[k])
			}
		}
	}
	// The edges, stated (so Count and SQL cannot agree on a wrong answer).
	exp := map[uuid.UUID]engagement.Counts{
		a: {engagement.AttendancePresent: 2, engagement.AttendanceLate: 1, engagement.QuizSubmitted: 2, engagement.QuizPass: 1, engagement.LabOnTime: 1,
			engagement.AssignmentOnTime: 1, engagement.MaterialDone: 2, engagement.ParticipationPlus: 2},
		b: {engagement.QuizSubmitted: 2, engagement.LabOnTime: 1, engagement.MaterialDone: 1, engagement.ParticipationMinus: 4},
		c: {engagement.AttendanceLate: 1, engagement.LabOnTime: 1, engagement.AssignmentOnTime: 1, engagement.ParticipationPlus: 1},
	}
	for id, e := range exp {
		for _, k := range engagement.Kinds {
			if got[id][k] != e[k] {
				t.Errorf("member %s %s: %d, want %d", id, k, got[id][k], e[k])
			}
		}
	}

	// The professor's route: Compute's points under the saved rules (b's
	// −1 marks at 3 each floor her total at 0).
	rules := engagement.Preset()
	rules[engagement.ParticipationMinus] = 3
	if rec := put(t, f, class, w.ProfA, `{"enabled":true,"rules":`+rulesJSON(rules)+`}`); rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	pts := engagement.Compute(rules, 12, s.facts)
	body := decode[pointsBody](t, f.do("GET", "/app/classes/"+class.String()+"/engagement/points", "", w.ProfA))
	if !body.Enabled || len(body.Members) != 3 {
		t.Fatalf("points: %+v", body)
	}
	for _, m := range body.Members {
		if m.Total != pts[m.MemberID].Total || !slices.Equal(m.Breakdown, pts[m.MemberID].Breakdown) {
			t.Errorf("member %s: %d %+v, want %d %+v", m.MemberID, m.Total, m.Breakdown, pts[m.MemberID].Total, pts[m.MemberID].Breakdown)
		}
	}
	if pts[b].Total != 0 {
		t.Errorf("b's total %d, want the floor 0", pts[b].Total)
	}
	if pts[a].Total != 2*2+1+2*3+2+3+3+2+2 {
		t.Errorf("a's total %d", pts[a].Total)
	}
	// Each student reads her own total, equal to the professor's.
	for i, id := range []uuid.UUID{a, b, c} {
		mine := decode[mineBody](t, f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", cookies[i]))
		if !mine.Engagement.Enabled || mine.Engagement.Total == nil || *mine.Engagement.Total != pts[id].Total {
			t.Errorf("student %d reads %+v, want %d", i, mine.Engagement, pts[id].Total)
		}
	}
	// The removed and the pending member read nothing.
	for _, i := range []int{3, 4} {
		if rec := f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", cookies[i]); rec.Code != http.StatusNotFound {
			t.Errorf("member %d (%s): %d %s, want 404", i, s.facts.Members[i].Status, rec.Code, rec.Body)
		}
	}
}

// TestCorrectionChangesTotal (acceptance): points are derived, so a
// corrected attendance record, an excuse, a deleted mark and a rule set to
// 0 change the total at once.
func TestCorrectionChangesTotal(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	cookie, me := f.student(t, w.A.Org.ID, class, "active")
	if rec := put(t, f, class, w.ProfA, `{"enabled":true}`); rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
	total := func() int {
		t.Helper()
		b := decode[mineBody](t, f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", cookie))
		if b.Engagement.Total == nil {
			t.Fatalf("no total: %+v", b)
		}
		return *b.Engagement.Total
	}
	s1, s2 := s.session(t), s.session(t)
	s.record(t, s1, me, "absent")
	s.record(t, s2, me, "present")
	s.mark(t, me, 1)
	if n := total(); n != 2+1 {
		t.Fatalf("total %d, want 3", n)
	}
	// The professor corrects the absence to present (M1-T17's update).
	f.exec(t, `UPDATE attendance_records SET status = 'present', corrected_by = $3, correction_reason = 'erreur', updated_at = now() WHERE session_id = $1 AND member_id = $2`, s1, me, w.A.Professor.ID)
	if n := total(); n != 2+2+1 {
		t.Fatalf("after the correction: %d, want 5", n)
	}
	// An excuse counts nothing.
	f.exec(t, `UPDATE attendance_records SET status = 'excused' WHERE session_id = $1 AND member_id = $2`, s2, me)
	if n := total(); n != 2+1 {
		t.Fatalf("after the excuse: %d, want 3", n)
	}
	// The mark deleted (undo).
	f.exec(t, `DELETE FROM participation_marks WHERE member_id = $1`, me)
	if n := total(); n != 2 {
		t.Fatalf("after the undo: %d, want 2", n)
	}
	// A rule changed to 0 removes its events from the total.
	rules := engagement.Preset()
	rules[engagement.AttendancePresent] = 0
	if rec := put(t, f, class, w.ProfA, `{"rules":`+rulesJSON(rules)+`}`); rec.Code != http.StatusOK {
		t.Fatalf("rules: %d %s", rec.Code, rec.Body)
	}
	if n := total(); n != 0 {
		t.Fatalf("with present at 0: %d, want 0", n)
	}
	// The event worth 0 is left out of the student's lines.
	b := decode[mineBody](t, f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", cookie))
	for _, l := range b.Engagement.Breakdown {
		if l.Each == 0 {
			t.Errorf("a line worth 0 reaches the student: %+v", l)
		}
	}
	// Every rule at 0: points are on, the breakdown is an empty list (never missing).
	zero := engagement.Preset()
	for k := range zero {
		zero[k] = 0
	}
	if rec := put(t, f, class, w.ProfA, `{"rules":`+rulesJSON(zero)+`}`); rec.Code != http.StatusOK {
		t.Fatalf("rules at 0: %d %s", rec.Code, rec.Body)
	}
	if body := f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", cookie).Body.String(); !strings.Contains(body, `"enabled":true`) || !strings.Contains(body, `"breakdown":[]`) {
		t.Errorf("every rule at 0: %s", body)
	}
}

// TestSettings: the defaults, the save, its validation, the audit and the
// event, a save that changes nothing, a read-only class, an impersonation.
func TestSettings(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	path := "/app/classes/" + class.String() + "/engagement"
	type settingsBody struct {
		Engagement engagement.Settings `json:"engagement"`
		Preset     engagement.Rules    `json:"preset"`
		Kinds      []string            `json:"kinds"`
	}
	got := decode[settingsBody](t, f.do("GET", path, "", w.ProfA))
	if got.Engagement.Enabled || got.Engagement.Leaderboard || got.Engagement.UpdatedAt != nil || len(got.Engagement.Rules) != 9 ||
		got.Engagement.Rules[engagement.AttendancePresent] != 2 || len(got.Preset) != 9 || !slices.Equal(got.Kinds, engagement.Kinds) {
		t.Fatalf("defaults: %+v", got)
	}
	audits := func() int {
		return f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'engagement.updated' AND target_id = $1`, class)
	}
	events := func() int {
		return f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, classes.ClassTopic(class), engagement.ChangedEvent)
	}
	preset := rulesJSON(engagement.Preset())
	for _, tc := range []struct{ body, code string }{
		{`{}`, "invalid_settings"},
		{`{"enabled":null}`, "invalid_settings"},
		{`{"enabled":"yes"}`, "invalid_settings"},
		{`{"leaderboard":1}`, "invalid_settings"},
		{`{"rules":{"attendance_present":2}}`, "invalid_rules"},
		{`{"rules":` + strings.Replace(preset, `"material_done":1`, `"material_done":101`, 1) + `}`, "invalid_rules"},
		{`{"rules":` + strings.Replace(preset, `"material_done":1`, `"material_done":1.5`, 1) + `}`, "invalid_rules"},
		{`{"rules":` + strings.Replace(preset, `"material_done":1`, `"material_done":1,"login":1`, 1) + `}`, "invalid_rules"},
		{`{"rules":null}`, "invalid_rules"},
		{`{"enabled":true,"points":3}`, "bad_request"},
	} {
		if rec := put(t, f, class, w.ProfA, tc.body); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s, want 400 %s", tc.body, rec.Code, rec.Body, tc.code)
		}
	}
	if audits() != 0 || f.count(t, `SELECT count(*) FROM class_engagement`) != 0 {
		t.Fatal("a refused save wrote")
	}
	// Nothing changed (off stays off): nothing written.
	if rec := put(t, f, class, w.ProfA, `{"enabled":false,"rules":`+preset+`}`); rec.Code != http.StatusOK || audits() != 0 || events() != 0 ||
		f.count(t, `SELECT count(*) FROM class_engagement`) != 0 {
		t.Fatalf("no-op save: %d %s, %d audits, %d events", rec.Code, rec.Body, audits(), events())
	}
	rules := engagement.Preset()
	rules[engagement.QuizPass] = 5
	rec := put(t, f, class, w.ProfA, `{"enabled":true,"leaderboard":true,"rules":`+rulesJSON(rules)+`}`)
	saved := decode[settingsBody](t, rec)
	if rec.Code != http.StatusOK || !saved.Engagement.Enabled || !saved.Engagement.Leaderboard || saved.Engagement.Rules[engagement.QuizPass] != 5 || saved.Engagement.UpdatedAt == nil {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	if audits() != 1 || events() != 1 {
		t.Fatalf("after a save: %d audits, %d events, want 1 and 1", audits(), events())
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'engagement.updated' AND target_id = $1`, class).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"quiz_pass": 5`) || strings.Contains(meta, "attendance_present") || !strings.Contains(meta, `"enabled": true`) {
		t.Errorf("audit meta %s: want the changed values only", meta)
	}
	// The same save again changes nothing.
	if rec := put(t, f, class, w.ProfA, `{"enabled":true,"leaderboard":true}`); rec.Code != http.StatusOK || audits() != 1 || events() != 1 {
		t.Fatalf("repeat: %d, %d audits, %d events", rec.Code, audits(), events())
	}
	if g := decode[settingsBody](t, f.do("GET", path, "", w.ProfA)); g.Engagement.Rules[engagement.QuizPass] != 5 || !g.Engagement.Enabled {
		t.Fatalf("read back: %+v", g)
	}
	// An impersonation reads and may not write.
	w.EnsureImpersonation(t)
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation read: %d", rec.Code)
	}
	if rec := put(t, f, class, w.ImpersonatingA, `{"enabled":false}`); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation write: %d %s", rec.Code, rec.Body)
	}
	// An archived class is read-only; its settings and points still read.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	if rec := put(t, f, class, w.ProfA, `{"enabled":false}`); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s, want 409 class_read_only", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path+"/points", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived points: %d", rec.Code)
	}
	if audits() != 1 {
		t.Errorf("%d audits after refused writes", audits())
	}
}

// TestOffClassShowsStudentsNothing (acceptance): off (no row, or switched
// off) the student gets {enabled: false} and no number at all.
func TestOffClassShowsStudentsNothing(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	cookie, me := f.student(t, w.A.Org.ID, class, "active")
	s.record(t, s.session(t), me, "present")
	want := `{"engagement":{"enabled":false}}`
	read := func() string {
		rec := f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return strings.TrimSpace(rec.Body.String())
	}
	if got := read(); got != want {
		t.Fatalf("no row: %s, want %s", got, want)
	}
	if rec := put(t, f, class, w.ProfA, `{"enabled":true}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := read(); !strings.Contains(got, `"total":2`) {
		t.Fatalf("on: %s", got)
	}
	if rec := put(t, f, class, w.ProfA, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := read(); got != want {
		t.Fatalf("switched off: %s, want %s", got, want)
	}
}

// TestIsolation (acceptance): another org's professor, another professor of
// the same org, a student of another class or org, a student reaching for
// the professor's routes, and the admin: refused, nothing leaked.
func TestIsolation(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	student, me := f.student(t, w.A.Org.ID, class, "active")
	_, mate := f.student(t, w.A.Org.ID, class, "active")
	for range 7 {
		s.record(t, s.session(t), mate, "present")
	}
	if rec := put(t, f, class, w.ProfA, `{"enabled":true}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// A second professor of org A with her own class and student.
	q := dbq.New(f.owner)
	p2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@world-a.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: p2.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, p2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	prof2 := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	other := f.newClass(t, prof2)
	otherStudent, _ := f.student(t, w.A.Org.ID, other, "active")
	// A student of org B, a member of a class there.
	var classB uuid.UUID
	{
		cB := decode[struct{ Course struct{ ID uuid.UUID } }](t, f.do("POST", "/app/courses", `{"title":"Réseaux","language":"fr"}`, w.ProfB)).Course.ID
		var semB uuid.UUID
		if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1`, w.B.Org.ID).Scan(&semB); err != nil {
			t.Fatal(err)
		}
		classB = decode[struct{ Class struct{ ID uuid.UUID } }](t, f.do("POST", "/app/classes", fmt.Sprintf(`{"title":"B","course_id":%q,"semester_id":%q}`, cB, semB), w.ProfB)).Class.ID
	}
	studentB, _ := f.student(t, w.B.Org.ID, classB, "active")

	base := "/app/classes/" + class.String() + "/engagement"
	mine := "/app/me/classes/" + class.String() + "/engagement"
	leak := mate.String()
	profCases := []authztest.IDORCase{
		{Name: "settings", Method: "GET", Path: base, Leak: `"enabled":true`},
		{Name: "save", Method: "PUT", Path: base, Body: `{"enabled":false}`},
		{Name: "points", Method: "GET", Path: base + "/points", Leak: leak},
	}
	for _, c := range []struct {
		name  string
		who   *http.Cookie
		cases []authztest.IDORCase
	}{
		{"another org's professor", w.ProfB, profCases},
		{"another professor of the org", prof2, profCases},
		{"the class's own student on the professor's routes", student, profCases},
		{"the admin", w.AdminC, append(slices.Clone(profCases), authztest.IDORCase{Name: "mine", Method: "GET", Path: mine, Leak: `"total"`})},
		{"a student of the org outside the class", w.StudentAC, []authztest.IDORCase{{Name: "mine", Method: "GET", Path: mine, Leak: `"total"`}}},
		{"a student of another class", otherStudent, []authztest.IDORCase{{Name: "mine", Method: "GET", Path: mine, Leak: `"total"`}}},
		{"a student of another org", studentB, []authztest.IDORCase{{Name: "mine", Method: "GET", Path: mine, Leak: `"total"`}}},
		{"a professor on the student's route", w.ProfA, []authztest.IDORCase{{Name: "mine", Method: "GET", Path: mine, Leak: `"total"`}}},
	} {
		t.Run(c.name, func(t *testing.T) { authztest.RunIDOR(t, f.h, c.who, c.cases) })
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'engagement.updated' AND target_id = $1`, class); n != 1 {
		t.Errorf("%d audits: a refused save wrote", n)
	}
	// A student reads her own numbers only: no member id, no classmate's
	// total (the classmate has 14 points, she has none).
	rec := f.do("GET", mine, "", student)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, mate.String()) || strings.Contains(body, me.String()) || strings.Contains(body, `"total":14`) ||
		!strings.Contains(body, `"total":0`) {
		t.Errorf("own read: %d %s", rec.Code, body)
	}

	// The registry's access matrix on the routes.
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	engagement.New(f.api).Routes(reg)
	// Four routes of T01a and three of T02a (TestBadgeIsolation).
	if n := authztest.CheckRegistry(t, mux, w, reg.Routes()); n != 7 {
		t.Errorf("checked %d routes, want 7", n)
	}
}

// TestDatabaseRefusesOthersWrites: the restrictive policies keep the row
// the owner's, whatever the query: another professor of the org and a
// student of the class cannot insert or update it.
func TestDatabaseRefusesOthersWrites(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class := f.newClass(t, w.ProfA)
	_, me := f.student(t, w.A.Org.ID, class, "active")
	var acct uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, me).Scan(&acct); err != nil {
		t.Fatal(err)
	}
	q := dbq.New(f.owner)
	p2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@world-a.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO class_engagement (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, true, '{}', $3)`
	for _, sc := range []db.Scope{
		{OrgID: w.A.Org.ID, AccountID: p2.ID, Role: db.RoleProfessor},
		{OrgID: w.A.Org.ID, AccountID: acct, Role: db.RoleStudent},
	} {
		err := db.InTx(ctx, f.api, sc, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, insert, class, w.A.Org.ID, sc.AccountID)
			return err
		})
		if err == nil || !strings.Contains(err.Error(), "row-level security") {
			t.Errorf("%s inserted: %v", sc.Role, err)
		}
	}
	// The owner's insert passes; the others' updates touch nothing.
	if err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, insert, class, w.A.Org.ID, w.A.Professor.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, sc := range []db.Scope{
		{OrgID: w.A.Org.ID, AccountID: p2.ID, Role: db.RoleProfessor},
		{OrgID: w.A.Org.ID, AccountID: acct, Role: db.RoleStudent},
	} {
		var n int64
		err := db.InTx(ctx, f.api, sc, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE class_engagement SET enabled = false WHERE class_id = $1`, class)
			n = tag.RowsAffected()
			return err
		})
		if err != nil || n != 0 {
			t.Errorf("%s updated %d rows (%v)", sc.Role, n, err)
		}
	}
	// No DELETE grant.
	err = db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM class_engagement WHERE class_id = $1`, class)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("delete: %v, want permission denied", err)
	}
}

// TestPointsQueryTime300 records the one statement's time for a class of
// 300 active members and a term of records (docs/specs/engagement.md,
// "Cost"): 30 sessions, 10 quizzes with 10 questions, 6 labs of 3
// exercises, 6 assignments, 40 items, 5 marks each.
func TestPointsQueryTime300(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	org, prof := w.A.Org.ID, w.A.Professor.ID
	for _, sql := range []string{
		`WITH a AS (INSERT INTO accounts (id, kind, org_id, email, display_name)
		   SELECT gen_random_uuid(), 'student', $1, 'perf-' || g || '@test', 'Étudiant ' || g FROM generate_series(1, 300) g RETURNING id)
		 INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, a.id, 'active' FROM a WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		 SELECT gen_random_uuid(), $1, $2, 'closed', now() - (g || ' days')::interval, now() - (g || ' days')::interval + interval '2 hours', 10,
		   decode(repeat('ab', 32), 'hex'), $3, now() - (g || ' days')::interval + interval '2 hours' FROM generate_series(1, 30) g`,
		`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		 SELECT s.id, m.id, $2, $1, (ARRAY['present','present','present','late','absent','excused'])[1 + floor(random() * 6)::int], 'manual'
		 FROM attendance_sessions s, class_members m WHERE s.class_id = $2 AND m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, grades_published_at)
		 SELECT gen_random_uuid(), $1, $2, 'quiz', 'Quiz ' || g, 'closed', now() - interval '2 days', now() - interval '1 day', now() FROM generate_series(1, 10) g WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		 SELECT gen_random_uuid(), $1, $2, a.id, m.id, 1, now() - interval '2 days', now() - interval '1 day', 'scored', now() - interval '1 day', floor(random() * 21)
		 FROM assessments a, class_members m WHERE a.class_id = $2 AND a.kind = 'quiz' AND m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
		 SELECT t.id, $1, g, gen_random_uuid(), 2, '{}' FROM attempts t, generate_series(0, 9) g WHERE t.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO labs (id, org_id, class_id, kind, title, closes_at, state) SELECT gen_random_uuid(), $1, $2, 'normal', 'TP ' || g, now() + interval '1 day', 'open' FROM generate_series(1, 6) g WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, g, 'Ex' FROM labs l, generate_series(0, 2) g WHERE l.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev) SELECT gen_random_uuid(), $1, $2, e.lab_id, e.id, m.id, 1
		 FROM lab_exercises e, class_members m WHERE e.class_id = $2 AND m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`WITH a AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at)
		   SELECT gen_random_uuid(), $1, $2, 'manual', 'Devoir ' || g, 20, now() + interval '1 day' FROM generate_series(1, 6) g RETURNING id)
		 INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT a.id, $1, $2, 'open' FROM a WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev) SELECT gen_random_uuid(), $1, $2, a.assessment_id, m.id, 1
		 FROM assignments a, class_members m WHERE a.class_id = $2 AND m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`WITH s AS (INSERT INTO course_sections (id, course_id, owner_id, title, position) SELECT gen_random_uuid(), c.course_id, c.owner_id, 'Chapitre', 0 FROM classes c WHERE c.id = $2 RETURNING id, course_id, owner_id),
		   i AS (INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) SELECT gen_random_uuid(), s.course_id, s.owner_id, s.id, 'page', 'Page ' || g, g FROM s, generate_series(0, 39) g RETURNING id)
		 INSERT INTO item_progress (member_id, item_id, class_id, org_id) SELECT m.id, i.id, $2, $1 FROM i, class_members m WHERE m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) SELECT gen_random_uuid(), $1, $2, m.id, (ARRAY[1, 1, 1, -1])[1 + floor(random() * 4)::int], $3
		 FROM class_members m, generate_series(1, 5) g WHERE m.class_id = $2`,
	} {
		f.exec(t, sql, org, class, prof)
	}
	f.exec(t, `ANALYZE`)
	var times []time.Duration
	for range 7 {
		start := time.Now()
		got := classCounts(t, f, class)
		times = append(times, time.Since(start))
		if len(got) != 300 {
			t.Fatalf("%d members", len(got))
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	median := times[len(times)/2]
	t.Logf("engagement points, 300 members (9000 records, 3000 attempts, 30000 questions, 5400 lab saves, 1800 assignments, 12000 items done, 1500 marks): median %v, min %v, max %v",
		median, times[0], times[len(times)-1])
	// A generous ceiling (CI machines vary); the measured time is in the spec.
	if median > 2*time.Second {
		t.Errorf("median %v over 2 s", median)
	}
}
