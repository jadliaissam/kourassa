package notify_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// weekly runs the sweeper task at now.
func (f *fixture) weekly(t *testing.T, now time.Time) error {
	t.Helper()
	return notify.New(f.api).WithClock(func() time.Time { return now }).SendWeeklySummaries(ctx)
}

// weeklyMails are the queued weekly summaries, by recipient.
func (f *fixture) weeklyMails(t *testing.T) []mail {
	t.Helper()
	rows, err := f.owner.Query(ctx, `SELECT payload::text FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'weekly_summary' ORDER BY payload->>'to', id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []mail
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var m mail
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func (f *fixture) mailsTo(t *testing.T, email string) []mail {
	t.Helper()
	var out []mail
	for _, m := range f.weeklyMails(t) {
		if m.To == email {
			out = append(out, m)
		}
	}
	return out
}

// professor adds a professor account, active member of org, with the
// weekly summary on.
func (f *fixture) weeklyProfessor(t *testing.T, org uuid.UUID, email string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Prof')`, id, email)
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, id)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'weekly_summary', true)`, id)
	return id
}

// TestWeeklySummarySchedule (UX12-T07s): off by default; once on, the
// summary leaves on Monday from 07:00 in each org's zone (the DST change
// included), once a week whatever the runs, restarts and concurrent
// instances; turned off, nothing more.
func TestWeeklySummarySchedule(t *testing.T) {
	f := newFixture(t)
	w := f.w
	a, b := w.A.Org.ID, w.B.Org.ID
	f.exec(t, `UPDATE orgs SET timezone = 'Europe/Paris' WHERE id = $1`, a)
	f.exec(t, `UPDATE orgs SET timezone = 'UTC' WHERE id = $1`, b)
	f.class(t, a, w.A.Professor.ID)
	f.class(t, b, w.B.Professor.ID)
	utc := func(mo time.Month, d, h, m int) time.Time { return time.Date(2026, mo, d, h, m, 0, 0, time.UTC) }
	count := func(email string) int { return len(f.mailsTo(t, email)) }
	run := func(at time.Time) {
		t.Helper()
		if err := f.weekly(t, at); err != nil {
			t.Fatalf("run at %v: %v", at, err)
		}
	}

	// Off by default: a Monday at 08:00 sends nothing.
	run(utc(3, 16, 8, 0))
	if n := len(f.weeklyMails(t)); n != 0 {
		t.Fatalf("off by default: %d sent", n)
	}
	on := `{"category":"weekly_summary","email":true}`
	if code, body := f.setPref(w.ProfA, on); code != http.StatusOK || !strings.Contains(body, `"category":"weekly_summary","email":true`) {
		t.Fatalf("on: %d %s", code, body)
	}
	if code, body := f.setPref(w.ProfB, on); code != http.StatusOK {
		t.Fatalf("B on: %d %s", code, body)
	}
	pa, pb := w.A.Professor.Email, w.B.Professor.Email

	// Before DST (Paris UTC+1): Sunday night and Monday 06:30 nothing; 07:00 one.
	run(utc(3, 22, 22, 0))
	run(utc(3, 23, 5, 30))
	if count(pa) != 0 || count(pb) != 0 {
		t.Fatalf("before 07:00: %d %d", count(pa), count(pb))
	}
	run(utc(3, 23, 6, 0))
	if count(pa) != 1 || count(pb) != 0 {
		t.Fatalf("Paris 07:00: %d, UTC 06:00: %d", count(pa), count(pb))
	}
	// B's zone reaches 07:00 an hour later; the runs again send nothing new.
	run(utc(3, 23, 7, 0))
	run(utc(3, 23, 21, 0))
	run(utc(3, 24, 9, 0)) // Tuesday
	if count(pa) != 1 || count(pb) != 1 {
		t.Fatalf("once a week: %d %d", count(pa), count(pb))
	}
	// After DST (29 March; Paris UTC+2): 07:00 is 05:00 UTC.
	run(utc(3, 30, 4, 59))
	if count(pa) != 1 {
		t.Fatalf("06:59 Paris: %d", count(pa))
	}
	run(utc(3, 30, 5, 0))
	if count(pa) != 2 || count(pb) != 1 {
		t.Fatalf("DST Monday 07:00 Paris: %d %d", count(pa), count(pb))
	}
	// A Monday missed entirely is not caught up on Tuesday.
	run(utc(4, 7, 9, 0))
	if count(pa) != 2 || count(pb) != 1 {
		t.Fatalf("Tuesday catch-up: %d %d", count(pa), count(pb))
	}
	// Concurrent instances on the same Monday: one email each.
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := f.weekly(t, utc(4, 13, 8, 0)); err != nil {
				t.Errorf("concurrent: %v", err)
			}
		})
	}
	wg.Wait()
	if count(pa) != 3 || count(pb) != 2 {
		t.Fatalf("concurrent: %d %d", count(pa), count(pb))
	}
	if n := f.count(t, `SELECT count(*) FROM weekly_summary_sends`); n != 2 {
		t.Errorf("one marker per org and professor: %d", n)
	}
	// Turned off: nothing more.
	if code, body := f.setPref(w.ProfA, `{"category":"weekly_summary","email":false}`); code != http.StatusOK {
		t.Fatalf("off: %d %s", code, body)
	}
	run(utc(4, 20, 8, 0))
	if count(pa) != 3 || count(pb) != 3 {
		t.Fatalf("after off: %d %d", count(pa), count(pb))
	}
	// A disabled account, a disabled membership or an archived org: nothing.
	f.exec(t, `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = $1`, w.B.Professor.ID)
	run(utc(4, 27, 8, 0))
	f.exec(t, `UPDATE org_memberships SET status = 'active' WHERE professor_id = $1`, w.B.Professor.ID)
	f.exec(t, `UPDATE orgs SET archived_at = now() WHERE id = $1`, b)
	run(utc(5, 4, 8, 0))
	f.exec(t, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, b)
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, w.B.Professor.ID)
	run(utc(5, 11, 8, 0))
	if count(pb) != 3 {
		t.Fatalf("inactive: %d", count(pb))
	}
	// RLS: B's scope never sees nor writes A's marker.
	sb := db.Scope{OrgID: b, AccountID: w.B.Professor.ID, Role: db.RoleProfessor}
	_ = withScope(t, f, sb, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM weekly_summary_sends WHERE org_id = $1`, a).Scan(&n); err != nil || n != 0 {
			t.Errorf("B sees A's markers: %d %v", n, err)
		}
		return nil
	})
	if err := withScope(t, f, sb, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO weekly_summary_sends (org_id, account_id, week_start) VALUES ($1, $2, '2030-01-07')`, a, w.B.Professor.ID)
		return err
	}); err == nil {
		t.Error("B wrote a marker in A's org")
	}
}

// TestWeeklySummaryContent (UX12-T07s): the copies to grade (the
// gradebook's rule), the week's sessions and deadlines of the professor's
// active classes in the org, in the org's zone, in the professor's
// language; never a grade, a student's name, an archived class or another
// professor's class. A professor with no active class gets nothing. One
// failing professor does not stop the others and is tried again.
func TestWeeklySummaryContent(t *testing.T) {
	f := newFixture(t)
	w := f.w
	a, prof := w.A.Org.ID, w.A.Professor.ID
	f.exec(t, `UPDATE orgs SET timezone = 'Europe/Paris', name = 'Faculté <Sciences>' WHERE id = $1`, a)
	f.exec(t, `UPDATE accounts SET locale = 'ar' WHERE id = $1`, prof)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'weekly_summary', true)`, prof)
	// Monday 23 Nov 2026, 07:10 Paris (UTC+1): the week runs from
	// 22 Nov 23:00 UTC to 29 Nov 23:00 UTC.
	now := time.Date(2026, 11, 23, 6, 10, 0, 0, time.UTC)
	utc := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, time.UTC) }
	future := now.Add(30 * 24 * time.Hour)

	c1 := f.class(t, a, prof)
	f.exec(t, `UPDATE classes SET title = 'Algo <b>&' WHERE id = $1`, c1)
	_, m1 := f.student(t, a, c1, "active", "active")
	_, m2 := f.student(t, a, c1, "active", "active")
	f.exec(t, `UPDATE accounts SET display_name = 'Zineb Secretname' WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, m1)
	f.exec(t, `UPDATE accounts SET display_name = 'Omar Hiddenname' WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, m2)
	assignment := func(class uuid.UUID, title string, closes time.Time) uuid.UUID {
		id := db.NewID()
		f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', $4, 20, $5)`, id, a, class, title, closes)
		f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, 'open')`, id, a, class)
		return id
	}
	submit := func(class, asg, member uuid.UUID) {
		f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev) VALUES ($1, $2, $3, $4, $5, 1)`, db.NewID(), a, class, asg, member)
	}
	session := func(class uuid.UUID, at time.Time, owner uuid.UUID) {
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
			VALUES ($1, $2, $3, 'planned', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, db.NewID(), a, class, at, at.Add(2*time.Hour), owner)
	}
	// To grade: m1's copy (m2's is graded 17.25) and m1's quiz attempt.
	d1 := assignment(c1, "Devoir <1>", utc(25, 22, 59))
	submit(c1, d1, m1)
	submit(c1, d1, m2)
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 17.25, $5)`, d1, m2, a, c1, prof)
	quiz := db.NewID()
	opens := utc(20, 8, 0)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, published_at, max_points)
		VALUES ($1, $2, $3, 'quiz', 'Quiz final', 'scheduled', $4, $5, $4, 20)`, quiz, a, c1, opens, utc(27, 16, 0))
	f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at)
		VALUES ($1, $2, $3, $4, $5, 1, $6, $7, 'grading', $6)`, db.NewID(), a, c1, quiz, m1, opens, opens.Add(time.Hour))
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state, closes_at) VALUES ($1, $2, $3, 'normal', 'TP SQL', 'open', $4)`, db.NewID(), a, c1, utc(26, 12, 0))
	assignment(c1, "Plus tard", future)
	session(c1, utc(24, 8, 0), prof) // Tuesday 09:00 Paris
	session(c1, utc(20, 8, 0), prof) // last week
	session(c1, utc(30, 8, 0), prof) // next week
	// An archived class of the professor: nothing of it.
	c2 := f.class(t, a, prof)
	f.exec(t, `UPDATE classes SET title = 'Archivée', archived_at = now() WHERE id = $1`, c2)
	_, m3 := f.student(t, a, c2, "active", "active")
	submit(c2, assignment(c2, "Devoir archivé", utc(24, 10, 0)), m3)
	session(c2, utc(24, 10, 0), prof)
	// Another professor of the org, with their own class.
	p2 := f.weeklyProfessor(t, a, "p2@weekly.test")
	c3 := f.class(t, a, p2)
	f.exec(t, `UPDATE classes SET title = 'Classe de P2' WHERE id = $1`, c3)
	_, m4 := f.student(t, a, c3, "active", "active")
	submit(c3, assignment(c3, "Devoir de P2", utc(24, 10, 0)), m4)
	session(c3, utc(24, 10, 0), p2)
	// A professor with no active class: nothing sent, the week claimed.
	f.weeklyProfessor(t, a, "empty@weekly.test")
	// A professor whose email cannot be queued: an error, the others still go.
	bad := f.weeklyProfessor(t, a, "not an address")
	f.class(t, a, bad)

	if err := f.weekly(t, now); err == nil {
		t.Error("the failing professor's error is reported")
	}
	mails := f.weeklyMails(t)
	if len(mails) != 2 {
		t.Fatalf("mails: %+v", mails)
	}
	var mine, theirs mail
	for _, m := range mails {
		switch m.To {
		case w.A.Professor.Email:
			mine = m
		case "p2@weekly.test":
			theirs = m
		default:
			t.Errorf("unexpected recipient %s", m.To)
		}
	}
	d := mine.Data
	if mine.Locale != "ar" || d["org"] != "Faculté <Sciences>" || d["week"] != "23/11/2026" || d["to_grade"] != "2" || d["sessions_count"] != "1" {
		t.Errorf("mine: %+v", mine)
	}
	if !strings.HasSuffix(d["url"], "/workspace/"+a.String()) || !strings.HasSuffix(d["prefs_url"], "/account") {
		t.Errorf("links: %s %s", d["url"], d["prefs_url"])
	}
	if got := mailer.Rows(d["grading"]); len(got) != 1 || got[0]["class"] != "Algo <b>&" || got[0]["count"] != "2" {
		t.Errorf("grading: %s", d["grading"])
	}
	if got := mailer.Rows(d["sessions"]); len(got) != 1 || got[0]["day"] != "2" || got[0]["date"] != "24/11" || got[0]["time"] != "09:00" {
		t.Errorf("sessions: %s", d["sessions"])
	}
	dl := mailer.Rows(d["deadlines"])
	want := [][3]string{{"assignment", "Devoir <1>", "23:59"}, {"lab", "TP SQL", "13:00"}, {"quiz", "Quiz final", "17:00"}}
	if len(dl) != len(want) {
		t.Fatalf("deadlines: %s", d["deadlines"])
	}
	for i, x := range want {
		if dl[i]["kind"] != x[0] || dl[i]["title"] != x[1] || dl[i]["time"] != x[2] || dl[i]["class"] != "Algo <b>&" {
			t.Errorf("deadline %d: %v, want %v", i, dl[i], x)
		}
	}
	raw, _ := json.Marshal(mine)
	for _, never := range []string{"Zineb", "Omar", "Secretname", "17.25", "17,25", "Archivée", "archivé", "P2", "Plus tard"} {
		if strings.Contains(string(raw), never) {
			t.Errorf("the summary holds %q: %s", never, raw)
		}
	}
	if theirs.Data["to_grade"] != "1" || theirs.Locale != "fr" || strings.Contains(theirs.Data["grading"], "Algo") || !strings.Contains(theirs.Data["grading"], "Classe de P2") {
		t.Errorf("theirs: %+v", theirs)
	}
	// Rendered in Arabic: the weekday, the names isolated, the title escaped.
	r, err := mailer.Render("weekly_summary", mine.Locale, mine.Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"الثلاثاء", "<bdi>Algo &lt;b&gt;&amp;</bdi>", "dir=\"rtl\"", "واجب"} {
		if !strings.Contains(r.HTML, s) {
			t.Errorf("html lacks %q", s)
		}
	}
	if !strings.Contains(r.Text, "⁨Algo <b>&⁩") || !strings.Contains(r.Subject, "⁨Faculté <Sciences>⁩") {
		t.Errorf("text or subject not isolated: %q / %q", r.Subject, r.Text)
	}
	fr, err := mailer.Render("weekly_summary", "fr", theirs.Data)
	if err != nil || !strings.Contains(fr.Text, "mar. 24/11 11:00") || !strings.Contains(fr.Text, "Devoir « ⁨Devoir de P2⁩ »") {
		t.Errorf("french: %v %q", err, fr.Text)
	}

	// Markers: the three that worked (the empty professor's included), not
	// the failing one, which is tried again.
	if n := f.count(t, `SELECT count(*) FROM weekly_summary_sends`); n != 3 {
		t.Errorf("markers: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM weekly_summary_sends WHERE account_id = $1`, bad); n != 0 {
		t.Errorf("the failed professor is marked")
	}
	f.exec(t, `UPDATE accounts SET email = 'fixed@weekly.test' WHERE id = $1`, bad)
	if err := f.weekly(t, now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := len(f.weeklyMails(t)); n != 3 {
		t.Errorf("retried: %d mails", n)
	}
}

// TestWeeklySummaryPref (UX12-T07s): the switch is a professor's category,
// set through the preference routes: a student has no such category, an
// impersonation reads and never writes, another account's rows are
// untouched.
func TestWeeklySummaryPref(t *testing.T) {
	f := newFixture(t)
	w := f.w
	body := `{"category":"weekly_summary","email":true}`
	if code, b := f.setPref(w.StudentAC, body); code != http.StatusBadRequest || !strings.Contains(b, "bad_category") {
		t.Errorf("student: %d %s", code, b)
	}
	if code, _ := f.setPref(w.AdminC, body); code != http.StatusBadRequest {
		t.Errorf("admin: %d", code)
	}
	if code, _ := f.setPref(w.ImpersonatingA, body); code != http.StatusForbidden {
		t.Errorf("impersonation: %d", code)
	}
	var found bool
	for _, p := range f.prefs(t, w.ImpersonatingA) {
		if p.Category == notify.CatWeeklySummary {
			found = !p.Email
		}
	}
	if !found {
		t.Error("impersonation reads the switch, off")
	}
	if code, _ := f.setPref(w.ProfA, body); code != http.StatusOK {
		t.Fatalf("on: %d", code)
	}
	if n := f.count(t, `SELECT count(*) FROM notification_prefs WHERE category = 'weekly_summary' AND email`); n != 1 {
		t.Errorf("one row: %d", n)
	}
	for _, p := range f.prefs(t, w.ProfB) {
		if p.Category == notify.CatWeeklySummary && p.Email {
			t.Error("another professor's switch changed")
		}
	}
}
