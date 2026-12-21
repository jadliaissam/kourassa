package notify_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

var ctx = context.Background()

type fixture struct {
	h          http.Handler
	owner, api *pgxpool.Pool
	w          *authztest.World
	svc        *notify.Service
	semesters  map[uuid.UUID]uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	f := &fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), svc: notify.New(api), semesters: map[uuid.UUID]uuid.UUID{}}
	f.svc.Routes(reg)
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func (f *fixture) do(method, path string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, "", c)
}

// seed writes a notification for account in org, created at (owner: RLS
// bypassed), and returns its id.
func (f *fixture) seed(t *testing.T, account, org uuid.UUID, at time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO notifications (id, account_id, org_id, kind, payload, created_at) VALUES ($1, $2, $3, 'join.approved', '{"class_title":"L3"}', $4)`, id, account, org, at)
	return id
}

// class seeds a class of org owned by owner.
func (f *fixture) class(t *testing.T, org, owner uuid.UUID) uuid.UUID {
	t.Helper()
	q := dbq.New(f.owner)
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: owner, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	sem, ok := f.semesters[org]
	if !ok {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y" + uuid.NewString()[:6], StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		s, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		sem, f.semesters[org] = s.ID, s.ID
	}
	code := strings.ToUpper(strings.NewReplacer("0", "A", "1", "B", "i", "C", "o", "D", "l", "E").Replace(strings.ReplaceAll(uuid.NewString(), "-", "")))[:8]
	c, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: sem, OwnerID: owner,
		Title: "L3", JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

// student adds a student account of org to class with the member status;
// it returns the account and the member.
func (f *fixture) student(t *testing.T, org, class uuid.UUID, status, accountStatus string) (uuid.UUID, uuid.UUID) {
	t.Helper()
	acc, m := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status) VALUES ($1, 'student', $2, $3, 'S', $4)`, acc, org, uuid.NewString()+"@n.test", accountStatus)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, m, org, class, acc, status)
	return acc, m
}

func (f *fixture) group(t *testing.T, org, class uuid.UUID, members ...uuid.UUID) uuid.UUID {
	t.Helper()
	g := db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', $4)`, g, org, class, "TD"+g.String()[:4])
	for _, m := range members {
		f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, m, g, class, org)
	}
	return g
}

