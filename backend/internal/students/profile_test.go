package students_test

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
	"github.com/jadliaissam/kourassa/backend/internal/students"
)

func (f *fixture) profileGet(class, member any, c *http.Cookie) *httptestRecorder {
	return authztest.Request(f.h, "GET", fmt.Sprintf("/app/classes/%v/students/%v/profile", class, member), "", c)
}

func (f *fixture) remind(class, member any, c *http.Cookie) *httptestRecorder {
	return authztest.Request(f.h, "POST", fmt.Sprintf("/app/classes/%v/students/%v/reminder", class, member), "", c)
}

func (f *fixture) profile(t *testing.T, class, member uuid.UUID) students.Profile {
	t.Helper()
	rec := f.profileGet(class, member, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("profile: %d %s", rec.Code, rec.Body)
	}
	return decode[students.Profile](t, rec)
}

// lab adds a normal open lab of the class with one exercise and, for each
// member, a submission saved at the time.
func (f *fixture) lab(t *testing.T, class uuid.UUID, title string, at time.Time, members ...uuid.UUID) uuid.UUID {
	t.Helper()
	org := f.world.A.Org.ID
	lab, ex := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', $4, 'open')`, lab, org, class, title)
	f.exec(t, `INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) VALUES ($1, $2, $3, $4, 0, 'Ex')`, ex, org, class, lab)
	for _, m := range members {
		f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $7)`,
			db.NewID(), org, class, lab, ex, m, at)
	}
	return lab
}

func (f *fixture) assignment(t *testing.T, class uuid.UUID, title string, at time.Time, members ...uuid.UUID) {
	t.Helper()
	org := f.world.A.Org.ID
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, grades_final_at) VALUES ($1, $2, $3, 'manual', $4, 20, now())`, id, org, class, title)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, 'open')`, id, org, class)
	for _, m := range members {
		f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, 1, $6, $6)`,
			db.NewID(), org, class, id, m, at)
	}
}

func (f *fixture) quiz(t *testing.T, class uuid.UUID, title, state string, takers ...uuid.UUID) {
	t.Helper()
	org := f.world.A.Org.ID
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, grades_final_at) VALUES ($1, $2, $3, 'quiz', $4, $5, $6, $7, now())`,
		id, org, class, title, state, f.ago(100), f.now.Add(time.Hour))
	for _, m := range takers {
		f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
			VALUES ($1, $2, $3, $4, $5, 1, $6, $7, 'submitted', $8, 5)`, db.NewID(), org, class, id, m, f.ago(30), f.ago(29), f.ago(29.5))
	}
}

// materials adds a released section with n page items; the members mark the first done.
func (f *fixture) materials(t *testing.T, class uuid.UUID, n int, done ...uuid.UUID) {
	t.Helper()
	org := f.world.A.Org.ID
	var course uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT course_id FROM classes WHERE id = $1`, class).Scan(&course); err != nil {
		t.Fatal(err)
	}
	sec := db.NewID()
	f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, 'Chapitre', 0)`, sec, course, f.world.A.Professor.ID)
	f.exec(t, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, updated_by) VALUES ($1, $2, $3, 'visible', $4)`, class, org, sec, f.world.A.Professor.ID)
	for i := range n {
		item := db.NewID()
		f.exec(t, `INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) VALUES ($1, $2, $3, $4, 'page', $5, $6)`,
			item, course, f.world.A.Professor.ID, sec, fmt.Sprintf("Support %d", i+1), i)
		if i == 0 {
			for _, m := range done {
				f.exec(t, `INSERT INTO item_progress (member_id, item_id, class_id, org_id, done_at) VALUES ($1, $2, $3, $4, $5)`, m, item, class, org, f.ago(20))
			}
		}
	}
}

// chat adds the class channel and the student's messages (at hours ago).
func (f *fixture) say(t *testing.T, class, member uuid.UUID, hoursAgo ...float64) uuid.UUID {
	t.Helper()
	org := f.world.A.Org.ID
	var ch uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT id FROM chat_channels WHERE class_id = $1 AND kind = 'class'`, class).Scan(&ch); err != nil {
		ch = db.NewID()
		f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES ($1, $2, $3, 'class')`, ch, org, class)
	}
	acct := f.accountOf(t, member)
	for i, h := range hoursAgo {
		f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at) VALUES ($1, $2, $3, $4, $5, $6, 'bonjour', $7)`,
			db.NewID(), org, class, ch, acct, fmt.Sprintf("c%d-%s", i, member), f.ago(h))
	}
	return ch
}

