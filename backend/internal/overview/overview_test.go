package overview_test

// Tests of the class overview read (UX2-T01s, docs/specs/class-overview.md),
// against the database:
//   TestOverviewEmptyClass     a class with nothing: every part's empty state
//   TestOverviewCounts         the tab counts, drafts and materials
//   TestOverviewUnread         the chat's unread against the chat's own totals
//   TestOverviewNextSession    open before planned, past planned ignored, numbering, room
//   TestOverviewAttendance     the 8-session window, order, rates, late, excused, removed
//   TestOverviewUnderRate      under 70 %: the minimum, the boundary, risk's definition
//   TestOverviewGrading        to grade against the gradebook, the top column, the last quiz
//   TestOverviewTodo           order, caps, windows
//   TestOverviewJoin           the join card's fields
//   TestOverviewAccess         the callers matrix, collaborators, impersonation, archived
//   TestOverviewPrivacy        the field allow-list, no grades, no chat bodies, no emails
//   TestOverviewLargeClass     statements independent of the data, timing at 300 members
// The hours per type: hours_test.go.
// The join counter's tests are classes.TestJoinCodeUses.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/overview"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h       http.Handler
	owner   *pgxpool.Pool
	api     *pgxpool.Pool
	world   *authztest.World
	authn   *auth.Service
	counter *testdb.QueryCounter
	sem     uuid.UUID
	now     time.Time
	n       int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	counted, counter := testdb.Counting(t, api)
	f := &fixture{owner: owner, api: api, authn: authn, counter: counter, now: time.Now().UTC().Truncate(time.Second)}
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	overview.New(counted).WithClock(func() time.Time { return f.now }).Routes(reg)
	f.h = mux
	f.world = authztest.NewWorld(t, authn, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: f.world.A.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: f.world.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f.sem = sem.ID
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func (f *fixture) code8() string {
	f.n++
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	s := make([]byte, 8)
	for i, n := 0, f.n; i < 8; i, n = i+1, n/len(alphabet) {
		s[i] = alphabet[n%len(alphabet)]
	}
	return string(s)
}

// ago is the clock minus d hours.
func (f *fixture) ago(h float64) time.Time { return f.now.Add(-time.Duration(h * float64(time.Hour))) }

type course struct{ id, section uuid.UUID }

func (f *fixture) course(t *testing.T, owner uuid.UUID, title string) course {
	t.Helper()
	c := course{db.NewID(), db.NewID()}
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, $3, 'fr')`, c.id, owner, title)
	f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, 'Chapitre 1', 0)`, c.section, c.id, owner)
	return c
}

func (f *fixture) item(t *testing.T, owner uuid.UUID, c course, title string) {
	t.Helper()
	f.exec(t, `INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, url, position) VALUES ($1, $2, $3, $4, 'link', $5, 'https://example.test/x', 0)`,
		db.NewID(), c.id, owner, c.section, title)
}

// class makes a class of professor A in org A.
func (f *fixture) class(t *testing.T) (uuid.UUID, course) {
	t.Helper()
	return f.classOf(t, f.world.A.Org.ID, f.world.A.Professor.ID)
}

func (f *fixture) classOf(t *testing.T, org, owner uuid.UUID) (uuid.UUID, course) {
	t.Helper()
	crs := f.course(t, owner, "Cours")
	id := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code) VALUES ($1, $2, $3, $4, $5, 'L3 Algo', $6)`,
		id, org, crs.id, f.sem, owner, f.code8())
	return id, crs
}

// member adds a student of org A with the member status and returns the member.
func (f *fixture) member(t *testing.T, class uuid.UUID, name, status string) uuid.UUID {
	t.Helper()
	org := f.world.A.Org.ID
	acct, err := dbq.New(f.owner).CreateAccount(context.Background(), dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org,
		Email: uuid.NewString() + "@etu.test", DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	m, err := dbq.New(f.owner).CreateClassMember(context.Background(), dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class, AccountID: acct.ID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

func (f *fixture) accountOf(t *testing.T, member uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// session adds a session of the class: closed (opened at, two hours long),
// open, or planned (for at, ending two hours later).
func (f *fixture) session(t *testing.T, class uuid.UUID, status string, at time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	org, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	switch status {
	case "planned":
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
			VALUES ($1, $2, $3, 'planned', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, id, org, class, at, at.Add(2*time.Hour), prof)
	case "open":
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
			VALUES ($1, $2, $3, 'open', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, id, org, class, at, at.Add(2*time.Hour), prof)
	default:
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
			VALUES ($1, $2, $3, 'closed', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6, $5)`, id, org, class, at, at.Add(2*time.Hour), prof)
	}
	return id
}