func list(t *testing.T, rec *httptest.ResponseRecorder) notify.List {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var l notify.List
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func unread(t *testing.T, f *fixture, c *http.Cookie) int {
	t.Helper()
	rec := f.do("GET", "/app/notifications/unread-count", c)
	var v struct {
		Unread int `json:"unread"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("unread-count: %d %s", rec.Code, rec.Body)
	}
	return v.Unread
}

func ids(l notify.List) []uuid.UUID {
	out := make([]uuid.UUID, len(l.Notifications))
	for i, n := range l.Notifications {
		out[i] = n.ID
	}
	return out
}

// A person reads and marks only their own notifications, in their active
// org: another's id is 404, the list never shows another's. The admin has
// none; impersonation reads but never marks.
func TestOwnOnly(t *testing.T) {
	f := newFixture(t)
	w := f.w
	now := time.Now()
	mine := f.seed(t, w.StudentA.ID, w.A.Org.ID, now.Add(-time.Minute))
	classmate, _ := f.student(t, w.A.Org.ID, f.class(t, w.A.Org.ID, w.A.Professor.ID), "active", "active")
	theirs := f.seed(t, classmate, w.A.Org.ID, now)
	profA := f.seed(t, w.A.Professor.ID, w.A.Org.ID, now)
	profB := f.seed(t, w.B.Professor.ID, w.B.Org.ID, now)
	// A's professor's row written in B's org: not in A's bell.
	profAInB := f.seed(t, w.A.Professor.ID, w.B.Org.ID, now)

	if got := ids(list(t, f.do("GET", "/app/notifications", w.StudentAC))); !slices.Equal(got, []uuid.UUID{mine}) {
		t.Errorf("student's list %v, want only %v", got, mine)
	}
	if got := ids(list(t, f.do("GET", "/app/notifications", w.ProfA))); !slices.Equal(got, []uuid.UUID{profA}) {
		t.Errorf("professor's list %v, want only %v", got, profA)
	}
	if n := unread(t, f, w.StudentAC); n != 1 {
		t.Errorf("student's unread %d", n)
	}

	// Someone else's id: 404, and nothing changes.
	authztest.RunIDOR(t, f.h, w.StudentAC, []authztest.IDORCase{
		{Name: "a classmate's", Method: "POST", Path: "/app/notifications/" + theirs.String() + "/read"},
		{Name: "the professor's", Method: "POST", Path: "/app/notifications/" + profA.String() + "/read"},
		{Name: "another org's", Method: "POST", Path: "/app/notifications/" + profB.String() + "/read"},
		{Name: "unknown", Method: "POST", Path: "/app/notifications/" + uuid.NewString() + "/read"},
		{Name: "not an id", Method: "POST", Path: "/app/notifications/x/read"},
	})
	authztest.RunIDOR(t, f.h, w.ProfA, []authztest.IDORCase{
		{Name: "own row of another org", Method: "POST", Path: "/app/notifications/" + profAInB.String() + "/read"},
		{Name: "a student's", Method: "POST", Path: "/app/notifications/" + mine.String() + "/read"},
	})
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE read_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d marked by refused requests", n)
	}

	// Own: marked once; a second time is 0; the other tabs are told once.
	for i, want := range []string{`{"marked":1}`, `{"marked":0}`} {
		rec := f.do("POST", "/app/notifications/"+mine.String()+"/read", w.StudentAC)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
			t.Errorf("read #%d: %d %s", i, rec.Code, rec.Body)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "user:"+w.StudentA.ID.String(), notify.Read); n != 1 {
		t.Errorf("%d notification.read events", n)
	}
	if n := unread(t, f, w.StudentAC); n != 0 {
		t.Errorf("unread after read: %d", n)
	}
	l := list(t, f.do("GET", "/app/notifications", w.StudentAC))
	if len(l.Notifications) != 1 || l.Notifications[0].ReadAt == nil || l.Notifications[0].Kind != "join.approved" ||
		string(l.Notifications[0].Payload) != `{"class_title":"L3"}` {
		t.Errorf("after read: %+v", l)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE read_at IS NOT NULL`); n != 1 {
		t.Errorf("%d rows read, want only the student's", n)
	}

	// The platform admin: no notifications, nothing to mark.
	if l := list(t, f.do("GET", "/app/notifications", w.AdminC)); len(l.Notifications) != 0 || l.Next != "" {
		t.Errorf("admin list: %+v", l)
	}
	if n := unread(t, f, w.AdminC); n != 0 {
		t.Errorf("admin unread %d", n)
	}
	if rec := f.do("POST", "/app/notifications/"+profA.String()+"/read", w.AdminC); rec.Code != http.StatusNotFound {
		t.Errorf("admin read: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/notifications/read-all", w.AdminC); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"marked":0}` {
		t.Errorf("admin read-all: %d %s", rec.Code, rec.Body)
	}

	// Impersonating A's professor: their bell is readable, never marked.
	if got := ids(list(t, f.do("GET", "/app/notifications", w.ImpersonatingA))); !slices.Equal(got, []uuid.UUID{profA}) {
		t.Errorf("impersonation list %v", got)
	}
	if n := unread(t, f, w.ImpersonatingA); n != 1 {
		t.Errorf("impersonation unread %d", n)
	}
	for _, p := range []string{"/app/notifications/" + profA.String() + "/read", "/app/notifications/read-all"} {
		if rec := f.do("POST", p, w.ImpersonatingA); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "read_only_impersonation") {
			t.Errorf("impersonation %s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND read_at IS NOT NULL`, w.A.Professor.ID); n != 0 {
		t.Errorf("impersonation marked %d", n)
	}
	if rec := f.do("GET", "/app/notifications", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", rec.Code)
	}
}

