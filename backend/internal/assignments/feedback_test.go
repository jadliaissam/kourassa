package assignments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// TestStudentFeedback (M5-T05): once an assignment's grades are published,
// its student reads their overall comment beside the grade; each
// criterion's level, points and comment only while the professor shows the
// rubric ("Montrer la grille"); nothing before the publication or after its
// withdrawal; a classmate reads only their own; who may set the toggle.
func TestStudentFeedback(t *testing.T) {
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
	// 10 points, a rubric of 16 (Fond 0/4, Forme 0/12): this grade is capped.
	rec := f.do("POST", base, `{"title":"Devoir","max_points":10,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	d := assignment(t, rec)
	one := base + "/" + d.ID.String()
	if d.ShowRubric {
		t.Fatal("show_rubric on by default")
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec = f.do("PUT", one+"/rubric", `{"rubric_id":"`+f.newRubric(t, rubricBody, w.ProfA).ID.String()+`"}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("attach: %d %s", rec.Code, rec.Body)
	}
	snap := attachedOf(t, rec).Rubric.Snapshot
	// Student A: the rubric (Bien 4, Bien with Forme overridden to 9.5: 13.5,
	// capped at 10) and comments; Badr: points and a comment.
	scores := scoresBody(snap, []int{1, 1}, map[int]string{1: "9.5"}, map[int]string{0: "Fond solide.", 1: "Soignez la forme."})
	if rec := f.do("PUT", one+"/grades/"+member.String(), `{"comment":"Bon travail, Student A.","rubric_scores":`+scores+`}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade A: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one+"/grades/"+badrMember.String(), `{"points":6,"comment":"Pour Badr."}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade Badr: %d %s", rec.Code, rec.Body)
	}

	raw := func(c *http.Cookie) string {
		t.Helper()
		rec := f.do("GET", "/app/me/classes/"+class.String()+"/grades", "", c)
		if rec.Code != http.StatusOK {
			t.Fatalf("grades: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	column := func(c *http.Cookie) *grading.StudentColumn {
		t.Helper()
		var v grading.StudentGradesView
		if err := json.Unmarshal([]byte(raw(c)), &v); err != nil {
			t.Fatal(err)
		}
		for i := range v.Columns {
			if v.Columns[i].ID == d.ID {
				return &v.Columns[i]
			}
		}
		return nil
	}
	nothing := func(when string) {
		t.Helper()
		for _, c := range []*http.Cookie{w.StudentAC, badr} {
			if body := raw(c); strings.Contains(body, d.ID.String()) || strings.Contains(body, "Bon travail") || strings.Contains(body, "Pour Badr") ||
				strings.Contains(body, "Fond solide") || strings.Contains(body, "GRILLE-SECRETE") {
				t.Fatalf("%s: feedback reached a student: %s", when, body)
			}
		}
	}
	nothing("a draft")

	// The toggle: the class's owner only; a boolean.
	set := func(body string, c *http.Cookie) (int, string) {
		rec := f.do("PUT", one+"/show-rubric", body, c)
		return rec.Code, errCode(rec)
	}
	if code, _ := set(`{"show_rubric":true}`, w.ProfB); code != http.StatusNotFound {
		t.Errorf("another professor: %d", code)
	}
	if code, _ := set(`{"show_rubric":true}`, w.ImpersonatingA); code != http.StatusForbidden {
		t.Errorf("an impersonation: %d", code)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if code, _ := set(`{"show_rubric":true}`, c); code != http.StatusForbidden {
			t.Errorf("%s: %d", name, code)
		}
	}
	for _, body := range []string{`{}`, `{"show_rubric":null}`, `{"show_rubric":"yes"}`} {
		if code, ec := set(body, w.ProfA); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, code, ec)
		}
	}
	for range 2 { // the same value again writes nothing
		if code, ec := set(`{"show_rubric":true}`, w.ProfA); code != http.StatusOK {
			t.Fatalf("set: %d %s", code, ec)
		}
	}
	if n := f.audits(t, "assignment.show_rubric_set"); n != 1 {
		t.Errorf("audits after setting twice: %d, want 1", n)
	}
	if rec := f.do("GET", one, "", w.ProfA); !assignment(t, rec).ShowRubric {
		t.Error("the professor's read: show_rubric off")
	}
	nothing("a draft shown")

	// Published (the toggle on): the comment and the detail, each their own.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", fmt.Sprintf(`{"assessment_ids":[%q]}`, d.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	a := column(w.StudentAC)
	if a == nil || a.Feedback == nil || a.Feedback.Comment != "Bon travail, Student A." || a.Feedback.Rubric == nil {
		t.Fatalf("student A's feedback: %+v", a)
	}
	if r := a.Feedback.Rubric; r.Title != "GRILLE-SECRETE" || len(r.Criteria) != 2 || r.Total != 13.5 || !r.Capped ||
		r.Criteria[0].Title != "Fond" || r.Criteria[0].Level != "Bien" || r.Criteria[0].Points != 4 || r.Criteria[0].MaxPoints != 4 || r.Criteria[0].Comment != "Fond solide." ||
		r.Criteria[1].Title != "Forme" || r.Criteria[1].Points != 9.5 || r.Criteria[1].MaxPoints != 12 || r.Criteria[1].Comment != "Soignez la forme." {
		t.Errorf("student A's rubric: %+v", r)
	}
	if v := a.Cell.Value; v == nil || *v != 20 {
		t.Errorf("student A's cell: %+v", a.Cell)
	}
	body := raw(w.StudentAC)
	for _, leak := range []string{"Pour Badr", snap.SourceID.String(), snap.Criteria[0].ID.String(), snap.Criteria[0].Levels[1].ID.String(), "level_id", "source_id"} {
		if strings.Contains(body, leak) {
			t.Errorf("student A's read holds %q", leak)
		}
	}
	b := column(badr)
	if b == nil || b.Feedback == nil || b.Feedback.Comment != "Pour Badr." || b.Feedback.Rubric != nil {
		t.Fatalf("Badr's feedback (plain points): %+v", b)
	}
	if strings.Contains(raw(badr), "Bon travail") || strings.Contains(raw(badr), "Fond solide") {
		t.Error("Badr reads student A's feedback")
	}

	// An override: the comment only (the detail would contradict the grade); removed, the detail again.
	cellPath := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String() + "/overrides/" + member.String()
	if rec := f.do("PUT", cellPath, `{"value":8,"reason":"Oral"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	if a := column(w.StudentAC); a == nil || a.Feedback == nil || a.Feedback.Comment != "Bon travail, Student A." || a.Feedback.Rubric != nil || !a.Cell.Overridden {
		t.Fatalf("overridden: %+v", a)
	}
	if rec := f.do("DELETE", cellPath, "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override removed: %d %s", rec.Code, rec.Body)
	}
	if a := column(w.StudentAC); a == nil || a.Feedback == nil || a.Feedback.Rubric == nil {
		t.Fatalf("override removed: %+v", a)
	}

	// The toggle off: the comment only.
	if code, ec := set(`{"show_rubric":false}`, w.ProfA); code != http.StatusOK {
		t.Fatalf("unset: %d %s", code, ec)
	}
	if a := column(w.StudentAC); a == nil || a.Feedback == nil || a.Feedback.Comment != "Bon travail, Student A." || a.Feedback.Rubric != nil {
		t.Fatalf("toggle off: %+v", a)
	}
	if body := raw(w.StudentAC); strings.Contains(body, "Fond solide") || strings.Contains(body, "GRILLE-SECRETE") {
		t.Errorf("toggle off, the detail sent: %s", body)
	}

	// A grade typed in the gradebook drops the scores: the comment stays.
	if code, _ := set(`{"show_rubric":true}`, w.ProfA); code != http.StatusOK {
		t.Fatal(code)
	}
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+d.ID.String()+"/grades/"+member.String(), `{"value":7}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("gradebook grade: %d %s", rec.Code, rec.Body)
	}
	if a := column(w.StudentAC); a == nil || a.Feedback == nil || a.Feedback.Comment != "Bon travail, Student A." || a.Feedback.Rubric != nil {
		t.Fatalf("after a typed grade: %+v", a)
	}
	// No comment and no shown detail: no feedback at all.
	if rec := f.do("PUT", one+"/grades/"+badrMember.String(), `{"points":6,"comment":""}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade Badr: %d %s", rec.Code, rec.Body)
	}
	if b := column(badr); b == nil || b.Feedback != nil {
		t.Errorf("Badr without a comment: %+v", b)
	}

	// Withdrawn: nothing again.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/unpublish", fmt.Sprintf(`{"assessment_ids":[%q]}`, d.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	nothing("withdrawn")

	// An archived class: the toggle is read only.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if code, ec := set(`{"show_rubric":false}`, w.ProfA); code != http.StatusConflict || ec != "class_read_only" {
		t.Errorf("archived: %d %s", code, ec)
	}
}
