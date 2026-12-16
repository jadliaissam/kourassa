package roster_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
)

// member is a student account of the class's org with an active membership
// and, when id or email is set, a profile (the email verified).
func (f fixture) member(t *testing.T, name, id, email string) (member, account uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	org := f.world.A.Org.ID
	acct, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org,
		Email: uuid.NewString() + "@gmail.test", DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	member = db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`,
		member, org, f.class, acct.ID); err != nil {
		t.Fatal(err)
	}
	if id != "" || email != "" {
		if _, err := f.owner.Exec(ctx, `INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_email, institutional_email_verified_at)
			VALUES ($1, $2, nullif($3, ''), nullif($4, ''), CASE WHEN $4 = '' THEN NULL ELSE now() END)`, acct.ID, org, id, email); err != nil {
			t.Fatal(err)
		}
	}
	return member, acct.ID
}

func (f fixture) entry(t *testing.T, name, id, email string, groups ...uuid.UUID) uuid.UUID {
	t.Helper()
	e := db.NewID()
	if groups == nil {
		groups = []uuid.UUID{}
	}
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO roster_entries (id, org_id, class_id, institutional_id, name, email, group_ids)
		VALUES ($1, $2, $3, nullif($4, ''), $5, nullif($6, ''), $7)`, e, f.world.A.Org.ID, f.class, id, name, email, groups); err != nil {
		t.Fatal(err)
	}
	return e
}

func (f fixture) group(t *testing.T, kind, name string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", f.base(f.class)+"/groups", `{"kind":"`+kind+`","name":"`+name+`"}`, f.world.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("group: %d %s", rec.Code, rec.Body)
	}
	return decode[struct{ Group struct{ ID uuid.UUID } }](t, rec).Group.ID
}

type matchList struct {
	Matches   []roster.Match
	Unmatched []roster.MatchMember
}

func (f fixture) matches(t *testing.T) matchList {
	t.Helper()
	rec := f.do("GET", f.base(f.class)+"/matches", "", f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("matches: %d %s", rec.Code, rec.Body)
	}
	return decode[matchList](t, rec)
}

func (f fixture) confirm(member, entry uuid.UUID) *http.Response {
	rec := f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+member.String()+`","entry_id":"`+entry.String()+`"}`, f.world.ProfA)
	return rec.Result()
}

