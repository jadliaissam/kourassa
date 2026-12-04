package notify_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

func prefs(t *testing.T, code int, body string) []notify.Pref {
	t.Helper()
	if code != http.StatusOK {
		t.Fatalf("prefs: %d %s", code, body)
	}
	var v struct {
		Prefs []notify.Pref `json:"prefs"`
	}
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	return v.Prefs
}

func (f *fixture) prefs(t *testing.T, c *http.Cookie) []notify.Pref {
	t.Helper()
	rec := f.do("GET", "/app/notifications/prefs", c)
	return prefs(t, rec.Code, rec.Body.String())
}

func (f *fixture) setPref(c *http.Cookie, body string) (int, string) {
	rec := authztest.Request(f.h, "PUT", "/app/notifications/prefs", body, c)
	return rec.Code, rec.Body.String()
}

// TestPrefsRoutes (M7-T01d1, T01d3): each account reads and sets its own
// switch per category, all off by default; a student has five, a professor
// three, the admin none; a
// category the account does not have is 400; impersonation reads, never
// writes; another account's rows are never seen nor changed.
func TestPrefsRoutes(t *testing.T) {
	f := newFixture(t)
	w := f.w
	cats := func(ps []notify.Pref) (out []string) {
		for _, p := range ps {
			out = append(out, p.Category)
		}
		return out
	}
	st := f.prefs(t, w.StudentAC)
	if !slices.Equal(cats(st), []string{"announcements", "grades", "absence", "activity", "join_decisions"}) {
		t.Fatalf("student's categories: %v", st)
	}
	pr := f.prefs(t, w.ProfA)
	if !slices.Equal(cats(pr), []string{"join_requests", "absence", "weekly_summary"}) {
		t.Errorf("professor's: %+v", pr)
	}
	for _, p := range append(st, pr...) {
		if p.Email || p.Default {
			t.Errorf("not off by default: %+v", p)
		}
	}
	if ad := f.prefs(t, w.AdminC); len(ad) != 0 {
		t.Errorf("admin's: %+v", ad)
	}

	code, body := f.setPref(w.StudentAC, `{"category":"activity","email":true}`)
	if got := prefs(t, code, body); !got[3].Email || got[3].Default {
		t.Errorf("activity on: %+v", got)
	}
	code, body = f.setPref(w.StudentAC, `{"category":"grades","email":true}`)
	if got := prefs(t, code, body); !got[1].Email {
		t.Errorf("grades on: %+v", got)
	}
	code, body = f.setPref(w.StudentAC, `{"category":"grades","email":false}`)
	if got := prefs(t, code, body); got[1].Email {
		t.Errorf("grades off: %+v", got)
	}
	// Set again: one row per category.
	f.setPref(w.StudentAC, `{"category":"grades","email":false}`)
	if n := f.count(t, `SELECT count(*) FROM notification_prefs WHERE account_id = $1`, w.StudentA.ID); n != 2 {
		t.Errorf("rows: %d", n)
	}
	for _, c := range []struct {
		cookie *http.Cookie
		body   string
		want   string
	}{
		{w.StudentAC, `{"category":"join_requests","email":true}`, "bad_category"},
		{w.StudentAC, `{"category":"purge_notices","email":true}`, "bad_category"},
		{w.ProfA, `{"category":"join_decisions","email":true}`, "bad_category"},
		{w.ProfA, `{"category":"purge_notices","email":true}`, "bad_category"},
		{w.ProfA, `{"category":"activity","email":true}`, "bad_category"},
		{w.ProfA, `{"category":"nope","email":true}`, "bad_category"},
		{w.AdminC, `{"category":"grades","email":true}`, "bad_category"},
		{w.ProfA, `{"category":"absence"}`, "bad_email"},
	} {
		if code, body := f.setPref(c.cookie, c.body); code != http.StatusBadRequest || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.body, code, body)
		}
	}
	// Impersonating A's professor: reads, never writes.
	w.EnsureImpersonation(t)
	if pr := f.prefs(t, w.ImpersonatingA); len(pr) != 3 {
		t.Errorf("impersonation read: %+v", pr)
	}
	if code, body := f.setPref(w.ImpersonatingA, `{"category":"join_requests","email":true}`); code != http.StatusForbidden || !strings.Contains(body, "read_only_impersonation") {
		t.Errorf("impersonation write: %d %s", code, body)
	}
	if n := f.count(t, `SELECT count(*) FROM notification_prefs WHERE account_id = $1`, w.A.Professor.ID); n != 0 {
		t.Errorf("the impersonated professor's rows: %d", n)
	}
	// The professor's view never shows the student's rows; RLS own rows only.
	if pr := f.prefs(t, w.ProfA); pr[0].Email {
		t.Errorf("professor sees: %+v", pr)
	}
	err := withScope(t, f, db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notification_prefs`).Scan(&n); err != nil || n != 0 {
			t.Errorf("another's rows visible: %d %v", n, err)
		}
		_, err := tx.Exec(ctx, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'grades', true)`, w.StudentA.ID)
		return err
	})
	if err == nil {
		t.Error("wrote another account's preference")
	}
}

