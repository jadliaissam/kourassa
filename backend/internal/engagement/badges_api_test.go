package engagement_test

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/engagement"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// enable turns engagement on (and the leaderboard when board) as the owner.
func (f fixture) enable(t *testing.T, class uuid.UUID, c *http.Cookie, board bool) {
	t.Helper()
	if rec := put(t, f, class, c, fmt.Sprintf(`{"enabled":true,"leaderboard":%t}`, board)); rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body)
	}
}

// sweep runs the badge sweep once, as the sweeper does.
func (f fixture) sweep(t *testing.T) {
	t.Helper()
	if err := engagement.New(f.api).AwardBadges(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) badges(t *testing.T, member uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT badge FROM member_badges WHERE member_id = $1 ORDER BY badge`, member)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (f fixture) accountOf(t *testing.T, member uuid.UUID) uuid.UUID {
	t.Helper()
	var a uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&a); err != nil {
		t.Fatal(err)
	}
	return a
}

// told counts the badge.earned events and bell notifications of a member's account.
func (f fixture) told(t *testing.T, member uuid.UUID) (events, bells int) {
	t.Helper()
	a := f.accountOf(t, member)
	events = f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = 'badge.earned'`, "user:"+a.String())
	bells = f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = 'badge.earned'`, a)
	return
}

// works are a class's shared records for the earners: a published quiz,
// three assignments due on days 10 to 12, two items of one section.
type works struct {
	quiz        uuid.UUID
	assignments []uuid.UUID
	items       []uuid.UUID
}

func newWorks(t *testing.T, s *seeder) works {
	t.Helper()
	w := works{quiz: s.quiz(t, true)}
	for i := range 3 {
		w.assignments = append(w.assignments, s.assignment(t, t0.AddDate(0, 0, 10+i)))
	}
	w.items = []uuid.UUID{s.item(t), s.item(t)}
	return w
}

// earner seeds, for member m, records that earn every badge of the catalogue.
func earner(t *testing.T, s *seeder, wk works, m uuid.UUID) {
	t.Helper()
	for range 5 {
		s.record(t, s.session(t), m, "present")
		s.mark(t, m, 1)
	}
	s.attempt(t, wk.quiz, m, 1, "scored", 18, 20, true)
	for i, a := range wk.assignments {
		due := t0.AddDate(0, 0, 10+i)
		s.assignmentSave(t, a, due, m, due.Add(-time.Hour), nil)
	}
	for _, it := range wk.items {
		s.done(t, m, it)
	}
}

// release makes the seeder's section visible to the class.
func release(t *testing.T, s *seeder) {
	t.Helper()
	s.f.exec(t, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, updated_by) VALUES ($1, $2, $3, 'visible', $4)`,
		s.class, s.org, s.section, s.prof)
}

