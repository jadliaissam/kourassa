package surveys_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
)

// The global surveys (SG-T02s, docs/plans/SURVEYS-GLOBAL.md).

const gbase = "/app/global-surveys"

// publicSurveys sets org A's switch.
func (f fixture) publicSurveys(t *testing.T, on bool) {
	t.Helper()
	f.exec(t, `UPDATE orgs SET public_surveys_enabled = $2 WHERE id = $1`, f.w.A.Org.ID, on)
}

// localIn is now + d in the org's zone, as the settings take it.
func localIn(d time.Duration) string {
	paris, _ := time.LoadLocation("Europe/Paris")
	return time.Now().Add(d).In(paris).Format("2006-01-02T15:04")
}

const day = 24 * time.Hour

// globalSettings is a global survey's settings body closing at closes
// ("" for none).
func globalSettings(title, closes string) string {
	if closes == "" {
		return fmt.Sprintf(`{"title":%q,"anonymous":true}`, title)
	}
	return fmt.Sprintf(`{"title":%q,"anonymous":true,"closes_at":%q}`, title, closes)
}

// newGlobal creates a global survey of professor A with testForm, valid
// for ten days: its path and view.
func (f fixture) newGlobal(t *testing.T, title string) (string, surveys.Survey) {
	t.Helper()
	sv := survey(t, f.do("POST", gbase, globalSettings(title, localIn(10*day)), f.w.ProfA), http.StatusCreated)
	base := gbase + "/" + sv.ID.String()
	return base, survey(t, f.do("PUT", base+"/form", testForm, f.w.ProfA), http.StatusOK)
}

// answer submits one public answer through token on a new device.
func (f fixture) answer(t *testing.T, token, answers string) {
	t.Helper()
	ps, dev := f.publicForm(t, token, nil)
	f.later()
	if rec := f.publicSubmit(token, ps, answers, dev, ""); rec.Code != http.StatusCreated {
		t.Fatalf("public submit: %d %s", rec.Code, rec.Body)
	}
}

