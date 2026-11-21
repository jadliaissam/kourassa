package classes_test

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
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type joined struct {
	Class classes.MyClass `json:"class"`
}

// verifiedStudent is a new student of org with a verified address, signed in.
func (f fixture) verifiedStudent(t *testing.T, svc *auth.Service, org uuid.UUID, verified bool) (*http.Cookie, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	acct, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org,
		Email: uuid.NewString() + "@etu.test", DisplayName: "Étudiant"})
	if err != nil {
		t.Fatal(err)
	}
	if verified {
		if _, err := f.owner.Exec(ctx, `UPDATE accounts SET email_verified_at = now() WHERE id = $1`, acct.ID); err != nil {
			t.Fatal(err)
		}
		acct.EmailVerifiedAt = new(time.Time)
	}
	sess, _, err := svc.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}, acct.ID
}

func (f fixture) joinReq(c *http.Cookie, code string) *httptest.ResponseRecorder {
	return f.do("POST", "/app/join", fmt.Sprintf(`{"code":%q}`, code), c)
}

// eventCount counts stored events of type on topic.
func (f fixture) eventCount(t *testing.T, topic, typ string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, topic, typ).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func joinFixture(t *testing.T) (fixture, *auth.Service) {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	return newFixtureWith(t, owner, api, svc), svc
}

