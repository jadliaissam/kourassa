package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	// api is the application role's pool (the plan test, UX10-T01s).
	api *pgxpool.Pool
	w   *authztest.World
	svc *labs.Service
	// att is the attendance service (filesFixture only): a session's close
	// closes its live labs (M4-T03).
	att *attendance.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	svc := labs.New(api)
	reg := authz.NewRegistry(mux, authn)
	svc.Routes(reg)
	svc.StudentRoutes(reg)
	svc.SubmissionRoutes(reg)
	svc.FeedbackRoutes(reg)
	// The gradebook (M4-T07: a lab's grade is one of its columns).
	grading.New(api).Routes(reg)
	// The progress grid's channel (M4-T04).
	hub := realtime.New(api, authn, nil, realtime.Options{})
	svc.Socket(hub)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hub.Shutdown(ctx)
	})
	if _, err := owner.Exec(context.Background(), `UPDATE orgs SET timezone = 'Africa/Casablanca'`); err != nil {
		t.Fatal(err)
	}
	return fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), svc: svc}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func lab(t *testing.T, rec *httptest.ResponseRecorder) labs.Lab {
	t.Helper()
	var v struct{ Lab labs.Lab }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Lab
}

// class makes a class of org A's professor, with a planned session, an
// open one and a closed one; it returns the class and the sessions.
func (f fixture) class(t *testing.T, code string) (class, planned, open, closed uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	// One year and semester per org, shared by the classes.
	var semID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&semID); err != nil {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		semID = sem.ID
	}
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "BD", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: semID, OwnerID: prof,
		Title: "L3", JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	session := func(status string) uuid.UUID {
		id := db.NewID()
		now := time.Now()
		switch status {
		case "planned":
			f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
				VALUES ($1, $2, $3, 'planned', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, id, org, cl.ID, now.Add(time.Hour), now.Add(3*time.Hour), prof)
		case "open":
			f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
				VALUES ($1, $2, $3, 'open', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, id, org, cl.ID, now.Add(-time.Hour), now.Add(time.Hour), prof)
		default:
			f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, closed_at, late_after_minutes, secret, created_by)
				VALUES ($1, $2, $3, 'closed', $4, $5, $5, 10, decode(repeat('ab', 32), 'hex'), $6)`, id, org, cl.ID, now.Add(-3*time.Hour), now.Add(-time.Hour), prof)
		}
		return id
	}
	return cl.ID, session("planned"), session("open"), session("closed")
}

// colleague signs in another professor of org A (a member, no class of
// their own here) and returns their cookie.
func (f fixture) colleague(t *testing.T) *http.Cookie {
	t.Helper()
	id, token := uuid.New(), "colleague-session-token-"+uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, id, id.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.w.A.Org.ID, id)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, id, token, f.w.A.Org.ID)
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

func (f fixture) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1 AND org_id IS NOT NULL`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLabAuthoring (M4-T01a acceptance): a live lab without a session and
// a normal lab with one are refused, by the API and by the database's
// CHECK; a lab is written, given exercises (added, changed, reordered,
// deleted while a draft), opened and closed; a closed lab is locked; a
// draft is deleted with its exercises; audited.
func TestLabAuthoring(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, planned, open, closed := f.class(t, "LBABCDEF")
	other, otherPlanned, _, _ := f.class(t, "LBABCDEG")
	_ = other
	base := "/app/classes/" + class.String() + "/labs"

	// Kinds and sessions.
	for name, tc := range map[string]struct {
		body, code string
		status     int
	}{
		"live without a session":     {`{"title":"TP1","kind":"live"}`, "session_required", 400},
		"live with another class's":  {fmt.Sprintf(`{"title":"TP1","kind":"live","session_id":%q}`, otherPlanned), "invalid_session", 400},
		"live with a closed session": {fmt.Sprintf(`{"title":"TP1","kind":"live","session_id":%q}`, closed), "session_closed", 409},
		"normal with a session":      {fmt.Sprintf(`{"title":"TP1","kind":"normal","session_id":%q}`, planned), "invalid_session", 400},
		"another kind":               {`{"title":"TP1","kind":"exam"}`, "invalid_kind", 400},
		"no title":                   {`{"title":" ","kind":"normal"}`, "invalid_title", 400},
	} {
		if rec := f.do("POST", base, tc.body, w.ProfA); rec.Code != tc.status || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The database refuses them too.
	for name, q := range map[string]string{
		"live without a session": `INSERT INTO labs (id, org_id, class_id, kind, title) VALUES (gen_random_uuid(), $1, $2, 'live', 'x')`,
		"normal with a session":  `INSERT INTO labs (id, org_id, class_id, kind, title, session_id) VALUES (gen_random_uuid(), $1, $2, 'normal', 'x', '` + planned.String() + `')`,
		"a live lab with dates":  `INSERT INTO labs (id, org_id, class_id, kind, title, session_id, opens_at) VALUES (gen_random_uuid(), $1, $2, 'live', 'x', '` + planned.String() + `', now())`,
	} {
		if _, err := f.owner.Exec(context.Background(), q, w.A.Org.ID, class); err == nil {
			t.Errorf("the database took %s", name)
		}
	}

	// A live lab on the planned session; a normal lab.
	rec := f.do("POST", base, fmt.Sprintf(`{"title":"TP Jointures","kind":"live","session_id":%q}`, planned), w.ProfA)
	live := lab(t, rec)
	if rec.Code != http.StatusCreated || live.Kind != "live" || live.State != "draft" || live.SessionID == nil || *live.SessionID != planned || live.SessionStatus == nil || *live.SessionStatus != "planned" {
		t.Fatalf("live: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("POST", base, `{"title":"TP Index","kind":"normal"}`, w.ProfA)
	normal := lab(t, rec)
	if rec.Code != http.StatusCreated || normal.Kind != "normal" || normal.SessionID != nil {
		t.Fatalf("normal: %d %s", rec.Code, rec.Body)
	}
	one := base + "/" + normal.ID.String()

	// The normal lab's text and dates, on the org's wall clock (the offset
	// from the runtime's zone data: Morocco's differs between versions).
	casa, err := time.LoadLocation("Africa/Casablanca")
	if err != nil {
		t.Fatal(err)
	}
	// Dates relative to today: the lab opens below, so its due date must stay ahead.
	y := time.Now().In(casa).AddDate(0, 0, -1)
	opens := time.Date(y.Year(), y.Month(), y.Day(), 8, 0, 0, 0, casa)
	closes := opens.AddDate(0, 0, 30).Add(10 * time.Hour)
	rec = f.do("PUT", one, fmt.Sprintf(`{"title":"TP Index B-arbre","body_md":"# Consignes\n\nCréez un index.","opens_at":%q,"closes_at":%q}`, opens.Format("2006-01-02T15:04"), closes.Format("2006-01-02T15:04")), w.ProfA)
	got := lab(t, rec)
	if rec.Code != http.StatusOK || got.Title != "TP Index B-arbre" || got.BodyMD == "" || got.OpensAt == nil || !got.OpensAt.Equal(opens) || got.ClosesAt == nil {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	for name, body := range map[string]string{
		"due before the opening": `{"title":"T","body_md":"","opens_at":"2026-12-08T08:00","closes_at":"2026-12-01T08:00"}`,
		"a bad date":             `{"title":"T","body_md":"","opens_at":"tomorrow","closes_at":""}`,
	} {
		if rec := f.do("PUT", one, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_dates" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// The live lab: no dates; its session moves while a draft, to an open one.
	liveOne := base + "/" + live.ID.String()
	if rec := f.do("PUT", liveOne, `{"title":"TP Jointures","body_md":"","opens_at":"2026-12-01T08:00"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_dates" {
		t.Errorf("a live lab's dates: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", liveOne, fmt.Sprintf(`{"title":"TP Jointures","body_md":"","session_id":%q}`, open), w.ProfA); rec.Code != http.StatusOK || *lab(t, rec).SessionID != open {
		t.Errorf("move the session: %d %s", rec.Code, rec.Body)
	}

	// Exercises: three added, one changed, reordered, one deleted (the gap closes).
	ids := []uuid.UUID{}
	for _, title := range []string{"Exercice 1", "Exercice 2", "Exercice 3"} {
		rec := f.do("POST", one+"/exercises", fmt.Sprintf(`{"title":%q,"body_md":"Écrivez la requête."}`, title), w.ProfA)
		l := lab(t, rec)
		if rec.Code != http.StatusCreated {
			t.Fatalf("exercise: %d %s", rec.Code, rec.Body)
		}
		ids = append(ids, l.Items[len(l.Items)-1].ID)
	}
	if rec := f.do("PUT", one+"/exercises/"+ids[0].String(), `{"title":"Exercice 1 bis","body_md":"SELECT …"}`, w.ProfA); rec.Code != http.StatusOK || lab(t, rec).Items[0].Title != "Exercice 1 bis" {
		t.Errorf("change: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", one+"/exercises/order", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, ids[2], ids[0], ids[1]), w.ProfA)
	if l := lab(t, rec); rec.Code != http.StatusOK || l.Items[0].ID != ids[2] || l.Items[1].ID != ids[0] || l.Items[2].ID != ids[1] || l.Items[2].Position != 2 {
		t.Errorf("order: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", one+"/exercises/order", fmt.Sprintf(`{"ids":[%q,%q]}`, ids[2], ids[0]), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_order" {
		t.Errorf("a partial order: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("DELETE", one+"/exercises/"+ids[0].String(), "", w.ProfA)
	if l := lab(t, rec); rec.Code != http.StatusOK || len(l.Items) != 2 || l.Items[0].Position != 0 || l.Items[1].Position != 1 {
		t.Errorf("delete an exercise: %d %s", rec.Code, rec.Body)
	}

	// Open, then the open lab keeps its exercises (no delete), takes new ones; close.
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "invalid_state" {
		t.Errorf("close a draft: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK || lab(t, rec).State != "open" {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("open again: %d", rec.Code)
	}
	if rec := f.do("DELETE", one+"/exercises/"+ids[1].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_open" {
		t.Errorf("delete an exercise of an open lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_open" {
		t.Errorf("delete an open lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/exercises", `{"title":"Bonus","body_md":""}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("an exercise on an open lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusOK || lab(t, rec).State != "closed" {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	for name, r := range map[string][2]string{
		"update":   {"PUT", `{"title":"x","body_md":""}`},
		"exercise": {"POST", `{"title":"x","body_md":""}`},
	} {
		path := one
		if name == "exercise" {
			path = one + "/exercises"
		}
		if rec := f.do(r[0], path, r[1], w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
			t.Errorf("a closed lab's %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("reopen a closed lab: %d", rec.Code)
	}

	// A live lab whose session closed does not open.
	f.exec(t, `UPDATE attendance_sessions SET status = 'closed', closed_at = now(), ends_at = now() WHERE id = $1`, open)
	if rec := f.do("POST", liveOne+"/open", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_closed" {
		t.Errorf("open a live lab of a closed session: %d %s", rec.Code, rec.Body)
	}

	// The list: newest first, with the counts.
	var list struct{ Labs []labs.Summary }
	_ = json.Unmarshal(f.do("GET", base, "", w.ProfA).Body.Bytes(), &list)
	if len(list.Labs) != 2 || list.Labs[0].ID != normal.ID || list.Labs[0].Exercises != 3 || list.Labs[1].ID != live.ID {
		t.Errorf("list: %+v", list.Labs)
	}

	// A draft is deleted with its exercises.
	if rec := f.do("POST", liveOne+"/exercises", `{"title":"E","body_md":""}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("exercise: %d", rec.Code)
	}
	if rec := f.do("DELETE", liveOne, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete a draft: %d %s", rec.Code, rec.Body)
	}
	var n int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM lab_exercises WHERE lab_id = $1`, live.ID).Scan(&n)
	if n != 0 {
		t.Errorf("%d exercises left", n)
	}
	for action, want := range map[string]int{"lab.created": 2, "lab.updated": 2, "lab.opened": 1, "lab.closed": 1, "lab.deleted": 1,
		"lab.exercise_created": 5, "lab.exercise_updated": 1, "lab.exercise_deleted": 1, "lab.exercises_reordered": 1} {
		if got := f.audits(t, action); got != want {
			t.Errorf("%s: %d audits, want %d", action, got, want)
		}
	}
}

// TestLabAccess: another professor's class 404 (the same org or another,
// reads and writes), a lab under another of the owner's classes 404;
// students and the admin 403; an impersonation reads and is refused writes;
// an archived class is read, not written.
func TestLabAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, planned, _, _ := f.class(t, "LBACCESS")
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, fmt.Sprintf(`{"title":"TP","kind":"live","session_id":%q}`, planned), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	one := base + "/" + lab(t, rec).ID.String()
	for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB} {
		for _, path := range []string{base, one} {
			if rec := f.do("GET", path, "", c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d", name, path, rec.Code)
			}
		}
	}
	for name, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
		if rec := f.do("GET", base, "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// A colleague in the same org: 404 on reads and writes, as for any
	// professor not owning the class.
	colleague := f.colleague(t)
	for _, r := range [][3]string{{"GET", base, ""}, {"GET", one, ""}, {"PUT", one, `{"title":"x","body_md":""}`}, {"POST", one + "/open", ""}, {"POST", one + "/exercises", `{"title":"x","body_md":""}`}, {"DELETE", one, ""}} {
		if rec := f.do(r[0], r[1], r[2], colleague); rec.Code != http.StatusNotFound {
			t.Errorf("a colleague %s %s: %d %s", r[0], r[1], rec.Code, rec.Body)
		}
	}
	// The lab under another class of the same professor: 404.
	otherClass, _, _, _ := f.class(t, "LBACCESZ")
	if rec := f.do("GET", "/app/classes/"+otherClass.String()+"/labs/"+lab(t, f.do("GET", one, "", w.ProfA)).ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("the lab under another class: %d", rec.Code)
	}
	if rec := f.do("GET", one, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation reads: %d", rec.Code)
	}
	if rec := f.do("POST", base, `{"title":"x","kind":"normal"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation writes: %d", rec.Code)
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("GET", one, "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("an archived class's lab: %d", rec.Code)
	}
	if rec := f.do("POST", base, `{"title":"x","kind":"normal"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("a lab in an archived class: %d %s", rec.Code, rec.Body)
	}
}

// TestLabPastDue (M4-T02a review): a draft whose due date has passed does
// not open; an open lab's due date does not move into the past (the
// sweeper would close it at once, for good).
func TestLabPastDue(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBPASTDU")
	base := "/app/classes/" + class.String() + "/labs"
	past := lab(t, f.do("POST", base, `{"title":"Échu","kind":"normal"}`, w.ProfA))
	f.exec(t, `UPDATE labs SET closes_at = now() - interval '1 hour' WHERE id = $1`, past.ID)
	if rec := f.do("POST", base+"/"+past.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_past_due" {
		t.Errorf("open past its due date: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE labs SET closes_at = now() + interval '1 day' WHERE id = $1`, past.ID)
	if rec := f.do("POST", base+"/"+past.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+past.ID.String(), `{"title":"Échu","body_md":"","opens_at":"","closes_at":"2020-01-01T08:00"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_past_due" {
		t.Errorf("an open lab's due date in the past: %d %s", rec.Code, rec.Body)
	}

}
