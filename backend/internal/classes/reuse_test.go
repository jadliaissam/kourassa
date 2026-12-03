package classes_test

// Tests of reusing an archived class (UX12-T03s, docs/specs/classes.md
// "Reuse"):
//   TestReuse        what is copied and what is not, overrides, archived only, codes, audit
//   TestReuseAccess  callers, other professors and orgs, impersonation
//   TestReuseAtomic  a failure in the copy creates nothing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

func decodeView(b []byte) classes.View {
	var o one
	_ = json.Unmarshal(b, &o)
	return o.Class
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return n
}

// archivedSource makes professor A's class with settings, structure and
// student data, then archives it.
func (f fixture) archivedSource(t *testing.T) (classes.View, uuid.UUID) {
	t.Helper()
	w := f.world
	org, prof := w.A.Org.ID, w.A.Professor.ID
	course := f.course(t, w.ProfA, "Algo")
	c := f.create(t, w.ProfA, body("L3 Info 2025", course, f.semA,
		`,"join_auto_approve":true,"default_session_minutes":90,"qr_step_seconds":30,"grade_release":"auto","allocated_td_minutes":1200`))
	id := c.ID
	f.exec(t, `UPDATE classes SET email_grades = true, email_absence = true, absence_limit = 4, chat_class_enabled = true, chat_dm_enabled = true,
		ai_language = 'ar', attendance_auto_open = true, notify_on_release = false, ai_org_key_enabled = true,
		grading_config = '{"scale": 20, "pass_mark": 12, "rattrapage_rule": "best_of_two", "final_rounding": 0.5}',
		late_penalty_unit = 'points', late_penalty_amount = 1, late_penalty_period = 'day', late_penalty_cap = 5,
		join_code_uses = 7 WHERE id = $1`, id)
	// Structure: groups, grade categories, engagement settings, the AI instructions.
	for _, g := range [][2]string{{"td", "TD1"}, {"td", "TD2"}, {"tp", "TP1"}} {
		f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, db.NewID(), org, id, g[0], g[1])
	}
	f.exec(t, `INSERT INTO grade_categories (id, org_id, class_id, name, weight, position, drop_lowest) VALUES ($1, $2, $3, 'Examens', 60, 0, 0), ($4, $2, $3, 'Quiz', 40, 1, 1)`,
		db.NewID(), org, id, db.NewID())
	f.exec(t, `INSERT INTO class_engagement (class_id, org_id, enabled, leaderboard, rules, updated_by) VALUES ($1, $2, true, true, '{"attendance.present": 3}', $3)`, id, org, prof)
	f.exec(t, `INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, false, '{"absences": {"on": true, "count": 4}}', $3)`, id, org, prof)
	f.exec(t, `INSERT INTO class_ai_prompts (class_id, owner_id, prompt) VALUES ($1, $2, 'Corrige en arabe classique.')`, id, prof)
	// Student data: a member in a group, a session, an assessment with a grade, a chat channel, a timetable slot.
	acct := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'Amina')`, acct, org, uuid.NewString()+"@etu.test")
	member := db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, id, acct)
	f.exec(t, `INSERT INTO member_groups (member_id, group_id, org_id, class_id, kind) SELECT $1, g.id, g.org_id, g.class_id, g.kind FROM class_groups g WHERE g.class_id = $2 AND g.name = 'TD1'`, member, id)
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		VALUES ($1, $2, $3, 'closed', now() - interval '3 hours', now() - interval '1 hour', 10, decode(repeat('ab', 32), 'hex'), $4, now() - interval '1 hour')`, db.NewID(), org, id, prof)
	col := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', 'Devoir', 20, now())`, col, org, id)
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 15, $5)`, col, member, org, id, prof)
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES ($1, $2, $3, 'class')`, db.NewID(), org, id)
	f.exec(t, `INSERT INTO timetable_slots (id, org_id, class_id, weekday, starts_local, minutes, room, active_from) VALUES ($1, $2, $3, 2, '08:30', 120, 'RC3', '2025-09-01')`, db.NewID(), org, id)

	if rec := f.do("POST", fmt.Sprintf("/app/classes/%s/archive", id), "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d %s", rec.Code, rec.Body)
	}
	return c, course
}