func TestJoinJourney(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()

	// Unverified: refused.
	unverified, _ := f.verifiedStudent(t, svc, w.A.Org.ID, false)
	if rec := f.joinReq(unverified, c.JoinCode); rec.Code != http.StatusForbidden || errCode(rec) != "email_not_verified" {
		t.Errorf("unverified: %d %s", rec.Code, rec.Body)
	}

	// Pending, then listed for the professor and the student; the professor's
	// user: topic is told.
	st, acct := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	rec := f.joinReq(st, strings.ToLower(c.JoinCode))
	if rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body)
	}
	got := decode[joined](t, rec).Class
	if got.Status != "pending" || got.Title != "L3" || got.ClassID != c.ID || got.ProfessorName == "" {
		t.Errorf("joined %+v", got)
	}
	if n := f.eventCount(t, realtime.UserTopic(w.A.Professor.ID), classes.JoinRequested); n != 1 {
		t.Errorf("%d join.requested events", n)
	}
	if again := decode[joined](t, f.joinReq(st, c.JoinCode)).Class; again.Status != "pending" || again.MemberID != got.MemberID {
		t.Errorf("join twice: %+v", again)
	}
	pending := decode[memberPage](t, f.do("GET", path+"/members?status=pending", "", w.ProfA)).Members
	if len(pending) != 1 || pending[0].AccountID != acct {
		t.Fatalf("pending list %+v", pending)
	}
	mine := decode[struct{ Classes []classes.MyClass }](t, f.do("GET", "/app/me/classes", "", st)).Classes
	if len(mine) != 1 || mine[0].Status != "pending" {
		t.Errorf("my classes %+v", mine)
	}

	// Approve: active, emailed (the student turned join decisions on; off
	// by default, M7-T01d3), the student's topic told; a second approve does nothing.
	notifytest.EmailOn(t, f.owner, notify.CatJoinDecisions, acct)
	// and the class lets its students be emailed about it (M7-T01d4).
	if rec := f.do("PUT", path+"/email-settings", `{"join_decisions":true}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("class switch: %d %s", rec.Code, rec.Body)
	}
	ids := `{"member_ids":` + idsJSON([]uuid.UUID{got.MemberID}) + `}`
	if rec := f.do("POST", path+"/members/approve", ids, w.ProfA); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"decided":1`) {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/members/approve", ids, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":0`) {
		t.Errorf("approve twice: %s", rec.Body)
	}
	// One on the request (the student's other tabs), one on the approval.
	if n := f.eventCount(t, realtime.UserTopic(acct), classes.MembershipChanged); n != 2 {
		t.Errorf("%d membership events", n)
	}
	var mails int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE payload->>'template' = 'join_approved'`).Scan(&mails); err != nil || mails != 1 {
		t.Errorf("%d approve emails %v", mails, err)
	}
	if mine := decode[struct{ Classes []classes.MyClass }](t, f.do("GET", "/app/me/classes", "", st)).Classes; mine[0].Status != "active" {
		t.Errorf("after approval %+v", mine)
	}

	// Reject, then ask again; removed cannot come back.
	other, otherAcct := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	m2 := decode[joined](t, f.joinReq(other, c.JoinCode)).Class.MemberID
	if rec := f.do("POST", path+"/members/reject", `{"member_ids":`+idsJSON([]uuid.UUID{m2})+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":1`) {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body)
	}
	// Join decisions left off (the default): no email, the bell only.
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE payload->>'template' = 'join_rejected'`).Scan(&mails); err != nil || mails != 0 {
		t.Errorf("%d reject emails with the switch off %v", mails, err)
	}
	if mine := decode[struct{ Classes []classes.MyClass }](t, f.do("GET", "/app/me/classes", "", other)).Classes; len(mine) != 0 {
		t.Errorf("a rejected request is not listed: %+v", mine)
	}
	if again := decode[joined](t, f.joinReq(other, c.JoinCode)).Class; again.Status != "pending" || again.MemberID != m2 {
		t.Errorf("ask again: %+v", again)
	}
	if rec := f.do("POST", path+"/members/"+got.MemberID.String()+"/remove", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	if rec := f.joinReq(st, c.JoinCode); rec.Code != http.StatusConflict || errCode(rec) != "member_removed" {
		t.Errorf("removed: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.audits(t, "class.join_requested")); n != 3 {
		t.Errorf("%d join_requested audits", n)
	}
	if n := len(f.audits(t, "class.join_approved")) + len(f.audits(t, "class.join_rejected")); n != 2 {
		t.Errorf("%d decision audits", n)
	}

	// The bells (M7-T01a): the professor, once per request (asking again is
	// a new request); each student, once per decision; never the actor.
	bells := func(account uuid.UUID, kind string) int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = $2 AND class_id = $3 AND org_id = $4`,
			account, kind, c.ID, w.A.Org.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, x := range []struct {
		who     string
		account uuid.UUID
		kind    string
		want    int
	}{
		{"professor, requests", w.A.Professor.ID, notify.JoinRequested, 3},
		{"approved student", acct, notify.JoinApproved, 1},
		{"rejected student", otherAcct, notify.JoinRejected, 1},
		{"approved student, rejected", acct, notify.JoinRejected, 0},
		{"a student, own request", acct, notify.JoinRequested, 0},
		{"professor, own approval", w.A.Professor.ID, notify.JoinApproved, 0},
		{"professor, own rejection", w.A.Professor.ID, notify.JoinRejected, 0},
	} {
		if n := bells(x.account, x.kind); n != x.want {
			t.Errorf("%s: %d %s notifications, want %d", x.who, n, x.kind, x.want)
		}
	}
	created := func(account uuid.UUID) int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, realtime.UserTopic(account), notify.Created).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if created(w.A.Professor.ID) != 3 || created(acct) != 1 || created(otherAcct) != 1 {
		t.Errorf("notification.created: professor %d, approved %d, rejected %d", created(w.A.Professor.ID), created(acct), created(otherAcct))
	}
	var payload string
	if err := f.owner.QueryRow(context.Background(), `SELECT payload::text FROM notifications WHERE account_id = $1 AND kind = $2 ORDER BY created_at LIMIT 1`, w.A.Professor.ID, notify.JoinRequested).Scan(&payload); err != nil ||
		payload != fmt.Sprintf(`{"class": "%s", "member": "%s", "class_title": "L3"}`, c.ID, got.MemberID) {
		t.Errorf("join.requested payload %s %v", payload, err)
	}
}