func TestMatchJourney(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	td1, tp2 := f.group(t, "td", "TD1"), f.group(t, "tp", "TP2")
	e1 := f.entry(t, "Benali Amina", "r13-0045", "", td1, tp2)
	e2 := f.entry(t, "Alaoui Karim", "", "K.Alaoui@uh2.ac.ma")
	e3 := f.entry(t, "Idrissi Nora", "999", "")
	s1, a1 := f.member(t, "Amina", "R130045", "")
	s2, a2 := f.member(t, "Karim", "", "k.alaoui@uh2.ac.ma")
	s3, _ := f.member(t, "Amine", "R130045", "")
	s4, _ := f.member(t, "Sans profil", "", "")

	l := f.matches(t)
	got := map[[2]uuid.UUID]string{}
	for _, m := range l.Matches {
		got[[2]uuid.UUID{m.Member.ID, m.Entry.ID}] = m.By
	}
	want := map[[2]uuid.UUID]string{{s1, e1}: "id", {s3, e1}: "id", {s2, e2}: "email"}
	if len(got) != len(want) {
		t.Errorf("matches %v", got)
	}
	for k, by := range want {
		if got[k] != by {
			t.Errorf("match %v: %q, want %q", k, got[k], by)
		}
	}
	if len(l.Unmatched) != 1 || l.Unmatched[0].ID != s4 {
		t.Errorf("unmatched %+v", l.Unmatched)
	}
	// Suggesting claims nothing: a match needs the professor's confirmation.
	var claimed int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM roster_entries WHERE class_id = $1 AND claimed_by IS NOT NULL`, f.class).Scan(&claimed); err != nil || claimed != 0 {
		t.Errorf("%d claimed before any confirmation %v", claimed, err)
	}

	// Confirmed: claimed, the entry's groups, the student's ID confirmed (the roster's form, reduced).
	if res := f.confirm(s1, e1); res.StatusCode != http.StatusOK {
		t.Fatalf("confirm: %d", res.StatusCode)
	}
	var groups int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM member_groups WHERE member_id = $1 AND group_id = ANY($2)`, s1, []uuid.UUID{td1, tp2}).Scan(&groups); err != nil || groups != 2 {
		t.Errorf("%d groups %v", groups, err)
	}
	var pid string
	var confirmed bool
	if err := f.owner.QueryRow(ctx, `SELECT institutional_id, institutional_id_confirmed_at IS NOT NULL FROM student_profiles WHERE account_id = $1`, a1).Scan(&pid, &confirmed); err != nil || pid != "R130045" || !confirmed {
		t.Errorf("profile %q %v %v", pid, confirmed, err)
	}

	// Acceptance: one roster entry cannot be claimed twice.
	rec := f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+s3.String()+`","entry_id":"`+e1.String()+`"}`, f.world.ProfA)
	if rec.Code != http.StatusConflict || errCode(rec) != "entry_claimed" {
		t.Errorf("claimed twice: %d %s", rec.Code, rec.Body)
	}
	// No match, no confirmation.
	rec = f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+s4.String()+`","entry_id":"`+e3.String()+`"}`, f.world.ProfA)
	if rec.Code != http.StatusConflict || errCode(rec) != "no_match" {
		t.Errorf("no match: %d %s", rec.Code, rec.Body)
	}
	// By email: claimed; the entry has no ID, so the student's stays unconfirmed.
	if res := f.confirm(s2, e2); res.StatusCode != http.StatusOK {
		t.Fatalf("by email: %d", res.StatusCode)
	}
	if err := f.owner.QueryRow(ctx, `SELECT institutional_id_confirmed_at IS NOT NULL FROM student_profiles WHERE account_id = $1`, a2).Scan(&confirmed); err != nil || confirmed {
		t.Errorf("email-only match confirmed an ID: %v %v", confirmed, err)
	}
	rec = f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+s2.String()+`","entry_id":"`+e3.String()+`"}`, f.world.ProfA)
	if errCode(rec) != "member_claimed" {
		t.Errorf("a second entry for one member: %d %s", rec.Code, rec.Body)
	}

	// Matched students leave the list; s3 is now unmatched (its entry is taken).
	l = f.matches(t)
	if len(l.Matches) != 0 || len(l.Unmatched) != 2 {
		t.Errorf("after: %+v", l)
	}
	var audits int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'class.roster_matched'`).Scan(&audits); err != nil || audits != 2 {
		t.Errorf("%d audits %v", audits, err)
	}

	// A student whose ID another roster confirmed, matched here by email to an
	// entry with another ID: claimed, but the confirmed ID stays.
	e4 := f.entry(t, "Tazi Omar", "X9", "o.tazi@uh2.ac.ma")
	s5, a5 := f.member(t, "Omar", "R777", "o.tazi@uh2.ac.ma")
	if _, err := f.owner.Exec(ctx, `UPDATE student_profiles SET institutional_id_confirmed_at = now() WHERE account_id = $1`, a5); err != nil {
		t.Fatal(err)
	}
	rec = f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+s5.String()+`","entry_id":"`+e4.String()+`"}`, f.world.ProfA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"confirmed_id_kept":true`) {
		t.Errorf("confirmed elsewhere: %d %s", rec.Code, rec.Body)
	}
	if err := f.owner.QueryRow(ctx, `SELECT institutional_id FROM student_profiles WHERE account_id = $1`, a5).Scan(&pid); err != nil || pid != "R777" {
		t.Errorf("a confirmed ID overwritten: %q %v", pid, err)
	}

	// A removed member's claim is released: the entry can be matched again.
	if rec := f.do("POST", f.base(f.class)+"/members/"+s1.String()+"/remove", "", f.world.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	var claimedBy *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT claimed_by FROM roster_entries WHERE id = $1`, e1).Scan(&claimedBy); err != nil || claimedBy != nil {
		t.Errorf("claim after removal: %v %v", claimedBy, err)
	}
	if res := f.confirm(s3, e1); res.StatusCode != http.StatusOK {
		t.Errorf("the released entry, to the other student: %d", res.StatusCode)
	}

	// Access: another professor's class is not found; students and the admin are refused.
	if rec := f.do("GET", f.base(f.class)+"/matches", "", f.world.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other professor: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"student": f.world.StudentAC, "admin": f.world.AdminC} {
		if rec := f.do("GET", f.base(f.class)+"/matches", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+s3.String()+`","entry_id":"`+e3.String()+`"}`, f.world.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation confirms: %d", rec.Code)
	}
}