func auditMeta(t *testing.T, f fixture, action string, target uuid.UUID) map[string]any {
	t.Helper()
	var raw string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = $1 AND target_id = $2 ORDER BY at DESC LIMIT 1`,
		action, target).Scan(&raw); err != nil {
		t.Fatalf("audit %s: %v", action, err)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(raw), &m)
	return m
}

func globalAudit(t *testing.T, m map[string]any) {
	t.Helper()
	if v, ok := m["class"]; !ok || v != nil || m["scope"] != "global" {
		t.Errorf("audit meta: %v", m)
	}
}

// TestGlobalSurveyLifecycle: create (the switch, the fixed settings, a
// template), the form, open (the validity date, the 366 days), the
// settings once open, access, list, close, duplicate, delete with every
// child row, and the bounds.
func TestGlobalSurveyLifecycle(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000})
	w := f.w

	// The org's switch: no global survey while it is off.
	want(t, f.do("POST", gbase, globalSettings("R", ""), w.ProfA), http.StatusConflict, "public_surveys_off")
	f.publicSurveys(t, true)

	// The fixed settings, refused naming the field.
	for body, field := range map[string]string{
		`{"title":"R"}`: "anonymous",
		`{"title":"R","anonymous":true,"allow_edit":true}`:                        "allow_edit",
		`{"title":"R","anonymous":true,"allow_draft":true}`:                       "allow_draft",
		`{"title":"R","anonymous":true,"max_responses":2}`:                        "max_responses",
		`{"title":"R","anonymous":true,"reminder_hours":24}`:                      "reminder_hours",
		`{"title":"R","anonymous":true,"group_ids":["` + uuid.NewString() + `"]}`: "group_ids",
	} {
		rec := f.do("POST", gbase, body, w.ProfA)
		want(t, rec, http.StatusBadRequest, "invalid_survey")
		if !strings.Contains(rec.Body.String(), field) {
			t.Errorf("%s: %s", body, rec.Body)
		}
	}
	want(t, f.do("POST", gbase, `{"title":"R","anonymous":true,"public_cap":0}`, w.ProfA), http.StatusBadRequest, "invalid_access")
	want(t, f.do("POST", gbase, `{"title":"R","anonymous":true,"opens_at":"2027-01-01T08:00","closes_at":"2028-02-01T08:00"}`, w.ProfA),
		http.StatusBadRequest, "invalid_survey")
	// The link's fields are a global create's only.
	class, _ := f.class(t, "L3 Info")
	cpath := fmt.Sprintf("/app/classes/%s/surveys", class)
	want(t, f.do("POST", cpath, `{"title":"R","public_cap":10}`, w.ProfA), http.StatusBadRequest, "invalid_survey")
	if n := f.count(t, `SELECT count(*) FROM surveys`); n != 0 {
		t.Fatalf("surveys after the refusals: %d", n)
	}

	sv := survey(t, f.do("POST", gbase, globalSettings("Recherche", ""), w.ProfA), http.StatusCreated)
	if sv.ClassID != nil || sv.Access != surveys.AccessPublic || sv.PublicLink == nil || sv.PublicLink.Cap != surveys.PublicDefaultCap ||
		!sv.PublicLink.ProofOfWork || sv.PublicLink.Answering || !sv.Anonymous || sv.AllowDraft || sv.AllowEdit || sv.MaxResponses != 1 ||
		sv.Status != surveys.StatusDraft || !sv.PublicAllowed {
		t.Fatalf("created: %+v %+v", sv, sv.PublicLink)
	}
	globalAudit(t, auditMeta(t, f, "survey.created", sv.ID))
	if n := f.count(t, `SELECT count(*) FROM surveys WHERE id = $1 AND scope = 'global' AND owner_id = $2 AND class_id IS NULL`, sv.ID, w.A.Professor.ID); n != 1 {
		t.Fatalf("stored: %d", n)
	}
	tpl := survey(t, f.do("POST", gbase, `{"anonymous":true,"template":"course_evaluation","locale":"fr","public_cap":50,"proof_of_work":false}`, w.ProfA),
		http.StatusCreated)
	if tpl.Title != "Évaluation du cours" || tpl.Counts.Questions == 0 || tpl.PublicLink.Cap != 50 || tpl.PublicLink.ProofOfWork {
		t.Errorf("template: %+v %+v", tpl, tpl.PublicLink)
	}

	base := gbase + "/" + sv.ID.String()
	survey(t, f.do("PUT", base+"/form", testForm, w.ProfA), http.StatusOK)
	inst := strings.Replace(testForm, `"required":true,`, `"required":true,"institutional_id":true,`, 1)
	want(t, f.do("PUT", base+"/form", inst, w.ProfA), http.StatusConflict, "public_forbidden_question")

	// Open: the validity date first, at most 366 days ahead.
	want(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusConflict, "closes_at_required")
	survey(t, f.do("PUT", base, globalSettings("Recherche", localIn(400*day)), w.ProfA), http.StatusOK) // a draft may hold it
	want(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusBadRequest, "invalid_survey")
	survey(t, f.do("PUT", base, globalSettings("Recherche", localIn(10*day)), w.ProfA), http.StatusOK)
	sv = survey(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusOK)
	if sv.State != surveys.StatusOpen || !sv.PublicLink.Answering {
		t.Fatalf("opened: %+v %+v", sv, sv.PublicLink)
	}
	globalAudit(t, auditMeta(t, f, "survey.opened", sv.ID))
	// Open: the date stays, within the bound, and the fixed settings hold.
	want(t, f.do("PUT", base, globalSettings("Recherche", ""), w.ProfA), http.StatusBadRequest, "closes_at_required")
	want(t, f.do("PUT", base, globalSettings("Recherche", localIn(400*day)), w.ProfA), http.StatusBadRequest, "invalid_survey")
	want(t, f.do("PUT", base, fmt.Sprintf(`{"title":"R","closes_at":%q}`, localIn(day)), w.ProfA), http.StatusBadRequest, "invalid_survey")
	want(t, f.do("PUT", base, fmt.Sprintf(`{"title":"R","anonymous":true,"closes_at":%q,"public_cap":3}`, localIn(day)), w.ProfA),
		http.StatusBadRequest, "invalid_survey")
	survey(t, f.do("PUT", base, globalSettings("Recherche", localIn(20*day)), w.ProfA), http.StatusOK)

	// Access: public only; the cap and the proof-of-work change.
	want(t, f.do("PUT", base+"/access", `{"access":"signin"}`, w.ProfA), http.StatusBadRequest, "invalid_access")
	want(t, f.do("PUT", base+"/access", `{"access":"both","public_cap":5}`, w.ProfA), http.StatusBadRequest, "invalid_access")
	sv = survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":10,"proof_of_work":false}`, w.ProfA), http.StatusOK)
	if sv.PublicLink.Cap != 10 || sv.PublicLink.ProofOfWork {
		t.Errorf("access: %+v", sv.PublicLink)
	}

	// The list: newest first, only the global ones.
	survey(t, f.do("POST", cpath, `{"title":"Classe"}`, w.ProfA), http.StatusCreated)
	rec := f.do("GET", gbase, "", w.ProfA)
	var list struct {
		Surveys       []surveys.Survey
		PublicAllowed bool `json:"public_allowed"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Surveys) != 2 || !list.PublicAllowed ||
		list.Surveys[0].ID != tpl.ID || list.Surveys[1].ID != sv.ID {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	// Close, then a copy: global, a draft, public with a new token.
	if c := survey(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusOK); c.State != surveys.StatusClosed {
		t.Errorf("closed: %s", c.State)
	}
	globalAudit(t, auditMeta(t, f, "survey.closed", sv.ID))
	// Closed: its validity date stays too.
	want(t, f.do("PUT", base, globalSettings("Recherche", ""), w.ProfA), http.StatusBadRequest, "closes_at_required")
	dup := survey(t, f.do("POST", base+"/duplicate", "", w.ProfA), http.StatusCreated)
	if dup.ClassID != nil || dup.Status != surveys.StatusDraft || dup.Access != surveys.AccessPublic || dup.PublicLink == nil ||
		dup.PublicLink.Token == sv.PublicLink.Token || dup.PublicLink.Cap != 10 || dup.ClosesAt != nil || dup.Counts.Questions != sv.Counts.Questions {
		t.Fatalf("duplicate: %+v %+v", dup, dup.PublicLink)
	}
	globalAudit(t, auditMeta(t, f, "survey.duplicated", dup.ID))

	// Reopened, answered, a recipe: the delete takes every child row.
	sv = survey(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusOK)
	f.answer(t, sv.PublicLink.Token, `{"name":"Anon","fav":"b","why":"oui"}`)
	if rec := f.do("POST", base+"/export/recipes", `{"name":"R","config":{"format":{}}}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatalf("recipe: %d %s", rec.Code, rec.Body)
	}
	children := []string{"survey_pages", "survey_questions", "survey_options", "survey_logic", "survey_responses", "survey_answers",
		"survey_public_devices", "survey_recipes"}
	for _, tb := range children {
		if n := f.count(t, `SELECT count(*) FROM `+tb+` WHERE survey_id = $1 AND class_id IS NULL`, sv.ID); n == 0 {
			t.Errorf("%s: no row before the delete", tb)
		}
	}
	if rec := f.do("DELETE", base, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	globalAudit(t, auditMeta(t, f, "survey.deleted", sv.ID))
	for _, tb := range append(children, "surveys") {
		col := "survey_id"
		if tb == "surveys" {
			col = "id"
		}
		if n := f.count(t, `SELECT count(*) FROM `+tb+` WHERE `+col+` = $1`, sv.ID); n != 0 {
			t.Errorf("%s after the delete: %d", tb, n)
		}
	}
	want(t, f.do("GET", base, "", w.ProfA), http.StatusNotFound, "not_found")

	// At most 20 open at once.
	dbase := gbase + "/" + dup.ID.String()
	survey(t, f.do("PUT", dbase, globalSettings("Copie", localIn(5*day)), w.ProfA), http.StatusOK)
	f.exec(t, `INSERT INTO surveys (id, org_id, scope, owner_id, title, status, opened_at, closes_at, access, public_token, public_cap, anonymous, allow_draft)
		SELECT gen_random_uuid(), $1, 'global', $2, 'x', 'open', now(), now() + interval '1 day', 'public', md5(random()::text), 10, true, false
		FROM generate_series(1, $3::int)`, w.A.Org.ID, w.A.Professor.ID, surveys.MaxOpenGlobal)
	want(t, f.do("POST", dbase+"/open", "", w.ProfA), http.StatusConflict, "too_many_open_surveys")
	f.exec(t, `UPDATE surveys SET status = 'closed' WHERE id = (SELECT id FROM surveys WHERE title = 'x' AND status = 'open' LIMIT 1)`)
	survey(t, f.do("POST", dbase+"/open", "", w.ProfA), http.StatusOK)
	// Another professor's open surveys are not counted against A's.
	_, cc := f.colleague(t, "global-bound-colleague")
	survey(t, f.do("POST", gbase, globalSettings("Sien", ""), cc), http.StatusCreated)

	// At most 200 per owner.
	n := f.count(t, `SELECT count(*) FROM surveys WHERE scope = 'global' AND owner_id = $1`, w.A.Professor.ID)
	f.exec(t, `INSERT INTO surveys (id, org_id, scope, owner_id, title, access, public_token, public_cap, anonymous, allow_draft)
		SELECT gen_random_uuid(), $1, 'global', $2, 'y', 'public', md5(random()::text), 10, true, false
		FROM generate_series(1, $3::int)`, w.A.Org.ID, w.A.Professor.ID, surveys.MaxSurveys-n)
	want(t, f.do("POST", gbase, globalSettings("R", ""), w.ProfA), http.StatusConflict, "too_many_surveys")
	want(t, f.do("POST", dbase+"/duplicate", "", w.ProfA), http.StatusConflict, "too_many_surveys")
	// A class's bound is its own.
	survey(t, f.do("POST", cpath, `{"title":"Classe 2"}`, w.ProfA), http.StatusCreated)
}

