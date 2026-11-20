package attendance_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
)

// seedM11 gives a member M11's stored data, written as the owner (the sweep
// and the routes that write them are tested in internal/engagement and
// internal/risk): the badges given (earned an hour apart, oldest first),
// the leaderboard opt-in, and a professor's snooze of the absences flag with
// the note "SNOOZE-<tag>".
func seedM11(t *testing.T, f fixture, class, member uuid.UUID, tag string, optin bool, badges ...string) {
	t.Helper()
	ctx := context.Background()
	w := f.world
	for i, b := range badges {
		if _, err := f.owner.Exec(ctx, `INSERT INTO member_badges (member_id, class_id, org_id, badge, earned_at)
			VALUES ($1, $2, $3, $4, now() - make_interval(hours => $5))`, member, class, w.A.Org.ID, b, len(badges)-i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET leaderboard_optin = $2 WHERE id = $1`, member, optin); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO member_flag_snoozes (member_id, class_id, org_id, rule, until, note, snoozed_by)
		VALUES ($1, $2, $3, 'absences', now() + interval '14 days', 'SNOOZE-' || $4::text, $5)`, member, class, w.A.Org.ID, tag, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
}

// m11State is what a membership holds of M11: its badges (sorted), its
// opt-in and its number of snoozes.
type m11State struct {
	badges  string
	optin   bool
	snoozes int
}

func (f fixture) m11State(t *testing.T, member uuid.UUID) m11State {
	t.Helper()
	var s m11State
	if err := f.owner.QueryRow(context.Background(), `SELECT
		  coalesce((SELECT string_agg(badge, ',' ORDER BY badge) FROM member_badges WHERE member_id = $1), ''),
		  (SELECT leaderboard_optin FROM class_members WHERE id = $1),
		  (SELECT count(*) FROM member_flag_snoozes WHERE member_id = $1)`, member).Scan(&s.badges, &s.optin, &s.snoozes); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestStudentExportM11 (M11-T04a): her badges are in badges.csv and
// data.json (class, badge, when; oldest first), her opt-in per class in
// classes.csv and data.json; never a classmate's badge, a snooze or its
// note (the professor's), nor an id. Audited with the count.
func TestStudentExportM11(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	other, _, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	seedM11(t, f, class, aminaID, "A", true, "first_checkin", "quiz_ace")
	seedM11(t, f, class, badrID, "B", true, "steady_5")
	// Her second class: no badge, not opted in.
	acct := f.accountOf(t, aminaID)
	otherM := uuid.New()
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`,
		otherM, f.world.A.Org.ID, other, acct); err != nil {
		t.Fatal(err)
	}

	files, e := exportFiles(t, f, amina)
	var all strings.Builder
	for name, body := range files {
		all.WriteString(name + "\n" + body + "\n")
	}
	if len(e.Badges) != 2 || e.Badges[0].Badge != "first_checkin" || e.Badges[1].Badge != "quiz_ace" ||
		e.Badges[0].Class != "L3" || e.Badges[0].EarnedAt.IsZero() || !e.Badges[0].EarnedAt.Before(e.Badges[1].EarnedAt) {
		t.Errorf("badges: %+v", e.Badges)
	}
	csv := files["badges.csv"]
	if !strings.HasPrefix(csv, "\xef\xbb\xbfclass,badge,earned_at\n") || !strings.Contains(csv, "L3,first_checkin,") || !strings.Contains(csv, "L3,quiz_ace,") ||
		strings.Count(csv, "\n") != 3 {
		t.Errorf("badges.csv:\n%q", csv)
	}
	var optins []bool
	for _, c := range e.Classes {
		optins = append(optins, c.LeaderboardOptin)
	}
	if len(e.Classes) != 2 || !slices.Contains(optins, true) || !slices.Contains(optins, false) {
		t.Errorf("classes' opt-in: %+v", e.Classes)
	}
	if !strings.HasPrefix(files["classes.csv"], "\xef\xbb\xbfclass,professor,status,joined_at,groups,leaderboard_optin\n") ||
		!strings.Contains(files["classes.csv"], ",true\n") || !strings.Contains(files["classes.csv"], ",false\n") {
		t.Errorf("classes.csv:\n%q", files["classes.csv"])
	}
	for _, leak := range []string{"steady_5", "SNOOZE-", "Badr", aminaID.String(), badrID.String(), otherM.String()} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	var n string
	if err := f.owner.QueryRow(ctx, `SELECT meta->>'badges' FROM audit_log WHERE action = 'student.data_exported' ORDER BY at DESC LIMIT 1`).Scan(&n); err != nil || n != "2" {
		t.Errorf("audit's badges: %q %v", n, err)
	}
}

// TestStudentDeletionM11 (M11-T04a): her deletion leaves the "former" member
// no badge, no opt-in and no snooze (the professor's note about her gone);
// a classmate's untouched; her name, email and the note nowhere.
func TestStudentDeletionM11(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	_, aminaID := f.namedStudent(t, class, td1, "active", "Amina-M11")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr-M11")
	seedM11(t, f, class, aminaID, "A", true, "first_checkin", "participant")
	seedM11(t, f, class, badrID, "B", true, "steady_5")
	// A record, so the membership stays with the "former" account.
	if _, err := f.owner.Exec(ctx, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, $4)`,
		f.world.A.Org.ID, class, aminaID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	acct := f.accountOf(t, aminaID)
	var email string
	if err := f.owner.QueryRow(ctx, `SELECT email FROM accounts WHERE id = $1`, acct).Scan(&email); err != nil {
		t.Fatal(err)
	}
	badrBefore := f.m11State(t, badrID)
	if got := f.m11State(t, aminaID); got != (m11State{"first_checkin,participant", true, 1}) {
		t.Fatalf("before: %+v", got)
	}
	for _, m := range []string{"Amina-M11", email, "SNOOZE-A"} {
		if f.columnsHolding(t, m) == 0 {
			t.Fatalf("before the deletion, %q is nowhere: the scan proves nothing", m)
		}
	}

	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, acct); err != nil {
		t.Fatal(err)
	}
	if err := datarights.New(f.api, datarights.Config{Store: &deletedStore{}}).PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	var former int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members m JOIN accounts a ON a.id = m.account_id
		WHERE m.id = $1 AND a.email LIKE 'former-%@deleted.invalid'`, aminaID).Scan(&former); err != nil || former != 1 {
		t.Fatalf("the membership is not the former account's: %d %v", former, err)
	}
	if got := f.m11State(t, aminaID); got != (m11State{"", false, 0}) {
		t.Errorf("the former member holds %+v, want nothing", got)
	}
	if got := f.m11State(t, badrID); got != badrBefore {
		t.Errorf("Badr's: %+v, before %+v", got, badrBefore)
	}
	for _, m := range []string{"Amina-M11", email, "SNOOZE-A"} {
		if c := f.columnsHolding(t, m); c != 0 {
			t.Errorf("%q is still in %d column(s)", m, c)
		}
	}
}

// TestStudentMergeM11 (M11-T04a): a merge moves the absorbed account's
// memberships with their badges, opt-in and snoozes (each membership's own:
// the merge never joins two memberships of one class, so no badge can be
// duplicated); the kept account's memberships keep theirs. The kept
// account's export then holds both accounts' badges once.
func TestStudentMergeM11(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	studentmerge.New(f.api).Routes(reg)
	keepClass, keepTD, _ := f.class(t, 0, 0)
	dupClass, dupTD, _ := f.class(t, 0, 0)
	keepC, keepM := f.namedStudent(t, keepClass, keepTD, "active", "Amina-Keep")
	_, dupM := f.namedStudent(t, dupClass, dupTD, "active", "Amina-Dup")
	keep, dup := f.accountOf(t, keepM), f.accountOf(t, dupM)
	seedM11(t, f, keepClass, keepM, "K", false, "first_checkin")
	seedM11(t, f, dupClass, dupM, "D", true, "first_checkin", "reader")
	// The absorbed account's request in the kept class, holding no record:
	// dropped by the merge (its rows with it); the kept membership untouched.
	pendM := uuid.New()
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'pending')`,
		pendM, w.A.Org.ID, keepClass, dup); err != nil {
		t.Fatal(err)
	}
	keepBefore, dupBefore := f.m11State(t, keepM), f.m11State(t, dupM)
	merge := func(keep, absorb uuid.UUID) *httptest.ResponseRecorder {
		return authztest.Request(mux, "POST", "/app/admin/orgs/"+w.A.Org.ID.String()+"/student-merges", fmt.Sprintf(`{"keep_id":%q,"absorb_id":%q}`, keep, absorb), w.AdminC)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	// Two active memberships of one class, both holding badges: refused,
	// nothing changed (so a badge is never duplicated).
	_, xM := f.namedStudent(t, dupClass, dupTD, "active", "Xavier")
	_, yM := f.namedStudent(t, dupClass, dupTD, "active", "Yasmine")
	seedM11(t, f, dupClass, xM, "X", true, "first_checkin")
	seedM11(t, f, dupClass, yM, "Y", false, "first_checkin", "steady_5")
	xBefore, yBefore := f.m11State(t, xM), f.m11State(t, yM)
	if rec := merge(f.accountOf(t, xM), f.accountOf(t, yM)); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "merge_conflict") {
		t.Errorf("same-class merge: %d %s", rec.Code, rec.Body)
	}
	if gx, gy := f.m11State(t, xM), f.m11State(t, yM); gx != xBefore || gy != yBefore {
		t.Errorf("after the refused merge: %+v %+v, before %+v %+v", gx, gy, xBefore, yBefore)
	}

	rec := merge(keep, dup)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	var pend int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members WHERE id = $1`, pendM).Scan(&pend); err != nil || pend != 0 {
		t.Errorf("the absorbed request in the kept class: %d rows %v, want dropped", pend, err)
	}
	if got := f.accountOf(t, dupM); got != keep {
		t.Fatalf("the absorbed membership's account: %s, want %s", got, keep)
	}
	if got := f.m11State(t, keepM); got != keepBefore {
		t.Errorf("the kept membership: %+v, before %+v", got, keepBefore)
	}
	if got := f.m11State(t, dupM); got != dupBefore {
		t.Errorf("the moved membership: %+v, before %+v", got, dupBefore)
	}
	_, e := exportFiles(t, f, keepC)
	var got []string
	for _, b := range e.Badges {
		got = append(got, b.Badge)
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"first_checkin", "first_checkin", "reader"}) {
		t.Errorf("the kept account's badges (one first_checkin per class): %v", got)
	}
}

// TestLeaderboardOptinResetOnRemoval (M11-T04a, the T02a known limit): the
// professor's removal clears the opt-in; an owner's (or a definer's) write
// of the opt-in on a removed row is cleared too; a row set back to active
// by hand (no route re-admits today: 409 member_removed, so the reset is in
// depth) is not opted in; any non-active status clears it, an active
// member's status update keeps it, and the badges and snoozes stay with the
// membership. The 00117 guard still lets the student opt in on her own
// active row and refuses a professor's scope.
func TestLeaderboardOptinResetOnRemoval(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	_, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	seedM11(t, f, class, aminaID, "A", true, "first_checkin")
	seedM11(t, f, class, badrID, "B", true)

	rec := f.do("POST", "/app/classes/"+class.String()+"/members/"+aminaID.String()+"/remove", "", f.world.ProfA)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if got := f.m11State(t, aminaID); got != (m11State{"first_checkin", false, 1}) {
		t.Errorf("after the removal: %+v, want the opt-in cleared, the rest kept", got)
	}
	if got := f.m11State(t, badrID); !got.optin {
		t.Errorf("a classmate's opt-in cleared: %+v", got)
	}
	// The opt-in written on the removed row (as the owner, as a definer would).
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET leaderboard_optin = true WHERE id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}
	if f.m11State(t, aminaID).optin {
		t.Error("an opt-in written on a removed row was kept")
	}
	// Set back to active by hand: still not opted in.
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'active' WHERE id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}
	if got := f.m11State(t, aminaID); got.optin {
		t.Errorf("re-admitted and opted in without consent: %+v", got)
	}
	// An active member's status written again keeps the opt-in; pending or
	// rejected clears it, in one statement with the opt-in too.
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'active' WHERE id = $1`, badrID); err != nil {
		t.Fatal(err)
	}
	if !f.m11State(t, badrID).optin {
		t.Error("an active member's status update cleared the opt-in")
	}
	for _, st := range []string{"pending", "rejected"} {
		if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = $2, leaderboard_optin = true WHERE id = $1`, badrID, st); err != nil {
			t.Fatal(err)
		}
		if f.m11State(t, badrID).optin {
			t.Errorf("a %s member keeps the opt-in", st)
		}
		if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'active', leaderboard_optin = true WHERE id = $1`, badrID); err != nil {
			t.Fatal(err)
		}
	}
	// A row inserted with the opt-in and a non-active status holds none.
	_, carimID := f.namedStudent(t, class, uuid.Nil, "pending", "Carim")
	carim := f.accountOf(t, carimID)
	if _, err := f.owner.Exec(ctx, `DELETE FROM class_members WHERE id = $1`, carimID); err != nil {
		t.Fatal(err)
	}
	var optin bool
	if err := f.owner.QueryRow(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status, leaderboard_optin)
		VALUES ($1, $2, $3, $4, 'removed', true) RETURNING leaderboard_optin`, carimID, f.world.A.Org.ID, class, carim).Scan(&optin); err != nil || optin {
		t.Errorf("inserted removed with the opt-in: %v %v", optin, err)
	}

	// The guard (00117) and the reset together: the student opts in on her
	// own active row; a professor's scope is refused.
	scoped := func(account uuid.UUID, role string) error {
		t.Helper()
		var optin bool
		err := db.InTx(ctx, f.api, db.Scope{OrgID: f.world.A.Org.ID, AccountID: account, Role: role}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE class_members SET leaderboard_optin = true WHERE id = $1`, aminaID); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT leaderboard_optin FROM class_members WHERE id = $1`, aminaID).Scan(&optin); err != nil {
				return err
			}
			if !optin {
				t.Errorf("the %s's opt-in on an active row was cleared", role)
			}
			return nil
		})
		return err
	}
	if err := scoped(f.accountOf(t, aminaID), db.RoleStudent); err != nil || !f.m11State(t, aminaID).optin {
		t.Errorf("the student's own opt-in: %v", err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET leaderboard_optin = false WHERE id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}
	if err := scoped(f.world.A.Professor.ID, db.RoleProfessor); err == nil || !strings.Contains(err.Error(), "42501") {
		t.Errorf("a professor's scope wrote the opt-in: %v", err)
	}
}
