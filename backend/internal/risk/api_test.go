package risk_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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
	"github.com/jadliaissam/kourassa/backend/internal/risk"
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
	clock *time.Time
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	classes.New(api).Routes(reg)
	courses.New(api).Routes(reg)
	clock := time.Now().UTC().Truncate(time.Second)
	risk.New(api).WithClock(func() time.Time { return clock }).Routes(reg)
	w := authztest.NewWorld(t, authn, owner)
	f := fixture{h: mux, owner: owner, api: api, world: w, authn: authn, clock: &clock}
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

// student adds a signed-in student of org to the class with status, joined
// 60 days before the clock.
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
	f.exec(t, `UPDATE class_members SET joined_at = $2 WHERE id = $1`, m.ID, f.ago(60))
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

// ago is the clock minus d days.
func (f fixture) ago(d float64) time.Time {
	return f.clock.Add(-time.Duration(d * 24 * float64(time.Hour)))
}

// seed writes a class's records as the owner.
type seed struct {
	f                fixture
	org, class, prof uuid.UUID
}

func (s seed) session(t *testing.T, at time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	s.f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		VALUES ($1, $2, $3, 'closed', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6, $5)`, id, s.org, s.class, at, at.Add(2*time.Hour), s.prof)
	return id
}

func (s seed) record(t *testing.T, session, member uuid.UUID, status string) {
	t.Helper()
	s.f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, $5, 'manual')`,
		session, member, s.class, s.org, status)
}

type lab struct{ id, ex uuid.UUID }

func (s seed) lab(t *testing.T, title string, due time.Time) lab {
	t.Helper()
	l := lab{db.NewID(), db.NewID()}
	s.f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, opens_at, closes_at, state) VALUES ($1, $2, $3, 'normal', $4, $5, $6, 'open')`,
		l.id, s.org, s.class, title, due.Add(-30*24*time.Hour), due)
	s.f.exec(t, `INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) VALUES ($1, $2, $3, $4, 0, 'Ex 1')`, l.ex, s.org, s.class, l.id)
	return l
}

func (s seed) labSave(t *testing.T, l lab, member uuid.UUID, at time.Time) {
	t.Helper()
	s.f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7)`,
		db.NewID(), s.org, s.class, l.id, l.ex, member, at)
}

func (s seed) assignment(t *testing.T, title string, due time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	s.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', $4, 20, $5)`, id, s.org, s.class, title, due)
	s.f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, 'open')`, id, s.org, s.class)
	return id
}

func (s seed) assignmentSave(t *testing.T, a, member uuid.UUID, at time.Time) {
	t.Helper()
	s.f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, 1, $6, $6)`,
		db.NewID(), s.org, s.class, a, member, at)
}

func (s seed) extension(t *testing.T, a, member uuid.UUID, until time.Time) {
	t.Helper()
	s.f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		a, member, s.org, s.class, until, s.prof)
}

