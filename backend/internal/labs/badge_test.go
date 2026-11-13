package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// openLabs is the class list's "TP en cours" for the member's account, as
// MyClasses reads it now (the owner's pool: the query carries the org).
func (f fixture) openLabs(t *testing.T, class, member uuid.UUID) []classes.OpenLab {
	t.Helper()
	ctx := context.Background()
	var account uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&account); err != nil {
		t.Fatal(err)
	}
	rows, err := dbq.New(f.owner).MyClasses(ctx, dbq.MyClassesParams{Now: time.Now(), OrgID: f.w.A.Org.ID, AccountID: account, ClassID: &class})
	if err != nil || len(rows) != 1 {
		t.Fatalf("my classes: %v %d", err, len(rows))
	}
	out := []classes.OpenLab{}
	if err := json.Unmarshal(rows[0].OpenLabs, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// classEvents counts the class topic's stored events of a type.
func (f fixture) classEvents(t *testing.T, class uuid.UUID, typ string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "class:"+class.String(), typ).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLabBadge (M4-T09b): the class list's labs in progress for a student
// are those they see that take their answers now (open before the due
// date, or reopened for them), with when that ends for them; a lab's
// opening and closing (by the professor or its due date) are told on the
// class topic.
func TestLabBadge(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, planned, open, _ := f.class(t, "LBBDGAAA")
	// The class's open session closes: the planned one opens below.
	f.exec(t, `UPDATE attendance_sessions SET status = 'closed', closed_at = now() WHERE id = $1`, open)
	base := "/app/classes/" + class.String() + "/labs"
	_, amal := f.liveMember(t, class, nil)
	_, badr := f.liveMember(t, class, nil)
	if got := f.openLabs(t, class, amal); len(got) != 0 {
		t.Fatalf("none yet: %+v", got)
	}

	// A draft, a lab opening tomorrow, a live lab whose session is planned: none.
	normal := lab(t, f.do("POST", base, `{"title":"TP Index","kind":"normal"}`, w.ProfA))
	later := lab(t, f.do("POST", base, `{"title":"TP Plus tard","kind":"normal"}`, w.ProfA))
	f.exec(t, `UPDATE labs SET state = 'open', opens_at = now() + interval '1 day' WHERE id = $1`, later.ID)
	live := lab(t, f.do("POST", base, fmt.Sprintf(`{"title":"TP Live","kind":"live","session_id":%q}`, planned), w.ProfA))
	if rec := f.do("POST", base+"/"+live.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open live: %d %s", rec.Code, rec.Body)
	}
	if got := f.openLabs(t, class, amal); len(got) != 0 {
		t.Fatalf("draft, later, planned session: %+v", got)
	}
	// The live lab's session opens: in progress, no end of its own.
	f.exec(t, `UPDATE attendance_sessions SET status = 'open', opened_at = now() WHERE id = $1`, planned)
	if got := f.openLabs(t, class, amal); len(got) != 1 || got[0].ID != live.ID || got[0].ClosesAt != nil {
		t.Fatalf("live: %+v", got)
	}

	// The normal lab opened, due in a week: told on the class topic, listed with its due date.
	one := base + "/" + normal.ID.String()
	due := time.Now().Add(7 * 24 * time.Hour).In(time.FixedZone("casa", 3600)).Format("2006-01-02T15:04")
	if rec := f.do("PUT", one, fmt.Sprintf(`{"title":"TP Index","body_md":"","opens_at":"","closes_at":%q}`, due), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("due: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	if n := f.classEvents(t, class, "lab.opened"); n != 2 {
		t.Errorf("lab.opened events: %d", n)
	}
	got := f.openLabs(t, class, amal)
	if len(got) != 2 || got[0].ID != normal.ID || got[0].ClosesAt == nil || got[1].ID != live.ID {
		t.Fatalf("both, the dated one first: %+v", got)
	}
	// Its due date moved while open: told again (the badge's end changed).
	due2 := time.Now().Add(8 * 24 * time.Hour).In(time.FixedZone("casa", 3600)).Format("2006-01-02T15:04")
	if rec := f.do("PUT", one, fmt.Sprintf(`{"title":"TP Index","body_md":"","opens_at":"","closes_at":%q}`, due2), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	if n := f.classEvents(t, class, "lab.opened"); n != 3 {
		t.Errorf("a moved due date: %d lab.opened", n)
	}
	// Its text changed: not told.
	if rec := f.do("PUT", one, fmt.Sprintf(`{"title":"TP Index","body_md":"consignes","opens_at":"","closes_at":%q}`, due2), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("text: %d %s", rec.Code, rec.Body)
	}
	if n := f.classEvents(t, class, "lab.opened"); n != 3 {
		t.Errorf("a text change: %d lab.opened", n)
	}
	// Reopened for Badr while still open: before the due date it changes nothing,
	// after it the reopen's end; on the live lab (no due date) no end.
	soon, far := time.Now().Add(time.Hour).Truncate(time.Minute), time.Now().Add(9*24*time.Hour).Truncate(time.Minute)
	f.exec(t, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6), ($7, $2, $3, $4, $5, $6)`,
		normal.ID, badr, w.A.Org.ID, class, soon, w.A.Professor.ID, live.ID)
	if got := f.openLabs(t, class, badr); len(got) != 2 || got[0].ClosesAt == nil || got[0].ClosesAt.Equal(soon) || got[1].ClosesAt != nil {
		t.Fatalf("a reopen before the due date: %+v", got)
	}
	f.exec(t, `UPDATE lab_extensions SET until = $1 WHERE member_id = $2 AND lab_id = $3`, far, badr, normal.ID)
	if got := f.openLabs(t, class, badr); len(got) != 2 || got[0].ClosesAt == nil || !got[0].ClosesAt.Equal(far) {
		t.Fatalf("a reopen after the due date: %+v", got)
	}
	f.exec(t, `DELETE FROM lab_extensions WHERE member_id = $1`, badr)

	// Past its due date (before the sweeper): no longer; the sweeper closes it and tells the class.
	f.exec(t, `UPDATE labs SET closes_at = now() - interval '1 minute' WHERE id = $1`, normal.ID)
	if got := f.openLabs(t, class, amal); len(got) != 1 || got[0].ID != live.ID {
		t.Fatalf("past due: %+v", got)
	}
	if err := f.svc.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.classEvents(t, class, "lab.closed"); n != 1 {
		t.Errorf("lab.closed after the sweeper: %d", n)
	}
	// Reopened for Amal until tomorrow: hers, until then; not Badr's.
	until := time.Now().Add(24 * time.Hour).Truncate(time.Minute)
	f.exec(t, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		normal.ID, amal, w.A.Org.ID, class, until, w.A.Professor.ID)
	got = f.openLabs(t, class, amal)
	if len(got) != 2 || got[0].ID != normal.ID || got[0].ClosesAt == nil || !got[0].ClosesAt.Equal(until) {
		t.Fatalf("reopened: %+v", got)
	}
	if got := f.openLabs(t, class, badr); len(got) != 1 {
		t.Fatalf("Badr: %+v", got)
	}
	// The live lab closed by the professor: told; gone.
	if rec := f.do("POST", base+"/"+live.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	if n := f.classEvents(t, class, "lab.closed"); n != 2 {
		t.Errorf("lab.closed events: %d", n)
	}
	if got := f.openLabs(t, class, badr); len(got) != 0 {
		t.Fatalf("Badr after the close: %+v", got)
	}
	// A group's live lab: only that group's members see it in progress.
	var group uuid.UUID
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES (gen_random_uuid(), $1, $2, 'td', 'TD1')`, w.A.Org.ID, class)
	if err := f.owner.QueryRow(ctx, `SELECT id FROM class_groups WHERE class_id = $1`, class).Scan(&group); err != nil {
		t.Fatal(err)
	}
	gs := uuid.New()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'open', now(), now() + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, gs, w.A.Org.ID, class, group, w.A.Professor.ID)
	gl := lab(t, f.do("POST", base, fmt.Sprintf(`{"title":"TP TD1","kind":"live","session_id":%q}`, gs), w.ProfA))
	if rec := f.do("POST", base+"/"+gl.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open group lab: %d %s", rec.Code, rec.Body)
	}
	if got := f.openLabs(t, class, badr); len(got) != 0 {
		t.Fatalf("another group's lab: %+v", got)
	}
	f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, badr, group, class, w.A.Org.ID)
	if got := f.openLabs(t, class, badr); len(got) != 1 || got[0].ID != gl.ID {
		t.Fatalf("the group's lab: %+v", got)
	}
	// A pending member: nothing.
	f.exec(t, `UPDATE class_members SET status = 'pending' WHERE id = $1`, badr)
	if got := f.openLabs(t, class, badr); len(got) != 0 {
		t.Fatalf("pending: %+v", got)
	}
}