func TestJoinRefusals(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	ctx := context.Background()
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, `,"join_auto_approve":true`))
	st, acct := f.verifiedStudent(t, svc, w.A.Org.ID, true)

	// Auto-approve: active at once, subscribed (membership event); not a
	// request, so the professor's bell is not told.
	if got := decode[joined](t, f.joinReq(st, c.JoinCode)).Class; got.Status != "active" {
		t.Errorf("auto-approve: %+v", got)
	}
	var bells int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&bells); err != nil || bells != 0 {
		t.Errorf("an automatic join notified: %d %v", bells, err)
	}
	if a := f.audits(t, "class.joined"); len(a) != 1 || !strings.Contains(a[0], `"member"`) {
		t.Errorf("join audits: %v", a)
	}
	if n := f.eventCount(t, realtime.UserTopic(acct), classes.MembershipChanged); n != 1 {
		t.Errorf("%d membership events", n)
	}

	// A regenerated code: the old one opens nothing.
	old := c.JoinCode
	rec := f.do("POST", "/app/classes/"+c.ID.String()+"/join-code", "", w.ProfA)
	fresh := decode[struct{ Class classes.View }](t, rec).Class.JoinCode
	s2, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	if rec := f.joinReq(s2, old); rec.Code != http.StatusNotFound || errCode(rec) != "invalid_code" {
		t.Errorf("old code: %d %s", rec.Code, rec.Body)
	}
	if rec := f.joinReq(s2, fresh); rec.Code != http.StatusOK {
		t.Errorf("new code: %d %s", rec.Code, rec.Body)
	}

	// Another org's class: other_org; joining closed: invalid_code;
	// archived or the owner deactivated: class_read_only.
	cb := f.create(t, w.ProfB, body("L3B", f.course(t, w.ProfB, "Algo"), f.semB, ""))
	s3, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	if rec := f.joinReq(s3, cb.JoinCode); rec.Code != http.StatusConflict || errCode(rec) != "other_org" || !strings.Contains(rec.Body.String(), w.B.Org.Name) {
		t.Errorf("other org: %d %s", rec.Code, rec.Body)
	}
	for _, tc := range []struct{ set, reset string }{
		{`UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{`UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`},
	} {
		if _, err := f.owner.Exec(ctx, tc.set, c.ID); err != nil {
			t.Fatal(err)
		}
		if rec := f.joinReq(s3, fresh); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("%s: %d %s", tc.set, rec.Code, rec.Body)
		}
		// A member still reads the class, marked read-only (M1-T22).
		if mc := decode[struct{ Class classes.MyClass }](t, f.do("GET", "/app/me/classes/"+c.ID.String(), "", s2)).Class; !mc.ReadOnly {
			t.Errorf("%s: the member's class is not read-only: %+v", tc.set, mc)
		}
		if _, err := f.owner.Exec(ctx, tc.reset, c.ID); err != nil {
			t.Fatal(err)
		}
	}
	if mc := decode[struct{ Class classes.MyClass }](t, f.do("GET", "/app/me/classes/"+c.ID.String(), "", s2)).Class; mc.ReadOnly || mc.ClassID != c.ID {
		t.Errorf("after the resets: %+v", mc)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET join_enabled = false WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.joinReq(s3, fresh); rec.Code != http.StatusNotFound {
		t.Errorf("joining closed: %d", rec.Code)
	}

	// Access: professors and the admin cannot join; students cannot decide;
	// another professor's class is not found; an impersonation cannot write.
	for name, ck := range map[string]*http.Cookie{"professor": w.ProfA, "admin": w.AdminC, "impersonation": w.ImpersonatingA} {
		if rec := f.joinReq(ck, fresh); rec.Code != http.StatusForbidden {
			t.Errorf("%s joins: %d", name, rec.Code)
		}
	}
	ids := `{"member_ids":` + idsJSON([]uuid.UUID{uuid.New()}) + `}`
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/approve", ids, st); rec.Code != http.StatusForbidden {
		t.Errorf("student approves: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/approve", ids, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor approves: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/approve", `{"member_ids":[]}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("empty ids: %d", rec.Code)
	}

	// RLS: a student's scope writes no classmate's membership.
	err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: acct, Role: db.RoleStudent}, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: w.A.Org.ID, ClassID: c.ID, AccountID: w.StudentA.ID, Status: "active"})
		return err
	})
	if err == nil || !testdb.IsPermissionDenied(err) {
		t.Errorf("a student inserts a classmate's membership: %v", err)
	}
}

