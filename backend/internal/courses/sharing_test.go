package courses_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// shareFixture is fixture with the auth service, to open sessions for
// professors added by a test.
type shareFixture struct {
	fixture
	authn *auth.Service
}

func newShareFixture(t *testing.T) shareFixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	courses.New(api).Routes(reg)
	return shareFixture{fixture: fixture{h: mux, owner: owner, api: api, world: authztest.NewWorld(t, svc, owner)}, authn: svc}
}

// professor adds a professor who is an active member of orgs, with a session.
func (f shareFixture) professor(t *testing.T, email string, orgs ...uuid.UUID) (dbq.Account, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	p, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: email, DisplayName: "Prof " + email})
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range orgs {
		if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: o, ProfessorID: p.ID}); err != nil {
			t.Fatal(err)
		}
	}
	sess, _, err := f.authn.StartSession(ctx, p, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return p, &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

type collaboratorsResp struct {
	Collaborators []courses.Collaborator `json:"collaborators"`
}

type lookupResp struct {
	Professor *courses.Colleague `json:"professor"`
}

func count(t *testing.T, owner *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestSharing (M10-T04a acceptance): the owner finds a professor by email
// (any org since migration 00112; never a student), shares the course read, copy or
// edit, changes the role and unshares it (audited); a read or copy
// collaborator reads the course, its outline, items and bank and writes
// nothing (403); an editor changes the content and the bank but not the
// course's settings nor who it is shared with; anyone else gets 404, a
// student 403; unsharing ends the access at once, and a membership disabled or
// an org archived does not.
func TestSharing(t *testing.T) {
	f := newShareFixture(t)
	w := f.world
	ctx := context.Background()
	colleague, cc := f.professor(t, "Collegue@World-A.test", w.A.Org.ID)
	_, stranger := f.professor(t, "voisin@world-a.test", w.A.Org.ID) // same org, not shared

	// The owner's course: a section, a page, a question.
	rec := f.do("POST", "/app/courses", `{"title":"Algo partagé","language":"fr"}`, w.ProfA)
	course := decode[one](t, rec).Course.ID.String()
	base := "/app/courses/" + course
	sec := decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", `{"title":"Tris"}`, w.ProfA)).Section.ID.String()
	item := decode[itemResp](t, f.do("POST", base+"/sections/"+sec+"/items", `{"kind":"page","title":"Fusion","body_md":"SECRET-PAGE"}`, w.ProfA)).Item.ID.String()
	qn := decode[questionResp](t, f.do("POST", base+"/questions", `{"kind":"true_false","prompt_md":"Un tas est complet.","value":true}`, w.ProfA)).Question.ID.String()
	if rec := f.do("PUT", base+"/syllabus", `{"syllabus_md":"Programme"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	// The owner's other course, never shared.
	otherBase := "/app/courses/" + decode[one](t, f.do("POST", "/app/courses", `{"title":"Privé","language":"fr"}`, w.ProfA)).Course.ID.String()
	otherSec := decode[struct{ Section courses.Section }](t, f.do("POST", otherBase+"/sections", `{"title":"PRIVATE-SECTION"}`, w.ProfA)).Section.ID.String()
	otherItem := decode[itemResp](t, f.do("POST", otherBase+"/sections/"+otherSec+"/items", `{"kind":"page","title":"P","body_md":"PRIVATE-PAGE"}`, w.ProfA)).Item.ID.String()
	otherQ := decode[questionResp](t, f.do("POST", otherBase+"/questions", `{"kind":"true_false","prompt_md":"PRIVATE-Q","value":true}`, w.ProfA)).Question.ID.String()

	// The look-up: a professor, the address in any case.
	lookup := func(email string, c *http.Cookie) (int, *courses.Colleague) {
		rec := f.do("POST", base+"/collaborators/lookup", fmt.Sprintf(`{"email":%q}`, email), c)
		if rec.Code != http.StatusOK {
			return rec.Code, nil
		}
		return rec.Code, decode[lookupResp](t, rec).Professor
	}
	if code, p := lookup(" collegue@world-a.TEST ", w.ProfA); code != http.StatusOK || p == nil || p.ID != colleague.ID || p.Email != "Collegue@World-A.test" {
		t.Errorf("the colleague: %d %+v", code, p)
	}
	for name, email := range map[string]string{
		"an unknown address": "personne@nulle-part.test",
		"the owner":          w.A.Professor.Email,
		"a student of org A": w.StudentA.Email,
	} {
		rec := f.do("POST", base+"/collaborators/lookup", fmt.Sprintf(`{"email":%q}`, email), w.ProfA)
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"professor":null}` {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another org's professor is found too (owner, 2026-11-20).
	if code, p := lookup(w.B.Professor.Email, w.ProfA); code != http.StatusOK || p == nil || p.ID != w.B.Professor.ID {
		t.Errorf("a professor of org B: %d %+v", code, p)
	}
	if rec := f.do("POST", base+"/collaborators/lookup", `{"email":"x"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_email" {
		t.Errorf("a bad address: %d %s", rec.Code, rec.Body)
	}

	// Sharing with anyone but a professor is 404, as an unknown id.
	share := func(pid uuid.UUID, role string, c *http.Cookie) *httptest.ResponseRecorder {
		return f.do("PUT", base+"/collaborators/"+pid.String(), fmt.Sprintf(`{"role":%q}`, role), c)
	}
	for name, pid := range map[string]uuid.UUID{
		"the owner":     w.A.Professor.ID,
		"a student":     w.StudentA.ID,
		"an unknown id": uuid.New(),
	} {
		if rec := share(pid, "read", w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("share with %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := share(colleague.ID, "owner", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_role" {
		t.Errorf("a bad role: %d %s", rec.Code, rec.Body)
	}
	if n := count(t, f.owner, `SELECT count(*) FROM course_collaborators`); n != 0 {
		t.Fatalf("refusals wrote %d shares", n)
	}

	// Before the share, the colleague is an outsider: 404 everywhere.
	reads := []string{base, base + "/sections", base + "/sections/" + sec + "/items", base + "/items/" + item, base + "/questions", base + "/questions/" + qn}
	for _, p := range reads {
		if rec := f.do("GET", p, "", cc); rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "SECRET-PAGE") {
			t.Errorf("before the share, GET %s: %d", p, rec.Code)
		}
	}

	// Shared read: 201, audited; the same again writes nothing.
	if rec := share(colleague.ID, "read", w.ProfA); rec.Code != http.StatusCreated || decode[struct{ Collaborator courses.Collaborator }](t, rec).Collaborator.Role != "read" {
		t.Fatalf("share: %d %s", rec.Code, rec.Body)
	}
	if rec := share(colleague.ID, "read", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("share again: %d %s", rec.Code, rec.Body)
	}
	if got := f.audits(t, "course.shared"); len(got) != 1 || got[0] != fmt.Sprintf(`{"role": "read", "professor": %q}`, colleague.ID) {
		t.Errorf("course.shared: %v", got)
	}
	list := decode[collaboratorsResp](t, f.do("GET", base+"/collaborators", "", w.ProfA)).Collaborators
	if len(list) != 1 || list[0].Professor.ID != colleague.ID || list[0].Role != "read" || !list[0].Active {
		t.Errorf("collaborators: %+v", list)
	}

	// A reader reads everything, with the access and the owner.
	got := decode[one](t, f.do("GET", base, "", cc)).Course
	if got.Access != "read" || got.Owner == nil || got.Owner.ID != w.A.Professor.ID || got.SyllabusMD == nil || *got.SyllabusMD != "Programme" {
		t.Errorf("the reader's course: %+v", got)
	}
	for _, p := range reads {
		if rec := f.do("GET", p, "", cc); rec.Code != http.StatusOK {
			t.Errorf("reader GET %s: %d %s", p, rec.Code, rec.Body)
		}
	}
	if b := f.do("GET", base+"/items/"+item, "", cc).Body.String(); !strings.Contains(b, "SECRET-PAGE") {
		t.Errorf("the reader's page: %s", b)
	}
	if mine := decode[page](t, f.do("GET", "/app/courses", "", cc)); len(mine.Courses) != 0 {
		t.Errorf("a shared course in the reader's own list: %+v", mine)
	}
	shared := decode[page](t, f.do("GET", "/app/courses?shared=1", "", cc))
	if len(shared.Courses) != 1 || shared.Courses[0].ID.String() != course || shared.Courses[0].Access != "read" || shared.Courses[0].Owner == nil {
		t.Errorf("shared with me: %+v", shared)
	}
	if own := decode[page](t, f.do("GET", "/app/courses", "", w.ProfA)); len(own.Courses) != 2 || own.Courses[0].Access != "owner" || own.Courses[0].Owner != nil {
		t.Errorf("the owner's list: %+v", own)
	}
	if rec := f.do("GET", "/app/courses?shared=2", "", cc); rec.Code != http.StatusBadRequest {
		t.Errorf("shared=2: %d", rec.Code)
	}

	// A reader writes nothing: 403 forbidden, nothing changed.
	writes := []struct{ method, path, body string }{
		{"PUT", base, `{"title":"Pris","language":"fr"}`},
		{"PUT", base + "/syllabus", `{"syllabus_md":"Pris"}`},
		{"POST", base + "/sections", `{"title":"Pris"}`},
		{"PUT", base + "/sections/" + sec, `{"title":"Pris"}`},
		{"PUT", base + "/sections/order", fmt.Sprintf(`{"parent_id":null,"ids":[%q]}`, sec)},
		{"DELETE", base + "/sections/" + sec, ""},
		{"POST", base + "/sections/" + sec + "/items", `{"kind":"page","title":"Pris","body_md":"x"}`},
		{"PUT", base + "/sections/" + sec + "/items/order", fmt.Sprintf(`{"ids":[%q]}`, item)},
		{"PUT", base + "/items/" + item, `{"title":"Pris","body_md":"x"}`},
		{"DELETE", base + "/items/" + item, ""},
		{"POST", base + "/questions", `{"kind":"true_false","prompt_md":"x","value":true}`},
		{"PUT", base + "/questions/" + qn, `{"prompt_md":"Pris","value":false}`},
		{"DELETE", base + "/questions/" + qn, ""},
		{"POST", base + "/questions/" + qn + "/retire", ""},
		{"POST", base + "/questions/" + qn + "/restore", ""},
		{"POST", base + "/files", `{"name":"x.pdf","size":10}`},
		{"POST", base + "/sections/copy", fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, course, sec)},
	}
	// The owner's routes, for every collaborator.
	ownerOnly := []struct{ method, path, body string }{
		{"PUT", base, `{"title":"Pris","language":"fr"}`},
		{"GET", base + "/collaborators", ""},
		{"POST", base + "/collaborators/lookup", `{"email":"voisin@world-a.test"}`},
		{"PUT", base + "/collaborators/" + colleague.ID.String(), `{"role":"edit"}`},
		{"DELETE", base + "/collaborators/" + colleague.ID.String(), ""},
		{"GET", base + "/sections/" + sec + "/releases", ""},
		{"GET", base + "/questions/" + qn + "/uses", ""},
		{"PUT", base + "/questions/" + qn + "/rubric", fmt.Sprintf(`{"rubric_id":%q}`, uuid.New())},
		{"DELETE", base + "/questions/" + qn + "/rubric", ""},
		{"GET", base + "/ai/drafts", ""},
		{"POST", base + "/ai/drafts/" + uuid.NewString() + "/accept", ""},
		{"DELETE", base + "/ai/drafts/" + uuid.NewString(), ""},
		{"POST", base + "/files", `{"name":"x.pdf","size":10}`},
		{"POST", base + "/sections/copy", fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, course, sec)},
		// Importing from pasted text is the owner's (UX6-T06s).
		{"POST", base + "/sections/import", `{"text":"# Pris"}`},
		// Copying into the shared course is the owner's (M10-T04b).
		{"POST", base + "/questions/copy", fmt.Sprintf(`{"source_id":%q,"question_ids":[%q]}`, course, qn)},
	}
	refused := func(who string, c *http.Cookie, cases []struct{ method, path, body string }) {
		t.Helper()
		for _, x := range cases {
			if rec := f.do(x.method, x.path, x.body, c); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeForbidden {
				t.Errorf("%s %s %s: %d %s", who, x.method, x.path, rec.Code, rec.Body)
			}
		}
	}
	state := func() string {
		var s string
		if err := f.owner.QueryRow(ctx, `SELECT c.title || c.syllabus_md || (SELECT string_agg(title, ',' ORDER BY id) FROM course_sections WHERE course_id = c.id)
			|| (SELECT string_agg(title || body_md, ',' ORDER BY id) FROM course_items WHERE course_id = c.id)
			|| (SELECT string_agg(prompt_md || coalesce(retired_at::text, ''), ',' ORDER BY id) FROM questions WHERE course_id = c.id)
			|| (SELECT count(*) FROM course_collaborators WHERE course_id = c.id)::text FROM courses c WHERE c.id = $1`, course).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := state()
	refused("reader", cc, writes)
	refused("reader", cc, ownerOnly)
	if after := state(); after != before {
		t.Errorf("a reader changed the course: %s -> %s", before, after)
	}

	// copy reads as read does (it copies into the collaborator's own
	// courses: internal/files/course_copy_share_test.go, M10-T04b).
	if rec := share(colleague.ID, "copy", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := decode[one](t, f.do("GET", base, "", cc)).Course; got.Access != "copy" {
		t.Errorf("copy access: %+v", got)
	}
	refused("copier", cc, writes)
	if after := state(); after != before {
		t.Errorf("a copier changed the course: %s -> %s", before, after)
	}

	// edit: the content and the bank, audited as the editor; not the
	// course's settings, the shares, the uploads, the AI drafts, rubrics or
	// the owner's classes.
	if rec := share(colleague.ID, "edit", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if got := f.audits(t, "course.share_changed"); len(got) != 2 || got[1] != fmt.Sprintf(`{"to": "edit", "from": "copy", "professor": %q}`, colleague.ID) {
		t.Errorf("course.share_changed: %v", got)
	}
	refused("editor", cc, ownerOnly)
	ok := func(want int, method, path, body string) string {
		t.Helper()
		rec := f.do(method, path, body, cc)
		if rec.Code != want {
			t.Errorf("editor %s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	ok(http.StatusOK, "PUT", base+"/syllabus", `{"syllabus_md":"Programme revu"}`)
	// The owner's class of the course hears the editor's change (content.updated).
	class := seedClass(t, f.owner, w.A.Org.ID, w.A.Professor.ID, uuid.MustParse(course))
	events := func() int {
		return count(t, f.owner, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "class:"+class.String(), courses.ContentUpdated)
	}
	ok(http.StatusOK, "PUT", base+"/sections/"+sec, `{"title":"Tris revus"}`)
	if n := events(); n != 1 {
		t.Errorf("content.updated after the editor's change: %d, want 1", n)
	}
	chapter := decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", fmt.Sprintf(`{"title":"Chapitre","parent_id":%q}`, sec), cc)).Section.ID.String()
	sec2 := decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", `{"title":"Graphes"}`, cc)).Section.ID.String()
	ok(http.StatusOK, "PUT", base+"/sections/order", fmt.Sprintf(`{"parent_id":null,"ids":[%q,%q]}`, sec2, sec))
	page2 := decode[itemResp](t, f.do("POST", base+"/sections/"+chapter+"/items", `{"kind":"page","title":"Dijkstra","body_md":"x"}`, cc)).Item.ID.String()
	ok(http.StatusOK, "PUT", base+"/items/"+item, `{"title":"Fusion revue","body_md":"Revu"}`)
	ok(http.StatusNoContent, "DELETE", base+"/items/"+page2, "")
	ok(http.StatusOK, "PUT", base+"/questions/"+qn, `{"prompt_md":"Un tas binaire est complet.","value":true}`)
	ok(http.StatusOK, "POST", base+"/questions/"+qn+"/retire", "")
	ok(http.StatusOK, "POST", base+"/questions/"+qn+"/restore", "")
	q2 := decode[questionResp](t, f.do("POST", base+"/questions", `{"kind":"true_false","prompt_md":"Nouvelle","value":false}`, cc)).Question.ID.String()
	ok(http.StatusNoContent, "DELETE", base+"/questions/"+q2, "")
	ok(http.StatusNoContent, "DELETE", base+"/sections/"+sec2, "")
	if got := decode[one](t, f.do("GET", base, "", w.ProfA)).Course; *got.SyllabusMD != "Programme revu" || got.Title != "Algo partagé" {
		t.Errorf("the owner reads: %+v", got)
	}
	if n := count(t, f.owner, `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND target_id = $2 AND action LIKE 'course.%'`, colleague.ID, course); n < 10 {
		t.Errorf("the editor's changes audited as them: %d rows", n)
	}
	// What the editor wrote is still the owner's (owner_id), never theirs.
	if n := count(t, f.owner, `SELECT (SELECT count(*) FROM course_sections WHERE owner_id = $1) + (SELECT count(*) FROM course_items WHERE owner_id = $1) + (SELECT count(*) FROM questions WHERE owner_id = $1)`, colleague.ID); n != 0 {
		t.Errorf("rows owned by the editor: %d", n)
	}

	// Another course's rows addressed under the shared course's id: 404,
	// nothing leaked or changed.
	for _, x := range []struct{ method, path, body string }{
		{"GET", base + "/sections/" + otherSec + "/items", ""},
		{"PUT", base + "/sections/" + otherSec, `{"title":"x"}`},
		{"DELETE", base + "/sections/" + otherSec, ""},
		{"POST", base + "/sections/" + otherSec + "/items", `{"kind":"page","title":"x","body_md":"x"}`},
		{"GET", base + "/items/" + otherItem, ""},
		{"PUT", base + "/items/" + otherItem, `{"title":"x","body_md":"x"}`},
		{"DELETE", base + "/items/" + otherItem, ""},
		{"GET", base + "/questions/" + otherQ, ""},
		{"PUT", base + "/questions/" + otherQ, `{"prompt_md":"x","value":false}`},
		{"DELETE", base + "/questions/" + otherQ, ""},
		{"POST", base + "/questions/" + otherQ + "/retire", ""},
	} {
		rec := f.do(x.method, x.path, x.body, cc)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "PRIVATE-") {
			t.Errorf("editor %s %s (another course's id): %d %s", x.method, x.path, rec.Code, rec.Body)
		}
	}
	if n := count(t, f.owner, `SELECT (SELECT count(*) FROM course_sections WHERE id = $1 AND title = 'PRIVATE-SECTION') + (SELECT count(*) FROM course_items WHERE id = $2 AND body_md = 'PRIVATE-PAGE') + (SELECT count(*) FROM questions WHERE id = $3 AND prompt_md = 'PRIVATE-Q' AND retired_at IS NULL)`, otherSec, otherItem, otherQ); n != 3 {
		t.Errorf("the other course changed: %d of 3 rows as they were", n)
	}

	// Content the owner's classes use: an editor's delete is 409
	// used_by_classes (it would cascade into those classes); content no class
	// uses is theirs to delete; the owner deletes either.
	release := func(section string, prereq *string) {
		t.Helper()
		mode := "visible"
		if prereq != nil {
			mode = "after_item"
		}
		if _, err := f.owner.Exec(ctx, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, prerequisite_item_id, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			class, w.A.Org.ID, section, mode, prereq, w.A.Professor.ID); err != nil {
			t.Fatal(err)
		}
	}
	inUse := func(path string) {
		t.Helper()
		if rec := f.do("DELETE", path, "", cc); rec.Code != http.StatusConflict || errCode(rec) != "used_by_classes" {
			t.Errorf("editor DELETE %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	release(sec, nil)
	inUse(base + "/sections/" + sec)
	inUse(base + "/items/" + item)
	newSection := func(title string) string {
		return decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", fmt.Sprintf(`{"title":%q}`, title), cc)).Section.ID.String()
	}
	newPage := func(section string) string {
		return decode[itemResp](t, f.do("POST", base+"/sections/"+section+"/items", `{"kind":"page","title":"P","body_md":"x"}`, cc)).Item.ID.String()
	}
	held, after := newSection("Prérequis"), newSection("Ensuite")
	pre := newPage(held)
	release(after, &pre) // held itself is not released: its item is a prerequisite
	inUse(base + "/items/" + pre)
	inUse(base + "/sections/" + held)
	inUse(base + "/sections/" + after)
	if n := count(t, f.owner, `SELECT count(*) FROM class_section_release WHERE class_id = $1`, class); n != 2 {
		t.Errorf("the refusals touched the releases: %d rows", n)
	}
	free := newSection("Libre")
	ok(http.StatusNoContent, "DELETE", base+"/items/"+newPage(free), "")
	ok(http.StatusNoContent, "DELETE", base+"/sections/"+free, "")
	for _, p := range []string{base + "/sections/" + after, base + "/sections/" + held} {
		if rec := f.do("DELETE", p, "", w.ProfA); rec.Code != http.StatusNoContent {
			t.Errorf("the owner's DELETE %s: %d %s", p, rec.Code, rec.Body)
		}
	}

	// Outsiders: another professor of the org, another org's, a student, the admin.
	for name, c := range map[string]*http.Cookie{"a professor of the org": stranger, "a professor of org B": w.ProfB} {
		for _, p := range append(reads, base+"/collaborators") {
			if rec := f.do("GET", p, "", c); rec.Code != http.StatusNotFound {
				t.Errorf("%s GET %s: %d", name, p, rec.Code)
			}
		}
		if rec := f.do("PUT", base+"/sections/"+sec, `{"title":"x"}`, c); rec.Code != http.StatusNotFound {
			t.Errorf("%s writes: %d", name, rec.Code)
		}
		if s := decode[page](t, f.do("GET", "/app/courses?shared=1", "", c)); len(s.Courses) != 0 {
			t.Errorf("%s's shared list: %+v", name, s)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if rec := f.do("GET", base, "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}

	// A membership disabled, or the shared org archived, changes nothing: a
	// course has no org and the share is between two professors (migration
	// 00112); the share stays live and active.
	unaffected := func(why, sql string) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, sql, w.A.Org.ID, colleague.ID); err != nil {
			t.Fatal(err)
		}
		if rec := f.do("GET", base, "", cc); rec.Code != http.StatusOK {
			t.Errorf("%s: the collaborator reads: %d", why, rec.Code)
		}
		if rec := f.do("PUT", base+"/sections/"+sec, `{"title":"Tris"}`, cc); rec.Code != http.StatusOK {
			t.Errorf("%s: the collaborator writes: %d %s", why, rec.Code, rec.Body)
		}
		if s := decode[page](t, f.do("GET", "/app/courses?shared=1", "", cc)); len(s.Courses) != 1 {
			t.Errorf("%s: shared list: %+v", why, s)
		}
		if l := decode[collaboratorsResp](t, f.do("GET", base+"/collaborators", "", w.ProfA)).Collaborators; len(l) != 1 || !l[0].Active {
			t.Errorf("%s: collaborators: %+v", why, l)
		}
	}
	unaffected("membership disabled", `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`)
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, colleague.ID); err != nil {
		t.Fatal(err)
	}
	unaffected("org archived", `UPDATE orgs SET archived_at = now() WHERE id = $1 AND $2::uuid IS NOT NULL`)
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	// The collaborator's account deactivated: the share is shown suspended and
	// the look-up no longer finds them; reactivated, all is back.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	if l := decode[collaboratorsResp](t, f.do("GET", base+"/collaborators", "", w.ProfA)).Collaborators; len(l) != 1 || l[0].Active {
		t.Errorf("the collaborator disabled: collaborators: %+v", l)
	}
	if code, p := lookup(colleague.Email, w.ProfA); code != http.StatusOK || p != nil {
		t.Errorf("the collaborator disabled: found: %+v", p)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	// The owner's account disabled (the collaborator's own cannot sign in).
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", base, "", cc); rec.Code != http.StatusNotFound {
		t.Errorf("the owner disabled: the collaborator reads: %d", rec.Code)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}

	// Unsharing ends the access at once; again, nothing to do.
	if rec := f.do("GET", base, "", cc); rec.Code != http.StatusOK {
		t.Fatalf("before the unshare: %d", rec.Code)
	}
	for range 2 {
		if rec := f.do("DELETE", base+"/collaborators/"+colleague.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
			t.Errorf("unshare: %d %s", rec.Code, rec.Body)
		}
	}
	if got := f.audits(t, "course.unshared"); len(got) != 1 || got[0] != fmt.Sprintf(`{"professor": %q}`, colleague.ID) {
		t.Errorf("course.unshared: %v", got)
	}
	for _, p := range reads {
		if rec := f.do("GET", p, "", cc); rec.Code != http.StatusNotFound {
			t.Errorf("after the unshare GET %s: %d", p, rec.Code)
		}
	}
	if s := decode[page](t, f.do("GET", "/app/courses?shared=1", "", cc)); len(s.Courses) != 0 {
		t.Errorf("after the unshare, shared list: %+v", s)
	}
}

// TestSharingAcrossOrgs (owner, 2026-11-20, migration 00112): a course is
// shared with a professor of another org, who shares no org with the owner:
// found by email, shared, reads (and edits at the edit role), sees it in
// "shared with me"; ending the share ends the access. A student is still
// never found.
func TestSharingAcrossOrgs(t *testing.T) {
	f := newShareFixture(t)
	w := f.world
	base := "/app/courses/" + decode[one](t, f.do("POST", "/app/courses", `{"title":"Entre universités","language":"fr"}`, w.ProfA)).Course.ID.String()
	sec := decode[struct{ Section courses.Section }](t, f.do("POST", base+"/sections", `{"title":"Intro"}`, w.ProfA)).Section.ID.String()

	rec := f.do("POST", base+"/collaborators/lookup", fmt.Sprintf(`{"email":%q}`, w.B.Professor.Email), w.ProfA)
	if p := decode[lookupResp](t, rec).Professor; rec.Code != http.StatusOK || p == nil || p.ID != w.B.Professor.ID {
		t.Fatalf("the other org's professor: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/collaborators/lookup", fmt.Sprintf(`{"email":%q}`, w.StudentA.Email), w.ProfA); strings.TrimSpace(rec.Body.String()) != `{"professor":null}` {
		t.Errorf("a student: %s", rec.Body)
	}
	if rec := f.do("GET", base, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Fatalf("before the share: %d", rec.Code)
	}
	if rec := f.do("PUT", base+"/collaborators/"+w.B.Professor.ID.String(), `{"role":"read"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("share across orgs: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", base, "", w.ProfB); rec.Code != http.StatusOK {
		t.Errorf("the reader of org B: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/sections/"+sec, `{"title":"x"}`, w.ProfB); rec.Code != http.StatusForbidden {
		t.Errorf("a reader writes: %d", rec.Code)
	}
	if s := decode[page](t, f.do("GET", "/app/courses?shared=1", "", w.ProfB)); len(s.Courses) != 1 {
		t.Errorf("shared with me: %+v", s)
	}
	if rec := f.do("PUT", base+"/collaborators/"+w.B.Professor.ID.String(), `{"role":"edit"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("change the role: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/sections/"+sec, `{"title":"Introduction"}`, w.ProfB); rec.Code != http.StatusOK {
		t.Errorf("an editor of org B: %d %s", rec.Code, rec.Body)
	}
	if l := decode[collaboratorsResp](t, f.do("GET", base+"/collaborators", "", w.ProfA)).Collaborators; len(l) != 1 || !l[0].Active {
		t.Errorf("collaborators: %+v", l)
	}
	if rec := f.do("DELETE", base+"/collaborators/"+w.B.Professor.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("unshare: %d", rec.Code)
	}
	if rec := f.do("GET", base, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("after the unshare: %d", rec.Code)
	}
}

// TestSharingIDOR: the sharing routes addressed by another owner's course,
// through the harness.
func TestSharingIDOR(t *testing.T) {
	f := newShareFixture(t)
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Cours de B","language":"fr"}`, w.ProfB)).Course.ID.String()
	base := "/app/courses/" + course
	authztest.RunIDOR(t, f.h, w.ProfA, []authztest.IDORCase{
		{Name: "list collaborators", Method: "GET", Path: base + "/collaborators", Leak: "Cours de B"},
		{Name: "lookup", Method: "POST", Path: base + "/collaborators/lookup", Body: `{"email":"prof@world-b.test"}`, Leak: "world-b"},
		{Name: "share", Method: "PUT", Path: base + "/collaborators/" + w.A.Professor.ID.String(), Body: `{"role":"edit"}`},
		{Name: "unshare", Method: "DELETE", Path: base + "/collaborators/" + w.A.Professor.ID.String()},
		{Name: "shared course", Method: "GET", Path: base, Leak: "Cours de B"},
	})
	// The control: the owner is served.
	if rec := f.do("GET", base+"/collaborators", "", w.ProfB); rec.Code != http.StatusOK {
		t.Errorf("the owner: %d", rec.Code)
	}
	if n := count(t, f.owner, `SELECT count(*) FROM course_collaborators`); n != 0 {
		t.Errorf("an attacker shared B's course: %d", n)
	}
}

// seedClass is a class of owner in org reading course, as the owner pool.
func seedClass(t *testing.T, pool *pgxpool.Pool, org, owner, course uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(pool)
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	c, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course, SemesterID: sem.ID, OwnerID: owner,
		Title: "L3", JoinCode: "SHARE234", DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}