// column is a manual gradebook column on 20 dated at, published or not.
func (s seed) column(t *testing.T, title string, at time.Time, published bool) uuid.UUID {
	t.Helper()
	id := db.NewID()
	var pub *time.Time
	if published {
		pub = &at
	}
	s.f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at, grades_published_at) VALUES ($1, $2, $3, 'manual', $4, 20, $5, $6)`,
		id, s.org, s.class, title, at, pub)
	return id
}

func (s seed) grade(t *testing.T, col, member uuid.UUID, v float64) {
	t.Helper()
	s.f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		col, member, s.org, s.class, v, s.prof)
}

type flagBody struct {
	Rule    string             `json:"rule"`
	Reasons []string           `json:"reasons"`
	Numbers map[string]float64 `json:"numbers"`
	Records []risk.Record      `json:"records"`
}

type riskBody struct {
	Enabled bool       `json:"enabled"`
	Rules   risk.Rules `json:"rules"`
	Members []struct {
		MemberID uuid.UUID     `json:"member_id"`
		Flags    []flagBody    `json:"flags"`
		Snoozed  []risk.Snooze `json:"snoozed"`
	} `json:"members"`
}

func (b riskBody) of(m uuid.UUID) ([]string, []string, bool) {
	for _, x := range b.Members {
		if x.MemberID == m {
			var flags, snoozed []string
			for _, fl := range x.Flags {
				flags = append(flags, fl.Rule)
			}
			for _, s := range x.Snoozed {
				snoozed = append(snoozed, s.Rule)
			}
			return flags, snoozed, true
		}
	}
	return nil, nil, false
}

func (b riskBody) flag(m uuid.UUID, rule string) *flagBody {
	for _, x := range b.Members {
		if x.MemberID == m {
			for i := range x.Flags {
				if x.Flags[i].Rule == rule {
					return &x.Flags[i]
				}
			}
		}
	}
	return nil
}

func rulesPath(class uuid.UUID) string { return "/app/classes/" + class.String() + "/risk-rules" }
func riskPath(class uuid.UUID) string  { return "/app/classes/" + class.String() + "/risk" }
func snoozePath(class, member uuid.UUID, rule string) string {
	return "/app/classes/" + class.String() + "/members/" + member.String() + "/risk/" + rule + "/snooze"
}

func defaultsJSON() string {
	b, _ := json.Marshal(risk.Defaults())
	return string(b)
}

type settingsBody struct {
	Risk struct {
		Enabled   bool       `json:"enabled"`
		Rules     risk.Rules `json:"rules"`
		UpdatedAt *time.Time `json:"updated_at"`
	} `json:"risk"`
	Defaults risk.Rules `json:"defaults"`
	Kinds    []string   `json:"kinds"`
}

func TestRiskRules(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	path := rulesPath(class)
	audits := func() int {
		return f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'risk.rules_updated' AND target_id = $1`, class)
	}
	// No row: on, the defaults (plan decision 7).
	rec := f.do("GET", path, "", w.ProfA)
	g := decode[settingsBody](t, rec)
	if rec.Code != http.StatusOK || !g.Risk.Enabled || g.Risk.Rules != risk.Defaults() || g.Defaults != risk.Defaults() || g.Risk.UpdatedAt != nil ||
		!slices.Equal(g.Kinds, risk.Kinds) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct{ body, code string }{
		{`{}`, "invalid_settings"}, {`{"enabled":null}`, "invalid_settings"}, {`{"enabled":"yes"}`, "invalid_settings"},
		{`{"rules":{}}`, "invalid_rules"}, {`{"rules":null}`, "invalid_rules"}, {`{"other":1}`, "bad_request"},
		{`{"rules":` + strings.Replace(defaultsJSON(), `"count":2,"rate":60`, `"count":0,"rate":60`, 1) + `}`, "invalid_rules"},
	} {
		if rec := f.do("PUT", path, c.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("%s: %d %s, want 400 %s", c.body, rec.Code, rec.Body, c.code)
		}
	}
	// A save that changes nothing writes nothing.
	if rec := f.do("PUT", path, `{"enabled":true,"rules":`+defaultsJSON()+`}`, w.ProfA); rec.Code != http.StatusOK || audits() != 0 ||
		f.count(t, `SELECT count(*) FROM class_risk`) != 0 {
		t.Fatalf("no-op: %d %s, %d audits", rec.Code, rec.Body, audits())
	}
	rules := risk.Defaults()
	rules.Silence = risk.SilenceRule{On: false, Days: 30}
	b, _ := json.Marshal(rules)
	rec = f.do("PUT", path, `{"enabled":false,"rules":`+string(b)+`}`, w.ProfA)
	saved := decode[settingsBody](t, rec)
	if rec.Code != http.StatusOK || saved.Risk.Enabled || saved.Risk.Rules != rules || saved.Risk.UpdatedAt == nil || audits() != 1 {
		t.Fatalf("save: %d %s, %d audits", rec.Code, rec.Body, audits())
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'risk.rules_updated' AND target_id = $1`, class).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"enabled": false`) || !strings.Contains(meta, `"silence": {"on": false, "days": 30}`) || strings.Contains(meta, "absences") {
		t.Errorf("audit meta %s: want the changed values only", meta)
	}
	if rec := f.do("PUT", path, `{"enabled":false}`, w.ProfA); rec.Code != http.StatusOK || audits() != 1 {
		t.Errorf("repeat: %d, %d audits", rec.Code, audits())
	}
	if g := decode[settingsBody](t, f.do("GET", path, "", w.ProfA)); g.Risk.Rules != rules || g.Risk.Enabled {
		t.Errorf("read back: %+v", g)
	}
	// An impersonation reads and may not write.
	w.EnsureImpersonation(t)
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation read: %d", rec.Code)
	}
	if rec := f.do("PUT", path, `{"enabled":true}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation write: %d %s", rec.Code, rec.Body)
	}
	// An archived class is read-only; its rules and flags still read.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path, `{"enabled":true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", riskPath(class), "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived flags: %d", rec.Code)
	}
	if audits() != 1 {
		t.Errorf("%d audits after refused writes", audits())
	}
}

