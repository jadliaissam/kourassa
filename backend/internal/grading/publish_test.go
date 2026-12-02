package grading_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// Publishing grades (M3-T16).

func (f *bookFixture) publish(body string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("POST", f.path()+"/publish", body, c)
}

func (f *bookFixture) unpublish(body string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("POST", f.path()+"/unpublish", body, c)
}

func publishOf(t *testing.T, rec *httptest.ResponseRecorder) grading.PublishView {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	var v grading.PublishView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

// told counts what a member's account received: grade emails queued and
// grade.published events.
func (f *bookFixture) told(t *testing.T, member uuid.UUID) (mails, events int) {
	t.Helper()
	ctx := context.Background()
	var email, account string
	if err := f.owner.QueryRow(ctx, `SELECT a.email, a.id::text FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.id = $1`, member).Scan(&email, &account); err != nil {
		t.Fatal(err)
	}
	mails = f.count(t, `SELECT count(*) FROM jobs WHERE payload->>'template' = 'grades_published' AND payload->>'to' = $1`, email)
	events = f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "user:"+account, grading.GradePublished)
	// Each publication that tells a student also writes one notification
	// for them (M7-T01a) and its notification.created event.
	bells := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = $2 AND class_id = $3`, account, notify.GradesPublished, f.class)
	created := f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2 AND payload->>'kind' = $3`, "user:"+account, notify.Created, notify.GradesPublished)
	if bells != events || created != events {
		t.Errorf("member %s: %d grade.published events, %d notifications, %d notification.created", member, events, bells, created)
	}
	return mails, events
}

