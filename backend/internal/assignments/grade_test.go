package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

// scoresBody writes a rubric scores document for snapshot s: a level per
// criterion (by index), overrides and comments by criterion index.
func scoresBody(s rubrics.Snapshot, levels []int, points map[int]string, comments map[int]string) string {
	parts := make([]string, 0, len(s.Criteria))
	for i, c := range s.Criteria {
		p := "null"
		if v, ok := points[i]; ok {
			p = v
		}
		parts = append(parts, fmt.Sprintf(`{"criterion_id":%q,"level_id":%q,"points":%s,"comment":%q}`, c.ID, c.Levels[levels[i]].ID, p, comments[i]))
	}
	return fmt.Sprintf(`{"source_id":%q,"attached_at":%q,"criteria":[%s]}`, s.SourceID, s.AttachedAt.Format(time.RFC3339Nano), strings.Join(parts, ","))
}

func gradingQueue(t *testing.T, rec *httptest.ResponseRecorder) assignments.GradingQueue {
	t.Helper()
	var v assignments.GradingQueue
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("queue: %d %s", rec.Code, rec.Body)
	}
	return v
}

type gradeResp struct {
	Student  assignments.GradingRow `json:"student"`
	Ungraded int                    `json:"ungraded"`
}

func gradeOf(t *testing.T, rec *httptest.ResponseRecorder) gradeResp {
	t.Helper()
	var v gradeResp
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	return v
}

