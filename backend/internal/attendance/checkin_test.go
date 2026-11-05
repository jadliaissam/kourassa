package attendance_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// student adds a student of org A to class with status, in group when not
// Nil, and signs them in.
func (f fixture) student(t *testing.T, class, group uuid.UUID, status string) (*http.Cookie, uuid.UUID) {
	t.Helper()
	return f.namedStudent(t, class, group, status, "Checker")
}

func (f fixture) namedStudent(t *testing.T, class, group uuid.UUID, status, name string) (*http.Cookie, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	w := f.world
	acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &w.A.Org.ID,
		Email: uuid.NewString() + "@students.kourassa.test", DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: w.A.Org.ID, ClassID: class, AccountID: acct.ID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	if group != uuid.Nil {
		if _, err := q.MoveMembersToGroup(ctx, dbq.MoveMembersToGroupParams{GroupID: group, Kind: "td", OrgID: w.A.Org.ID, ClassID: class, Ids: []uuid.UUID{m.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	sess, _, err := f.authn.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}, m.ID
}

type codeResp struct {
	Code attendance.Code `json:"code"`
	URL  string          `json:"url"`
}

// code is the session's projector code at the service's clock.
func (f fixture) code(t *testing.T, class, session uuid.UUID) codeResp {
	t.Helper()
	rec := f.do("GET", sessionsPath(class)+"/"+session.String()+"/code", "", f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("code: %d %s", rec.Code, rec.Body)
	}
	return decode[codeResp](t, rec)
}

type checkInResp struct {
	CheckIn attendance.CheckIn `json:"check_in"`
}

func (f fixture) checkIn(c *http.Cookie, session uuid.UUID, field, value string, headers ...string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"session_id":%q,%q:%q}`, session, field, value)
	return authztest.Request(f.h, "POST", "/app/attendance/check-in", body, c, headers...)
}

// at moves the clock to the start of a step, plus d, so tests know where
// the step boundaries are.
func (f fixture) at(t *testing.T, base time.Time, d time.Duration) time.Time {
	t.Helper()
	at := base.Truncate(20 * time.Second).Add(d)
	f.clock.set(at)
	return at
}

func TestCheckInJourney(t *testing.T) {
	f := newFixture(t)
	class, td1, _ := f.class(t, 0, 0)
	opened := f.clock.now()
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"late_after_minutes":5}`, td1))
	st, member := f.student(t, class, td1, "active")

	c := f.code(t, class, x.ID)
	if c.Code.StepSeconds != 20 || len(c.Code.Code) != 6 || len(c.Code.Token) != 16 ||
		c.URL != "https://kourassa.test/c/"+x.ID.String()+"#t="+c.Code.Token || c.Code.ValidUntil.Unix()%20 != 0 {
		t.Fatalf("code: %+v", c)
	}
	rec := f.checkIn(st, x.ID, "token", c.Code.Token, "User-Agent", "Phone/1.0")
	if rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d %s", rec.Code, rec.Body)
	}
	got := decode[checkInResp](t, rec).CheckIn
	if got.Status != "present" || got.Source != "qr" || got.ClassTitle != "L3" || got.GroupName != "TD1" || got.ClassID != class ||
		!got.CheckedInAt.Equal(opened) {
		t.Errorf("check-in: %+v", got)
	}
	// The same check-in again, even with a later code: the same answer.
	f.clock.set(opened.Add(10 * time.Minute))
	rec2 := f.checkIn(st, x.ID, "code", f.code(t, class, x.ID).Code.Code)
	if rec2.Code != http.StatusOK || rec2.Body.String() != rec.Body.String() {
		t.Errorf("repeat: %d %s, want %s", rec2.Code, rec2.Body, rec.Body)
	}
	var ip, ua string
	if err := f.owner.QueryRow(context.Background(), `SELECT host(check_in_ip), check_in_user_agent FROM attendance_records WHERE member_id = $1`, member).
		Scan(&ip, &ua); err != nil || ip != "192.0.2.1" || ua != "Phone/1.0" {
		t.Errorf("advisory notes: %q %q %v", ip, ua, err)
	}

	// Past the late window, with a typed code (lower case, spaced): late.
	late, _ := f.student(t, class, td1, "active")
	code := f.code(t, class, x.ID).Code.Code
	rec = f.checkIn(late, x.ID, "code", strings.ToLower(code[:3]+" "+code[3:]))
	if got := decode[checkInResp](t, rec).CheckIn; rec.Code != http.StatusOK || got.Status != "late" || got.Source != "code" {
		t.Errorf("late check-in: %d %s", rec.Code, rec.Body)
	}

	// The close keeps the check-ins and marks the rest of TD1 absent.
	absent, _ := f.student(t, class, td1, "active")
	if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", f.world.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	if r := f.records(t, x.ID); r["present/qr"] != 1 || r["late/code"] != 1 || r["absent/auto_close"] != 1 || len(r) != 3 {
		t.Errorf("records after close: %v", r)
	}
	if rec := f.checkIn(absent, x.ID, "code", code); rec.Code != http.StatusConflict || errCode(rec) != "session_closed" {
		t.Errorf("check-in after close: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", sessionsPath(class)+"/"+x.ID.String()+"/code", "", f.world.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("code of a closed session: %d", rec.Code)
	}
}

