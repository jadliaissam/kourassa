package mcp_test

import (
	"encoding/base64"
	"testing"
)

// The written exam tools: list and details, create (its gradebook column
// with it), a page of a copy sent in the call, marks through grade_set.
func TestWrittenExamTools(t *testing.T) {
	store := &memStore{objs: map[string][]byte{}}
	f := newFixture(t, withFiles(store))
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Info")
	c := f.elicit(f.rw(prof, org))
	class := w.class.String()

	x := c.ok("written_exam_create", map[string]any{"class_id": class, "title": "Partiel", "max_points": 40, "date": "2026-12-16"})
	e, _ := x["exam"].(map[string]any)
	id, _ := e["id"].(string)
	if id == "" || e["max_points"] != float64(40) || e["published_at"] != nil {
		t.Fatalf("written_exam_create: %v", x)
	}
	if f.scalar(`SELECT count(*) FROM written_exams w JOIN assessments a ON a.id = w.assessment_id WHERE w.assessment_id = $1 AND a.title = 'Partiel'`, id) != 1 {
		t.Errorf("written exam not stored")
	}
	if l := c.ok("written_exams_list", map[string]any{"class_id": class}); len(l["exams"].([]any)) != 2 {
		t.Errorf("written_exams_list: %v", l)
	}

	page := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nscan"))
	member := w.students[0].String()
	add := c.ok("written_exam_copy_add", map[string]any{"class_id": class, "exam_id": id, "member_id": member, "file_name": "copie-p1.png", "content_base64": page})
	e, _ = add["exam"].(map[string]any)
	cs, _ := e["copies"].([]any)
	if len(cs) != 1 || cs[0].(map[string]any)["url"] != nil || cs[0].(map[string]any)["member_id"] != member {
		t.Fatalf("written_exam_copy_add: %v", add)
	}
	if f.scalar(`SELECT count(*) FROM written_exam_copies wc JOIN files fl ON fl.id = wc.file_id WHERE wc.assessment_id = $1 AND fl.uploaded_at IS NOT NULL`, id) != 1 {
		t.Errorf("copy not attached and uploaded")
	}
	if code, _ := c.fail("written_exam_copy_add", map[string]any{"class_id": class, "exam_id": id, "member_id": member, "file_name": "x.exe", "content_base64": page}); code == "" {
		t.Errorf("an .exe was accepted")
	}
	if code, _ := c.fail("written_exam_copy_add", map[string]any{"class_id": class, "exam_id": w.assignment.String(), "member_id": member, "file_name": "p.png", "content_base64": page}); code == "" {
		t.Errorf("a copy was attached to an assignment")
	}

	g := c.ok("written_exam_get", map[string]any{"class_id": class, "exam_id": id})
	if ge, _ := g["exam"].(map[string]any); len(ge["copies"].([]any)) != 1 {
		t.Errorf("written_exam_get: %v", g)
	}
	c.ok("grade_set", map[string]any{"class_id": class, "column_id": id, "grades": []any{map[string]any{"member_id": member, "value": 31}}})
	if f.scalar(`SELECT count(*) FROM grades WHERE assessment_id = $1 AND member_id = $2 AND value = 31`, id, member) != 1 {
		t.Errorf("grade_set on the written exam")
	}
}