// TestAssignmentRubricGrades (M5-T04a): the class's owner grades an
// assignment's students with points or with the assignment's rubric (the
// server's total, capped at the column's points) and a comment, beside the
// gradebook's cell; the grading queue lists the class's students in order
// with their submission, cell, override and feedback and counts the
// ungraded. Refusals: each body's code, a stale snapshot, an override, the
// wrong callers; nothing reaches a student.
func TestAssignmentRubricGrades(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	badr := f.student(t, class)
	var badrMember uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT m.id FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.class_id = $1 AND a.display_name = 'Badr'`, class).Scan(&badrMember); err != nil {
		t.Fatal(err)
	}
	base := "/app/classes/" + class.String() + "/assignments"
	create := func(title string, points int) assignments.Assignment {
		rec := f.do("POST", base, fmt.Sprintf(`{"title":%q,"max_points":%d,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, title, points), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		d := assignment(t, rec)
		if rec := f.do("POST", base+"/"+d.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
		return d
	}
	attach := func(d assignments.Assignment, r rubrics.View) rubrics.Snapshot {
		rec := f.do("PUT", base+"/"+d.ID.String()+"/rubric", `{"rubric_id":"`+r.ID.String()+`"}`, w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("attach: %d %s", rec.Code, rec.Body)
		}
		return attachedOf(t, rec).Rubric.Snapshot
	}
	// d: 20 points, a rubric of 16 (Fond 0/4, Forme 0/12): below its points.
	d := create("Devoir", 20)
	snap := attach(d, f.newRubric(t, rubricBody, w.ProfA))
	one := base + "/" + d.ID.String()
	grade := func(m uuid.UUID, body string, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("PUT", one+"/grades/"+m.String(), body, c)
	}
	withScores := func(points, scores string) string {
		return `{"points":` + points + `,"comment":"COMMENT-SECRET","rubric_scores":` + scores + `}`
	}
	full := scoresBody(snap, []int{1, 1}, nil, map[int]string{1: " Bonne forme. "})

	// Student A submits (text and a file); Badr does not.
	file := f.upload(t, w.StudentAC, "assignment_submission", "rapport.pdf")
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+d.ID.String()+"/submission", `{"rev":0,"text_md":"Mon devoir","file_ids":["`+file.String()+`"]}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Fatalf("submit: %d %s", rec.Code, rec.Body)
	}

	// The queue: by name (Badr, then Student A), the submission's text and file, one ungraded.
	q := gradingQueue(t, f.do("GET", one+"/grading", "", w.ProfA))
	if len(q.Students) != 2 || q.Students[0].MemberID != badrMember || q.Students[1].MemberID != member || q.Ungraded != 1 || q.Rubric == nil ||
		q.Rubric.TotalPoints != 16 || q.Assignment.MaxPoints != 20 || q.Assignment.ID != d.ID {
		t.Fatalf("queue: %+v", q)
	}
	if a := q.Students[1]; a.Submission == nil || a.Submission.TextMD != "Mon devoir" || len(a.Submission.Files) != 1 || a.Submission.Files[0].ID != file ||
		!a.Ungraded || a.Value != nil || a.Override != nil || a.RubricScores != nil {
		t.Fatalf("student A's row: %+v", a)
	}
	if b := q.Students[0]; b.Submission != nil || b.Ungraded {
		t.Fatalf("Badr's row: %+v", b)
	}

	// Who may: the class's owner; another professor 404; a student, the
	// admin, an impersonation 403 (the impersonation reads).
	if rec := f.do("GET", one+"/grading", "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor reads: %d", rec.Code)
	}
	if rec := grade(member, `{"points":10}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor grades: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if rec := f.do("GET", one+"/grading", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s reads: %d", name, rec.Code)
		}
		if rec := grade(member, `{"points":10}`, c); rec.Code != http.StatusForbidden {
			t.Errorf("%s grades: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", one+"/grading", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("an impersonation reads: %d", rec.Code)
	}
	if rec := grade(member, `{"points":10}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
		t.Errorf("an impersonation grades: %d %s", rec.Code, rec.Body)
	}
	if rec := grade(uuid.New(), `{"points":10}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("not a member: %d", rec.Code)
	}
	if rec := f.do("PUT", base+"/"+uuid.NewString()+"/grades/"+member.String(), `{"points":10}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown assignment: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/classes/"+uuid.NewString()+"/assignments/"+d.ID.String()+"/grading", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another class: %d", rec.Code)
	}

	// The body's refusals; nothing written.
	stale := snap
	stale.AttachedAt = stale.AttachedAt.Add(-time.Hour)
	other := snap
	other.Criteria = append([]rubrics.Criterion(nil), snap.Criteria...)
	other.Criteria[0].ID = uuid.New()
	for name, tc := range map[string]struct{ body, want string }{
		"no points":            {`{"comment":"x","points":-1}`, "400 invalid_points"},
		"over the points":      {`{"points":20.5}`, "400 invalid_points"},
		"three decimals":       {`{"points":1.125}`, "400 invalid_points"},
		"a long comment":       {`{"points":1,"comment":"` + strings.Repeat("a", 2001) + `"}`, "400 invalid_comment"},
		"an unknown field":     {`{"points":1,"x":1}`, "400 bad_request"},
		"points not the total": {withScores("15", full), "400 points_mismatch"},
		"an unknown level":     {withScores("null", strings.Replace(full, snap.Criteria[0].Levels[1].ID.String(), uuid.NewString(), 1)), "400 invalid_rubric_scores"},
		"a level of another criterion": {withScores("null", strings.Replace(full, snap.Criteria[0].Levels[1].ID.String(), snap.Criteria[1].Levels[1].ID.String(), 1)),
			"400 invalid_rubric_scores"},
		"an unknown criterion":   {withScores("null", strings.Replace(full, snap.Criteria[0].ID.String(), uuid.NewString(), 1)), "400 invalid_rubric_scores"},
		"a criterion twice":      {withScores("null", strings.Replace(full, snap.Criteria[1].ID.String(), snap.Criteria[0].ID.String(), 1)), "400 invalid_rubric_scores"},
		"a criterion missing":    {withScores("null", `{"source_id":"`+snap.SourceID.String()+`","attached_at":"`+snap.AttachedAt.Format(time.RFC3339Nano)+`","criteria":[]}`), "400 invalid_rubric_scores"},
		"an override over":       {withScores("null", scoresBody(snap, []int{1, 1}, map[int]string{0: "4.5"}, nil)), "400 invalid_rubric_points"},
		"an override negative":   {withScores("null", scoresBody(snap, []int{1, 1}, map[int]string{0: "-1"}, nil)), "400 invalid_rubric_points"},
		"an override 3 decimals": {withScores("null", scoresBody(snap, []int{1, 1}, map[int]string{0: "1.005"}, nil)), "400 invalid_rubric_points"},
		"a long criterion comment": {withScores("null", scoresBody(snap, []int{1, 1}, nil, map[int]string{0: strings.Repeat("é", 1001)})),
			"400 invalid_rubric_comment"},
		"a stale snapshot":   {withScores("null", scoresBody(stale, []int{1, 1}, nil, nil)), "409 rubric_changed"},
		"another rubric":     {withScores("null", strings.Replace(full, snap.SourceID.String(), uuid.NewString(), 1)), "409 rubric_changed"},
		"another snapshot's": {withScores("null", scoresBody(other, []int{1, 1}, nil, nil)), "400 invalid_rubric_scores"},
		"no snapshot named":  {withScores("null", `{"criteria":[]}`), "400 invalid_rubric_scores"},
	} {
		rec := grade(member, tc.body, w.ProfA)
		if got := fmt.Sprintf("%d %s", rec.Code, errCode(rec)); got != tc.want {
			t.Errorf("%s: %s, want %s (%s)", name, got, tc.want, rec.Body)
		}
	}
	if n := f.audits(t, "assignment.graded"); n != 0 {
		t.Fatalf("refusals audited: %d", n)
	}
	var cells int
	_ = f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM grades WHERE assessment_id = $1) + (SELECT count(*) FROM assignment_feedback WHERE assessment_id = $1)`, d.ID).Scan(&cells)
	if cells != 0 {
		t.Fatalf("refusals wrote %d rows", cells)
	}

	// Graded with the rubric: the server's total (4 + 12 = 16, below 20), in the cell.
	g := gradeOf(t, grade(member, withScores("null", full), w.ProfA))
	if g.Student.Value == nil || *g.Student.Value != 16 || g.Student.Comment != "COMMENT-SECRET" || g.Student.RubricScores == nil || g.Ungraded != 0 || g.Student.Ungraded ||
		g.Student.RubricScores.Criteria[1].Comment != "Bonne forme." || g.Student.RubricScores.Criteria[0].Points != nil || g.Student.RubricScores.SourceID != snap.SourceID {
		t.Fatalf("graded: %+v", g)
	}
	var value float64
	if err := f.owner.QueryRow(ctx, `SELECT value::float8 FROM grades WHERE assessment_id = $1 AND member_id = $2`, d.ID, member).Scan(&value); err != nil || value != 16 {
		t.Fatalf("the cell: %v %v", value, err)
	}
	// An override within the criterion (10.5 of 12) and the points sent equal to the total.
	g = gradeOf(t, grade(member, withScores("14.5", scoresBody(snap, []int{1, 1}, map[int]string{1: "10.5"}, nil)), w.ProfA))
	if *g.Student.Value != 14.5 || *g.Student.RubricScores.Criteria[1].Points != 10.5 {
		t.Fatalf("override: %+v", g.Student)
	}
	// Criteria sent in another order: stored in the snapshot's.
	c0, c1 := snap.Criteria[0], snap.Criteria[1]
	rev := fmt.Sprintf(`{"source_id":%q,"attached_at":%q,"criteria":[{"criterion_id":%q,"level_id":%q,"points":null,"comment":""},{"criterion_id":%q,"level_id":%q,"points":null,"comment":""}]}`,
		snap.SourceID, snap.AttachedAt.Format(time.RFC3339Nano), c1.ID, c1.Levels[1].ID, c0.ID, c0.Levels[0].ID)
	if g = gradeOf(t, grade(member, withScores("null", rev), w.ProfA)); *g.Student.Value != 12 || g.Student.RubricScores.Criteria[0].CriterionID != snap.Criteria[0].ID {
		t.Fatalf("another order: %+v", g.Student)
	}
	// The same again writes nothing.
	audits := f.audits(t, "assignment.graded")
	gradeOf(t, grade(member, withScores("null", rev), w.ProfA))
	if f.audits(t, "assignment.graded") != audits || audits != 3 {
		t.Errorf("audits: %d then %d", audits, f.audits(t, "assignment.graded"))
	}
	var meta map[string]any
	if err := f.owner.QueryRow(ctx, `SELECT meta FROM audit_log WHERE action = 'assignment.graded' AND target_id = $1 LIMIT 1`, d.ID).Scan(&meta); err != nil ||
		meta["member"] != member.String() || len(meta) != 1 {
		t.Errorf("audit meta: %v %v", meta, err)
	}

	// Graded: the rubric is kept (T03b's rule).
	if rec := f.do("DELETE", one+"/rubric", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rubric_in_use" {
		t.Errorf("detach once scored: %d %s", rec.Code, rec.Body)
	}

	// Plain points with the rubric attached: no scores kept.
	if g = gradeOf(t, grade(member, `{"points":13.25,"comment":"Sans grille"}`, w.ProfA)); *g.Student.Value != 13.25 || g.Student.RubricScores != nil || g.Student.Comment != "Sans grille" {
		t.Fatalf("plain points: %+v", g.Student)
	}
	// Cleared with a comment kept: the cell empty, the comment stays.
	if g = gradeOf(t, grade(member, `{"comment":"À revoir"}`, w.ProfA)); g.Student.Value != nil || g.Student.Comment != "À revoir" || !g.Student.Ungraded || g.Ungraded != 1 {
		t.Fatalf("cleared, a comment kept: %+v", g)
	}
	// Cleared whole: no cell, no feedback.
	if g = gradeOf(t, grade(member, `{}`, w.ProfA)); g.Student.Value != nil || g.Student.Comment != "" || g.Student.FeedbackAt != nil {
		t.Fatalf("cleared: %+v", g.Student)
	}
	_ = f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM grades WHERE assessment_id = $1) + (SELECT count(*) FROM assignment_feedback WHERE assessment_id = $1)`, d.ID).Scan(&cells)
	if cells != 0 {
		t.Fatalf("cleared: %d rows left", cells)
	}
	// Scores without a comment, then the cell cleared in the gradebook: the
	// feedback row goes (nothing left in it); the same empty grade again
	// writes and audits nothing.
	gradeOf(t, grade(member, `{"comment":"","rubric_scores":`+full+`}`, w.ProfA))
	cellPath := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/grades/" + member.String()
	if rec := f.do("PUT", cellPath, `{"value":null}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("gradebook clear: %d %s", rec.Code, rec.Body)
	}
	_ = f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM grades WHERE assessment_id = $1) + (SELECT count(*) FROM assignment_feedback WHERE assessment_id = $1)`, d.ID).Scan(&cells)
	if cells != 0 {
		t.Fatalf("after the gradebook's clear: %d rows left", cells)
	}
	audits = f.audits(t, "assignment.graded")
	if g = gradeOf(t, grade(member, `{"comment":""}`, w.ProfA)); g.Student.Value != nil || g.Student.FeedbackAt != nil || f.audits(t, "assignment.graded") != audits {
		t.Fatalf("an empty grade again: %+v (%d audits, was %d)", g.Student, f.audits(t, "assignment.graded"), audits)
	}

	// A grade typed in the gradebook over scores: the scores go, the comment stays.
	gradeOf(t, grade(member, withScores("null", full), w.ProfA))
	cell := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/grades/" + member.String()
	if rec := f.do("PUT", cell, `{"value":11}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("gradebook: %d %s", rec.Code, rec.Body)
	}
	q = gradingQueue(t, f.do("GET", one+"/grading", "", w.ProfA))
	if a := q.Students[1]; *a.Value != 11 || a.RubricScores != nil || a.Comment != "COMMENT-SECRET" {
		t.Fatalf("after the gradebook: %+v", a)
	}
	// An override wins: the grade refused, the queue says so.
	override := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/overrides/" + member.String()
	if rec := f.do("PUT", override, `{"value":9,"reason":"Oral"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := grade(member, `{"points":12}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "grade_overridden" {
		t.Errorf("overridden: %d %s", rec.Code, rec.Body)
	}
	q = gradingQueue(t, f.do("GET", one+"/grading", "", w.ProfA))
	if a := q.Students[1]; a.Override == nil || a.Override.Value == nil || *a.Override.Value != 9 || a.Override.Excused || *a.Value != 11 {
		t.Fatalf("overridden row: %+v", a)
	}

	// Without a rubric: scores refused, points taken.
	e := create("Exposé", 10)
	if rec := f.do("PUT", base+"/"+e.ID.String()+"/grades/"+badrMember.String(), withScores("null", full), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "no_rubric" {
		t.Errorf("no rubric: %d %s", rec.Code, rec.Body)
	}
	if g = gradeOf(t, f.do("PUT", base+"/"+e.ID.String()+"/grades/"+badrMember.String(), `{"points":7}`, w.ProfA)); *g.Student.Value != 7 || g.Student.Ungraded {
		t.Fatalf("plain: %+v", g.Student)
	}

	// A rubric above the points (24 on 10): capped at 10.
	c := create("Projet", 10)
	big := attach(c, f.newRubric(t, strings.Replace(rubricBody, `"points":12`, `"points":20`, 1), w.ProfA))
	g = gradeOf(t, f.do("PUT", base+"/"+c.ID.String()+"/grades/"+member.String(), withScores("null", scoresBody(big, []int{1, 1}, nil, nil)), w.ProfA))
	if *g.Student.Value != 10 {
		t.Fatalf("capped: %+v", g.Student)
	}
	if rec := f.do("PUT", base+"/"+c.ID.String()+"/grades/"+member.String(), withScores("24", scoresBody(big, []int{1, 1}, nil, nil)), w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("the uncapped sum sent: %d %s", rec.Code, rec.Body)
	}
	// Below the cap: the sum (4 + 0).
	if g = gradeOf(t, f.do("PUT", base+"/"+c.ID.String()+"/grades/"+member.String(), withScores("4", scoresBody(big, []int{1, 0}, nil, nil)), w.ProfA)); *g.Student.Value != 4 {
		t.Fatalf("below the cap: %+v", g.Student)
	}

	// The column's points changed: a rubric-graded cell follows (the sum 24,
	// capped at the points), the scores stay; lowering under it is refused.
	gradeOf(t, f.do("PUT", base+"/"+c.ID.String()+"/grades/"+member.String(), withScores("null", scoresBody(big, []int{1, 1}, nil, nil)), w.ProfA))
	setPoints := func(p int) *httptest.ResponseRecorder {
		return f.do("PUT", base+"/"+c.ID.String(), fmt.Sprintf(`{"title":"Projet","max_points":%d,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, p), w.ProfA)
	}
	cellOf := func() (float64, bool) {
		var v float64
		var scored bool
		if err := f.owner.QueryRow(ctx, `SELECT g.value::float8, fb.rubric_scores IS NOT NULL FROM grades g JOIN assignment_feedback fb USING (assessment_id, member_id) WHERE g.assessment_id = $1 AND g.member_id = $2`, c.ID, member).Scan(&v, &scored); err != nil {
			t.Fatal(err)
		}
		return v, scored
	}
	if rec := setPoints(30); rec.Code != http.StatusOK {
		t.Fatalf("raise: %d %s", rec.Code, rec.Body)
	}
	if v, scored := cellOf(); v != 24 || !scored {
		t.Errorf("raised to 30: %v %v", v, scored)
	}
	if rec := setPoints(25); rec.Code != http.StatusOK {
		t.Fatalf("lower: %d %s", rec.Code, rec.Body)
	}
	if v, scored := cellOf(); v != 24 || !scored {
		t.Errorf("lowered to 25: %v %v", v, scored)
	}
	if rec := setPoints(20); rec.Code != http.StatusConflict || errCode(rec) != "grades_above_max" {
		t.Errorf("lowered under the grade: %d %s", rec.Code, rec.Body)
	}
	// Lowered with the cell under the new points: computed again, capped at them.
	f.exec(t, `UPDATE grades SET value = 9 WHERE assessment_id = $1 AND member_id = $2`, c.ID, member)
	if rec := setPoints(10); rec.Code != http.StatusOK {
		t.Fatalf("lower to 10: %d %s", rec.Code, rec.Body)
	}
	if v, _ := cellOf(); v != 10 {
		t.Errorf("lowered to 10: %v", v)
	}

	// A snapshot's attached_at carried at the millisecond (a JavaScript Date) still names it.
	m := create("Mémoire", 20)
	ms := attach(m, f.newRubric(t, rubricBody, w.ProfA))
	f.exec(t, `UPDATE assignments SET rubric = jsonb_set(rubric, '{attached_at}', '"2026-04-06T08:00:00.123456Z"') WHERE assessment_id = $1`, m.ID)
	ms.AttachedAt = time.Date(2026, 4, 6, 8, 0, 0, 123000000, time.UTC)
	if g = gradeOf(t, f.do("PUT", base+"/"+m.ID.String()+"/grades/"+member.String(), withScores("null", scoresBody(ms, []int{1, 1}, nil, nil)), w.ProfA)); *g.Student.Value != 16 {
		t.Errorf("the millisecond: %+v", g.Student)
	}

	// Nothing reaches a student through their assignments; their grades
	// (published) carry the overall comment only, the rubric hidden
	// (M5-T05: "Montrer la grille" is off; TestStudentFeedback).
	f.exec(t, `UPDATE assessments SET grades_published_at = now() WHERE id = ANY($1)`, []uuid.UUID{d.ID, c.ID, e.ID})
	for _, ck := range []*http.Cookie{w.StudentAC, badr} {
		rec := f.do("GET", "/app/me/classes/"+class.String()+"/assignments", "", ck)
		if b := rec.Body.String(); rec.Code != http.StatusOK || strings.Contains(b, "COMMENT-SECRET") || strings.Contains(b, "rubric") || strings.Contains(b, "comment") {
			t.Errorf("student's assignments: %d %s", rec.Code, b)
		}
		rec = f.do("GET", "/app/me/classes/"+class.String()+"/grades", "", ck)
		if b := rec.Body.String(); rec.Code != http.StatusOK || strings.Contains(b, "GRILLE-SECRETE") || strings.Contains(b, `"level"`) || strings.Contains(b, "criterion") {
			t.Errorf("student's grades, the rubric hidden: %d %s", rec.Code, b)
		}
	}

	// An archived class: read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := grade(badrMember, `{"points":1}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", one+"/grading", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived read: %d", rec.Code)
	}

}