func TestTokenExpiryAndGrace(t *testing.T) {
	f := newFixture(t)
	class, _, _ := f.class(t, 0, 0)
	base := f.clock.now()
	x := f.start(t, class, `{}`)
	// The token of a step is good during it and the next (grace), not after.
	f.at(t, base, 2*time.Minute+19*time.Second)
	c := f.code(t, class, x.ID).Code
	for i, tc := range []struct {
		d    time.Duration
		code int
		err  string
	}{{2*time.Minute + 20*time.Second, 200, ""}, {2*time.Minute + 39*time.Second, 200, ""}, {2*time.Minute + 40*time.Second, 400, "code_expired"}} {
		f.at(t, base, tc.d)
		st, _ := f.student(t, class, uuid.Nil, "active")
		if rec := f.checkIn(st, x.ID, "token", c.Token); rec.Code != tc.code || errCode(rec) != tc.err {
			t.Errorf("token %d: %d %s", i, rec.Code, rec.Body)
		}
		st, _ = f.student(t, class, uuid.Nil, "active")
		if rec := f.checkIn(st, x.ID, "code", c.Code); rec.Code != tc.code || errCode(rec) != tc.err {
			t.Errorf("code %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	// Unit level: the same rules, and a code never seen is wrong, not expired.
	secret := make([]byte, 32)
	id := uuid.New()
	now := time.Unix(1_800_000_000, 0)
	cur := attendance.CurrentCode(secret, id, 20, now)
	if !attendance.ValidToken(secret, id, 20, now.Add(20*time.Second), cur.Token) || attendance.ValidToken(secret, id, 20, now.Add(40*time.Second), cur.Token) {
		t.Error("token grace")
	}
	if attendance.ValidToken(secret, uuid.New(), 20, now, cur.Token) || attendance.ValidCode([]byte(strings.Repeat("x", 32)), id, 20, now, cur.Code) {
		t.Error("a token is bound to its session and secret")
	}
	for _, r := range cur.Code {
		if strings.ContainsRune("01ILO", r) {
			t.Errorf("ambiguous character in %q", cur.Code)
		}
	}
	st, _ := f.student(t, class, uuid.Nil, "active")
	if rec := f.checkIn(st, x.ID, "code", "ZZZZZZ"); rec.Code != http.StatusBadRequest || errCode(rec) != "wrong_code" {
		t.Errorf("wrong code: %d %s", rec.Code, rec.Body)
	}
	for _, b := range []string{`{}`, fmt.Sprintf(`{"session_id":%q}`, x.ID), fmt.Sprintf(`{"session_id":%q,"code":"A","token":"B"}`, x.ID)} {
		if rec := authztest.Request(f.h, "POST", "/app/attendance/check-in", b, st); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_check_in" {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
}

func TestCheckInRosterGate(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	rec := f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, w.ProfA)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t, rec).Group.ID
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	code := f.code(t, class, x.ID).Code.Code

	pending, _ := f.student(t, class, td1, "pending")
	removed, _ := f.student(t, class, td1, "removed")
	other, _ := f.student(t, class, td2, "active")
	noGroup, _ := f.student(t, class, uuid.Nil, "active")
	elsewhere, _, _ := f.class(t, 0, 0)
	stranger, _ := f.student(t, elsewhere, uuid.Nil, "active")
	for name, tc := range map[string]struct {
		c    *http.Cookie
		code int
		err  string
	}{
		"pending":       {pending, 403, "membership_pending"},
		"removed":       {removed, 403, "not_on_roster"},
		"other group":   {other, 403, "not_in_group"},
		"no group":      {noGroup, 403, "not_in_group"},
		"not a member":  {stranger, 403, "not_on_roster"},
		"world student": {w.StudentAC, 403, "not_on_roster"},
	} {
		if rec := f.checkIn(tc.c, x.ID, "code", code); rec.Code != tc.code || errCode(rec) != tc.err {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if r := f.records(t, x.ID); len(r) != 0 {
		t.Errorf("records written: %v", r)
	}
	// The whole-class session takes every active member, grouped or not.
	whole := f.start(t, class, `{}`)
	if rec := f.checkIn(noGroup, whole.ID, "code", f.code(t, class, whole.ID).Code.Code); rec.Code != http.StatusOK {
		t.Errorf("whole class: %d %s", rec.Code, rec.Body)
	}

	// Another org's student, a professor, the admin and an impersonation cannot check in.
	b := f.world.B
	q := dbq.New(f.owner)
	acct, err := q.CreateAccount(context.Background(), dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &b.Org.ID, Email: "b@test", DisplayName: "B"})
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(context.Background(), acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	if rec := f.checkIn(&http.Cookie{Name: auth.CookieName, Value: sess.Token}, x.ID, "code", code); rec.Code != http.StatusNotFound {
		t.Errorf("other org's student: %d %s", rec.Code, rec.Body)
	}
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "admin": w.AdminC, "impersonation": w.ImpersonatingA} {
		if rec := f.checkIn(c, x.ID, "code", code); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

func TestCheckInRefusals(t *testing.T) {
	f := newFixture(t)
	class, _, _ := f.class(t, 0, 0)
	st, _ := f.student(t, class, uuid.Nil, "active")
	planned := f.start(t, class, fmt.Sprintf(`{"planned_for":%q}`, f.clock.now().Add(48*time.Hour).Format("2006-01-02T15:04")))
	if rec := f.checkIn(st, planned.ID, "code", "AAAAAA"); rec.Code != http.StatusConflict || errCode(rec) != "session_not_open" {
		t.Errorf("planned: %d %s", rec.Code, rec.Body)
	}
	if rec := f.checkIn(st, uuid.New(), "code", "AAAAAA"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown session: %d %s", rec.Code, rec.Body)
	}
	x := f.start(t, class, `{"minutes":10}`)
	code := f.code(t, class, x.ID).Code.Code

	// Past its end, before the sweeper: closed.
	f.clock.set(x.EndsAt)
	if rec := f.checkIn(st, x.ID, "code", code); rec.Code != http.StatusConflict || errCode(rec) != "session_closed" {
		t.Errorf("due session: %d %s", rec.Code, rec.Body)
	}
	f.clock.set(*x.OpenedAt)

	// An archived class, or a deactivated owner, refuses check-ins.
	ctx := context.Background()
	for _, tc := range []struct{ set, reset, reason string }{
		{`UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`, "class_archived"},
		{`UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`,
			`UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`, "org_archived"},
		{`UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`, "owner_inactive"},
		{`UPDATE org_memberships SET status = 'disabled' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE org_memberships SET status = 'active' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`, "owner_inactive"},
	} {
		if _, err := f.owner.Exec(ctx, tc.set, class); err != nil {
			t.Fatal(err)
		}
		if rec := f.checkIn(st, x.ID, "code", code); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" || !strings.Contains(rec.Body.String(), tc.reason) {
			t.Errorf("%s: %d %s", tc.reason, rec.Code, rec.Body)
		}
		if _, err := f.owner.Exec(ctx, tc.reset, class); err != nil {
			t.Fatal(err)
		}
	}
	if rec := f.checkIn(st, x.ID, "code", code); rec.Code != http.StatusOK {
		t.Errorf("after the resets: %d %s", rec.Code, rec.Body)
	}
}

func TestWrongCodeThrottle(t *testing.T) {
	f := newFixture(t)
	class, _, _ := f.class(t, 0, 0)
	st, _ := f.student(t, class, uuid.Nil, "active")
	x := f.start(t, class, `{}`)
	for i := range 5 {
		if rec := f.checkIn(st, x.ID, "code", "ZZZZZZ"); rec.Code != http.StatusBadRequest {
			t.Fatalf("wrong code %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	// The sixth attempt is refused, even with the right code.
	rec := f.checkIn(st, x.ID, "code", f.code(t, class, x.ID).Code.Code)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("throttled: %d %s", rec.Code, rec.Body)
	}
	// Another student is not.
	other, _ := f.student(t, class, uuid.Nil, "active")
	if rec := f.checkIn(other, x.ID, "code", f.code(t, class, x.ID).Code.Code); rec.Code != http.StatusOK {
		t.Errorf("another student: %d %s", rec.Code, rec.Body)
	}
}

func TestTicketAfterLogin(t *testing.T) {
	f := newFixture(t)
	class, td1, _ := f.class(t, 0, 0)
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"late_after_minutes":1}`, td1))
	scanned := f.clock.now()
	token := f.code(t, class, x.ID).Code.Token

	// Before login: the token becomes a ticket.
	rec := authztest.Request(f.h, "POST", "/public/attendance/tickets", fmt.Sprintf(`{"session_id":%q,"token":%q}`, x.ID, token), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("ticket: %d %s", rec.Code, rec.Body)
	}
	tk := decode[attendance.Ticket](t, rec)
	if !tk.ExpiresAt.Equal(scanned.Add(3 * time.Minute)) {
		t.Errorf("ticket expires %v", tk.ExpiresAt)
	}

	// A 2-minute login later (past the token's life and the late window),
	// the ticket checks in as present at the scan time.
	f.clock.set(scanned.Add(2 * time.Minute))
	st, _ := f.student(t, class, td1, "active")
	rec = f.checkIn(st, x.ID, "ticket", tk.Ticket)
	if got := decode[checkInResp](t, rec).CheckIn; rec.Code != http.StatusOK || got.Status != "present" || got.Source != "qr" || !got.CheckedInAt.Equal(scanned) {
		t.Errorf("redeemed: %d %s", rec.Code, rec.Body)
	}

	// After 3 minutes it has expired; a forged or another session's ticket is refused.
	f.clock.set(scanned.Add(3*time.Minute + time.Second))
	late, _ := f.student(t, class, td1, "active")
	if rec := f.checkIn(late, x.ID, "ticket", tk.Ticket); rec.Code != http.StatusBadRequest || errCode(rec) != "ticket_expired" {
		t.Errorf("expired ticket: %d %s", rec.Code, rec.Body)
	}
	whole := f.start(t, class, `{}`)
	for _, bad := range []struct {
		session uuid.UUID
		ticket  string
	}{{x.ID, fmt.Sprintf("%d.AAAA", scanned.Unix())}, {x.ID, "junk"}, {whole.ID, tk.Ticket}} {
		if rec := f.checkIn(late, bad.session, "ticket", bad.ticket); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_ticket" {
			t.Errorf("bad ticket %q: %d %s", bad.ticket, rec.Code, rec.Body)
		}
	}

	// The anonymous ticket refuses wrong and expired tokens and unknown sessions.
	for _, b := range []struct {
		body string
		code int
	}{
		{fmt.Sprintf(`{"session_id":%q,"token":"AAAAAAAAAAAAAAAA"}`, x.ID), http.StatusBadRequest},
		{fmt.Sprintf(`{"session_id":%q,"token":%q}`, x.ID, token), http.StatusBadRequest},
		{fmt.Sprintf(`{"session_id":%q,"token":%q}`, uuid.New(), token), http.StatusNotFound},
		{`{}`, http.StatusBadRequest},
	} {
		if rec := authztest.Request(f.h, "POST", "/public/attendance/tickets", b.body, nil); rec.Code != b.code {
			t.Errorf("%s: %d %s", b.body, rec.Code, rec.Body)
		}
	}
}

func TestConcurrentCheckIns(t *testing.T) {
	f := newFixture(t)
	class, _, _ := f.class(t, 0, 0)
	x := f.start(t, class, `{}`)
	code := f.code(t, class, x.ID).Code.Code

	// One student, five check-ins at once (the throttle's limit: each holds a
	// slot while it runs): one record, five identical answers.
	st, _ := f.student(t, class, uuid.Nil, "active")
	bodies := make([]string, 5)
	var wg sync.WaitGroup
	for i := range bodies {
		wg.Go(func() {
			rec := f.checkIn(st, x.ID, "code", code, "User-Agent", "caf\xe9")
			bodies[i] = fmt.Sprint(rec.Code, " ", rec.Body.String())
		})
	}
	wg.Wait()
	for _, b := range bodies[1:] {
		if b != bodies[0] || !strings.HasPrefix(b, "200 ") {
			t.Fatalf("answers differ: %q vs %q", b, bodies[0])
		}
	}

	// Check-ins racing the close: a student who got 200 is present, one who
	// got session_closed is absent, and nobody has another record.
	var students []*http.Cookie
	for range 20 {
		c, _ := f.student(t, class, uuid.Nil, "active")
		students = append(students, c)
	}
	var mu sync.Mutex
	answers := map[string]int{}
	for _, c := range students {
		wg.Go(func() {
			rec := f.checkIn(c, x.ID, "code", code)
			mu.Lock()
			answers[fmt.Sprint(rec.Code, errCode(rec))]++
			mu.Unlock()
		})
	}
	wg.Go(func() {
		if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", f.world.ProfA); rec.Code != http.StatusOK {
			t.Errorf("close: %d %s", rec.Code, rec.Body)
		}
	})
	wg.Wait()
	r := f.records(t, x.ID)
	if answers["200"]+answers["409session_closed"] != 20 || r["present/code"] != answers["200"]+1 || r["absent/auto_close"] != answers["409session_closed"] || len(r) > 2 {
		t.Errorf("answers %v, records %v", answers, r)
	}
}

func TestFutureTicketRefused(t *testing.T) {
	secret := make([]byte, 32)
	id := uuid.New()
	now := time.Unix(1_800_000_000, 0)
	if _, ok, _ := attendance.ParseTicket(secret, id, now, attendance.NewTicket(secret, id, now.Add(time.Second))); ok {
		t.Error("a ticket from the future was accepted")
	}
	if issued, ok, _ := attendance.ParseTicket(secret, id, now, attendance.NewTicket(secret, id, now)); !ok || !issued.Equal(now) {
		t.Error("a ticket of now was refused")
	}
}
