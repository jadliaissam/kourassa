package calendar_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/calendar"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	w     *authztest.World
	now   time.Time
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	now := time.Now().UTC().Truncate(time.Minute)
	calendar.New(api).WithClock(func() time.Time { return now }).Routes(authz.NewRegistry(mux, authn))
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), now: now}
	f.exec(t, `UPDATE orgs SET timezone = 'Pacific/Honolulu' WHERE id = $1`, f.w.A.Org.ID)
	return f
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// class makes a class of prof in org.
func (f fixture) class(t *testing.T, org, prof uuid.UUID, code string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	var semID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&semID); err != nil {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		semID = sem.ID
	}
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "BD", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: semID, OwnerID: prof,
		Title: "L3 " + code, JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return cl.ID
}

// group puts members in a new TD group of class named name.
func (f fixture) group(t *testing.T, org, class uuid.UUID, name string, members ...uuid.UUID) uuid.UUID {
	t.Helper()
	g := db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', $4)`, g, org, class, name)
	for _, m := range members {
		f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, m, g, class, org)
	}
	return g
}

func (f fixture) session(t *testing.T, account, org uuid.UUID) *http.Cookie {
	t.Helper()
	token := "calendar-session-" + uuid.NewString()
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`,
		account, token, org)
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

func (f fixture) quiz(t *testing.T, org, class uuid.UUID, title, state string, opens, closes time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, opens_at, closes_at, state) VALUES ($1, $2, $3, 'quiz', $4, $5, $6, $7)`,
		id, org, class, title, opens, closes, state)
	return id
}

func (f fixture) assignment(t *testing.T, org, class uuid.UUID, title, state string, opens *time.Time, due time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, closes_at, state) VALUES ($1, $2, $3, 'manual', $4, $5, 'draft')`, id, org, class, title, due)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, opens_at, state) VALUES ($1, $2, $3, $4, $5)`, id, org, class, opens, state)
	return id
}

func (f fixture) lab(t *testing.T, org, class uuid.UUID, title, state string, opens, closes *time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, opens_at, closes_at, state) VALUES ($1, $2, $3, 'normal', $4, $5, $6, $7)`,
		id, org, class, title, opens, closes, state)
	return id
}

// attendance makes a session: planned at start, or open since start.
func (f fixture) attendance(t *testing.T, org, class uuid.UUID, group *uuid.UUID, status string, start, ends time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	var planned, opened, closed *time.Time
	switch status {
	case "planned":
		planned = &start
	case "closed":
		opened, closed = &start, &ends
	default:
		opened = &start
	}
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, planned_for, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 10, decode(repeat('ab', 32), 'hex'), $9, $10)`,
		id, org, class, group, status, planned, opened, ends, f.w.A.Professor.ID, closed)
	return id
}

type answer struct {
	From, To time.Time
	Items    []calendar.Item
}

func (f fixture) read(t *testing.T, path string, from, to time.Time, c *http.Cookie) (*httptest.ResponseRecorder, answer) {
	t.Helper()
	q := url.Values{"from": {from.Format(time.RFC3339)}, "to": {to.Format(time.RFC3339)}}
	rec := authztest.Request(f.h, "GET", path+"?"+q.Encode(), "", c)
	var a answer
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
	}
	return rec, a
}