func (f fixture) reuse(id uuid.UUID, b string, c *http.Cookie) (int, string, classes.View) {
	rec := f.do("POST", fmt.Sprintf("/app/classes/%s/reuse", id), b, c)
	var v classes.View
	if rec.Code == http.StatusCreated {
		v = decodeView(rec.Body.Bytes())
	}
	return rec.Code, errCode(rec), v
}

func TestReuse(t *testing.T) {
	f := newFixture(t)
	w := f.world
	org := w.A.Org.ID

	// An active class is not reused.
	live := f.create(t, w.ProfA, body("Active", f.course(t, w.ProfA, "Autre"), f.semA, ""))
	if code, ec, _ := f.reuse(live.ID, `{}`, w.ProfA); code != http.StatusConflict || ec != "class_not_archived" {
		t.Errorf("active class: %d %s", code, ec)
	}

	src, course := f.archivedSource(t)
	sem2 := db.NewID()
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) SELECT $1, org_id, year_id, 'S2', '2026-02-01', '2026-06-30' FROM semesters WHERE id = $2`, sem2, f.semA)
	before := f.count(t, `SELECT count(*) FROM classes`)

	// Invalid bodies create nothing.
	for _, c := range []struct{ body, code string }{
		{`{"title":" "}`, "invalid_title"},
		{fmt.Sprintf(`{"course_id":%q}`, f.course(t, w.ProfB, "B")), "invalid_course"},
		{fmt.Sprintf(`{"semester_id":%q}`, f.semB), "invalid_semester"},
		{`{"qr_step_seconds":5}`, "invalid_qr_step_seconds"},
		{`{"unknown":1}`, "bad_request"},
		{``, "bad_request"},
	} {
		if code, ec, _ := f.reuse(src.ID, c.body, w.ProfA); code != http.StatusBadRequest || ec != c.code {
			t.Errorf("%s: %d %s", c.code, code, ec)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM classes`); n != before {
		t.Fatalf("refused reuses created %d classes", n-before)
	}

	code, ec, n := f.reuse(src.ID, fmt.Sprintf(`{"title":"L3 Info 2026","semester_id":%q,"qr_step_seconds":40}`, sem2), w.ProfA)
	if code != http.StatusCreated {
		t.Fatalf("reuse: %d %s", code, ec)
	}
	// The body's settings over the source's.
	if n.ID == src.ID || n.Title != "L3 Info 2026" || n.SemesterID != sem2 || n.SemesterLabel != "S2" || n.CourseID != course || n.CourseTitle != "Algo" ||
		n.QrStepSeconds != 40 || !n.JoinAutoApprove || n.DefaultSessionMinutes != 90 || n.GradeRelease != "auto" ||
		n.AllocatedTdMinutes == nil || *n.AllocatedTdMinutes != 1200 || n.AllocatedCoursMinutes != nil || n.ArchivedAt != nil || n.PurgeAt != nil {
		t.Errorf("new class: %+v", n)
	}
	if n.JoinCode == src.JoinCode || len(n.JoinCode) != 8 || strings.Trim(n.JoinCode, classes.JoinCodeAlphabet) != "" {
		t.Errorf("join code %q (source %q)", n.JoinCode, src.JoinCode)
	}
	if !n.Email.Grades || !n.Email.Absence || n.Email.Announcements || n.AbsenceLimit == nil || *n.AbsenceLimit != 4 || !n.ChatClassEnabled || !n.ChatDMEnabled ||
		n.AILanguage != "ar" || !n.AttendanceAutoOpen || n.NotifyOnRelease || n.LogoURL != nil || n.BannerURL != nil {
		t.Errorf("copied settings: %+v", n)
	}
	// The columns the view does not carry.
	var cfg, unit string
	var amount, cap float64
	var orgKey bool
	var uses int
	if err := f.owner.QueryRow(context.Background(), `SELECT grading_config::text, late_penalty_unit, late_penalty_amount::float8, late_penalty_cap::float8, ai_org_key_enabled, join_code_uses
		FROM classes WHERE id = $1`, n.ID).Scan(&cfg, &unit, &amount, &cap, &orgKey, &uses); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cfg, `"pass_mark": 12`) || unit != "points" || amount != 1 || cap != 5 || orgKey || uses != 0 {
		t.Errorf("grading %s, penalty %s %v %v, org key %v (the admin's switch is not copied), uses %d", cfg, unit, amount, cap, orgKey, uses)
	}
	// Structure copied with new rows.
	if got := f.count(t, `SELECT count(*) FROM class_groups n JOIN class_groups s ON s.kind = n.kind AND s.name = n.name AND s.id <> n.id WHERE n.class_id = $1 AND s.class_id = $2`, n.ID, src.ID); got != 3 {
		t.Errorf("groups copied: %d", got)
	}
	if got := f.count(t, `SELECT count(*) FROM grade_categories n JOIN grade_categories s ON s.name = n.name AND s.weight = n.weight AND s.position = n.position AND s.drop_lowest = n.drop_lowest AND s.id <> n.id
		WHERE n.class_id = $1 AND s.class_id = $2`, n.ID, src.ID); got != 2 {
		t.Errorf("grade categories copied: %d", got)
	}
	if got := f.count(t, `SELECT count(*) FROM class_engagement WHERE class_id = $1 AND enabled AND leaderboard AND rules = '{"attendance.present": 3}' AND updated_by = $2`, n.ID, w.A.Professor.ID); got != 1 {
		t.Errorf("engagement copied: %d", got)
	}
	if got := f.count(t, `SELECT count(*) FROM class_ai_prompts WHERE class_id = $1 AND prompt = 'Corrige en arabe classique.'`, n.ID); got != 1 {
		t.Errorf("AI instructions copied: %d", got)
	}
	if got := f.count(t, `SELECT count(*) FROM class_risk WHERE class_id = $1 AND NOT enabled AND rules = '{"absences": {"on": true, "count": 4}}' AND updated_by = $2`, n.ID, w.A.Professor.ID); got != 1 {
		t.Errorf("at-risk settings copied: %d", got)
	}
	// The class chat is on: the new class has its own (empty) class channel, none of the source's messages.
	if got := f.count(t, `SELECT count(*) FROM chat_channels WHERE class_id = $1 AND kind = 'class'`, n.ID); got != 1 {
		t.Errorf("class channel of the new class: %d", got)
	}
	if got := f.count(t, `SELECT count(*) FROM chat_messages WHERE class_id = $1`, n.ID); got != 0 {
		t.Errorf("messages copied: %d", got)
	}
	// Never the students' data, the sessions, the work or the chat.
	for _, table := range []string{"class_members", "member_groups", "attendance_sessions", "assessments", "grades", "timetable_slots", "attempts", "assignment_submissions", "class_section_release"} {
		if got := f.count(t, fmt.Sprintf(`SELECT count(*) FROM %s WHERE class_id = $1`, table), n.ID); got != 0 {
			t.Errorf("%s copied: %d rows", table, got)
		}
	}
	// The source is unchanged and still archived.
	if got := f.count(t, `SELECT count(*) FROM classes WHERE id = $1 AND archived_at IS NOT NULL AND title = 'L3 Info 2025'`, src.ID); got != 1 {
		t.Errorf("source changed")
	}
	if got := f.count(t, `SELECT (SELECT count(*) FROM class_members WHERE class_id = $1) + (SELECT count(*) FROM class_groups WHERE class_id = $1)`, src.ID); got != 1+3 {
		t.Errorf("source rows: %d", got)
	}
	// Audited with ids only.
	if got := f.audits(t, "class.reused"); len(got) != 1 || got[0] != fmt.Sprintf(`{"course": %q, "source": %q, "semester": %q}`, course, src.ID, sem2) {
		t.Errorf("class.reused: %v", got)
	}
	if got := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'class.reused' AND target_id = $1 AND org_id = $2`, n.ID, org); got != 1 {
		t.Errorf("audit target: %d", got)
	}

	// Reused again with an empty body: the source's title, course and semester, another code.
	code, ec, again := f.reuse(src.ID, `{}`, w.ProfA)
	if code != http.StatusCreated || again.Title != "L3 Info 2025" || again.SemesterID != f.semA || again.CourseID != course || again.QrStepSeconds != 30 {
		t.Fatalf("second reuse: %d %s %+v", code, ec, again)
	}
	if again.JoinCode == n.JoinCode || again.JoinCode == src.JoinCode || again.ID == n.ID {
		t.Errorf("codes: %s %s %s", src.JoinCode, n.JoinCode, again.JoinCode)
	}
	// With the class chat off in the source, no channel is made.
	f.exec(t, `UPDATE classes SET chat_class_enabled = false WHERE id = $1`, src.ID)
	code, ec, off := f.reuse(src.ID, `{}`, w.ProfA)
	if code != http.StatusCreated || off.ChatClassEnabled {
		t.Fatalf("reuse with the chat off: %d %s %+v", code, ec, off)
	}
	if got := f.count(t, `SELECT count(*) FROM chat_channels WHERE class_id = $1`, off.ID); got != 0 {
		t.Errorf("a channel without the switch: %d", got)
	}
	// The new class is a class like any other: listed, active, writable.
	if rec := f.do("PUT", "/app/classes/"+n.ID.String(), `{"title":"L3 Info 2026 bis"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("edit the new class: %d %s", rec.Code, rec.Body)
	}
	// A reused class is not reused while it is active.
	if code, ec, _ := f.reuse(n.ID, `{}`, w.ProfA); code != http.StatusConflict || ec != "class_not_archived" {
		t.Errorf("active copy: %d %s", code, ec)
	}
}

func TestReuseAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	src, _ := f.archivedSource(t)
	before := f.count(t, `SELECT count(*) FROM classes`)

	// Another professor of the same org owns the class: A gets 404.
	other := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, archived_at, purge_at)
		SELECT $1, org_id, course_id, semester_id, $2, 'Autre prof', 'QQQQRRRR', now(), now() + interval '1 year' FROM classes WHERE id = $3`, other, w.B.Professor.ID, src.ID)
	before++
	for _, tc := range []struct {
		name string
		id   string
		c    *http.Cookie
		want int
	}{
		{"anonymous", src.ID.String(), nil, 401},
		{"a professor of another org", src.ID.String(), w.ProfB, 404},
		{"another professor's class in the org", other.String(), w.ProfA, 404},
		{"an unknown class", uuid.NewString(), w.ProfA, 404},
		{"a malformed id", "nope", w.ProfA, 404},
		{"a student", src.ID.String(), w.StudentAC, 403},
		{"the platform admin", src.ID.String(), w.AdminC, 403},
	} {
		if rec := f.do("POST", "/app/classes/"+tc.id+"/reuse", `{}`, tc.c); rec.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, rec.Code, rec.Body, tc.want)
		} else if strings.Contains(rec.Body.String(), "L3 Info") {
			t.Errorf("%s: the answer leaks the class", tc.name)
		}
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", "/app/classes/"+src.ID.String()+"/reuse", `{}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM classes`); n != before {
		t.Errorf("refused calls created %d classes", n-before)
	}
}

func TestReuseAtomic(t *testing.T) {
	f := newFixture(t)
	src, _ := f.archivedSource(t)
	before := f.count(t, `SELECT (SELECT count(*) FROM classes) + (SELECT count(*) FROM class_groups) + (SELECT count(*) FROM audit_log WHERE action = 'class.reused')`)
	// The grade categories' copy fails, after the class and its groups were written.
	f.exec(t, `CREATE FUNCTION test_fail_copy() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'copy failed'; END $$`)
	f.exec(t, `CREATE TRIGGER test_fail_copy BEFORE INSERT ON grade_categories FOR EACH ROW EXECUTE FUNCTION test_fail_copy()`)
	if code, _, _ := f.reuse(src.ID, `{"title":"Échec"}`, f.world.ProfA); code != http.StatusInternalServerError {
		t.Fatalf("failed copy: %d", code)
	}
	after := f.count(t, `SELECT (SELECT count(*) FROM classes) + (SELECT count(*) FROM class_groups) + (SELECT count(*) FROM audit_log WHERE action = 'class.reused')`)
	if after != before || f.count(t, `SELECT count(*) FROM classes WHERE title = 'Échec'`) != 0 {
		t.Errorf("a failed reuse left rows: %d before, %d after", before, after)
	}
	f.exec(t, `DROP TRIGGER test_fail_copy ON grade_categories`)
	if code, _, _ := f.reuse(src.ID, `{"title":"Réussite"}`, f.world.ProfA); code != http.StatusCreated {
		t.Errorf("reuse after the failure: %d", code)
	}
}
