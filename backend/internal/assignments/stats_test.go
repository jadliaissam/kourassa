package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

type listResp struct {
	Assignments []assignments.Summary    `json:"assignments"`
	Counts      assignments.Counts       `json:"counts"`
	LatePenalty *assignments.LatePenalty `json:"late_penalty"`
}

func listOf(t *testing.T, rec *httptest.ResponseRecorder) listResp {
	t.Helper()
	var v listResp
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	return v
}

// savedAt sets the time of a member's latest save (the database's clock
// stamps it; the service's clock is the fixture's).
func (f fixture) savedAt(t *testing.T, aid, member uuid.UUID, at time.Time) {
	t.Helper()
	f.exec(t, `UPDATE assignment_submissions SET updated_at = $3 WHERE assessment_id = $1 AND member_id = $2`, aid, member, at)
}

func (f fixture) memberNamed(t *testing.T, class uuid.UUID, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT m.id FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.class_id = $1 AND a.display_name = $2`, class, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAssignmentLatePenalty (UX9-T01s): the class's rule (who may set it,
// its refusals, audited once); with it late work is taken and its grade is
// the professor's minus the rule's deduction (kept beside it and shown in
// the grading read, then to the student once published); a grade typed in
// the gradebook drops it; the grade before it bounds the column's points;
// without a rule late work is refused again.
func TestAssignmentLatePenalty(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	badr := f.student(t, class)
	badrMember := f.memberNamed(t, class, "Badr")
	base := "/app/classes/" + class.String() + "/assignments"
	rule := "/app/classes/" + class.String() + "/late-penalty"
	rec := f.do("POST", base, `{"title":"Devoir","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	d := assignment(t, rec)
	one := base + "/" + d.ID.String()
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	save := func(c *http.Cookie, rev int) *httptest.ResponseRecorder {
		return f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+d.ID.String()+"/submission", fmt.Sprintf(`{"rev":%d,"text_md":"Devoir v%d","file_ids":[]}`, rev, rev+1), c)
	}

	// The rule's refusals and callers.
	for _, body := range []string{`{}`, `{"late_penalty":5}`, `{"late_penalty":{"unit":"pts","amount":1,"period":"hour","cap":5}}`,
		`{"late_penalty":{"unit":"points","amount":1,"period":"week","cap":5}}`, `{"late_penalty":{"unit":"points","amount":0,"period":"hour","cap":5}}`,
		`{"late_penalty":{"unit":"points","amount":2,"period":"hour","cap":1}}`, `{"late_penalty":{"unit":"percent","amount":10,"period":"day","cap":120}}`,
		`{"late_penalty":{"unit":"points","amount":1.005,"period":"hour","cap":5}}`, `{"late_penalty":{"unit":"points","amount":1,"period":"hour","cap":1001}}`} {
		if rec := f.do("PUT", rule, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_late_penalty" {
			t.Errorf("rule %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	good := `{"late_penalty":{"unit":"points","amount":1,"period":"hour","cap":5}}`
	if rec := f.do("PUT", rule, good, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor sets the rule: %d", rec.Code)
	}
	for _, c := range []*http.Cookie{w.StudentAC, w.AdminC} {
		if rec := f.do("PUT", rule, good, c); rec.Code != http.StatusForbidden {
			t.Errorf("a student or the admin sets the rule: %d", rec.Code)
		}
	}

	// Without a rule: on time taken, late refused.
	if rec := save(w.StudentAC, 0); rec.Code != http.StatusOK {
		t.Fatalf("on time: %d %s", rec.Code, rec.Body)
	}
	f.savedAt(t, d.ID, member, *f.now)
	*f.now = time.Date(2026, 4, 10, 18, 52, 0, 0, time.UTC) // due 17:00 UTC: 1 h 52 late
	if rec := save(badr, 0); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Fatalf("late without a rule: %d %s", rec.Code, rec.Body)
	}

	// The rule: set, audited once; the same again nothing; listed.
	for range 2 {
		rec := f.do("PUT", rule, good, w.ProfA)
		var v struct {
			LatePenalty *assignments.LatePenalty `json:"late_penalty"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil || v.LatePenalty == nil || *v.LatePenalty != (assignments.LatePenalty{Unit: "points", Amount: 1, Period: "hour", Cap: 5}) {
			t.Fatalf("set the rule: %d %s", rec.Code, rec.Body)
		}
	}
	if n := f.audits(t, "class.late_penalty_set"); n != 1 {
		t.Errorf("audits: %d", n)
	}
	if l := listOf(t, f.do("GET", base, "", w.ProfA)); l.LatePenalty == nil || l.LatePenalty.Cap != 5 {
		t.Errorf("the list's rule: %+v", l.LatePenalty)
	}
	var mine struct {
		LatePenalty *assignments.LatePenalty `json:"late_penalty"`
	}
	if rec := f.do("GET", "/app/me/classes/"+class.String()+"/assignments", "", badr); json.Unmarshal(rec.Body.Bytes(), &mine) != nil || mine.LatePenalty == nil {
		t.Errorf("the student's rule: %s", rec.Body)
	}

	// With it, late work is taken.
	if rec := save(badr, 0); rec.Code != http.StatusOK {
		t.Fatalf("late with a rule: %d %s", rec.Code, rec.Body)
	}
	f.savedAt(t, d.ID, badrMember, *f.now)

	// Graded: the on-time grade as given; the late one minus 2 points (2 started hours).
	if g := gradeOf(t, f.do("PUT", one+"/grades/"+member.String(), `{"points":16}`, w.ProfA)); g.Student.LatePenalty != nil || g.Student.LateMinutes != 0 || *g.Student.Value != 16 {
		t.Errorf("on time: %+v", g.Student)
	}
	g := gradeOf(t, f.do("PUT", one+"/grades/"+badrMember.String(), `{"points":15,"comment":""}`, w.ProfA)).Student
	if g.Value == nil || *g.Value != 13 || g.LatePenalty == nil || *g.LatePenalty != 2 || g.PointsBefore == nil || *g.PointsBefore != 15 ||
		g.LateMinutes != 112 || g.RulePenalty == nil || *g.RulePenalty != 2 {
		t.Fatalf("late: %+v", g)
	}
	// Graded and past the due date: the submission is final.
	if rec := save(badr, 1); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("a late save after the grade: %d %s", rec.Code, rec.Body)
	}
	// Floored at 0.
	if g := gradeOf(t, f.do("PUT", one+"/grades/"+badrMember.String(), `{"points":1.5}`, w.ProfA)).Student; *g.Value != 0 || *g.PointsBefore != 1.5 || g.LatePenalty == nil || *g.LatePenalty != 1.5 {
		t.Errorf("floored (the penalty is what was lost): %+v", g)
	}
	gradeOf(t, f.do("PUT", one+"/grades/"+badrMember.String(), `{"points":15}`, w.ProfA))
	q := gradingQueue(t, f.do("GET", one+"/grading", "", w.ProfA))
	if q.LatePenalty == nil || len(q.Students) != 2 {
		t.Fatalf("queue: %+v", q)
	}
	for _, s := range q.Students {
		if s.MemberID == badrMember && (s.LatePenalty == nil || *s.LatePenalty != 2 || *s.Value != 13 || s.LateMinutes != 112) {
			t.Errorf("queue's late row: %+v", s)
		}
	}
	// With a rubric: its total minus the penalty; the column's points
	// lowered under the total: the new total minus the same penalty.
	rec = f.do("POST", base, `{"title":"Grille","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
	r2 := assignment(t, rec)
	two := base + "/" + r2.ID.String()
	f.do("POST", two+"/open", "", w.ProfA)
	rec = f.do("PUT", two+"/rubric", `{"rubric_id":"`+f.newRubric(t, rubricBody, w.ProfA).ID.String()+`"}`, w.ProfA)
	snap := attachedOf(t, rec).Rubric.Snapshot
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+r2.ID.String()+"/submission", `{"rev":0,"text_md":"Grille","file_ids":[]}`, badr); rec.Code != http.StatusOK {
		t.Fatalf("late rubric save: %d %s", rec.Code, rec.Body)
	}
	f.savedAt(t, r2.ID, badrMember, *f.now)
	rg := gradeOf(t, f.do("PUT", two+"/grades/"+badrMember.String(), `{"comment":"","rubric_scores":`+scoresBody(snap, []int{1, 1}, nil, nil)+`}`, w.ProfA)).Student
	if *rg.Value != 14 || *rg.PointsBefore != 16 || *rg.LatePenalty != 2 {
		t.Fatalf("rubric late: %+v", rg)
	}
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+r2.ID.String(), `{"title":"Grille","max_points":15,"closes_at":"2026-04-10T17:00:00Z"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("points lowered: %d %s", rec.Code, rec.Body)
	}
	for _, s := range gradingQueue(t, f.do("GET", two+"/grading", "", w.ProfA)).Students {
		if s.MemberID == badrMember && (*s.Value != 13 || *s.PointsBefore != 15 || *s.LatePenalty != 2) {
			t.Errorf("rescored: %+v", s)
		}
	}

	// The grade before bounds the column's points: 15 > 14.
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+d.ID.String(), `{"title":"Devoir","max_points":14,"closes_at":"2026-04-10T17:00:00Z"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "grades_above_max" {
		t.Errorf("points under a grade before its penalty: %d %s", rec.Code, rec.Body)
	}

	// Published: the student reads the penalty beside the grade.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", `{"all":true}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	var sv grading.StudentGradesView
	if rec := f.do("GET", "/app/me/classes/"+class.String()+"/grades", "", badr); json.Unmarshal(rec.Body.Bytes(), &sv) != nil {
		t.Fatal(rec.Body)
	}
	found := false
	for _, c := range sv.Columns {
		if c.ID == d.ID {
			found = true
			if c.Feedback == nil || c.Feedback.LatePenalty == nil || *c.Feedback.LatePenalty != 2 || c.Cell.Points == nil || *c.Cell.Points != 13 {
				t.Errorf("the student's column: %+v %+v", c.Cell, c.Feedback)
			}
		}
	}
	if !found {
		t.Fatal("no published column")
	}

	// A grade typed in the gradebook is the grade: the penalty goes (and the blank feedback).
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+d.ID.String()+"/grades/"+badrMember.String(), `{"value":12}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("typed: %d %s", rec.Code, rec.Body)
	}
	var rows int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM assignment_feedback WHERE assessment_id = $1 AND member_id = $2`, d.ID, badrMember).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("a typed grade kept the penalty: %d %v", rows, err)
	}

	// No rule again: late work refused (a second revision).
	if rec := f.do("PUT", rule, `{"late_penalty":null}`, w.ProfA); rec.Code != http.StatusOK || f.audits(t, "class.late_penalty_set") != 2 {
		t.Fatalf("rule removed: %d %s", rec.Code, rec.Body)
	}
	if rec := save(badr, 1); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("late after the rule's removal: %d %s", rec.Code, rec.Body)
	}

	// A percent rule per day: 10% of 20 per started day, capped at 25%.
	pr := &assignments.LatePenalty{Unit: "percent", Amount: 10, Period: "day", Cap: 25}
	if d := pr.Deduction(time.Minute, 20); d != 2 {
		t.Errorf("a minute: %v", d)
	}
	if d := pr.Deduction(49*time.Hour, 20); d != 5 {
		t.Errorf("three days, capped: %v", d)
	}
	if d := (*assignments.LatePenalty)(nil).Deduction(time.Hour, 20); d != 0 {
		t.Errorf("no rule: %v", d)
	}

	// An archived class: the rule is read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("PUT", rule, good, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// TestAssignmentStats (UX9-T01s): the list's per-assignment stats and
// filter counts, and the assignment's KPIs: submitted, late, extensions,
// graded, to grade, not submitted (an extension over among them) and the
// provisional average (an override's value in place, an excused one left
// out).
func TestAssignmentStats(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, member := f.class(t)
	badr := f.student(t, class)
	badrMember := f.memberNamed(t, class, "Badr")
	_, chloe := nt.Student(t, f.owner, w.A.Org.ID, class, "active", "active")
	_, gone := nt.Student(t, f.owner, w.A.Org.ID, class, "removed", "active")
	base := "/app/classes/" + class.String() + "/assignments"
	mk := func(title string, open bool) assignments.Assignment {
		rec := f.do("POST", base, `{"title":"`+title+`","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		d := assignment(t, rec)
		if open {
			if rec := f.do("POST", base+"/"+d.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
				t.Fatal(rec.Body)
			}
		}
		return d
	}
	d := mk("Devoir", true)
	mk("Brouillon", false)
	one := base + "/" + d.ID.String()
	sub := func(c *http.Cookie) {
		t.Helper()
		if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+d.ID.String()+"/submission", `{"rev":0,"text_md":"Devoir","file_ids":[]}`, c); rec.Code != http.StatusOK {
			t.Fatalf("submit: %d %s", rec.Code, rec.Body)
		}
	}
	stats := func() (assignments.Stats, assignments.Counts) {
		t.Helper()
		l := listOf(t, f.do("GET", base, "", w.ProfA))
		var st *assignments.Stats
		for _, x := range l.Assignments {
			if x.Stats == nil {
				t.Fatalf("no stats: %+v", x)
			}
			if x.ID == d.ID {
				st = x.Stats
			}
		}
		// The assignment's read has the same.
		a, _ := json.Marshal(assignment(t, f.do("GET", one, "", w.ProfA)).Stats)
		b, _ := json.Marshal(st)
		if string(a) != string(b) {
			t.Fatalf("the read's stats %s, the list's %s", a, b)
		}
		return *st, l.Counts
	}

	// Nothing yet: 3 active students (the removed one not counted), none submitted.
	if st, c := stats(); st.Students != 3 || st.Submitted != 0 || st.NotSubmitted != 3 || st.Average != nil ||
		c != (assignments.Counts{All: 2, Open: 1, Drafts: 1}) {
		t.Fatalf("empty: %+v %+v", st, c)
	}
	// Student A on time; Chloé and the removed member extended; the rule; Badr late.
	sub(w.StudentAC)
	f.savedAt(t, d.ID, member, *f.now)
	for _, m := range []uuid.UUID{chloe, gone} {
		f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, '2026-04-12T17:00:00Z', $5)`,
			d.ID, m, w.A.Org.ID, class, w.A.Professor.ID)
	}
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/late-penalty", `{"late_penalty":{"unit":"points","amount":1,"period":"hour","cap":5}}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	*f.now = time.Date(2026, 4, 10, 18, 0, 0, 0, time.UTC)
	sub(badr)
	f.savedAt(t, d.ID, badrMember, *f.now)
	if st, c := stats(); st.Submitted != 2 || st.Late != 1 || st.ToGrade != 2 || st.Graded != 0 || st.NotSubmitted != 1 || st.Extensions != 1 ||
		st.NotSubmittedExpired != 0 || c != (assignments.Counts{All: 2, ToGrade: 1, PastDue: 1, Drafts: 1}) {
		t.Fatalf("submitted: %+v %+v", st, c)
	}
	// Graded: A 16, Badr 15 - 1 = 14: average 15. An override of A at 10: 12. Excused: Badr's alone.
	gradeOf(t, f.do("PUT", one+"/grades/"+member.String(), `{"points":16}`, w.ProfA))
	gradeOf(t, f.do("PUT", one+"/grades/"+badrMember.String(), `{"points":15}`, w.ProfA))
	if st, _ := stats(); st.Graded != 2 || st.ToGrade != 0 || st.Average == nil || *st.Average != 15 || st.Averaged != 2 {
		t.Fatalf("graded: %+v", st)
	}
	ov := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/overrides/" + member.String()
	if rec := f.do("PUT", ov, `{"value":10,"excused":false,"reason":"Recalcul"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	if st, _ := stats(); *st.Average != 12 {
		t.Errorf("override: %+v", st)
	}
	if rec := f.do("PUT", ov, `{"value":null,"excused":true,"reason":"Malade"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("excused: %d %s", rec.Code, rec.Body)
	}
	if st, _ := stats(); *st.Average != 14 || st.Averaged != 1 || st.Graded != 2 {
		t.Errorf("excused: %+v", st)
	}
	// Chloé's extension over: not submitted, its extension over.
	*f.now = time.Date(2026, 4, 13, 9, 0, 0, 0, time.UTC)
	if st, _ := stats(); st.NotSubmittedExpired != 1 || st.Extensions != 1 {
		t.Errorf("expired: %+v", st)
	}
	// Another professor 404; a student 403.
	if rec := f.do("GET", base, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	if rec := f.do("GET", base, "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("a student: %d", rec.Code)
	}
}

// TestAssignmentReminders (UX9-T01s): "Relancer" reminds one student who has
// not submitted: a bell (student.reminder with the assignment), audited, once
// per student and assignment per 24 hours (another assignment may), listed
// in the submissions; the refusals; the reminder goes with its assignment.
func TestAssignmentReminders(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	f.student(t, class)
	badrMember := f.memberNamed(t, class, "Badr")
	badrAccount := uuid.Nil
	if err := f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, badrMember).Scan(&badrAccount); err != nil {
		t.Fatal(err)
	}
	_, off := nt.Student(t, f.owner, w.A.Org.ID, class, "active", "disabled")
	base := "/app/classes/" + class.String() + "/assignments"
	mk := func(title string) string {
		rec := f.do("POST", base, `{"title":"`+title+`","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		return base + "/" + assignment(t, rec).ID.String()
	}
	one := mk("Devoir 1")
	remind := func(path string, m uuid.UUID, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("POST", path+"/reminders/"+m.String(), "", c)
	}
	if rec := remind(one, badrMember, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "assignment_draft" {
		t.Errorf("a draft: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+one[len(base)+1:]+"/submission", `{"rev":0,"text_md":"Rendu","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []struct {
		m      uuid.UUID
		cookie *http.Cookie
		code   int
		err    string
	}{
		{member, w.ProfA, http.StatusConflict, "already_submitted"},
		{off, w.ProfA, http.StatusConflict, "account_disabled"},
		{uuid.New(), w.ProfA, http.StatusNotFound, "not_found"},
		{badrMember, w.ProfB, http.StatusNotFound, "not_found"},
		{badrMember, w.StudentAC, http.StatusForbidden, ""},
		{badrMember, w.AdminC, http.StatusForbidden, ""},
	} {
		if rec := remind(one, c.m, c.cookie); rec.Code != c.code || (c.err != "" && errCode(rec) != c.err) {
			t.Errorf("remind %v: %d %s", c, rec.Code, rec.Body)
		}
	}
	// Sent: 201, the bell, the audit; the same again 429 with Retry-After.
	rec := remind(one, badrMember, w.ProfA)
	var v assignments.Reminder
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil || !v.NextAt.Equal(v.SentAt.Add(24*time.Hour)) {
		t.Fatalf("remind: %d %s", rec.Code, rec.Body)
	}
	p := nt.Payloads(t, f.owner, badrAccount, notify.StudentReminder)
	if len(p) != 1 {
		t.Fatalf("bells: %v", p)
	}
	nt.Keys(t, p[0], "class", "class_title", "assignment", "assignment_title")
	if p[0]["assignment_title"] != "Devoir 1" || f.audits(t, "assignment.reminder_sent") != 1 {
		t.Errorf("payload %v, audits %d", p[0], f.audits(t, "assignment.reminder_sent"))
	}
	if rec := remind(one, badrMember, w.ProfA); rec.Code != http.StatusTooManyRequests || errCode(rec) != "reminder_too_soon" || rec.Header().Get("Retry-After") != "86400" {
		t.Errorf("again: %d %s %q", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	// Listed in the submissions.
	var subs struct{ Students []assignments.Row }
	if rec := f.do("GET", one+"/submissions", "", w.ProfA); json.Unmarshal(rec.Body.Bytes(), &subs) != nil {
		t.Fatal(rec.Body)
	}
	for _, s := range subs.Students {
		if (s.MemberID == badrMember) != (s.RemindedAt != nil) {
			t.Errorf("reminded_at: %+v", s)
		}
	}
	// Another assignment: its own reminder; not yet seen: 409.
	two := mk("Devoir 2")
	f.do("POST", two+"/open", "", w.ProfA)
	if rec := remind(two, badrMember, w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("another assignment: %d %s", rec.Code, rec.Body)
	}
	three := mk("Devoir 3")
	f.do("POST", three+"/open", "", w.ProfA)
	f.exec(t, `UPDATE assignments SET opens_at = '2026-05-01T00:00:00Z' WHERE assessment_id = $1`, uuid.MustParse(three[len(base)+1:]))
	if rec := remind(three, badrMember, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "assignment_not_open" {
		t.Errorf("unseen: %d %s", rec.Code, rec.Body)
	}
	// A day later: again.
	*f.now = f.now.Add(24*time.Hour + time.Minute)
	if rec := remind(one, badrMember, w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("a day later: %d %s", rec.Code, rec.Body)
	}
	// The assignment's reminders go with it.
	if rec := f.do("DELETE", two, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM student_reminders WHERE assessment_id IS NOT NULL`).Scan(&n); err != nil || n != 2 {
		t.Errorf("reminders left: %d %v", n, err)
	}
	// An archived class: read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	*f.now = f.now.Add(48 * time.Hour)
	if rec := remind(one, badrMember, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}