// Keyset paging newest first, the limits, the capped unread count and
// "mark all read".
func TestListPagingAndCounts(t *testing.T) {
	f := newFixture(t)
	w := f.w
	base := time.Now().Add(-time.Hour)
	var want []uuid.UUID
	for i := range 45 {
		want = append(want, f.seed(t, w.StudentA.ID, w.A.Org.ID, base.Add(time.Duration(i)*time.Second)))
	}
	// Two at the same instant: the id breaks the tie.
	same := base.Add(time.Minute)
	want = append(want, f.seed(t, w.StudentA.ID, w.A.Org.ID, same), f.seed(t, w.StudentA.ID, w.A.Org.ID, same))
	f.seed(t, w.A.Professor.ID, w.A.Org.ID, time.Now())
	slices.Reverse(want)

	var got []uuid.UUID
	cur, pages := "", 0
	for {
		path := "/app/notifications"
		if cur != "" {
			path += "?before=" + cur
		}
		l := list(t, f.do("GET", path, w.StudentAC))
		pages++
		if len(l.Notifications) > notify.PageSize {
			t.Fatalf("page of %d", len(l.Notifications))
		}
		got = append(got, ids(l)...)
		if cur = l.Next; cur == "" {
			break
		}
		if pages > 5 {
			t.Fatal("paging does not end")
		}
	}
	if pages != 3 || !slices.Equal(got, want) {
		t.Errorf("%d pages, order %v, want %v", pages, got, want)
	}
	if l := list(t, f.do("GET", "/app/notifications?limit=50", w.StudentAC)); len(l.Notifications) != 47 || l.Next != "" {
		t.Errorf("limit 50: %d, next %q", len(l.Notifications), l.Next)
	}
	if l := list(t, f.do("GET", "/app/notifications?limit=1", w.StudentAC)); len(l.Notifications) != 1 || l.Next == "" {
		t.Errorf("limit 1: %+v", l)
	}
	for _, q := range []string{"limit=0", "limit=51", "limit=x", "before=bad", "before=" + strings.Repeat("A", 20)} {
		if rec := f.do("GET", "/app/notifications?"+q, w.StudentAC); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}

	if n := unread(t, f, w.StudentAC); n != 47 {
		t.Errorf("unread %d", n)
	}
	if rec := f.do("POST", "/app/notifications/read-all", w.StudentAC); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"marked":47}` {
		t.Fatalf("read-all: %d %s", rec.Code, rec.Body)
	}
	if n := unread(t, f, w.StudentAC); n != 0 {
		t.Errorf("unread after read-all %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND read_at IS NULL`, w.A.Professor.ID); n != 1 {
		t.Errorf("read-all touched the professor's: %d unread left", n)
	}
	if rec := f.do("POST", "/app/notifications/read-all", w.StudentAC); strings.TrimSpace(rec.Body.String()) != `{"marked":0}` {
		t.Errorf("read-all twice: %s", rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "user:"+w.StudentA.ID.String(), notify.Read); n != 1 {
		t.Errorf("%d notification.read events, want 1 (nothing marked the second time)", n)
	}

	// The count stops at 100.
	f.exec(t, `INSERT INTO notifications (id, account_id, org_id, kind) SELECT app_uuid_v7(), $1, $2, 'join.approved' FROM generate_series(1, 130)`, w.StudentA.ID, w.A.Org.ID)
	if n := unread(t, f, w.StudentAC); n != notify.UnreadCap {
		t.Errorf("capped unread %d", n)
	}
}

// inScope runs fn as the request role in the professor's scope of org.
func (f *fixture) inScope(t *testing.T, s db.Scope, fn func(q *dbq.Queries, tx pgx.Tx) error) {
	t.Helper()
	if err := db.InTx(ctx, f.api, s, func(tx pgx.Tx) error { return fn(dbq.New(tx), tx) }); err != nil {
		t.Fatal(err)
	}
}

