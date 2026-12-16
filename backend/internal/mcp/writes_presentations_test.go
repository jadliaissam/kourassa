package mcp_test

import (
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// TestPresentationTools (PR-T05): presentations_list marks the students'
// names untrusted; presentation_gradebook_set links, moves and unlinks a
// presentation's gradebook column; grade_set leaves its cells alone.
func TestPresentationTools(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Info")
	c := f.modern(f.rw(prof, org))
	class := w.class.String()
	pid := db.NewID()
	f.exec(`INSERT INTO presentations (id, org_id, class_id, title) VALUES ($1, $2, $3, 'Les index')`, pid, org, w.class)
	f.exec(`INSERT INTO presentation_assignees (presentation_id, member_id, org_id, class_id) VALUES ($1, $2, $3, $4)`, pid, w.students[0], org, w.class)

	l := c.ok("presentations_list", map[string]any{"class_id": class})
	ps := l["presentations"].([]any)
	if len(ps) != 1 {
		t.Fatalf("list: %v", l)
	}
	p := ps[0].(map[string]any)
	a := p["assignees"].([]any)[0].(map[string]any)
	if a["untrusted_name"] == nil || a["name"] != nil || p["resources"] != nil || p["gradebook"] != nil {
		t.Errorf("listed: %v", p)
	}

	set := map[string]any{"class_id": class, "presentation_id": pid.String(), "title": "Exposés"}
	r := c.ok("presentation_gradebook_set", set)
	g, _ := r["presentation"].(map[string]any)["gradebook"].(map[string]any)
	if g == nil || g["title"] != "Exposés" || g["presentations"] != float64(1) {
		t.Fatalf("linked: %v", r)
	}
	col := g["column_id"].(string)
	gb := mustJSON(t, c.ok("gradebook_get", map[string]any{"class_id": class}))
	if !strings.Contains(gb, `"presentation":true`) {
		t.Errorf("gradebook: %s", gb)
	}
	if code := codeOf(c.call("grade_set", map[string]any{"class_id": class, "column_id": col, "grades": []any{
		map[string]any{"member_id": w.students[0].String(), "value": 12}}})); code != "invalid_argument" {
		t.Errorf("grade_set on a presentation column: %s", code)
	}
	if code := codeOf(c.call("presentation_gradebook_set", map[string]any{"class_id": class, "presentation_id": pid.String(),
		"column_id": w.assignment.String()})); code == "" {
		t.Error("an assignment's column accepted")
	}
	r = c.ok("presentation_gradebook_set", map[string]any{"class_id": class, "presentation_id": pid.String(), "remove": true})
	if r["presentation"].(map[string]any)["gradebook"] != nil || f.scalar(`SELECT count(*) FROM assessments WHERE id = $1`, col) != 0 {
		t.Errorf("unlinked: %v", r)
	}
}