func (f *fixture) record(t *testing.T, class, session, member uuid.UUID, status string) {
	t.Helper()
	f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, $5, 'manual')`,
		session, member, class, f.world.A.Org.ID, status)
}

// records writes one record per status letter (p, l, a, e) for the members, in order.
func (f *fixture) records(t *testing.T, class, session uuid.UUID, members []uuid.UUID, letters string) {
	t.Helper()
	names := map[rune]string{'p': "present", 'l': "late", 'a': "absent", 'e': "excused"}
	for i, l := range letters {
		if l != '-' {
			f.record(t, class, session, members[i], names[l])
		}
	}
}

func (f *fixture) get(class any, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, "GET", fmt.Sprintf("/app/classes/%v/overview", class), "", c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

// ok reads the class's overview as its owner.
func (f *fixture) ok(t *testing.T, class uuid.UUID) overview.Overview {
	t.Helper()
	rec := f.get(class, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body.String())
	}
	return decode[overview.Overview](t, rec)
}

func near(a *float64, want float64) bool { return a != nil && *a > want-0.0001 && *a < want+0.0001 }

func TestOverviewEmptyClass(t *testing.T) {
	f := newFixture(t)
	class, _ := f.class(t)
	rec := f.get(class, f.world.ProfA)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	o := decode[overview.Overview](t, rec)
	if (o.Counts != overview.Counts{}) {
		t.Errorf("counts %+v", o.Counts)
	}
	if o.NextSession != nil || o.Room != nil || o.KPIs.LastQuiz != nil || o.KPIs.ToGrade.Assessment != nil || o.KPIs.Attendance.Rate != nil {
		t.Errorf("empty parts are null: %+v", o)
	}
	if o.Attendance.Sessions == nil || len(o.Attendance.Sessions) != 0 || o.Attendance.UnderRate != 0 || o.Attendance.Threshold != 70 || o.Attendance.LateLast != 0 {
		t.Errorf("attendance %+v", o.Attendance)
	}
	if o.Todo == nil || len(o.Todo) != 0 || o.ReadOnly != "" {
		t.Errorf("todo %+v read_only %q", o.Todo, o.ReadOnly)
	}
	if !o.Join.Enabled || o.Join.AutoApprove || o.Join.Uses != 0 || len(o.Join.Code) != 8 || o.Join.CreatedAt.IsZero() {
		t.Errorf("join %+v", o.Join)
	}
	if d := o.ServerTime.Sub(f.now); d != 0 {
		t.Errorf("server_time %v is not the clock %v", o.ServerTime, f.now)
	}
	// The raw body has the empty lists as [] and the empty parts as null.
	var raw map[string]json.RawMessage
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	if string(raw["next_session"]) != "null" || string(raw["todo"]) != "[]" || string(raw["room"]) != "null" {
		t.Errorf("raw next_session %s todo %s room %s", raw["next_session"], raw["todo"], raw["room"])
	}
}

func TestOverviewCounts(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	class, crs := f.class(t)
	for i := range 3 {
		f.member(t, class, fmt.Sprintf("Actif %d", i), "active")
	}
	f.member(t, class, "En attente 1", "pending")
	f.member(t, class, "En attente 2", "pending")
	f.member(t, class, "Refusé", "rejected")
	f.member(t, class, "Retiré", "removed")
	for range 4 {
		f.item(t, f.world.A.Professor.ID, crs, "Support")
	}
	// Another class of the same course and a class of another course do not leak in.
	other, otherCourse := f.class(t)
	f.item(t, f.world.A.Professor.ID, otherCourse, "Autre support")
	f.member(t, other, "Ailleurs", "active")

	quiz := func(state string) {
		f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at) VALUES ($1, $2, $3, 'quiz', 'Quiz', $4, $5, $6)`,
			db.NewID(), a, class, state, nilIf(state == "draft", f.ago(48)), nilIf(state == "draft", f.ago(24)))
	}
	quiz("draft")
	quiz("draft")
	quiz("scheduled")
	asg := func(state string) {
		id := db.NewID()
		f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', 'Devoir', 20, $4)`, id, a, class, f.now.Add(240*time.Hour))
		f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, $4)`, id, a, class, state)
	}
	asg("draft")
	asg("open")
	// A plain manual column is not an assignment.
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', 'Colonne', 20, $4)`, db.NewID(), a, class, f.now)
	for _, st := range []string{"draft", "draft", "draft", "open", "closed"} {
		f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state, closed_at) VALUES ($1, $2, $3, 'normal', 'TP', $4::text, CASE WHEN $4::text = 'closed' THEN now() END)`, db.NewID(), a, class, st)
	}

	o := f.ok(t, class)
	want := overview.Counts{Students: 3, PendingRequests: 2, Materials: 4, Quizzes: 3, Assignments: 2, Labs: 5, Drafts: 2 + 1 + 3}
	if o.Counts != want {
		t.Errorf("counts %+v, want %+v", o.Counts, want)
	}
}

func nilIf(cond bool, t time.Time) *time.Time {
	if cond {
		return nil
	}
	return &t
}

// A channel's messages: sender, body; each in its own transaction order (UUIDv7).
func (f *fixture) channel(t *testing.T, class uuid.UUID, kind string, member *uuid.UUID) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $2, $3, $4, $5)`, id, f.world.A.Org.ID, class, kind, member)
	return id
}

func (f *fixture) say(t *testing.T, class, channel, sender uuid.UUID, body string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		id, f.world.A.Org.ID, class, channel, sender, uuid.NewString(), body)
	return id
}

func TestOverviewUnread(t *testing.T) {
	f := newFixture(t)
	a, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	class, _ := f.class(t)
	m1 := f.member(t, class, "Amina", "active")
	m2 := f.member(t, class, "Brahim", "active")
	removed := f.member(t, class, "Retirée", "removed")
	s1, s2, sRemoved := f.accountOf(t, m1), f.accountOf(t, m2), f.accountOf(t, removed)

	// The chat's own total for the class, for the owner.
	chatTotal := func() int {
		t.Helper()
		rows, err := dbq.New(f.owner).ChatUnreadByClass(context.Background(), dbq.ChatUnreadByClassParams{AccountID: prof, OrgID: a})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.ClassID == class {
				return min(int(r.Unread), 100)
			}
		}
		return 0
	}
	if o := f.ok(t, class); o.Counts.Unread != 0 {
		t.Errorf("no channel: %d", o.Counts.Unread)
	}

	cls := f.channel(t, class, "class", nil)
	dm1 := f.channel(t, class, "dm", &m1)
	dm2 := f.channel(t, class, "dm", &m2)
	dmRemoved := f.channel(t, class, "dm", &removed)
	f.say(t, class, cls, s1, "bonjour")
	read := f.say(t, class, cls, s2, "une question")
	f.say(t, class, cls, prof, "ma réponse")  // own: never unread
	f.say(t, class, dm1, s1, "en privé")      // a DM counts
	deleted := f.say(t, class, dm2, s2, "x")  // deleted: never unread
	f.say(t, class, dmRemoved, sRemoved, "y") // a removed member's DM is hidden
	f.exec(t, `UPDATE chat_messages SET body = '', deleted_at = now() WHERE id = $1`, deleted)
	if o := f.ok(t, class); o.Counts.Unread != 3 || o.Counts.Unread != chatTotal() {
		t.Errorf("unread %d, chat says %d, want 3", o.Counts.Unread, chatTotal())
	}

	// The read mark lowers it.
	f.exec(t, `INSERT INTO chat_reads (channel_id, account_id, org_id, class_id, last_read_id) VALUES ($1, $2, $3, $4, $5)`, cls, prof, a, class, read)
	if o := f.ok(t, class); o.Counts.Unread != 1 || o.Counts.Unread != chatTotal() {
		t.Errorf("after the mark: %d, chat says %d, want 1", o.Counts.Unread, chatTotal())
	}

	// A disabled account's DM is left out.
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, s1)
	if o := f.ok(t, class); o.Counts.Unread != 0 || chatTotal() != 0 {
		t.Errorf("a disabled student's DM: %d, chat says %d", o.Counts.Unread, chatTotal())
	}
	f.exec(t, `UPDATE accounts SET status = 'active' WHERE id = $1`, s1)

	// The cap: 120 more in one channel count 100, and the todo says so.
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		SELECT gen_random_uuid(), $1, $2, $3, $4, 'bulk' || g, 'm' FROM generate_series(1, 120) g`, a, class, dm1, s1)
	o := f.ok(t, class)
	if o.Counts.Unread != 100 || chatTotal() != 100 {
		t.Errorf("capped: %d, chat says %d", o.Counts.Unread, chatTotal())
	}
	var disc *overview.Item
	for i := range o.Todo {
		if o.Todo[i].Type == overview.ItemDiscussion {
			disc = &o.Todo[i]
		}
	}
	if disc == nil || disc.Count == nil || *disc.Count != 100 || disc.Title != nil {
		t.Errorf("discussion item %+v", disc)
	}
	// An archived class is still counted.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '30 days' WHERE id = $1`, class)
	if o := f.ok(t, class); o.Counts.Unread != 100 || o.ReadOnly != "class_archived" {
		t.Errorf("archived: unread %d read_only %q", o.Counts.Unread, o.ReadOnly)
	}
}