// The class-wide fan-out reaches the class's active students (of the group
// when given) with an active account, never the actor, pending, removed or
// rejected members, or another class; each recipient's topic gets one
// notification.created.
func TestClassStudentsFanOut(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org := w.A.Org.ID
	class := f.class(t, org, w.A.Professor.ID)
	other := f.class(t, org, w.A.Professor.ID)
	amina, mAmina := f.student(t, org, class, "active", "active")
	bilal, mBilal := f.student(t, org, class, "active", "active")
	chadi, _ := f.student(t, org, class, "active", "active")
	pending, _ := f.student(t, org, class, "pending", "active")
	removed, _ := f.student(t, org, class, "removed", "active")
	deleting, mDeleting := f.student(t, org, class, "active", "pending_deletion")
	elsewhere, _ := f.student(t, org, other, "active", "active")
	td := f.group(t, org, class, mAmina, mBilal, mDeleting)

	payload := map[string]any{"class": class, "class_title": "L3", "title": "Annonce"}
	var all []uuid.UUID
	f.inScope(t, w.A.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		var err error
		// Chadi acted: not told.
		if all, err = notify.ClassStudents(ctx, q, org, class, nil, "announcement.posted", payload, chadi); err != nil {
			return err
		}
		return notify.Tell(ctx, q, all, "announcement.posted")
	})
	want := []uuid.UUID{amina, bilal}
	slices.SortFunc(want, func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) })
	if !slices.Equal(all, want) {
		t.Fatalf("recipients %v, want %v", all, want)
	}
	for name, acc := range map[string]uuid.UUID{"Amina": amina, "Bilal": bilal} {
		if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1 AND class_id = $2 AND kind = 'announcement.posted' AND payload->>'title' = 'Annonce'`, acc, class); n != 1 {
			t.Errorf("%s: %d notifications", name, n)
		}
		if n := f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2 AND payload = '{"kind": "announcement.posted"}'`, "user:"+acc.String(), notify.Created); n != 1 {
			t.Errorf("%s: %d events", name, n)
		}
	}
	for name, acc := range map[string]uuid.UUID{"the actor": chadi, "pending": pending, "removed": removed, "pending deletion": deleting, "another class": elsewhere} {
		if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1`, acc); n != 0 {
			t.Errorf("%s: %d notifications", name, n)
		}
		if n := f.count(t, `SELECT count(*) FROM events WHERE topic = $1`, "user:"+acc.String()); n != 0 {
			t.Errorf("%s: %d events", name, n)
		}
	}

	// The group: Amina and Bilal only (the deleting account is in it, not told).
	var inGroup []uuid.UUID
	f.inScope(t, w.A.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		var err error
		inGroup, err = notify.ClassStudents(ctx, q, org, class, &td, "announcement.posted", payload, uuid.Nil)
		return err
	})
	if !slices.Equal(inGroup, want) {
		t.Errorf("group recipients %v, want %v", inGroup, want)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id = $1`, chadi); n != 0 {
		t.Errorf("Chadi (not in the group) told: %d", n)
	}

	// Accounts: duplicates and the actor dropped; nothing for nobody.
	f.inScope(t, w.A.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		to, err := notify.Accounts(ctx, q, org, &class, []uuid.UUID{amina, amina, chadi, uuid.Nil}, notify.JoinApproved, map[string]any{"class": class}, chadi)
		if err != nil {
			return err
		}
		if !slices.Equal(to, []uuid.UUID{amina}) {
			t.Errorf("Accounts recipients %v", to)
		}
		if to, err = notify.Accounts(ctx, q, org, nil, nil, notify.JoinApproved, nil, uuid.Nil); err != nil || to != nil {
			t.Errorf("no recipients: %v %v", to, err)
		}
		// A payload that is not a small object is refused.
		if _, err := notify.Account(ctx, q, org, nil, amina, notify.JoinApproved, strings.Repeat("x", 10), uuid.Nil); err == nil {
			t.Error("a string payload was written")
		}
		// Too many labels for one payload: refused before the database.
		many := map[string]string{}
		for i := range 8 {
			many[fmt.Sprintf("t%d", i)] = strings.Repeat("é", notify.MaxLabel)
		}
		if _, err := notify.Account(ctx, q, org, nil, amina, notify.JoinApproved, many, uuid.Nil); err == nil {
			t.Error("a payload over the bound was written")
		}
		return nil
	})
}