func (f *bookFixture) publishedAt(t *testing.T, col uuid.UUID) *time.Time {
	t.Helper()
	var at *time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT grades_published_at FROM assessments WHERE id = $1`, col).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// TestPublishGrades: one column, then all; each student with something to
// see is told once per action, by an event and one email without a grade.
func TestPublishGrades(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	ctx := context.Background()
	cat := f.category(t, "Examens", 1, 0)
	amina, bilal, chadi := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active"), f.member(t, "Chadi", "active")
	waiting := f.member(t, "Dina", "pending")
	exam := f.manual(t, &cat, 20, nil)
	quiz := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Hour))
	oral := f.manual(t, &cat, 20, nil)
	draft := f.quiz(t, &cat, "draft", "best", 0, f.now)
	f.grade(t, exam, amina, 12)
	f.grade(t, exam, bilal, 8)
	f.attempt(t, quiz, amina, 1, "scored", 5, 10)
	// A French professor with an Arabic name; Amina reads Arabic, Bilal
	// French: each email names him in its own language (docs/plans/NAMES.md
	// decision 7).
	f.exec(t, `UPDATE accounts SET locale = 'fr', display_name_ar = 'الأستاذ أحمد' WHERE id = $1`, w.A.Professor.ID)
	f.exec(t, `UPDATE accounts SET locale = 'ar' WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, amina)
	f.exec(t, `UPDATE accounts SET locale = 'fr' WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, bilal)

	book, _ := f.read(t)
	for _, c := range book.Columns {
		if c.PublishedAt != nil {
			t.Fatalf("published from the start: %+v", c)
		}
	}
	for name, body := range map[string]string{
		"nothing":             `{}`,
		"both":                fmt.Sprintf(`{"all": true, "assessment_ids": [%q]}`, exam),
		"an unknown column":   fmt.Sprintf(`{"assessment_ids": [%q]}`, uuid.New()),
		"a draft quiz":        fmt.Sprintf(`{"assessment_ids": [%q, %q]}`, exam, draft),
		"another class's one": fmt.Sprintf(`{"assessment_ids": [%q]}`, f.otherColumn(t)),
	} {
		if rec := f.publish(body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_columns" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.publishedAt(t, exam) != nil || f.count(t, `SELECT count(*) FROM grade_publications`) != 0 {
		t.Fatal("a refused publish wrote something")
	}

	// The exam: Amina and Bilal have a grade, Chadi nothing yet.
	v := publishOf(t, f.publish(fmt.Sprintf(`{"assessment_ids": [%q, %q]}`, exam, exam), w.ProfA))
	if v.Published != 1 || v.Notified != 2 {
		t.Fatalf("the exam: %d published, %d told", v.Published, v.Notified)
	}
	for _, c := range v.Columns {
		if (c.ID == exam) != (c.PublishedAt != nil) {
			t.Errorf("published_at of %s: %v", c.Title, c.PublishedAt)
		}
	}
	for name, m := range map[string]uuid.UUID{"Amina": amina, "Bilal": bilal} {
		if mails, events := f.told(t, m); mails != 1 || events != 1 {
			t.Errorf("%s: %d emails, %d events", name, mails, events)
		}
	}
	for name, m := range map[string]uuid.UUID{"Chadi (no grade)": chadi, "Dina (pending member)": waiting} {
		if mails, events := f.told(t, m); mails != 0 || events != 0 {
			t.Errorf("%s: %d emails, %d events", name, mails, events)
		}
	}
	// The email names the class, its teacher (in the recipient's language)
	// and the link: no grade.
	var latin string
	if err := f.owner.QueryRow(ctx, `SELECT display_name FROM accounts WHERE id = $1`, w.A.Professor.ID).Scan(&latin); err != nil {
		t.Fatal(err)
	}
	rows, err := f.owner.Query(ctx, `SELECT payload::text FROM jobs WHERE payload->>'template' = 'grades_published'`)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			t.Fatal(err)
		}
		var p struct {
			Locale string            `json:"locale"`
			Data   map[string]string `json:"data"`
		}
		want := map[string]string{"ar": "الأستاذ أحمد", "fr": latin}
		if err := json.Unmarshal([]byte(payload), &p); err != nil || len(p.Data) != 3 || p.Data["class"] != "L3" || p.Data["url"] != "https://kourassa.test/home" ||
			p.Data["professor"] != want[p.Locale] {
			t.Errorf("email payload: %s", payload)
		}
		seen[p.Locale] = true
	}
	if rows.Err() != nil || !seen["ar"] || !seen["fr"] {
		t.Errorf("emails by locale: %v %v", seen, rows.Err())
	}
	// The event carries the class only.
	var ev string
	if err := f.owner.QueryRow(ctx, `SELECT payload::text FROM events WHERE type = $1 LIMIT 1`, grading.GradePublished).Scan(&ev); err != nil || ev != fmt.Sprintf(`{"class": "%s"}`, f.class) {
		t.Errorf("event payload: %s %v", ev, err)
	}
	// The notification: the class, its title, the publication and how many
	// columns; no grade, no score.
	var bell string
	if err := f.owner.QueryRow(ctx, `SELECT payload::text FROM notifications WHERE kind = $1 LIMIT 1`, notify.GradesPublished).Scan(&bell); err != nil {
		t.Fatal(err)
	}
	var b map[string]any
	if err := json.Unmarshal([]byte(bell), &b); err != nil || len(b) != 4 || b["class"] != f.class.String() || b["class_title"] != "L3" || b["columns"] != float64(1) || b["publication"] == nil {
		t.Errorf("notification payload: %s", bell)
	}
	// The action is recorded and audited once.
	var by uuid.UUID
	var students, emails, cols int
	if err := f.owner.QueryRow(ctx, `SELECT published_by, students, emails, cardinality(assessment_ids) FROM grade_publications WHERE class_id = $1`, f.class).Scan(&by, &students, &emails, &cols); err != nil ||
		by != w.A.Professor.ID || students != 2 || emails != 2 || cols != 1 {
		t.Errorf("the publication: by %s, %d students, %d emails, %d columns (%v)", by, students, emails, cols, err)
	}
	if f.audits(t, "gradebook.published") != 1 {
		t.Error("not audited")
	}

	// Again: nothing new, nobody told twice.
	if v = publishOf(t, f.publish(fmt.Sprintf(`{"assessment_ids": [%q]}`, exam), w.ProfA)); v.Published != 0 || v.Notified != 0 {
		t.Errorf("published twice: %+v", v)
	}
	if mails, events := f.told(t, amina); mails != 1 || events != 1 || f.audits(t, "gradebook.published") != 1 || f.count(t, `SELECT count(*) FROM grade_publications`) != 1 {
		t.Errorf("a second publish told again: %d %d", mails, events)
	}

	// All the rest in one action: the closed quiz (Amina's score, a 0 for
	// the two others) and the oral (nobody has anything). One email each.
	v = publishOf(t, f.publish(`{"all": true}`, w.ProfA))
	if v.Published != 2 || v.Notified != 3 {
		t.Fatalf("all: %d published, %d told", v.Published, v.Notified)
	}
	for name, want := range map[string]struct {
		m     uuid.UUID
		mails int
	}{"Amina": {amina, 2}, "Bilal": {bilal, 2}, "Chadi": {chadi, 1}} {
		if mails, events := f.told(t, want.m); mails != want.mails || events != want.mails {
			t.Errorf("%s after publish all: %d emails, %d events, want %d", name, mails, events, want.mails)
		}
	}
	if f.publishedAt(t, quiz) == nil || f.publishedAt(t, oral) == nil || f.publishedAt(t, draft) != nil {
		t.Error("publish all: the quiz and the oral, not the draft")
	}
	if v = publishOf(t, f.publish(`{"all": true}`, w.ProfA)); v.Published != 0 {
		t.Errorf("nothing left to publish: %+v", v)
	}

	// An org that does not send the grade email: the event only.
	f.exec(t, `UPDATE orgs SET grade_email_enabled = false WHERE id = $1`, f.org)
	tp := f.manual(t, &cat, 20, nil)
	f.grade(t, tp, chadi, 15)
	if v = publishOf(t, f.publish(fmt.Sprintf(`{"assessment_ids": [%q]}`, tp), w.ProfA)); v.Published != 1 || v.Notified != 1 {
		t.Fatalf("without the email: %+v", v)
	}
	if mails, events := f.told(t, chadi); mails != 1 || events != 2 {
		t.Errorf("without the email: %d emails, %d events", mails, events)
	}
	if n := f.count(t, `SELECT count(*) FROM grade_publications WHERE emails = 0 AND students = 1`); n != 1 {
		t.Errorf("the publication without emails: %d", n)
	}
}

// TestUnpublishGrades: a publication is undone at any time: the column is a
// draft again, nobody is emailed, the students' screens are told, and the
// automatic release leaves it alone until the professor publishes it again.
func TestUnpublishGrades(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	ctx := context.Background()
	cat := f.category(t, "Examens", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	exam := f.manual(t, &cat, 20, nil)
	quiz := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Hour))
	draft := f.quiz(t, &cat, "draft", "best", 0, f.now)
	f.grade(t, exam, amina, 12)
	f.attempt(t, quiz, amina, 1, "scored", 5, 10)
	f.attempt(t, quiz, bilal, 1, "scored", 7, 10)
	events := func(m uuid.UUID) int {
		var account string
		if err := f.owner.QueryRow(ctx, `SELECT account_id::text FROM class_members WHERE id = $1`, m).Scan(&account); err != nil {
			t.Fatal(err)
		}
		return f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "user:"+account, grading.GradeUnpublished)
	}
	publishOf(t, f.publish(`{"all": true}`, w.ProfA))

	for name, body := range map[string]string{
		"nothing":           `{}`,
		"no column":         `{"assessment_ids": []}`,
		"an unknown column": fmt.Sprintf(`{"assessment_ids": [%q]}`, uuid.New()),
		"a draft quiz":      fmt.Sprintf(`{"assessment_ids": [%q, %q]}`, exam, draft),
	} {
		if rec := f.unpublish(body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_columns" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.publishedAt(t, exam) == nil {
		t.Fatal("a refused withdrawal withdrew")
	}
	// The exam: only Amina had something to see.
	v := publishOf(t, f.unpublish(fmt.Sprintf(`{"assessment_ids": [%q]}`, exam), w.ProfA))
	if v.Published != 1 || v.Notified != 1 || f.publishedAt(t, exam) != nil || f.publishedAt(t, quiz) == nil {
		t.Fatalf("withdrawn: %+v", v)
	}
	for _, c := range v.Columns {
		if c.ID == exam && c.PublishedAt != nil {
			t.Error("the gradebook still says published")
		}
	}
	if events(amina) != 1 || events(bilal) != 0 {
		t.Errorf("told: Amina %d, Bilal %d", events(amina), events(bilal))
	}
	// No email for a withdrawal: the two of the publish, no more.
	if mails, _ := f.told(t, amina); mails != 1 {
		t.Errorf("Amina's emails: %d", mails)
	}
	if f.audits(t, "gradebook.unpublished") != 1 {
		t.Error("not audited")
	}
	// Again: nothing.
	if v = publishOf(t, f.unpublish(fmt.Sprintf(`{"assessment_ids": [%q]}`, exam), w.ProfA)); v.Published != 0 || events(amina) != 1 || f.audits(t, "gradebook.unpublished") != 1 {
		t.Errorf("withdrawn twice: %+v", v)
	}

	// In auto mode the sweeper does not bring a withdrawn quiz back.
	f.exec(t, `UPDATE classes SET grade_release = 'auto' WHERE id = $1`, f.class)
	publishOf(t, f.unpublish(fmt.Sprintf(`{"assessment_ids": [%q]}`, quiz), w.ProfA))
	if err := f.svc.PublishDue(ctx); err != nil {
		t.Fatal(err)
	}
	if f.publishedAt(t, quiz) != nil {
		t.Fatal("the automatic release published a withdrawn quiz again")
	}
	// Published by hand again: a new action, a new email; and the hold is over.
	if v = publishOf(t, f.publish(fmt.Sprintf(`{"assessment_ids": [%q]}`, quiz), w.ProfA)); v.Published != 1 || v.Notified != 2 {
		t.Fatalf("published again: %+v", v)
	}
	if mails, _ := f.told(t, bilal); mails != 2 {
		t.Errorf("Bilal's emails after a second publication: %d", mails)
	}
	if n := f.count(t, `SELECT count(*) FROM assessments WHERE id = $1 AND NOT grades_withheld`, quiz); n != 1 {
		t.Error("still held after a publish by hand")
	}

	// Only the class's owner; an archived class is read-only.
	body := fmt.Sprintf(`{"assessment_ids": [%q]}`, quiz)
	for who, c := range map[string]struct {
		cookie *http.Cookie
		status int
	}{
		"another professor": {w.ProfB, http.StatusNotFound},
		"a student":         {w.StudentAC, http.StatusForbidden},
		"the admin":         {w.AdminC, http.StatusForbidden},
		"an impersonation":  {w.ImpersonatingA, http.StatusForbidden},
	} {
		if rec := f.unpublish(body, c.cookie); rec.Code != c.status {
			t.Errorf("%s: %d, want %d", who, rec.Code, c.status)
		}
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, f.class)
	if rec := f.unpublish(body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if f.publishedAt(t, quiz) == nil {
		t.Error("a refused withdrawal withdrew")
	}
}

// otherColumn is a manual column of another class of the same professor.
func (f *bookFixture) otherColumn(t *testing.T) uuid.UUID {
	t.Helper()
	class, col := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		SELECT $1, org_id, course_id, semester_id, owner_id, 'Autre', $3, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release FROM classes WHERE id = $2`,
		class, f.class, "BCDFGHJK")
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) VALUES ($1, $2, $3, 'manual', 'Autre', 20)`, col, f.org, class)
	return col
}

// TestPublishAccess: only the class's owner publishes.
func TestPublishAccess(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	amina := f.member(t, "Amina", "active")
	col := f.manual(t, nil, 20, nil)
	f.grade(t, col, amina, 12)
	for who, c := range map[string]struct {
		cookie *http.Cookie
		status int
	}{
		"another professor": {w.ProfB, http.StatusNotFound},
		"a student":         {w.StudentAC, http.StatusForbidden},
		"the admin":         {w.AdminC, http.StatusForbidden},
		"an impersonation":  {w.ImpersonatingA, http.StatusForbidden},
		"nobody":            {nil, http.StatusUnauthorized},
	} {
		if rec := f.publish(`{"all": true}`, c.cookie); rec.Code != c.status {
			t.Errorf("%s: %d, want %d", who, rec.Code, c.status)
		}
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, f.class)
	if rec := f.publish(`{"all": true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if f.publishedAt(t, col) != nil {
		t.Fatal("a refused publish published")
	}
	if mails, events := f.told(t, amina); mails != 0 || events != 0 {
		t.Errorf("a refused publish told the student: %d %d", mails, events)
	}
}

