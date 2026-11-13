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

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// The gradebook's writes (M3-T14): manual columns, their cells, overrides.

func (f *bookFixture) cols() string { return f.path() + "/columns" }

func (f *bookFixture) gradePath(col, member uuid.UUID) string {
	return f.cols() + "/" + col.String() + "/grades/" + member.String()
}

func (f *bookFixture) overridePath(col, member uuid.UUID) string {
	return f.cols() + "/" + col.String() + "/overrides/" + member.String()
}

func bookOf(t *testing.T, rec *httptest.ResponseRecorder, status int) grading.GradebookView {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	var v grading.GradebookView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func cellOf(t *testing.T, rec *httptest.ResponseRecorder) grading.CellView {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var v grading.CellView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

// at is the student's cell in the column, from a whole read.
func (f *bookFixture) at(t *testing.T, col, member uuid.UUID) grading.Cell {
	t.Helper()
	v, _ := f.read(t)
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
	t.Fatalf("no cell %s / %s", col, member)
	return grading.Cell{}
}

func (f *bookFixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestManualColumns: a manual column is created, changed and deleted; its
// fields are checked; each change is audited once.
func TestManualColumns(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Examens", 60, 0)
	amina := f.member(t, "Amina", "active")

	for name, body := range map[string]string{
		"no title":            `{"title": "  ", "max_points": 20}`,
		"a long title":        fmt.Sprintf(`{"title": %q, "max_points": 20}`, fmt.Sprintf("%0201d", 0)),
		"no points":           `{"title": "Examen"}`,
		"zero points":         `{"title": "Examen", "max_points": 0}`,
		"too many points":     `{"title": "Examen", "max_points": 1000.5}`,
		"three decimals":      `{"title": "Examen", "max_points": 20.125}`,
		"another's category":  fmt.Sprintf(`{"title": "Examen", "max_points": 20, "category_id": %q}`, uuid.NewString()),
		"a date out of range": `{"title": "Examen", "max_points": 20, "closes_at": "1999-01-01T00:00:00Z"}`,
	} {
		if rec := f.do("POST", f.cols(), body, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM assessments WHERE class_id = $1`, f.class); n != 0 {
		t.Fatalf("refused columns stored: %d", n)
	}

	v := bookOf(t, f.do("POST", f.cols(), fmt.Sprintf(`{"title": "  Examen   écrit ", "max_points": 40, "category_id": %q}`, cat), w.ProfA), http.StatusCreated)
	if len(v.Columns) != 1 || v.Columns[0].Kind != "manual" || v.Columns[0].Title != "Examen écrit" || v.Columns[0].MaxPoints != 40 ||
		v.Columns[0].CategoryID == nil || *v.Columns[0].CategoryID != cat || v.Columns[0].State != "open" || v.Columns[0].ClosesAt != nil {
		t.Fatalf("created: %+v", v.Columns)
	}
	col := v.Columns[0].ID
	if len(v.Students) != 1 || v.Students[0].Cells[0].Status != grading.Pending {
		t.Fatalf("its cells: %+v", v.Students)
	}
	// It is not a quiz: the stored kind and state.
	if n := f.count(t, `SELECT count(*) FROM assessments WHERE id = $1 AND kind = 'manual' AND state = 'draft' AND opens_at IS NULL`, col); n != 1 {
		t.Fatal("not stored as a manual column")
	}
	if f.audits(t, "gradebook.column_created") != 1 {
		t.Error("creation not audited")
	}

	// A grade of 30 / 40, then the column changes.
	cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": 30}`, w.ProfA))
	past := f.now.Add(-time.Hour).Format(time.RFC3339)
	same := fmt.Sprintf(`{"title": "Examen écrit", "max_points": 40, "category_id": %q}`, cat)
	bookOf(t, f.do("PUT", f.cols()+"/"+col.String(), same, w.ProfA), http.StatusOK)
	if f.audits(t, "gradebook.column_updated") != 0 {
		t.Error("an unchanged save was audited")
	}
	if rec := f.do("PUT", f.cols()+"/"+col.String(), `{"title": "Examen", "max_points": 25}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "grades_above_max" {
		t.Errorf("points under a grade: %d %s", rec.Code, rec.Body)
	}
	v = bookOf(t, f.do("PUT", f.cols()+"/"+col.String(), fmt.Sprintf(`{"title": "Examen final", "max_points": 30, "closes_at": %q}`, past), w.ProfA), http.StatusOK)
	c := v.Columns[0]
	if c.Title != "Examen final" || c.MaxPoints != 30 || c.CategoryID != nil || c.State != "closed" || c.ClosesAt == nil {
		t.Fatalf("updated: %+v", c)
	}
	if !cellIs(v.Students[0].Cells[0], grading.Graded, 20) || v.Students[0].Final != nil {
		t.Errorf("30 / 30 without a category: %+v", v.Students[0])
	}
	if f.audits(t, "gradebook.column_updated") != 1 {
		t.Error("update not audited once")
	}

	// A quiz is not changed or deleted here; an unknown column is 404.
	quiz := f.quiz(t, nil, "scheduled", "best", 0, f.now.Add(time.Hour))
	for name, req := range map[string][2]string{
		"update a quiz":     {"PUT", f.cols() + "/" + quiz.String()},
		"delete a quiz":     {"DELETE", f.cols() + "/" + quiz.String()},
		"an unknown column": {"DELETE", f.cols() + "/" + uuid.NewString()},
		"not an id":         {"DELETE", f.cols() + "/x"},
	} {
		if rec := f.do(req[0], req[1], `{"title": "X", "max_points": 20}`, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// Deleted with its cells.
	f.override(t, col, amina, nil, "certificat")
	v = bookOf(t, f.do("DELETE", f.cols()+"/"+col.String(), "", w.ProfA), http.StatusOK)
	if len(v.Columns) != 1 || v.Columns[0].ID != quiz {
		t.Fatalf("after the delete: %+v", v.Columns)
	}
	if n := f.count(t, `SELECT (SELECT count(*) FROM grades WHERE assessment_id = $1) + (SELECT count(*) FROM grade_overrides WHERE assessment_id = $1)`, col); n != 0 {
		t.Errorf("cells left: %d", n)
	}
	if f.audits(t, "gradebook.column_deleted") != 1 {
		t.Error("delete not audited")
	}

	// The cap.
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points)
		SELECT gen_random_uuid(), $1, $2, 'manual', 'C' || i, 20 FROM generate_series(1, $3) i`, f.org, f.class, grading.MaxManualColumns)
	if rec := f.do("POST", f.cols(), `{"title": "Une de trop", "max_points": 20}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("over the cap: %d %s", rec.Code, rec.Body)
	}
}

// TestGradeEntry: a manual cell is written in the column's points, emptied,
// and the answer carries the student's line and the column's numbers.
func TestGradeEntry(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Examens", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	pending, removed := f.member(t, "Chadi", "pending"), f.member(t, "Dina", "removed")
	col := f.manual(t, &cat, 40, nil)
	quiz := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(time.Hour))

	v := cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": 30}`, w.ProfA))
	if v.Student.MemberID != amina || !cellIs(v.Student.Cells[0], grading.Graded, 15) || !same(v.Student.Cells[0].Points, 30) ||
		!same(v.Student.Final, 15) || !same(v.Student.Averages[0], 15) {
		t.Fatalf("30 / 40: %+v", v.Student)
	}
	if v.Column.ID != col || v.Column.Graded != 1 || !same(v.Column.Mean, 15) {
		t.Fatalf("the column: %+v", v.Column)
	}
	// The answer names the columns its cells are positional by.
	if len(v.ColumnIDs) != 2 || v.ColumnIDs[0] != col || v.ColumnIDs[1] != quiz || len(v.Student.Cells) != 2 {
		t.Fatalf("column ids: %v", v.ColumnIDs)
	}
	v = cellOf(t, f.do("PUT", f.gradePath(col, bilal), `{"value": 12.25}`, w.ProfA))
	if v.Column.Graded != 2 || !same(v.Column.Mean, (15+6.125)/2) || !same(v.Student.Cells[0].Points, 12.25) {
		t.Fatalf("a second grade: %+v %+v", v.Column, v.Student.Cells[0])
	}
	if f.audits(t, "gradebook.grade_set") != 2 {
		t.Error("grades not audited")
	}
	// The same value again: nothing written.
	cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": 30.00}`, w.ProfA))
	if f.audits(t, "gradebook.grade_set") != 2 {
		t.Error("an unchanged grade was audited")
	}
	// Changed, then emptied (twice: the second writes nothing).
	if v = cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": 0}`, w.ProfA)); !cellIs(v.Student.Cells[0], grading.Graded, 0) {
		t.Fatalf("a zero is a grade: %+v", v.Student.Cells[0])
	}
	v = cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": null}`, w.ProfA))
	if v.Student.Cells[0].Status != grading.Pending || v.Student.Final != nil || v.Column.Graded != 1 {
		t.Fatalf("emptied: %+v %+v", v.Student, v.Column)
	}
	cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": null}`, w.ProfA))
	if f.audits(t, "gradebook.grade_set") != 3 || f.audits(t, "gradebook.grade_cleared") != 1 {
		t.Errorf("audit: %d set, %d cleared", f.audits(t, "gradebook.grade_set"), f.audits(t, "gradebook.grade_cleared"))
	}
	if n := f.count(t, `SELECT count(*) FROM grades WHERE assessment_id = $1 AND updated_by = $2`, col, w.A.Professor.ID); n != 1 {
		t.Errorf("stored grades: %d", n)
	}
	// Audit entries carry IDs only.
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'gradebook.grade_set' LIMIT 1`).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(meta), &m); err != nil || len(m) != 2 || m["assessment"] != col.String() {
		t.Errorf("audit meta: %s", meta)
	}

	for name, body := range map[string]string{
		"negative":        `{"value": -1}`,
		"over the points": `{"value": 40.5}`,
		"three decimals":  `{"value": 10.125}`,
		"not a number":    `{"value": "dix"}`,
	} {
		if rec := f.do("PUT", f.gradePath(col, bilal), body, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, path := range map[string]string{
		"a quiz's cell":     f.gradePath(quiz, amina),
		"a pending member":  f.gradePath(col, pending),
		"a removed member":  f.gradePath(col, removed),
		"an unknown member": f.gradePath(col, uuid.New()),
		"an unknown column": f.gradePath(uuid.New(), amina),
	} {
		if rec := f.do("PUT", path, `{"value": 10}`, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if c := f.at(t, col, bilal); !same(c.Points, 12.25) {
		t.Errorf("a refused write changed the cell: %+v", c)
	}
}

// TestOverrides: any cell takes an override with its reason: a value (on 20
// for a quiz, in the column's points for a manual column) or an excusal; it
// is marked in the cell, audited, and removed.
func TestOverrides(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "Tout", 1, 0)
	amina := f.member(t, "Amina", "active")
	quiz := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Hour))
	draft := f.quiz(t, &cat, "draft", "best", 0, f.now)
	col := f.manual(t, &cat, 40, nil)
	f.attempt(t, quiz, amina, 1, "scored", 5, 10)

	// The quiz cell: 10 by itself, 14 by the override.
	v := cellOf(t, f.do("PUT", f.overridePath(quiz, amina), `{"value": 14, "reason": "  erreur  de   barème "}`, w.ProfA))
	c := v.Student.Cells[0]
	if !cellIs(c, grading.Graded, 14) || !c.Overridden || c.Reason != "erreur de barème" || !same(c.Raw, 10) || c.Points != nil {
		t.Fatalf("overridden quiz cell: %+v", c)
	}
	if !same(v.Student.Final, 14) || v.Column.ID != quiz || !same(v.Column.Mean, 14) {
		t.Fatalf("the line: %+v %+v", v.Student, v.Column)
	}
	if f.audits(t, "gradebook.override_set") != 1 {
		t.Fatal("override not audited")
	}
	var actor uuid.UUID
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT actor_id, meta::text FROM audit_log WHERE action = 'gradebook.override_set'`).Scan(&actor, &meta); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(meta), &m); err != nil || actor != w.A.Professor.ID || m["assessment"] != quiz.String() || m["member"] != amina.String() || m["excused"] != false || len(m) != 3 {
		t.Errorf("audit entry: %s by %s", meta, actor)
	}
	// The same again writes nothing; a new reason does.
	cellOf(t, f.do("PUT", f.overridePath(quiz, amina), `{"value": 14, "reason": "erreur de barème"}`, w.ProfA))
	if f.audits(t, "gradebook.override_set") != 1 {
		t.Error("an unchanged override was audited")
	}
	// Excused: left out.
	v = cellOf(t, f.do("PUT", f.overridePath(quiz, amina), `{"excused": true, "reason": "certificat médical"}`, w.ProfA))
	if c := v.Student.Cells[0]; c.Status != grading.Excused || c.Value != nil || !c.Overridden || v.Student.Final != nil {
		t.Fatalf("excused: %+v", v.Student)
	}
	if f.audits(t, "gradebook.override_set") != 2 {
		t.Error("the excusal not audited")
	}
	// Removed: back to the attempt's score; again: nothing.
	v = cellOf(t, f.do("DELETE", f.overridePath(quiz, amina), "", w.ProfA))
	if c := v.Student.Cells[0]; !cellIs(c, grading.Graded, 10) || c.Overridden || c.Reason != "" {
		t.Fatalf("after the removal: %+v", c)
	}
	cellOf(t, f.do("DELETE", f.overridePath(quiz, amina), "", w.ProfA))
	if f.audits(t, "gradebook.override_removed") != 1 {
		t.Error("removal not audited once")
	}

	// A manual cell: in the column's points.
	v = cellOf(t, f.do("PUT", f.overridePath(col, amina), `{"value": 30, "reason": "copie retrouvée"}`, w.ProfA))
	var mc grading.Cell
	for j, x := range f.readColumns(t) {
		if x == col {
			mc = v.Student.Cells[j]
		}
	}
	if !cellIs(mc, grading.Graded, 15) || !same(mc.Points, 30) || !mc.Overridden || mc.Raw != nil {
		t.Fatalf("overridden manual cell: %+v", mc)
	}

	long := make([]byte, 501)
	for i := range long {
		long[i] = 'a'
	}
	for name, req := range map[string][2]string{
		"no reason":               {f.overridePath(quiz, amina), `{"value": 10, "reason": " "}`},
		"a long reason":           {f.overridePath(quiz, amina), fmt.Sprintf(`{"value": 10, "reason": %q}`, long)},
		"neither value nor excus": {f.overridePath(quiz, amina), `{"reason": "r"}`},
		"both":                    {f.overridePath(quiz, amina), `{"value": 10, "excused": true, "reason": "r"}`},
		"a quiz over 20":          {f.overridePath(quiz, amina), `{"value": 20.5, "reason": "r"}`},
		"negative":                {f.overridePath(quiz, amina), `{"value": -1, "reason": "r"}`},
		"manual over its points":  {f.overridePath(col, amina), `{"value": 41, "reason": "r"}`},
	} {
		if rec := f.do("PUT", req[0], req[1], w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// A manual column over more than 20 takes its own points.
	if rec := f.do("PUT", f.overridePath(col, amina), `{"value": 40, "reason": "r"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("40 / 40: %d %s", rec.Code, rec.Body)
	}
	for name, path := range map[string]string{
		"a draft quiz":      f.overridePath(draft, amina),
		"an unknown member": f.overridePath(quiz, uuid.New()),
		"a removed member":  f.overridePath(quiz, f.member(t, "Dina", "removed")),
	} {
		if rec := f.do("PUT", path, `{"value": 10, "reason": "r"}`, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

func (f *bookFixture) readColumns(t *testing.T) []uuid.UUID {
	t.Helper()
	v, _ := f.read(t)
	ids := make([]uuid.UUID, len(v.Columns))
	for i, c := range v.Columns {
		ids[i] = c.ID
	}
	return ids
}

// TestGradebookWriteAccess: only the class's owner writes; an impersonation
// reads; an archived class is read-only. Nothing is stored by a refusal.
func TestGradebookWriteAccess(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	amina := f.member(t, "Amina", "active")
	col := f.manual(t, nil, 20, nil)
	type req struct{ method, path, body string }
	writes := []req{
		{"POST", f.cols(), `{"title": "Oral", "max_points": 20}`},
		{"PUT", f.cols() + "/" + col.String(), `{"title": "Oral", "max_points": 20}`},
		{"PUT", f.gradePath(col, amina), `{"value": 12}`},
		{"PUT", f.overridePath(col, amina), `{"value": 12, "reason": "r"}`},
		{"DELETE", f.overridePath(col, amina), ``},
		{"DELETE", f.cols() + "/" + col.String(), ``},
	}
	stored := func() int {
		return f.count(t, `SELECT (SELECT count(*) FROM assessments WHERE class_id = $1 AND title = 'Examen écrit') * 100
			+ (SELECT count(*) FROM assessments WHERE class_id = $1) * 10
			+ (SELECT count(*) FROM grades WHERE class_id = $1) + (SELECT count(*) FROM grade_overrides WHERE class_id = $1)`, f.class)
	}
	before := stored()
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
		for _, r := range writes {
			if rec := f.do(r.method, r.path, r.body, c.cookie); rec.Code != c.status {
				t.Errorf("%s, %s %s: %d, want %d", who, r.method, r.path, rec.Code, c.status)
			}
		}
	}
	if stored() != before {
		t.Fatal("a refused write was stored")
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, f.class)
	for _, r := range writes {
		if rec := f.do(r.method, r.path, r.body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived, %s %s: %d %s", r.method, r.path, rec.Code, rec.Body)
		}
	}
	if stored() != before {
		t.Fatal("an archived class was written")
	}
	// Another class's column and member do not mix with this one's.
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, f.class)
	other := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		SELECT $1, org_id, course_id, semester_id, owner_id, 'Autre', 'BCDFGHJK', default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release FROM classes WHERE id = $2`, other, f.class)
	otherCol := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) VALUES ($1, $2, $3, 'manual', 'Autre', 20)`, otherCol, f.org, other)
	if rec := f.do("PUT", f.gradePath(otherCol, amina), `{"value": 12}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another class's column: %d", rec.Code)
	}
	if rec := f.do("PUT", "/app/classes/"+other.String()+"/gradebook/columns/"+otherCol.String()+"/grades/"+amina.String(), `{"value": 12}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another class's member: %d", rec.Code)
	}
}

// TestGradebookGroups: each student's line names their groups.
func TestGradebookGroups(t *testing.T) {
	f := newBookFixture(t)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	td, tp := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $3, $4, 'td', 'TD1'), ($2, $3, $4, 'tp', 'TP1')`, td, tp, f.org, f.class)
	f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $4, $5, 'td'), ($1, $3, $4, $5, 'tp')`, amina, td, tp, f.class, f.org)
	v, took := f.read(t)
	if took > maxBookQueries {
		t.Errorf("%d statements", took)
	}
	if len(v.Students) != 2 || v.Students[0].MemberID != amina || len(v.Students[0].GroupIDs) != 2 || v.Students[1].MemberID != bilal || v.Students[1].GroupIDs == nil || len(v.Students[1].GroupIDs) != 0 {
		t.Fatalf("groups: %+v", v.Students)
	}
	rec := f.do("GET", f.path(), "", f.w.ProfA)
	var raw struct {
		Students []struct {
			GroupIDs json.RawMessage `json:"group_ids"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || string(raw.Students[1].GroupIDs) != "[]" {
		t.Errorf("no group is an empty list: %s", raw.Students[1].GroupIDs)
	}
}

