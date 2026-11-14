package assignments_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/assignments"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// userEvents returns the stored assignment.extension events of an account.
func (f fixture) userEvents(t *testing.T, account uuid.UUID) []assignments.ExtensionNotice {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM events WHERE topic = $1 AND type = $2 ORDER BY seq`, "user:"+account.String(), assignments.ExtensionEvent)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []assignments.ExtensionNotice
	for rows.Next() {
		var raw []byte
		var n assignments.ExtensionNotice
		if err := rows.Scan(&raw); err != nil || json.Unmarshal(raw, &n) != nil {
			t.Fatalf("event: %v %s", err, raw)
		}
		out = append(out, n)
	}
	return out
}

// TestAssignmentExtensions (M5-T02c): the class's owner extends an open
// assignment for one student until a date after its due date; that student
// alone saves past the due date until then, and their empty cell of the
// gradebook is not missing before it ends; the student is told by a stored
// event; a removal closes it again. Anyone else is refused.
func TestAssignmentExtensions(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, member := f.class(t)
	badr := f.student(t, class)
	var badrMember uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM class_members WHERE class_id = $1 AND id <> $2`, class, member).Scan(&badrMember); err != nil {
		t.Fatal(err)
	}
	base := "/app/classes/" + class.String() + "/assignments"
	rec := f.do("POST", base, `{"title":"Devoir","max_points":20,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	d := assignment(t, rec)
	one := base + "/" + d.ID.String()
	ext := one + "/extensions/" + member.String()
	save := "/app/me/classes/" + class.String() + "/assignments/" + d.ID.String() + "/submission"
	grant := `{"until":"2026-04-12T18:00"}`

	// A draft is not extended (nor is an extension removed from it).
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, ext, grant, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "assignment_draft" {
			t.Errorf("draft %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}

	// Who may: the class's owner only.
	for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB} {
		for _, m := range []string{"PUT", "DELETE"} {
			if rec := f.do(m, ext, grant, c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d %s", name, m, rec.Code, rec.Body)
			}
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC, "an impersonation": w.ImpersonatingA} {
		for _, m := range []string{"PUT", "DELETE"} {
			if rec := f.do(m, ext, grant, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d %s", name, m, rec.Code, rec.Body)
			}
		}
	}
	// The date: the org's wall clock, in the future, after the due date, within a year.
	for name, body := range map[string]string{
		"not a date":          `{"until":"demain"}`,
		"none":                `{}`,
		"an instant":          `{"until":"2026-04-12T18:00:00Z"}`,
		"past":                `{"until":"2026-04-06T08:59"}`,
		"before the due date": `{"until":"2026-04-10T17:59"}`,
		"the due date":        `{"until":"2026-04-10T18:00"}`,
		"over a year":         `{"until":"2027-04-08T09:00"}`,
	} {
		if rec := f.do("PUT", ext, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_until" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The member: an active student of this class.
	if rec := f.do("PUT", one+"/extensions/"+uuid.NewString(), grant, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown member: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+uuid.NewString()+"/extensions/"+member.String(), grant, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown assignment: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE class_members SET status = 'pending' WHERE id = $1`, badrMember)
	if rec := f.do("PUT", one+"/extensions/"+badrMember.String(), grant, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("pending member: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, badrMember)
	// An active student of another class of the same professor: not this class's member.
	otherClass, otherMember := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		SELECT $1, org_id, course_id, semester_id, owner_id, 'L3 B', 'ASGNBCDF', default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release FROM classes WHERE id = $2`, otherClass, class)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, otherMember, w.A.Org.ID, otherClass, w.StudentA.ID)
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, one+"/extensions/"+otherMember.String(), grant, w.ProfA); (m == "PUT" && rec.Code != http.StatusNotFound) || (m == "DELETE" && rec.Body.String() != "{\"extension\":null}\n") {
			t.Errorf("another class's member %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	// Removing none: nothing.
	if rec := f.do("DELETE", ext, "", w.ProfA); rec.Code != http.StatusOK || rec.Body.String() != "{\"extension\":null}\n" {
		t.Errorf("remove none: %d %q", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.extension_granted") + f.audits(t, "assignment.extension_removed"); n != 0 || len(f.userEvents(t, w.StudentA.ID)) != 0 {
		t.Fatalf("refusals wrote: %d audits, %d events", n, len(f.userEvents(t, w.StudentA.ID)))
	}

	// Granted (in advance): stored, audited, the student told once.
	until := time.Date(2026, 4, 12, 17, 0, 0, 0, time.UTC) // 18:00 in Casablanca
	var got struct{ Extension *assignments.Extension }
	rec = f.do("PUT", ext, grant, w.ProfA)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Extension == nil || got.Extension.MemberID != member || !got.Extension.Until.Equal(until) {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	ev := f.userEvents(t, w.StudentA.ID)
	if n := f.audits(t, "assignment.extension_granted"); n != 1 || len(ev) != 1 || ev[0].ClassID != class || ev[0].AssignmentID != d.ID || ev[0].Until == nil || !ev[0].Until.Equal(until) {
		t.Fatalf("grant: %d audits, events %+v", n, ev)
	}
	// The same again: nothing.
	if rec := f.do("PUT", ext, grant, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("same again: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.extension_granted"); n != 1 || len(f.userEvents(t, w.StudentA.ID)) != 1 {
		t.Errorf("same again: %d audits, %d events", n, len(f.userEvents(t, w.StudentA.ID)))
	}
	// The student sees their own; the classmate none; the professor's list says who.
	if m := f.mine(t, class, w.StudentAC); len(m) != 1 || m[0].ExtensionUntil == nil || !m[0].ExtensionUntil.Equal(until) {
		t.Errorf("mine: %+v", m)
	}
	if m := f.mine(t, class, badr); len(m) != 1 || m[0].ExtensionUntil != nil {
		t.Errorf("the classmate's: %+v", m)
	}
	var list struct{ Students []assignments.Row }
	if rec := f.do("GET", one+"/submissions", "", w.ProfA); rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Students) != 2 {
		t.Fatalf("submissions: %d %s", rec.Code, rec.Body)
	}
	for _, s := range list.Students {
		if (s.ExtensionUntil != nil) != (s.MemberID == member) {
			t.Errorf("list: %s extension %v", s.MemberID, s.ExtensionUntil)
		}
	}

	// Past the due date: the extended student saves, the classmate does not.
	*f.now = time.Date(2026, 4, 10, 17, 0, 1, 0, time.UTC)
	if rec := f.do("PUT", save, `{"rev":0,"text_md":"en retard, prolongé","file_ids":[]}`, badr); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("the classmate past due: %d %s", rec.Code, rec.Body)
	}
	// The gradebook (its clock is the real one: the dates are moved around
	// it): the extended student's empty cell waits, the classmate's is missing.
	cells := func() map[uuid.UUID]string {
		var v grading.GradebookView
		rec := f.do("GET", "/app/classes/"+class.String()+"/gradebook", "", w.ProfA)
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("gradebook: %d %s", rec.Code, rec.Body)
		}
		out := map[uuid.UUID]string{}
		for j, c := range v.Columns {
			if c.ID == d.ID {
				for _, s := range v.Students {
					out[s.MemberID] = s.Cells[j].Status
				}
			}
		}
		return out
	}
	f.exec(t, `UPDATE assessments SET closes_at = now() - interval '2 minutes' WHERE id = $1`, d.ID)
	f.exec(t, `UPDATE assignment_extensions SET until = now() + interval '1 hour' WHERE assessment_id = $1`, d.ID)
	if got := cells(); got[member] != "pending" || got[badrMember] != "missing" {
		t.Errorf("gradebook during the extension: %v", got)
	}
	f.exec(t, `UPDATE assignment_extensions SET until = now() - interval '1 minute' WHERE assessment_id = $1`, d.ID)
	if got := cells(); got[member] != "missing" || got[badrMember] != "missing" {
		t.Errorf("gradebook after the extension: %v", got)
	}
	f.exec(t, `UPDATE assessments SET closes_at = '2026-04-10T17:00:00Z' WHERE id = $1`, d.ID)
	f.exec(t, `UPDATE assignment_extensions SET until = $2 WHERE assessment_id = $1`, d.ID, until)

	if rec := f.do("PUT", save, `{"rev":0,"text_md":"en retard, prolongé","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Fatalf("the extended student past due: %d %s", rec.Code, rec.Body)
	}
	// At the extension's end: refused; no longer shown as running.
	*f.now = until
	if rec := f.do("PUT", save, `{"rev":1,"text_md":"trop tard","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("at the extension's end: %d %s", rec.Code, rec.Body)
	}
	if m := f.mine(t, class, w.StudentAC); len(m) != 1 || m[0].ExtensionUntil != nil {
		t.Errorf("mine after the end: %+v", m)
	}
	// Extended again (past the first), changed: audited and told again.
	if rec := f.do("PUT", ext, `{"until":"2026-04-13T12:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extended again: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.extension_granted"); n != 2 || len(f.userEvents(t, w.StudentA.ID)) != 2 {
		t.Errorf("changed: %d audits, %d events", n, len(f.userEvents(t, w.StudentA.ID)))
	}
	if rec := f.do("PUT", save, `{"rev":1,"text_md":"deuxième version","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("save in the second extension: %d %s", rec.Code, rec.Body)
	}
	// Removed: closed again; audited; the student told (until null).
	if rec := f.do("DELETE", ext, "", w.ProfA); rec.Code != http.StatusOK || rec.Body.String() != "{\"extension\":null}\n" {
		t.Fatalf("remove: %d %q", rec.Code, rec.Body)
	}
	ev = f.userEvents(t, w.StudentA.ID)
	if n := f.audits(t, "assignment.extension_removed"); n != 1 || len(ev) != 3 || ev[2].Until != nil {
		t.Errorf("removal: %d audits, events %+v", n, ev)
	}
	if rec := f.do("PUT", save, `{"rev":2,"text_md":"après le retrait","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "assignment_closed" {
		t.Errorf("after the removal: %d %s", rec.Code, rec.Body)
	}

	// A member who left the class: their extension can still be removed, and they are not told.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, member)
	f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		d.ID, member, w.A.Org.ID, class, time.Date(2026, 4, 14, 12, 0, 0, 0, time.UTC), w.A.Professor.ID)
	if rec := f.do("DELETE", ext, "", w.ProfA); rec.Code != http.StatusOK || rec.Body.String() != "{\"extension\":null}\n" {
		t.Errorf("a removed member's extension: %d %q", rec.Code, rec.Body)
	}
	if n := f.audits(t, "assignment.extension_removed"); n != 2 || len(f.userEvents(t, w.StudentA.ID)) != 3 {
		t.Errorf("a removed member's removal: %d audits, %d events", n, len(f.userEvents(t, w.StudentA.ID)))
	}
	if rec := f.do("PUT", ext, `{"until":"2026-04-14T12:00"}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("a removed member extended: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE id = $1`, member)

	// A disabled account is not told; an archived class is read only.
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, w.StudentA.ID)
	if rec := f.do("PUT", ext, `{"until":"2026-04-14T12:00"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("a disabled student's extension: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.userEvents(t, w.StudentA.ID)); n != 3 {
		t.Errorf("a disabled account told: %d events", n)
	}
	f.exec(t, `UPDATE accounts SET status = 'active' WHERE id = $1`, w.StudentA.ID)
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	for _, m := range []string{"PUT", "DELETE"} {
		if rec := f.do(m, ext, `{"until":"2026-04-15T12:00"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	if rec := f.do("PUT", save, `{"rev":2,"text_md":"archivée","file_ids":[]}`, w.StudentAC); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived save in an extension: %d %s", rec.Code, rec.Body)
	}
	// Deleted with its assignment's column (the cascade).
	f.exec(t, `DELETE FROM assessments WHERE id = $1`, d.ID)
	var n int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM assignment_extensions`).Scan(&n)
	if n != 0 {
		t.Errorf("extensions after the column's deletion: %d", n)
	}
}