func same(a, b *float64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func TestConsecutiveAbsences(t *testing.T) {
	at := func(d int) time.Time { return time.Date(2026, 1, d, 10, 0, 0, 0, time.UTC) }
	rec := func(d int, st string) risk.Attendance {
		return risk.Attendance{SessionID: uuid.New(), At: at(d), Status: st}
	}
	for _, tc := range []struct {
		name  string
		recs  []risk.Attendance
		count int
		since int
	}{
		{"none", nil, 0, 0},
		{"last present", []risk.Attendance{rec(1, "absent"), rec(2, "present")}, 0, 0},
		{"a run (any order)", []risk.Attendance{rec(3, "absent"), rec(1, "present"), rec(2, "absent"), rec(4, "absent")}, 3, 2},
		{"late ends the run", []risk.Attendance{rec(1, "absent"), rec(2, "late"), rec(3, "absent")}, 1, 3},
		{"excused neither counts nor breaks", []risk.Attendance{rec(1, "absent"), rec(2, "excused"), rec(3, "absent")}, 2, 1},
		{"only excused", []risk.Attendance{rec(1, "excused")}, 0, 0},
	} {
		got := students.ConsecutiveAbsences(tc.recs)
		if got.Count != tc.count || (tc.since == 0) != (got.Since == nil) || (got.Since != nil && !got.Since.Equal(at(tc.since))) {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

// The figures agree with the list, the gradebook and the at-risk rules.
func TestProfileFigures(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	list := f.list(t, c.class, "?limit=100")
	for _, id := range []uuid.UUID{c.ana, c.chaima, c.driss, c.elodie, c.hamid} {
		p := f.profile(t, c.class, id)
		s := byID(list, id)
		if p.Member.ID != id || p.Member.DisplayName != s.DisplayName || p.Member.Email != s.Email {
			t.Errorf("%s: member %+v", s.DisplayName, p.Member)
		}
		if !same(p.Attendance.Rate, s.Attendance.Rate) || p.Attendance.Attended != s.Attendance.Attended || p.Attendance.Counted != s.Attendance.Counted {
			t.Errorf("%s: attendance %+v, list %+v", s.DisplayName, p.Attendance, s.Attendance)
		}
		if !same(p.Alert.Average, s.Average) || !same(p.Grades.FinalRounded, s.Average) {
			t.Errorf("%s: average %v %v, list %v", s.DisplayName, p.Alert.Average, p.Grades.FinalRounded, s.Average)
		}
		var flags []string
		for _, fl := range p.Alert.Flags {
			flags = append(flags, fl.Rule)
		}
		if fmt.Sprint(flags) != fmt.Sprint(s.Flags) && !(len(flags) == 0 && len(s.Flags) == 0) {
			t.Errorf("%s: flags %v, list %v", s.DisplayName, flags, s.Flags)
		}
	}
	// Chaima: "pppaaaaa".
	p := f.profile(t, c.class, c.chaima)
	a := p.Attendance
	if a.Present != 3 || a.Absent != 5 || a.Late != 0 || a.Excused != 0 || a.Sessions != 8 || a.Counted != 8 || !near(a.Rate, 37.5) {
		t.Errorf("chaima attendance %+v", a)
	}
	if p.Alert.Consecutive.Count != 5 || p.Alert.Consecutive.Since == nil || !p.Alert.RiskEnabled || p.Alert.RateThreshold != risk.Defaults().Absences.Rate || len(p.Alert.Flags) == 0 || p.Alert.Flags[0].Rule != risk.RuleAbsences {
		t.Errorf("chaima alert %+v", p.Alert)
	}
	if !near(p.Alert.Average, 8.5) || len(p.Grades.Columns) != 2 || len(p.Grades.Categories) != 1 || !near(p.Grades.Categories[0].Average, 8.5) {
		t.Errorf("chaima grades %+v", p.Grades)
	}
	for _, col := range p.Grades.Columns {
		if col.Cell == nil || col.Cell.Value == nil || col.PublishedAt != nil {
			t.Errorf("column %+v", col)
		}
	}
	// Her group TD1 has no session of its own: its rate is the whole class's.
	if len(p.Member.Groups) != 1 || p.Member.Groups[0].Name != "TD1" || len(a.Groups) != 1 || !near(a.Groups[0].Rate, 37.5) {
		t.Errorf("chaima groups %+v %+v", p.Member.Groups, a.Groups)
	}
	// Every entry removed: no active official list, so matched is null again.
	f.exec(t, `UPDATE roster_entries SET state = 'removed' WHERE class_id = $1`, c.class)
	if m := f.profile(t, c.class, c.ana).Member.Matched; m != nil {
		t.Errorf("matched with only removed entries: %v", *m)
	}
	// A group of hers with nothing counted at all has no rate.
	f.join(t, c.class, c.td2, c.elodie, "td")
	if g := f.profile(t, c.class, c.elodie).Attendance.Groups; len(g) != 1 || g[0].Rate != nil {
		t.Errorf("elodie groups %+v", g)
	}
	// Risk off: no flags, the alert keeps the figures.
	f.exec(t, `INSERT INTO class_risk (class_id, org_id, enabled, rules, updated_by) VALUES ($1, $2, false, '{}', $3)`, c.class, f.world.A.Org.ID, f.world.A.Professor.ID)
	p = f.profile(t, c.class, c.chaima)
	if p.Alert.RiskEnabled || len(p.Alert.Flags) != 0 || p.Alert.Consecutive.Count != 5 {
		t.Errorf("risk off %+v", p.Alert)
	}
	// A group's session: the group's rate counts its sessions and the whole class's.
	gs := f.closed(t, c.class, 5)
	f.exec(t, `UPDATE attendance_sessions SET group_id = $2 WHERE id = $1`, gs, c.td1)
	f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, 'present', 'manual')`, gs, c.chaima, c.class, f.world.A.Org.ID)
	p = f.profile(t, c.class, c.chaima)
	if len(p.Attendance.Groups) != 1 || !near(p.Attendance.Groups[0].Rate, 44.4) || !near(p.Attendance.Rate, 44.4) {
		t.Errorf("group rate %+v rate %v", p.Attendance.Groups, p.Attendance.Rate)
	}
	// Ana: an open session's absence is not counted; Élodie: all excused, no rate, no flag.
	p = f.profile(t, c.class, c.ana)
	if p.Attendance.Sessions != 8 || p.Attendance.Absent != 0 || p.Alert.Consecutive.Count != 0 || len(p.Alert.Flags) != 0 || len(p.Member.Groups) != 2 {
		t.Errorf("ana %+v %+v", p.Attendance, p.Alert)
	}
	p = f.profile(t, c.class, c.elodie)
	if p.Attendance.Rate != nil || p.Attendance.Excused != 8 || p.Attendance.Counted != 0 || p.Alert.Consecutive.Count != 0 {
		t.Errorf("elodie %+v", p.Attendance)
	}
	// A student with no grade has no average and an empty row of cells.
	p = f.profile(t, c.class, c.farid)
	if p.Grades.FinalRounded != nil || len(p.Grades.Columns) != 2 || p.Grades.Columns[0].Cell == nil || p.Grades.Columns[0].Cell.Value != nil && p.Grades.Columns[0].Cell.Status == "" {
		t.Errorf("farid grades %+v", p.Grades)
	}
	// Muted (hamid) and an expired mute (farid).
	if !f.profile(t, c.class, c.hamid).Member.Muted || f.profile(t, c.class, c.farid).Member.Muted {
		t.Errorf("mute")
	}
	// Matched: null without an official list, then a claim.
	if f.profile(t, c.class, c.ana).Member.Matched != nil {
		t.Errorf("matched without a list")
	}
	f.claim(t, c.class, "Ana", &c.ana)
	f.claim(t, c.class, "Zed", nil)
	if m := f.profile(t, c.class, c.ana).Member.Matched; m == nil || !*m {
		t.Errorf("ana matched %v", m)
	}
	if m := f.profile(t, c.class, c.chaima).Member.Matched; m == nil || *m {
		t.Errorf("chaima matched %v", m)
	}
	// A disabled account is read but never flagged, and no reminder can reach it.
	p = f.profile(t, c.class, c.gina)
	if p.Member.AccountActive || len(p.Alert.Flags) != 0 || p.Reminder.CanSend {
		t.Errorf("gina %+v %+v", p.Member, p.Alert)
	}
}

func TestProfileProgressAndActivity(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	// Nothing exists: no percent, an empty feed apart from the attendance records.
	p := f.profile(t, c.class, c.ana)
	if p.Progress.Percent != nil || p.Progress.Materials.Total != 0 {
		t.Errorf("empty progress %+v", p.Progress)
	}
	f.materials(t, c.class, 3, c.ana)
	f.lab(t, c.class, "TP 1", f.ago(40), c.ana, c.chaima)
	f.lab(t, c.class, "TP 2", f.ago(10), c.chaima)
	f.assignment(t, c.class, "Devoir 1", f.ago(60), c.ana)
	f.assignment(t, c.class, "Devoir 2", f.ago(70))
	f.quiz(t, c.class, "Quiz 1", "closed", c.ana)
	f.quiz(t, c.class, "Quiz 2", "closed")
	f.quiz(t, c.class, "Brouillon", "draft")
	// A draft lab and a live lab do not count.
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', 'Brouillon', 'draft')`, db.NewID(), f.world.A.Org.ID, c.class)
	f.say(t, c.class, c.ana, 2, 8)
	p = f.profile(t, c.class, c.ana)
	pr := p.Progress
	if pr.Materials != (students.Count{Done: 1, Total: 3}) || pr.Assignments != (students.Count{Done: 1, Total: 2}) || pr.Labs != (students.Count{Done: 1, Total: 2}) || pr.Quizzes != (students.Count{Done: 1, Total: 2}) {
		t.Errorf("progress %+v", pr)
	}
	if pr.Percent == nil || *pr.Percent != 44 { // 4 of 9
		t.Errorf("percent %v", pr.Percent)
	}
	if q := f.profile(t, c.class, c.driss).Progress; q.Percent == nil || *q.Percent != 0 || q.Labs.Done != 0 {
		t.Errorf("driss progress %+v", q)
	}
	// The feed: newest first, at most 12, every kind with its title, ids and times.
	if len(p.Activity) != students.ActivityLimit {
		t.Fatalf("feed %d: %+v", len(p.Activity), p.Activity)
	}
	for i := 1; i < len(p.Activity); i++ {
		if p.Activity[i].At.After(p.Activity[i-1].At) {
			t.Errorf("feed not newest first at %d", i)
		}
	}
	if e := p.Activity[0]; e.Kind != "message" || e.Detail != "" {
		t.Errorf("first event %+v", e)
	}
	kinds := map[string]string{}
	for _, e := range p.Activity {
		kinds[e.Kind] = e.Title
	}
	for _, k := range []string{"message", "material", "lab", "assignment", "quiz", "attendance"} {
		if _, ok := kinds[k]; !ok {
			t.Errorf("no %s in the feed: %+v", k, p.Activity)
		}
	}
	if kinds["lab"] != "TP 1" || kinds["assignment"] != "Devoir 1" || kinds["quiz"] != "Quiz 1" || kinds["material"] != "Support 1" {
		t.Errorf("titles %v", kinds)
	}
	// The last activity is her newest message (2 hours ago), an absence is not activity.
	if p.LastActivityAt == nil || p.LastActivityAt.Sub(f.ago(2)).Abs() > time.Second {
		t.Errorf("last activity %v", p.LastActivityAt)
	}
	// Chaima: all absences and two labs: her last activity is a lab (10 hours ago), the absences are in the feed.
	p = f.profile(t, c.class, c.chaima)
	if p.LastActivityAt == nil || p.LastActivityAt.Sub(f.ago(10)).Abs() > time.Second {
		t.Errorf("chaima last activity %v", p.LastActivityAt)
	}
	// Gina (all absent, nothing else): no last activity.
	if p := f.profile(t, c.class, c.gina); p.LastActivityAt != nil {
		t.Errorf("gina last activity %v", p.LastActivityAt)
	}
	// Another class's work and a removed member's are not shown.
	other := f.class(t)
	om := f.member(t, other, "Ana bis", "active")
	f.lab(t, other, "Autre TP", f.ago(1), om)
	if q := f.profile(t, c.class, c.ana); q.Progress.Labs.Total != 2 {
		t.Errorf("other class leaked %+v", q.Progress)
	}
}

func TestProfileDiscussion(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	f.exec(t, `UPDATE academic_years SET starts_on = '2020-01-01', ends_on = '2040-12-31'`)
	f.exec(t, `UPDATE semesters SET starts_on = '2020-01-01', ends_on = '2040-12-31'`)
	p := f.profile(t, c.class, c.ana)
	if p.Discussion.Messages != 0 || p.Discussion.LastMessageAt != nil || p.Discussion.Semester != "S1" {
		t.Errorf("no chat %+v", p.Discussion)
	}
	ch := f.say(t, c.class, c.ana, 3, 30, 50)
	f.say(t, c.class, c.chaima, 1)
	// A message in a DM and a deleted one: only the class channel's count (deleted ones count, but are no "last message").
	f.exec(t, `UPDATE chat_messages SET deleted_at = $2, body = '', deleted_by = $3 WHERE client_id = $1`, "c2-"+c.ana.String(), f.ago(40), f.world.A.Professor.ID)
	dm := db.NewID()
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES ($1, $2, $3, 'dm', $4)`, dm, f.world.A.Org.ID, c.class, c.ana)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES ($1, $2, $3, $4, $5, 'dm1', 'privé')`, db.NewID(), f.world.A.Org.ID, c.class, dm, f.accountOf(t, c.ana))
	// A report about her message.
	var msg uuid.UUID
	if err := f.owner.QueryRow(t.Context(), `SELECT id FROM chat_messages WHERE client_id = $1`, "c0-"+c.ana.String()).Scan(&msg); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id) VALUES ($1, $2, $3, $4, $5, $6)`,
		db.NewID(), f.world.A.Org.ID, c.class, msg, f.accountOf(t, c.chaima), f.accountOf(t, c.ana))
	_ = ch
	p = f.profile(t, c.class, c.ana)
	d := p.Discussion
	if d.Messages != 3 || d.Reports != 1 || d.LastMessageAt == nil || d.LastMessageAt.Sub(f.ago(3)).Abs() > time.Second || d.Muted {
		t.Errorf("discussion %+v", d)
	}
	if q := f.profile(t, c.class, c.chaima).Discussion; q.Messages != 1 || q.Reports != 0 {
		t.Errorf("chaima %+v", q)
	}
	if !f.profile(t, c.class, c.hamid).Discussion.Muted {
		t.Errorf("hamid muted")
	}
}

func (f *fixture) bell(t *testing.T, member uuid.UUID) int {
	return f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = 'student.reminder'`, f.accountOf(t, member))
}

