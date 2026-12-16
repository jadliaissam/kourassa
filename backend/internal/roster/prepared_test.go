package roster_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/roster"
)

func (f fixture) prepare(t *testing.T, want int, entries ...uuid.UUID) roster.PrepareResult {
	t.Helper()
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = fmt.Sprintf("%q", e)
	}
	rec := f.do("POST", f.base(f.class)+"/roster/accounts", `{"entry_ids":[`+strings.Join(ids, ",")+`]}`, f.world.ProfA)
	if rec.Code != want {
		t.Fatalf("prepare: %d %s", rec.Code, rec.Body)
	}
	if want != http.StatusOK {
		return roster.PrepareResult{}
	}
	return decode[struct{ Result roster.PrepareResult }](t, rec).Result
}

func reasons(r roster.PrepareResult) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, s := range r.Skipped {
		out[s.EntryID] = s.Reason
	}
	return out
}

// The professor makes accounts for the list's remaining students: each with
// the list's email, name and ID, a member of the class with the entry's
// groups, the entry claimed; no email sent, no password, no Google identity.
func TestPrepareAccounts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	org := f.world.A.Org.ID
	td1 := f.group(t, "td", "TD1")
	e1 := f.entry(t, "Benali Amina", "R130045", "Amina.Benali@uh2.ac.ma", td1)
	e2 := f.entry(t, "Alaoui Karim", "R130046", "")            // no email
	e3 := f.entry(t, "Idrissi Nora", "", "not-an-email")       // invalid
	e4 := f.entry(t, "Taken Sara", "", f.world.StudentA.Email) // an existing student's address
	_, _ = f.member(t, "Omar", "R130099", "")
	e5 := f.entry(t, "Omar Z", "R130099", "omar@uh2.ac.ma") // the ID is another student's

	m := f.matches(t)
	_ = m
	rec := f.do("GET", f.base(f.class)+"/matches", "", f.world.ProfA)
	listed := decode[struct {
		UnclaimedEntries []roster.UnclaimedEntry `json:"unclaimed_entries"`
	}](t, rec).UnclaimedEntries
	if len(listed) != 5 {
		t.Fatalf("unclaimed %d: %+v", len(listed), listed)
	}

	r := f.prepare(t, http.StatusOK, e1, e2, e3, e4, e5)
	if r.Created != 1 || r.Enrolled != 0 {
		t.Fatalf("result %+v", r)
	}
	why := reasons(r)
	want := map[uuid.UUID]string{e2: "no_email", e3: "invalid_email", e4: "has_account", e5: "has_account"}
	for e, w := range want {
		if why[e] != w {
			t.Errorf("entry %s: %q, want %q (%+v)", e, why[e], w, why)
		}
	}

	var acct uuid.UUID
	var email, name string
	var unclaimed bool
	if err := f.owner.QueryRow(ctx, `SELECT a.id, a.email, a.display_name,
			a.prepared_at IS NOT NULL AND a.password_hash IS NULL AND a.google_sub IS NULL AND a.email_verified_at IS NULL
		FROM roster_entries e JOIN class_members m ON m.id = e.claimed_by JOIN accounts a ON a.id = m.account_id
		WHERE e.id = $1 AND m.status = 'active'`, e1).Scan(&acct, &email, &name, &unclaimed); err != nil {
		t.Fatal(err)
	}
	if email != "Amina.Benali@uh2.ac.ma" || name != "Benali Amina" || !unclaimed {
		t.Errorf("account %s %q %q unclaimed=%v", acct, email, name, unclaimed)
	}
	var id string
	if err := f.owner.QueryRow(ctx, `SELECT institutional_id FROM student_profiles WHERE account_id = $1 AND org_id = $2`, acct, org).Scan(&id); err != nil || id != "R130045" {
		t.Errorf("profile id %q %v", id, err)
	}
	var inGroup, mails, audits int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM member_groups g JOIN class_members m ON m.id = g.member_id WHERE g.group_id = $1 AND m.account_id = $2`, td1, acct).Scan(&inGroup); err != nil || inGroup != 1 {
		t.Errorf("group %d %v", inGroup, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&mails); err != nil || mails != 0 {
		t.Errorf("%d emails %v", mails, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'class.roster_accounts_prepared' AND org_id = $1`, org).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("%d audits %v", audits, err)
	}

	// The prepared member is listed, the entry no longer is; again: claimed.
	rec = f.do("GET", f.base(f.class)+"/matches", "", f.world.ProfA)
	after := decode[struct {
		UnclaimedEntries []roster.UnclaimedEntry `json:"unclaimed_entries"`
		Prepared         []roster.PreparedMember `json:"prepared"`
	}](t, rec)
	if len(after.UnclaimedEntries) != 4 || len(after.Prepared) != 1 || after.Prepared[0].AccountID != acct {
		t.Errorf("after %+v", after)
	}
	if r := f.prepare(t, http.StatusOK, e1); reasons(r)[e1] != "claimed" {
		t.Errorf("again %+v", r)
	}

	// Another class of the same professor with the same student on its list:
	// the prepared account is reused, not duplicated.
	other := f.sibling(t)
	f2 := f
	f2.class = other
	e6 := f2.entry(t, "Benali Amina", "", "amina.benali@uh2.ac.ma")
	if r := f2.prepare(t, http.StatusOK, e6); r.Created != 0 || r.Enrolled != 1 {
		t.Errorf("reuse %+v", r)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE lower(email) = 'amina.benali@uh2.ac.ma'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d accounts %v", n, err)
	}

	// Bad requests.
	if rec := f.do("POST", f.base(f.class)+"/roster/accounts", `{"entry_ids":[]}`, f.world.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("empty: %d", rec.Code)
	}
}

// Only the class's professor: another org's professor, a student, an
// impersonating admin (read-only) are refused; another class's entry is
// not found.
func TestPrepareAccess(t *testing.T) {
	f := newFixture(t)
	e := f.entry(t, "Benali Amina", "", "amina@uh2.ac.ma")
	body := `{"entry_ids":["` + e.String() + `"]}`
	path := f.base(f.class) + "/roster/accounts"
	if rec := f.do("POST", path, body, f.world.ProfB); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("prof B: %d", rec.Code)
	}
	if rec := f.do("POST", path, body, f.world.StudentAC); rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Errorf("student: %d", rec.Code)
	}
	f.world.EnsureImpersonation(t)
	if rec := f.do("POST", path, body, f.world.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonating: %d", rec.Code)
	}
	other := f.sibling(t)
	if rec := f.do("POST", f.base(other)+"/roster/accounts", body, f.world.ProfA); rec.Code != http.StatusOK || reasons(decode[struct{ Result roster.PrepareResult }](t, rec).Result)[e] != "not_found" {
		t.Errorf("other class: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM accounts WHERE email = 'amina@uh2.ac.ma'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d accounts %v", n, err)
	}
}

// sibling is another class of A's professor, in the same semester.
func (f fixture) sibling(t *testing.T) uuid.UUID {
	t.Helper()
	var course, sem uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT course_id, semester_id FROM classes WHERE id = $1`, f.class).Scan(&course, &sem); err != nil {
		t.Fatal(err)
	}
	rec := f.do("POST", "/app/classes", fmt.Sprintf(`{"title":"L3 B","course_id":%q,"semester_id":%q}`, course, sem), f.world.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("class: %d %s", rec.Code, rec.Body)
	}
	return decode[struct{ Class struct{ ID uuid.UUID } }](t, rec).Class.ID
}