// TestBadgeSweep (acceptance): each badge awarded once from the records;
// the boundaries (4 sessions, 4 marks, 89 %) award nothing; pending, removed
// and "former" members and an off class get nothing; a second sweep writes
// and emits nothing; no email is queued.
func TestBadgeSweep(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	_, ace := f.student(t, w.A.Org.ID, class, "active")
	_, near := f.student(t, w.A.Org.ID, class, "active")
	_, pending := f.student(t, w.A.Org.ID, class, "pending")
	_, removed := f.student(t, w.A.Org.ID, class, "removed")
	_, former := f.student(t, w.A.Org.ID, class, "active")
	f.exec(t, `UPDATE class_members SET joined_at = $2 WHERE class_id = $1`, class, t0.AddDate(0, -1, 0))
	wk := newWorks(t, s)
	for _, m := range []uuid.UUID{ace, pending, removed, former} {
		earner(t, s, wk, m)
	}
	release(t, s)
	// near: 4 sessions present, 4 +1 marks, 89 % on the quiz, two deadlines
	// met then one missed, one item of two done.
	for range 4 {
		s.record(t, s.session(t), near, "present")
		s.mark(t, near, 1)
	}
	s.attempt(t, wk.quiz, near, 1, "scored", 17.8, 20, true)
	for i, a := range wk.assignments[:2] {
		due := t0.AddDate(0, 0, 10+i)
		s.assignmentSave(t, a, due, near, due.Add(-time.Hour), nil)
	}
	s.done(t, near, wk.items[0])
	// The "former" member: the account a student's deletion leaves (disabled).
	f.exec(t, `UPDATE accounts SET status = 'disabled', email = 'former-' || id || '@deleted.invalid' WHERE id = $1`, f.accountOf(t, former))

	// Off: nothing.
	f.sweep(t)
	if n := f.count(t, `SELECT count(*) FROM member_badges WHERE class_id = $1`, class); n != 0 {
		t.Fatalf("off class: %d badges", n)
	}
	f.enable(t, class, w.ProfA, false)
	f.sweep(t)
	if got := f.badges(t, ace); !slices.Equal(got, []string{"first_checkin", "on_time_3", "participant", "quiz_ace", "reader", "steady_5"}) {
		t.Errorf("ace: %v", got)
	}
	if got := f.badges(t, near); !slices.Equal(got, []string{"first_checkin"}) {
		t.Errorf("near: %v (4 sessions, 4 marks, 89 %%, a missed deadline, one item of two)", got)
	}
	for name, m := range map[string]uuid.UUID{"pending": pending, "removed": removed, "former": former} {
		if got := f.badges(t, m); len(got) != 0 {
			t.Errorf("%s member awarded %v", name, got)
		}
		if e, b := f.told(t, m); e+b != 0 {
			t.Errorf("%s member told: %d events, %d bells", name, e, b)
		}
	}
	if e, b := f.told(t, ace); e != 6 || b != 6 {
		t.Errorf("ace told %d events, %d bells, want 6 and 6", e, b)
	}
	var payload string
	if err := f.owner.QueryRow(context.Background(), `SELECT payload::text FROM events WHERE topic = $1 AND type = 'badge.earned' AND payload->>'badge' = 'reader'`,
		"user:"+f.accountOf(t, ace).String()).Scan(&payload); err != nil || payload != fmt.Sprintf(`{"badge": "reader", "class_id": "%s"}`, class) {
		t.Errorf("event payload %s (%v): the class and the badge only", payload, err)
	}
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`); n != 0 {
		t.Errorf("%d emails queued: a badge rings the bell only", n)
	}
	// Idempotent: a second sweep writes and emits nothing.
	before := f.count(t, `SELECT count(*) FROM events`) + f.count(t, `SELECT count(*) FROM notifications`)
	f.sweep(t)
	if after := f.count(t, `SELECT count(*) FROM events`) + f.count(t, `SELECT count(*) FROM notifications`); after != before {
		t.Errorf("second sweep: %d events and notifications, was %d", after, before)
	}
	if e, b := f.told(t, ace); e != 6 || b != 6 {
		t.Errorf("after the second sweep ace told %d events, %d bells", e, b)
	}
	// The professor turns engagement off: the badges stay, nothing new.
	if rec := put(t, f, class, w.ProfA, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	s.mark(t, near, 1)
	f.sweep(t)
	if got := f.badges(t, near); !slices.Equal(got, []string{"first_checkin"}) {
		t.Errorf("switched off: near %v", got)
	}
	if got := f.badges(t, ace); len(got) != 6 {
		t.Errorf("switched off: ace kept %v", got)
	}
	// On again: the fifth mark gives participant.
	f.enable(t, class, w.ProfA, false)
	f.sweep(t)
	if got := f.badges(t, near); !slices.Equal(got, []string{"first_checkin", "participant"}) {
		t.Errorf("fifth mark: near %v", got)
	}
}

// TestBadgeRemoval (acceptance): the owner removes a badge (audited, the
// student told), the next sweep awards it again since its condition holds;
// others are refused.
// TestBadgeSweepSkipsClosedClasses (M11-T02a review): a class that is archived,
// in an archived org, or whose owner is deactivated awards nothing, and awards
// again once it is writable.
func TestBadgeSweepSkipsClosedClasses(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	_, ace := f.student(t, w.A.Org.ID, class, "active")
	f.exec(t, `UPDATE class_members SET joined_at = $2 WHERE class_id = $1`, class, t0.AddDate(0, -1, 0))
	wk := newWorks(t, s)
	earner(t, s, wk, ace)
	release(t, s)
	f.enable(t, class, w.ProfA, false)

	for _, c := range []struct{ name, on, off string }{
		{"archived class", `UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{"archived org", `UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`, `UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`},
		{"deactivated owner", `UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`, `UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`},
	} {
		f.exec(t, c.on, class)
		f.sweep(t)
		if got := f.badges(t, ace); len(got) != 0 {
			t.Errorf("%s: awarded %v", c.name, got)
		}
		f.exec(t, c.off, class)
	}
	f.sweep(t)
	if got := f.badges(t, ace); len(got) != 6 {
		t.Errorf("writable again: %v, want all six", got)
	}
}