func TestReminder(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	if p := f.profile(t, c.class, c.chaima); !p.Reminder.CanSend || p.Reminder.LastSentAt != nil || p.Reminder.NextAt != nil {
		t.Fatalf("before %+v", p.Reminder)
	}
	rec := f.remind(c.class, c.chaima, f.world.ProfA)
	if rec.Code != 201 {
		t.Fatalf("send %d %s", rec.Code, rec.Body)
	}
	got := decode[students.Reminder](t, rec)
	if got.NextAt.Sub(got.SentAt) != students.ReminderEvery {
		t.Errorf("answer %+v", got)
	}
	// The bell: ids and the class title only, nothing else; the student's topic is told; no email job.
	if f.bell(t, c.chaima) != 1 || f.bell(t, c.ana) != 0 {
		t.Errorf("bells %d %d", f.bell(t, c.chaima), f.bell(t, c.ana))
	}
	var payload string
	if err := f.owner.QueryRow(t.Context(), `SELECT payload::text FROM notifications WHERE kind = 'student.reminder'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, c.class.String()) || !strings.Contains(payload, "L3 Algo") || strings.Contains(payload, "Chaima") {
		t.Errorf("payload %s", payload)
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = 'notification.created' AND topic = $1`, "user:"+f.accountOf(t, c.chaima).String()); n != 1 {
		t.Errorf("topic told %d times", n)
	}
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`); n != 0 {
		t.Errorf("%d email jobs", n)
	}
	// Audited with the class member id only.
	if f.auditCount(t, "student.reminder_sent") != 1 {
		t.Fatalf("audit %d", f.auditCount(t, "student.reminder_sent"))
	}
	if m := f.auditMeta(t, "student.reminder_sent"); !strings.Contains(m, c.chaima.String()) || strings.Contains(m, f.accountOf(t, c.chaima).String()) {
		t.Errorf("audit meta %s", m)
	}
	// The profile says when she can be reminded again; a second reminder is refused with its time.
	p := f.profile(t, c.class, c.chaima)
	if p.Reminder.CanSend || p.Reminder.LastSentAt == nil || p.Reminder.NextAt == nil || !p.Reminder.NextAt.Equal(got.NextAt) {
		t.Errorf("after %+v", p.Reminder)
	}
	rec = f.remind(c.class, c.chaima, f.world.ProfA)
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), "reminder_too_soon") || rec.Header().Get("Retry-After") == "" {
		t.Errorf("second %d %s %q", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	if f.bell(t, c.chaima) != 1 || f.auditCount(t, "student.reminder_sent") != 1 || f.count(t, `SELECT count(*) FROM student_reminders`) != 1 {
		t.Errorf("a refusal wrote")
	}
	// Another student is not affected; 24 hours later she can be reminded again.
	if rec := f.remind(c.class, c.ana, f.world.ProfA); rec.Code != 201 {
		t.Errorf("ana %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE student_reminders SET sent_at = sent_at - interval '25 hours' WHERE member_id = $1`, c.chaima)
	if p := f.profile(t, c.class, c.chaima); !p.Reminder.CanSend || p.Reminder.NextAt != nil || p.Reminder.LastSentAt == nil {
		t.Errorf("after a day %+v", p.Reminder)
	}
	if rec := f.remind(c.class, c.chaima, f.world.ProfA); rec.Code != 201 || f.bell(t, c.chaima) != 2 {
		t.Errorf("again %d %s", rec.Code, rec.Body)
	}
	// Not a member (pending, removed, another class's, unknown), a disabled account.
	for name, id := range map[string]any{"pending": c.pending, "removed": c.removed, "unknown": uuid.New(), "malformed": "x"} {
		if rec := f.remind(c.class, id, f.world.ProfA); rec.Code != 404 {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	other := f.class(t)
	om := f.member(t, other, "Autre", "active")
	if rec := f.remind(c.class, om, f.world.ProfA); rec.Code != 404 {
		t.Errorf("another class's member: %d", rec.Code)
	}
	if rec := f.remind(c.class, c.gina, f.world.ProfA); rec.Code != 409 || !strings.Contains(rec.Body.String(), "account_disabled") {
		t.Errorf("disabled: %d %s", rec.Code, rec.Body)
	}
	if f.bell(t, c.gina) != 0 || f.bell(t, c.pending) != 0 || f.bell(t, c.removed) != 0 || f.bell(t, om) != 0 {
		t.Errorf("a refused reminder told someone")
	}
}

func TestReminderDailyAllowanceAndConcurrency(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	// Two hundred reminders in the last day: the professor's allowance is spent.
	f.exec(t, `INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at)
		SELECT gen_random_uuid(), $1, $2, $5, $3, now() - interval '1 hour' FROM generate_series(1, $4::int)`, f.world.A.Org.ID, c.class, f.world.A.Professor.ID, students.ReminderDailyMax-1, c.hamid)
	// A reminder older than a day does not count.
	f.exec(t, `INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at) VALUES (gen_random_uuid(), $1, $2, $4, $3, now() - interval '30 hours')`, f.world.A.Org.ID, c.class, f.world.A.Professor.ID, c.hamid)
	// The 200th is allowed, the 201st is not.
	if rec := f.remind(c.class, c.ana, f.world.ProfA); rec.Code != 201 {
		t.Fatalf("200th: %d %s", rec.Code, rec.Body)
	}
	rec := f.remind(c.class, c.chaima, f.world.ProfA)
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), "rate_limited") || f.bell(t, c.chaima) != 0 {
		t.Errorf("201st: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM student_reminders`)
	// Concurrent reminders to one student: exactly one goes.
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- f.remind(c.class, c.driss, f.world.ProfA).Code
		}()
	}
	wg.Wait()
	close(codes)
	ok, refused := 0, 0
	for code := range codes {
		switch code {
		case 201:
			ok++
		case 429:
			refused++
		default:
			t.Errorf("code %d", code)
		}
	}
	if ok != 1 || refused != 7 || f.bell(t, c.driss) != 1 || f.auditCount(t, "student.reminder_sent") != 2 {
		t.Errorf("concurrent: %d sent, %d refused, %d bells, %d audits", ok, refused, f.bell(t, c.driss), f.auditCount(t, "student.reminder_sent"))
	}
}