func withScope(t *testing.T, f *fixture, s db.Scope, fn func(pgx.Tx) error) error {
	t.Helper()
	return db.InTx(ctx, f.api, s, fn)
}

// TestEmailDefaultsMatch: the Go defaults and the database's agree.
func TestEmailDefaultsMatch(t *testing.T) {
	f := newFixture(t)
	for _, c := range []string{"announcements", "grades", "absence", "activity", "join_requests", "join_decisions"} {
		var on bool
		if err := f.owner.QueryRow(ctx, `SELECT app_email_default($1)`, c).Scan(&on); err != nil {
			t.Fatal(err)
		}
		if on != notify.DefaultEmail(c) {
			t.Errorf("%s: db %v, go %v", c, on, notify.DefaultEmail(c))
		}
	}
}

type mail struct {
	To     string            `json:"to"`
	Locale string            `json:"locale"`
	Data   map[string]string `json:"data"`
}

func (f *fixture) mails(t *testing.T) []mail {
	t.Helper()
	rows, err := f.owner.Query(ctx, `SELECT payload::text FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'notification' ORDER BY payload->>'to'`)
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

// TestNotificationEmails (M7-T01d1, T01d4): an activity notification emails
// only when the class's activity switch is on, and then only the recipients
// who turned activity on (both off by default), active accounts,
// in the recipient's language, with the class, the item and the link; a
// join request emails the professor only when on, linking into the
// notification's org; grades and the join decisions are not sent here.
func TestNotificationEmails(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org := w.A.Org.ID
	class := f.class(t, org, w.A.Professor.ID)
	on, _ := f.student(t, org, class, "active", "active")
	off, _ := f.student(t, org, class, "active", "active")
	defaultOff, _ := f.student(t, org, class, "active", "active")
	f.exec(t, `UPDATE accounts SET locale = 'ar' WHERE id = $1`, on)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'activity', true), ($2, 'activity', false)`, on, off)
	lab := uuid.New()
	run := func(fn func(q *dbq.Queries) error) {
		t.Helper()
		if err := withScope(t, f, db.Scope{OrgID: org, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error { return fn(dbq.New(tx)) }); err != nil {
			t.Fatal(err)
		}
	}
	opened := func() {
		t.Helper()
		run(func(q *dbq.Queries) error {
			_, err := notify.ClassStudents(ctx, q, org, class, nil, notify.LabOpened,
				map[string]any{"class": class, "class_title": "L3 <Info>", "lab": lab, "lab_title": "TP 1"}, w.A.Professor.ID)
			return err
		})
	}
	// The class's activity switch off (the default, M7-T01d4): the bell
	// for all three, no email even for the one who turned activity on.
	opened()
	if ms := f.mails(t); len(ms) != 0 {
		t.Fatalf("class switch off: %+v", ms)
	}
	for _, s := range []uuid.UUID{on, off, defaultOff} {
		if n := len(notifytest.Payloads(t, f.owner, s, notify.LabOpened)); n != 1 {
			t.Errorf("the bell with the class switch off: %d", n)
		}
	}
	// Another class switch on does not open activity.
	notifytest.ClassEmail(t, f.owner, class, true, notify.CatGrades, notify.CatAnnouncements, notify.CatAbsence, notify.CatJoinDecisions)
	opened()
	if ms := f.mails(t); len(ms) != 0 {
		t.Fatalf("activity off, the others on: %+v", ms)
	}
	// The class's activity switch on: only the student who turned it on too.
	notifytest.ClassEmail(t, f.owner, class, true, notify.CatActivity)
	opened()
	ms := f.mails(t)
	if len(ms) != 1 {
		t.Fatalf("mails: %+v (only the one who turned activity on; %v, %v off)", ms, off, defaultOff)
	}
	m := ms[0]
	var onEmail string
	if err := f.owner.QueryRow(ctx, `SELECT email FROM accounts WHERE id = $1`, on).Scan(&onEmail); err != nil {
		t.Fatal(err)
	}
	if m.To != onEmail || m.Locale != "ar" || m.Data["kind"] != "lab.opened" || m.Data["class"] != "L3 <Info>" || m.Data["item"] != "TP 1" ||
		m.Data["url"] != "http://localhost:5173/home/classes/"+class.String()+"/labs/"+lab.String() {
		t.Errorf("mail: %+v", m)
	}
	// It renders in both languages, the item and the class in it.
	for _, loc := range []string{"fr", "ar"} {
		r, err := mailer.Render("notification", loc, m.Data)
		if err != nil || !strings.Contains(r.Text, "TP 1") || !strings.Contains(r.HTML, "L3 &lt;Info&gt;") || strings.Contains(r.Text, "<no value>") {
			t.Errorf("%s: %v %+v", loc, err, r)
		}
	}
	// A disabled account with activity on: no email (and no notification).
	dis, _ := f.student(t, org, class, "active", "disabled")
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'activity', true)`, dis)
	run(func(q *dbq.Queries) error {
		_, err := notify.Accounts(ctx, q, org, &class, []uuid.UUID{dis, on}, notify.QuizExtension,
			map[string]any{"class": class, "class_title": "L3", "quiz": uuid.New(), "quiz_title": "Q"}, uuid.Nil)
		return err
	})
	if ms := f.mails(t); len(ms) != 2 || ms[1].Data["url"] != "http://localhost:5173/home/classes/"+class.String() {
		t.Errorf("after the extension: %+v", ms)
	}

	// A student kind without a class: never emailed (fail closed).
	f.exec(t, `DELETE FROM jobs`)
	run(func(q *dbq.Queries) error {
		_, err := notify.Account(ctx, q, org, nil, on, notify.QuizExtension, map[string]any{"class": class, "class_title": "L3", "quiz": uuid.New(), "quiz_title": "Q"}, uuid.Nil)
		return err
	})
	if n := len(f.mails(t)); n != 0 {
		t.Errorf("a student kind without a class emailed: %d", n)
	}

	// Grades and the join decisions: no notification email here.
	f.exec(t, `DELETE FROM jobs`)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'grades', true)`, on)
	run(func(q *dbq.Queries) error {
		for _, k := range []string{notify.GradesPublished, notify.JoinApproved} {
			if _, err := notify.Account(ctx, q, org, &class, on, k, map[string]any{"class": class, "class_title": "L3"}, uuid.Nil); err != nil {
				return err
			}
		}
		return nil
	})
	if n := f.count(t, `SELECT count(*) FROM jobs`); n != 0 {
		t.Errorf("grades/join decisions queued %d", n)
	}

	// The join request: off by default, then on; the link names the org.
	prof := w.A.Professor.ID
	req := func() {
		run(func(q *dbq.Queries) error {
			_, err := notify.Account(ctx, q, org, &class, prof, notify.JoinRequested, map[string]any{"class": class, "class_title": "L3", "member": uuid.New()}, on)
			return err
		})
	}
	req()
	if n := len(f.mails(t)); n != 0 {
		t.Errorf("join request emailed by default: %d", n)
	}
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'join_requests', true)`, prof)
	// The professor's own switch only: the class's switches play no part.
	notifytest.ClassEmail(t, f.owner, class, false, notify.ClassCategories()...)
	req()
	if ms := f.mails(t); len(ms) != 1 || ms[0].Data["url"] != "http://localhost:5173/workspace/"+org.String()+"/classes/"+class.String() || ms[0].Data["item"] != "" {
		t.Errorf("join request mail: %+v", ms)
	}
}