func byID(items []calendar.Item) map[uuid.UUID]calendar.Item {
	m := map[uuid.UUID]calendar.Item{}
	for _, x := range items {
		m[x.ID] = x
	}
	return m
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func at(t time.Time) *time.Time { return &t }

// TestCalendar (M7-T05a): each student sees their own extension's date and
// never another's; drafts, a deleted item, an archived class, a closed
// session never appear; a pending or removed member sees nothing of the
// class; a student sees the whole class's sessions and their own group's,
// not another group's; a professor sees the plain windows of their own
// classes only, a colleague's and another org's never.
func TestCalendar(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	now := f.now
	day := 24 * time.Hour
	k := f.class(t, org, prof, "CALENDAR")
	amal, am := nt.Student(t, f.owner, org, k, "active", "active")
	badr, bm := nt.Student(t, f.owner, org, k, "active", "active")
	pending, _ := nt.Student(t, f.owner, org, k, "pending", "active")
	removed, rm := nt.Student(t, f.owner, org, k, "removed", "active")
	td1 := f.group(t, org, k, "G1", am, rm)
	td2 := f.group(t, org, k, "G2", bm)
	amalC, badrC := f.session(t, amal, org), f.session(t, badr, org)

	// Quizzes: one published (Amal has 30 more minutes), one draft.
	q1 := f.quiz(t, org, k, "Quiz 1", "scheduled", now.Add(day), now.Add(day+2*time.Hour))
	f.exec(t, `INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 1800, $5)`, q1, org, k, am, prof)
	q2 := f.quiz(t, org, k, "Brouillon", "draft", now.Add(day), now.Add(day+2*time.Hour))
	// Assignments: one open (Amal until a day later), a draft, one not yet visible.
	a1 := f.assignment(t, org, k, "Devoir 1", "open", at(now.Add(-day)), now.Add(3*day))
	f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`, a1, am, org, k, now.Add(4*day), prof)
	a2 := f.assignment(t, org, k, "Devoir brouillon", "draft", nil, now.Add(3*day))
	a3 := f.assignment(t, org, k, "Devoir plus tard", "open", at(now.Add(2*day)), now.Add(5*day))
	// Labs: one open (Badr reopened past its due date), a draft, a deleted one.
	l1 := f.lab(t, org, k, "TP 1", "open", at(now.Add(-time.Hour)), at(now.Add(5*day)))
	f.exec(t, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`, l1, bm, org, k, now.Add(6*day), prof)
	l2 := f.lab(t, org, k, "TP brouillon", "draft", at(now.Add(-time.Hour)), at(now.Add(5*day)))
	l3 := f.lab(t, org, k, "TP supprimé", "open", at(now.Add(-time.Hour)), at(now.Add(5*day)))
	f.exec(t, `DELETE FROM labs WHERE id = $1`, l3)
	// Sessions: the whole class's, TD1's (planned), TD2's (open), a closed one.
	s1 := f.attendance(t, org, k, nil, "planned", now.Add(2*day), now.Add(2*day+2*time.Hour))
	s2 := f.attendance(t, org, k, &td1, "planned", now.Add(3*day), now.Add(3*day+2*time.Hour))
	s3 := f.attendance(t, org, k, &td2, "open", now.Add(-10*time.Minute), now.Add(time.Hour))
	s4 := f.attendance(t, org, k, nil, "closed", now.Add(-day), now.Add(-day+time.Hour))
	// An archived class Amal is in, with a published quiz.
	old := f.class(t, org, prof, "CALENDAS")
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, db.NewID(), org, old, amal)
	q3 := f.quiz(t, org, old, "Quiz archivé", "scheduled", now.Add(day), now.Add(day+time.Hour))
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, old)

	from, to := now.Add(-2*day), now.Add(30*day)
	hidden := []uuid.UUID{q2, a2, l2, l3, s4, q3}

	// Amal.
	rec, got := f.read(t, "/app/me/calendar", from, to, amalC)
	if rec.Code != http.StatusOK {
		t.Fatalf("amal: %d %s", rec.Code, rec.Body)
	}
	m := byID(got.Items)
	if len(got.Items) != 5 {
		t.Errorf("amal: %d items %+v", len(got.Items), got.Items)
	}
	if x := m[q1]; x.Kind != calendar.Quiz || !x.Start.Equal(now.Add(day)) || x.End == nil || !x.End.Equal(now.Add(day+150*time.Minute)) || !x.Extended ||
		x.ClassID == nil || *x.ClassID != k || x.ClassTitle != "L3 CALENDAR" || x.Title != "Quiz 1" || x.TimeZone != "Pacific/Honolulu" {
		t.Errorf("amal's quiz: %+v", x)
	}
	if x := m[a1]; x.Kind != calendar.Assignment || !x.Start.Equal(now.Add(4*day)) || x.End != nil || !x.Extended {
		t.Errorf("amal's assignment: %+v", x)
	}
	if x := m[l1]; x.Kind != calendar.Lab || !x.Start.Equal(now.Add(-time.Hour)) || x.End == nil || !x.End.Equal(now.Add(5*day)) || x.Extended {
		t.Errorf("amal's lab (Badr's reopen is not hers): %+v", x)
	}
	if x := m[s1]; x.Kind != calendar.Session || x.Group != nil || x.Status != "planned" || !x.Start.Equal(now.Add(2*day)) {
		t.Errorf("whole class's session: %+v", x)
	}
	if x := m[s2]; x.Group == nil || x.Group.ID != td1 || x.Group.Kind != "td" {
		t.Errorf("amal's group's session: %+v", x)
	}
	for _, id := range append([]uuid.UUID{a3, s3}, hidden...) {
		if _, ok := m[id]; ok {
			t.Errorf("amal sees %s", id)
		}
	}

	// Badr: the plain quiz and assignment, his own lab reopen, TD2's session.
	_, got = f.read(t, "/app/me/calendar", from, to, badrC)
	m = byID(got.Items)
	if len(got.Items) != 5 {
		t.Errorf("badr: %d items %+v", len(got.Items), got.Items)
	}
	if x := m[q1]; !x.End.Equal(now.Add(day+2*time.Hour)) || x.Extended {
		t.Errorf("badr's quiz (Amal's extension is not his): %+v", x)
	}
	if x := m[a1]; !x.Start.Equal(now.Add(3*day)) || x.Extended {
		t.Errorf("badr's assignment: %+v", x)
	}
	if x := m[l1]; x.End == nil || !x.End.Equal(now.Add(6*day)) || !x.Extended {
		t.Errorf("badr's lab: %+v", x)
	}
	if x, ok := m[s3]; !ok || x.Status != "open" || !x.Start.Equal(now.Add(-10*time.Minute)) || x.Group == nil || x.Group.ID != td2 {
		t.Errorf("badr's group's open session: %+v", x)
	}
	if _, ok := m[s2]; ok {
		t.Error("badr sees another group's session")
	}

	// A pending or removed member: nothing; a student of org A outside the class: nothing.
	for name, c := range map[string]*http.Cookie{"pending": f.session(t, pending, org), "removed": f.session(t, removed, org), "outsider": w.StudentAC} {
		if rec, got := f.read(t, "/app/me/calendar", from, to, c); rec.Code != http.StatusOK || len(got.Items) != 0 {
			t.Errorf("%s: %d %+v", name, rec.Code, got.Items)
		}
	}

	// The professor: the plain windows, the not-yet-visible assignment too.
	rec, got = f.read(t, "/app/calendar", from, to, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("professor: %d %s", rec.Code, rec.Body)
	}
	m = byID(got.Items)
	if len(got.Items) != 7 {
		t.Errorf("professor: %d items %+v", len(got.Items), got.Items)
	}
	if x := m[q1]; !x.End.Equal(now.Add(day+2*time.Hour)) || x.Extended {
		t.Errorf("professor's quiz: %+v", x)
	}
	if x := m[a1]; !x.Start.Equal(now.Add(3*day)) || x.Extended {
		t.Errorf("professor's assignment: %+v", x)
	}
	if x := m[l1]; !x.End.Equal(now.Add(5*day)) || x.Extended {
		t.Errorf("professor's lab: %+v", x)
	}
	for _, id := range []uuid.UUID{a3, s1, s2, s3} {
		if _, ok := m[id]; !ok {
			t.Errorf("professor misses %s", id)
		}
	}
	for _, id := range hidden {
		if _, ok := m[id]; ok {
			t.Errorf("professor sees %s", id)
		}
	}
	// Impersonation reads the same.
	if rec, got := f.read(t, "/app/calendar", from, to, w.ImpersonatingA); rec.Code != http.StatusOK || len(got.Items) != 7 {
		t.Errorf("impersonation: %d %d", rec.Code, len(got.Items))
	}

	// Another professor's class never appears: a colleague in org A, org B's
	// professor (with a class of their own).
	colleague := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, colleague, colleague.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, colleague)
	if rec, got := f.read(t, "/app/calendar", from, to, f.session(t, colleague, org)); rec.Code != http.StatusOK || len(got.Items) != 0 {
		t.Errorf("colleague: %d %+v", rec.Code, got.Items)
	}
	kb := f.class(t, w.B.Org.ID, w.B.Professor.ID, "CALENDBX")
	qb := f.quiz(t, w.B.Org.ID, kb, "Quiz B", "scheduled", now.Add(day), now.Add(day+time.Hour))
	if rec, got := f.read(t, "/app/calendar", from, to, w.ProfB); rec.Code != http.StatusOK || len(got.Items) != 1 || got.Items[0].ID != qb {
		t.Errorf("org B's professor: %d %+v", rec.Code, got.Items)
	}

	// Overlap: a window inside the quiz's includes it; one ending at its start does not.
	_, got = f.read(t, "/app/calendar", now.Add(day+30*time.Minute), now.Add(day+time.Hour), w.ProfA)
	if _, ok := byID(got.Items)[q1]; !ok {
		t.Error("a window inside the quiz misses it")
	}
	_, got = f.read(t, "/app/calendar", now.Add(-day), now.Add(day), w.ProfA)
	if _, ok := byID(got.Items)[q1]; ok {
		t.Error("a window ending at the quiz's opening has it")
	}
	// Amal's extended quiz ends 30 minutes later: a window starting after
	// the plain close still has it for her, not for Badr.
	lateFrom, lateTo := now.Add(day+2*time.Hour+10*time.Minute), now.Add(2*day)
	if _, got := f.read(t, "/app/me/calendar", lateFrom, lateTo, amalC); byID(got.Items)[q1].ID != q1 {
		t.Error("amal's extended quiz is missing after the plain close")
	}
	if _, got := f.read(t, "/app/me/calendar", lateFrom, lateTo, badrC); byID(got.Items)[q1].ID == q1 {
		t.Error("badr has the quiz after its close")
	}
}