// Who may call, isolation between orgs and classes, read-only classes.
func TestProfileAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.cohort(t)
	paths := []struct{ method, tail string }{{"GET", "profile"}, {"POST", "reminder"}}
	path := func(tail string) string {
		return fmt.Sprintf("/app/classes/%s/students/%s/%s", c.class, c.chaima, tail)
	}
	for _, call := range paths {
		for _, tc := range []struct {
			who  string
			c    *http.Cookie
			want int
		}{
			{"anonymous", nil, 401},
			{"another org's professor", w.ProfB, 404},
			{"a student", w.StudentAC, 403},
			{"the platform admin", w.AdminC, 403},
		} {
			rec := authztest.Request(f.h, call.method, path(call.tail), "", tc.c)
			if rec.Code != tc.want || strings.Contains(rec.Body.String(), "Chaima") || strings.Contains(rec.Body.String(), "L3 Algo") {
				t.Errorf("%s %s as %s: %d %s", call.method, call.tail, tc.who, rec.Code, rec.Body)
			}
		}
		if rec := authztest.Request(f.h, call.method, path(call.tail), "", f.otherProfessor(t)); rec.Code != 404 || strings.Contains(rec.Body.String(), "Chaima") {
			t.Errorf("%s %s as a colleague: %d", call.method, call.tail, rec.Code)
		}
		rec := authztest.Request(f.h, call.method, path(call.tail), "", w.ImpersonatingA)
		if call.method == "GET" && rec.Code != 200 || call.method == "POST" && rec.Code != 403 {
			t.Errorf("%s %s impersonated: %d %s", call.method, call.tail, rec.Code, rec.Body)
		}
	}
	if f.bell(t, c.chaima) != 0 || f.count(t, `SELECT count(*) FROM student_reminders`) != 0 || f.auditCount(t, "student.reminder_sent") != 0 {
		t.Errorf("a refused reminder wrote")
	}
	authztest.RunIDOR(t, f.h, w.ProfB, []authztest.IDORCase{
		{Name: "profile", Method: "GET", Path: path("profile"), Leak: "Chaima"},
		{Name: "reminder", Method: "POST", Path: path("reminder"), Leak: "Chaima"},
	})
	// A member of the class read through another class's path: the member must be the class's own.
	other := f.class(t)
	if rec := authztest.Request(f.h, "GET", fmt.Sprintf("/app/classes/%s/students/%s/profile", other, c.chaima), "", w.ProfA); rec.Code != 404 {
		t.Errorf("member of another class: %d", rec.Code)
	}
	for _, id := range []string{c.pending.String(), c.removed.String(), uuid.NewString(), "x"} {
		if rec := f.profileGet(c.class, id, w.ProfA); rec.Code != 404 {
			t.Errorf("member %q: %d", id, rec.Code)
		}
	}
	for _, id := range []string{uuid.NewString(), "x"} {
		if rec := f.profileGet(id, c.chaima, w.ProfA); rec.Code != 404 {
			t.Errorf("class %q: %d", id, rec.Code)
		}
		if rec := f.remind(id, c.chaima, w.ProfA); rec.Code != 404 {
			t.Errorf("class %q: %d", id, rec.Code)
		}
	}
	// An archived class reads, and refuses the reminder.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '30 days' WHERE id = $1`, c.class)
	rec := f.profileGet(c.class, c.chaima, w.ProfA)
	if rec.Code != 200 || decode[students.Profile](t, rec).Reminder.CanSend {
		t.Errorf("archived read %d %s", rec.Code, rec.Body)
	}
	if rec := f.remind(c.class, c.chaima, w.ProfA); rec.Code != 409 || !strings.Contains(rec.Body.String(), "class_read_only") {
		t.Errorf("archived reminder %d %s", rec.Code, rec.Body)
	}
	if f.bell(t, c.chaima) != 0 || f.auditCount(t, "student.reminder_sent") != 0 {
		t.Errorf("an archived class's reminder wrote")
	}
}