// A long title full of characters JSON or HTML might escape is cut to
// MaxLabel runes and written as is: it never makes a payload fail the
// table's check (and so never aborts the action that notifies).
func TestPayloadLabels(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org := w.A.Org.ID
	title := strings.Repeat("<&>\"😀ع", 34) // 204 runes
	if n := utf8.RuneCountInString(title); n < 200 {
		t.Fatalf("title of %d runes", n)
	}
	// The worst case the bound allows: labels of 4-byte runes up to it.
	big := map[string]string{"class_title": strings.Repeat("😀", 300), "item_title": strings.Repeat("😀", 300), "x": "<&"}
	f.inScope(t, w.A.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		if _, err := notify.Account(ctx, q, org, nil, w.StudentA.ID, notify.JoinApproved, map[string]any{"class": uuid.New(), "class_title": title, "n": 3}, uuid.Nil); err != nil {
			return err
		}
		_, err := notify.Account(ctx, q, org, nil, w.StudentA.ID, notify.JoinRejected, big, uuid.Nil)
		return err
	})
	var got string
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT payload->>'class_title', (payload->>'n')::int FROM notifications WHERE kind = 'join.approved'`).Scan(&got, &n); err != nil {
		t.Fatal(err)
	}
	if got != string([]rune(title)[:notify.MaxLabel]) || n != 3 {
		t.Errorf("stored title %q (%d runes), n %d", got, utf8.RuneCountInString(got), n)
	}
	if c := f.count(t, `SELECT count(*) FROM notifications WHERE kind = 'join.rejected' AND payload->>'x' = '<&' AND char_length(payload->>'item_title') = $1`, notify.MaxLabel); c != 1 {
		t.Errorf("the large payload: %d", c)
	}
	// The API returns the same label (JSON may escape it; it decodes back).
	found := false
	for _, x := range list(t, f.do("GET", "/app/notifications", w.StudentAC)).Notifications {
		var p map[string]any
		if err := json.Unmarshal(x.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if x.Kind == notify.JoinApproved {
			found = p["class_title"] == got
		}
	}
	if !found {
		t.Error("the listed title differs from the stored one")
	}
}

// 300 students are notified in one statement, their emails (announcements,
// turned on here for them and the class: off by default since M7-T01d3,
// T01d4) in two more (who wants it with the class's switch, the jobs), and their
// events in a fixed number more; the topics' NOTIFY falls back to "*" (over 7900 bytes).
func TestFanOut300(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org := w.A.Org.ID
	class := f.class(t, org, w.A.Professor.ID)
	f.exec(t, `WITH s AS (SELECT gen_random_uuid() AS acc, gen_random_uuid() AS m FROM generate_series(1, 300)),
		a AS (INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT acc, 'student', $1, acc::text || '@big.test', 'S' FROM s)
		INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT m, $1, $2, acc, 'active' FROM s`, org, class)
	f.exec(t, `INSERT INTO notification_prefs (account_id, category, email)
		SELECT account_id, 'announcements', true FROM class_members WHERE class_id = $1`, class)
	notifytest.ClassEmail(t, f.owner, class, true, notify.CatAnnouncements)
	counted, counter := testdb.Counting(t, f.api)
	var to []uuid.UUID
	if err := db.InTx(ctx, counted, w.A.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		before := counter.Count()
		var err error
		if to, err = notify.ClassStudents(ctx, q, org, class, nil, "announcement.posted", map[string]any{"class": class}, w.A.Professor.ID); err != nil {
			return err
		}
		if n := counter.Count() - before; n != 3 {
			t.Errorf("the fan-out and its emails took %d statements", n)
		}
		before = counter.Count()
		if err := notify.Tell(ctx, q, to, "announcement.posted"); err != nil {
			return err
		}
		// Two for the events, one for the push job (none queued: no device).
		if n := counter.Count() - before; n > 3 {
			t.Errorf("the events took %d statements", n)
		}
		var topics string
		if err := tx.QueryRow(ctx, `SELECT current_setting('app.event_topics')`).Scan(&topics); err != nil {
			return err
		}
		if len(topics) <= 7900 {
			t.Errorf("topics list of %d bytes: the * fallback is not exercised", len(topics))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(to) != 300 {
		t.Fatalf("%d recipients", len(to))
	}
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE payload->>'template' = 'notification'`); n != 300 {
		t.Errorf("%d emails", n)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE class_id = $1`, class); n != 300 {
		t.Errorf("%d notifications", n)
	}
	if n := f.count(t, `SELECT count(DISTINCT topic) FROM events WHERE type = $1`, notify.Created); n != 300 {
		t.Errorf("%d topics told", n)
	}
	// The ids are UUIDv7 made by the database: version 7, distinct.
	if n := f.count(t, `SELECT count(DISTINCT id) FROM notifications WHERE class_id = $1 AND substr(id::text, 15, 1) = '7'`, class); n != 300 {
		t.Errorf("%d v7 ids", n)
	}
}

// Notifications older than 90 days go; younger ones stay, whatever the
// caller's clock asks of the definer.
func TestPrune(t *testing.T) {
	f := newFixture(t)
	w := f.w
	now := time.Now()
	old := f.seed(t, w.StudentA.ID, w.A.Org.ID, now.Add(-91*24*time.Hour))
	oldB := f.seed(t, w.B.Professor.ID, w.B.Org.ID, now.Add(-100*24*time.Hour))
	young := f.seed(t, w.StudentA.ID, w.A.Org.ID, now.Add(-89*24*time.Hour))
	// The request role cannot delete anything itself.
	err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: w.StudentA.ID, Role: db.RoleStudent}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM notifications WHERE id = $1`, young)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("delete as the request role: %v", err)
	}
	// A clock in the future does not prune what is younger than 90 days.
	if err := f.svc.WithClock(func() time.Time { return now.Add(365 * 24 * time.Hour) }).Prune(ctx); err != nil {
		t.Fatal(err)
	}
	left := map[uuid.UUID]bool{}
	rows, err := f.owner.Query(ctx, `SELECT id FROM notifications`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range got {
		left[id] = true
	}
	if left[old] || left[oldB] || !left[young] || len(left) != 1 {
		t.Errorf("after prune: %v (old %v, oldB %v, young %v)", got, old, oldB, young)
	}
	// Bounded batches: more than one batch goes in one run.
	f.exec(t, `INSERT INTO notifications (id, account_id, org_id, kind, created_at) SELECT app_uuid_v7(), $1, $2, 'join.approved', now() - interval '120 days' FROM generate_series(1, 12000)`, w.StudentA.ID, w.A.Org.ID)
	if err := f.svc.WithClock(time.Now).Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications`); n != 1 {
		t.Errorf("%d left after a 12000-row prune", n)
	}
}

// RLS: a person sees and marks only their own rows; a service writes for
// others only in the scoped org.
func TestNotificationsRLS(t *testing.T) {
	f := newFixture(t)
	w := f.w
	mine := f.seed(t, w.StudentA.ID, w.A.Org.ID, time.Now())
	student := db.Scope{OrgID: w.A.Org.ID, AccountID: w.StudentA.ID, Role: db.RoleStudent}
	visible := func(s db.Scope) int {
		var n int
		f.inScope(t, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&n)
		})
		return n
	}
	if visible(student) != 1 || visible(w.A.Scope()) != 0 || visible(db.Scope{}) != 0 ||
		visible(db.Scope{OrgID: w.B.Org.ID, AccountID: w.StudentA.ID, Role: db.RoleStudent}) != 0 {
		t.Error("a notification is visible beyond its account in its org")
	}
	f.inScope(t, w.A.Scope(), func(_ *dbq.Queries, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE notifications SET read_at = now() WHERE id = $1`, mine)
		if err == nil && tag.RowsAffected() != 0 {
			t.Error("the professor marked a student's notification")
		}
		return err
	})
	// Only read_at can change.
	err := db.InTx(ctx, f.api, student, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE notifications SET kind = 'x.y' WHERE id = $1`, mine)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("update of kind: %v", err)
	}
	// The request role writes neither created_at nor read_at (defaults only).
	for _, col := range []string{"created_at", "read_at"} {
		err := db.InTx(ctx, f.api, w.A.Scope(), func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO notifications (id, account_id, org_id, kind, `+col+`) VALUES ($1, $2, $3, 'join.approved', now() - interval '100 days')`,
				db.NewID(), w.StudentA.ID, w.A.Org.ID)
			return err
		})
		if !testdb.IsPermissionDenied(err) {
			t.Errorf("insert with %s: %v", col, err)
		}
	}
	// A write for another org is refused; in the scoped org, for anyone.
	err = db.InTx(ctx, f.api, w.A.Scope(), func(tx pgx.Tx) error {
		_, err := notify.Account(ctx, dbq.New(tx), w.B.Org.ID, nil, w.B.Professor.ID, notify.JoinRequested, nil, uuid.Nil)
		return err
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("insert into another org: %v", err)
	}
	f.inScope(t, w.A.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		_, err := notify.Account(ctx, q, w.A.Org.ID, nil, w.StudentA.ID, notify.JoinApproved, nil, uuid.Nil)
		return err
	})
	if n := visible(student); n != 2 {
		t.Errorf("student sees %d", n)
	}
}