func TestBadgeRemoval(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	student, me := f.student(t, w.A.Org.ID, class, "active")
	s.record(t, s.session(t), me, "present")
	f.enable(t, class, w.ProfA, false)
	f.sweep(t)
	path := "/app/classes/" + class.String() + "/members/" + me.String() + "/badges/first_checkin"
	for _, c := range []struct {
		name string
		path string
		who  *http.Cookie
		code int
	}{
		{"the student", path, student, http.StatusForbidden},
		{"another org's professor", path, w.ProfB, http.StatusNotFound},
		{"an unknown badge", strings.Replace(path, "first_checkin", "gold", 1), w.ProfA, http.StatusNotFound},
		{"a badge not held", strings.Replace(path, "first_checkin", "reader", 1), w.ProfA, http.StatusNotFound},
		{"a bad member id", strings.Replace(path, me.String(), "x", 1), w.ProfA, http.StatusNotFound},
	} {
		if rec := f.do("DELETE", c.path, "", c.who); rec.Code != c.code {
			t.Errorf("%s: %d %s, want %d", c.name, rec.Code, rec.Body, c.code)
		}
	}
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if got := f.badges(t, me); len(got) != 0 {
		t.Fatalf("after removal: %v", got)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'badge.removed' AND target_id = $1 AND meta->>'badge' = 'first_checkin' AND meta->>'member' = $2`,
		class, me.String()); n != 1 {
		t.Errorf("%d audits", n)
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = 'badge.removed'`, "user:"+f.accountOf(t, me).String()); n != 1 {
		t.Errorf("%d badge.removed events", n)
	}
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("second removal: %d", rec.Code)
	}
	f.sweep(t)
	if got := f.badges(t, me); !slices.Equal(got, []string{"first_checkin"}) {
		t.Errorf("re-awarded: %v", got)
	}
	if e, b := f.told(t, me); e != 2 || b != 2 {
		t.Errorf("told %d events, %d bells, want 2 and 2", e, b)
	}
	// An archived class is read-only.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// TestBadgeReads: the student reads her own badges with her points (none