func TestIdentityReviews(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m1, a1 := f.member(t, "Nora", "A1000", "")
	// Matched to this class's roster: its professor reviews her ID changes.
	e1 := f.entry(t, "Nora", "A1000", "")
	if _, err := f.owner.Exec(ctx, `UPDATE roster_entries SET claimed_by = $1 WHERE id = $2`, m1, e1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE student_profiles SET institutional_id_confirmed_at = now() WHERE account_id = $1`, a1); err != nil {
		t.Fatal(err)
	}
	review := func(account uuid.UUID, newID string) uuid.UUID {
		id := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO identity_reviews (id, org_id, account_id, old_institutional_id, new_institutional_id) VALUES ($1, $2, $3, 'A1000', nullif($4, ''))`,
			id, f.world.A.Org.ID, account, newID); err != nil {
			t.Fatal(err)
		}
		return id
	}
	r1 := review(a1, "B2000")
	// A student of the org outside the class: not this professor's to review.
	org := f.world.A.Org.ID
	outsider, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: "out@gmail.test", DisplayName: "Out"})
	if err != nil {
		t.Fatal(err)
	}
	r2 := review(outsider.ID, "C3000")
	// In the class but matched to no entry of its roster: not listed either.
	_, unmatched := f.member(t, "Sans liste", "Z1", "")
	review(unmatched, "Z2")
	at := func(id uuid.UUID) string {
		var c time.Time
		if err := f.owner.QueryRow(ctx, `SELECT created_at FROM identity_reviews WHERE id = $1`, id).Scan(&c); err != nil {
			t.Fatal(err)
		}
		b, _ := c.MarshalJSON()
		return `{"created_at":` + string(b) + `}`
	}

	rec := f.do("GET", f.base(f.class)+"/identity-reviews", "", f.world.ProfA)
	list := decode[struct{ Reviews []roster.Review }](t, rec).Reviews
	if len(list) != 1 || list[0].ID != r1 || *list[0].NewInstitutionalID != "B2000" || list[0].OldInstitutionalID != "A1000" {
		t.Fatalf("reviews %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", f.base(f.class)+"/identity-reviews/"+r2.String()+"/approve", at(r2), f.world.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an outsider's review: %d", rec.Code)
	}
	if rec := f.do("POST", f.base(f.class)+"/identity-reviews/"+r1.String()+"/approve", at(r1), f.world.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	// The student asked again after the professor loaded the list: refused.
	seen := at(r1)
	if _, err := f.owner.Exec(ctx, `UPDATE identity_reviews SET new_institutional_id = 'R9', created_at = now() + interval '1 second' WHERE id = $1`, r1); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", f.base(f.class)+"/identity-reviews/"+r1.String()+"/approve", seen, f.world.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "review_changed" {
		t.Errorf("changed meanwhile: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE identity_reviews SET new_institutional_id = 'B2000' WHERE id = $1`, r1); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", f.base(f.class)+"/identity-reviews/"+r1.String()+"/approve", at(r1), f.world.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	var pid string
	var confirmed bool
	if err := f.owner.QueryRow(ctx, `SELECT institutional_id, institutional_id_confirmed_at IS NOT NULL FROM student_profiles WHERE account_id = $1`, a1).Scan(&pid, &confirmed); err != nil || pid != "B2000" || !confirmed {
		t.Errorf("approved: %q %v %v", pid, confirmed, err)
	}
	if rec := f.do("POST", f.base(f.class)+"/identity-reviews/"+r1.String()+"/reject", seen, f.world.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("decided twice: %d", rec.Code)
	}

	// A removal request, rejected: the ID stays.
	r3 := review(a1, "")
	if rec := f.do("POST", f.base(f.class)+"/identity-reviews/"+r3.String()+"/reject", at(r3), f.world.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body)
	}
	var status string
	var decidedBy uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT status, decided_by FROM identity_reviews WHERE id = $1`, r3).Scan(&status, &decidedBy); err != nil || status != "rejected" || decidedBy != f.world.A.Professor.ID {
		t.Errorf("rejected: %q %v %v", status, decidedBy, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT institutional_id FROM student_profiles WHERE account_id = $1`, a1).Scan(&pid); err != nil || pid != "B2000" {
		t.Errorf("after rejection: %q %v", pid, err)
	}
	var audits int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('class.identity_review_approved', 'class.identity_review_rejected')`).Scan(&audits); err != nil || audits != 2 {
		t.Errorf("%d audits %v", audits, err)
	}
}

// TestMatchAttachesLoginEmail: confirming a match makes the entry's email a
// login email of the student's account, without any email sent; an address
// the account has, another account holds, or past the limit is left alone and
// the match stands.
func TestMatchAttachesLoginEmail(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	org := f.world.A.Org.ID
	outcome := func(member, entry uuid.UUID) *string {
		t.Helper()
		rec := f.do("POST", f.base(f.class)+"/matches/confirm", `{"member_id":"`+member.String()+`","entry_id":"`+entry.String()+`"}`, f.world.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
		}
		return decode[struct {
			Matched struct {
				LoginEmail *string `json:"login_email"`
			}
		}](t, rec).Matched.LoginEmail
	}
	logins := func(account uuid.UUID) []string {
		t.Helper()
		rows, err := f.owner.Query(ctx, `SELECT email FROM account_emails WHERE account_id = $1 AND password_hash IS NULL AND verified_at IS NULL ORDER BY created_at`, account)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var e string
			if err := rows.Scan(&e); err != nil {
				t.Fatal(err)
			}
			out = append(out, e)
		}
		return out
	}
	claimed := func(entry uuid.UUID) bool {
		t.Helper()
		var c bool
		if err := f.owner.QueryRow(ctx, `SELECT claimed_by IS NOT NULL FROM roster_entries WHERE id = $1`, entry).Scan(&c); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// Added: matched by ID, the list's email becomes a login email; no email sent.
	m1, a1 := f.member(t, "Amina", "A1", "")
	e1 := f.entry(t, "Benali Amina", "A1", "amina.benali@uh2.ac.ma")
	if got := outcome(m1, e1); got == nil || *got != "added" {
		t.Fatalf("added: %v", got)
	}
	if l := logins(a1); len(l) != 1 || l[0] != "amina.benali@uh2.ac.ma" {
		t.Errorf("login emails %v", l)
	}
	var mails, audits, pending int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&mails); err != nil || mails != 0 {
		t.Errorf("%d emails sent %v", mails, err)
	}
	// It waits for the student's yes before it signs in.
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM account_email_proposals p JOIN account_emails e ON e.id = p.email_id WHERE e.account_id = $1`, a1).Scan(&pending); err != nil || pending != 1 {
		t.Errorf("%d proposals %v", pending, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'account.login_email_added' AND target_id = $1 AND org_id = $2 AND meta->>'from' = 'roster'`, a1, org).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("%d audits %v", audits, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'class.roster_matched' AND meta->>'login_email' = 'added'`).Scan(&audits); err != nil || audits != 1 {
		t.Errorf("%d match audits %v", audits, err)
	}

	// Already: matched by its verified institutional email, which is the address.
	m2, a2 := f.member(t, "Karim", "", "k.alaoui@uh2.ac.ma")
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET email = 'k.alaoui@uh2.ac.ma' WHERE id = $1`, a2); err != nil {
		t.Fatal(err)
	}
	e2 := f.entry(t, "Alaoui Karim", "", "K.Alaoui@uh2.ac.ma")
	if got := outcome(m2, e2); got == nil || *got != "already" {
		t.Errorf("already: %v", got)
	}

	// Taken: another account's primary address; another account's login
	// email. The match stands, nothing is attached.
	m3, a3 := f.member(t, "Nora", "N3", "")
	e3 := f.entry(t, "Idrissi Nora", "N3", "")
	var other string
	if err := f.owner.QueryRow(ctx, `SELECT email FROM accounts WHERE kind = 'professor' LIMIT 1`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE roster_entries SET email = $1 WHERE id = $2`, strings.ToUpper(other), e3); err != nil {
		t.Fatal(err)
	}
	if got := outcome(m3, e3); got == nil || *got != "taken" {
		t.Errorf("taken (primary): %v", got)
	}
	if !claimed(e3) || len(logins(a3)) != 0 {
		t.Errorf("taken: claimed %v, logins %v", claimed(e3), logins(a3))
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO account_emails (id, account_id, email) VALUES ($1, $2, 'shared@uh2.ac.ma')`, db.NewID(), a1); err != nil {
		t.Fatal(err)
	}
	m4, a4 := f.member(t, "Omar", "O4", "")
	e4 := f.entry(t, "Tazi Omar", "O4", "shared@uh2.ac.ma")
	if got := outcome(m4, e4); got == nil || *got != "taken" {
		t.Errorf("taken (login email): %v", got)
	}
	if !claimed(e4) || len(logins(a4)) != 0 {
		t.Errorf("taken twice: claimed %v, logins %v", claimed(e4), logins(a4))
	}

	// Limit: an account with MaxLoginEmails keeps them.
	m5, a5 := f.member(t, "Sara", "S5", "")
	for i := range 5 {
		if _, err := f.owner.Exec(ctx, `INSERT INTO account_emails (id, account_id, email) VALUES ($1, $2, $3)`, db.NewID(), a5, uuid.NewString()+"@x.test"); err != nil {
			t.Fatal(i, err)
		}
	}
	e5 := f.entry(t, "Sara", "S5", "sara@uh2.ac.ma")
	if got := outcome(m5, e5); got == nil || *got != "limit" {
		t.Errorf("limit: %v", got)
	}

	// No email on the entry: nothing to attach (null).
	m6, _ := f.member(t, "Hind", "H6", "")
	e6 := f.entry(t, "Hind", "H6", "")
	if got := outcome(m6, e6); got != nil {
		t.Errorf("no email: %v", *got)
	}
}