// flagged is a class seeded with one member per rule (amina absences, badr
// deadlines, chams grades, dina silence), a removed and a pending member
// who would match every rule, and the records behind each flag.
type flagged struct {
	class                    uuid.UUID
	s                        seed
	amina, badr, chams, dina uuid.UUID
	removed, pending         uuid.UUID
	student                  *http.Cookie
	s1, s2                   uuid.UUID
	l1, a1                   uuid.UUID
	c1, c2                   uuid.UUID
}

func seedFlagged(t *testing.T, f fixture) flagged {
	t.Helper()
	w := f.world
	x := flagged{class: f.newClass(t, w.ProfA)}
	x.s = seed{f: f, org: w.A.Org.ID, class: x.class, prof: w.A.Professor.ID}
	s := x.s
	x.student, x.amina = f.student(t, w.A.Org.ID, x.class, "active")
	_, x.badr = f.student(t, w.A.Org.ID, x.class, "active")
	_, x.chams = f.student(t, w.A.Org.ID, x.class, "active")
	_, x.dina = f.student(t, w.A.Org.ID, x.class, "active")
	_, x.removed = f.student(t, w.A.Org.ID, x.class, "removed")
	_, x.pending = f.student(t, w.A.Org.ID, x.class, "pending")
	busy := []uuid.UUID{x.amina, x.badr, x.chams}
	// Attendance: amina excused once, absent twice, present yesterday; the
	// removed and pending members absent everywhere; dina has no record.
	s0, s3 := s.session(t, f.ago(15)), s.session(t, f.ago(1))
	x.s1, x.s2 = s.session(t, f.ago(10)), s.session(t, f.ago(3))
	for _, sess := range []uuid.UUID{s0, x.s1, x.s2, s3} {
		for _, m := range busy[1:] {
			s.record(t, sess, m, "present")
		}
		for _, m := range []uuid.UUID{x.removed, x.pending} {
			s.record(t, sess, m, "absent")
		}
	}
	s.record(t, s0, x.amina, "excused")
	s.record(t, x.s1, x.amina, "absent")
	s.record(t, x.s2, x.amina, "absent")
	s.record(t, s3, x.amina, "present")
	// An open session's absent record is not counted yet.
	open := db.NewID()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, 'open', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, open, s.org, s.class, f.ago(0.01), f.clock.Add(time.Hour), s.prof)
	s.record(t, open, x.amina, "absent")
	// Works: badr misses L1 and A1; A2 is extended for him; L2 saved late.
	l1, l2 := s.lab(t, "TP 1", f.ago(5)), s.lab(t, "TP 2", f.ago(4))
	x.l1 = l1.id
	x.a1 = s.assignment(t, "Devoir 1", f.ago(2))
	a2 := s.assignment(t, "Devoir 2", f.ago(1))
	s.extension(t, a2, x.badr, f.clock.Add(24*time.Hour))
	s.labSave(t, l2, x.badr, f.ago(3))
	for _, m := range []uuid.UUID{x.amina, x.chams} {
		s.labSave(t, l1, m, f.ago(6))
		s.labSave(t, l2, m, f.ago(6))
		s.assignmentSave(t, x.a1, m, f.ago(6))
		s.assignmentSave(t, a2, m, f.ago(6))
	}
	// Dina saved everything a month ago and nothing since.
	s.labSave(t, l1, x.dina, f.ago(30))
	s.labSave(t, l2, x.dina, f.ago(30))
	s.assignmentSave(t, x.a1, x.dina, f.ago(30))
	s.assignmentSave(t, a2, x.dina, f.ago(30))
	// Grades: two published columns and an unpublished one; chams drops 16
	// → 9 (the unpublished 15 is not read); the others 12 everywhere.
	x.c1, x.c2 = s.column(t, "Partiel 1", f.ago(20), true), s.column(t, "Partiel 2", f.ago(10), true)
	c3 := s.column(t, "Partiel 3", f.ago(5), false)
	for _, m := range []uuid.UUID{x.amina, x.badr, x.dina} {
		for _, c := range []uuid.UUID{x.c1, x.c2, c3} {
			s.grade(t, c, m, 12)
		}
	}
	s.grade(t, x.c1, x.chams, 16)
	s.grade(t, x.c2, x.chams, 9)
	s.grade(t, c3, x.chams, 15)
	return x
}