// when off); the professor reads every member's badges and opt-in.
func TestBadgeReads(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	student, me := f.student(t, w.A.Org.ID, class, "active")
	_, mate := f.student(t, w.A.Org.ID, class, "active")
	s.record(t, s.session(t), mate, "present")
	for range 5 {
		s.mark(t, me, 1)
	}
	f.enable(t, class, w.ProfA, true)
	f.sweep(t)
	rec := f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", student)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !regexp.MustCompile(`"badges":\[\{"badge":"participant","earned_at":"[^"]+"\}\]`).MatchString(body) ||
		strings.Contains(body, "first_checkin") || strings.Contains(body, mate.String()) {
		t.Errorf("mine: %d %s", rec.Code, body)
	}
	if rec := f.do("PUT", "/app/me/classes/"+class.String()+"/engagement/leaderboard", `{"optin":true}`, student); rec.Code != http.StatusOK {
		t.Fatalf("optin: %d %s", rec.Code, rec.Body)
	}
	pts := decode[struct {
		BadgeKinds []string `json:"badge_kinds"`
		Members    []struct {
			MemberID         uuid.UUID          `json:"member_id"`
			Badges           []engagement.Badge `json:"badges"`
			LeaderboardOptin bool               `json:"leaderboard_optin"`
		} `json:"members"`
	}](t, f.do("GET", "/app/classes/"+class.String()+"/engagement/points", "", w.ProfA))
	if !slices.Equal(pts.BadgeKinds, engagement.Badges) || len(pts.Members) != 2 {
		t.Fatalf("points: %+v", pts)
	}
	for _, m := range pts.Members {
		var want []string
		optin := false
		switch m.MemberID {
		case me:
			want, optin = []string{"participant"}, true
		case mate:
			want = []string{"first_checkin"}
		}
		var got []string
		for _, b := range m.Badges {
			got = append(got, b.Badge)
		}
		if !slices.Equal(got, want) || m.LeaderboardOptin != optin {
			t.Errorf("member %s: %v %t", m.MemberID, got, m.LeaderboardOptin)
		}
	}
	// Off: the student's read is {enabled: false} only, badges kept.
	if rec := put(t, f, class, w.ProfA, `{"enabled":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec = f.do("GET", "/app/me/classes/"+class.String()+"/engagement", "", student)
	if got := strings.TrimSpace(rec.Body.String()); got != `{"engagement":{"enabled":false}}` {
		t.Errorf("off: %s", got)
	}
	if got := f.badges(t, me); len(got) != 1 {
		t.Errorf("off: badges %v", got)
	}
}

type boardBody struct {
	Leaderboard struct {
		Enabled bool             `json:"enabled"`
		OptedIn *bool            `json:"opted_in"`
		Points  *int             `json:"points"`
		Rank    *int             `json:"rank"`
		Top     []engagement.Row `json:"top"`
	} `json:"leaderboard"`
}

