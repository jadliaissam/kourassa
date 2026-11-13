package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// book reads the class's gradebook as its owner.
func (f fixture) book(t *testing.T, class uuid.UUID) grading.GradebookView {
	t.Helper()
	rec := f.do("GET", "/app/classes/"+class.String()+"/gradebook", "", f.w.ProfA)
	var v grading.GradebookView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("gradebook: %d %s", rec.Code, rec.Body)
	}
	return v
}

// labColumns are the gradebook's columns of a lab.
func labColumns(v grading.GradebookView, lab uuid.UUID) []grading.BookColumnView {
	var out []grading.BookColumnView
	for _, c := range v.Columns {
		if c.LabID != nil && *c.LabID == lab {
			out = append(out, c)
		}
	}
	return out
}

// cellOf is a student's cell of a column in the gradebook.
func cellOf(t *testing.T, v grading.GradebookView, col, member uuid.UUID) grading.Cell {
	t.Helper()
	for j, c := range v.Columns {
		if c.ID != col {
			continue
		}
		for _, s := range v.Students {
			if s.MemberID == member {
				return s.Cells[j]
			}
		}
	}
	t.Fatalf("no cell for %s / %s", col, member)
	return grading.Cell{}
}

func (f fixture) category(t *testing.T, class uuid.UUID, name string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/classes/"+class.String()+"/grade-categories", fmt.Sprintf(`{"name":%q,"weight":1}`, name), f.w.ProfA)
	var v grading.View
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("category: %d %s", rec.Code, rec.Body)
	}
	for _, c := range v.Categories {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatal("category not created")
	return uuid.Nil
}

// myGrades are the columns a student sees in their Grades tab.
func (f fixture) myGrades(t *testing.T, class uuid.UUID, c *http.Cookie) grading.StudentGradesView {
	t.Helper()
	rec := f.do("GET", "/app/me/classes/"+class.String()+"/grades", "", c)
	var v grading.StudentGradesView
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("my grades: %d %s", rec.Code, rec.Body)
	}
	return v
}