func TestRiskFlags(t *testing.T) {
	f := newFixture(t)
	w := f.world
	x := seedFlagged(t, f)
	// On by default: a class without a row is flagged at once.
	rec := f.do("GET", riskPath(x.class), "", w.ProfA)
	body := rec.Body.String()
	b := decode[riskBody](t, rec)
	if rec.Code != http.StatusOK || !b.Enabled || len(b.Members) != 4 || b.Rules != risk.Defaults() || rec.Header().Get("Cache-Control") != "no-store" ||
		f.count(t, `SELECT count(*) FROM class_risk`) != 0 {
		t.Fatalf("on: %d %s", rec.Code, body)
	}
	for m, want := range map[uuid.UUID][]string{x.amina: {"absences"}, x.badr: {"deadlines"}, x.chams: {"grades"}, x.dina: {"silence"}} {
		if got, _, _ := b.of(m); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v (%s)", m, got, want, body)
		}
	}
	// By member id, never by risk.
	if !slices.IsSortedFunc(b.Members, func(p, q struct {
		MemberID uuid.UUID     `json:"member_id"`
		Flags    []flagBody    `json:"flags"`
		Snoozed  []risk.Snooze `json:"snoozed"`
	}) int {
		return strings.Compare(p.MemberID.String(), q.MemberID.String())
	}) {
		t.Error("members not in member id order")
	}
	for _, leak := range []string{x.removed.String(), x.pending.String(), "score", "rank"} {
		if strings.Contains(body, leak) {
			t.Errorf("the response holds %q: %s", leak, body)
		}
	}
	// Absences: the count, the two sessions with their dates.
	a := b.flag(x.amina, "absences")
	if a == nil || !slices.Equal(a.Reasons, []string{"count"}) || a.Numbers["absent"] != 2 || a.Numbers["counted"] != 3 || len(a.Records) != 2 ||
		*a.Records[0].ID != x.s1 || !a.Records[0].At.Equal(f.ago(10)) || *a.Records[1].ID != x.s2 || a.Records[1].Kind != "session" {
		t.Errorf("absences: %+v", a)
	}
	// Deadlines: L1 and A1, oldest first, with titles; A2 extended, L2 late but saved.
	d := b.flag(x.badr, "deadlines")
	if d == nil || d.Numbers["missed"] != 2 || len(d.Records) != 2 || *d.Records[0].ID != x.l1 || d.Records[0].Kind != "lab" || d.Records[0].Title != "TP 1" ||
		*d.Records[1].ID != x.a1 || d.Records[1].Kind != "assignment" {
		t.Errorf("deadlines: %+v", d)
	}
	// Grades: the two published columns, 16 then 9.
	g := b.flag(x.chams, "grades")
	if g == nil || !slices.Equal(g.Reasons, []string{"drop"}) || g.Numbers["previous"] != 16 || g.Numbers["last"] != 9 || g.Numbers["pass_mark"] != 10 ||
		len(g.Records) != 2 || *g.Records[0].ID != x.c1 || *g.Records[1].ID != x.c2 || *g.Records[1].Value != 9 {
		t.Errorf("grades: %+v", g)
	}
	// Silence: a month without activity.
	sl := b.flag(x.dina, "silence")
	if sl == nil || sl.Numbers["since_days"] != 30 || sl.Records[0].Kind != "activity" || !sl.Records[0].At.Equal(f.ago(30)) {
		t.Errorf("silence: %+v", sl)
	}

	// A correction shows at once: amina's second absence excused (the open
	// session's absence still not counted).
	f.exec(t, `UPDATE attendance_records SET status = 'excused' WHERE session_id = $1 AND member_id = $2`, x.s2, x.amina)
	b = decode[riskBody](t, f.do("GET", riskPath(x.class), "", w.ProfA))
	if _, _, ok := b.of(x.amina); ok {
		t.Errorf("an excuse left amina flagged: %+v", b)
	}
	// A rule switched off flags nothing; a threshold change applies at once.
	rules := risk.Defaults()
	rules.Grades.On = false
	rules.Absences.Count = 1
	raw, _ := json.Marshal(rules)
	if rec := f.do("PUT", rulesPath(x.class), `{"rules":`+string(raw)+`}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	b = decode[riskBody](t, f.do("GET", riskPath(x.class), "", w.ProfA))
	if _, _, ok := b.of(x.chams); ok {
		t.Error("grades off still flags chams")
	}
	if got, _, _ := b.of(x.amina); !slices.Equal(got, []string{"absences"}) {
		t.Errorf("count 1: amina %v", got)
	}
	// Switched off: nothing computed.
	if rec := f.do("PUT", rulesPath(x.class), `{"enabled":false}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec = f.do("GET", riskPath(x.class), "", w.ProfA)
	if b := decode[riskBody](t, rec); b.Enabled || len(b.Members) != 0 || !strings.Contains(rec.Body.String(), `"members":[]`) {
		t.Errorf("off: %s", rec.Body)
	}
	// Back on: flagged again.
	if rec := f.do("PUT", rulesPath(x.class), `{"enabled":true}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if b := decode[riskBody](t, f.do("GET", riskPath(x.class), "", w.ProfA)); !b.Enabled || len(b.Members) == 0 {
		t.Errorf("on again: %+v", b)
	}
}

func TestRiskSnooze(t *testing.T) {
	f := newFixture(t)
	w := f.world
	x := seedFlagged(t, f)
	path := snoozePath(x.class, x.badr, "deadlines")
	audits := func(action string) int {
		return f.count(t, `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, x.class)
	}
	for _, c := range []struct{ body, code string }{
		{`{"note":5}`, "invalid_note"}, {`{"note":"` + strings.Repeat("é", 501) + `"}`, "invalid_note"}, {`{"until":"2030-01-01T00:00:00Z"}`, "bad_request"}, {``, "bad_request"},
	} {
		if rec := f.do("PUT", path, c.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("%q: %d %s, want 400 %s", c.body, rec.Code, rec.Body, c.code)
		}
	}
	for name, p := range map[string]string{
		"unknown rule":       snoozePath(x.class, x.badr, "mood"),
		"removed member":     snoozePath(x.class, x.removed, "deadlines"),
		"pending member":     snoozePath(x.class, x.pending, "deadlines"),
		"another class's id": snoozePath(x.class, uuid.New(), "deadlines"),
		"bad member id":      "/app/classes/" + x.class.String() + "/members/x/risk/deadlines/snooze",
	} {
		if rec := f.do("PUT", p, `{}`, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if audits("risk.snoozed") != 0 {
		t.Fatal("a refused snooze was audited")
	}
	const note = "Rendez-vous pris avec Badr le 12"
	rec := f.do("PUT", path, `{"note":"  `+note+`  "}`, w.ProfA)
	sn := decode[struct{ Snooze risk.Snooze }](t, rec)
	if rec.Code != http.StatusOK || sn.Snooze.Rule != "deadlines" || sn.Snooze.Note == nil || *sn.Snooze.Note != note ||
		!sn.Snooze.Until.Equal(f.clock.Add(risk.SnoozeFor)) {
		t.Fatalf("snooze: %d %s", rec.Code, rec.Body)
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'risk.snoozed' AND target_id = $1`, x.class).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(meta, "Rendez-vous") || !strings.Contains(meta, `"note": true`) || !strings.Contains(meta, x.badr.String()) || !strings.Contains(meta, `"rule": "deadlines"`) {
		t.Errorf("audit meta %s", meta)
	}
	// Hidden while snoozed; the snooze listed with its note.
	b := decode[riskBody](t, f.do("GET", riskPath(x.class), "", w.ProfA))
	flags, snoozed, ok := b.of(x.badr)
	if !ok || len(flags) != 0 || !slices.Equal(snoozed, []string{"deadlines"}) {
		t.Fatalf("snoozed: %v %v %v", ok, flags, snoozed)
	}
	// A renewal restarts the 14 days and replaces the note (none now).
	*f.clock = f.clock.Add(24 * time.Hour)
	rec = f.do("PUT", path, `{"note":"   "}`, w.ProfA)
	if sn := decode[struct{ Snooze risk.Snooze }](t, rec); rec.Code != http.StatusOK || sn.Snooze.Note != nil || !sn.Snooze.Until.Equal(f.clock.Add(risk.SnoozeFor)) {
		t.Fatalf("renew: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM member_flag_snoozes WHERE member_id = $1`, x.badr); n != 1 || audits("risk.snoozed") != 2 {
		t.Errorf("%d rows, %d audits", n, audits("risk.snoozed"))
	}
	// Back after the snooze ends, if still true.
	*f.clock = f.clock.Add(risk.SnoozeFor)
	b = decode[riskBody](t, f.do("GET", riskPath(x.class), "", w.ProfA))
	if flags, snoozed, _ := b.of(x.badr); !slices.Contains(flags, "deadlines") || len(snoozed) != 0 {
		t.Errorf("after the snooze: %v %v", flags, snoozed)
	}
	// An expired snooze cannot be lifted; a live one can, once.
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("expired lift: %d", rec.Code)
	}
	if rec := f.do("PUT", path, `{}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusNoContent || audits("risk.unsnoozed") != 1 {
		t.Errorf("lift: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusNotFound || audits("risk.unsnoozed") != 1 {
		t.Errorf("lift again: %d", rec.Code)
	}
	b = decode[riskBody](t, f.do("GET", riskPath(x.class), "", w.ProfA))
	if flags, _, _ := b.of(x.badr); !slices.Contains(flags, "deadlines") {
		t.Errorf("after the lift: %v", flags)
	}
	// Impersonation may not snooze; an archived class neither.
	w.EnsureImpersonation(t)
	if rec := f.do("PUT", path, `{}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/classes/"+x.class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, path, `{}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s: %d %s", m, rec.Code, rec.Body)
		}
	}
}