func TestOverviewNextSession(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	class, _ := f.class(t)
	f.exec(t, `UPDATE classes SET qr_step_seconds = 30 WHERE id = $1`, class)

	// A planned session that ended, planned by hand: never "next".
	f.session(t, class, "planned", f.ago(10))
	if o := f.ok(t, class); o.NextSession != nil {
		t.Errorf("a past planned session: %+v", o.NextSession)
	}

	// Three held sessions, then two planned ones: the earlier planned is next, number 4.
	for i := 3; i >= 1; i-- {
		f.session(t, class, "closed", f.ago(float64(i*24+40)))
	}
	late := f.session(t, class, "planned", f.now.Add(50*time.Hour))
	soon := f.session(t, class, "planned", f.now.Add(3*time.Hour))
	o := f.ok(t, class)
	ns := o.NextSession
	if ns == nil || ns.ID != soon || ns.Status != "planned" || ns.Number != 4 || ns.Minutes != 120 || ns.QRStepSeconds != 30 || ns.Materials != 0 {
		t.Fatalf("next %+v, want %v", ns, soon)
	}
	if !ns.StartsAt.Equal(f.now.Add(3*time.Hour)) || !ns.EndsAt.Equal(f.now.Add(5*time.Hour)) || ns.Room != nil || ns.Group != nil {
		t.Errorf("times %v %v room %v group %v", ns.StartsAt, ns.EndsAt, ns.Room, ns.Group)
	}

	// A planned session in progress by the clock (not ended) is still next.
	progress := f.session(t, class, "planned", f.ago(1))
	if ns := f.ok(t, class).NextSession; ns == nil || ns.ID != progress {
		t.Errorf("in progress: %+v", ns)
	}
	f.exec(t, `DELETE FROM attendance_sessions WHERE id = $1`, progress)

	// A generated session carries its slot's room and group; the class's room is
	// the most used current slot's.
	grp := db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', 'TD1')`, grp, a, class)
	slot := func(room string, activeTo *time.Time) uuid.UUID {
		id := db.NewID()
		f.exec(t, `INSERT INTO timetable_slots (id, org_id, class_id, group_id, weekday, starts_local, minutes, room, active_from, active_to)
			VALUES ($1, $2, $3, $4, 2, '08:30', 120, $5, '2025-09-01', $6)`, id, a, class, nil, room, activeTo)
		return id
	}
	yesterday := f.now.AddDate(0, 0, -2)
	s1, s2, s3, _ := slot("Amphi B", nil), slot("Amphi B", nil), slot("Salle 3", nil), slot("Salle 9", &yesterday)
	_, _ = s1, s2
	f.exec(t, `UPDATE attendance_sessions SET slot_id = $1, occurs_on = '2026-01-05', group_id = $3 WHERE id = $2`, s3, soon, grp)
	// (group_id's own foreign key needs the class_groups row, made above.)
	o = f.ok(t, class)
	ns = o.NextSession
	if ns == nil || ns.Room == nil || *ns.Room != "Salle 3" || ns.Group == nil || ns.Group.ID != grp || ns.Group.Name != "TD1" || ns.Group.Kind != "td" {
		t.Errorf("room and group: %+v", ns)
	}
	if o.Room == nil || *o.Room != "Amphi B" {
		t.Errorf("class room %v, want Amphi B (two current slots; Salle 9 ended)", o.Room)
	}

	// An open session comes first whatever the planned ones, numbered by its
	// opening among the held sessions.
	open := f.session(t, class, "open", f.ago(0.5))
	ns = f.ok(t, class).NextSession
	if ns == nil || ns.ID != open || ns.Status != "open" || ns.Number != 4 {
		t.Errorf("open session: %+v", ns)
	}
	// The planned one is numbered after the open one now.
	f.exec(t, `UPDATE attendance_sessions SET status = 'closed', closed_at = now() WHERE id = $1`, open)
	if ns := f.ok(t, class).NextSession; ns == nil || ns.ID != soon || ns.Number != 5 {
		t.Errorf("after the close: %+v", ns)
	}
	_ = late
}

// seedSessions makes n closed sessions of the class, the first the oldest,
// two days apart, ending ten hours before the clock; it returns them in order.
func (f *fixture) seedSessions(t *testing.T, class uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	var ids []uuid.UUID
	for i := range n {
		ids = append(ids, f.session(t, class, "closed", f.ago(float64(24*2*(n-i)+10))))
	}
	return ids
}