// TestLabGrade (M4-T07): grading a lab creates exactly one manual column of
// 20 points in the category, named after the lab; an ungraded lab has none.
// The grades typed through the lab (the gradebook's cell route) are the
// gradebook's; the column follows the lab's title, is missing after the
// lab's end, takes overrides, is published and withdrawn like any column
// and reaches the student once published. The grade's removal and the
// lab's deletion keep the grades (409). Access as the lab's writes.
func TestLabGrade(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, open, _ := f.class(t, "LBGRADEA")
	tp := f.category(t, class, "TP")
	exam := f.category(t, class, "Examen")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, `{"title":"TP 1","kind":"normal","session_id":null}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	created := lab(t, rec)
	lid := created.ID
	one := base + "/" + lid.String()
	amal, amalID := f.liveMember(t, class, nil)
	_, badrID := f.liveMember(t, class, nil)
	gradeBody := func(cat uuid.UUID) string { return fmt.Sprintf(`{"category_id":%q}`, cat) }

	// An ungraded lab adds no column.
	if created.Grade != nil || len(labColumns(f.book(t, class), lid)) != 0 || len(f.book(t, class).Columns) != 0 {
		t.Fatalf("an ungraded lab: %+v", created.Grade)
	}

	// Refused: another class's category, anyone but the owner.
	if rec := f.do("PUT", one+"/grade", gradeBody(uuid.New()), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_category" {
		t.Errorf("an unknown category: %d %s", rec.Code, rec.Body)
	}
	colleague := f.colleague(t)
	for name, c := range map[string]*http.Cookie{"a colleague": colleague, "another org": w.ProfB} {
		for _, m := range []string{"PUT", "DELETE"} {
			if rec := f.do(m, one+"/grade", gradeBody(tp), c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d %s", name, m, rec.Code, rec.Body)
			}
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": amal, "another student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		for _, m := range []string{"PUT", "DELETE"} {
			if rec := f.do(m, one+"/grade", gradeBody(tp), c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d %s", name, m, rec.Code, rec.Body)
			}
		}
	}
	if len(f.book(t, class).Columns) != 0 {
		t.Fatal("a refused grading created a column")
	}

	// Graded in TP: exactly one column, 20 points, the lab's title.
	rec = f.do("PUT", one+"/grade", gradeBody(tp), w.ProfA)
	g := lab(t, rec).Grade
	if rec.Code != http.StatusOK || g == nil || g.CategoryID == nil || *g.CategoryID != tp || g.PublishedAt != nil {
		t.Fatalf("graded: %d %s", rec.Code, rec.Body)
	}
	col := g.ColumnID
	cols := labColumns(f.book(t, class), lid)
	if len(cols) != 1 || cols[0].ID != col || cols[0].Kind != grading.KindManual || cols[0].MaxPoints != 20 || cols[0].Title != "TP 1" ||
		cols[0].CategoryID == nil || *cols[0].CategoryID != tp || cols[0].ClosesAt != nil {
		t.Fatalf("the column: %+v", cols)
	}
	// Again: nothing new. Another category: moved, audited.
	f.do("PUT", one+"/grade", gradeBody(tp), w.ProfA)
	if n := f.audits(t, "lab.graded"); n != 1 {
		t.Errorf("lab.graded: %d", n)
	}
	if g := lab(t, f.do("PUT", one+"/grade", gradeBody(exam), w.ProfA)).Grade; g == nil || g.ColumnID != col || *g.CategoryID != exam {
		t.Fatalf("moved: %+v", g)
	}
	if n := f.audits(t, "lab.graded"); n != 2 || len(f.book(t, class).Columns) != 1 {
		t.Errorf("moved: %d audits", n)
	}
	f.do("PUT", one+"/grade", gradeBody(tp), w.ProfA)
	// Without a category: shown, not counted.
	if g := lab(t, f.do("PUT", one+"/grade", `{"category_id":null}`, w.ProfA)).Grade; g == nil || g.CategoryID != nil {
		t.Fatalf("no category: %+v", g)
	}
	f.do("PUT", one+"/grade", gradeBody(tp), w.ProfA)

	// The title follows the lab's.
	if rec := f.do("PUT", one, `{"title":"TP 1 — SQL","body_md":"","opens_at":"","closes_at":""}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body)
	}
	if c := labColumns(f.book(t, class), lid); c[0].Title != "TP 1 — SQL" {
		t.Errorf("the title: %q", c[0].Title)
	}
	// The gradebook does not change or delete the lab's column.
	colPath := "/app/classes/" + class.String() + "/gradebook/columns/" + col.String()
	if rec := f.do("PUT", colPath, `{"title":"x","category_id":null,"max_points":20,"closes_at":null}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_column" {
		t.Errorf("the gradebook's update: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", colPath, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_column" {
		t.Errorf("the gradebook's delete: %d %s", rec.Code, rec.Body)
	}

	// A grade typed from the lab (the gradebook's cell route) is the gradebook's.
	if rec := f.do("PUT", colPath+"/grades/"+amalID.String(), `{"value":14.5}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("a grade: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", colPath+"/grades/"+amalID.String(), `{"value":21}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_value" {
		t.Errorf("over 20: %d %s", rec.Code, rec.Body)
	}
	v := f.book(t, class)
	if c := cellOf(t, v, col, amalID); c.Status != "graded" || *c.Value != 14.5 || *c.Points != 14.5 {
		t.Errorf("Amal's cell: %+v", c)
	}
	if c := cellOf(t, v, col, badrID); c.Status != "pending" {
		t.Errorf("Badr's cell before the lab's end: %+v", c)
	}
	if n := f.audits(t, "gradebook.grade_set"); n != 1 {
		t.Errorf("gradebook.grade_set: %d", n)
	}

	// The lab's end: open with a due date (pending), then past it (missing).
	if rec := f.do("PUT", one, fmt.Sprintf(`{"title":"TP 1 — SQL","body_md":"","opens_at":"","closes_at":%q}`, wall(t, 48*time.Hour)), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("due date: %d %s", rec.Code, rec.Body)
	}
	f.do("POST", one+"/open", "", w.ProfA)
	if c := cellOf(t, f.book(t, class), col, badrID); c.Status != "pending" {
		t.Errorf("before the due date: %+v", c)
	}
	f.exec(t, `UPDATE labs SET closes_at = now() - interval '1 minute' WHERE id = $1`, lid)
	v = f.book(t, class)
	if c := cellOf(t, v, col, badrID); c.Status != "missing" || *c.Value != 0 {
		t.Errorf("after the due date: %+v", c)
	}
	if c := labColumns(v, lid)[0]; c.State != "closed" || c.ClosesAt == nil {
		t.Errorf("the column after the due date: %+v", c)
	}
	// An override on the missing cell.
	if rec := f.do("PUT", colPath+"/overrides/"+badrID.String(), `{"value":10,"excused":false,"reason":"rendu par mail"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	if c := cellOf(t, f.book(t, class), col, badrID); c.Status != "graded" || *c.Value != 10 || !c.Overridden {
		t.Errorf("overridden: %+v", c)
	}

	// Published: the student sees it; withdrawn: no longer.
	if len(f.myGrades(t, class, amal).Columns) != 0 {
		t.Fatal("a draft column reached the student")
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/publish", fmt.Sprintf(`{"assessment_ids":[%q]}`, col), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	if g := lab(t, f.do("GET", one, "", w.ProfA)).Grade; g == nil || g.PublishedAt == nil {
		t.Errorf("the lab's grade published: %+v", g)
	}
	mine := f.myGrades(t, class, amal)
	if len(mine.Columns) != 1 || mine.Columns[0].ID != col || mine.Columns[0].Cell.Value == nil || *mine.Columns[0].Cell.Value != 14.5 {
		t.Fatalf("the student's grades: %+v", mine.Columns)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/gradebook/unpublish", fmt.Sprintf(`{"assessment_ids":[%q]}`, col), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	if len(f.myGrades(t, class, amal).Columns) != 0 {
		t.Error("a withdrawn column still reaches the student")
	}

	// Grades held: the grade is not removed (409), the column stays.
	if rec := f.do("DELETE", one+"/grade", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_grades" {
		t.Errorf("removed with grades: %d %s", rec.Code, rec.Body)
	}
	f.do("PUT", colPath+"/grades/"+amalID.String(), `{"value":null}`, w.ProfA)
	if rec := f.do("DELETE", one+"/grade", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_grades" {
		t.Errorf("removed with an override: %d %s", rec.Code, rec.Body)
	}
	f.do("DELETE", colPath+"/overrides/"+badrID.String(), "", w.ProfA)
	// A rattrapage column holds it too.
	rec = f.do("POST", "/app/classes/"+class.String()+"/gradebook/columns", fmt.Sprintf(`{"title":"Ratt","category_id":null,"max_points":20,"closes_at":null,"replaces_id":%q}`, col), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("rattrapage: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/grade", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_rattrapage" {
		t.Errorf("removed with a rattrapage: %d %s", rec.Code, rec.Body)
	}
	var ratt uuid.UUID
	for _, c := range f.book(t, class).Columns {
		if c.ReplacesID != nil {
			ratt = c.ID
		}
	}
	f.do("DELETE", "/app/classes/"+class.String()+"/gradebook/columns/"+ratt.String(), "", w.ProfA)

	// Nothing held: removed, audited; again a no-op.
	rec = f.do("DELETE", one+"/grade", "", w.ProfA)
	if rec.Code != http.StatusOK || lab(t, rec).Grade != nil || len(f.book(t, class).Columns) != 0 {
		t.Fatalf("removed: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/grade", "", w.ProfA); rec.Code != http.StatusOK || f.audits(t, "lab.ungraded") != 1 {
		t.Errorf("removed again: %d, %d audits", rec.Code, f.audits(t, "lab.ungraded"))
	}

	// A live lab: its column follows the open session's end, then the close.
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"TP live","kind":"live","session_id":%q}`, open), w.ProfA)
	live := lab(t, rec).ID
	liveOne := base + "/" + live.String()
	liveCol := lab(t, f.do("PUT", liveOne+"/grade", gradeBody(tp), w.ProfA)).Grade.ColumnID
	if c := labColumns(f.book(t, class), live)[0]; c.ClosesAt != nil {
		t.Errorf("a draft live lab's column has a date: %+v", c)
	}
	f.do("POST", liveOne+"/open", "", w.ProfA)
	var ends time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT ends_at FROM attendance_sessions WHERE id = $1`, open).Scan(&ends); err != nil {
		t.Fatal(err)
	}
	if c := labColumns(f.book(t, class), live)[0]; c.ClosesAt == nil || !c.ClosesAt.Equal(ends) || c.State != "open" {
		t.Errorf("an open live lab's column: %+v, the session ends %v", c, ends)
	}
	if cell := cellOf(t, f.book(t, class), liveCol, badrID); cell.Status != "pending" {
		t.Errorf("during the session: %+v", cell)
	}
	f.do("POST", liveOne+"/close", "", w.ProfA)
	if cell := cellOf(t, f.book(t, class), liveCol, badrID); cell.Status != "missing" {
		t.Errorf("after the close: %+v", cell)
	}

	// Archived: read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, liveOne+"/grade", gradeBody(exam), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s: %d %s", m, rec.Code, rec.Body)
		}
	}
}