func TestRiskIsolation(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	x := seedFlagged(t, f)
	if rec := f.do("PUT", snoozePath(x.class, x.chams, "grades"), `{"note":"vu"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// A second professor of org A.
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
	leak := x.badr.String()
	cases := []authztest.IDORCase{
		{Name: "rules", Method: "GET", Path: rulesPath(x.class), Leak: `"enabled":true`},
		{Name: "save rules", Method: "PUT", Path: rulesPath(x.class), Body: `{"enabled":false}`},
		{Name: "flags", Method: "GET", Path: riskPath(x.class), Leak: leak},
		{Name: "snooze", Method: "PUT", Path: snoozePath(x.class, x.badr, "deadlines"), Body: `{}`, Leak: leak},
		{Name: "lift", Method: "DELETE", Path: snoozePath(x.class, x.chams, "grades")},
	}
	for _, c := range []struct {
		name string
		who  *http.Cookie
	}{
		{"another org's professor", w.ProfB}, {"another professor of the org", prof2}, {"the class's own student", x.student},
		{"a student of the org", w.StudentAC}, {"the admin", w.AdminC},
	} {
		t.Run(c.name, func(t *testing.T) { authztest.RunIDOR(t, f.h, c.who, cases) })
	}
	if n := f.count(t, `SELECT count(*) FROM member_flag_snoozes WHERE class_id = $1`, x.class); n != 1 {
		t.Errorf("%d snoozes after refused writes", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action LIKE 'risk.%' AND target_id = $1`, x.class); n != 1 {
		t.Errorf("%d audits after refused writes", n)
	}
	// The registry's access matrix on the five routes.
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	risk.New(f.api).Routes(reg)
	if n := authztest.CheckRegistry(t, mux, w, reg.Routes()); n != 5 {
		t.Errorf("checked %d routes, want 5", n)
	}
	for _, r := range reg.Routes() {
		if strings.Contains(r.Path, "/me/") || r.Access != authz.Professor {
			t.Errorf("%s: a student-facing route", r.Pattern())
		}
	}
}

