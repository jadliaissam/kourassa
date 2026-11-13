package materials_test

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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	w     *authztest.World
	svc   *materials.Service
	now   *time.Time
	authn *auth.Service
	// queries counts the statements the materials service sends.
	queries *testdb.QueryCounter
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	courses.New(api).Routes(reg)
	now := time.Date(2026, 3, 21, 12, 0, 0, 0, time.UTC)
	counted, queries := testdb.Counting(t, api)
	svc := materials.New(counted)
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), now: &now, authn: authn, queries: queries}
	f.svc = svc.WithClock(func() time.Time { return *f.now })
	f.svc.Routes(reg)
	return f
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

// semester makes org A's academic year and its first semester.
func (f fixture) semester(t *testing.T) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: f.w.A.Org.ID, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: f.w.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return sem.ID
}

// classOf makes a class of org A for course in sem, owned by professor A.
func (f fixture) classOf(t *testing.T, course, sem uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	org := f.w.A.Org.ID
	code := strings.ToUpper(strings.NewReplacer("0", "A", "1", "B", "i", "C", "o", "D", "l", "E").Replace(strings.ReplaceAll(uuid.NewString(), "-", "")))[:8]
	c, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course, SemesterID: sem, OwnerID: f.w.A.Professor.ID,
		Title: "L3", JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

// visible asks the database's rule, as a student read would.
func (f fixture) visible(t *testing.T, class, section uuid.UUID) bool {
	t.Helper()
	var v bool
	err := db.InTx(context.Background(), f.api, db.Scope{OrgID: f.w.A.Org.ID, AccountID: f.w.StudentA.ID, Role: db.RoleStudent}, func(tx pgx.Tx) (err error) {
		v, err = dbq.New(tx).SectionVisible(context.Background(), dbq.SectionVisibleParams{ClassID: class, OrgID: f.w.A.Org.ID, SectionID: section, Now: *f.now})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (f fixture) events(t *testing.T, class uuid.UUID, typ string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "class:"+class.String(), typ).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type listResp struct {
	CourseID uuid.UUID        `json:"course_id"`
	Sections []materials.Node `json:"sections"`
}

// TestRelease (M2-T06 acceptance): hidden by default; visible now; a
// chapter needs its section; a date in the org's zone (across the
// 2026-03-22 Casablanca shift) opens at that instant and the sweeper sends
// content.released once; hiding sends content.hidden; another class of the
// same course decides for itself; access and the read-only class.
func TestRelease(t *testing.T) {
	f := newFixture(t)
	w := f.w
	course := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	sec := func(body string) uuid.UUID {
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course.String()+"/sections", body, w.ProfA)).Section.ID
	}
	a, b := sec(`{"title":"Intro"}`), sec(`{"title":"Tris"}`)
	a1 := sec(fmt.Sprintf(`{"title":"Histoire","parent_id":%q}`, a))
	sem := f.semester(t)
	class, other := f.classOf(t, course, sem), f.classOf(t, course, sem)
	base := "/app/classes/" + class.String() + "/materials"
	set := func(section uuid.UUID, body string) *httptest.ResponseRecorder {
		return f.do("PUT", base+"/"+section.String(), body, w.ProfA)
	}

	// Hidden by default.
	l := decode[listResp](t, f.do("GET", base, "", w.ProfA))
	if l.CourseID != course || len(l.Sections) != 2 || l.Sections[0].Release.Mode != "hidden" || l.Sections[0].Visible || len(*l.Sections[0].Chapters) != 1 {
		t.Fatalf("list: %+v", l)
	}
	if f.visible(t, class, a) || f.visible(t, class, a1) {
		t.Fatal("visible by default")
	}
	// The chapter released, its section not: still hidden (the parent rule).
	if rec := set(a1, `{"mode":"visible"}`); rec.Code != http.StatusOK {
		t.Fatalf("release a1: %d %s", rec.Code, rec.Body)
	}
	if f.visible(t, class, a1) {
		t.Error("a chapter is visible while its section is hidden")
	}
	if rec := set(a, `{"mode":"visible"}`); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if !f.visible(t, class, a) || !f.visible(t, class, a1) {
		t.Error("released section and chapter not visible")
	}
	if f.visible(t, other, a) {
		t.Error("another class of the course sees what this one released")
	}
	if n := f.events(t, class, materials.ContentReleased); n != 2 {
		t.Errorf("%d content.released, want 2 (a1 and a, at once)", n)
	}
	// Setting visible again: no new event.
	set(a, `{"mode":"visible"}`)
	if n := f.events(t, class, materials.ContentReleased); n != 2 {
		t.Errorf("visible twice: %d content.released", n)
	}

	// A date in the org's zone: 2026-03-22 10:00 in Casablanca is 09:00Z
	// (after that night's shift to UTC+1).
	rec := set(b, `{"mode":"scheduled","opens_at":"2026-03-22T10:00"}`)
	got := decode[struct{ Release materials.Release }](t, rec).Release
	if rec.Code != http.StatusOK || got.OpensAt == nil || !got.OpensAt.Equal(time.Date(2026, 3, 22, 9, 0, 0, 0, time.UTC)) || got.ReleasedAt != nil {
		t.Fatalf("scheduled: %d %s", rec.Code, rec.Body)
	}
	*f.now = time.Date(2026, 3, 22, 8, 59, 59, 0, time.UTC)
	if f.visible(t, class, b) {
		t.Error("open a second early")
	}
	if err := f.svc.ReleaseDue(context.Background()); err != nil || f.events(t, class, materials.ContentReleased) != 2 {
		t.Errorf("released a second early (%v)", err)
	}
	*f.now = time.Date(2026, 3, 22, 9, 0, 0, 0, time.UTC)
	if !f.visible(t, class, b) {
		t.Error("not open at its time")
	}
	for range 2 { // once, however often the sweeper runs
		if err := f.svc.ReleaseDue(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := f.events(t, class, materials.ContentReleased); n != 3 {
		t.Errorf("%d content.released after the date, want 3", n)
	}
	var released int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = 'class.material_released' AND target_id = $1 AND org_id IS NOT NULL AND actor_id IS NULL`, class).Scan(&released); err != nil || released != 1 {
		t.Errorf("scheduled releases audited: %d %v", released, err)
	}
	// Due but not yet swept, then set visible: the event goes out with the
	// change (the sweeper will skip it), not lost.
	c := sec(`{"title":"Graphes"}`)
	set(c, `{"mode":"scheduled","opens_at":"2026-03-22T11:00"}`) // 10:00Z
	*f.now = time.Date(2026, 3, 22, 10, 0, 30, 0, time.UTC)
	set(c, `{"mode":"visible"}`)
	if err := f.svc.ReleaseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := f.events(t, class, materials.ContentReleased); n != 4 {
		t.Errorf("%d content.released after a due one set visible, want 4", n)
	}
	// A date already past releases at once.
	if r := decode[struct{ Release materials.Release }](t, set(a, `{"mode":"scheduled","opens_at":"2026-03-01T08:00"}`)).Release; r.ReleasedAt == nil {
		t.Errorf("a past date: %+v", r)
	}

	// Hiding the section hides its chapter too, and tells the students.
	set(a, `{"mode":"hidden"}`)
	if f.visible(t, class, a1) || f.events(t, class, materials.ContentHidden) != 1 {
		t.Error("hiding the section")
	}
	for name, body := range map[string]string{"mode": `{"mode":"later"}`, "date": `{"mode":"scheduled","opens_at":"22/03/2026"}`} {
		if rec := set(b, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// Another course's section; access; a read-only class.
	otherCourse := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"BDD","language":"fr"}`, w.ProfA)).Course.ID
	foreign := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+otherCourse.String()+"/sections", `{"title":"X"}`, w.ProfA)).Section.ID
	if rec := set(foreign, `{"mode":"visible"}`); rec.Code != http.StatusNotFound {
		t.Errorf("another course's section: %d", rec.Code)
	}
	for name, req := range map[string]struct {
		c      *http.Cookie
		method string
		code   int
	}{
		"another professor": {w.ProfB, "GET", http.StatusNotFound},
		"a student":         {w.StudentAC, "GET", http.StatusForbidden},
		"an impersonation":  {w.ImpersonatingA, "PUT", http.StatusForbidden},
	} {
		path := base
		if req.method == "PUT" {
			path += "/" + b.String()
		}
		if rec := f.do(req.method, path, `{"mode":"visible"}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := set(b, `{"mode":"hidden"}`); rec.Code != http.StatusConflict {
		t.Errorf("archived class: %d", rec.Code)
	}
	// The section's releasing classes (the delete confirmation).
	rc := decode[struct{ Classes []courses.ReleasingClass }](t, f.do("GET", "/app/courses/"+course.String()+"/sections/"+b.String()+"/releases", "", w.ProfA)).Classes
	if len(rc) != 1 || rc[0].ClassID != class || rc[0].OrgName != w.A.Org.Name {
		t.Errorf("releasing classes: %+v", rc)
	}
}

// TestStudentReader (M2-T07): an active member reads the released sections
// and chapters with their items (no page bodies), one released item with
// its body, and marks items done; hidden content is never listed and its
// items are 404; a non-member and a professor are refused; a read-only class
// reads but refuses "done".
func TestStudentReader(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	course := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	sec := func(body string) uuid.UUID {
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course.String()+"/sections", body, w.ProfA)).Section.ID
	}
	item := func(section uuid.UUID, body string) uuid.UUID {
		return decode[struct{ Item courses.Item }](t, f.do("POST", "/app/courses/"+course.String()+"/sections/"+section.String()+"/items", body, w.ProfA)).Item.ID
	}
	a, b := sec(`{"title":"Intro"}`), sec(`{"title":"Tris"}`)
	a1, a2 := sec(fmt.Sprintf(`{"title":"Histoire","parent_id":%q}`, a)), sec(fmt.Sprintf(`{"title":"Notation","parent_id":%q}`, a))
	page := item(a, `{"kind":"page","title":"Bienvenue","body_md":"# Bienvenue"}`)
	link := item(a1, `{"kind":"link","title":"Wikipédia","url":"https://fr.wikipedia.org"}`)
	hiddenChapterItem := item(a2, `{"kind":"page","title":"Secret A2","body_md":"x"}`)
	hidden := item(b, `{"kind":"page","title":"Secret B","body_md":"pas encore"}`)
	class := f.classOf(t, course, f.semester(t))
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, w.A.Org.ID, class, w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	for _, s := range []uuid.UUID{a, a1} {
		if rec := f.do("PUT", "/app/classes/"+class.String()+"/materials/"+s.String(), `{"mode":"visible"}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
	}
	// Audited (M3-T19d: publishes are on the 2.9 list).
	var released int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'class.material_release' AND target_id = $1 AND org_id = $2`, class, w.A.Org.ID).Scan(&released); err != nil || released != 2 {
		t.Errorf("release audits: %d %v", released, err)
	}
	base := "/app/me/classes/" + class.String()
	list := func() []materials.StudentSection {
		t.Helper()
		rec := f.do("GET", base+"/materials", "", w.StudentAC)
		if rec.Code != http.StatusOK {
			t.Fatalf("materials: %d %s", rec.Code, rec.Body)
		}
		return decode[struct{ Sections []materials.StudentSection }](t, rec).Sections
	}
	got := list()
	if len(got) != 1 || got[0].ID != a || len(got[0].Items) != 1 || got[0].Items[0].ID != page || got[0].Items[0].BodyMD != nil ||
		len(*got[0].Chapters) != 1 || (*got[0].Chapters)[0].ID != a1 || (*got[0].Chapters)[0].Items[0].ID != link {
		t.Fatalf("released outline: %+v", got)
	}
	body := f.do("GET", base+"/materials", "", w.StudentAC).Body.String()
	for _, secret := range []string{"Secret A2", "Secret B", "Tris", "Notation"} {
		if strings.Contains(body, secret) {
			t.Errorf("hidden content listed: %s", secret)
		}
	}
	// One item: released with its body; hidden ones are 404.
	rec := f.do("GET", base+"/items/"+page.String(), "", w.StudentAC)
	if it := decode[struct{ Item materials.StudentItem }](t, rec).Item; rec.Code != http.StatusOK || it.BodyMD == nil || *it.BodyMD != "# Bienvenue" {
		t.Errorf("page: %d %s", rec.Code, rec.Body)
	}
	for name, id := range map[string]uuid.UUID{"a hidden section's": hidden, "a hidden chapter's": hiddenChapterItem, "unknown": uuid.New()} {
		if rec := f.do("GET", base+"/items/"+id.String(), "", w.StudentAC); rec.Code != http.StatusNotFound {
			t.Errorf("%s item: %d", name, rec.Code)
		}
		if rec := f.do("PUT", base+"/items/"+id.String()+"/done", `{"done":true}`, w.StudentAC); rec.Code != http.StatusNotFound {
			t.Errorf("%s item done: %d", name, rec.Code)
		}
	}
	// Done, twice (idempotent), then undone.
	for range 2 {
		if rec := f.do("PUT", base+"/items/"+page.String()+"/done", `{"done":true}`, w.StudentAC); rec.Code != http.StatusOK {
			t.Fatalf("done: %d %s", rec.Code, rec.Body)
		}
	}
	if got := list(); !got[0].Items[0].Done || (*got[0].Chapters)[0].Items[0].Done {
		t.Errorf("done flags: %+v", got)
	}
	f.do("PUT", base+"/items/"+page.String()+"/done", `{"done":false}`, w.StudentAC)
	if got := list(); got[0].Items[0].Done {
		t.Error("undone still done")
	}
	// Access: a professor; a non-member student; the professor's own scope.
	if rec := f.do("GET", base+"/materials", "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("a professor on the student route: %d", rec.Code)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'pending' WHERE class_id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", base+"/materials", "", w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("a pending member: %d", rec.Code)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET status = 'active' WHERE class_id = $1`, class); err != nil {
		t.Fatal(err)
	}
	// A read-only class: reading yes, done no.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", base+"/materials", "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("archived read: %d", rec.Code)
	}
	if rec := f.do("PUT", base+"/items/"+page.String()+"/done", `{"done":true}`, w.StudentAC); rec.Code != http.StatusConflict {
		t.Errorf("archived done: %d %s", rec.Code, rec.Body)
	}
}