// TestAutoRelease: in auto mode a quiz is published by the sweeper once it
// is closed and every attempt is scored; several at once are one action.
func TestAutoRelease(t *testing.T) {
	f := newBookFixture(t)
	ctx := context.Background()
	cat := f.category(t, "Quiz", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	closed := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Hour))
	second := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Minute))
	byHand := f.quiz(t, &cat, "closed", "best", 0, f.now.Add(-time.Second))
	open := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(time.Hour))
	draft := f.quiz(t, &cat, "draft", "best", 0, f.now)
	exam := f.manual(t, &cat, 20, nil)
	f.grade(t, exam, amina, 12)
	f.attempt(t, closed, amina, 1, "scored", 5, 10)
	f.attempt(t, closed, bilal, 1, "submitted", 0, 10)
	f.attempt(t, second, amina, 1, "scored", 8, 10)
	f.attempt(t, open, amina, 1, "scored", 8, 10)
	run := func() {
		t.Helper()
		if err := f.svc.PublishDue(ctx); err != nil {
			t.Fatal(err)
		}
	}

	// Manual mode: the sweeper publishes nothing.
	run()
	for _, c := range []uuid.UUID{closed, second, byHand, open, draft, exam} {
		if f.publishedAt(t, c) != nil {
			t.Fatal("published in manual mode")
		}
	}
	// Auto mode: the fully scored closed quizzes go, in one action; the one
	// with an attempt not scored yet waits.
	f.exec(t, `UPDATE classes SET grade_release = 'auto' WHERE id = $1`, f.class)
	run()
	if f.publishedAt(t, second) == nil || f.publishedAt(t, byHand) == nil {
		t.Fatal("closed and scored quizzes not published")
	}
	for name, c := range map[string]uuid.UUID{"an attempt waits for its score": closed, "still open": open, "a draft": draft, "a manual column": exam} {
		if f.publishedAt(t, c) != nil {
			t.Errorf("%s: published", name)
		}
	}
	var by *uuid.UUID
	var cols int
	if err := f.owner.QueryRow(ctx, `SELECT published_by, cardinality(assessment_ids) FROM grade_publications WHERE class_id = $1`, f.class).Scan(&by, &cols); err != nil || by != nil || cols != 2 {
		t.Errorf("the automatic publication: by %v, %d columns (%v)", by, cols, err)
	}
	// Two quizzes, one email each (both have a grade or a 0 to see).
	for name, m := range map[string]uuid.UUID{"Amina": amina, "Bilal": bilal} {
		if mails, events := f.told(t, m); mails != 1 || events != 1 {
			t.Errorf("%s: %d emails, %d events", name, mails, events)
		}
	}
	if f.audits(t, "gradebook.auto_published") != 1 {
		t.Error("the automatic release is not audited")
	}
	var inOrg int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'gradebook.auto_published' AND org_id IS NOT NULL AND actor_id IS NULL`).Scan(&inOrg)
	if inOrg != 1 {
		t.Error("the automatic release is not audited in the class's org")
	}
	// The last attempt scored: the next run publishes it; then nothing more.
	f.exec(t, `UPDATE attempts SET state = 'scored', score = 4 WHERE assessment_id = $1 AND member_id = $2`, closed, bilal)
	run()
	run()
	if f.publishedAt(t, closed) == nil || f.count(t, `SELECT count(*) FROM grade_publications WHERE class_id = $1`, f.class) != 2 {
		t.Error("the quiz was not published once its last attempt was scored")
	}
	if mails, _ := f.told(t, amina); mails != 2 {
		t.Errorf("Amina: %d emails after two automatic releases", mails)
	}
	// The quiz that closes with the clock; a student's extra time (two more
	// hours) holds it until it is over.
	f.exec(t, `INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 7200, $5)`,
		open, f.org, f.class, bilal, f.w.A.Professor.ID)
	f.now = f.now.Add(2 * time.Hour)
	run()
	if f.publishedAt(t, open) != nil {
		t.Error("published while a student's extension still runs")
	}
	f.now = f.now.Add(2 * time.Hour)
	run()
	if f.publishedAt(t, open) == nil || f.publishedAt(t, exam) != nil || f.publishedAt(t, draft) != nil {
		t.Error("after its close: the quiz, never the manual column or the draft")
	}
	// An archived class is left alone.
	late := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Minute))
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, f.class)
	run()
	if f.publishedAt(t, late) != nil {
		t.Error("an archived class's quiz was published")
	}
}

// TestPublishGradesEmailPref (M7-T01d1, T01d3): a student who turned the
// grades email off, or never turned it on (the default, off), is told by
// the bell and the event, never emailed; one who turned it on is emailed.
func TestPublishGradesEmailPref(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Examens", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	exam := f.manual(t, &cat, 20, nil)
	f.grade(t, exam, amina, 12)
	chadi := f.member(t, "Chadi", "active")
	f.grade(t, exam, bilal, 8)
	f.grade(t, exam, chadi, 10)
	f.exec(t, `UPDATE notification_prefs SET email = false WHERE category = 'grades' AND account_id = (SELECT account_id FROM class_members WHERE id = $1)`, bilal)
	f.exec(t, `DELETE FROM notification_prefs WHERE account_id = (SELECT account_id FROM class_members WHERE id = $1)`, chadi)
	v := publishOf(t, f.publish(fmt.Sprintf(`{"assessment_ids": [%q]}`, exam), w.ProfA))
	if v.Notified != 3 {
		t.Fatalf("told %d", v.Notified)
	}
	if mails, events := f.told(t, amina); mails != 1 || events != 1 {
		t.Errorf("Amina: %d emails, %d events", mails, events)
	}
	if mails, events := f.told(t, bilal); mails != 0 || events != 1 {
		t.Errorf("Bilal (grades email off): %d emails, %d events", mails, events)
	}
	if mails, events := f.told(t, chadi); mails != 0 || events != 1 {
		t.Errorf("Chadi (never set, off by default): %d emails, %d events", mails, events)
	}
	if n := f.count(t, `SELECT emails FROM grade_publications`); n != 1 {
		t.Errorf("the publication counts %d emails", n)
	}
}

// TestPublishGradesClassSwitch (M7-T01d4): a student is emailed about
// published grades only when the org allows it, the class's grades switch
// is on and the student's own is on; the bell and the event always.
func TestPublishGradesClassSwitch(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Examens", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	f.exec(t, `UPDATE notification_prefs SET email = false WHERE category = 'grades' AND account_id = (SELECT account_id FROM class_members WHERE id = $1)`, bilal)
	round := func(classOn bool) {
		t.Helper()
		f.exec(t, `UPDATE classes SET email_grades = $2 WHERE id = $1`, f.class, classOn)
		exam := f.manual(t, &cat, 20, nil)
		f.grade(t, exam, amina, 12)
		f.grade(t, exam, bilal, 8)
		if v := publishOf(t, f.publish(fmt.Sprintf(`{"assessment_ids": [%q]}`, exam), w.ProfA)); v.Notified != 2 {
			t.Fatalf("told %d", v.Notified)
		}
	}
	// The class's switch off, Amina's on: the bell, no email.
	round(false)
	if mails, events := f.told(t, amina); mails != 0 || events != 1 {
		t.Errorf("class off, Amina on: %d emails, %d events", mails, events)
	}
	// The class's switch on: Amina (on) emailed, Bilal (off) not.
	round(true)
	if mails, events := f.told(t, amina); mails != 1 || events != 2 {
		t.Errorf("class on, Amina on: %d emails, %d events", mails, events)
	}
	if mails, events := f.told(t, bilal); mails != 0 || events != 2 {
		t.Errorf("class on, Bilal off: %d emails, %d events", mails, events)
	}
	// The org's switch off still wins over both.
	f.exec(t, `UPDATE orgs SET grade_email_enabled = false WHERE id = $1`, f.org)
	round(true)
	if mails, events := f.told(t, amina); mails != 1 || events != 3 {
		t.Errorf("org off: %d emails, %d events", mails, events)
	}
	if got := f.count(t, `SELECT coalesce(sum(emails), 0)::int FROM grade_publications`); got != 1 {
		t.Errorf("the publications count %d emails", got)
	}
}
