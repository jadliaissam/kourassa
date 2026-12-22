package studentmerge_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
)

// prepared creates a prepared account of org A nobody has claimed.
func (f fixture) prepared(t *testing.T, name string) (uuid.UUID, string) {
	t.Helper()
	*f.n++
	id := uuid.New()
	email := fmt.Sprintf("p%d@liste.test", *f.n)
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, prepared_at) VALUES ($1, 'student', $2, $3, $4, now())`,
		id, f.world.A.Org.ID, email, name)
	return id, email
}

func (f fixture) preparedMerge(class, prepared, member uuid.UUID, c *http.Cookie) *httptestRecorder {
	rec := f.do("POST", "/app/classes/"+class.String()+"/prepared-merges",
		fmt.Sprintf(`{"prepared_member_id":%q,"member_id":%q}`, prepared, member), c)
	return &httptestRecorder{rec.Code, rec.Body.Bytes()}
}

type httptestRecorder struct {
	Code int
	Body []byte
}

func (r *httptestRecorder) code() string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(r.Body, &b)
	return b.Error.Code
}

// The professor merges the prepared account (with the marks) into the
// student's own account, both members of the class: the student's empty
// membership is dropped, the prepared one moves to the student, the list's
// address becomes a proposed login email, the prepared account is gone.
func TestPreparedMerge(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class := f.class(t, "L3")
	prep, prepEmail := f.prepared(t, "Benali Amina")
	pm := f.member(t, class, prep, "active")
	f.mark(t, class, pm)
	own := f.student(t, "Amina", "active")
	om := f.member(t, class, own, "active")

	rec := f.preparedMerge(class, pm, om, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	var res studentmerge.Result
	_ = json.Unmarshal(rec.Body, &res)
	if res.KeptID != own || len(res.LoginEmails) != 1 || res.LoginEmails[0] != prepEmail {
		t.Errorf("result %+v", res)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, prep).Scan(&n); err != nil || n != 0 {
		t.Errorf("prepared account left: %d %v", n, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members WHERE class_id = $1 AND account_id = $2 AND status = 'active'`, class, own).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d active memberships %v", n, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM participation_marks pm JOIN class_members m ON m.id = pm.member_id WHERE m.account_id = $1`, own).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d marks %v", n, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM account_emails e JOIN account_email_proposals p ON p.email_id = e.id
		WHERE e.account_id = $1 AND e.email = $2 AND e.verified_at IS NULL AND e.password_hash IS NULL`, own, prepEmail).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d proposed login emails %v", n, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'class.prepared_account_merged' AND org_id = $1`, w.A.Org.ID).Scan(&n); err != nil || n != 1 {
		t.Errorf("%d audits %v", n, err)
	}
}

func TestPreparedMergeRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.class(t, "L3")
	prep, _ := f.prepared(t, "Prep")
	pm := f.member(t, class, prep, "active")
	own := f.student(t, "Own", "active")
	om := f.member(t, class, own, "active")
	// A claimed prepared account (a password set by "forgot password").
	claimed, _ := f.prepared(t, "Claimed")
	f.exec(t, `UPDATE accounts SET email_verified_at = now(), password_hash = 'x' WHERE id = $1`, claimed)
	cm := f.member(t, class, claimed, "active")
	// Both holding records in this class.
	prep2, _ := f.prepared(t, "Prep2")
	pm2 := f.member(t, class, prep2, "active")
	f.mark(t, class, pm2)
	own2 := f.student(t, "Own2", "active")
	om2 := f.member(t, class, own2, "active")
	f.mark(t, class, om2)
	other := f.class(t, "Other")
	om3 := f.member(t, other, f.student(t, "Elsewhere", "active"), "active")

	cases := []struct {
		name             string
		prepared, member uuid.UUID
		c                interface{ String() string }
		code             int
		err              string
	}{
		{"claimed", cm, om, nil, http.StatusConflict, "not_prepared"},
		{"not prepared", om, pm, nil, http.StatusConflict, "not_prepared"},
		{"keep prepared", pm, pm2, nil, http.StatusBadRequest, "keep_prepared"},
		{"same", pm, pm, nil, http.StatusBadRequest, "same_account"},
		{"other class", pm, om3, nil, http.StatusNotFound, "not_found"},
		{"conflict", pm2, om2, nil, http.StatusConflict, "merge_conflict"},
	}
	for _, tc := range cases {
		rec := f.preparedMerge(class, tc.prepared, tc.member, w.ProfA)
		if rec.Code != tc.code || rec.code() != tc.err {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body)
		}
	}
	// The conflict rolled back: the student's membership still active.
	var status string
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM class_members WHERE id = $1`, om2).Scan(&status); err != nil || status != "active" {
		t.Errorf("after conflict: %q %v", status, err)
	}
	// Another org's professor, a student, an impersonating admin.
	if rec := f.preparedMerge(class, pm, om, w.ProfB); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("prof B: %d", rec.Code)
	}
	if rec := f.preparedMerge(class, pm, om, w.StudentAC); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.preparedMerge(class, pm, om, w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonating: %d", rec.Code)
	}
}

// The admin's merge carries the absorbed account's addresses: its proven
// signup address with its password (the student signs in as before).
func TestMergeCarriesEmails(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	keep, absorb := f.student(t, "Keep", "active"), f.student(t, "Absorb", "active")
	f.exec(t, `UPDATE accounts SET password_hash = 'hash-absorb' WHERE id = $1`, absorb)
	var email string
	if err := f.owner.QueryRow(ctx, `SELECT email FROM accounts WHERE id = $1`, absorb).Scan(&email); err != nil {
		t.Fatal(err)
	}
	f.reauth(t)
	rec := f.merge(keep, absorb)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	var hash *string
	var verified bool
	if err := f.owner.QueryRow(ctx, `SELECT password_hash, verified_at IS NOT NULL FROM account_emails WHERE account_id = $1 AND email = $2`, keep, email).Scan(&hash, &verified); err != nil {
		t.Fatal(err)
	}
	if hash == nil || *hash != "hash-absorb" || !verified {
		t.Errorf("carried %v %v", hash, verified)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM account_email_proposals p JOIN account_emails e ON e.id = p.email_id WHERE e.account_id = $1`, keep).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d proposals %v", n, err)
	}
}
