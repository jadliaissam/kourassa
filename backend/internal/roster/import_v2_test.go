package roster_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/roster"
)

// v2 is a class with a roster and members, to read against v2File:
//
//	m1 / e1  claimed, row 1 updates it (already enrolled)
//	m2 / e2  claimed, no row reaches it (absent, with its member), in group TD1
//	m3       a member with no profile and no row (absent)
//	m4       profile ID F900, row 4 "F-900" (already enrolled by profile ID)
//	m5       verified institutional email, row 5 (already enrolled by email)
//	m6 / e5  claimed, entry ID "K-2"; row 6 "K2" is an ID near match (kept)
//	m7 / e6  claimed, entry name "Ivy I"; row 7 is a name near match (kept)
//	m8 / e7  claimed, entry ID "J8"; row 8 "J 8" is malformed (kept)
//	e3       unclaimed entry (absent); e4 an entry already removed
type v2 struct {
	f                              fixture
	m                              [9]uuid.UUID
	acct                           [9]uuid.UUID
	e1, e2, e3, e4, e5, e6, e7, td uuid.UUID
}

const v2File = "Nom,Apogée,Email,TD\n" +
	"Alice A,A1,alice@uh2.ma,TD1\n" +
	"Nina New,N1,nina@uh2.ma,TDX\n" +
	"Noel NoMail,N2,,TDX\n" +
	"Fay Profile,F-900,fay@uh2.ma,\n" +
	"Gus Mail,G7,gus@uh2.ma,\n" +
	"Kim Near,K2,,\n" +
	"Ivy I,X77,,\n" +
	"Jo J,J 8,,\n"