func TestJoinEdges(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	ctx := context.Background()
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()

	// Two joins at once by the same student (a double tap): both answer, one row.
	st, acct := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Go(func() { codes[i] = f.joinReq(st, c.JoinCode).Code })
	}
	wg.Wait()
	for i, code := range codes {
		if code != http.StatusOK {
			t.Errorf("join %d: %d", i, code)
		}
	}
	var rows int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members WHERE class_id = $1 AND account_id = $2`, c.ID, acct).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("%d memberships %v", rows, err)
	}
	m := decode[joined](t, f.joinReq(st, c.JoinCode)).Class
	if m.JoinedAt.IsZero() {
		t.Errorf("a repeat join keeps its date: %+v", m)
	}

	// A decision touches only this class's pending requests: another class's
	// pending member and an active member are left alone.
	c2 := f.create(t, w.ProfA, body("L2", f.course(t, w.ProfA, "BD"), f.semA, ""))
	s2, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	other := decode[joined](t, f.joinReq(s2, c2.JoinCode)).Class.MemberID
	if rec := f.do("POST", path+"/members/approve", `{"member_ids":`+idsJSON([]uuid.UUID{other})+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":0`) {
		t.Errorf("another class's request: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/members/approve", `{"member_ids":`+idsJSON([]uuid.UUID{m.MemberID})+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":1`) {
		t.Fatalf("approve: %s", rec.Body)
	}
	if rec := f.do("POST", path+"/members/reject", `{"member_ids":`+idsJSON([]uuid.UUID{m.MemberID})+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":0`) {
		t.Errorf("reject an active member: %s", rec.Body)
	}
	var status string
	if err := f.owner.QueryRow(ctx, `SELECT status FROM class_members WHERE id = $1`, other).Scan(&status); err != nil || status != "pending" {
		t.Errorf("another class's request is %q %v", status, err)
	}
	if a := f.audits(t, "class.join_approved"); len(a) != 1 {
		t.Errorf("one audit row per decision: %v", a)
	}

	// RLS: a student's scope updates no classmate's membership (the
	// restrictive policy hides the row).
	s3, acct3 := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	pend := decode[joined](t, f.joinReq(s3, c.JoinCode)).Class.MemberID
	err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: acct, Role: db.RoleStudent}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE class_members SET status = 'active' WHERE id = $1`, pend)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("a student updated a classmate's membership")
		}
		return err
	})
	if err != nil {
		t.Errorf("update: %v", err)
	}

	// A rejected request is not a member a bulk move can place in a group.
	if rec := f.do("POST", path+"/members/reject", `{"member_ids":`+idsJSON([]uuid.UUID{pend})+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":1`) {
		t.Fatal(rec.Body)
	}
	g := decode[struct{ Group struct{ ID uuid.UUID } }](t, f.do("POST", path+"/groups", `{"kind":"td","name":"TD1"}`, w.ProfA)).Group.ID
	if rec := f.do("POST", path+"/members/move", `{"member_ids":`+idsJSON([]uuid.UUID{pend})+`,"group_id":"`+g.String()+`"}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("move a rejected request: %d %s", rec.Code, rec.Body)
	}

	// Auto-approve turned on later lets a pending request in when it asks again.
	if rec := f.joinReq(s3, c.JoinCode); decode[joined](t, rec).Class.Status != "pending" {
		t.Fatalf("ask again: %s", rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET join_auto_approve = true WHERE id = $1`, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := decode[joined](t, f.joinReq(s3, c.JoinCode)).Class; got.Status != "active" || got.MemberID != pend {
		t.Errorf("pending, then auto-approve: %+v", got)
	}
	_ = acct3

	// An archived org refuses joins.
	s4, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.joinReq(s4, c.JoinCode); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived org: %d %s", rec.Code, rec.Body)
	}
}

