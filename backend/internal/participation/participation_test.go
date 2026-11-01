package participation_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/participation"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	world *authztest.World
	authn *auth.Service
	class uuid.UUID
	sem   uuid.UUID
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	classes.New(api).Routes(reg)
	courses.New(api).Routes(reg)
	attendance.New(api, attendance.Config{BaseURL: "https://kourassa.test"}).Routes(reg)
	participation.New(api).Routes(reg)
	w := authztest.NewWorld(t, authn, owner)
	f := fixture{h: mux, owner: owner, world: w, authn: authn}
	ctx := context.Background()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: w.A.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: w.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f.sem = sem.ID
	f.class = f.newClass(t, w.ProfA)
	return f
}

// newClass creates a class of the professor of c (in org A).
func (f fixture) newClass(t *testing.T, c *http.Cookie) uuid.UUID {
	t.Helper()
	course := decode[struct{ Course struct{ ID uuid.UUID } }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, c)).Course.ID
	return decode[struct{ Class struct{ ID uuid.UUID } }](t, f.do("POST", "/app/classes", fmt.Sprintf(`{"title":"L3","course_id":%q,"semester_id":%q}`, course, f.sem), c)).Class.ID
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// student adds a signed-in student of org A to the class.
func (f fixture) student(t *testing.T, status string) (*http.Cookie, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &f.world.A.Org.ID, Email: uuid.NewString() + "@test", DisplayName: "Amina Benali"})
	if err != nil {
		t.Fatal(err)
	}
	m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: f.world.A.Org.ID, ClassID: f.class, AccountID: acct.ID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}, m.ID
}