func TestOverviewAttendance(t *testing.T) {
	f := newFixture(t)
	class, _ := f.class(t)
	m := []uuid.UUID{f.member(t, class, "A", "active"), f.member(t, class, "B", "active"), f.member(t, class, "C", "active"), f.member(t, class, "D", "active")}
	gone := f.member(t, class, "Retiré", "removed")
	ids := f.seedSessions(t, class, 10)

	// Session i (0-based) records, per member A..D: p present, l late, a absent, e excused.
	letters := []string{"pppp", "pppl", "ppaa", "ppee", "pllp", "pppp", "aaaa", "ppll", "plaa", "ppal"}
	for i, id := range ids {
		f.records(t, class, id, m, letters[i])
		f.record(t, class, id, gone, "absent") // a removed member's record is not counted
	}
	// A record on an open and on a planned session is not in the chart.
	open := f.session(t, class, "open", f.ago(1))
	f.record(t, class, open, m[0], "absent")
	f.session(t, class, "planned", f.now.Add(time.Hour))

	o := f.ok(t, class)
	got := o.Attendance.Sessions
	if len(got) != 8 {
		t.Fatalf("%d sessions in the chart", len(got))
	}
	for i, s := range got {
		want := ids[i+2] // the oldest two fall out of the window
		if s.ID != want || s.Number != i+3 {
			t.Errorf("session %d: id %v number %d, want %v number %d", i, s.ID, s.Number, want, i+3)
		}
	}
	// Hand-computed: (present+late)/(present+late+absent) in %, one decimal.
	type counts struct{ p, l, a, e int }
	wantCounts := []counts{{2, 0, 2, 0}, {2, 0, 0, 2}, {2, 2, 0, 0}, {4, 0, 0, 0}, {0, 0, 4, 0}, {2, 2, 0, 0}, {1, 1, 2, 0}, {2, 1, 1, 0}}
	wantRates := []*float64{ptr(50), ptr(100), ptr(100), ptr(100), ptr(0), ptr(100), ptr(50), ptr(75)}
	for i, s := range got {
		w := wantCounts[i]
		if s.Present != w.p || s.Late != w.l || s.Absent != w.a || s.Excused != w.e {
			t.Errorf("S%d counts %d/%d/%d/%d, want %+v", s.Number, s.Present, s.Late, s.Absent, s.Excused, w)
		}
		if (wantRates[i] == nil) != (s.Rate == nil) || (s.Rate != nil && !near(s.Rate, *wantRates[i])) {
			t.Errorf("S%d rate %v, want %v", s.Number, deref(s.Rate), deref(wantRates[i]))
		}
	}
	if !got[0].At.Before(got[7].At) {
		t.Errorf("oldest first: %v .. %v", got[0].At, got[7].At)
	}
	// The last session (index 9): "ppal": 1 late.
	if o.Attendance.LateLast != 1 {
		t.Errorf("late_last %d, want 1", o.Attendance.LateLast)
	}
	// Pooled: present+late = 2+2+4+4+0+4+2+3 = 21, absent = 2+0+0+0+4+0+2+1 = 9: 21/30 = 70 %.
	if o.KPIs.Attendance.Sessions != 8 || !near(o.KPIs.Attendance.Rate, 70) {
		t.Errorf("mean %+v, want 8 sessions at 70", o.KPIs.Attendance)
	}

	// Fewer than 8: all of them; rates are null when only excused count.
	f2 := newFixture(t)
	c2, _ := f2.class(t)
	mm := f2.member(t, c2, "A", "active")
	ids2 := f2.seedSessions(t, c2, 3)
	f2.record(t, c2, ids2[0], mm, "excused")
	f2.record(t, c2, ids2[2], mm, "present")
	o2 := f2.ok(t, c2)
	if len(o2.Attendance.Sessions) != 3 || o2.Attendance.Sessions[0].Rate != nil || o2.Attendance.Sessions[1].Rate != nil || !near(o2.Attendance.Sessions[2].Rate, 100) {
		t.Errorf("short chart %+v", o2.Attendance.Sessions)
	}
	if o2.Attendance.Sessions[0].Number != 1 || o2.Attendance.Sessions[2].Number != 3 || o2.Attendance.LateLast != 0 {
		t.Errorf("short chart numbers %+v", o2.Attendance.Sessions)
	}
	if !near(o2.KPIs.Attendance.Rate, 100) || o2.KPIs.Attendance.Sessions != 3 {
		t.Errorf("short mean %+v", o2.KPIs.Attendance)
	}
}

func ptr(v float64) *float64 { return &v }

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestOverviewUnderRate(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	class, _ := f.class(t)
	names := []string{"A 100 %", "B 70 % exactly", "C 60 %", "D 50 % over 3", "E all excused", "F late counts", "G removed", "H disabled"}
	m := make([]uuid.UUID, len(names))
	for i, n := range names {
		status := "active"
		if n == "G removed" {
			status = "removed"
		}
		m[i] = f.member(t, class, n, status)
	}
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, f.accountOf(t, m[7]))
	ids := f.seedSessions(t, class, 10)
	plan := map[int]string{ // member -> one letter per session
		0: "pppppppppp",
		1: "pppppppaaa", // 7 of 10: exactly 70 %, not under
		2: "pppppp" + "aaaa",
		3: "paa-------", // 1 of 3: under 70 % but fewer than 4 counted
		4: "eeeeeeeeee",
		5: "llllllllll", // late is attended
		6: "aaaaaaaaaa", // removed
		7: "aaaaaaaaaa", // disabled account
	}
	names2 := map[byte]string{'p': "present", 'l': "late", 'a': "absent", 'e': "excused"}
	for mi, letters := range plan {
		for si := range letters {
			if letters[si] != '-' {
				f.record(t, class, ids[si], m[mi], names2[letters[si]])
			}
		}
	}
	// An open session's absences do not count.
	open := f.session(t, class, "open", f.ago(1))
	f.record(t, class, open, m[0], "absent")

	o := f.ok(t, class)
	if o.Attendance.UnderRate != 1 || o.Attendance.Threshold != 70 {
		t.Errorf("under %d, want 1 (C only)", o.Attendance.UnderRate)
	}

	// The same figure through the at-risk rule's own rate part (rate 70, count off).
	cl, err := dbq.New(f.owner).GetClass(context.Background(), dbq.GetClassParams{ID: class, OrgID: a, OwnerID: f.world.A.Professor.ID})
	if err != nil {
		t.Fatal(err)
	}
	facts, err := risk.LoadFacts(context.Background(), dbq.New(f.owner), cl, f.now)
	if err != nil {
		t.Fatal(err)
	}
	flagged := 0
	for _, mem := range facts.Members {
		if fl, ok := risk.Absences(risk.AbsencesRule{On: true, Count: 50, Rate: 70}, facts.Attendance[mem.ID]); ok && slices.Contains(fl.Reasons, "rate") {
			flagged++
		}
	}
	if flagged != o.Attendance.UnderRate {
		t.Errorf("risk's rate part flags %d members, overview %d", flagged, o.Attendance.UnderRate)
	}
}