// The acceptance check, live: an approved student's socket subscribes to the
// class at once.
func TestApprovalSubscribesLive(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.CookieSecure = false
	authn := auth.New(cfg, api)
	hub := realtime.New(api, authn, classes.Topics(api), realtime.Options{})
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	srv := httptest.NewServer(mux)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) {
			return pgx.ConnectConfig(ctx, api.Config().ConnConfig.Copy())
		})
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		hub.Shutdown(sctx)
		srv.Close()
	})
	f := newFixtureWith(t, owner, api, authn)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	st, _ := f.verifiedStudent(t, authn, w.A.Org.ID, true)
	m := decode[joined](t, f.joinReq(st, c.JoinCode)).Class.MemberID

	prof := dial(t, srv.URL, w.ProfA)
	readWS(t, prof) // subscribed
	ws := dial(t, srv.URL, st)
	if e := readWS(t, ws); e.Type != "subscribed" || strings.Contains(string(e.Data), classes.ClassTopic(c.ID)) {
		t.Fatalf("pending student %+v %s", e, e.Data)
	}
	// A second request reaches the professor live.
	s2, _ := f.verifiedStudent(t, authn, w.A.Org.ID, true)
	f.joinReq(s2, c.JoinCode)
	if e := readWS(t, prof); e.Type != classes.JoinRequested {
		t.Errorf("professor got %+v", e)
	}
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/approve", `{"member_ids":`+idsJSON([]uuid.UUID{m})+`}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// The membership event, the bell's notification.created (M7-T01a) and
	// the new topics; the bell's event and the subscription race each other.
	if e := readWS(t, ws); e.Type != classes.MembershipChanged {
		t.Fatalf("got %+v", e)
	}
	var subscribed, bell bool
	for !subscribed || !bell {
		e := readWS(t, ws)
		switch {
		case e.Type == notify.Created && !bell:
			bell = true
		case e.Type == "subscribed" && !subscribed && strings.Contains(string(e.Data), classes.ClassTopic(c.ID)):
			subscribed = true
		default:
			t.Fatalf("after approval %+v %s", e, e.Data)
		}
	}
}