// TestManualColumnSideEffects: what a manual column must not do elsewhere.
func TestManualColumnSideEffects(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	ctx := context.Background()
	amina, gone := f.member(t, "Amina", "active"), f.member(t, "Dina", "active")
	col := bookOf(t, f.do("POST", f.cols(), `{"title": "Examen", "max_points": 40}`, w.ProfA), http.StatusCreated).Columns[0].ID

	// It holds no question: the class's course link stays free (a quiz fixes it).
	q := dbq.New(f.owner)
	used, err := q.ClassHasAssessments(ctx, dbq.ClassHasAssessmentsParams{ClassID: f.class, OrgID: f.org})
	if err != nil || used {
		t.Errorf("a manual column fixed the class's course: %v %v", used, err)
	}
	f.quiz(t, nil, "draft", "best", 0, f.now)
	if used, err = q.ClassHasAssessments(ctx, dbq.ClassHasAssessmentsParams{ClassID: f.class, OrgID: f.org}); err != nil || !used {
		t.Errorf("a quiz did not fix the class's course: %v %v", used, err)
	}

	// A member removed with a high grade (and a high override) is not
	// listed and cannot be changed: their entries do not hold the column's
	// points. An active student's do.
	cellOf(t, f.do("PUT", f.gradePath(col, gone), `{"value": 38}`, w.ProfA))
	cellOf(t, f.do("PUT", f.gradePath(col, amina), `{"value": 20}`, w.ProfA))
	lower := func(points int) *httptest.ResponseRecorder {
		return f.do("PUT", f.cols()+"/"+col.String(), fmt.Sprintf(`{"title": "Examen", "max_points": %d}`, points), w.ProfA)
	}
	if rec := lower(30); rec.Code != http.StatusConflict || errCode(rec) != "grades_above_max" {
		t.Fatalf("an active student's 38 / 40 under 30: %d %s", rec.Code, rec.Body)
	}
	f.override(t, col, gone, ptr(39), "r")
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, gone)
	if rec := lower(30); rec.Code != http.StatusOK {
		t.Fatalf("a removed member's grade held the column: %d %s", rec.Code, rec.Body)
	}
	if rec := lower(19); rec.Code != http.StatusConflict || errCode(rec) != "grades_above_max" {
		t.Errorf("under the active student's 20: %d %s", rec.Code, rec.Body)
	}
	// An active student's override holds it too.
	cellOf(t, f.do("PUT", f.overridePath(col, amina), `{"value": 28, "reason": "r"}`, w.ProfA))
	if rec := lower(25); rec.Code != http.StatusConflict {
		t.Errorf("under an override of 28: %d %s", rec.Code, rec.Body)
	}
}

func ptr(v float64) *float64 { return &v }