// TestGlobalSurveyIsolation: owner only. Another professor of the same org
// and another org get 404 on every route; a student and the admin 403;
// impersonation reads but never writes; a global id under a class base
// and the reverse 404; no respondents route; no student route; the
// read-only states answer 409 survey_read_only with the reason.
func TestGlobalSurveyIsolation(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000})
	w := f.w
	f.publicSurveys(t, true)
	base, sv := f.newGlobal(t, "Recherche")
	sv = survey(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusOK)
	f.answer(t, sv.PublicLink.Token, `{"name":"Anon"}`)
	var rid uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM survey_responses WHERE survey_id = $1`, sv.ID).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	var recipe struct{ Recipe struct{ ID uuid.UUID } }
	rec := f.do("POST", base+"/export/recipes", `{"name":"R","config":{"format":{}}}`, w.ProfA)
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &recipe) != nil {
		t.Fatalf("recipe: %d %s", rec.Code, rec.Body)
	}
	rp := base + "/export/recipes/" + recipe.Recipe.ID.String()
	routes := []struct{ m, p, body string }{
		{"GET", base, ""}, {"PUT", base, globalSettings("x", localIn(day))}, {"DELETE", base, ""},
		{"PUT", base + "/form", testForm}, {"PUT", base + "/access", `{"access":"public","public_cap":3}`},
		{"POST", base + "/public-link/token", ""}, {"PUT", base + "/public-link", `{"paused":true}`},
		{"POST", base + "/open", ""}, {"POST", base + "/close", ""}, {"POST", base + "/duplicate", ""},
		{"GET", base + "/results", ""}, {"GET", base + "/responses", ""}, {"GET", base + "/responses/" + rid.String(), ""},
		{"POST", base + "/export", `{"config":{"format":{}}}`}, {"POST", base + "/export/preview", `{}`},
		{"GET", base + "/export/recipes", ""}, {"POST", base + "/export/recipes", `{"name":"S","config":{"format":{}}}`},
		{"PUT", rp, `{"name":"S","config":{"format":{}}}`}, {"DELETE", rp, ""},
	}
	_, colleague := f.colleague(t, "global-colleague")
	for _, c := range routes {
		for name, ck := range map[string]*http.Cookie{"colleague": colleague, "other org": w.ProfB} {
			if rec := f.do(c.m, c.p, c.body, ck); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s %s: %d %s", name, c.m, c.p, rec.Code, rec.Body)
			}
		}
		for name, ck := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
			if rec := f.do(c.m, c.p, c.body, ck); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d %s", name, c.m, c.p, rec.Code, rec.Body)
			}
		}
	}
	// The others' lists: not there; their recipes: not A's.
	for _, ck := range []*http.Cookie{colleague, w.ProfB} {
		if rec := f.do("GET", gbase, "", ck); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), sv.ID.String()) {
			t.Errorf("another list: %d %s", rec.Code, rec.Body)
		}
		if rec := f.do("GET", "/app/surveys/export-recipes", "", ck); strings.Contains(rec.Body.String(), recipe.Recipe.ID.String()) {
			t.Errorf("another's recipes: %s", rec.Body)
		}
	}
	// A's recipe is not the colleague's to copy.
	csv := survey(t, f.do("POST", gbase, globalSettings("Sien", ""), colleague), http.StatusCreated)
	want(t, f.do("POST", gbase+"/"+csv.ID.String()+"/export/recipes", `{"name":"Copie","from":"`+recipe.Recipe.ID.String()+`"}`, colleague),
		http.StatusNotFound, "not_found")
	want(t, f.do("POST", gbase, globalSettings("x", ""), w.StudentAC), http.StatusForbidden, "forbidden")
	want(t, f.do("GET", gbase, "", w.AdminC), http.StatusForbidden, "forbidden")

	// Impersonation reads, never writes.
	w.EnsureImpersonation(t)
	survey(t, f.do("GET", base, "", w.ImpersonatingA), http.StatusOK)
	for _, c := range []struct{ m, p, body string }{
		{"POST", gbase, globalSettings("x", "")}, {"PUT", base + "/form", testForm}, {"POST", base + "/close", ""}, {"DELETE", base, ""},
	} {
		want(t, f.do(c.m, c.p, c.body, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	}

	// The bases do not cross; no respondents route.
	class, _ := f.class(t, "L3 Info")
	cpath := fmt.Sprintf("/app/classes/%s/surveys", class)
	want(t, f.do("GET", cpath+"/"+sv.ID.String(), "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, f.do("POST", cpath+"/"+sv.ID.String()+"/close", "", w.ProfA), http.StatusNotFound, "not_found")
	cls := f.newSurvey(t, class, "")
	cid := cls[strings.LastIndexByte(cls, '/')+1:]
	want(t, f.do("GET", gbase+"/"+cid, "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, f.do("DELETE", gbase+"/"+cid, "", w.ProfA), http.StatusNotFound, "not_found")
	if rec := f.do("GET", base+"/respondents", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("respondents: %d", rec.Code)
	}
	// No student route lists it, or reads it.
	if l := myList(t, f.do("GET", meOf(cpath), "", w.StudentAC)); len(l) != 0 {
		t.Errorf("student list: %+v", l)
	}
	want(t, f.do("GET", meOf(cpath)+"/"+sv.ID.String(), "", w.StudentAC), http.StatusNotFound, "not_found")

	// Read-only: the org archived. Writes 409 with the reason; reads and
	// the export work; the link stops.
	writes := []struct{ m, p, body string }{
		{"POST", gbase, globalSettings("x", "")}, {"PUT", base, globalSettings("x", localIn(day))}, {"PUT", base + "/form", testForm},
		{"POST", base + "/close", ""}, {"PUT", base + "/public-link", `{"paused":true}`}, {"DELETE", base, ""},
		{"POST", base + "/export/recipes", `{"name":"S","config":{"format":{}}}`},
	}
	f.exec(t, `UPDATE orgs SET archived_at = now() WHERE id = $1`, w.A.Org.ID)
	for _, c := range writes {
		rec := f.do(c.m, c.p, c.body, w.ProfA)
		if rec.Code != http.StatusConflict || errCode(rec) != "survey_read_only" || !strings.Contains(rec.Body.String(), "org_archived") {
			t.Errorf("archived %s %s: %d %s", c.m, c.p, rec.Code, rec.Body)
		}
	}
	survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK)
	if rec := f.do("POST", base+"/export", `{"config":{"format":{}}}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived export: %d %s", rec.Code, rec.Body)
	}
	want(t, f.do("GET", "/public/surveys/"+sv.PublicLink.Token, "", nil), http.StatusNotFound, "not_found")
	f.exec(t, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, w.A.Org.ID)
	f.publicForm(t, sv.PublicLink.Token, nil)

	// The owner's membership ended: the session leaves the org (404 on
	// every route) and the link stops.
	f.exec(t, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID)
	for _, c := range append(writes, struct{ m, p, body string }{"GET", base, ""}) {
		if rec := f.do(c.m, c.p, c.body, w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("membership ended %s %s: %d %s", c.m, c.p, rec.Code, rec.Body)
		}
	}
	want(t, f.do("GET", "/public/surveys/"+sv.PublicLink.Token, "", nil), http.StatusNotFound, "not_found")
	f.exec(t, `UPDATE org_memberships SET status = 'active' WHERE org_id = $1 AND professor_id = $2`, w.A.Org.ID, w.A.Professor.ID)
	f.publicForm(t, sv.PublicLink.Token, nil)
}