// TestAbsenceAlertEmails (M7-T07a): the professor's absence.limit_reached
// is in toProfessor: its email follows the professor's own absence switch
// only (never the class's, T01d4 review); the student's alerts need the
// class's absence switch and their own. Each writes one row per item with
// its own payload; the emails carry the count and the limit (never a
// name) and render in fr and ar.
func TestAbsenceAlertEmails(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org := w.A.Org.ID
	prof := w.A.Professor.ID
	class := f.class(t, org, prof)
	st, _ := f.student(t, org, class, "active", "active")
	run := func(kind string, items ...notify.Notice) {
		t.Helper()
		if err := withScope(t, f, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
			_, err := notify.Each(ctx, dbq.New(tx), org, &class, kind, items)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	reached := func(count int) notify.Notice {
		return notify.Notice{Account: prof, Payload: map[string]any{"class": class, "class_title": "L3", "member": uuid.New(), "count": count, "limit": 4}}
	}
	// Every class switch off; the professor's own absence switch off: the
	// bell (one per student), no email.
	notifytest.ClassEmail(t, f.owner, class, false, notify.ClassCategories()...)
	run(notify.AbsenceLimitReached, reached(4), reached(5))
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = 'absence.limit_reached'`, prof); n != 2 {
		t.Errorf("professor's bells: %d", n)
	}
	if ms := f.mails(t); len(ms) != 0 {
		t.Fatalf("emailed with the professor's switch off: %+v", ms)
	}
	// The professor's switch on, the class's still off: one email per student.
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'absence', true)`, prof)
	run(notify.AbsenceLimitReached, reached(4), reached(5))
	ms := f.mails(t)
	if len(ms) != 2 {
		t.Fatalf("professor's emails: %+v", ms)
	}
	counts := map[string]bool{}
	for _, m := range ms {
		counts[m.Data["count"]] = true
		if m.Data["kind"] != "absence.limit_reached" || m.Data["limit"] != "4" || m.Data["url"] != "http://localhost:5173/workspace/"+org.String()+"/classes/"+class.String() {
			t.Errorf("professor's mail: %+v", m)
		}
	}
	if !counts["4"] || !counts["5"] {
		t.Errorf("one email per student, with their count: %v", counts)
	}
	for _, loc := range []string{"fr", "ar"} {
		r, err := mailer.Render("notification", loc, ms[0].Data)
		if err != nil || !strings.Contains(r.Text, "L3") || !strings.Contains(r.Text, ms[0].Data["count"]) || strings.Contains(r.Text, "<no value>") {
			t.Errorf("%s: %v %+v", loc, err, r)
		}
	}

	// The student's: their switch on, the class's off: none; both on: one.
	f.exec(t, `DELETE FROM jobs`)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'absence', true)`, st)
	alert := notify.Notice{Account: st, Payload: map[string]any{"class": class, "class_title": "L3", "count": 3, "limit": 4}}
	run(notify.AbsenceWarning, alert)
	if ms := f.mails(t); len(ms) != 0 {
		t.Fatalf("the class's switch off: %+v", ms)
	}
	notifytest.ClassEmail(t, f.owner, class, true, notify.CatAbsence)
	run(notify.AbsenceWarning, alert)
	run(notify.AbsenceLimit, notify.Notice{Account: st, Payload: map[string]any{"class": class, "class_title": "L3", "count": 4, "limit": 4}})
	ms = f.mails(t)
	if len(ms) != 2 {
		t.Fatalf("student's emails: %+v", ms)
	}
	for _, m := range ms {
		if m.Data["url"] != "http://localhost:5173/home/classes/"+class.String() || m.Data["limit"] != "4" {
			t.Errorf("student's mail: %+v", m)
		}
		for _, loc := range []string{"fr", "ar"} {
			r, err := mailer.Render("notification", loc, m.Data)
			if err != nil || !strings.Contains(r.Text, "L3") || !strings.Contains(r.Text, m.Data["count"]) || strings.Contains(r.Text, "<no value>") || strings.Contains(r.Subject, "Du nouveau") {
				t.Errorf("%s %s: %v %+v", m.Data["kind"], loc, err, r)
			}
		}
	}
}

// TestEachChunks (M7-T07a review): a batch larger than one statement's
// bound goes in chunks in the same transaction: every row written, every
// wanted email queued, the recipients once each.
func TestEachChunks(t *testing.T) {
	defer notify.SetEachChunk(2)()
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	class := f.class(t, org, prof)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'absence', true)`, prof)
	var items []notify.Notice
	for i := range 5 {
		items = append(items, notify.Notice{Account: prof, Payload: map[string]any{"class": class, "class_title": "L3", "member": uuid.New(), "count": 4 + i, "limit": 4}})
	}
	st, _ := f.student(t, org, class, "active", "active")
	items = append(items, notify.Notice{Account: st, Payload: map[string]any{"class": class, "class_title": "L3", "member": uuid.New(), "count": 4, "limit": 4}})
	var to []uuid.UUID
	if err := withScope(t, f, db.Scope{OrgID: org}, func(tx pgx.Tx) (err error) {
		to, err = notify.Each(ctx, dbq.New(tx), org, &class, notify.AbsenceLimitReached, items)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(to) != 2 || !slices.Contains(to, prof) || !slices.Contains(to, st) {
		t.Errorf("recipients: %v", to)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind = 'absence.limit_reached' AND class_id = $1`, class); n != 6 {
		t.Errorf("rows: %d, want 6", n)
	}
	if ms := f.mails(t); len(ms) != 5 {
		t.Errorf("emails: %d, want the professor's 5", len(ms))
	}
}

// TestContentReleasedEmailWithoutTitle (UX6-T01s): a bulk release of several
// sections names none; the email says "new contents (n)" in both languages,
// with no empty quotes, and a single release still names its section.
func TestContentReleasedEmailWithoutTitle(t *testing.T) {
	for _, loc := range []string{"fr", "ar"} {
		many, err := mailer.Render("notification", loc, map[string]string{"kind": "content.released", "class": "L3", "item": "", "sections": "3", "url": "http://x/y"})
		if err != nil {
			t.Fatal(err)
		}
		for name, body := range map[string]string{"text": many.Text, "html": many.HTML} {
			for _, bad := range []string{"«  »", "«»", "« »", "« <bdi></bdi> »", "«<bdi></bdi>»", "<no value>"} {
				if strings.Contains(body, bad) {
					t.Errorf("%s %s: %q in %q", loc, name, bad, body)
				}
			}
			if !strings.Contains(body, "(3)") || !strings.Contains(body, "L3") {
				t.Errorf("%s %s: no count or class: %q", loc, name, body)
			}
		}
		one, err := mailer.Render("notification", loc, map[string]string{"kind": "content.released", "class": "L3", "item": "Chapitre 3", "url": "http://x/y"})
		if err != nil || !strings.Contains(one.Text, "Chapitre 3") || strings.Contains(one.Text, "(") && strings.Contains(one.Text, "()") {
			t.Errorf("%s single: %v %q", loc, err, one.Text)
		}
	}
}