// quiz makes a quiz of the class whose window ended hoursAgo hours ago (state closed), or open.
func (f *fixture) quiz(t *testing.T, class uuid.UUID, title, state string, closedHoursAgo float64) uuid.UUID {
	t.Helper()
	id := db.NewID()
	opens, closes := f.ago(closedHoursAgo+48), f.ago(closedHoursAgo)
	if state == "scheduled" { // open now
		closes = f.now.Add(24 * time.Hour)
	}
	var publishedAt *time.Time
	if state != "draft" {
		publishedAt = &opens
	}
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, published_at, max_points)
		VALUES ($1, $2, $3, 'quiz', $4, $5, $6, $7, $8, 20)`, id, f.world.A.Org.ID, class, title, state, opens, closes, publishedAt)
	return id
}

func (f *fixture) attempt(t *testing.T, class, quiz, member uuid.UUID, no int, state string, score, total float64) {
	t.Helper()
	id := db.NewID()
	start := f.ago(60)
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
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, f.world.A.Org.ID, class, quiz, member, no, start, start.Add(time.Hour), state, submitted, sc)
	f.exec(t, `INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot) VALUES ($1, $2, 0, $3, $4, '{}')`, id, f.world.A.Org.ID, db.NewID(), total)
}

func (f *fixture) assignment(t *testing.T, class uuid.UUID, title string, closes time.Time, state string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	a := f.world.A.Org.ID
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', $4, 20, $5)`, id, a, class, title, closes)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, $4)`, id, a, class, state)
	return id
}

func (f *fixture) submit(t *testing.T, class, asg, member uuid.UUID) {
	t.Helper()
	f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev) VALUES ($1, $2, $3, $4, $5, 1)`, db.NewID(), f.world.A.Org.ID, class, asg, member)
}

func (f *fixture) grade(t *testing.T, class, col, member uuid.UUID, value float64) {
	t.Helper()
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		col, member, f.world.A.Org.ID, class, value, f.world.A.Professor.ID)
}

func (f *fixture) excuse(t *testing.T, class, col, member uuid.UUID) {
	t.Helper()
	f.exec(t, `INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, excused, reason, updated_by) VALUES ($1, $2, $3, $4, true, 'absent', $5)`,
		col, member, f.world.A.Org.ID, class, f.world.A.Professor.ID)
}

// bookToGrade is the gradebook's own count of copies to grade.
func (f *fixture) bookToGrade(t *testing.T, class uuid.UUID) (total int, byTitle map[string]int) {
	t.Helper()
	cl, err := dbq.New(f.owner).GetClass(context.Background(), dbq.GetClassParams{ID: class, OrgID: f.world.A.Org.ID, OwnerID: f.world.A.Professor.ID})
	if err != nil {
		t.Fatal(err)
	}
	book, err := grading.LoadBook(context.Background(), dbq.New(f.owner), cl, f.now)
	if err != nil {
		t.Fatal(err)
	}
	byTitle = map[string]int{}
	for _, c := range book.Columns {
		total += c.ToGrade
		byTitle[c.Title] = c.ToGrade
	}
	return total, byTitle
}

