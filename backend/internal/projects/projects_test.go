package projects_test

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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/projects"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h          http.Handler
	owner      *pgxpool.Pool
	api        *pgxpool.Pool
	world      *authztest.World
	authn      *auth.Service
	semA, semB uuid.UUID
	seq        int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)
	projects.New(api).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	return &fixture{
		h:     mux,
		owner: owner,
		api:   api,
		world: w,
		authn: svc,
		semA:  seedSemester(t, owner, w.A.Org.ID),
		semB:  seedSemester(t, owner, w.B.Org.ID),
	}
}

func seedSemester(t *testing.T, owner *pgxpool.Pool, org uuid.UUID) uuid.UUID {
	t.Helper()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(context.Background(), dbq.CreateAcademicYearParams{
		ID: db.NewID(), OrgID: org, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1),
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := q.CreateSemester(context.Background(), dbq.CreateSemesterParams{
		ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	return s.ID
}

func (f *fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f *fixture) student(t *testing.T, org uuid.UUID, name, status, instID string) (uuid.UUID, *http.Cookie) {
	t.Helper()
	f.seq++
	id := db.NewID()
	email := fmt.Sprintf("stud%d@proj.test", f.seq)
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO accounts (id, kind, org_id, email, display_name, status, email_verified_at, deletion_requested_at)
		VALUES ($1, 'student', $2, $3, $4, $5, now(), CASE WHEN $5 = 'pending_deletion' THEN now() END)`,
		id, org, email, name, status); err != nil {
		t.Fatal(err)
	}
	if instID != "" {
		if _, err := f.owner.Exec(context.Background(), `
			INSERT INTO student_profiles (account_id, org_id, institutional_id) VALUES ($1, $2, $3)`,
			id, org, instID); err != nil {
			t.Fatal(err)
		}
	}
	if status != "active" {
		return id, nil
	}
	acct, err := dbq.New(f.owner).GetAccount(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(context.Background(), acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return id, &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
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

type oneResp struct {
	Project projects.View `json:"project"`
}

type pageResp struct {
	Projects []projects.View `json:"projects"`
	Next     string          `json:"next"`
}

type studentsResp struct {
	Students []projects.StudentOption `json:"students"`
}

func (f *fixture) create(t *testing.T, c *http.Cookie, body string) projects.View {
	t.Helper()
	rec := f.do("POST", "/app/projects", body, c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project: %d %s", rec.Code, rec.Body)
	}
	return decode[oneResp](t, rec).Project
}

func (f *fixture) audits(t *testing.T, action string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT meta::text FROM audit_log WHERE action = $1 ORDER BY at, id`, action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func TestProjectCRUDAndValidation(t *testing.T) {
	f := newFixture(t)
	w := f.world

	// Validation on create.
	for _, tc := range []struct {
		name, body, code string
		status           int
	}{
		{"empty title", `{"title":"  ","kind":"pfe"}`, "invalid_title", 400},
		{"long title", fmt.Sprintf(`{"title":%q,"kind":"pfe"}`, strings.Repeat("a", 201)), "invalid_title", 400},
		{"bidi title", "{\"title\":\"ab\\u202ecd\",\"kind\":\"pfe\"}", "invalid_title", 400},
		{"newline title", `{"title":"a\nb","kind":"pfe"}`, "invalid_title", 400},
		{"bad kind", `{"title":"PFE","kind":"thesis"}`, "invalid_kind", 400},
		{"bad description", `{"title":"PFE","kind":"pfe","description_md":"a\u0000b"}`, "invalid_description", 400},
		{"long company", fmt.Sprintf(`{"title":"PFE","kind":"internship","company_name":%q}`, strings.Repeat("x", 201)), "invalid_company_name", 400},
		{"bad ext sup", `{"title":"PFE","kind":"internship","external_supervisor":"a\nb"}`, "invalid_external_supervisor", 400},
		{"bad date", `{"title":"PFE","kind":"pfe","starts_on":"2026-13-01"}`, "invalid_dates", 400},
		{"inverted dates", `{"title":"PFE","kind":"pfe","starts_on":"2026-06-01","ends_on":"2026-05-01"}`, "invalid_dates", 400},
		{"other org semester", fmt.Sprintf(`{"title":"PFE","kind":"pfe","semester_id":%q}`, f.semB), "invalid_semester", 400},
		{"unknown semester", fmt.Sprintf(`{"title":"PFE","kind":"pfe","semester_id":%q}`, uuid.New()), "invalid_semester", 400},
		{"other org explicit", fmt.Sprintf(`{"title":"PFE","kind":"pfe","org_id":%q}`, w.B.Org.ID), "not_found", 404},
	} {
		rec := f.do("POST", "/app/projects", tc.body, w.ProfA)
		if rec.Code != tc.status || errCode(rec) != tc.code {
			t.Errorf("%s: got %d %s, want %d %s", tc.name, rec.Code, rec.Body, tc.status, tc.code)
		}
	}

	// Create with explicit matching org_id, CRLF description, semester, dates, initial student.
	p := f.create(t, w.ProfA, fmt.Sprintf(`{
		"org_id":%q,
		"title":"  Cloud Microservices  ",
		"kind":"internship",
		"description_md":"Line 1\r\nLine 2  ",
		"company_name":"ACME Corp",
		"external_supervisor":"Jane Doe",
		"semester_id":%q,
		"starts_on":"2026-02-01",
		"ends_on":"2026-06-30",
		"student_ids":[%q]
	}`, w.A.Org.ID, f.semA, w.StudentA.ID))

	if p.Title != "Cloud Microservices" || p.Kind != "internship" || p.State != "active" ||
		p.DescriptionMD != "Line 1\nLine 2" || p.CompanyName != "ACME Corp" ||
		p.ExternalSupervisor != "Jane Doe" || p.SemesterID == nil || *p.SemesterID != f.semA ||
		p.SemesterLabel == nil || *p.SemesterLabel != "S1" ||
		p.StartsOn == nil || *p.StartsOn != "2026-02-01" || p.EndsOn == nil || *p.EndsOn != "2026-06-30" ||
		len(p.Students) != 1 || p.Students[0].AccountID != w.StudentA.ID || p.ReadOnly {
		t.Fatalf("unexpected created project: %+v", p)
	}
	if n := len(f.audits(t, "project.created")); n != 1 {
		t.Errorf("project.created audits = %d, want 1", n)
	}

	// GET detail.
	got := decode[oneResp](t, f.do("GET", "/app/projects/"+p.ID.String(), "", w.ProfA)).Project
	if got.ID != p.ID || len(got.Students) != 1 {
		t.Fatalf("get project: %+v", got)
	}

	// Unchanged PATCH writes nothing and emits no audit row.
	if rec := f.do("PATCH", "/app/projects/"+p.ID.String(), `{"title":"Cloud Microservices"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("noop patch: %d %s", rec.Code, rec.Body)
	}
	if n := len(f.audits(t, "project.updated")); n != 0 {
		t.Errorf("noop patch wrote %d project.updated audit rows", n)
	}

	// Partial PATCH + clearing nullable fields via null.
	patched := decode[oneResp](t, f.do("PATCH", "/app/projects/"+p.ID.String(), `{
		"title":"Platform Engineering",
		"kind":"pfe",
		"state":"completed",
		"semester_id":null,
		"starts_on":null,
		"ends_on":null
	}`, w.ProfA)).Project
	if patched.Title != "Platform Engineering" || patched.Kind != "pfe" || patched.State != "completed" ||
		patched.SemesterID != nil || patched.SemesterLabel != nil || patched.StartsOn != nil || patched.EndsOn != nil {
		t.Fatalf("patched project: %+v", patched)
	}
	if audits := f.audits(t, "project.updated"); len(audits) != 1 || strings.Contains(audits[0], "Platform Engineering") {
		t.Errorf("project.updated audits: %v", audits)
	}

	// Delete completed project cascades links.
	if rec := f.do("DELETE", "/app/projects/"+p.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/projects/"+p.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("after delete get: %d", rec.Code)
	}
	if n := len(f.audits(t, "project.deleted")); n != 1 {
		t.Errorf("project.deleted audits = %d, want 1", n)
	}
}

func TestListFilterAndPagination(t *testing.T) {
	f := newFixture(t)
	w := f.world

	p1 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"P1","kind":"pfe","student_ids":[%q]}`, w.StudentA.ID))
	p2 := f.create(t, w.ProfA, `{"title":"P2","kind":"internship"}`)
	p3 := f.create(t, w.ProfA, `{"title":"P3","kind":"pfe"}`)
	if rec := f.do("PATCH", "/app/projects/"+p2.ID.String(), `{"state":"completed"}`, w.ProfA); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := f.do("PATCH", "/app/projects/"+p3.ID.String(), `{"state":"archived"}`, w.ProfA); rec.Code != 200 {
		t.Fatal(rec.Body)
	}

	// Invalid query params.
	for _, tc := range []struct{ qs, code string }{
		{"?state=draft", "invalid_state"},
		{"?kind=phd", "invalid_kind"},
		{"?limit=0", "bad_limit"},
		{"?limit=51", "bad_limit"},
		{"?cursor=bad", "bad_cursor"},
	} {
		if rec := f.do("GET", "/app/projects"+tc.qs, "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s", tc.qs, rec.Code, rec.Body)
		}
	}

	// Filters.
	pfeOnly := decode[pageResp](t, f.do("GET", "/app/projects?kind=pfe", "", w.ProfA))
	if len(pfeOnly.Projects) != 2 || pfeOnly.Projects[0].ID != p3.ID || pfeOnly.Projects[1].ID != p1.ID {
		t.Errorf("kind=pfe: %+v", pfeOnly.Projects)
	}
	if len(pfeOnly.Projects[1].Students) != 1 || pfeOnly.Projects[1].Students[0].AccountID != w.StudentA.ID {
		t.Errorf("expected linked student in list: %+v", pfeOnly.Projects[1].Students)
	}
	archivedOnly := decode[pageResp](t, f.do("GET", "/app/projects?state=archived", "", w.ProfA))
	if len(archivedOnly.Projects) != 1 || archivedOnly.Projects[0].ID != p3.ID {
		t.Errorf("state=archived: %+v", archivedOnly.Projects)
	}

	// Keyset pagination.
	page1 := decode[pageResp](t, f.do("GET", "/app/projects?limit=2", "", w.ProfA))
	if len(page1.Projects) != 2 || page1.Next == "" || page1.Projects[0].ID != p3.ID || page1.Projects[1].ID != p2.ID {
		t.Fatalf("page1: %+v", page1)
	}
	page2 := decode[pageResp](t, f.do("GET", "/app/projects?limit=2&cursor="+page1.Next, "", w.ProfA))
	if len(page2.Projects) != 1 || page2.Next != "" || page2.Projects[0].ID != p1.ID {
		t.Errorf("page2: %+v", page2)
	}
}

func TestArchivedProjectAndOrgRules(t *testing.T) {
	f := newFixture(t)
	w := f.world

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Archivable","kind":"project","student_ids":[%q]}`, w.StudentA.ID))
	otherStudent, _ := f.student(t, w.A.Org.ID, "Badr", "active", "")
	path := "/app/projects/" + p.ID.String()

	arch := decode[oneResp](t, f.do("PATCH", path, `{"state":"archived"}`, w.ProfA)).Project
	if arch.State != "archived" || arch.ArchivedAt == nil || !arch.ReadOnly {
		t.Fatalf("archive: %+v", arch)
	}

	// Writes on archived project are refused with 409 project_archived.
	for _, tc := range []struct{ method, p, body string }{
		{"PATCH", path, `{"title":"Changed"}`},
		{"PATCH", path, `{"state":"active","title":"Changed"}`},
		{"PATCH", path, `{}`},
		{"PATCH", path, `{"state":"archived"}`},
		{"DELETE", path, ""},
		{"POST", path + "/students", fmt.Sprintf(`{"account_id":%q}`, otherStudent)},
		{"DELETE", path + "/students/" + w.StudentA.ID.String(), ""},
	} {
		rec := f.do(tc.method, tc.p, tc.body, w.ProfA)
		if rec.Code != http.StatusConflict || errCode(rec) != "project_archived" {
			t.Errorf("%s %s %s: %d %s, want 409 project_archived", tc.method, tc.p, tc.body, rec.Code, rec.Body)
		}
	}

	// Archived org refuses unarchive and all writes with 409 org_archived; reads still work.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("PATCH", path, `{"state":"active"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
		t.Errorf("unarchive in archived org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/projects", `{"title":"New","kind":"pfe"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "org_archived" {
		t.Errorf("create in archived org: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("read in archived org: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}

	// Unarchiving succeeds when only state changes out of 'archived'.
	unarch := decode[oneResp](t, f.do("PATCH", path, `{"state":"active"}`, w.ProfA)).Project
	if unarch.State != "active" || unarch.ArchivedAt != nil || unarch.ReadOnly {
		t.Fatalf("unarchive: %+v", unarch)
	}
	if rec := f.do("PATCH", path, `{"title":"Editable Again"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("edit after unarchive: %d %s", rec.Code, rec.Body)
	}
}

func TestStudentSearchAndLinks(t *testing.T) {
	f := newFixture(t)
	w := f.world

	amina, _ := f.student(t, w.A.Org.ID, "Amina Recherche", "active", "CNE9988")
	pct, _ := f.student(t, w.A.Org.ID, "Percent 100%", "active", "")
	disabled, _ := f.student(t, w.A.Org.ID, "Amina Disabled", "disabled", "")
	pendingDel, _ := f.student(t, w.A.Org.ID, "Amina Pending", "pending_deletion", "")
	otherOrg, _ := f.student(t, w.B.Org.ID, "Amina OrgB", "active", "")
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO accounts (id, kind, org_id, email, display_name, status)
		VALUES (gen_random_uuid(), 'student', $1, 'former-' || gen_random_uuid() || '@deleted.invalid', 'Amina Former', 'disabled')`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}

	search := func(q string) (int, string, []projects.StudentOption) {
		rec := f.do("GET", "/app/projects/students?q="+q, "", w.ProfA)
		return rec.Code, errCode(rec), decode[studentsResp](t, rec).Students
	}
	if code, _, list := search(""); code != 200 || len(list) != 3 { // StudentA, Amina Recherche, Percent 100%
		t.Errorf("empty q: %d %+v", code, list)
	}
	if _, _, list := search("CNE9988"); len(list) != 1 || list[0].ID != amina {
		t.Errorf("search by institutional_id: %+v", list)
	}
	if _, _, list := search("0%25"); len(list) != 1 || list[0].ID != pct {
		t.Errorf("search literal %%: %+v", list)
	}
	if _, _, list := search("amina"); len(list) != 1 || list[0].ID != amina {
		t.Errorf("active only in org: %+v", list)
	}
	for _, bad := range []string{"a", strings.Repeat("x", 101)} {
		if code, codeStr, _ := search(bad); code != 400 || codeStr != "invalid_query" {
			t.Errorf("q=%q: %d %s", bad, code, codeStr)
		}
	}

	// Link up to 6 students, refuse 7th, duplicate, inactive, cross-org, professor.
	p := f.create(t, w.ProfA, `{"title":"Team Project","kind":"project"}`)
	linkPath := "/app/projects/" + p.ID.String() + "/students"

	for _, tc := range []struct {
		name, body, code string
		status           int
	}{
		{"nil account", `{}`, "invalid_account", 400},
		{"disabled", fmt.Sprintf(`{"account_id":%q}`, disabled), "student_not_active", 409},
		{"pending_deletion", fmt.Sprintf(`{"account_id":%q}`, pendingDel), "student_not_active", 409},
		{"other org", fmt.Sprintf(`{"account_id":%q}`, otherOrg), "not_found", 404},
		{"professor", fmt.Sprintf(`{"account_id":%q}`, w.A.Professor.ID), "not_found", 404},
		{"unknown", fmt.Sprintf(`{"account_id":%q}`, uuid.New()), "not_found", 404},
	} {
		rec := f.do("POST", linkPath, tc.body, w.ProfA)
		if rec.Code != tc.status || errCode(rec) != tc.code {
			t.Errorf("%s: %d %s, want %d %s", tc.name, rec.Code, rec.Body, tc.status, tc.code)
		}
	}

	ids := []uuid.UUID{w.StudentA.ID, amina, pct}
	for i := range 3 {
		id, _ := f.student(t, w.A.Org.ID, fmt.Sprintf("Extra %d", i), "active", "")
		ids = append(ids, id)
	}
	for _, sid := range ids {
		rec := f.do("POST", linkPath, fmt.Sprintf(`{"account_id":%q}`, sid), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("link %s: %d %s", sid, rec.Code, rec.Body)
		}
	}
	// Duplicate link.
	if rec := f.do("POST", linkPath, fmt.Sprintf(`{"account_id":%q}`, amina), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "already_linked" {
		t.Errorf("duplicate link: %d %s", rec.Code, rec.Body)
	}
	// 7th student refused.
	seventh, _ := f.student(t, w.A.Org.ID, "Seventh", "active", "")
	if rec := f.do("POST", linkPath, fmt.Sprintf(`{"account_id":%q}`, seventh), w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_students" {
		t.Errorf("7th link: %d %s", rec.Code, rec.Body)
	}
	// Unlink one, then 7th fits.
	if rec := f.do("DELETE", linkPath+"/"+pct.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("unlink: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", linkPath+"/"+pct.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unlink again: %d", rec.Code)
	}
	if rec := f.do("POST", linkPath, fmt.Sprintf(`{"account_id":%q}`, seventh), w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("link after unlink: %d %s", rec.Code, rec.Body)
	}
	if len(f.audits(t, "project.student_linked")) != 7 || len(f.audits(t, "project.student_unlinked")) != 1 {
		t.Errorf("student link/unlink audit counts unexpected")
	}
}

func TestAccessAndStudentViews(t *testing.T) {
	f := newFixture(t)
	w := f.world

	teammate, teammateC := f.student(t, w.A.Org.ID, "Teammate", "active", "ID999")
	unlinked, unlinkedC := f.student(t, w.A.Org.ID, "Unlinked", "active", "")
	_ = unlinked
	_, otherOrgStudC := f.student(t, w.B.Org.ID, "OtherOrg", "active", "")

	p := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Secret PFE","kind":"pfe","student_ids":[%q,%q]}`, w.StudentA.ID, teammate))
	profPath := "/app/projects/" + p.ID.String()
	mePath := "/app/me/projects/" + p.ID.String()

	// Linked student sees project without peer email/institutional_id.
	for _, ck := range []*http.Cookie{w.StudentAC, teammateC} {
		list := decode[pageResp](t, f.do("GET", "/app/me/projects", "", ck))
		if len(list.Projects) != 1 || list.Projects[0].ID != p.ID || list.Projects[0].SupervisorName == "" {
			t.Fatalf("student list: %+v", list)
		}
		one := decode[oneResp](t, f.do("GET", mePath, "", ck)).Project
		if len(one.Students) != 2 {
			t.Fatalf("student get students: %+v", one.Students)
		}
		for _, st := range one.Students {
			if st.Email != "" || st.InstitutionalID != nil || st.Status != "" {
				t.Errorf("student view leaked peer PII: %+v", st)
			}
		}
	}

	// Student read_only conditions: archived project, inactive supervisor membership, archived org.
	if rec := f.do("PATCH", profPath, `{"state":"archived"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("archive for student read_only: %d %s", rec.Code, rec.Body)
	}
	if one := decode[oneResp](t, f.do("GET", mePath, "", w.StudentAC)).Project; !one.ReadOnly {
		t.Errorf("student archived project read_only: %+v", one)
	}
	if list := decode[pageResp](t, f.do("GET", "/app/me/projects", "", w.StudentAC)); len(list.Projects) != 1 || !list.Projects[0].ReadOnly {
		t.Errorf("student list archived read_only: %+v", list)
	}
	// Unarchive directly to completed.
	if rec := f.do("PATCH", profPath, `{"state":"completed"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unarchive to completed: %d %s", rec.Code, rec.Body)
	}
	if one := decode[oneResp](t, f.do("GET", mePath, "", w.StudentAC)).Project; one.State != "completed" || one.ReadOnly {
		t.Errorf("student after unarchive to completed: %+v", one)
	}
	// Inactive supervisor membership -> read_only = true.
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if one := decode[oneResp](t, f.do("GET", mePath, "", w.StudentAC)).Project; !one.ReadOnly {
		t.Errorf("student inactive supervisor read_only: %+v", one)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// Archived org -> student read_only = true.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if one := decode[oneResp](t, f.do("GET", mePath, "", w.StudentAC)).Project; !one.ReadOnly {
		t.Errorf("student archived org read_only: %+v", one)
	}
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}

	// Student keyset pagination (limit, cursor, bad_limit, bad_cursor).
	p2 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Second PFE","kind":"project","student_ids":[%q]}`, w.StudentA.ID))
	p3 := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Third PFE","kind":"internship","student_ids":[%q]}`, w.StudentA.ID))
	sp1 := decode[pageResp](t, f.do("GET", "/app/me/projects?limit=2", "", w.StudentAC))
	if len(sp1.Projects) != 2 || sp1.Next == "" || sp1.Projects[0].ID != p3.ID || sp1.Projects[1].ID != p2.ID {
		t.Fatalf("student page 1: %+v", sp1)
	}
	sp2 := decode[pageResp](t, f.do("GET", "/app/me/projects?limit=2&cursor="+sp1.Next, "", w.StudentAC))
	if len(sp2.Projects) != 1 || sp2.Next != "" || sp2.Projects[0].ID != p.ID {
		t.Fatalf("student page 2: %+v", sp2)
	}
	if rec := f.do("GET", "/app/me/projects?limit=0", "", w.StudentAC); rec.Code != http.StatusBadRequest || errCode(rec) != "bad_limit" {
		t.Errorf("student bad_limit: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/me/projects?cursor=not-a-cursor", "", w.StudentAC); rec.Code != http.StatusBadRequest || errCode(rec) != "bad_cursor" {
		t.Errorf("student bad_cursor: %d %s", rec.Code, rec.Body)
	}

	// Explicit zero-UUID org_id is rejected with 404.
	if rec := f.do("POST", "/app/projects", `{"title":"Zero Org","kind":"pfe","org_id":"00000000-0000-0000-0000-000000000000"}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("zero org_id: %d %s", rec.Code, rec.Body)
	}

	// Deleting a linked semester sets semester_id = NULL via ON DELETE SET NULL.
	yID, sID := db.NewID(), db.NewID()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, '2026-2027', '2026-09-01', '2027-06-30')`, yID, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2026-09-01', '2027-01-31')`, sID, w.A.Org.ID, yID); err != nil {
		t.Fatal(err)
	}
	pSem := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"With Sem","kind":"pfe","semester_id":%q}`, sID))
	if pSem.SemesterID == nil || *pSem.SemesterID != sID {
		t.Fatalf("expected semester_id %s, got %v", sID, pSem.SemesterID)
	}
	if _, err := f.owner.Exec(context.Background(), `DELETE FROM semesters WHERE id = $1`, sID); err != nil {
		t.Fatal(err)
	}
	if got := decode[oneResp](t, f.do("GET", "/app/projects/"+pSem.ID.String(), "", w.ProfA)).Project; got.SemesterID != nil {
		t.Errorf("expected semester_id NULL after semester delete, got %v", *got.SemesterID)
	}

	// Unlinked student and other-org student get 404 / empty list.
	for _, ck := range []*http.Cookie{unlinkedC, otherOrgStudC} {
		if list := decode[pageResp](t, f.do("GET", "/app/me/projects", "", ck)); len(list.Projects) != 0 {
			t.Errorf("unauthorized student list: %+v", list)
		}
		if rec := f.do("GET", mePath, "", ck); rec.Code != http.StatusNotFound {
			t.Errorf("unauthorized student get: %d", rec.Code)
		}
	}

	// Other org professor gets 404.
	for _, tc := range []struct{ m, p, b string }{
		{"GET", profPath, ""},
		{"PATCH", profPath, `{"title":"x"}`},
		{"DELETE", profPath, ""},
		{"POST", profPath + "/students", fmt.Sprintf(`{"account_id":%q}`, w.StudentA.ID)},
		{"DELETE", profPath + "/students/" + w.StudentA.ID.String(), ""},
	} {
		if rec := f.do(tc.m, tc.p, tc.b, w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("other org %s %s: %d", tc.m, tc.p, rec.Code)
		}
	}

	// Same-org colleague professor gets 404.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfB); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("GET", profPath, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("colleague get: %d", rec.Code)
	}
	if list := decode[pageResp](t, f.do("GET", "/app/projects", "", w.ProfB)); len(list.Projects) != 0 {
		t.Errorf("colleague list: %+v", list.Projects)
	}

	// Owner switched to org B cannot access org A's project.
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.B.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.B.Org.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("GET", profPath, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("owner in other org get: %d", rec.Code)
	}
	f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, w.A.Org.ID), w.ProfA)

	// Role rejections.
	if rec := f.do("GET", "/app/projects", "", w.AdminC); rec.Code != http.StatusForbidden {
		t.Errorf("admin: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/projects", "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student on prof route: %d", rec.Code)
	}
	if rec := f.do("GET", "/app/me/projects", "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("prof on student route: %d", rec.Code)
	}

	// Impersonation: reads allowed, all writes 403 read_only_impersonation.
	w.EnsureImpersonation(t)
	for _, rPath := range []string{"/app/projects", profPath, "/app/projects/students?q=Team"} {
		if rec := f.do("GET", rPath, "", w.ImpersonatingA); rec.Code != http.StatusOK {
			t.Errorf("impersonation GET %s: %d %s", rPath, rec.Code, rec.Body)
		}
	}
	for _, tc := range []struct{ m, p, b string }{
		{"POST", "/app/projects", `{"title":"x","kind":"pfe"}`},
		{"PATCH", profPath, `{"title":"x"}`},
		{"DELETE", profPath, ""},
		{"POST", profPath + "/students", fmt.Sprintf(`{"account_id":%q}`, unlinked)},
		{"DELETE", profPath + "/students/" + w.StudentA.ID.String(), ""},
	} {
		rec := f.do(tc.m, tc.p, tc.b, w.ImpersonatingA)
		if rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s %s: %d %s", tc.m, tc.p, rec.Code, rec.Body)
		}
	}

	// Disabled membership removes org access.
	if _, err := f.owner.Exec(context.Background(), `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", profPath, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("disabled membership get: %d", rec.Code)
	}
}