// A student never reads the profile through the data's own scope either: the
// reminder table is org-scoped, and a student's scope cannot read another
// org's rows.
func TestReminderRLS(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	if rec := f.remind(c.class, c.ana, f.world.ProfA); rec.Code != 201 {
		t.Fatalf("%d", rec.Code)
	}
	// The application role may not change or delete a reminder.
	for _, sql := range []string{`UPDATE student_reminders SET sent_at = now()`, `DELETE FROM student_reminders`} {
		err := db.InTx(t.Context(), f.api, db.Scope{OrgID: f.world.A.Org.ID, AccountID: f.world.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), sql)
			return err
		})
		if err == nil {
			t.Errorf("%s was allowed", sql)
		}
	}
	if f.count(t, `SELECT count(*) FROM student_reminders`) != 1 {
		t.Errorf("a reminder changed")
	}
	var n int
	err := db.InTx(t.Context(), f.api, db.Scope{OrgID: f.world.B.Org.ID, AccountID: f.world.B.Professor.ID, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT count(*) FROM student_reminders`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Errorf("another org sees %d rows (%v)", n, err)
	}
}

// The professor's allowance holds across classes: two reminders in two classes
// of one professor, in parallel, at 199 of 200 send exactly one.
func TestReminderAllowanceAcrossClasses(t *testing.T) {
	f := newFixture(t)
	c1 := f.cohort(t)
	class2 := f.class(t)
	m2 := f.member(t, class2, "Zoe", "active")
	f.exec(t, `INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at)
		SELECT gen_random_uuid(), $1, $2, $5, $3, now() - interval '1 hour' FROM generate_series(1, $4::int)`, f.world.A.Org.ID, c1.class, f.world.A.Professor.ID, students.ReminderDailyMax-1, c1.hamid)
	for range 5 {
		var wg sync.WaitGroup
		codes := make(chan int, 2)
		for _, x := range []struct{ class, member uuid.UUID }{{c1.class, c1.ana}, {class2, m2}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes <- f.remind(x.class, x.member, f.world.ProfA).Code
			}()
		}
		wg.Wait()
		close(codes)
		ok := 0
		for code := range codes {
			if code == 201 {
				ok++
			}
		}
		if ok != 1 {
			t.Fatalf("%d reminders went at 199 of 200", ok)
		}
		break
	}
	if n := f.count(t, `SELECT count(*) FROM student_reminders WHERE sent_by = $1`, f.world.A.Professor.ID); n != students.ReminderDailyMax {
		t.Errorf("%d rows", n)
	}
}