// TestGlobalSurveyPublic: the link of a global survey end to end: an
// anonymous answer with no account, the device rule, the cap, pause,
// a regenerated token, the org's switch (the link 404; create, open and
// resume 409; a draft stays editable).
func TestGlobalSurveyPublic(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000})
	w := f.w
	f.publicSurveys(t, true)
	base, sv := f.newGlobal(t, "Recherche")
	token := sv.PublicLink.Token
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found") // a draft
	survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":2}`, w.ProfA), http.StatusOK)
	f.open(t, base)

	// An anonymous answer: no member, no account; the device answers once.
	ps, dev := f.publicForm(t, token, nil)
	if ps.Title != "Recherche" || ps.PowBits == 0 {
		t.Errorf("public form: %+v", ps)
	}
	f.later()
	want(t, f.publicSubmit(token, ps, `{"name":"Anon","age":30}`, dev, ""), http.StatusCreated, "")
	ps2, _ := f.publicForm(t, token, dev)
	f.later()
	want(t, f.publicSubmit(token, ps2, `{"name":"Again"}`, dev, ""), http.StatusConflict, "already_answered")
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE survey_id = $1 AND source = 'public' AND member_id IS NULL AND class_id IS NULL`, sv.ID); n != 1 {
		t.Errorf("responses: %d", n)
	}
	if n := f.count(t, `SELECT (SELECT count(*) FROM survey_respondents) + (SELECT count(*) FROM survey_drafts)`); n != 0 {
		t.Errorf("respondents or drafts: %d", n)
	}

	// Pause, resume, regenerate.
	survey(t, f.do("PUT", base+"/public-link", `{"paused":true}`, w.ProfA), http.StatusOK)
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found")
	survey(t, f.do("PUT", base+"/public-link", `{"paused":false}`, w.ProfA), http.StatusOK)
	f.publicForm(t, token, nil)
	sv = survey(t, f.do("POST", base+"/public-link/token", "", w.ProfA), http.StatusOK)
	if sv.PublicLink.Token == token {
		t.Fatal("same token")
	}
	globalAudit(t, auditMeta(t, f, "survey.public_link_regenerated", sv.ID))
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found")
	token = sv.PublicLink.Token

	// The cap (2): the second answer fills it, then the link answers 404.
	f.answer(t, token, `{"name":"Deux"}`)
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found")
	if s := survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK); s.Counts.Public != 2 || s.Counts.Class != 0 || s.PublicLink.Answering {
		t.Errorf("full: %+v", s.Counts)
	}
	survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":10}`, w.ProfA), http.StatusOK)
	f.publicForm(t, token, nil)

	// The org's switch off: the link 404; create, open, resume and a copy
	// 409; a draft and the cap stay editable; the close works.
	draft, _ := f.newGlobal(t, "Brouillon")
	f.publicSurveys(t, false)
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found")
	want(t, f.do("POST", gbase, globalSettings("x", ""), w.ProfA), http.StatusConflict, "public_surveys_off")
	want(t, f.do("POST", draft+"/open", "", w.ProfA), http.StatusConflict, "public_surveys_off")
	want(t, f.do("POST", base+"/duplicate", "", w.ProfA), http.StatusConflict, "public_surveys_off")
	survey(t, f.do("PUT", draft, globalSettings("Brouillon 2", localIn(3*day)), w.ProfA), http.StatusOK)
	survey(t, f.do("PUT", draft+"/form", testForm, w.ProfA), http.StatusOK)
	survey(t, f.do("PUT", draft+"/access", `{"access":"public","public_cap":20}`, w.ProfA), http.StatusOK)
	survey(t, f.do("PUT", base+"/public-link", `{"paused":true}`, w.ProfA), http.StatusOK)
	want(t, f.do("PUT", base+"/public-link", `{"paused":false}`, w.ProfA), http.StatusConflict, "public_surveys_off")
	if rec := f.do("GET", gbase, "", w.ProfA); !strings.Contains(rec.Body.String(), `"public_allowed":false`) {
		t.Errorf("list while off: %s", rec.Body)
	}
	f.publicSurveys(t, true)
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found") // still paused
	survey(t, f.do("PUT", base+"/public-link", `{"paused":false}`, w.ProfA), http.StatusOK)
	f.publicForm(t, token, nil)
	survey(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusOK)
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found")
}

