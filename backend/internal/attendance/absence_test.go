package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/absence"
	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// Absence alerts (M7-T07a): docs/specs/attendance.md "Absence alerts
// (M7-T07)".

func (f fixture) setLimit(class uuid.UUID, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("PUT", "/app/classes/"+class.String()+"/email-settings", body, c)
}

// alerts are the class's alert levels per member.
func (f fixture) alerts(t *testing.T, class uuid.UUID) map[uuid.UUID][]string {
	t.Helper()
	rows, err := dbq.New(f.owner).ListAbsenceAlerts(context.Background(), dbq.ListAbsenceAlertsParams{ClassID: class, OrgID: f.world.A.Org.ID})
	if err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID][]string{}
	for _, r := range rows {
		out[r.MemberID] = append(out[r.MemberID], r.Level)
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

// bells are account's notifications of kind, oldest first, as payloads.
func (f fixture) bells(t *testing.T, account uuid.UUID, kind string) []map[string]any {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload::text FROM notifications WHERE account_id = $1 AND kind = $2 ORDER BY created_at, id`, account, kind)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var p map[string]any
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

// alertMails counts the queued notification emails of kind to account's address.
func (f fixture) alertMails(t *testing.T, account uuid.UUID, kind string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs j JOIN accounts a ON lower(a.email) = lower(j.payload->>'to')
		WHERE j.kind = 'send_email' AND j.payload->>'template' = 'notification' AND j.payload->'data'->>'kind' = $2 AND a.id = $1`, account, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type mineAnswer struct {
	Sessions []attendance.MySession `json:"sessions"`
	Absence  *attendance.MyAbsence  `json:"absence"`
}

func (f fixture) mine(t *testing.T, class uuid.UUID, c *http.Cookie) mineAnswer {
	t.Helper()
	rec := f.do("GET", "/app/me/classes/"+class.String()+"/attendance", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("mine: %d %s", rec.Code, rec.Body)
	}
	return decode[mineAnswer](t, rec)
}

// TestAbsenceAlerts (M7-T07a accept): off by default; with a limit of 4
// the third unexcused absence warns and the fourth tells the student and
// the professor, each once; excused absences do not count; an excuse or a
// correction below a level re-arms it, and reaching it again tells again;
// computed in the close's transaction, by hand and by the sweeper.
func TestAbsenceAlerts(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	badr, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	aminaAcct, badrAcct, prof := f.accountOf(t, aminaID), f.accountOf(t, badrID), w.A.Professor.ID
	// Emails: the class's absence switch and Badr's and the professor's
	// own; Amina's stays off.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET email_absence = true WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO notification_prefs (account_id, category, email) VALUES ($1, 'absence', true), ($2, 'absence', true)`, badrAcct, prof); err != nil {
		t.Fatal(err)
	}
	base := f.clock.now()
	n := 0
	// session opens a TD1 session (15 minutes after the previous, all in
	// the database's past: the sweeper's look-up reads its own clock), runs
	// before (check-ins) and closes it by hand.
	session := func(before func(x attendance.Session)) attendance.Session {
		t.Helper()
		n++
		f.clock.set(base.Add(time.Duration(n) * 15 * time.Minute))
		x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"minutes":10}`, td1))
		if before != nil {
			before(x)
		}
		if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close: %d %s", rec.Code, rec.Body)
		}
		return x
	}
	present := func(c *http.Cookie) func(x attendance.Session) {
		return func(x attendance.Session) {
			if rec := f.checkIn(c, x.ID, "code", f.code(t, class, x.ID).Code.Code); rec.Code != http.StatusOK {
				t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
			}
		}
	}
	correct := func(x attendance.Session, member uuid.UUID, status string) {
		t.Helper()
		if rec := f.correct(class, x.ID, member, fmt.Sprintf(`{"status":%q,"reason":"Correction"}`, status), w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("correct: %d %s", rec.Code, rec.Body)
		}
	}
	type counts struct{ aminaW, aminaL, badrW, badrL, prof int }
	check := func(step string, want counts) {
		t.Helper()
		got := counts{len(f.bells(t, aminaAcct, notify.AbsenceWarning)), len(f.bells(t, aminaAcct, notify.AbsenceLimit)),
			len(f.bells(t, badrAcct, notify.AbsenceWarning)), len(f.bells(t, badrAcct, notify.AbsenceLimit)),
			len(f.bells(t, prof, notify.AbsenceLimitReached))}
		if got != want {
			t.Errorf("%s: bells %+v, want %+v", step, got, want)
		}
	}

	// Off by default: two closed sessions, both absent; nothing recorded.
	s1 := session(nil)
	s2 := session(nil)
	if a := f.alerts(t, class); len(a) != 0 {
		t.Errorf("off by default: %v", a)
	}
	check("off", counts{})
	if m := f.mine(t, class, amina); m.Absence != nil {
		t.Errorf("mine without a limit: %+v", m.Absence)
	}

	// The limit: 4 (count 2 for both: below the warning at 3).
	rec := f.setLimit(class, `{"absence_limit":4}`, w.ProfA)
	if rec.Code != http.StatusOK || *decode[struct{ Class classes.View }](t, rec).Class.AbsenceLimit != 4 {
		t.Fatalf("set the limit: %d %s", rec.Code, rec.Body)
	}
	check("limit set", counts{})
	if m := f.mine(t, class, badr); m.Absence == nil || m.Absence.Count != 2 || m.Absence.Limit != 4 {
		t.Errorf("Badr's count: %+v", m.Absence)
	}

	// s3: both absent, the third: the warning, once each.
	s3 := session(nil)
	check("third absence", counts{aminaW: 1, badrW: 1})
	if p := f.bells(t, badrAcct, notify.AbsenceWarning)[0]; p["class"] != class.String() || p["class_title"] != "L3" || p["count"] != 3.0 || p["limit"] != 4.0 || len(p) != 4 {
		t.Errorf("warning payload: %v", p)
	}
	// Computed in the close's transaction: the row's at is the session's
	// updated_at (both now(), the transaction's start).
	var same bool
	if err := f.owner.QueryRow(ctx, `SELECT a.at = s.updated_at FROM absence_alerts a, attendance_sessions s WHERE a.member_id = $1 AND a.level = 'warning' AND s.id = $2`,
		badrID, s3.ID).Scan(&same); err != nil || !same {
		t.Errorf("the warning was not written in the close's transaction: %v %v", same, err)
	}

	// s4: Amina present, Badr absent; closed by the sweeper: Badr's limit,
	// to him and to the professor, once.
	n++
	f.clock.set(base.Add(time.Duration(n) * 15 * time.Minute))
	s4 := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"minutes":10}`, td1))
	present(amina)(s4)
	f.clock.set(base.Add(time.Duration(n)*15*time.Minute + 10*time.Minute))
	if err := f.svc.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	check("fourth absence", counts{aminaW: 1, badrW: 1, badrL: 1, prof: 1})
	if err := f.owner.QueryRow(ctx, `SELECT a.at = s.updated_at FROM absence_alerts a, attendance_sessions s WHERE a.member_id = $1 AND a.level = 'limit' AND s.id = $2`,
		badrID, s4.ID).Scan(&same); err != nil || !same {
		t.Errorf("the limit was not written in the sweeper's close transaction: %v %v", same, err)
	}
	if p := f.bells(t, prof, notify.AbsenceLimitReached)[0]; p["member"] != badrID.String() || len(p) != 5 || p["count"] != 4.0 || p["limit"] != 4.0 || p["class"] != class.String() {
		t.Errorf("professor's payload: %v", p)
	}
	// Emails: Badr's warning and limit, the professor's; none to Amina.
	if a, bw, bl, p := f.alertMails(t, aminaAcct, notify.AbsenceWarning), f.alertMails(t, badrAcct, notify.AbsenceWarning),
		f.alertMails(t, badrAcct, notify.AbsenceLimit), f.alertMails(t, prof, notify.AbsenceLimitReached); a != 0 || bw != 1 || bl != 1 || p != 1 {
		t.Errorf("emails: Amina %d, Badr %d+%d, professor %d", a, bw, bl, p)
	}
	if m := f.mine(t, class, badr); m.Absence == nil || m.Absence.Count != 4 || m.Absence.Limit != 4 {
		t.Errorf("Badr's count: %+v", m.Absence)
	}

	// A re-evaluation (a correction to the same status) tells nothing again.
	correct(s1, badrID, "absent")
	check("re-run", counts{aminaW: 1, badrW: 1, badrL: 1, prof: 1})

	// An excuse (a correction to excused): Badr is back at 3, his limit is
	// re-armed silently; the warning stays recorded.
	correct(s4, badrID, "excused")
	if a := f.alerts(t, class); len(a[badrID]) != 1 || a[badrID][0] != "warning" {
		t.Errorf("after the excuse: %v", a)
	}
	check("excused", counts{aminaW: 1, badrW: 1, badrL: 1, prof: 1})
	if m := f.mine(t, class, badr); m.Absence.Count != 3 {
		t.Errorf("an excused absence counted: %+v", m.Absence)
	}

	// s5: absent again: the limit tells again (the student and the professor).
	s5 := session(present(amina))
	check("limit again", counts{aminaW: 1, badrW: 1, badrL: 2, prof: 2})

	// Badr justifies s5; the approval excuses it: the limit is re-armed.
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"Malade"}`, s5.ID), badr); rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	js := decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", "/app/classes/"+class.String()+"/justifications", "", w.ProfA)).Justifications
	if rec := f.do("POST", "/app/classes/"+class.String()+"/justifications/"+js[0].ID.String()+"/approve", `{}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	if a := f.alerts(t, class); len(a[badrID]) != 1 || a[badrID][0] != "warning" {
		t.Errorf("after the approval: %v", a)
	}
	// A correction below the warning (late counts as there): re-armed; back
	// to absent: the warning tells again.
	correct(s2, badrID, "late")
	if a := f.alerts(t, class); len(a[badrID]) != 0 {
		t.Errorf("below the warning: %v", a)
	}
	correct(s2, badrID, "absent")
	check("warning again", counts{aminaW: 1, badrW: 2, badrL: 2, prof: 2})
	// Amina: still 3, warned once; present at s4 and s5.
	if a := f.alerts(t, class); len(a[aminaID]) != 1 {
		t.Errorf("Amina's alerts: %v", a)
	}

	// The limit lowered to 2: Badr (3) and Amina (3) jump past both levels:
	// both rows, only the limit told (Badr's warning is recorded already).
	if rec := f.setLimit(class, `{"absence_limit":2}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("lower the limit: %d %s", rec.Code, rec.Body)
	}
	check("lowered", counts{aminaW: 1, aminaL: 1, badrW: 2, badrL: 3, prof: 4})
	if a := f.alerts(t, class); len(a[aminaID]) != 2 || len(a[badrID]) != 2 {
		t.Errorf("after lowering: %v", a)
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'class.absence_limit_set' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		meta != `{"to": 2, "from": 4}` {
		t.Errorf("audit: %s %v", meta, err)
	}
	// Off: the rows go, nothing is told; the student sees no limit.
	if rec := f.setLimit(class, `{"absence_limit":null}`, w.ProfA); rec.Code != http.StatusOK || decode[struct{ Class classes.View }](t, rec).Class.AbsenceLimit != nil {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	if a := f.alerts(t, class); len(a) != 0 {
		t.Errorf("off keeps rows: %v", a)
	}
	if m := f.mine(t, class, badr); m.Absence != nil {
		t.Errorf("mine after off: %+v", m.Absence)
	}
	session(nil)
	if a := f.alerts(t, class); len(a) != 0 {
		t.Errorf("a close with the limit off: %v", a)
	}
	check("off again", counts{aminaW: 1, aminaL: 1, badrW: 2, badrL: 3, prof: 4})
	if n := f.audits(t, "class.absence_limit_set"); n != 3 {
		t.Errorf("%d limit audits", n)
	}
}

// TestAbsenceAlertsRace: evaluations racing over the same reached level
// write it, and tell, once.
func TestAbsenceAlertsRace(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, members := f.class(t, 3, 3)
	for range 2 {
		f.clock.set(f.clock.now().Add(time.Hour))
		x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
		if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close: %d", rec.Code)
		}
	}
	// The limit written directly (no evaluation): every student is at 2.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET absence_limit = 2 WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	start := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			<-start
			errs <- db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID}, func(tx pgx.Tx) error {
				q := dbq.New(tx)
				c, err := q.GetClass(ctx, dbq.GetClassParams{ID: class, OrgID: w.A.Org.ID, OwnerID: w.A.Professor.ID})
				if err != nil {
					return err
				}
				told, err := absence.Evaluate(ctx, q, c, nil)
				if err != nil {
					return err
				}
				return told.Tell(ctx, q)
			})
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range members {
		a := f.accountOf(t, m)
		if l, wn := len(f.bells(t, a, notify.AbsenceLimit)), len(f.bells(t, a, notify.AbsenceWarning)); l != 1 || wn != 0 {
			t.Errorf("student %s: %d limits, %d warnings", m, l, wn)
		}
	}
	if p := len(f.bells(t, w.A.Professor.ID, notify.AbsenceLimitReached)); p != 3 {
		t.Errorf("the professor was told %d times, want once per student (3)", p)
	}
}

// TestAbsenceLimitRoute: the limit is the owner's (another professor 404,
// a student or the admin 403), refused under impersonation and on an
// archived class (409), 1 to 50 or null.
func TestAbsenceLimitRoute(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _, _ := f.class(t, 0, 0)
	for name, tc := range map[string]struct {
		c    *http.Cookie
		body string
		code int
		err  string
	}{
		"another professor": {f.otherProfessor(t), `{"absence_limit":4}`, 404, "not_found"},
		"a student":         {w.StudentAC, `{"absence_limit":4}`, 403, ""},
		"the admin":         {w.AdminC, `{"absence_limit":4}`, 403, ""},
		"impersonation":     {w.ImpersonatingA, `{"absence_limit":4}`, 403, authz.CodeReadOnlyImpersonation},
		"zero":              {w.ProfA, `{"absence_limit":0}`, 400, "invalid_absence_limit"},
		"51":                {w.ProfA, `{"absence_limit":51}`, 400, "invalid_absence_limit"},
		"a fraction":        {w.ProfA, `{"absence_limit":3.5}`, 400, "invalid_absence_limit"},
		"a string":          {w.ProfA, `{"absence_limit":"4"}`, 400, "invalid_absence_limit"},
	} {
		if rec := f.setLimit(class, tc.body, tc.c); rec.Code != tc.code || (tc.err != "" && errCode(rec) != tc.err) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := f.audits(t, "class.absence_limit_set"); n != 0 {
		t.Errorf("refused changes audited: %d", n)
	}
	// The class read shows it; the same value again writes nothing.
	for range 2 {
		if rec := f.setLimit(class, `{"absence_limit":50}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("50: %d %s", rec.Code, rec.Body)
		}
	}
	if v := decode[struct{ Class classes.View }](t, f.do("GET", "/app/classes/"+class.String(), "", w.ProfA)).Class; v.AbsenceLimit == nil || *v.AbsenceLimit != 50 {
		t.Errorf("class read: %+v", v.AbsenceLimit)
	}
	// Another field alone keeps the limit.
	if rec := f.setLimit(class, `{"activity":true}`, w.ProfA); rec.Code != http.StatusOK || *decode[struct{ Class classes.View }](t, rec).Class.AbsenceLimit != 50 {
		t.Errorf("a switch alone: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "class.absence_limit_set"); n != 1 {
		t.Errorf("%d limit audits, want 1", n)
	}
	// Archived: read-only.
	if rec := f.do("POST", "/app/classes/"+class.String()+"/archive", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive: %d", rec.Code)
	}
	if rec := f.setLimit(class, `{"absence_limit":3}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// TestAbsenceLimitChanges (M7-T07a review): after a limit change a student
// holds exactly the rows of the levels their count reaches under the new
// thresholds; a level newly reached fires (the highest only), one already
// held stays silent. Whole-class sessions (no group) count as a group's.
// A limit of 1 has no warning: the first absence is the limit.
func TestAbsenceLimitChanges(t *testing.T) {
	f := newFixture(t)
	w := f.world
	base := f.clock.now()
	n := 0
	// newClass is a class with one active student in no group, at limit.
	newClass := func(limit int) (uuid.UUID, uuid.UUID, uuid.UUID) {
		t.Helper()
		class, _, members := f.class(t, 1, 0)
		if rec := f.setLimit(class, fmt.Sprintf(`{"absence_limit":%d}`, limit), w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("limit: %d %s", rec.Code, rec.Body)
		}
		return class, members[0], f.accountOf(t, members[0])
	}
	// absent closes a whole-class session: the student is absent.
	absent := func(class uuid.UUID) {
		t.Helper()
		n++
		f.clock.set(base.Add(time.Duration(n) * 10 * time.Minute))
		x := f.start(t, class, `{"minutes":10}`)
		if x.GroupID != nil {
			t.Fatalf("not a whole-class session: %+v", x)
		}
		if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close: %d %s", rec.Code, rec.Body)
		}
	}
	type state struct {
		rows            string
		warnings, limit int
		prof            int
	}
	profBefore := 0
	get := func(class, member, acct uuid.UUID) state {
		t.Helper()
		rows := ""
		for _, l := range f.alerts(t, class)[member] {
			rows += l[:1]
		}
		return state{rows, len(f.bells(t, acct, notify.AbsenceWarning)), len(f.bells(t, acct, notify.AbsenceLimit)),
			len(f.bells(t, w.A.Professor.ID, notify.AbsenceLimitReached)) - profBefore}
	}
	expect := func(step string, got, want state) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %+v, want %+v", step, got, want)
		}
	}
	setLimit := func(class uuid.UUID, limit int) {
		t.Helper()
		if rec := f.setLimit(class, fmt.Sprintf(`{"absence_limit":%d}`, limit), w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("limit %d: %d %s", limit, rec.Code, rec.Body)
		}
	}

	// Raised 3 → 5 at count 3: both rows go (3 < 4), nothing told; the
	// fourth absence warns, the fifth is the limit.
	c, m, a := newClass(3)
	for range 3 {
		absent(c)
	}
	expect("limit 3, count 3", get(c, m, a), state{"lw", 1, 1, 1}) // warned at 2, the limit at 3
	setLimit(c, 5)
	expect("raised to 5", get(c, m, a), state{"", 1, 1, 1})
	absent(c)
	expect("count 4 under 5", get(c, m, a), state{"w", 2, 1, 1})
	absent(c)
	expect("count 5 under 5", get(c, m, a), state{"lw", 2, 2, 2})
	profBefore += 2

	// Raised 4 → 6 at count 5: count 5 is the new warning, already held:
	// silent; the limit row goes; the sixth absence is the limit.
	c, m, a = newClass(4)
	for range 5 {
		absent(c)
	}
	expect("limit 4, count 5", get(c, m, a), state{"lw", 1, 1, 1})
	setLimit(c, 6)
	expect("raised to 6", get(c, m, a), state{"w", 1, 1, 1})
	absent(c)
	expect("count 6 under 6", get(c, m, a), state{"lw", 1, 2, 2})
	profBefore += 2

	// Limit 1: no warning; the first absence is the limit. Raised to 2:
	// count 1 is the new warning, newly reached: told.
	c, m, a = newClass(1)
	absent(c)
	expect("limit 1, count 1", get(c, m, a), state{"l", 0, 1, 1})
	setLimit(c, 2)
	expect("raised to 2", get(c, m, a), state{"w", 1, 1, 1})
	// Lowered back to 1: the stale warning goes, the limit fires again.
	setLimit(c, 1)
	expect("lowered to 1", get(c, m, a), state{"l", 1, 2, 2})
}