func (f fixture) path(rest string) string {
	return "/app/classes/" + f.class.String() + "/participation" + rest
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type markResp struct {
	Mark participation.Mark `json:"mark"`
}

func TestMarksJourney(t *testing.T) {
	f := newFixture(t)
	w := f.world
	_, member := f.student(t, "active")
	_, pending := f.student(t, "pending")
	sess := decode[struct{ Session struct{ ID uuid.UUID } }](t, f.do("POST", "/app/classes/"+f.class.String()+"/attendance/sessions", `{}`, w.ProfA)).Session.ID
	planned := decode[struct{ Session struct{ ID uuid.UUID } }](t, f.do("POST", "/app/classes/"+f.class.String()+"/attendance/sessions",
		`{"planned_for":"`+time.Now().Add(72*time.Hour).UTC().Format("2006-01-02T15:04")+`"}`, w.ProfA)).Session.ID

	// From the live roster (with the session), a tag and a note.
	rec := f.do("POST", f.path(""), fmt.Sprintf(`{"member_id":%q,"value":1,"tag":"answer","note":"  bonne démo  ","session_id":%q}`, member, sess), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	plus := decode[markResp](t, rec).Mark
	if plus.Value != 1 || *plus.Tag != "answer" || *plus.Note != "bonne démo" || *plus.SessionID != sess {
		t.Errorf("mark: %+v", plus)
	}
	// From the student's page (no session), no tag.
	minus := decode[markResp](t, f.do("POST", f.path(""), fmt.Sprintf(`{"member_id":%q,"value":-1}`, member), w.ProfA)).Mark
	if minus.SessionID != nil || minus.Tag != nil || minus.Note != nil {
		t.Errorf("bare mark: %+v", minus)
	}
	if n := f.audits(t, "participation.mark_added"); n != 2 {
		t.Errorf("added audits: %d", n)
	}

	list := decode[struct {
		Marks []participation.Mark
		Next  string
	}](t, f.do("GET", f.path("?member_id="+member.String()), "", w.ProfA))
	if len(list.Marks) != 2 || list.Marks[0].ID != minus.ID || list.Next != "" {
		t.Errorf("list: %+v", list)
	}
	totals := decode[struct{ Totals []participation.Total }](t, f.do("GET", f.path("/totals"), "", w.ProfA)).Totals
	if len(totals) != 1 || totals[0].Plus != 1 || totals[0].Minus != 1 {
		t.Errorf("totals: %+v", totals)
	}

	// Undo removes the row (and is audited); again is not found.
	if rec := f.do("DELETE", f.path("/"+minus.ID.String()), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("undo: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM participation_marks WHERE id = $1`, minus.ID).Scan(&n); err != nil || n != 0 {
		t.Errorf("the undone row is still there: %d %v", n, err)
	}
	if rec := f.do("DELETE", f.path("/"+minus.ID.String()), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("undo again: %d", rec.Code)
	}
	if n := f.audits(t, "participation.mark_deleted"); n != 1 {
		t.Errorf("deleted audits: %d", n)
	}

	// Validation.
	for name, tc := range map[string]struct{ body, code string }{
		"value":                 {fmt.Sprintf(`{"member_id":%q,"value":2}`, member), "invalid_value"},
		"plus with a minus tag": {fmt.Sprintf(`{"member_id":%q,"value":1,"tag":"phone"}`, member), "invalid_tag"},
		"unknown tag":           {fmt.Sprintf(`{"member_id":%q,"value":-1,"tag":"x"}`, member), "invalid_tag"},
		"long note":             {fmt.Sprintf(`{"member_id":%q,"value":1,"note":%q}`, member, strings.Repeat("é", 201)), "invalid_note"},
		"pending":               {fmt.Sprintf(`{"member_id":%q,"value":1}`, pending), "invalid_member"},
		"unknown":               {fmt.Sprintf(`{"member_id":%q,"value":1}`, uuid.New()), "invalid_member"},
		"other session":         {fmt.Sprintf(`{"member_id":%q,"value":1,"session_id":%q}`, member, uuid.New()), "invalid_session"},
		"planned":               {fmt.Sprintf(`{"member_id":%q,"value":1,"session_id":%q}`, member, planned), "invalid_session"},
		"nul in note":           {fmt.Sprintf(`{"member_id":%q,"value":1,"note":"a\u0000b"}`, member), "invalid_note"},
	} {
		if rec := f.do("POST", f.path(""), tc.body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The database keeps a tag with its sign too.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, created_by)
		VALUES ($1, $2, $3, $4, -1, 'answer', $5)`, uuid.New(), w.A.Org.ID, f.class, member, w.A.Professor.ID); err == nil {
		t.Error("a minus mark with a plus tag was stored")
	}
	// A note of exactly 200 characters is fine.
	if rec := f.do("POST", f.path(""), fmt.Sprintf(`{"member_id":%q,"value":1,"note":%q}`, member, strings.Repeat("é", 200)), w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("200-character note: %d %s", rec.Code, rec.Body)
	}
}

// TestStudentsNeverSeeMarks (M1-T16 acceptance): the marks' routes refuse a
// student, and no student endpoint carries them.
func TestStudentsNeverSeeMarks(t *testing.T) {
	f := newFixture(t)
	w := f.world
	st, member := f.student(t, "active")
	f.do("POST", "/app/classes/"+f.class.String()+"/attendance/sessions", `{}`, w.ProfA)
	note := "secret-note-" + uuid.NewString()[:8]
	mark := decode[markResp](t, f.do("POST", f.path(""), fmt.Sprintf(`{"member_id":%q,"value":-1,"tag":"phone","note":%q}`, member, note), w.ProfA)).Mark

	for _, r := range []struct{ method, path string }{
		{"GET", f.path("?member_id=" + member.String())},
		{"GET", f.path("/totals")},
		{"POST", f.path("")},
		{"DELETE", f.path("/" + mark.ID.String())},
	} {
		if rec := f.do(r.method, r.path, fmt.Sprintf(`{"member_id":%q,"value":1}`, member), st); rec.Code != http.StatusForbidden {
			t.Errorf("student %s %s: %d", r.method, r.path, rec.Code)
		}
	}
	for _, p := range []string{"/app/me/classes", "/app/me/classes/" + f.class.String(), "/app/me/classes/" + f.class.String() + "/attendance"} {
		rec := f.do("GET", p, "", st)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || strings.Contains(body, note) || strings.Contains(body, mark.ID.String()) ||
			strings.Contains(body, "participation") || strings.Contains(body, `"phone"`) {
			t.Errorf("student %s: %d %s", p, rec.Code, body)
		}
	}
}

// TestMarksAccess: another org's professor, another professor of the same
// org and their class, the admin, and an impersonation (reads, no writes).
func TestMarksAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	_, member := f.student(t, "active")
	mark := decode[markResp](t, f.do("POST", f.path(""), fmt.Sprintf(`{"member_id":%q,"value":1}`, member), w.ProfA)).Mark
	body := fmt.Sprintf(`{"member_id":%q,"value":1}`, member)
	for name, c := range map[string]*http.Cookie{"other org": w.ProfB} {
		for _, r := range []struct{ method, path string }{
			{"GET", f.path("/totals")}, {"POST", f.path("")}, {"DELETE", f.path("/" + mark.ID.String())},
		} {
			if rec := f.do(r.method, r.path, body, c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s %s: %d", name, r.method, r.path, rec.Code)
			}
		}
	}
	// Another professor of org A, with a class of their own.
	ctx := context.Background()
	q := dbq.New(f.owner)
	prof2, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "prof2@part.test", DisplayName: "Prof Two"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: prof2.ID}); err != nil {
		t.Fatal(err)
	}
	s2, _, err := f.authn.StartSession(ctx, prof2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	p2 := &http.Cookie{Name: auth.CookieName, Value: s2.Token}
	class2 := f.newClass(t, p2)
	for _, r := range []struct{ method, path string }{
		{"GET", f.path("/totals")}, {"GET", f.path("?member_id=" + member.String())}, {"POST", f.path("")}, {"DELETE", f.path("/" + mark.ID.String())},
	} {
		if rec := f.do(r.method, r.path, body, p2); rec.Code != http.StatusNotFound {
			t.Errorf("same-org professor %s %s: %d", r.method, r.path, rec.Code)
		}
	}
	// Their own class: A's mark is not found there, and A's student is not theirs.
	other := "/app/classes/" + class2.String() + "/participation"
	if rec := f.do("DELETE", other+"/"+mark.ID.String(), "", p2); rec.Code != http.StatusNotFound {
		t.Errorf("delete through another class: %d", rec.Code)
	}
	if rec := f.do("POST", other, body, p2); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_member" {
		t.Errorf("another class's member: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", f.path("?member_id="+member.String()), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org list: %d", rec.Code)
	}
	if rec := f.do("GET", f.path("/totals"), "", w.AdminC); rec.Code != http.StatusForbidden {
		t.Errorf("admin: %d", rec.Code)
	}
	if rec := f.do("GET", f.path("/totals"), "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation read: %d", rec.Code)
	}
	for _, r := range []struct{ method, path string }{{"POST", f.path("")}, {"DELETE", f.path("/" + mark.ID.String())}} {
		if rec := f.do(r.method, r.path, body, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s: %d %s", r.method, rec.Code, rec.Body)
		}
	}
	// An archived class refuses a mark.
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET archived_at = now() WHERE id = $1`, f.class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", f.path(""), body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}