// TestGlobalSurveyResultsExport: no floor (one response shows), the
// group filter refused, the counts with no class, the export's file name
// and audit, and a recipe copied across scopes and listed.
func TestGlobalSurveyResultsExport(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000})
	w := f.w
	f.publicSurveys(t, true)
	base, sv := f.newGlobal(t, "Étude sommeil")
	sv = survey(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusOK)
	// One response: shown at once (a sondage has no floor).
	f.answer(t, sv.PublicLink.Token, `{"name":"Secret0","age":20}`)
	r := results(t, f.do("GET", base+"/results", "", w.ProfA))
	if c := r.Counts; c.Responses != 1 || c.Anonymous != 1 || c.Withheld != 0 || c.Class != 0 || c.Targeted != 0 || c.Respondents != 0 || c.Rate != nil {
		t.Errorf("counts with one response: %+v", c)
	}
	if r.MinAnonymous != 1 {
		t.Errorf("floor: %d", r.MinAnonymous)
	}
	if q := question(t, r, "name"); q.Answered != 1 {
		t.Errorf("name with one response: %+v", q)
	}
	l := responses(t, f.do("GET", base+"/responses", "", w.ProfA))
	if len(l.Responses) != 1 || l.Counts.Withheld != 0 {
		t.Fatalf("list with one response: %+v", l)
	}
	single := f.do("GET", base+"/responses/"+l.Responses[0].ID.String(), "", w.ProfA)
	if single.Code != http.StatusOK {
		t.Errorf("single response: %d %s", single.Code, single.Body)
	}
	if recs := readJSON(t, f.do("POST", base+"/export", `{"config":{"format":{"type":"json"}}}`, w.ProfA)); len(recs) != 1 {
		t.Errorf("export with one response: %+v", recs)
	}
	want(t, f.do("GET", base+"/results?group="+uuid.NewString(), "", w.ProfA), http.StatusBadRequest, "invalid_filter")
	want(t, f.do("POST", base+"/export?group="+uuid.NewString(), `{"config":{"format":{}}}`, w.ProfA), http.StatusBadRequest, "invalid_filter")
	results(t, f.do("GET", base+"/results?source=public", "", w.ProfA))

	// Five: the export is named after the title.
	for i := 1; i < 5; i++ {
		f.answer(t, sv.PublicLink.Token, fmt.Sprintf(`{"name":"Secret%d","age":%d}`, i, 20+i))
	}
	r = results(t, f.do("GET", base+"/results", "", w.ProfA))
	if c := r.Counts; c.Responses != 5 || c.Withheld != 0 || c.Public != 5 {
		t.Errorf("counts with five: %+v", c)
	}
	if q := question(t, r, "name"); q.Answered != 5 {
		t.Errorf("name with five: %+v", q)
	}
	rec := f.do("POST", base+"/export", `{"config":{"format":{"type":"csv"}}}`, w.ProfA)
	if rows := readCSV(t, rec, ','); len(rows) != 6 {
		t.Errorf("csv rows: %d", len(rows))
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="Etude-sommeil_enquete_`) || strings.Contains(cd, "semester") {
		t.Errorf("file name: %s", cd)
	}
	globalAudit(t, auditMeta(t, f, "survey.exported", sv.ID))
	if p := previewOf(t, f.do("POST", base+"/export/preview", `{}`, w.ProfA)); p.TotalRows != 5 {
		t.Errorf("preview: %+v", p)
	}

	// A recipe across the scopes, both ways; the caller's list has both.
	class, _ := f.class(t, "L3 Info")
	cbase := f.newSurvey(t, class, "")
	type recipe struct{ ID uuid.UUID }
	one := func(path, body string) recipe {
		t.Helper()
		rec := f.do("POST", path+"/export/recipes", body, w.ProfA)
		var v struct{ Recipe recipe }
		if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
			t.Fatalf("recipe: %d %s", rec.Code, rec.Body)
		}
		return v.Recipe
	}
	cfg := `{"columns":[{"source":"name","name":"Nom"},{"source":"age"}],"format":{"type":"json"}}`
	cr := one(cbase, `{"name":"Classe","config":`+cfg+`}`)
	gr := one(base, `{"name":"Copie","from":"`+cr.ID.String()+`"}`)
	one(cbase, `{"name":"Retour","from":"`+gr.ID.String()+`"}`)
	recs := readJSON(t, f.do("POST", base+"/export", `{"recipe_id":"`+gr.ID.String()+`"}`, w.ProfA))
	if len(recs) != 5 || len(recs[0]) != 2 {
		t.Errorf("with the copied recipe: %+v", recs)
	}
	rec = f.do("GET", "/app/surveys/export-recipes", "", w.ProfA)
	var mine struct{ Recipes []surveys.MyRecipe }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &mine) != nil || len(mine.Recipes) != 3 {
		t.Fatalf("my recipes: %d %s", rec.Code, rec.Body)
	}
	for _, x := range mine.Recipes {
		switch x.ID {
		case gr.ID:
			if x.ClassID != nil || x.ClassTitle != nil || x.SurveyID != sv.ID {
				t.Errorf("global recipe: %+v", x)
			}
		default:
			if x.ClassID == nil || *x.ClassID != class || x.ClassTitle == nil || *x.ClassTitle != "L3 Info" {
				t.Errorf("class recipe: %+v", x)
			}
		}
	}
	if !strings.Contains(rec.Body.String(), `"class_title":null`) {
		t.Errorf("class_title not null: %s", rec.Body)
	}
	globalAudit(t, auditMeta(t, f, "survey.recipe_created", gr.ID))
}