func TestOverviewGrading(t *testing.T) {
	f := newFixture(t)
	class, _ := f.class(t)
	ms := make([]uuid.UUID, 6)
	for i := range ms {
		ms[i] = f.member(t, class, fmt.Sprintf("Etudiant %d", i), "active")
	}
	removed := f.member(t, class, "Retiré", "removed")
	future := f.now.Add(10 * 24 * time.Hour)

	// Devoir 1: three submissions, one graded, one excused -> 1 to grade (the removed member's does not count).
	d1 := f.assignment(t, class, "Devoir 1", future, "open")
	f.submit(t, class, d1, ms[0])
	f.submit(t, class, d1, ms[1])
	f.submit(t, class, d1, ms[2])
	f.submit(t, class, d1, removed)
	f.grade(t, class, d1, ms[1], 14)
	f.excuse(t, class, d1, ms[2])
	// Devoir 2: four copies waiting; the winner. A member who did not submit is not a copy.
	d2 := f.assignment(t, class, "Devoir 2", future, "open")
	for _, i := range []int{0, 1, 2, 3} {
		f.submit(t, class, d2, ms[i])
	}
	// A draft assignment is not in the gradebook as a column of copies... it has none.
	f.assignment(t, class, "Devoir brouillon", future, "draft")

	// Quizzes: Quiz 1 closed 100 h ago, Quiz 2 closed 30 h ago (the last), Quiz 3 open, Quiz 4 draft.
	q1 := f.quiz(t, class, "Quiz 1", "closed", 100)
	q2 := f.quiz(t, class, "Quiz 2", "closed", 30)
	q3 := f.quiz(t, class, "Quiz 3", "scheduled", 0)
	f.quiz(t, class, "Quiz 4", "draft", 0)
	// Quiz 2 on 20: ms0 12/20 -> 12; ms1 5/10 -> 10 (two attempts: best policy keeps 12); ms2 handed in, waiting for an essay grade;
	// ms3 scored 16/20 -> 16; ms4 in progress (not handed in, not graded); ms5 nothing.
	f.attempt(t, class, q2, ms[0], 1, "scored", 12, 20)
	f.attempt(t, class, q2, ms[1], 1, "scored", 5, 10)
	f.attempt(t, class, q2, ms[1], 2, "scored", 12, 20)
	f.attempt(t, class, q2, ms[2], 1, "grading", 0, 20)
	f.attempt(t, class, q2, ms[3], 1, "scored", 16, 20)
	f.attempt(t, class, q2, ms[4], 1, "in_progress", 0, 20)
	f.attempt(t, class, q2, removed, 1, "scored", 20, 20) // not an active member
	// Quiz 1: one grading attempt (1 to grade), nobody scored.
	f.attempt(t, class, q1, ms[5], 1, "grading", 0, 20)
	// Quiz 3 (open): one grading attempt, counted to grade like the gradebook does.
	f.attempt(t, class, q3, ms[0], 1, "grading", 0, 20)

	o := f.ok(t, class)
	total, byTitle := f.bookToGrade(t, class)
	// By hand: Devoir 1: 1 (ms0); Devoir 2: 4; Quiz 1: 1; Quiz 2: 1 (ms2); Quiz 3: 1 = 8.
	if total != 8 || byTitle["Devoir 1"] != 1 || byTitle["Devoir 2"] != 4 || byTitle["Quiz 2"] != 1 {
		t.Fatalf("the gradebook's own counts %d %v, want 8 (hand-computed)", total, byTitle)
	}
	if o.Counts.ToGrade != total || o.KPIs.ToGrade.Count != total {
		t.Errorf("to grade %d / %d, gradebook %d", o.Counts.ToGrade, o.KPIs.ToGrade.Count, total)
	}
	top := o.KPIs.ToGrade.Assessment
	if top == nil || top.ID != d2 || top.Title != "Devoir 2" || top.Kind != "assignment" || top.Count != 4 {
		t.Errorf("top column %+v", top)
	}

	// The last quiz is Quiz 2: scores 12, 12 (best of two), 16 -> mean 13.3333; handed in: ms0, ms1, ms2, ms3 = 4 of 6 active.
	lq := o.KPIs.LastQuiz
	if lq == nil || lq.ID != q2 || lq.Title != "Quiz 2" || !near(lq.Mean, 40.0/3.0) || lq.Submitted != 4 || lq.Enrolled != 6 || !lq.ClosesAt.Equal(f.ago(30)) {
		t.Errorf("last quiz %+v", lq)
	}

	// A closed quiz nobody was graded in: mean null, still the last one.
	f2 := newFixture(t)
	c2, _ := f2.class(t)
	mm := f2.member(t, c2, "A", "active")
	qq := f2.quiz(t, c2, "Quiz seul", "closed", 5)
	f2.attempt(t, c2, qq, mm, 1, "grading", 0, 20)
	o2 := f2.ok(t, c2)
	if l := o2.KPIs.LastQuiz; l == nil || l.Mean != nil || l.Submitted != 1 || l.Enrolled != 1 {
		t.Errorf("quiz with nothing graded: %+v", l)
	}
	if o2.KPIs.ToGrade.Assessment == nil || o2.KPIs.ToGrade.Assessment.Kind != "quiz" || o2.KPIs.ToGrade.Count != 1 {
		t.Errorf("quiz to grade %+v", o2.KPIs.ToGrade)
	}
}

func TestOverviewTodo(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	class, _ := f.class(t)
	active := make([]uuid.UUID, 4)
	for i := range active {
		active[i] = f.member(t, class, fmt.Sprintf("Actif %d", i), "active")
	}
	// Four pending requests, joined at different times: the three oldest are named.
	var pend []uuid.UUID
	for i := range 4 {
		m := f.member(t, class, fmt.Sprintf("Demande %d", i), "pending")
		f.exec(t, `UPDATE class_members SET joined_at = $2 WHERE id = $1`, m, f.ago(float64(100-i)))
		pend = append(pend, m)
	}
	// Assignments: three closing within 7 days (two shown, soonest first); one in 8 days;
	// one already closed; one draft; one not opened yet.
	in := func(h float64) time.Time { return f.now.Add(time.Duration(h * float64(time.Hour))) }
	c3 := f.assignment(t, class, "Ferme dans 3 j", in(72), "open")
	c1 := f.assignment(t, class, "Ferme dans 1 j", in(24), "open")
	f.assignment(t, class, "Ferme dans 5 j", in(120), "open")
	f.assignment(t, class, "Ferme dans 8 j", in(8*24), "open")
	f.assignment(t, class, "Fermé", in(-1), "open")
	f.assignment(t, class, "Brouillon", in(10), "draft")
	notYet := f.assignment(t, class, "Pas encore ouvert", in(30), "open")
	f.exec(t, `UPDATE assignments SET opens_at = $2 WHERE assessment_id = $1`, notYet, in(2))
	f.submit(t, class, c1, active[0])
	f.submit(t, class, c1, active[1])
	f.submit(t, class, c3, active[2])
	// Labs: three drafts, the two latest touched shown; an open one is not.
	for i, title := range []string{"TP 1", "TP 2", "TP 3"} {
		f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state, updated_at) VALUES ($1, $2, $3, 'normal', $4, 'draft', $5)`, db.NewID(), a, class, title, f.ago(float64(10-i)))
	}
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', 'TP ouvert', 'open')`, db.NewID(), a, class)
	// Unread.
	ch := f.channel(t, class, "class", nil)
	f.say(t, class, ch, f.accountOf(t, active[0]), "question")

	o := f.ok(t, class)
	var types []string
	for _, it := range o.Todo {
		types = append(types, it.Type)
	}
	want := []string{"join_requests", "assignment_closing", "assignment_closing", "discussion", "draft_lab", "draft_lab"}
	if !slices.Equal(types, want) || len(o.Todo) > 6 {
		t.Fatalf("todo types %v, want %v", types, want)
	}
	j := o.Todo[0]
	if j.Count == nil || *j.Count != 4 || j.Code == nil || *j.Code != o.Join.Code || len(j.Requesters) != 3 {
		t.Fatalf("join item %+v", j)
	}
	for i, r := range j.Requesters {
		if r.MemberID != pend[i] || r.Name != fmt.Sprintf("Demande %d", i) {
			t.Errorf("requester %d: %+v, want the oldest first", i, r)
		}
	}
	x, y := o.Todo[1], o.Todo[2]
	if x.ID == nil || *x.ID != c1 || *x.Title != "Ferme dans 1 j" || *x.Submitted != 2 || *x.Enrolled != 4 || !x.ClosesAt.Equal(in(24)) {
		t.Errorf("closing item %+v", x)
	}
	if y.ID == nil || *y.ID != c3 || *y.Submitted != 1 {
		t.Errorf("second closing item %+v", y)
	}
	if d := o.Todo[3]; d.Count == nil || *d.Count != 1 {
		t.Errorf("discussion %+v", d)
	}
	if l1, l2 := o.Todo[4], o.Todo[5]; *l1.Title != "TP 3" || *l2.Title != "TP 2" {
		t.Errorf("draft labs %q %q, want TP 3 then TP 2 (latest touched)", *l1.Title, *l2.Title)
	}
	// The wire form: fields of other types are absent, not null.
	var raw struct{ Todo []map[string]any }
	if err := json.Unmarshal(f.get(class, f.world.ProfA).Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw.Todo[3]["title"]; has {
		t.Errorf("the discussion item names a title: %v", raw.Todo[3])
	}
	if _, has := raw.Todo[0]["closes_at"]; has {
		t.Errorf("the join item has a deadline: %v", raw.Todo[0])
	}
}