func TestStudentMergeAndPurgeOnProjects(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()

	keep, _ := f.student(t, w.A.Org.ID, "Keep Student", "active", "")
	absorb, _ := f.student(t, w.A.Org.ID, "Absorb Student", "active", "")

	pBoth := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Shared","kind":"project","student_ids":[%q,%q]}`, keep, absorb))
	pAbsorb := f.create(t, w.ProfA, fmt.Sprintf(`{"title":"Absorb Only","kind":"pfe","student_ids":[%q]}`, absorb))

	// Merge absorb into keep: deduplicates pBoth and moves pAbsorb.
	var res string
	if err := f.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)::text`, w.A.Org.ID, keep, absorb, w.Admin.ID).Scan(&res); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res, `"error"`) {
		t.Fatalf("merge error: %s", res)
	}
	vBoth := decode[oneResp](t, f.do("GET", "/app/projects/"+pBoth.ID.String(), "", w.ProfA)).Project
	vAbs := decode[oneResp](t, f.do("GET", "/app/projects/"+pAbsorb.ID.String(), "", w.ProfA)).Project
	if len(vBoth.Students) != 1 || vBoth.Students[0].AccountID != keep {
		t.Errorf("pBoth after merge: %+v", vBoth.Students)
	}
	if len(vAbs.Students) != 1 || vAbs.Students[0].AccountID != keep {
		t.Errorf("pAbsorb after merge: %+v", vAbs.Students)
	}

	// Purge keep: project links move to the org's "Ancien étudiant #N" tombstone.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, keep); err != nil {
		t.Fatal(err)
	}
	var tomb *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, keep).Scan(&tomb); err != nil || tomb == nil {
		t.Fatalf("purge: tomb=%v err=%v", tomb, err)
	}
	vAbsAfter := decode[oneResp](t, f.do("GET", "/app/projects/"+pAbsorb.ID.String(), "", w.ProfA)).Project
	if len(vAbsAfter.Students) != 1 || vAbsAfter.Students[0].AccountID != *tomb || !strings.HasPrefix(vAbsAfter.Students[0].DisplayName, "Ancien étudiant #") {
		t.Errorf("pAbsorb after purge: %+v", vAbsAfter.Students)
	}
	if !slices.Contains([]string{"disabled"}, vAbsAfter.Students[0].Status) {
		t.Errorf("tombstone status = %q, want disabled", vAbsAfter.Students[0].Status)
	}
}