// TestGlobalSurveyJobs: the auto-close at the validity end tells the
// owner once (no class, scope global); a global survey has no opening
// notice and no reminder.
func TestGlobalSurveyJobs(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000})
	w := f.w
	ctx := context.Background()
	f.publicSurveys(t, true)
	f.class(t, "L3 Info") // student A is a member: never told
	base, sv := f.newGlobal(t, "Recherche")
	run := func() {
		t.Helper()
		if err := f.svc.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// A scheduled opening: nobody is told when it comes.
	f.exec(t, `UPDATE surveys SET opens_at = now() + interval '1 hour' WHERE id = $1`, sv.ID)
	sv = survey(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusOK)
	if sv.State != "scheduled" {
		t.Errorf("state: %s", sv.State)
	}
	f.exec(t, `UPDATE surveys SET opens_at = now() - interval '1 minute' WHERE id = $1`, sv.ID)
	run()
	f.answer(t, sv.PublicLink.Token, `{"name":"Anon"}`)
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE kind IN ($1, $2)`, notify.SurveyOpened, notify.SurveyReminder); n != 0 {
		t.Errorf("opening or reminder notices: %d", n)
	}

	// The validity end: closed, the owner told once.
	before := audits(t, f, "survey.closed")
	f.exec(t, `UPDATE surveys SET closes_at = now() - interval '1 minute' WHERE id = $1`, sv.ID)
	run()
	run()
	if n := f.count(t, `SELECT count(*) FROM surveys WHERE id = $1 AND status = 'closed' AND close_notified_at IS NOT NULL`, sv.ID); n != 1 {
		t.Errorf("not closed: %d", n)
	}
	ps := nt.Payloads(t, f.owner, w.A.Professor.ID, notify.SurveyClosed)
	if len(ps) != 1 {
		t.Fatalf("closing notices: %+v", ps)
	}
	p := ps[0]
	nt.Keys(t, p, "class", "class_title", "survey", "survey_title", "scope", "responses", "class_responses", "public_responses")
	if p["class"] != nil || p["class_title"] != nil || p["scope"] != "global" || p["survey"] != sv.ID.String() || p["survey_title"] != "Recherche" ||
		fmt.Sprint(p["responses"]) != "1" || fmt.Sprint(p["class_responses"]) != "0" || fmt.Sprint(p["public_responses"]) != "1" {
		t.Errorf("closing notice: %+v", p)
	}
	if audits(t, f, "survey.closed") != before+1 {
		t.Error("closing not audited once")
	}
	m := auditMeta(t, f, "survey.closed", sv.ID)
	globalAudit(t, m)
	if m["reason"] != "due" {
		t.Errorf("closing audit: %v", m)
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE account_id <> $1`, w.A.Professor.ID); n != 0 {
		t.Errorf("others told: %d", n)
	}
}