func TestOverviewJoin(t *testing.T) {
	f := newFixture(t)
	class, _ := f.class(t)
	made := f.ago(24 * 20)
	f.exec(t, `UPDATE classes SET join_enabled = false, join_auto_approve = true, join_code_created_at = $2, join_code_uses = 51 WHERE id = $1`, class, made)
	var code string
	if err := f.owner.QueryRow(context.Background(), `SELECT join_code FROM classes WHERE id = $1`, class).Scan(&code); err != nil {
		t.Fatal(err)
	}
	j := f.ok(t, class).Join
	if j.Code != code || j.Enabled || !j.AutoApprove || j.Uses != 51 || !j.CreatedAt.Equal(made) {
		t.Errorf("join %+v", j)
	}
}

func TestOverviewAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, crs := f.class(t)
	f.member(t, class, "Etudiant", "active")
	path := fmt.Sprintf("/app/classes/%s/overview", class)

	// Another professor of the same org, with a read collaboration on the
	// class's course, and a professor of another org.
	ctx := context.Background()
	p2, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "prof2@world-a.test", DisplayName: "Prof Two"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbq.New(f.owner).AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: p2.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, p2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	prof2 := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	f.exec(t, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, 'edit', $2)`, crs.id, w.A.Professor.ID, p2.ID)

	for _, tc := range []struct {
		name string
		c    *http.Cookie
		want int
	}{
		{"anonymous", nil, 401},
		{"owner", w.ProfA, 200},
		{"owner impersonated by the admin", w.ImpersonatingA, 200},
		{"another professor of the org (with a course collaboration)", prof2, 404},
		{"a professor of another org", w.ProfB, 404},
		{"a student of the class's org", w.StudentAC, 403},
		{"the platform admin", w.AdminC, 403},
	} {
		rec := authztest.Request(f.h, "GET", path, "", tc.c)
		if rec.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
		if tc.want != 200 && strings.Contains(rec.Body.String(), "L3 Algo") {
			t.Errorf("%s: the response leaks the class", tc.name)
		}
	}
	authztest.RunIDOR(t, f.h, w.ProfB, []authztest.IDORCase{{Name: "another org, the class", Method: "GET", Path: path, Leak: "L3 Algo"}})
	// Unknown and malformed ids.
	for _, id := range []string{uuid.NewString(), "not-a-uuid"} {
		if rec := f.get(id, w.ProfA); rec.Code != 404 {
			t.Errorf("class %q: %d", id, rec.Code)
		}
	}
	// Writes are not routes.
	if rec := authztest.Request(f.h, "POST", path, "{}", w.ProfA); rec.Code != 405 && rec.Code != 404 {
		t.Errorf("POST: %d", rec.Code)
	}
	// The impersonated read is the owner's answer.
	imp := decode[overview.Overview](t, authztest.Request(f.h, "GET", path, "", w.ImpersonatingA))
	if imp.Counts.Students != 1 {
		t.Errorf("impersonated read: %+v", imp.Counts)
	}

	// An archived class is read, flagged read-only; an archived org too.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '30 days' WHERE id = $1`, class)
	if o := f.ok(t, class); o.ReadOnly != "class_archived" || o.Counts.Students != 1 {
		t.Errorf("archived class: %q %+v", o.ReadOnly, o.Counts)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, class)

	// The routes (the overview and the classes summary) are the professor's, for the registry checks.
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	overview.New(f.api).Routes(reg)
	if n := authztest.CheckRegistry(t, mux, w, reg.Routes()); n != 2 {
		t.Errorf("checked %d routes, want 2", n)
	}
}