// TestLeaderboard (acceptance): only opted-in active members of active
// accounts are listed (top 10, ties share a rank); a student who did not
// opt in gets her own points, no rank and no names; nothing of a member who
// did not opt in (name, id, points) is in any response.
func TestLeaderboard(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	f.enable(t, class, w.ProfA, true)
	board := "/app/me/classes/" + class.String() + "/leaderboard"
	optin := "/app/me/classes/" + class.String() + "/engagement/leaderboard"
	type st struct {
		cookie *http.Cookie
		id     uuid.UUID
		name   string
	}
	var ids []uuid.UUID
	add := func(name string, status string, sessions int, opt bool) st {
		c, m := f.student(t, w.A.Org.ID, class, status)
		f.exec(t, `UPDATE accounts SET display_name = $2 WHERE id = $1`, f.accountOf(t, m), name)
		ids = append(ids, m)
		for range sessions {
			s.record(t, s.session(t), m, "present") // 2 points each
		}
		if opt {
			if rec := f.do("PUT", optin, `{"optin":true}`, c); rec.Code != http.StatusOK {
				t.Fatalf("%s opts in: %d %s", name, rec.Code, rec.Body)
			}
		}
		return st{c, m, name}
	}
	// Twelve opted in: points 2·(12..1) with a tie at the top (Badr and
	// Amal both 24) and one at 10th/11th.
	var in []st
	for i, n := range []string{"Amal", "Badr", "Chaimae", "Driss", "Elias", "Fatima", "Ghita", "Hamza", "Ilyas", "Jamal", "Karim", "Lina"} {
		sessions := 12 - i
		switch n {
		case "Badr":
			sessions = 12
		case "Karim":
			sessions = 3 // ties with Jamal
		}
		in = append(in, add(n, "active", sessions, true))
	}
	hidden := add("Zineb Cachee", "active", 20, false) // 40 points: would lead
	former := add("Omar Ancien", "active", 15, true)
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, f.accountOf(t, former.id))
	removed := add("Rania Partie", "active", 14, true)
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, removed.id)

	leaks := func(name, body string) {
		t.Helper()
		for _, x := range []string{hidden.name, former.name, removed.name, `"points":40`, `"points":30`, `"points":28`, "member"} {
			if strings.Contains(body, x) {
				t.Errorf("%s: leaks %q: %s", name, x, body)
			}
		}
		for _, id := range ids {
			if strings.Contains(body, id.String()) {
				t.Errorf("%s: leaks a member id: %s", name, body)
			}
		}
	}

	// The student who did not opt in: her points, no rank, no names.
	rec := f.do("GET", board, "", hidden.cookie)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.TrimSpace(body) != `{"leaderboard":{"enabled":true,"opted_in":false,"points":40}}` {
		t.Errorf("not opted in: %d %s", rec.Code, body)
	}
	for _, x := range in {
		if strings.Contains(body, x.name) {
			t.Errorf("not opted in sees %s", x.name)
		}
	}

	// An opted-in student: the top 10 with shared ranks, her own rank.
	rec = f.do("GET", board, "", in[0].cookie)
	body = rec.Body.String()
	leaks("opted in", strings.ReplaceAll(body, `"points":40`, "")) // no one opted in has 40 points
	b := decode[boardBody](t, rec)
	var got []string
	for _, r := range b.Leaderboard.Top {
		got = append(got, fmt.Sprintf("%d %s %d %t", r.Rank, r.Name, r.Points, r.Me))
	}
	want := []string{"1 Amal 24 true", "1 Badr 24 false", "3 Chaimae 20 false", "4 Driss 18 false", "5 Elias 16 false", "6 Fatima 14 false",
		"7 Ghita 12 false", "8 Hamza 10 false", "9 Ilyas 8 false", "10 Jamal 6 false"}
	if !slices.Equal(got, want) || b.Leaderboard.Rank == nil || *b.Leaderboard.Rank != 1 || *b.Leaderboard.Points != 24 || !*b.Leaderboard.OptedIn {
		t.Errorf("board:\n%v\nwant\n%v\n%s", got, want, body)
	}
	// The last one: outside the top 10, her own rank (Karim ties Jamal at 10).
	b = decode[boardBody](t, f.do("GET", board, "", in[11].cookie))
	if b.Leaderboard.Rank == nil || *b.Leaderboard.Rank != 12 || *b.Leaderboard.Points != 2 || len(b.Leaderboard.Top) != engagement.TopN ||
		slices.ContainsFunc(b.Leaderboard.Top, func(r engagement.Row) bool { return r.Me }) {
		t.Errorf("12th: %+v", b.Leaderboard)
	}
	b = decode[boardBody](t, f.do("GET", board, "", in[10].cookie))
	if *b.Leaderboard.Rank != 10 {
		t.Errorf("Karim ties Jamal at 10: %d", *b.Leaderboard.Rank)
	}

	// The hidden student joins: she leads; then leaves again.
	if rec := f.do("PUT", optin, `{"optin":true}`, hidden.cookie); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rank":1`) {
		t.Errorf("join: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", board, "", in[0].cookie); !strings.Contains(rec.Body.String(), hidden.name) {
		t.Errorf("joined but not listed: %s", rec.Body)
	}
	rec = f.do("PUT", optin, `{"optin":false}`, hidden.cookie)
	if strings.TrimSpace(rec.Body.String()) != `{"leaderboard":{"enabled":true,"opted_in":false,"points":40}}` {
		t.Errorf("leave: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("GET", board, "", in[0].cookie)
	leaks("after leaving", strings.ReplaceAll(rec.Body.String(), `"points":40`, ""))
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'engagement.leaderboard_optin' AND target_id = $1`, class); n != 16 {
		t.Errorf("%d opt-in audits, want 16 (14 joins, a join and a leave)", n)
	}
	// The same value again writes nothing.
	f.do("PUT", optin, `{"optin":false}`, hidden.cookie)
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'engagement.leaderboard_optin' AND target_id = $1`, class); n != 16 {
		t.Errorf("no-op wrote an audit: %d", n)
	}
	for _, body := range []string{`{}`, `{"optin":null}`, `{"optin":"yes"}`, `{"optin":1}`} {
		if rec := f.do("PUT", optin, body, hidden.cookie); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_optin" {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
}

// TestLeaderboardSwitches (acceptance): opting in needs engagement and the
// leaderboard on; off, the board says {enabled: false} only; leaving is
// always accepted.
func TestLeaderboardSwitches(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	student, me := f.student(t, w.A.Org.ID, class, "active")
	s.record(t, s.session(t), me, "present")
	board := "/app/me/classes/" + class.String() + "/leaderboard"
	optin := "/app/me/classes/" + class.String() + "/engagement/leaderboard"
	off := `{"leaderboard":{"enabled":false}}`
	for _, c := range []struct{ name, settings string }{
		{"no row", ""},
		{"engagement on, leaderboard off", `{"enabled":true,"leaderboard":false}`},
		{"leaderboard on, engagement off", `{"enabled":false,"leaderboard":true}`},
	} {
		if c.settings != "" {
			if rec := put(t, f, class, w.ProfA, c.settings); rec.Code != http.StatusOK {
				t.Fatal(rec.Body)
			}
		}
		if rec := f.do("GET", board, "", student); strings.TrimSpace(rec.Body.String()) != off {
			t.Errorf("%s: board %d %s", c.name, rec.Code, rec.Body)
		}
		if rec := f.do("PUT", optin, `{"optin":true}`, student); rec.Code != http.StatusConflict || errCode(rec) != "leaderboard_off" {
			t.Errorf("%s: optin %d %s", c.name, rec.Code, rec.Body)
		}
		if rec := f.do("PUT", optin, `{"optin":false}`, student); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != off {
			t.Errorf("%s: leave %d %s", c.name, rec.Code, rec.Body)
		}
	}
	f.enable(t, class, w.ProfA, true)
	if rec := f.do("PUT", optin, `{"optin":true}`, student); rec.Code != http.StatusOK {
		t.Fatalf("on: %d %s", rec.Code, rec.Body)
	}
	// The switch goes off with the student opted in: nothing shows; she can leave.
	if rec := put(t, f, class, w.ProfA, `{"leaderboard":false}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("GET", board, "", student); strings.TrimSpace(rec.Body.String()) != off {
		t.Errorf("switched off: %s", rec.Body)
	}
	if rec := f.do("PUT", optin, `{"optin":false}`, student); rec.Code != http.StatusOK {
		t.Errorf("leave when off: %d %s", rec.Code, rec.Body)
	}
	// Archived: joining refused, leaving accepted.
	f.enable(t, class, w.ProfA, true)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if rec := f.do("PUT", optin, `{"optin":true}`, student); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// TestBadgeIsolation: the new routes refuse other orgs, other professors,
// students outside the class, the admin, and writes under impersonation.
func TestBadgeIsolation(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	student, me := f.student(t, w.A.Org.ID, class, "active")
	_, mate := f.student(t, w.A.Org.ID, class, "active")
	f.exec(t, `UPDATE accounts SET display_name = 'Secret Mate' WHERE id = $1`, f.accountOf(t, mate))
	for range 5 {
		s.record(t, s.session(t), mate, "present")
	}
	f.enable(t, class, w.ProfA, true)
	f.exec(t, `UPDATE class_members SET leaderboard_optin = true WHERE id = $1`, mate)
	f.sweep(t)

	q := dbq.New(f.owner)
	p2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@world-a.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: p2.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, p2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	prof2 := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	other := f.newClass(t, prof2)
	otherStudent, _ := f.student(t, w.A.Org.ID, other, "active")
	pendingStudent, _ := f.student(t, w.A.Org.ID, class, "pending")

	remove := "/app/classes/" + class.String() + "/members/" + mate.String() + "/badges/first_checkin"
	board := "/app/me/classes/" + class.String() + "/leaderboard"
	optin := "/app/me/classes/" + class.String() + "/engagement/leaderboard"
	profCases := []authztest.IDORCase{{Name: "remove", Method: "DELETE", Path: remove}}
	studentCases := []authztest.IDORCase{
		{Name: "board", Method: "GET", Path: board, Leak: "Secret Mate"},
		{Name: "optin", Method: "PUT", Path: optin, Body: `{"optin":true}`, Leak: "Secret Mate"},
	}
	for _, c := range []struct {
		name  string
		who   *http.Cookie
		cases []authztest.IDORCase
	}{
		{"another org's professor", w.ProfB, append(slices.Clone(profCases), studentCases...)},
		{"another professor of the org", prof2, append(slices.Clone(profCases), studentCases...)},
		{"the class's own student", student, profCases},
		{"the admin", w.AdminC, append(slices.Clone(profCases), studentCases...)},
		{"a student of the org outside the class", w.StudentAC, studentCases},
		{"a student of another class", otherStudent, studentCases},
		{"a pending member", pendingStudent, studentCases},
		{"a student of another org", f.loose(t, w.B.Org.ID), studentCases},
		{"the owner on the student's routes", w.ProfA, studentCases},
	} {
		t.Run(c.name, func(t *testing.T) { authztest.RunIDOR(t, f.h, c.who, c.cases) })
	}
	if got := f.badges(t, mate); len(got) != 2 {
		t.Errorf("a refused removal removed: %v", got)
	}
	var optedIn bool
	if err := f.owner.QueryRow(ctx, `SELECT leaderboard_optin FROM class_members WHERE id = $1`, me).Scan(&optedIn); err != nil || optedIn {
		t.Errorf("opt-in changed: %t %v", optedIn, err)
	}

	// Under impersonation: the board reads, the writes are refused.
	imp := f.impersonate(t, f.accountOf(t, me))
	if rec := f.do("GET", board, "", imp); rec.Code != http.StatusOK {
		t.Errorf("impersonated read: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", optin, `{"optin":true}`, imp); rec.Code != http.StatusForbidden {
		t.Errorf("impersonated optin: %d %s", rec.Code, rec.Body)
	}

	// The registry's access matrix on the routes.
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	engagement.New(f.api).Routes(reg)
	if n := authztest.CheckRegistry(t, mux, w, reg.Routes()); n != 7 {
		t.Errorf("checked %d routes, want 7", n)
	}
}

// loose is a signed-in student of org with no membership.
func (f fixture) loose(t *testing.T, org uuid.UUID) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	acct, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: uuid.NewString() + "@test", DisplayName: "Loose"})
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

// impersonate is the admin's read-only session as the student account.
func (f fixture) impersonate(t *testing.T, account uuid.UUID) *http.Cookie {
	t.Helper()
	token := "imp-" + uuid.NewString()
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4, $5, 'test')`, db.NewID(), account, token, f.world.A.Org.ID, f.world.Admin.ID)
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

// TestBadgeDatabaseRules: the restrictive policies and grants on
// member_badges and the opt-in, whatever the query.
func TestBadgeDatabaseRules(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class := f.newClass(t, w.ProfA)
	s := f.seeder(w.A.Org.ID, class, w.A.Professor.ID)
	_, me := f.student(t, w.A.Org.ID, class, "active")
	_, mate := f.student(t, w.A.Org.ID, class, "active")
	s.record(t, s.session(t), mate, "present")
	f.enable(t, class, w.ProfA, true)
	f.sweep(t)
	student := db.Scope{OrgID: w.A.Org.ID, AccountID: f.accountOf(t, me), Role: db.RoleStudent}
	owner := db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}
	q := dbq.New(f.owner)
	p2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@world-a.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	prof2 := db.Scope{OrgID: w.A.Org.ID, AccountID: p2.ID, Role: db.RoleProfessor}
	exec := func(sc db.Scope, sql string, args ...any) (int64, error) {
		var n int64
		err := db.InTx(ctx, f.api, sc, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	// A student never reads a classmate's badges.
	var n int
	if err := db.InTx(ctx, f.api, student, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM member_badges WHERE class_id = $1`, class).Scan(&n)
	}); err != nil || n != 0 {
		t.Errorf("student reads %d badges (%v)", n, err)
	}
	// Only the sweep's scope (no account) inserts.
	for name, sc := range map[string]db.Scope{"student": student, "owner": owner} {
		if _, err := exec(sc, `INSERT INTO member_badges (member_id, class_id, org_id, badge) VALUES ($1, $2, $3, 'reader')`, me, class, w.A.Org.ID); err == nil ||
			!strings.Contains(err.Error(), "row-level security") {
			t.Errorf("%s inserted: %v", name, err)
		}
	}
	// The catalogue's check.
	if _, err := exec(db.Scope{OrgID: w.A.Org.ID}, `INSERT INTO member_badges (member_id, class_id, org_id, badge) VALUES ($1, $2, $3, 'gold')`, me, class, w.A.Org.ID); err == nil {
		t.Error("a badge outside the catalogue was inserted")
	}
	// No UPDATE grant.
	if _, err := exec(owner, `UPDATE member_badges SET earned_at = now() WHERE member_id = $1`, mate); !testdb.IsPermissionDenied(err) {
		t.Errorf("update: %v", err)
	}
	// Only the owner deletes.
	for name, sc := range map[string]db.Scope{"student": student, "another professor": prof2} {
		if n, err := exec(sc, `DELETE FROM member_badges WHERE member_id = $1`, mate); err != nil || n != 0 {
			t.Errorf("%s deleted %d (%v)", name, n, err)
		}
	}
	// The reader's definer answers nothing in a request's scope.
	for name, sc := range map[string]db.Scope{"student": student, "owner": owner} {
		var k int
		if err := db.InTx(ctx, f.api, sc, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app_engagement_sections($1, $2, now())`, class, w.A.Org.ID).Scan(&k)
		}); err != nil || k != 0 {
			t.Errorf("%s: app_engagement_sections gave %d rows (%v)", name, k, err)
		}
	}
	// The opt-in is the student's own: not the owner's, not a classmate's.
	if _, err := exec(owner, `UPDATE class_members SET leaderboard_optin = true WHERE id = $1`, me); err == nil {
		t.Error("the owner opted a student in")
	}
	if n, err := exec(student, `UPDATE class_members SET leaderboard_optin = true WHERE id = $1`, mate); err != nil || n != 0 {
		t.Errorf("a student opted a classmate in: %d %v", n, err)
	}
	if n, err := exec(student, `UPDATE class_members SET leaderboard_optin = true WHERE id = $1`, me); err != nil || n != 1 {
		t.Errorf("own opt-in: %d %v", n, err)
	}
	// The table's check lists the catalogue.
	var def string
	if err := f.owner.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid = 'member_badges'::regclass AND contype = 'c'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	var inCheck []string
	for _, m := range regexp.MustCompile(`'([a-z_0-9]+)'`).FindAllStringSubmatch(def, -1) {
		inCheck = append(inCheck, m[1])
	}
	if !slices.Equal(inCheck, engagement.Badges) {
		t.Errorf("check %v, catalogue %v", inCheck, engagement.Badges)
	}
}