// TestCalendarAccess: the window's checks and the routes' roles.
func TestCalendarAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	base := f.now
	day := 24 * time.Hour
	if rec, _ := f.read(t, "/app/calendar", base, base.Add(62*day), w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("62 days: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := f.read(t, "/app/calendar", base, base.Add(62*day+time.Second), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "window_too_long" {
		t.Errorf("over 62 days: %d %s", rec.Code, rec.Body)
	}
	if rec, _ := f.read(t, "/app/me/calendar", base, base.Add(63*day), w.StudentAC); rec.Code != http.StatusBadRequest || errCode(rec) != "window_too_long" {
		t.Errorf("student over 62 days: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []string{"", "?from=2026-11-01T00:00:00Z", "?to=2026-11-01T00:00:00Z", "?from=2026-11-01&to=2026-11-30",
		"?from=2026-11-02T00:00:00Z&to=2026-11-01T00:00:00Z", "?from=2026-11-01T00:00:00Z&to=2026-11-01T00:00:00Z", "?from=x&to=y"} {
		for _, r := range []struct {
			path string
			c    *http.Cookie
		}{{"/app/calendar", w.ProfA}, {"/app/me/calendar", w.StudentAC}} {
			rec := authztest.Request(f.h, "GET", r.path+q, "", r.c)
			if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_window" {
				t.Errorf("%s%s: %d %s", r.path, q, rec.Code, rec.Body)
			}
		}
	}
	// Roles: a student on the professor's route, a professor on the student's, the admin on both: 403.
	if rec, _ := f.read(t, "/app/calendar", base, base.Add(day), w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student on the professor's route: %d", rec.Code)
	}
	if rec, _ := f.read(t, "/app/me/calendar", base, base.Add(day), w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor on the student's route: %d", rec.Code)
	}
	for _, p := range []string{"/app/calendar", "/app/me/calendar"} {
		if rec, _ := f.read(t, p, base, base.Add(day), w.AdminC); rec.Code != http.StatusForbidden {
			t.Errorf("admin on %s: %d", p, rec.Code)
		}
		if rec, _ := f.read(t, p, base, base.Add(day), nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("signed out on %s: %d", p, rec.Code)
		}
	}
	if rec, _ := f.read(t, "/app/calendar", base, base.Add(day), w.ProfA); rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("no Cache-Control: no-store")
	}
}