// Everything the response may carry: no grade, no student identity beyond the
// pending requesters' names, no chat text.
func TestOverviewPrivacy(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	class, _ := f.class(t)
	m := f.member(t, class, "Amina SECRETNAME", "active")
	pending := f.member(t, class, "Yassine Demande", "pending")
	_ = pending
	acct := f.accountOf(t, m)
	f.exec(t, `UPDATE class_members SET professor_note = 'SECRETNOTE' WHERE id = $1`, m)
	ids := f.seedSessions(t, class, 2)
	f.record(t, class, ids[0], m, "absent")
	asg := f.assignment(t, class, "Devoir", f.now.Add(24*time.Hour), "open")
	f.submit(t, class, asg, m)
	other := f.assignment(t, class, "Devoir noté", f.now.Add(48*time.Hour), "open")
	f.grade(t, class, other, m, 17.25)
	q := f.quiz(t, class, "Quiz", "closed", 5)
	f.attempt(t, class, q, m, 1, "scored", 18, 20)
	ch := f.channel(t, class, "class", nil)
	f.say(t, class, ch, acct, "PRIVATEBODY une question")
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', 'TP brouillon', 'draft')`, db.NewID(), a, class)

	rec := f.get(class, f.world.ProfA)
	body := rec.Body.String()
	var email string
	if err := f.owner.QueryRow(context.Background(), `SELECT email FROM accounts WHERE id = $1`, acct).Scan(&email); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"SECRETNAME", "SECRETNOTE", "PRIVATEBODY", email, "17.25", "Amina"} {
		if strings.Contains(body, leak) {
			t.Errorf("the response holds %q: %s", leak, body)
		}
	}
	if !strings.Contains(body, "Yassine Demande") {
		t.Errorf("the pending requester is not named: %s", body)
	}
	allowed := map[string]bool{}
	for _, k := range strings.Fields(`server_time read_only room counts next_session kpis attendance todo join
		unread students pending_requests to_grade materials quizzes assignments labs drafts
		id status number starts_at ends_at minutes group qr_step_seconds name kind
		rate sessions count assessment title mean submitted enrolled closes_at
		at present late absent excused late_last under_rate threshold
		type requesters code member_id updated_at
		enabled auto_approve created_at uses last_quiz
		hours allocated_minutes done_minutes remaining_minutes over_minutes to_verify to_verify_minutes cancelled`) {
		allowed[k] = true
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				if !allowed[k] {
					t.Errorf("unexpected field %s.%s", path, k)
				}
				walk(path+"."+k, c)
			}
		case []any:
			for _, c := range x {
				walk(path+"[]", c)
			}
		}
	}
	var raw any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	walk("", raw)
}

func TestOverviewLargeClass(t *testing.T) {
	f := newFixture(t)
	a, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	class, crs := f.class(t)
	// The same parts present at both sizes: a few of each thing.
	small := f.member(t, class, "Amina", "active")
	f.member(t, class, "En attente", "pending")
	ids := f.seedSessions(t, class, 3)
	f.record(t, class, ids[0], small, "present")
	f.session(t, class, "planned", f.now.Add(time.Hour))
	d := f.assignment(t, class, "Devoir", f.now.Add(24*time.Hour), "open")
	f.submit(t, class, d, small)
	q := f.quiz(t, class, "Quiz", "closed", 5)
	f.attempt(t, class, q, small, 1, "scored", 10, 20)
	f.item(t, prof, crs, "Support")
	ch := f.channel(t, class, "class", nil)
	f.say(t, class, ch, f.accountOf(t, small), "question")
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', 'TP', 'draft')`, db.NewID(), a, class)

	statements := func() int64 {
		before := f.counter.Count()
		if rec := f.get(class, f.world.ProfA); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return f.counter.Count() - before
	}
	few := statements()

	for _, sql := range []string{
		`INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, 'big' || g || '@univ.test', 'Big ' || g FROM generate_series(1, 300) g WHERE $2::uuid IS NOT NULL`,
		`INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE 'Big %'`,
		// 30 more closed sessions, a record for every member in each, mostly present.
		`INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		   SELECT gen_random_uuid(), $1, $2, 'closed', now() - make_interval(hours => 200 + g), now() - make_interval(hours => 198 + g), 10, decode(repeat('ab', 32), 'hex'), $3, now() - make_interval(hours => 198 + g)
		   FROM generate_series(1, 30) g`,
		`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		   SELECT s.id, m.id, m.class_id, m.org_id, (ARRAY['present','present','present','late','absent','excused'])[1 + ((hashtext(s.id::text || m.id::text) & 2147483647) % 6)], 'manual'
		   FROM attendance_sessions s JOIN class_members m ON m.class_id = s.class_id WHERE s.class_id = $2 AND s.status = 'closed' AND $1::uuid IS NOT NULL AND m.status = 'active'
		   ON CONFLICT DO NOTHING`,
		// 12 assignments with a submission from each member, a quiz attempt each, 200 messages.
		`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) SELECT gen_random_uuid(), $1, $2, 'manual', 'Devoir ' || g, 20, now() + interval '30 days' FROM generate_series(1, 12) g`,
		`INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT id, org_id, class_id, 'open' FROM assessments WHERE class_id = $2 AND kind = 'manual' AND title LIKE 'Devoir %' AND title <> 'Devoir' AND $1::uuid IS NOT NULL`,
		`INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev)
		   SELECT gen_random_uuid(), $1, $2, a.id, m.id, 1 FROM assessments a, class_members m WHERE a.class_id = $2 AND a.title LIKE 'Devoir %' AND a.title <> 'Devoir' AND m.class_id = $2 AND m.status = 'active' AND m.account_id IN (SELECT id FROM accounts WHERE display_name LIKE 'Big %')`,
		`INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		   SELECT gen_random_uuid(), $1, $2, (SELECT id FROM chat_channels WHERE class_id = $2 AND kind = 'class'), m.account_id, 'big' || m.id, 'salut' FROM class_members m WHERE m.class_id = $2 AND m.status = 'active'`,
	} {
		args := []any{a, class}
		if strings.Contains(sql, "$3") {
			args = append(args, prof)
		}
		f.exec(t, sql, args...)
	}
	f.exec(t, `ANALYZE`)

	many := statements()
	if many != few {
		t.Errorf("statements: %d on a small class, %d on 300 members", few, many)
	}
	var times []time.Duration
	for range 7 {
		start := time.Now()
		rec := f.get(class, f.world.ProfA)
		times = append(times, time.Since(start))
		if o := decode[overview.Overview](t, rec); rec.Code != 200 || o.Counts.Students < 300 || len(o.Attendance.Sessions) != 8 || o.Counts.Unread != 100 {
			t.Fatalf("%d students %d, sessions %d, unread %d", rec.Code, o.Counts.Students, len(o.Attendance.Sessions), o.Counts.Unread)
		}
	}
	slices.Sort(times)
	t.Logf("GET overview, 301 members, 33 closed sessions (9900 records), 13 assignments (3600 submissions), %d statements: median %v, min %v, max %v",
		many, times[len(times)/2], times[0], times[len(times)-1])
	if times[len(times)/2] > time.Second {
		t.Errorf("median %v over 1 s", times[len(times)/2])
	}
}