// TestRiskDatabaseRules: the restrictive policies keep both tables the
// owner's, whatever the query: a student of the class and another
// professor of the org read nothing and write nothing.
func TestRiskDatabaseRules(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	x := seedFlagged(t, f)
	// A row (off then on again), so there is something to refuse.
	for _, body := range []string{`{"enabled":false}`, `{"enabled":true}`} {
		if rec := f.do("PUT", rulesPath(x.class), body, w.ProfA); rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
	}
	if rec := f.do("PUT", snoozePath(x.class, x.amina, "absences"), `{}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	var acct uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, x.amina).Scan(&acct); err != nil {
		t.Fatal(err)
	}
	q := dbq.New(f.owner)
	p2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@world-a.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range []db.Scope{
		{OrgID: w.A.Org.ID, AccountID: acct, Role: db.RoleStudent},
		{OrgID: w.A.Org.ID, AccountID: p2.ID, Role: db.RoleProfessor},
	} {
		err := db.InTx(ctx, f.api, sc, func(tx pgx.Tx) error {
			var n int
			if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM class_risk) + (SELECT count(*) FROM member_flag_snoozes)`).Scan(&n); err != nil || n != 0 {
				t.Errorf("%s reads %d rows (%v)", sc.Role, n, err)
			}
			for _, sql := range []string{
				`UPDATE class_risk SET enabled = false WHERE class_id = $1`,
				`UPDATE member_flag_snoozes SET until = now() WHERE class_id = $1`,
				`DELETE FROM member_flag_snoozes WHERE class_id = $1`,
			} {
				if tag, err := tx.Exec(ctx, sql, x.class); err != nil || tag.RowsAffected() != 0 {
					t.Errorf("%s: %s: %d rows %v", sc.Role, sql, tag.RowsAffected(), err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, sql := range []string{
			`INSERT INTO class_risk (class_id, org_id, rules, updated_by) VALUES ($1, $2, '{}', $3)`,
			`INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, snoozed_by) VALUES ($4, $1, $2, 'grades', now(), $3)`,
		} {
			err := db.InTx(ctx, f.api, sc, func(tx pgx.Tx) error {
				args := []any{x.class, w.A.Org.ID, sc.AccountID}
				if strings.Contains(sql, "$4") {
					args = append(args, x.badr)
				}
				_, err := tx.Exec(ctx, sql, args...)
				return err
			})
			if err == nil || !strings.Contains(err.Error(), "row-level security") {
				t.Errorf("%s inserted: %s: %v", sc.Role, sql, err)
			}
		}
	}
	// No DELETE grant on class_risk, even for the owner.
	err = db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM class_risk WHERE class_id = $1`, x.class)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("owner delete of class_risk: %v", err)
	}
	if n := f.count(t, `SELECT (SELECT count(*) FROM class_risk) + (SELECT count(*) FROM member_flag_snoozes)`); n != 2 {
		t.Errorf("%d rows left, want 2", n)
	}
	// The rule CHECK.
	if _, err := f.owner.Exec(ctx, `INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, snoozed_by) VALUES ($1, $2, $3, 'mood', now(), $4)`,
		x.badr, x.class, w.A.Org.ID, w.A.Professor.ID); err == nil {
		t.Error("an unknown rule was stored")
	}
}

// TestRiskReadTime300: GET /risk on a class of 300 active members with a
// term's records, timed; and the rule queries reach the record tables by
// their keys (no sequential scan of attendance_records, attempts,
// lab_submissions or assignment_submissions once the planner is told to
// avoid one: an index path exists for a class).
func TestRiskReadTime300(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class := f.newClass(t, w.ProfA)
	org, prof := w.A.Org.ID, w.A.Professor.ID
	for _, sql := range []string{
		`WITH a AS (INSERT INTO accounts (id, kind, org_id, email, display_name)
		   SELECT gen_random_uuid(), 'student', $1, 'perf-' || g || '@test', 'Étudiant ' || g FROM generate_series(1, 300) g RETURNING id)
		 INSERT INTO class_members (id, org_id, class_id, account_id, status, joined_at) SELECT gen_random_uuid(), $1, $2, a.id, 'active', now() - interval '90 days' FROM a WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		 SELECT gen_random_uuid(), $1, $2, 'closed', now() - (g || ' days')::interval, now() - (g || ' days')::interval + interval '2 hours', 10,
		   decode(repeat('ab', 32), 'hex'), $3, now() - (g || ' days')::interval + interval '2 hours' FROM generate_series(1, 30) g`,
		`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		 SELECT s.id, m.id, $2, $1, (ARRAY['present','present','present','late','absent','excused'])[1 + floor(random() * 6)::int], 'manual'
		 FROM attendance_sessions s, class_members m WHERE s.class_id = $2 AND m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, grades_published_at)
		 SELECT gen_random_uuid(), $1, $2, 'quiz', 'Quiz ' || g, 'closed', now() - interval '2 days' - (g || ' days')::interval, now() - (g || ' days')::interval, now() FROM generate_series(1, 10) g WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		 SELECT gen_random_uuid(), $1, $2, a.id, m.id, 1, now() - interval '20 days', now() - interval '19 days', 'scored', now() - interval '19 days', floor(random() * 21)
		 FROM assessments a, class_members m WHERE a.class_id = $2 AND a.kind = 'quiz' AND m.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
		 SELECT t.id, $1, g, gen_random_uuid(), 2, '{}' FROM attempts t, generate_series(0, 9) g WHERE t.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO labs (id, org_id, class_id, kind, title, closes_at, state) SELECT gen_random_uuid(), $1, $2, 'normal', 'TP ' || g, now() - (g || ' days')::interval, 'open' FROM generate_series(1, 6) g WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, g, 'Ex' FROM labs l, generate_series(0, 2) g WHERE l.class_id = $2 AND $3::uuid IS NOT NULL`,
		`INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev) SELECT gen_random_uuid(), $1, $2, e.lab_id, e.id, m.id, 1
		 FROM lab_exercises e, class_members m WHERE e.class_id = $2 AND m.class_id = $2 AND random() < 0.8 AND $3::uuid IS NOT NULL`,
		`WITH a AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at, grades_published_at)
		   SELECT gen_random_uuid(), $1, $2, 'manual', 'Devoir ' || g, 20, now() - (g || ' days')::interval, now() FROM generate_series(1, 6) g RETURNING id)
		 INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT a.id, $1, $2, 'open' FROM a WHERE $3::uuid IS NOT NULL`,
		`INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev) SELECT gen_random_uuid(), $1, $2, a.assessment_id, m.id, 1
		 FROM assignments a, class_members m WHERE a.class_id = $2 AND m.class_id = $2 AND random() < 0.8 AND $3::uuid IS NOT NULL`,
		`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) SELECT a.assessment_id, m.id, $1, $2, floor(random() * 21), $3
		 FROM assignments a, class_members m WHERE a.class_id = $2 AND m.class_id = $2`,
		`WITH s AS (INSERT INTO course_sections (id, course_id, owner_id, title, position) SELECT gen_random_uuid(), c.course_id, c.owner_id, 'Chapitre', 0 FROM classes c WHERE c.id = $2 RETURNING id, course_id, owner_id),
		   i AS (INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) SELECT gen_random_uuid(), s.course_id, s.owner_id, s.id, 'page', 'Page ' || g, g FROM s, generate_series(0, 39) g RETURNING id)
		 INSERT INTO item_progress (member_id, item_id, class_id, org_id) SELECT m.id, i.id, $2, $1 FROM i, class_members m WHERE m.class_id = $2 AND $3::uuid IS NOT NULL`,
	} {
		f.exec(t, sql, org, class, prof)
	}
	f.exec(t, `ANALYZE`)
	var times []time.Duration
	for range 7 {
		start := time.Now()
		rec := f.do("GET", riskPath(class), "", w.ProfA)
		times = append(times, time.Since(start))
		if b := decode[riskBody](t, rec); rec.Code != http.StatusOK || !b.Enabled || len(b.Members) == 0 {
			t.Fatalf("%d %d members", rec.Code, len(b.Members))
		}
	}
	slices.Sort(times)
	median := times[len(times)/2]
	t.Logf("GET /risk, 300 members (9000 records, 3000 attempts, ~4300 lab saves, ~1400 assignments, 1800 grades, 12000 items done): median %v, min %v, max %v",
		median, times[0], times[len(times)-1])
	if median > 2*time.Second {
		t.Errorf("median %v over 2 s", median)
	}

	// The plans, with sequential scans discouraged: a table without an
	// index path for the class would still be scanned.
	err := db.InTx(ctx, f.api, db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
			return err
		}
		for _, name := range []string{"RiskAttendance", "RiskActivity", "RiskSaves", "RiskExtensions"} {
			var plan strings.Builder
			rows, err := tx.Query(ctx, `EXPLAIN `+riskQuery(t, name), class, org)
			if err != nil {
				return err
			}
			for rows.Next() {
				var line string
				if err := rows.Scan(&line); err != nil {
					return err
				}
				plan.WriteString(line + "\n")
			}
			rows.Close()
			for _, tb := range []string{"attendance_records", "attempts", "lab_submissions", "assignment_submissions", "lab_extensions", "assignment_extensions"} {
				if strings.Contains(plan.String(), "Seq Scan on "+tb) {
					t.Errorf("%s scans %s:\n%s", name, tb, plan.String())
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// riskQuery is a named query of queries/risk.sql with its parameters as
// $1 (class) and $2 (org).
func riskQuery(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("../db/queries/risk.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(raw), "-- name: "+name+" ")
	if !ok {
		t.Fatalf("no query %s", name)
	}
	_, body, _ := strings.Cut(rest, "\n")
	body, _, _ = strings.Cut(body, ";")
	return strings.NewReplacer("@class_id", "$1", "@org_id", "$2").Replace(body)
}