// TestCalendarLabs (review): a lab closed early ends at its close, not its
// due date (the gradebook's labDue), with no due date too; a student's
// reopen counts only when later than that close; a lab with one of its two
// dates is a point (its due date) or open-ended (its opening).
func TestCalendarLabs(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	now := f.now
	day := 24 * time.Hour
	k := f.class(t, org, prof, "CALENDLB")
	amal, am := nt.Student(t, f.owner, org, k, "active", "active")
	badr, _ := nt.Student(t, f.owner, org, k, "active", "active")
	amalC, badrC := f.session(t, amal, org), f.session(t, badr, org)
	closeAt := func(id uuid.UUID, at time.Time) {
		f.exec(t, `UPDATE labs SET state = 'closed', closed_at = $2 WHERE id = $1`, id, at)
	}
	reopen := func(id uuid.UUID, until time.Time) {
		f.exec(t, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`, id, am, org, k, until, prof)
	}
	early := f.lab(t, org, k, "Fermé tôt", "open", at(now.Add(-2*day)), at(now.Add(5*day)))
	closeAt(early, now.Add(-day))
	noDue := f.lab(t, org, k, "Sans échéance", "open", at(now.Add(-2*day)), nil)
	closeAt(noDue, now.Add(-time.Hour))
	later := f.lab(t, org, k, "Rouvert plus tard", "open", at(now.Add(-3*day)), at(now.Add(5*day)))
	closeAt(later, now.Add(-day))
	reopen(later, now.Add(2*day))
	earlier := f.lab(t, org, k, "Rouvert avant", "open", at(now.Add(-3*day)), at(now.Add(5*day)))
	closeAt(earlier, now.Add(-day))
	reopen(earlier, now.Add(-2*day))
	onlyOpen := f.lab(t, org, k, "Sans fin", "open", at(now.Add(-time.Hour)), nil)
	onlyDue := f.lab(t, org, k, "Échéance seule", "open", nil, at(now.Add(2*day)))

	from, to := now.Add(-5*day), now.Add(20*day)
	type want struct {
		start    time.Time
		end      *time.Time
		extended bool
	}
	check := func(name string, c *http.Cookie, path string, wants map[uuid.UUID]want) {
		t.Helper()
		rec, got := f.read(t, path, from, to, c)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		m := byID(got.Items)
		for id, wt := range wants {
			x, ok := m[id]
			if !ok {
				t.Errorf("%s misses %s", name, id)
				continue
			}
			if !x.Start.Equal(wt.start) || (x.End == nil) != (wt.end == nil) || x.End != nil && !x.End.Equal(*wt.end) || x.Extended != wt.extended {
				t.Errorf("%s %q: %+v, want %+v", name, x.Title, x, wt)
			}
		}
	}
	plain := map[uuid.UUID]want{
		early:    {now.Add(-2 * day), at(now.Add(-day)), false},
		noDue:    {now.Add(-2 * day), at(now.Add(-time.Hour)), false},
		later:    {now.Add(-3 * day), at(now.Add(-day)), false},
		earlier:  {now.Add(-3 * day), at(now.Add(-day)), false},
		onlyOpen: {now.Add(-time.Hour), nil, false},
		onlyDue:  {now.Add(2 * day), nil, false},
	}
	check("professor", w.ProfA, "/app/calendar", plain)
	check("badr", badrC, "/app/me/calendar", plain)
	amals := map[uuid.UUID]want{}
	for id, x := range plain {
		amals[id] = x
	}
	amals[later] = want{now.Add(-3 * day), at(now.Add(2 * day)), true}
	check("amal", amalC, "/app/me/calendar", amals)

	// The overlap uses the close: from now on, the early-closed lab is gone
	// (its due date is still ahead), Amal's reopened one is not.
	_, got := f.read(t, "/app/calendar", now, now.Add(20*day), w.ProfA)
	m := byID(got.Items)
	for _, id := range []uuid.UUID{early, later, earlier, noDue} {
		if _, ok := m[id]; ok {
			t.Errorf("professor from now: lab %s closed before", id)
		}
	}
	_, got = f.read(t, "/app/me/calendar", now, now.Add(20*day), amalC)
	m = byID(got.Items)
	if _, ok := m[later]; !ok {
		t.Error("amal from now: her reopened lab is missing")
	}
	if _, ok := m[early]; ok {
		t.Error("amal from now: the early-closed lab is there")
	}
}

// TestCalendarMore (review): an assignment extension earlier than the due
// date changes nothing; an archived org shows nothing to anyone.
func TestCalendarMore(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	now := f.now
	day := 24 * time.Hour
	k := f.class(t, org, prof, "CALENDMR")
	amal, am := nt.Student(t, f.owner, org, k, "active", "active")
	amalC := f.session(t, amal, org)
	a := f.assignment(t, org, k, "Devoir", "open", nil, now.Add(3*day))
	f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`, a, am, org, k, now.Add(day), prof)
	q := f.quiz(t, org, k, "Quiz", "scheduled", now.Add(day), now.Add(day+time.Hour))
	from, to := now.Add(-day), now.Add(20*day)
	_, got := f.read(t, "/app/me/calendar", from, to, amalC)
	if x := byID(got.Items)[a]; x.ID != a || !x.Start.Equal(now.Add(3*day)) || x.Extended {
		t.Errorf("an earlier extension: %+v", x)
	}
	if _, ok := byID(got.Items)[q]; !ok {
		t.Fatal("the quiz is missing before the archive")
	}
	f.exec(t, `UPDATE orgs SET archived_at = now() WHERE id = $1`, org)
	for name, r := range map[string]struct {
		path string
		c    *http.Cookie
	}{"student": {"/app/me/calendar", amalC}, "professor": {"/app/calendar", w.ProfA}} {
		if rec, got := f.read(t, r.path, from, to, r.c); rec.Code != http.StatusOK || len(got.Items) != 0 {
			t.Errorf("archived org, %s: %d %+v", name, rec.Code, got.Items)
		}
	}
}