// TestGlobalSurveyDataRights: a student's member delete, merge and purge
// leave a global survey's rows untouched.
func TestGlobalSurveyDataRights(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 1000, SubmitPerIPMin: 1000})
	w := f.w
	ctx := context.Background()
	f.publicSurveys(t, true)
	class, member := f.class(t, "L3 Info")
	base, sv := f.newGlobal(t, "Recherche")
	sv = survey(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusOK)
	f.answer(t, sv.PublicLink.Token, `{"name":"Anon","fav":"b","why":"oui"}`)
	rows := func() int {
		return f.count(t, `SELECT (SELECT count(*) FROM survey_responses WHERE survey_id = $1) + (SELECT count(*) FROM survey_answers WHERE survey_id = $1)
			+ (SELECT count(*) FROM survey_public_devices WHERE survey_id = $1) + (SELECT count(*) FROM survey_questions WHERE survey_id = $1)`, sv.ID)
	}
	n := rows()
	org := w.A.Org.ID
	var res string
	if err := f.owner.QueryRow(ctx, `SELECT app_delete_class_member($1, $2, $3, $4)::text`, org, class, member, w.A.Professor.ID).Scan(&res); err != nil ||
		strings.Contains(res, "error") {
		t.Fatalf("member delete: %s %v", res, err)
	}
	keep, absorb := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'K'), ($4, 'student', $2, $5, 'X')`,
		keep, org, keep.String()+"@etu.test", absorb, absorb.String()+"@etu.test")
	if err := f.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)::text`, org, keep, absorb, w.Admin.ID).Scan(&res); err != nil ||
		strings.Contains(res, "error") {
		t.Fatalf("merge: %s %v", res, err)
	}
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, w.StudentA.ID)
	var former *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, w.StudentA.ID).Scan(&former); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if got := rows(); got != n || n == 0 {
		t.Errorf("global rows: %d, then %d", n, got)
	}
	survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK)
}