// TestLabGradeDelete (M4-T07): a draft lab is deleted with its empty
// column; a column holding a grade keeps the lab (409 has_grades).
func TestLabGradeDelete(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBGRADED")
	tp := f.category(t, class, "TP")
	base := "/app/classes/" + class.String() + "/labs"
	_, amalID := f.liveMember(t, class, nil)
	mk := func(title string) (uuid.UUID, uuid.UUID) {
		t.Helper()
		id := lab(t, f.do("POST", base, fmt.Sprintf(`{"title":%q,"kind":"normal"}`, title), w.ProfA)).ID
		g := lab(t, f.do("PUT", base+"/"+id.String()+"/grade", fmt.Sprintf(`{"category_id":%q}`, tp), w.ProfA)).Grade
		if g == nil {
			t.Fatal("not graded")
		}
		return id, g.ColumnID
	}
	count := func(col uuid.UUID) int {
		var n int
		if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM assessments WHERE id = $1`, col).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	empty, emptyCol := mk("Vide")
	if rec := f.do("DELETE", base+"/"+empty.String(), "", w.ProfA); rec.Code != http.StatusNoContent || count(emptyCol) != 0 {
		t.Errorf("an empty column with its lab: %d %s", rec.Code, rec.Body)
	}
	held, heldCol := mk("Noté")
	f.do("PUT", "/app/classes/"+class.String()+"/gradebook/columns/"+heldCol.String()+"/grades/"+amalID.String(), `{"value":12}`, w.ProfA)
	if rec := f.do("DELETE", base+"/"+held.String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "has_grades" || count(heldCol) != 1 {
		t.Errorf("a column with grades: %d %s", rec.Code, rec.Body)
	}
	if f.labState(t, held) != "draft" {
		t.Error("the lab went")
	}
	// The database keeps the column if a lab goes regardless (SET NULL).
	f.exec(t, `DELETE FROM labs WHERE id = $1`, held)
	var lab *uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT lab_id FROM assessments WHERE id = $1`, heldCol).Scan(&lab); err != nil || lab != nil {
		t.Errorf("the link after the lab: %v %v", lab, err)
	}
	// One column per lab, a manual one.
	other, _ := mk("Autre")
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, lab_id)
		VALUES (gen_random_uuid(), $1, $2, 'manual', 'x', 20, $3)`, f.w.A.Org.ID, class, other); err == nil {
		t.Error("a second column for one lab")
	}
}

// TestLabGradeLimits (M4-T07 review): grading at the class's 100 manual
// columns is refused; a closed lab's column keeps its date (labs.closed_at)
// whatever is written on the lab after its close, at any later time.
func TestLabGradeLimits(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBGRADEL")
	tp := f.category(t, class, "TP")
	base := "/app/classes/" + class.String() + "/labs"
	lid := lab(t, f.do("POST", base, `{"title":"TP","kind":"normal"}`, w.ProfA)).ID
	one := base + "/" + lid.String()
	grade := fmt.Sprintf(`{"category_id":%q}`, tp)

	// 100 manual columns: no room for the lab's.
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points)
		SELECT gen_random_uuid(), $1, $2, 'manual', 'C' || n, 20 FROM generate_series(1, 100) n`, w.A.Org.ID, class)
	if rec := f.do("PUT", one+"/grade", grade, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("at 100 columns: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM assessments WHERE class_id = $1 AND title = 'C1'`, class)
	col := lab(t, f.do("PUT", one+"/grade", grade, w.ProfA)).Grade
	if col == nil {
		t.Fatal("not graded with room")
	}

	// A student answers the open lab; the lab closes.
	eid := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID
	amal, amalID := f.liveMember(t, class, nil)
	f.do("POST", one+"/open", "", w.ProfA)
	rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lid.String()+"/exercises/"+eid.String()+"/submission", `{"rev":0,"text_md":"réponse","file_ids":[]}`, amal)
	var saved struct{ Answer struct{ ID uuid.UUID } }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &saved) != nil {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	f.do("POST", one+"/close", "", w.ProfA)
	dateOf := func() time.Time {
		t.Helper()
		c := labColumns(f.book(t, class), lid)
		if len(c) != 1 || c[0].ClosesAt == nil || c[0].State != "closed" {
			t.Fatalf("the column: %+v", c)
		}
		return *c[0].ClosesAt
	}
	closed := dateOf()
	var closedAt time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT closed_at FROM labs WHERE id = $1`, lid).Scan(&closedAt); err != nil || !closedAt.Equal(closed) {
		t.Fatalf("closed_at %v, the column's date %v (%v)", closedAt, closed, err)
	}

	// Two hours later: feedback, a reopen, a release and an edit attempt.
	later := time.Now().Add(2 * time.Hour)
	f.svc.WithClock(func() time.Time { return later })
	if rec := f.do("PUT", one+"/submissions/"+saved.Answer.ID.String()+"/feedback", `{"status":"ok","comment":"Bien","rev":1}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("feedback: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one+"/extensions/"+amalID.String(), fmt.Sprintf(`{"until":%q}`, wall(t, 48*time.Hour)), w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("reopen: %d %s", rec.Code, rec.Body)
	}
	f.do("POST", one+"/exercises/"+eid.String()+"/release", "", w.ProfA)
	if rec := f.do("PUT", one, `{"title":"Autre","body_md":"","opens_at":"","closes_at":""}`, w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("a closed lab edited: %d", rec.Code)
	}
	f.do("PUT", one+"/grade", `{"category_id":null}`, w.ProfA)
	f.exec(t, `UPDATE labs SET updated_at = now() + interval '3 hours' WHERE id = $1`, lid)
	if got := dateOf(); !got.Equal(closed) {
		t.Errorf("the column's date moved: %v, was %v", got, closed)
	}
	// The database keeps a closed lab's instant, and an open one without.
	if _, err := f.owner.Exec(context.Background(), `UPDATE labs SET closed_at = NULL WHERE id = $1`, lid); err == nil {
		t.Error("a closed lab without closed_at")
	}
}