func newV2(t *testing.T) v2 {
	t.Helper()
	f := newFixture(t)
	v := v2{f: f}
	v.td = f.group(t, "td", "TD1")
	v.m[1], v.acct[1] = f.member(t, "Alice A", "", "")
	v.m[2], v.acct[2] = f.member(t, "Bob B", "", "")
	v.m[3], v.acct[3] = f.member(t, "Eve Unmatched", "", "")
	v.m[4], v.acct[4] = f.member(t, "Fay Profile", "F900", "")
	v.m[5], v.acct[5] = f.member(t, "Gus Mail", "", "gus@uh2.ma")
	v.m[6], v.acct[6] = f.member(t, "Hal H", "", "")
	v.m[7], v.acct[7] = f.member(t, "Ivy I", "", "")
	v.m[8], v.acct[8] = f.member(t, "Jo J", "", "")
	v.e1 = f.entry(t, "Alice A", "A1", "alice@uh2.ma", v.td)
	v.e2 = f.entry(t, "Bob B", "B2", "bob@uh2.ma")
	v.e3 = f.entry(t, "Cleo C", "C3", "")
	v.e4 = f.entry(t, "Dan D", "D4", "")
	v.e5 = f.entry(t, "Hal H", "K-2", "")
	v.e6 = f.entry(t, "Ivy I", "I6", "")
	v.e7 = f.entry(t, "Jo Jay", "J8", "")
	ctx := context.Background()
	for _, c := range [][2]uuid.UUID{{v.e1, v.m[1]}, {v.e2, v.m[2]}, {v.e5, v.m[6]}, {v.e6, v.m[7]}, {v.e7, v.m[8]}} {
		if _, err := f.owner.Exec(ctx, `UPDATE roster_entries SET claimed_by = $2 WHERE id = $1`, c[0], c[1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, `UPDATE roster_entries SET state = 'removed' WHERE id = $1`, v.e4); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`,
		v.m[2], v.td, f.class, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	return v
}

const v2Mapping = `{"name":[0],"institutional_id":1,"email":2,"td":3}`

func (v v2) start(t *testing.T, csv string) roster.ImportView {
	return v.f.start(t, v.f.world.ProfA, "l.csv", []byte(csv))
}

func (v v2) path(imp roster.ImportView, op string) string {
	return v.f.base(v.f.class) + "/roster-imports/" + imp.ID.String() + "/" + op
}

func (v v2) preview(t *testing.T, imp roster.ImportView) roster.Preview {
	t.Helper()
	rec := v.f.do("POST", v.path(imp, "preview"), `{"mapping":`+v2Mapping+`}`, v.f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	return decode[previewView](t, rec).Preview
}

func (v v2) commit(imp roster.ImportView, opts string) (int, string, roster.Summary) {
	rec := v.f.do("POST", v.path(imp, "commit"), `{"mapping":`+v2Mapping+`,"create_groups":true`+opts+`}`, v.f.world.ProfA)
	var s struct{ Summary roster.Summary }
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	return rec.Code, errCode(rec), s.Summary
}

func (v v2) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := v.f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (v v2) status(t *testing.T, member uuid.UUID) string {
	t.Helper()
	var s string
	if err := v.f.owner.QueryRow(context.Background(), `SELECT status FROM class_members WHERE id = $1`, member).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (v v2) state(t *testing.T, entry uuid.UUID) (string, bool) {
	t.Helper()
	var s string
	var claimed bool
	if err := v.f.owner.QueryRow(context.Background(), `SELECT state, claimed_by IS NOT NULL FROM roster_entries WHERE id = $1`, entry).Scan(&s, &claimed); err != nil {
		t.Fatal(err)
	}
	return s, claimed
}

func (v v2) emails(t *testing.T) int {
	return v.count(t, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`)
}

func TestPreviewV2(t *testing.T) {
	v := newV2(t)
	imp := v.start(t, v2File)
	entries := v.count(t, `SELECT count(*) FROM roster_entries`)
	p := v.preview(t, imp)
	want := roster.PreviewSummary{AlreadyEnrolled: 3, New: 4, ToCheck: 3, Absent: 3, Invitable: 1}
	if p.Summary != want {
		t.Errorf("summary %+v, want %+v", p.Summary, want)
	}
	// e2 with its member, e3, and the unmatched member m3; not the near
	// matches' entries, not the entry a malformed row names.
	var gotEntries, gotMembers []uuid.UUID
	for _, a := range p.Absent {
		if a.EntryID != nil {
			gotEntries = append(gotEntries, *a.EntryID)
		}
		if a.MemberID != nil {
			gotMembers = append(gotMembers, *a.MemberID)
		}
	}
	if len(p.Absent) != 3 || len(gotEntries) != 2 || len(gotMembers) != 2 || p.AbsentDigest == "" {
		t.Fatalf("absent %+v", p.Absent)
	}
	has := func(ids []uuid.UUID, id uuid.UUID) bool {
		for _, x := range ids {
			if x == id {
				return true
			}
		}
		return false
	}
	if !has(gotEntries, v.e2) || !has(gotEntries, v.e3) || !has(gotMembers, v.m[2]) || !has(gotMembers, v.m[3]) {
		t.Errorf("absent %+v", p.Absent)
	}
	// Row by row.
	enrolled, near := map[string]bool{}, map[string]bool{}
	for _, r := range p.Rows {
		enrolled[r.InstitutionalID], near[r.InstitutionalID] = r.Enrolled, r.NearMatch
	}
	for id, want := range map[string]bool{"A1": true, "N1": false, "N2": false, "F-900": true, "G7": true, "K2": false, "X77": false} {
		if enrolled[id] != want {
			t.Errorf("row %s enrolled %v", id, enrolled[id])
		}
	}
	if !near["K2"] || !near["X77"] || near["N1"] {
		t.Errorf("near matches %v", near)
	}
	if len(p.UnknownGroups) != 1 || p.UnknownGroups[0].Name != "TDX" || p.UnknownGroups[0].Students != 2 {
		t.Errorf("unknown groups %+v", p.UnknownGroups)
	}
	// The dry run writes nothing.
	if v.count(t, `SELECT count(*) FROM roster_entries`) != entries || v.status(t, v.m[2]) != "active" || v.emails(t) != 0 {
		t.Error("preview changed data")
	}
}

func TestCommitDefaultsKeepAbsent(t *testing.T) {
	v := newV2(t)
	code, ec, s := v.commit(v.start(t, v2File), "")
	if code != http.StatusOK {
		t.Fatalf("commit: %d %s", code, ec)
	}
	if s.Removed != 0 || s.RemovedMembers != 0 || s.Invited != 0 || s.NotInvited != 0 || s.Created != 6 {
		t.Errorf("summary %+v", s)
	}
	if st, claimed := v.state(t, v.e2); st != "active" || !claimed || v.status(t, v.m[2]) != "active" || v.status(t, v.m[3]) != "active" {
		t.Error("the absent were touched")
	}
	if v.emails(t) != 0 {
		t.Error("an email was queued")
	}
}

func TestCommitRemoveAbsentAndInvite(t *testing.T) {
	v := newV2(t)
	f := v.f
	imp := v.start(t, v2File)
	opts := `,"invite_new":true,"remove_absent":true,"expected_absent":3`
	// Another org's professor, a student, an impersonation.
	if rec := f.do("POST", v.path(imp, "commit"), `{"mapping":`+v2Mapping+opts+`}`, f.world.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", v.path(imp, "commit"), `{"mapping":`+v2Mapping+opts+`}`, f.world.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	f.world.EnsureImpersonation(t)
	if rec := f.do("POST", v.path(imp, "commit"), `{"mapping":`+v2Mapping+opts+`}`, f.world.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
	// The count of the preview is required, and must still hold.
	if code, ec, _ := v.commit(imp, `,"remove_absent":true`); code != http.StatusBadRequest || ec != "expected_absent_required" {
		t.Errorf("no count: %d %s", code, ec)
	}
	if code, ec, _ := v.commit(imp, `,"remove_absent":true,"expected_absent":2`); code != http.StatusConflict || ec != "absent_changed" {
		t.Errorf("stale count: %d %s", code, ec)
	}
	// A member who joined after the preview changes the count.
	v.f.member(t, "Late Joiner", "", "")
	if code, ec, _ := v.commit(imp, opts); code != http.StatusConflict || ec != "absent_changed" {
		t.Errorf("a late member: %d %s", code, ec)
	}
	if v.status(t, v.m[2]) != "active" || v.emails(t) != 0 {
		t.Fatal("a refused commit changed data")
	}
	opts = `,"invite_new":true,"remove_absent":true,"expected_absent":4`

	// Joining closed: refused when there is someone to invite.
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET join_enabled = false WHERE id = $1`, f.class); err != nil {
		t.Fatal(err)
	}
	if code, ec, _ := v.commit(imp, opts); code != http.StatusConflict || ec != "join_disabled" {
		t.Errorf("join closed: %d %s", code, ec)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET join_enabled = true WHERE id = $1`, f.class); err != nil {
		t.Fatal(err)
	}

	code, ec, s := v.commit(imp, opts)
	if code != http.StatusOK {
		t.Fatalf("commit: %d %s", code, ec)
	}
	want := roster.Summary{Created: 6, Updated: 1, Skipped: 1, GroupsCreated: 1, Removed: 2, RemovedMembers: 3, Invited: 1, NotInvited: 3}
	if s != want {
		t.Errorf("summary %+v, want %+v", s, want)
	}
	// Removed: the claimed absent member, the unmatched ones; kept: everyone a row reached, even near or malformed.
	for i, want := range map[int]string{1: "active", 2: "removed", 3: "removed", 4: "active", 5: "active", 6: "active", 7: "active", 8: "active"} {
		if got := v.status(t, v.m[i]); got != want {
			t.Errorf("member %d: %s, want %s", i, got, want)
		}
	}
	for e, want := range map[uuid.UUID]string{v.e1: "active", v.e2: "removed", v.e3: "removed", v.e5: "active", v.e6: "active", v.e7: "active"} {
		if st, claimed := v.state(t, e); st != want || (want == "removed" && claimed) {
			t.Errorf("entry %s: %s claimed %v, want %s", e, st, claimed, want)
		}
	}
	// The removal's path: groups dropped, history (the rows) kept, the removed student's topic told.
	if v.count(t, `SELECT count(*) FROM member_groups WHERE member_id = $1`, v.m[2]) != 0 {
		t.Error("the removed member kept a group")
	}
	if v.count(t, `SELECT count(*) FROM class_members WHERE id = ANY($1)`, []uuid.UUID{v.m[2], v.m[3]}) != 2 {
		t.Error("a member row was deleted")
	}
	for _, acct := range []uuid.UUID{v.acct[2], v.acct[3]} {
		if v.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = 'membership.changed'`, "user:"+acct.String()) != 1 {
			t.Errorf("no membership.changed for %s", acct)
		}
	}
	if v.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = 'membership.changed'`, "user:"+v.acct[1].String()) != 0 {
		t.Error("a kept member was told")
	}
	// One email, to the new student with an address; the enrolled ones (by profile ID, by email) get none.
	var payload string
	if err := f.owner.QueryRow(context.Background(), `SELECT payload::text FROM jobs WHERE kind = 'send_email'`).Scan(&payload); err != nil || v.emails(t) != 1 {
		t.Fatalf("emails: %v, %d", err, v.emails(t))
	}
	var joinCode string
	_ = f.owner.QueryRow(context.Background(), `SELECT join_code FROM classes WHERE id = $1`, f.class).Scan(&joinCode)
	if !strings.Contains(payload, `"nina@uh2.ma"`) || !strings.Contains(payload, "roster_invite") || !strings.Contains(payload, "/join?code="+joinCode) {
		t.Errorf("payload %s", payload)
	}
	if v.count(t, `SELECT count(*) FROM roster_invites`) != 1 || v.count(t, `SELECT count(*) FROM accounts WHERE lower(email) = 'nina@uh2.ma'`) != 0 {
		t.Error("invite rows or an account")
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'class.roster_imported'`).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"invited": 1`, `"not_invited": 3`, `"removed": 2`, `"removed_members": 3`, v.m[2].String(), v.m[3].String(), v.e3.String()} {
		if !strings.Contains(meta, w) {
			t.Errorf("audit lacks %s: %s", w, meta)
		}
	}
	// A retried commit is refused and sends nothing more.
	if code, ec, _ := v.commit(imp, opts); code != http.StatusConflict || ec != "import_closed" {
		t.Errorf("retry: %d %s", code, ec)
	}
	if v.emails(t) != 1 || v.count(t, `SELECT count(*) FROM roster_invites`) != 1 {
		t.Error("a retry sent again")
	}
}

func TestRemoveAbsentGuards(t *testing.T) {
	v := newV2(t)
	// Only a malformed row: no valid row.
	imp := v.start(t, "Nom,Apogée,Email,TD\n,N3,n3@uh2.ma,\n")
	if code, ec, _ := v.commit(imp, `,"remove_absent":true,"expected_absent":0`); code != http.StatusConflict || ec != "empty_file_no_removal" {
		t.Fatalf("%d %s", code, ec)
	}
	if code, ec, s := v.commit(imp, ""); code != http.StatusOK || s.Skipped != 1 {
		t.Errorf("plain commit: %d %s %+v", code, ec, s)
	}
	// A valid row that matches nobody: the wrong file.
	imp = v.start(t, "Nom,Apogée,Email,TD\nZed Z,Z1,zed@uh2.ma,\n")
	p := v.preview(t, imp)
	if code, ec, _ := v.commit(imp, fmt.Sprintf(`,"remove_absent":true,"expected_absent":%d`, p.Summary.Absent)); code != http.StatusConflict || ec != "no_overlap" {
		t.Fatalf("%d %s", code, ec)
	}
	for _, m := range v.m[1:] {
		if v.status(t, m) != "active" {
			t.Error("a member was removed")
		}
	}
	if st, _ := v.state(t, v.e2); st != "active" {
		t.Error("an entry was removed")
	}
}

func TestInviteCaps(t *testing.T) {
	// Per import.
	v := newV2(t)
	var b strings.Builder
	b.WriteString("Nom,Apogée,Email,TD\nAlice A,A1,alice@uh2.ma,TD1\n")
	for i := range roster.MaxInvites + 3 {
		fmt.Fprintf(&b, "Stu %d,S%d,s%d@uh2.ma,\n", i, i, i)
	}
	imp := v.start(t, b.String())
	if p := v.preview(t, imp); p.Summary.Invitable != roster.MaxInvites {
		t.Errorf("invitable %d", p.Summary.Invitable)
	}
	_, _, s := v.commit(imp, `,"invite_new":true`)
	if s.Invited != roster.MaxInvites || s.NotInvited != 3 || !s.InviteCapReached || v.emails(t) != roster.MaxInvites {
		t.Errorf("summary %+v, %d emails", s, v.emails(t))
	}

	// Per professor and day: 995 invitations in the last 24 hours, 100 older.
	v = newV2(t)
	ctx := context.Background()
	prof := v.f.world.A.Professor.ID
	if _, err := v.f.owner.Exec(ctx, `INSERT INTO roster_entries (id, org_id, class_id, institutional_id, name)
		SELECT gen_random_uuid(), $1, $2, 'SEED' || g, 'Seed ' || g FROM generate_series(1, 1095) g`, v.f.world.A.Org.ID, v.f.class); err != nil {
		t.Fatal(err)
	}
	if _, err := v.f.owner.Exec(ctx, `INSERT INTO roster_invites (entry_id, org_id, class_id, import_id, sent_by, created_at)
		SELECT e.id, e.org_id, e.class_id, gen_random_uuid(), $1, CASE WHEN row_number() OVER () <= 995 THEN now() - interval '1 hour' ELSE now() - interval '25 hours' END
		FROM roster_entries e WHERE e.institutional_id LIKE 'SEED%'`, prof); err != nil {
		t.Fatal(err)
	}
	var b2 strings.Builder
	b2.WriteString("Nom,Apogée,Email,TD\nAlice A,A1,alice@uh2.ma,TD1\n")
	for i := range 10 {
		fmt.Fprintf(&b2, "Day %d,DAY%d,d%d@uh2.ma,\n", i, i, i)
	}
	imp = v.start(t, b2.String())
	if p := v.preview(t, imp); p.Summary.Invitable != 5 {
		t.Errorf("invitable %d", p.Summary.Invitable)
	}
	_, _, s = v.commit(imp, `,"invite_new":true`)
	if s.Invited != 5 || s.NotInvited != 5 || !s.InviteCapReached || v.emails(t) != 5 {
		t.Errorf("summary %+v, %d emails", s, v.emails(t))
	}
	// The allowance is spent: the next import invites no one, and joining
	// closed is no reason to refuse when nobody is to be invited.
	if _, err := v.f.owner.Exec(ctx, `UPDATE classes SET join_enabled = false WHERE id = $1`, v.f.class); err != nil {
		t.Fatal(err)
	}
	imp = v.start(t, "Nom,Apogée,Email,TD\nAlice A,A1,alice@uh2.ma,TD1\nLate One,L1,l1@uh2.ma,\n")
	if code, ec, s := v.commit(imp, `,"invite_new":true`); code != http.StatusOK || s.Invited != 0 || s.NotInvited != 1 || !s.InviteCapReached {
		t.Errorf("spent: %d %s %+v", code, ec, s)
	}
}

func TestV2IDOR(t *testing.T) {
	v := newV2(t)
	imp := v.start(t, v2File)
	cases := []authztest.IDORCase{{Name: "preview", Method: "POST", Path: v.path(imp, "preview"), Body: `{"mapping":` + v2Mapping + `}`, Leak: "Bob B"}}
	authztest.RunIDOR(t, v.f.h, v.f.world.ProfB, cases)
	authztest.RunIDOR(t, v.f.h, v.f.world.StudentAC, cases)
}

// expected_absent_digest: a commit removes only the people its preview
// listed; the same count of absent people but another set is refused.
func TestCommitAbsentDigest(t *testing.T) {
	v := newV2(t)
	imp := v.start(t, v2File)
	p := v.preview(t, imp)
	// An absent member leaves and a late one joins: the count holds.
	if _, err := v.f.owner.Exec(context.Background(), `UPDATE class_members SET status = 'removed' WHERE id = $1`, v.m[3]); err != nil {
		t.Fatal(err)
	}
	late, _ := v.f.member(t, "Late Joiner", "", "")
	opts := fmt.Sprintf(`,"remove_absent":true,"expected_absent":%d,"expected_absent_digest":%q`, p.Summary.Absent, p.AbsentDigest)
	if code, ec, _ := v.commit(imp, opts); code != http.StatusConflict || ec != "absent_changed" {
		t.Fatalf("another set: %d %s", code, ec)
	}
	if v.status(t, late) != "active" || v.status(t, v.m[2]) != "active" {
		t.Fatal("a refused commit removed someone")
	}
	// The preview of now commits.
	p = v.preview(t, imp)
	opts = fmt.Sprintf(`,"remove_absent":true,"expected_absent":%d,"expected_absent_digest":%q`, p.Summary.Absent, p.AbsentDigest)
	if code, ec, _ := v.commit(imp, opts); code != http.StatusOK {
		t.Fatalf("current digest: %d %s", code, ec)
	}
	if v.status(t, late) != "removed" {
		t.Error("the late member was not removed")
	}
}
