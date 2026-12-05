package assignments_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/assignments"
)

// TestAssignmentClose (owner 2026-12-05): the professor's manual close ends
// submission now: the column's due date moves to now, a running extension
// is kept, the late-penalty rule takes no more late work, the same again
// changes nothing; a draft or one not open yet is 409 invalid_state;
// another professor 404, a student, the admin and an impersonation 403, an
// archived class 409 class_read_only; a due date moved ahead reopens it.
func TestAssignmentClose(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	badr := f.student(t, class)
	badrMember := f.memberNamed(t, class, "Badr")
	base := "/app/classes/" + class.String() + "/assignments"
	create := func(opens string) (assignments.Assignment, string) {
		t.Helper()
		rec := f.do("POST", base, fmt.Sprintf(`{"title":"Devoir","max_points":20,"category_id":null,"opens_at":%q,"closes_at":"2026-04-10T18:00","body_md":""}`, opens), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		d := assignment(t, rec)
		return d, base + "/" + d.ID.String()
	}
	d, one := create("")
	save := func(c *http.Cookie, rev int) *httptest.ResponseRecorder {
		return f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+d.ID.String()+"/submission", fmt.Sprintf(`{"rev":%d,"text_md":"v%d","file_ids":[]}`, rev, rev+1), c)
	}

	// A draft does not close.
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "invalid_state" {
		t.Errorf("close a draft: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// Not open yet (its opening ahead): 409.
	later, laterOne := create("2026-04-08T08:00")
	f.do("POST", laterOne+"/open", "", w.ProfA)
	if rec := f.do("POST", laterOne+"/close", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "invalid_state" {
		t.Errorf("close before its opening: %d %s", rec.Code, rec.Body)
	}
	_ = later

	// Callers.
	if rec := f.do("POST", one+"/close", "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		if rec := f.do("POST", one+"/close", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("an archived class: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, class)

	// A late-penalty rule (late work taken) and Badr's extension.
	if rec := f.do("PUT", "/app/classes/"+class.String()+"/late-penalty", `{"late_penalty":{"unit":"points","amount":1,"period":"hour","cap":5}}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("PUT", one+"/extensions/"+badrMember.String(), `{"until":"2026-04-12T18:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := save(w.StudentAC, 0); rec.Code != http.StatusOK {
		t.Fatalf("before the close: %d %s", rec.Code, rec.Body)
	}

	// The close: closed_at and the due date now, audited once.
	rec := f.do("POST", one+"/close", "", w.ProfA)
	got := assignment(t, rec)
	if rec.Code != http.StatusOK || got.ClosedAt == nil || !got.ClosedAt.Equal(*f.now) || got.ClosesAt == nil || !got.ClosesAt.Equal(*f.now) || got.State != assignments.Open {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	var due time.Time
	if err := f.owner.QueryRow(ctx, `SELECT closes_at FROM assessments WHERE id = $1`, d.ID).Scan(&due); err != nil || !due.Equal(*f.now) {
		t.Errorf("the column's due date: %v %v", due, err)
	}
	if n := f.audits(t, "assignment.closed"); n != 1 {
		t.Errorf("assignment.closed audits: %d", n)
	}
	// The same again: nothing changes.
	*f.now = f.now.Add(time.Hour)
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusOK || !assignment(t, rec).ClosesAt.Equal(due) {
		t.Errorf("close again: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.closed"); n != 1 {
		t.Errorf("assignment.closed audits after the second close: %d", n)
	}

	// The student: refused, even under the class's late-penalty rule; the
	// extended student still saves; the list reads the new due date.
	if rec := save(w.StudentAC, 1); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("a save after the close (late rule on): %d %s", rec.Code, rec.Body)
	}
	if rec := save(badr, 0); rec.Code != http.StatusOK {
		t.Errorf("an extended student after the close: %d %s", rec.Code, rec.Body)
	}
	if m := f.mine(t, class, w.StudentAC); len(m) != 1 || m[0].ClosesAt == nil || !m[0].ClosesAt.Equal(due) {
		t.Errorf("the student's list: %+v", m)
	}
	// The list: the row with closed_at and both submissions counted.
	var row *assignments.Summary
	for _, a := range listOf(t, f.do("GET", base, "", w.ProfA)).Assignments {
		if a.ID == d.ID {
			row = &a
		}
	}
	if row == nil || row.ClosedAt == nil || row.Stats == nil || row.Stats.Submitted != 2 {
		t.Errorf("the list's row: %+v", row)
	}
	// The due date moved through the gradebook's write, audited as such.
	var changed string
	if err := f.owner.QueryRow(ctx, `SELECT meta->>'changed' FROM audit_log WHERE action = 'gradebook.column_updated' AND meta->>'assessment' = $1`, d.ID.String()).Scan(&changed); err != nil || changed != `["closes_at"]` {
		t.Errorf("gradebook.column_updated: %q %v", changed, err)
	}
	_ = member

	// Past its due date under the late rule: late work taken until the
	// close, which only records it (the due date stays); then only the
	// extended student saves.
	p, pOne := create("")
	f.do("POST", pOne+"/open", "", w.ProfA)
	if rec := f.do("PUT", pOne+"/extensions/"+badrMember.String(), `{"until":"2026-04-12T18:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	*f.now = time.Date(2026, 4, 11, 8, 0, 0, 0, time.UTC)
	psave := func(c *http.Cookie, rev int) *httptest.ResponseRecorder {
		return f.do("PUT", "/app/me/classes/"+class.String()+"/assignments/"+p.ID.String()+"/submission", fmt.Sprintf(`{"rev":%d,"text_md":"p%d","file_ids":[]}`, rev, rev+1), c)
	}
	if rec := psave(w.StudentAC, 0); rec.Code != http.StatusOK {
		t.Fatalf("late work under the rule before the close: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("POST", pOne+"/close", "", w.ProfA)
	if pc := assignment(t, rec); rec.Code != http.StatusOK || pc.ClosedAt == nil || pc.ClosesAt == nil || !pc.ClosesAt.Equal(*p.ClosesAt) {
		t.Errorf("close past due: %d %s", rec.Code, rec.Body)
	}
	if rec := psave(w.StudentAC, 1); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("late work after a past-due close: %d %s", rec.Code, rec.Body)
	}
	if rec := psave(badr, 0); rec.Code != http.StatusOK {
		t.Errorf("an extended student after a past-due close: %d %s", rec.Code, rec.Body)
	}

	// A past due date, from the editor or the gradebook, leaves it closed.
	closed := func() bool {
		t.Helper()
		return assignment(t, f.do("GET", one, "", w.ProfA)).ClosedAt != nil
	}
	if rec := f.do("PUT", one, `{"title":"Devoir","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-08T18:00","body_md":""}`, w.ProfA); rec.Code != http.StatusOK || !closed() {
		t.Errorf("an editor save with a past date: %d %s", rec.Code, rec.Body)
	}
	column := "/app/classes/" + class.String() + "/gradebook/columns/" + d.ID.String()
	if rec := f.do("PUT", column, `{"title":"Devoir","max_points":20,"closes_at":"2026-04-09T10:00:00Z"}`, w.ProfA); rec.Code != http.StatusOK || !closed() {
		t.Errorf("a gradebook save with a past date: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.reopened"); n != 0 {
		t.Errorf("reopened by a past date: %d", n)
	}
	// The gradebook moving it ahead reopens it, and it closes again.
	if rec := f.do("PUT", column, `{"title":"Devoir","max_points":20,"closes_at":"2099-01-01T10:00:00Z"}`, w.ProfA); rec.Code != http.StatusOK || closed() {
		t.Fatalf("reopen through the gradebook: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.reopened"); n != 1 {
		t.Errorf("assignment.reopened audits after the gradebook: %d", n)
	}
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusOK || !closed() {
		t.Fatalf("close again once reopened: %d %s", rec.Code, rec.Body)
	}

	// The editor moving it ahead reopens it.
	rec = f.do("PUT", one, `{"title":"Devoir","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-20T18:00","body_md":""}`, w.ProfA)
	if re := assignment(t, rec); rec.Code != http.StatusOK || re.ClosedAt != nil {
		t.Fatalf("reopen by the due date: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.reopened"); n != 2 {
		t.Errorf("assignment.reopened audits: %d", n)
	}
	if rec := save(w.StudentAC, 1); rec.Code != http.StatusOK {
		t.Errorf("a save once reopened: %d %s", rec.Code, rec.Body)
	}
}