// The student's classes carry their groups; the class page reads one of
// them (M1-T06) and nobody else's.
func TestMyClassPage(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, `,"join_auto_approve":true`))
	path := "/app/classes/" + c.ID.String()
	st, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	m := decode[joined](t, f.joinReq(st, c.JoinCode)).Class
	if m.Groups == nil {
		t.Errorf("join answers groups as a list: %+v", m)
	}
	g := decode[struct{ Group struct{ ID uuid.UUID } }](t, f.do("POST", path+"/groups", `{"kind":"td","name":"TD2"}`, w.ProfA)).Group.ID
	if rec := f.do("POST", path+"/members/move", `{"member_ids":`+idsJSON([]uuid.UUID{m.MemberID})+`,"group_id":"`+g.String()+`"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	mine := decode[struct{ Classes []classes.MyClass }](t, f.do("GET", "/app/me/classes", "", st)).Classes
	if len(mine) != 1 || len(mine[0].Groups) != 1 || mine[0].Groups[0].Name != "TD2" || mine[0].Groups[0].Kind != "td" {
		t.Errorf("classes with groups %+v", mine)
	}
	rec := f.do("GET", "/app/me/classes/"+c.ID.String(), "", st)
	if got := decode[joined](t, rec).Class; rec.Code != http.StatusOK || got.ClassID != c.ID || got.Status != "active" || len(got.Groups) != 1 {
		t.Errorf("class page: %d %s", rec.Code, rec.Body)
	}
	// Another student, a class the student is not in, a malformed id: 404.
	other, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	for name, req := range map[string]struct {
		ck   *http.Cookie
		path string
	}{
		"another student": {other, "/app/me/classes/" + c.ID.String()},
		"unknown class":   {st, "/app/me/classes/" + uuid.NewString()},
		"malformed id":    {st, "/app/me/classes/nope"},
	} {
		if rec := f.do("GET", req.path, "", req.ck); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", "/app/me/classes/"+c.ID.String(), "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("professor: %d", rec.Code)
	}
}

// TestStudentSyllabus (M2-T01): an active member reads the class's course
// syllabus (an archived class too); a pending member, another student and an
// unknown class get 404; the professor's edit shows at once.
func TestStudentSyllabus(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	course := f.course(t, w.ProfA, "Algo")
	if rec := f.do("PUT", "/app/courses/"+course.String()+"/syllabus", `{"syllabus_md":"# Programme\n\nSemaine 1"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	auto := f.create(t, w.ProfA, body("L3", course, f.semA, `,"join_auto_approve":true`))
	manual := f.create(t, w.ProfA, body("L2", course, f.semA, ""))
	st, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	f.joinReq(st, auto.JoinCode)
	f.joinReq(st, manual.JoinCode) // pending
	read := func(c *http.Cookie, class string) (int, classes.Syllabus) {
		rec := f.do("GET", "/app/me/classes/"+class+"/syllabus", "", c)
		if rec.Code != http.StatusOK {
			return rec.Code, classes.Syllabus{}
		}
		return rec.Code, decode[struct{ Syllabus classes.Syllabus }](t, rec).Syllabus
	}
	if code, s := read(st, auto.ID.String()); code != http.StatusOK || s.CourseTitle != "Algo" || s.SyllabusMD != "# Programme\n\nSemaine 1" {
		t.Fatalf("active member: %d %+v", code, s)
	}
	other, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	for name, req := range map[string]struct {
		c     *http.Cookie
		class string
	}{
		"pending":         {st, manual.ID.String()},
		"another student": {other, auto.ID.String()},
		"unknown class":   {st, uuid.NewString()},
	} {
		if code, _ := read(req.c, req.class); code != http.StatusNotFound {
			t.Errorf("%s: %d", name, code)
		}
	}
	if rec := f.do("GET", "/app/me/classes/"+auto.ID.String()+"/syllabus", "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("a professor on the student route: %d", rec.Code)
	}
	// Edited: the student reads the new one; archived: still readable.
	f.do("PUT", "/app/courses/"+course.String()+"/syllabus", `{"syllabus_md":"# Programme v2"}`, w.ProfA)
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET archived_at = now() WHERE id = $1`, auto.ID); err != nil {
		t.Fatal(err)
	}
	if code, s := read(st, auto.ID.String()); code != http.StatusOK || s.SyllabusMD != "# Programme v2" {
		t.Errorf("after the edit, archived: %d %+v", code, s)
	}
}

// A decision notifies only active accounts (M7-T01a): a student pending
// deletion or disabled is decided (and emailed, as before) but gets no bell.
func TestJoinDecisionNotifiesActiveAccounts(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	ctx := context.Background()
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()
	type req struct {
		member, account uuid.UUID
	}
	ask := func(status string) req {
		t.Helper()
		st, acct := f.verifiedStudent(t, svc, w.A.Org.ID, true)
		m := decode[joined](t, f.joinReq(st, c.JoinCode)).Class.MemberID
		if status != "active" {
			if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = $2 WHERE id = $1`, acct, status); err != nil {
				t.Fatal(err)
			}
		}
		return req{m, acct}
	}
	okA, leaving, okR, disabled := ask("active"), ask("pending_deletion"), ask("active"), ask("disabled")
	for _, d := range []struct {
		route string
		ids   []uuid.UUID
	}{{"approve", []uuid.UUID{okA.member, leaving.member}}, {"reject", []uuid.UUID{okR.member, disabled.member}}} {
		if rec := f.do("POST", path+"/members/"+d.route, `{"member_ids":`+idsJSON(d.ids)+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":2`) {
			t.Fatalf("%s: %d %s", d.route, rec.Code, rec.Body)
		}
	}
	for _, x := range []struct {
		who  string
		r    req
		kind string
		want int
	}{{"active, approved", okA, notify.JoinApproved, 1}, {"pending deletion, approved", leaving, notify.JoinApproved, 0},
		{"active, rejected", okR, notify.JoinRejected, 1}, {"disabled, rejected", disabled, notify.JoinRejected, 0}} {
		var n, ev int
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE account_id = $1 AND kind = $2`, x.r.account, x.kind).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, realtime.UserTopic(x.r.account), notify.Created).Scan(&ev); err != nil {
			t.Fatal(err)
		}
		if n != x.want || ev != x.want {
			t.Errorf("%s: %d notifications, %d events, want %d", x.who, n, ev, x.want)
		}
	}
}

// TestJoinDecisionClassSwitch (M7-T01d4): a decision is emailed only when
// the class's join_decisions switch and the student's own are on; the bell
// always.
func TestJoinDecisionClassSwitch(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()
	request := func(on bool) (uuid.UUID, uuid.UUID) {
		t.Helper()
		st, acct := f.verifiedStudent(t, svc, w.A.Org.ID, true)
		if on {
			notifytest.EmailOn(t, f.owner, notify.CatJoinDecisions, acct)
		}
		return decode[joined](t, f.joinReq(st, c.JoinCode)).Class.MemberID, acct
	}
	decide := func(op string, m uuid.UUID) {
		t.Helper()
		if rec := f.do("POST", path+"/members/"+op, `{"member_ids":`+idsJSON([]uuid.UUID{m})+`}`, w.ProfA); !strings.Contains(rec.Body.String(), `"decided":1`) {
			t.Fatalf("%s: %d %s", op, rec.Code, rec.Body)
		}
	}
	mails := func() int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE payload->>'template' IN ('join_approved', 'join_rejected')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	amina, aminaAcct := request(true)
	bilal, bilalAcct := request(false)
	chadi, chadiAcct := request(true)

	// The class's switch off (the default), Amina's on: the bell, no email.
	decide("approve", amina)
	if n := mails(); n != 0 {
		t.Errorf("class off, student on: %d emails", n)
	}
	if n := len(notifytest.Payloads(t, f.owner, aminaAcct, notify.JoinApproved)); n != 1 {
		t.Errorf("Amina's bell: %d", n)
	}
	// The class's switch on, Bilal's off: none.
	notifytest.ClassEmail(t, f.owner, c.ID, true, notify.CatJoinDecisions)
	decide("approve", bilal)
	if n := mails(); n != 0 {
		t.Errorf("class on, student off: %d emails", n)
	}
	if n := len(notifytest.Payloads(t, f.owner, bilalAcct, notify.JoinApproved)); n != 1 {
		t.Errorf("Bilal's bell: %d", n)
	}
	// Both on: one.
	decide("reject", chadi)
	if n := mails(); n != 1 {
		t.Errorf("both on: %d emails", n)
	}
	if n := len(notifytest.Payloads(t, f.owner, chadiAcct, notify.JoinRejected)); n != 1 {
		t.Errorf("Chadi's bell: %d", n)
	}
}

// TestMyClassTimeZone (M7-T09): each of a student's classes carries its
// org's time zone (the web reads the class's dates in it), in the join's
// answer, the list and the class page; a student of another org gets that
// org's zone.
func TestMyClassTimeZone(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	ctx := context.Background()
	for org, zone := range map[uuid.UUID]string{w.A.Org.ID: "Pacific/Honolulu", w.B.Org.ID: "Asia/Tokyo"} {
		if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = $2 WHERE id = $1`, org, zone); err != nil {
			t.Fatal(err)
		}
	}
	auto := `,"join_auto_approve":true`
	ca := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, auto))
	cb := f.create(t, w.ProfB, body("M1", f.course(t, w.ProfB, "Réseaux"), f.semB, auto))
	for _, tc := range []struct {
		org  uuid.UUID
		cls  classes.View
		zone string
	}{{w.A.Org.ID, ca, "Pacific/Honolulu"}, {w.B.Org.ID, cb, "Asia/Tokyo"}} {
		st, _ := f.verifiedStudent(t, svc, tc.org, true)
		if got := decode[joined](t, f.joinReq(st, tc.cls.JoinCode)).Class; got.Timezone != tc.zone {
			t.Errorf("join answer: %q, want %q", got.Timezone, tc.zone)
		}
		// A second join gives the membership back unchanged, with its zone.
		if got := decode[joined](t, f.joinReq(st, tc.cls.JoinCode)).Class; got.Timezone != tc.zone {
			t.Errorf("join again: %q, want %q", got.Timezone, tc.zone)
		}
		mine := decode[struct{ Classes []classes.MyClass }](t, f.do("GET", "/app/me/classes", "", st)).Classes
		if len(mine) != 1 || mine[0].Timezone != tc.zone {
			t.Errorf("list: %+v, want %q", mine, tc.zone)
		}
		if got := decode[joined](t, f.do("GET", "/app/me/classes/"+tc.cls.ID.String(), "", st)).Class; got.Timezone != tc.zone {
			t.Errorf("class page: %q, want %q", got.Timezone, tc.zone)
		}
	}
}

// The join code's use counter (UX2-T01s, docs/specs/class-overview.md): one
// use per join that creates a pending or active membership, none for a
// repeat, an approval or an auto-approved upgrade of a counted request, a
// refusal or an invalid code; a new code starts from 0.
func TestJoinCodeUses(t *testing.T) {
	f, svc := joinFixture(t)
	w := f.world
	ctx := context.Background()
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	path := "/app/classes/" + c.ID.String()
	state := func() (uses int, at time.Time) {
		t.Helper()
		if err := f.owner.QueryRow(ctx, `SELECT join_code_uses, join_code_created_at FROM classes WHERE id = $1`, c.ID).Scan(&uses, &at); err != nil {
			t.Fatal(err)
		}
		return uses, at
	}
	uses, created0 := state()
	if uses != 0 || time.Since(created0) > time.Minute {
		t.Fatalf("a new class: %d uses, code made %v", uses, created0)
	}

	// A new member, then the same student again (two taps at once): one use.
	st, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { f.joinReq(st, c.JoinCode) })
	}
	wg.Wait()
	m1 := decode[joined](t, f.joinReq(st, c.JoinCode)).Class.MemberID
	if uses, _ = state(); uses != 1 {
		t.Errorf("one student, five taps: %d uses", uses)
	}

	// An unverified student, a wrong code and a closed class count nothing.
	unverified, _ := f.verifiedStudent(t, svc, w.A.Org.ID, false)
	f.joinReq(unverified, c.JoinCode)
	other, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	f.joinReq(other, "ZZZZZZZZ")
	if uses, _ = state(); uses != 1 {
		t.Errorf("refused joins: %d uses", uses)
	}

	// A second student: rejected, then asking again, is two uses (two requests
	// made); the approval of the first is none.
	m2 := decode[joined](t, f.joinReq(other, c.JoinCode)).Class.MemberID
	if uses, _ = state(); uses != 2 {
		t.Errorf("two students: %d uses", uses)
	}
	if rec := f.do("POST", path+"/members/approve", `{"member_ids":`+idsJSON([]uuid.UUID{m1})+`}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if uses, _ = state(); uses != 2 {
		t.Errorf("an approval is not a use: %d", uses)
	}
	if rec := f.do("POST", path+"/members/reject", `{"member_ids":`+idsJSON([]uuid.UUID{m2})+`}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if again := decode[joined](t, f.joinReq(other, c.JoinCode)).Class; again.Status != "pending" || again.MemberID != m2 {
		t.Fatalf("ask again: %+v", again)
	}
	if uses, _ = state(); uses != 3 {
		t.Errorf("a rejected student asking again: %d uses", uses)
	}
	// An active member joining again changes nothing.
	f.joinReq(st, c.JoinCode)
	if uses, _ = state(); uses != 3 {
		t.Errorf("an active member's repeat: %d uses", uses)
	}

	// Auto-approval switched on: a pending request counted already is let in
	// without another use; a new student is one use, active at once.
	if rec := f.do("PUT", path, body("L3", c.CourseID, f.semA, `,"join_auto_approve":true`), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("auto approve: %d %s", rec.Code, rec.Body)
	}
	if again := decode[joined](t, f.joinReq(other, c.JoinCode)).Class; again.Status != "active" {
		t.Fatalf("pending upgraded: %+v", again)
	}
	if uses, _ = state(); uses != 3 {
		t.Errorf("a pending request let in by auto-approval: %d uses", uses)
	}
	third, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	if got := decode[joined](t, f.joinReq(third, c.JoinCode)).Class; got.Status != "active" {
		t.Fatalf("auto joined: %+v", got)
	}
	if uses, _ = state(); uses != 4 {
		t.Errorf("an auto-approved join: %d uses", uses)
	}

	// A removed member is refused and not counted.
	if rec := f.do("POST", path+"/members/"+m1.String()+"/remove", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Body)
	}
	f.joinReq(st, c.JoinCode)
	if uses, _ = state(); uses != 4 {
		t.Errorf("a removed member: %d uses", uses)
	}

	// A new code starts its own count and date; the old code counts nothing.
	rec := f.do("POST", path+"/join-code", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("regenerate: %d %s", rec.Code, rec.Body)
	}
	if uses, at := state(); uses != 0 || !at.After(created0) {
		t.Errorf("after a new code: %d uses, made %v (was %v)", uses, at, created0)
	}
	late, _ := f.verifiedStudent(t, svc, w.A.Org.ID, true)
	f.joinReq(late, c.JoinCode)
	if uses, _ = state(); uses != 0 {
		t.Errorf("the old code: %d uses", uses)
	}
	fresh := decode[map[string]classes.View](t, rec)["class"].JoinCode
	if got := f.joinReq(late, fresh); got.Code != http.StatusOK {
		t.Fatal(got.Body)
	}
	if uses, _ = state(); uses != 1 {
		t.Errorf("the new code's first use: %d", uses)
	}
}
