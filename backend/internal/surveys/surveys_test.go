package surveys_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/bits"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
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
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/orgs"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	w     *authztest.World
	// skew moves the service's clock (the form token's minimum fill time).
	mu   *sync.Mutex
	skew *time.Duration
	// queries counts the statements the survey service sends.
	queries *testdb.QueryCounter
	// svc runs the timed steps (SV-T02s); api is the request pool.
	svc *surveys.Service
	api *pgxpool.Pool
}

const powBits = 8

// newFixture: the survey and org routes; org A in Europe/Paris.
func newFixture(t *testing.T, cfg surveys.Config) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	if cfg.PowBits == 0 {
		cfg.PowBits = powBits
	}
	counted, queries := testdb.Counting(t, api)
	f := fixture{h: mux, owner: owner, w: authztest.NewWorld(t, authn, owner), mu: &sync.Mutex{}, skew: new(time.Duration), queries: queries, api: api}
	f.svc = surveys.New(counted, cfg).WithClock(func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return time.Now().Add(*f.skew)
	})
	f.svc.Routes(reg)
	orgs.New(api, files.New(api, nil, files.Limits{})).Routes(reg)
	f.exec(t, `UPDATE orgs SET timezone = 'Europe/Paris'`)
	return f
}

// later moves the clock past the form token's minimum fill time.
func (f fixture) later() {
	f.mu.Lock()
	*f.skew += 4 * time.Second
	f.mu.Unlock()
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

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// fields lists an invalid_answers body's refusals as key[/item]:code.
func fields(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_answers" {
		t.Fatalf("want 400 invalid_answers, got %d %s", rec.Code, rec.Body)
	}
	var b struct {
		Error struct{ Fields []surveys.FieldError } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	var out []string
	for _, e := range b.Error.Fields {
		k := e.Key
		if e.Item != "" {
			k += "/" + e.Item
		}
		out = append(out, k+":"+e.Code)
	}
	return strings.Join(out, ",")
}

func want(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || (code != "" && errCode(rec) != code) {
		t.Fatalf("want %d %s, got %d %s", status, code, rec.Code, rec.Body)
	}
}

// class makes a class of org A's professor with student A an active member.
func (f fixture) class(t *testing.T, title string) (class, member uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	var semID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&semID); err != nil {
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 5, 0)})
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
		Title: title, JoinCode: joinCode(), DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	member = db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, cl.ID, f.w.StudentA.ID)
	return cl.ID, member
}

// joinCode is a random class join code.
func joinCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	id := uuid.New()
	b := make([]byte, 8)
	for i := range b {
		b[i] = alphabet[int(id[i])%len(alphabet)]
	}
	return string(b)
}

// student signs in a new student of org A, a member of class with status.
func (f fixture) student(t *testing.T, class uuid.UUID, status string) (account, member uuid.UUID, c *http.Cookie) {
	t.Helper()
	account, member = uuid.New(), uuid.New()
	token := "student-session-token-" + uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'S')`, account, f.w.A.Org.ID, account.String()+"@etu.test")
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, account, token, f.w.A.Org.ID)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, member, f.w.A.Org.ID, class, account, status)
	return account, member, &http.Cookie{Name: auth.CookieName, Value: token}
}

func survey(t *testing.T, rec *httptest.ResponseRecorder, status int) surveys.Survey {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("want %d, got %d %s", status, rec.Code, rec.Body)
	}
	var v struct{ Survey surveys.Survey }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v.Survey
}

func mine(t *testing.T, rec *httptest.ResponseRecorder, status int) surveys.StudentSurvey {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("want %d, got %d %s", status, rec.Code, rec.Body)
	}
	var v struct{ Survey surveys.StudentSurvey }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return v.Survey
}

func myList(t *testing.T, rec *httptest.ResponseRecorder) []surveys.StudentSurvey {
	t.Helper()
	var v struct{ Surveys []surveys.StudentSurvey }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	return v.Surveys
}

// testForm: five questions, one with a show rule.
const testForm = `{"pages":[{"title":"P1","questions":[
	{"key":"name","type":"short_text","label":"Nom","required":true,"settings":{"max_length":50}},
	{"key":"age","type":"number","label":"Âge","settings":{"integer":true,"min":15,"max":99}},
	{"key":"fav","type":"single_choice","label":"Préféré","options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]},
	{"key":"why","type":"long_text","label":"Pourquoi","logic":{"action":"show","when":{"question":"fav","op":"equals","value":"b"}}},
	{"key":"grid","type":"likert","label":"G","rows":[{"value":"r1","label":"R1"},{"value":"r2","label":"R2"}],"options":[{"value":"1","label":"1"},{"value":"2","label":"2"}]}
]}]}`

// newSurvey creates a survey with testForm in class; settings is a JSON
// object of extra settings fields (or "").
func (f fixture) newSurvey(t *testing.T, class uuid.UUID, settings string) string {
	t.Helper()
	body := `{"title":"Avis"}`
	if settings != "" {
		body = `{"title":"Avis",` + strings.TrimPrefix(settings, "{")
	}
	sv := survey(t, f.do("POST", fmt.Sprintf("/app/classes/%s/surveys", class), body, f.w.ProfA), http.StatusCreated)
	base := fmt.Sprintf("/app/classes/%s/surveys/%s", class, sv.ID)
	survey(t, f.do("PUT", base+"/form", testForm, f.w.ProfA), http.StatusOK)
	return base
}

func (f fixture) open(t *testing.T, base string) surveys.Survey {
	t.Helper()
	return survey(t, f.do("POST", base+"/open", "", f.w.ProfA), http.StatusOK)
}

// meOf is a professor's survey path as its student path.
func meOf(base string) string { return strings.Replace(base, "/app/classes/", "/app/me/classes/", 1) }

func audits(t *testing.T, f fixture, action string) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM audit_log WHERE action = $1`, action)
}

// TestSurveyProfessor (SV-T01s): the professor's routes: create (blank and
// from a template), list, read, settings, form, open and close, duplicate,
// delete, the bounds, the lock once answered and the audit.
func TestSurveyProfessor(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	path := fmt.Sprintf("/app/classes/%s/surveys", class)

	rec := f.do("GET", "/app/surveys/templates?locale=ar", "", w.ProfA)
	var tl struct {
		Templates []struct {
			Key, Title string
			Questions  int
		}
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &tl) != nil || len(tl.Templates) != 3 || tl.Templates[0].Title != "تقييم المقرر" || tl.Templates[0].Questions == 0 {
		t.Fatalf("templates: %d %s", rec.Code, rec.Body)
	}

	want(t, f.do("POST", path, `{"title":""}`, w.ProfA), http.StatusBadRequest, "invalid_survey")
	want(t, f.do("POST", path, `{"title":"x","template":"nope"}`, w.ProfA), http.StatusBadRequest, "unknown_template")
	blank := survey(t, f.do("POST", path, `{"title":"  Avis  "}`, w.ProfA), http.StatusCreated)
	if blank.Title != "Avis" || blank.Status != "draft" || blank.State != "draft" || blank.Access != "signin" || blank.PublicLink != nil ||
		blank.MaxResponses != 1 || !blank.AllowDraft || blank.Timezone != "Europe/Paris" || len(blank.Form.Pages) != 1 || len(blank.Form.Pages[0].Questions) != 0 {
		t.Fatalf("blank survey: %+v", blank)
	}
	tpl := survey(t, f.do("POST", path, `{"template":"course_evaluation","locale":"fr"}`, w.ProfA), http.StatusCreated)
	if tpl.Title != "Évaluation du cours" || tpl.Template == nil || *tpl.Template != "course_evaluation" || tpl.Counts.Questions < 3 {
		t.Fatalf("template survey: %+v", tpl)
	}
	for _, k := range []string{"midterm_feedback", "exit_ticket"} {
		for _, loc := range []string{"fr", "ar"} {
			survey(t, f.do("POST", path, fmt.Sprintf(`{"template":%q,"locale":%q}`, k, loc), w.ProfA), http.StatusCreated)
		}
	}
	rec = f.do("GET", path, "", w.ProfA)
	var lst struct {
		Surveys       []surveys.Survey
		PublicAllowed bool `json:"public_allowed"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &lst) != nil || len(lst.Surveys) != 6 || lst.PublicAllowed || lst.Surveys[0].Form != nil {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("list is cacheable")
	}

	base := path + "/" + blank.ID.String()
	// Opening an empty survey is refused.
	want(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusConflict, "empty_survey")
	want(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusConflict, "not_open")

	// Settings.
	for body, code := range map[string]string{
		`{"title":"A","opens_at":"2027-01-02T10:00","closes_at":"2027-01-01T10:00"}`: "invalid_survey",
		`{"title":"A","opens_at":"02/01/2027"}`:                                      "invalid_survey",
		`{"title":"A","anonymous":true,"allow_edit":true}`:                           "invalid_survey",
		`{"title":"A","max_responses":21}`:                                           "invalid_survey",
		`{"title":"A","reminder_hours":0}`:                                           "invalid_survey",
		`{"title":"A","group_ids":["` + uuid.NewString() + `"]}`:                     "unknown_group",
		`{"title":"A","template":"exit_ticket"}`:                                     "invalid_survey",
	} {
		want(t, f.do("PUT", base, body, w.ProfA), http.StatusBadRequest, code)
	}
	sv := survey(t, f.do("PUT", base, `{"title":"Avis 2","description":"**md**","opens_at":"2026-01-01T08:00","closes_at":null,"max_responses":3,"allow_draft":false,"reminder_hours":24}`, w.ProfA), http.StatusOK)
	if sv.Title != "Avis 2" || sv.MaxResponses != 3 || sv.AllowDraft || sv.ReminderHours == nil || *sv.ReminderHours != 24 ||
		sv.OpensAt == nil || !sv.OpensAt.Equal(time.Date(2026, 1, 1, 7, 0, 0, 0, time.UTC)) { // the org's wall clock (Paris, UTC+1)
		t.Fatalf("settings: %+v", sv)
	}

	// The form.
	rec = f.do("PUT", base+"/form", `{"pages":[{"questions":[{"type":"number","label":"N","settings":{"pattern":"x"}}]}]}`, w.ProfA)
	want(t, rec, http.StatusBadRequest, "invalid_form")
	if !strings.Contains(rec.Body.String(), "pages[0].questions[0].settings.pattern") {
		t.Errorf("invalid_form names no path: %s", rec.Body)
	}
	want(t, f.do("PUT", base+"/form", `{"pages":[{"id":"`+uuid.NewString()+`","questions":[]}]}`, w.ProfA), http.StatusBadRequest, "invalid_form")
	sv = survey(t, f.do("PUT", base+"/form", testForm, w.ProfA), http.StatusOK)
	qs := sv.Form.Pages[0].Questions
	if len(qs) != 5 || qs[3].Logic == nil || qs[3].Logic.When.Question != "fav" || qs[0].ID == nil || len(qs[4].Rows) != 2 || sv.Counts.Questions != 5 {
		t.Fatalf("form: %+v", sv.Form)
	}
	// Ids given back keep the items: a reorder is a replace with the same ids.
	formJSON, _ := json.Marshal(sv.Form)
	sv2 := survey(t, f.do("PUT", base+"/form", string(formJSON), w.ProfA), http.StatusOK)
	if *sv2.Form.Pages[0].Questions[0].ID != *qs[0].ID {
		t.Error("a kept question changed id")
	}

	// Open: the targeted students are told once.
	sv = f.open(t, base)
	if sv.Status != "open" || sv.State != "open" || sv.OpenedAt == nil {
		t.Fatalf("open: %+v", sv)
	}
	if p := nt.Payloads(t, f.owner, w.StudentA.ID, notify.SurveyOpened); len(p) != 1 {
		t.Fatalf("survey.opened: %d", len(p))
	} else {
		nt.Keys(t, p[0], "class", "class_title", "survey", "survey_title")
	}
	f.open(t, base) // idempotent
	sv = survey(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusOK)
	if sv.Status != "closed" || sv.ClosedAt == nil {
		t.Fatalf("close: %+v", sv)
	}
	survey(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusOK)
	if sv = f.open(t, base); sv.Status != "open" || sv.ClosedAt != nil {
		t.Fatalf("reopen: %+v", sv)
	}
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.SurveyOpened)); n != 1 {
		t.Errorf("reopening told again: %d", n)
	}

	// A scheduled opening is not told now (the job of SV-T02s does).
	sched := f.newSurvey(t, class, `{"opens_at":"2099-01-01T08:00"}`)
	if sv = f.open(t, sched); sv.State != "scheduled" {
		t.Errorf("scheduled: %s", sv.State)
	}
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.SurveyOpened)); n != 1 {
		t.Errorf("a scheduled opening told: %d", n)
	}
	// A closing date behind refuses the opening.
	past := f.newSurvey(t, class, "")
	f.exec(t, `UPDATE surveys SET closes_at = now() - interval '1 hour' WHERE id = $1`, past[strings.LastIndexByte(past, '/')+1:])
	want(t, f.do("POST", past+"/open", "", w.ProfA), http.StatusConflict, "closes_at_passed")

	// Duplicate: a draft copy of the settings and the form.
	dup := survey(t, f.do("POST", base+"/duplicate", "", w.ProfA), http.StatusCreated)
	if dup.ID == sv.ID || dup.Status != "draft" || dup.Title != "Avis 2" || dup.MaxResponses != 3 || len(dup.Form.Pages[0].Questions) != 5 ||
		*dup.Form.Pages[0].Questions[0].ID == *qs[0].ID || dup.Form.Pages[0].Questions[3].Logic.When.Question != "fav" || dup.OpenedAt != nil {
		t.Fatalf("duplicate: %+v", dup)
	}

	// Delete.
	dupPath := path + "/" + dup.ID.String()
	want(t, f.do("DELETE", dupPath, "", w.ProfA), http.StatusNoContent, "")
	want(t, f.do("GET", dupPath, "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, f.do("DELETE", dupPath, "", w.ProfA), http.StatusNotFound, "not_found")
	want(t, f.do("GET", path+"/not-a-uuid", "", w.ProfA), http.StatusNotFound, "not_found")

	// The lock: once answered, only the wording changes.
	sid := sv.ID
	want(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"name":"Amina","fav":"a"}}`, w.StudentAC), http.StatusCreated, "")
	sv = survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK)
	if !sv.Locked || sv.Counts.Class != 1 {
		t.Fatalf("locked: %+v", sv)
	}
	words := strings.Replace(string(formJSON), `"Nom"`, `"Nom complet"`, 1)
	words = strings.Replace(words, `"label":"A"`, `"label":"Option A"`, 1)
	sv = survey(t, f.do("PUT", base+"/form", words, w.ProfA), http.StatusOK)
	if sv.Form.Pages[0].Questions[0].Label != "Nom complet" || sv.Form.Pages[0].Questions[2].Options[0].Label != "Option A" {
		t.Errorf("wording: %+v", sv.Form.Pages[0].Questions[0])
	}
	for name, body := range map[string]string{
		"required":   strings.Replace(string(formJSON), `"required":true`, `"required":false`, 1),
		"a new form": testForm,
		"a key":      strings.Replace(string(formJSON), `"key":"age"`, `"key":"years"`, 1),
	} {
		if rec := f.do("PUT", base+"/form", body, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "survey_has_responses" {
			t.Errorf("%s once answered: %d %s", name, rec.Code, rec.Body)
		}
	}
	want(t, f.do("PUT", base, `{"title":"Avis 2","anonymous":true}`, w.ProfA), http.StatusConflict, "survey_has_responses")
	survey(t, f.do("PUT", base, `{"title":"Avis 3","max_responses":3}`, w.ProfA), http.StatusOK) // other settings change
	f.exec(t, `UPDATE orgs SET public_surveys_enabled = true`)
	want(t, f.do("PUT", base+"/access", `{"access":"both","public_cap":10}`, w.ProfA), http.StatusConflict, "survey_has_responses")
	// Deleting takes the responses with it.
	want(t, f.do("DELETE", base, "", w.ProfA), http.StatusNoContent, "")
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE survey_id = $1`, sid); n != 0 {
		t.Errorf("responses left: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_answers WHERE survey_id = $1`, sid); n != 0 {
		t.Errorf("answers left: %d", n)
	}

	// The bound: 200 surveys per class.
	f.exec(t, `INSERT INTO surveys (id, org_id, class_id, title) SELECT gen_random_uuid(), $1, $2, 'x' FROM generate_series(1, 200 - (SELECT count(*) FROM surveys WHERE class_id = $2))`,
		w.A.Org.ID, class)
	want(t, f.do("POST", path, `{"title":"one more"}`, w.ProfA), http.StatusConflict, "too_many_surveys")
	want(t, f.do("POST", sched+"/duplicate", "", w.ProfA), http.StatusConflict, "too_many_surveys")

	for _, a := range []string{"survey.created", "survey.updated", "survey.form_changed", "survey.opened", "survey.closed", "survey.duplicated", "survey.deleted"} {
		if audits(t, f, a) == 0 {
			t.Errorf("no %s audit", a)
		}
	}
	// Responses are never audited (an anonymous one must not be tied to its author).
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action LIKE 'survey.respon%' OR action LIKE 'survey.submit%'`); n != 0 {
		t.Errorf("responses audited: %d", n)
	}
}

// TestSurveyIsolation (SV-T01s): another professor, another class, the
// admin, impersonation, a student on professor routes, a professor on
// student routes, a read-only class, untargeted, removed and other
// students.
func TestSurveyIsolation(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	other, _ := f.class(t, "M1 Info")
	base := f.newSurvey(t, class, `{"allow_edit":true}`)
	path := fmt.Sprintf("/app/classes/%s/surveys", class)

	// Another org's professor: not found, every route.
	for _, c := range []struct{ m, p, body string }{
		{"GET", path, ""}, {"POST", path, `{"title":"x"}`}, {"GET", base, ""}, {"PUT", base, `{"title":"x"}`},
		{"PUT", base + "/form", testForm}, {"POST", base + "/open", ""}, {"POST", base + "/duplicate", ""}, {"DELETE", base, ""},
		{"PUT", base + "/access", `{"access":"signin"}`},
	} {
		if rec := f.do(c.m, c.p, c.body, w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("professor B %s %s: %d %s", c.m, c.p, rec.Code, rec.Body)
		}
	}
	// The survey through another class of the same professor: not found.
	cross := strings.Replace(base, class.String(), other.String(), 1)
	for _, m := range []string{"GET", "DELETE"} {
		want(t, f.do(m, cross, "", w.ProfA), http.StatusNotFound, "not_found")
	}
	want(t, f.do("POST", cross+"/open", "", w.ProfA), http.StatusNotFound, "not_found")
	// Kinds: a student on professor routes, the professor and the admin on
	// student routes.
	want(t, f.do("GET", path, "", w.StudentAC), http.StatusForbidden, "forbidden")
	want(t, f.do("GET", "/app/surveys/templates", "", w.StudentAC), http.StatusForbidden, "forbidden")
	want(t, f.do("GET", path, "", w.AdminC), http.StatusForbidden, "forbidden")
	want(t, f.do("GET", meOf(path), "", w.ProfA), http.StatusForbidden, "forbidden")
	want(t, f.do("POST", meOf(base)+"/responses", `{"answers":{}}`, w.AdminC), http.StatusForbidden, "forbidden")
	// Impersonation reads, never writes.
	w.EnsureImpersonation(t)
	if rec := f.do("GET", base, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonated read: %d", rec.Code)
	}
	for _, c := range []struct{ m, p, body string }{
		{"POST", path, `{"title":"x"}`}, {"PUT", base + "/form", testForm}, {"POST", base + "/open", ""}, {"DELETE", base, ""},
	} {
		want(t, f.do(c.m, c.p, c.body, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	}

	// A draft survey is invisible to the students.
	if l := myList(t, f.do("GET", meOf(path), "", w.StudentAC)); len(l) != 0 {
		t.Errorf("draft listed: %d", len(l))
	}
	want(t, f.do("GET", meOf(base), "", w.StudentAC), http.StatusNotFound, "not_found")
	want(t, f.do("PUT", meOf(base)+"/draft", `{"answers":{}}`, w.StudentAC), http.StatusNotFound, "not_found")
	f.open(t, base)
	if l := myList(t, f.do("GET", meOf(path), "", w.StudentAC)); len(l) != 1 {
		t.Fatalf("open survey not listed: %d", len(l))
	}

	// Not a member, a removed or pending member: nothing.
	_, _, outsider := f.student(t, other, "active")
	_, _, removed := f.student(t, class, "removed")
	_, _, pending := f.student(t, class, "pending")
	for name, c := range map[string]*http.Cookie{"outsider": outsider, "removed": removed, "pending": pending} {
		if l := myList(t, f.do("GET", meOf(path), "", c)); len(l) != 0 {
			t.Errorf("%s lists %d", name, len(l))
		}
		if rec := f.do("GET", meOf(base), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads: %d", name, rec.Code)
		}
		if rec := f.do("POST", meOf(base)+"/responses", `{"answers":{"name":"x"}}`, c); rec.Code != http.StatusNotFound {
			t.Errorf("%s submits: %d", name, rec.Code)
		}
	}
	// The survey through another class's student path: not found.
	want(t, f.do("GET", meOf(cross), "", w.StudentAC), http.StatusNotFound, "not_found")

	// A group target: only its members.
	_, inMember, inGroup := f.student(t, class, "active")
	g := nt.Group(t, f.owner, w.A.Org.ID, class, inMember)
	grouped := f.newSurvey(t, class, fmt.Sprintf(`{"group_ids":[%q]}`, g))
	f.open(t, grouped)
	want(t, f.do("GET", meOf(grouped), "", w.StudentAC), http.StatusNotFound, "not_found")
	mine(t, f.do("GET", meOf(grouped), "", inGroup), http.StatusOK)

	// Another student's response: not found.
	_, _, b := f.student(t, class, "active")
	mineB := mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"name":"B"}}`, b), http.StatusCreated)
	rid := mineB.Responses[0].ID
	want(t, f.do("PUT", meOf(base)+"/responses/"+rid.String(), `{"answers":{"name":"A"}}`, w.StudentAC), http.StatusNotFound, "not_found")
	if s := mine(t, f.do("GET", meOf(base), "", w.StudentAC), http.StatusOK); len(s.Responses) != 0 || s.Submitted != 0 {
		t.Errorf("student A sees B's response: %+v", s.Responses)
	}

	// A read-only class: writes refused, reads kept.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	for _, c := range []struct {
		m, p, body string
		c          *http.Cookie
	}{
		{"POST", path, `{"title":"x"}`, w.ProfA}, {"PUT", base + "/form", testForm, w.ProfA}, {"POST", base + "/close", "", w.ProfA},
		{"POST", meOf(base) + "/responses", `{"answers":{"name":"x"}}`, w.StudentAC}, {"PUT", meOf(base) + "/draft", `{"answers":{}}`, w.StudentAC},
	} {
		if rec := f.do(c.m, c.p, c.body, c.c); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s %s: %d %s", c.m, c.p, rec.Code, rec.Body)
		}
	}
	survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK)
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, class)

	// A closed survey: gone for the student.
	survey(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusOK)
	want(t, f.do("GET", meOf(base), "", w.StudentAC), http.StatusNotFound, "not_found")
	want(t, f.do("PUT", meOf(base)+"/responses/"+rid.String(), `{"answers":{"name":"B2"}}`, b), http.StatusNotFound, "not_found")
}

// TestSurveyStudent (SV-T01s): the student's list, read, draft, submit,
// edit, the caps, the rules and anonymity.
func TestSurveyStudent(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, member := f.class(t, "L3 Info")
	base := f.newSurvey(t, class, `{"allow_edit":true}`)
	f.open(t, base)
	me := meOf(base)

	l := myList(t, f.do("GET", meOf(fmt.Sprintf("/app/classes/%s/surveys", class)), "", w.StudentAC))
	if len(l) != 1 || !l[0].CanSubmit || l[0].HasDraft || l[0].Form != nil || l[0].Timezone != "Europe/Paris" {
		t.Fatalf("list: %+v", l)
	}
	s := mine(t, f.do("GET", me, "", w.StudentAC), http.StatusOK)
	if s.Form == nil || len(s.Form.Pages[0].Questions) != 5 || s.Draft != nil || len(s.Responses) != 0 {
		t.Fatalf("read: %+v", s)
	}

	// A draft: only what is given is checked; required ones are not.
	if got := fields(t, f.do("PUT", me+"/draft", `{"answers":{"age":"x","grid":{"r9":"1"},"nope":1}}`, w.StudentAC)); got != "age:not_a_number,grid/r9:invalid_choice,nope:unknown_question" {
		t.Errorf("draft refusals: %s", got)
	}
	s = mine(t, f.do("PUT", me+"/draft", `{"answers":{"name":"  Am ","grid":{"r1":"2"}}}`, w.StudentAC), http.StatusOK)
	if !s.HasDraft || s.Draft == nil || string(s.Draft.Answers["name"]) != `"Am"` || string(s.Draft.Answers["grid"]) != `{"r1":"2"}` {
		t.Fatalf("draft: %+v", s.Draft)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses`); n != 0 {
		t.Errorf("a draft made a response: %d", n)
	}

	// Submit: every answer checked, the required ones too.
	if got := fields(t, f.do("POST", me+"/responses", `{"answers":{"age":12}}`, w.StudentAC)); got != "name:required,age:too_small" {
		t.Errorf("submit refusals: %s", got)
	}
	// The hidden question (fav is not b) is dropped, not stored.
	s = mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Amina","age":20,"fav":"a","why":"hidden","grid":{"r1":"1","r2":"2"}}}`, w.StudentAC), http.StatusCreated)
	if s.Submitted != 1 || s.CanSubmit || s.HasDraft || s.Draft != nil || len(s.Responses) != 1 {
		t.Fatalf("after submit: %+v", s)
	}
	r := s.Responses[0]
	if !r.Editable || string(r.Answers["name"]) != `"Amina"` || string(r.Answers["age"]) != "20" || r.Answers["why"] != nil || string(r.Answers["grid"]) != `{"r1":"1","r2":"2"}` {
		t.Errorf("stored answers: %+v", r.Answers)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE member_id = $1 AND source = 'class'`, member); n != 1 {
		t.Errorf("identified response: %d", n)
	}
	// One row per answer, one per grid row; typed columns.
	if n := f.count(t, `SELECT count(*) FROM survey_answers WHERE response_id = $1`, r.ID); n != 5 {
		t.Errorf("answer rows: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_answers WHERE response_id = $1 AND value_number = 20`, r.ID); n != 1 {
		t.Errorf("typed number: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_drafts`); n != 0 {
		t.Errorf("draft left after submit: %d", n)
	}
	if n := f.count(t, `SELECT submitted_count FROM survey_respondents WHERE member_id = $1`, member); n != 1 {
		t.Errorf("respondent count: %d", n)
	}
	want(t, f.do("POST", me+"/responses", `{"answers":{"name":"Again"}}`, w.StudentAC), http.StatusConflict, "already_answered")
	want(t, f.do("PUT", me+"/draft", `{"answers":{"name":"Again"}}`, w.StudentAC), http.StatusConflict, "already_answered")

	// Edit: replaced, checked as a submit.
	ep := me + "/responses/" + r.ID.String()
	if got := fields(t, f.do("PUT", ep, `{"answers":{"age":20}}`, w.StudentAC)); got != "name:required" {
		t.Errorf("edit refusals: %s", got)
	}
	s = mine(t, f.do("PUT", ep, `{"answers":{"name":"Amina B","fav":"b","why":"car"}}`, w.StudentAC), http.StatusOK)
	if a := s.Responses[0].Answers; string(a["name"]) != `"Amina B"` || string(a["why"]) != `"car"` || a["age"] != nil {
		t.Errorf("edited: %+v", a)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses`); n != 1 {
		t.Errorf("an edit made a response: %d", n)
	}
	want(t, f.do("PUT", me+"/responses/"+uuid.NewString(), `{"answers":{"name":"x"}}`, w.StudentAC), http.StatusNotFound, "not_found")

	// Anonymous: no member on the response, its time to the day, a random
	// id; the professor sees who answered (respondents), not what.
	anon := f.newSurvey(t, class, `{"anonymous":true}`)
	f.open(t, anon)
	s = mine(t, f.do("POST", meOf(anon)+"/responses", `{"answers":{"name":"Secret"}}`, w.StudentAC), http.StatusCreated)
	if s.Submitted != 1 || len(s.Responses) != 0 || !s.Anonymous {
		t.Errorf("anonymous read: %+v", s)
	}
	aid := anon[strings.LastIndexByte(anon, '/')+1:]
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE survey_id = $1 AND member_id IS NULL AND submitted_at = date_trunc('day', submitted_at) AND updated_at = submitted_at`, aid); n != 1 {
		t.Errorf("anonymous response: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_respondents WHERE survey_id = $1 AND member_id = $2`, aid, member); n != 1 {
		t.Errorf("anonymous respondent: %d", n)
	}
	want(t, f.do("PUT", meOf(anon)+"/responses/"+uuid.NewString(), `{"answers":{"name":"x"}}`, w.StudentAC), http.StatusConflict, "edit_off")
	sv := survey(t, f.do("GET", anon, "", w.ProfA), http.StatusOK)
	if sv.Counts.Class != 1 || !sv.Locked {
		t.Errorf("anonymous counts: %+v", sv.Counts)
	}

	// Drafts off; several responses; edit off.
	multi := f.newSurvey(t, class, `{"allow_draft":false,"max_responses":2}`)
	f.open(t, multi)
	want(t, f.do("PUT", meOf(multi)+"/draft", `{"answers":{}}`, w.StudentAC), http.StatusConflict, "drafts_off")
	mine(t, f.do("POST", meOf(multi)+"/responses", `{"answers":{"name":"1"}}`, w.StudentAC), http.StatusCreated)
	s = mine(t, f.do("POST", meOf(multi)+"/responses", `{"answers":{"name":"2"}}`, w.StudentAC), http.StatusCreated)
	if s.Submitted != 2 || len(s.Responses) != 2 || s.Responses[0].Editable {
		t.Errorf("two responses: %+v", s)
	}
	want(t, f.do("POST", meOf(multi)+"/responses", `{"answers":{"name":"3"}}`, w.StudentAC), http.StatusConflict, "already_answered")
	want(t, f.do("PUT", meOf(multi)+"/responses/"+s.Responses[0].ID.String(), `{"answers":{"name":"x"}}`, w.StudentAC), http.StatusConflict, "edit_off")

	// The class cap: 2,000 responses.
	full := f.newSurvey(t, class, "")
	f.open(t, full)
	fid := full[strings.LastIndexByte(full, '/')+1:]
	f.exec(t, `INSERT INTO survey_responses (id, survey_id, org_id, class_id, source) SELECT gen_random_uuid(), $1, $2, $3, 'class' FROM generate_series(1, 2000)`,
		fid, w.A.Org.ID, class)
	want(t, f.do("POST", meOf(full)+"/responses", `{"answers":{"name":"x"}}`, w.StudentAC), http.StatusConflict, "survey_full")

	// The window: a survey past its closing date is gone for the student.
	f.exec(t, `UPDATE surveys SET closes_at = now() - interval '1 minute' WHERE id = $1`, fid)
	want(t, f.do("GET", meOf(full), "", w.StudentAC), http.StatusNotFound, "not_found")
	if sv := survey(t, f.do("GET", full, "", w.ProfA), http.StatusOK); sv.State != "ended" {
		t.Errorf("state past closes_at: %s", sv.State)
	}

	// The body bound: 256 KB.
	big := `{"answers":{"name":"` + strings.Repeat("x", 300<<10) + `"}}`
	if rec := f.do("POST", meOf(multi)+"/responses", big, w.StudentAC); rec.Code != http.StatusRequestEntityTooLarge && rec.Code != http.StatusBadRequest {
		t.Errorf("a 300 KB body: %d", rec.Code)
	}
}

// solve finds a proof-of-work for a form token.
func solve(token string, need int) string {
	for i := 0; ; i++ {
		n := strconv.Itoa(i)
		sum := sha256.Sum256([]byte(token + ":" + n))
		z := 0
		for _, b := range sum {
			if b == 0 {
				z += 8
				continue
			}
			z += bits.LeadingZeros8(b)
			break
		}
		if z >= need {
			return n
		}
	}
}

// publicForm reads a public link: the survey and the device cookie set.
func (f fixture) publicForm(t *testing.T, token string, device *http.Cookie) (surveys.PublicSurvey, *http.Cookie) {
	t.Helper()
	rec := f.do("GET", "/public/surveys/"+token, "", device)
	if rec.Code != http.StatusOK {
		t.Fatalf("public read: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Survey surveys.PublicSurvey }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if device == nil {
		for _, c := range rec.Result().Cookies() {
			if c.Name == surveys.DeviceCookie {
				device = c
			}
		}
		if device == nil {
			t.Fatal("no device cookie")
		}
	}
	return v.Survey, device
}

func (f fixture) publicSubmit(token string, ps surveys.PublicSurvey, answers string, device *http.Cookie, extra string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"answers":%s,"form_token":%q,"pow":%q%s}`, answers, ps.FormToken, solve(ps.FormToken, ps.PowBits), extra)
	return f.do("POST", "/public/surveys/"+token+"/responses", body, device)
}

// TestSurveyPublic (SV-T01s): the org's opt-in, the access modes, the
// public link (read, submit, the 404s: unknown, draft, paused, regenerated,
// full, closed, org off), the honeypot, the minimum time, the one-use
// token, the proof-of-work, the device, anonymity and what is shown.
func TestSurveyPublic(t *testing.T) {
	f := newFixture(t, surveys.Config{SubmitPerIPMin: 100})
	w := f.w
	class, _ := f.class(t, "Classe Secrète")
	base := f.newSurvey(t, class, `{"thanks_message":"Merci !"}`)
	sid := base[strings.LastIndexByte(base, '/')+1:]

	// The org's opt-in, off by default.
	want(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":2}`, w.ProfA), http.StatusConflict, "public_surveys_off")
	orgPath := "/app/admin/orgs/" + w.A.Org.ID.String() + "/public-surveys"
	want(t, f.do("PUT", orgPath, `{"enabled":true}`, w.ProfA), http.StatusForbidden, "forbidden")
	want(t, f.do("PUT", orgPath, `{}`, w.AdminC), http.StatusBadRequest, "invalid_enabled")
	rec := f.do("PUT", orgPath, `{"enabled":true}`, w.AdminC)
	var org struct {
		Org orgs.View
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &org) != nil || !org.Org.PublicSurveysEnabled {
		t.Fatalf("org switch: %d %s", rec.Code, rec.Body)
	}
	f.do("PUT", orgPath, `{"enabled":true}`, w.AdminC) // idempotent: no second audit
	if n := audits(t, f, "org.public_surveys_changed"); n != 1 {
		t.Errorf("switch audits: %d", n)
	}

	// The access mode.
	for body, code := range map[string]string{
		`{"access":"public"}`:                   "invalid_access",
		`{"access":"public","public_cap":0}`:    "invalid_access",
		`{"access":"public","public_cap":5001}`: "invalid_access",
		`{"access":"open"}`:                     "invalid_access",
		`{"access":"signin","public_cap":10}`:   "invalid_access",
	} {
		want(t, f.do("PUT", base+"/access", body, w.ProfA), http.StatusBadRequest, code)
	}
	sv := survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":2,"proof_of_work":true}`, w.ProfA), http.StatusOK)
	if sv.Access != "public" || sv.PublicLink == nil || len(sv.PublicLink.Token) != 32 || sv.PublicLink.Path != "/s/"+sv.PublicLink.Token ||
		sv.PublicLink.Cap != 2 || !sv.PublicLink.ProofOfWork || sv.PublicLink.Answering {
		t.Fatalf("public: %+v %+v", sv, sv.PublicLink)
	}
	token := sv.PublicLink.Token
	// No institutional ID on a public survey.
	inst := strings.Replace(testForm, `"required":true,`, `"required":true,"institutional_id":true,`, 1)
	want(t, f.do("PUT", base+"/form", inst, w.ProfA), http.StatusConflict, "public_forbidden_question")

	// A draft's link does not answer; nor an unknown or malformed one.
	unknown := f.do("GET", "/public/surveys/"+strings.Repeat("A", 32), "", nil)
	want(t, unknown, http.StatusNotFound, "not_found")
	want(t, f.do("GET", "/public/surveys/"+token, "", nil), http.StatusNotFound, "not_found")
	want(t, f.do("GET", "/public/surveys/short", "", nil), http.StatusNotFound, "not_found")

	// Opening gives a public survey a closing date (30 days).
	sv = f.open(t, base)
	if sv.ClosesAt == nil || sv.ClosesAt.Sub(time.Now()) < 29*24*time.Hour || sv.ClosesAt.Sub(time.Now()) > 31*24*time.Hour || !sv.PublicLink.Answering {
		t.Fatalf("opened public survey: %+v", sv)
	}
	// A public-only survey is not told to, nor seen by, the students.
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.SurveyOpened)); n != 0 {
		t.Errorf("public survey told the students: %d", n)
	}
	want(t, f.do("GET", meOf(base), "", w.StudentAC), http.StatusNotFound, "not_found")

	// The read: the survey only, headers, the device cookie.
	rec = f.do("GET", "/public/surveys/"+token, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("public read: %d %s", rec.Code, rec.Body)
	}
	for h, v := range map[string]string{"Cache-Control": "no-store", "X-Robots-Tag": "noindex, nofollow", "Referrer-Policy": "no-referrer"} {
		if got := rec.Header().Get(h); got != v {
			t.Errorf("%s: %q", h, got)
		}
	}
	body := rec.Body.String()
	for _, leak := range []string{"Classe Secrète", class.String(), w.A.Org.ID.String(), sid, w.A.Professor.DisplayName, `"public_cap"`, `"class_id"`} {
		if strings.Contains(body, leak) {
			t.Errorf("the public form shows %q", leak)
		}
	}
	ps, dev := f.publicForm(t, token, nil)
	if !ps.Anonymous || ps.PowBits != powBits || ps.MinFillSeconds != 3 || ps.Title != "Avis" || len(ps.Form.Pages[0].Questions) != 5 || ps.FormToken == "" {
		t.Fatalf("public survey: %+v", ps)
	}

	// The minimum fill time, then a wrong proof (the token is kept).
	want(t, f.publicSubmit(token, ps, `{"name":"Anon"}`, dev, ""), http.StatusBadRequest, "too_fast")
	f.later()
	bad := fmt.Sprintf(`{"answers":{"name":"Anon"},"form_token":%q,"pow":"zz"}`, ps.FormToken)
	if solve(ps.FormToken, powBits) != "zz" {
		want(t, f.do("POST", "/public/surveys/"+token+"/responses", bad, dev), http.StatusBadRequest, "invalid_proof")
	}
	want(t, f.do("POST", "/public/surveys/"+token+"/responses", `{"answers":{},"form_token":"x.y"}`, dev), http.StatusBadRequest, "invalid_form_token")
	// Invalid answers: refused, nothing kept (the device can answer again).
	if got := fields(t, f.publicSubmit(token, ps, `{"age":3}`, dev, "")); got != "name:required,age:too_small" {
		t.Errorf("public refusals: %s", got)
	}
	rec = f.publicSubmit(token, ps, `{"name":"Anon","fav":"b","why":"parce que"}`, dev, "")
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"thanks_message":"Merci !"`) || !strings.Contains(rec.Body.String(), `"status":"received"`) {
		t.Fatalf("public submit: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE survey_id = $1 AND source = 'public' AND member_id IS NULL`, sid); n != 1 {
		t.Errorf("public response: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_respondents WHERE survey_id = $1`, sid); n != 0 {
		t.Errorf("a public response counted a respondent: %d", n)
	}
	// The one-use token; the device's second answer.
	want(t, f.publicSubmit(token, ps, `{"name":"Again"}`, dev, ""), http.StatusBadRequest, "form_token_used")
	ps2, _ := f.publicForm(t, token, dev)
	f.later()
	want(t, f.publicSubmit(token, ps2, `{"name":"Again"}`, dev, ""), http.StatusConflict, "already_answered")
	// The honeypot: received, nothing kept.
	ps3, dev3 := f.publicForm(t, token, nil)
	f.later()
	want(t, f.publicSubmit(token, ps3, `{"name":"Bot"}`, dev3, `,"website":"http://spam"`), http.StatusCreated, "")
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE survey_id = $1`, sid); n != 1 {
		t.Errorf("the honeypot stored: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_public_devices WHERE survey_id = $1`, sid); n != 1 {
		t.Errorf("devices: %d", n)
	}
	// Another device: the cap (2) is reached, then the link answers 404,
	// even to a form read before.
	ps4, dev4 := f.publicForm(t, token, nil)
	ps5, dev5 := f.publicForm(t, token, nil)
	f.later()
	want(t, f.publicSubmit(token, ps4, `{"name":"Deux"}`, dev4, ""), http.StatusCreated, "")
	notFound := func(why string) {
		t.Helper()
		rec := f.do("GET", "/public/surveys/"+token, "", nil)
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknown.Body.String() {
			t.Errorf("%s: %d %s", why, rec.Code, rec.Body)
		}
	}
	notFound("full")
	want(t, f.publicSubmit(token, ps5, `{"name":"Trois"}`, dev5, ""), http.StatusNotFound, "not_found")
	sv = survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK)
	if sv.Counts.Public != 2 || sv.PublicLink.Answering || !sv.Locked {
		t.Errorf("full survey: %+v %+v", sv.Counts, sv.PublicLink)
	}
	// The cap and the proof-of-work change once answered; the mode does not.
	sv = survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":10,"proof_of_work":false}`, w.ProfA), http.StatusOK)
	if sv.PublicLink.Token != token || sv.PublicLink.Cap != 10 || sv.PublicLink.ProofOfWork {
		t.Errorf("cap raised: %+v", sv.PublicLink)
	}
	// An omitted proof_of_work keeps the current setting.
	if sv = survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":10}`, w.ProfA), http.StatusOK); sv.PublicLink.ProofOfWork {
		t.Error("an omitted proof_of_work turned it back on")
	}
	want(t, f.do("PUT", base+"/access", `{"access":"signin"}`, w.ProfA), http.StatusConflict, "survey_has_responses")
	if ps, _ = f.publicForm(t, token, nil); ps.PowBits != 0 {
		t.Errorf("proof-of-work off: %d bits", ps.PowBits)
	}

	// Pause: 404, then back.
	survey(t, f.do("PUT", base+"/public-link", `{"paused":true}`, w.ProfA), http.StatusOK)
	notFound("paused")
	survey(t, f.do("PUT", base+"/public-link", `{"paused":false}`, w.ProfA), http.StatusOK)
	f.publicForm(t, token, nil)
	// Regenerate: the old link stops at once.
	sv = survey(t, f.do("POST", base+"/public-link/token", "", w.ProfA), http.StatusOK)
	if sv.PublicLink.Token == token {
		t.Fatal("same token")
	}
	notFound("regenerated")
	token = sv.PublicLink.Token
	f.publicForm(t, token, nil)
	// The org switched off: every link 404, no resume, no new public survey.
	want(t, f.do("PUT", orgPath, `{"enabled":false}`, w.AdminC), http.StatusOK, "")
	notFound("org off")
	survey(t, f.do("PUT", base+"/public-link", `{"paused":true}`, w.ProfA), http.StatusOK)
	want(t, f.do("PUT", base+"/public-link", `{"paused":false}`, w.ProfA), http.StatusConflict, "public_surveys_off")
	other := f.newSurvey(t, class, "")
	want(t, f.do("PUT", other+"/access", `{"access":"both","public_cap":5}`, w.ProfA), http.StatusConflict, "public_surveys_off")
	want(t, f.do("PUT", orgPath, `{"enabled":true}`, w.AdminC), http.StatusOK, "")
	notFound("paused while off") // still paused by its professor
	survey(t, f.do("PUT", base+"/public-link", `{"paused":false}`, w.ProfA), http.StatusOK)
	f.publicForm(t, token, nil)
	// Closed: 404.
	survey(t, f.do("POST", base+"/close", "", w.ProfA), http.StatusOK)
	notFound("closed")
	// A read-only class: 404.
	f.open(t, base)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	notFound("archived class")
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, class)
	f.publicForm(t, token, nil)

	// A public link always has a closing date: an open signin survey made
	// public gets 30 days, and an open public survey cannot drop it.
	late := f.newSurvey(t, class, "")
	if sv = f.open(t, late); sv.ClosesAt != nil {
		t.Fatalf("a signin survey got a closing date: %v", sv.ClosesAt)
	}
	sv = survey(t, f.do("PUT", late+"/access", `{"access":"both","public_cap":5}`, w.ProfA), http.StatusOK)
	if sv.ClosesAt == nil || sv.ClosesAt.Sub(time.Now()) < 29*24*time.Hour || sv.ClosesAt.Sub(time.Now()) > 31*24*time.Hour {
		t.Errorf("open survey made public: closes_at %v", sv.ClosesAt)
	}
	want(t, f.do("PUT", late, `{"title":"Avis","closes_at":null}`, w.ProfA), http.StatusBadRequest, "closes_at_required")
	survey(t, f.do("PUT", late, `{"title":"Avis","closes_at":"2099-01-01T10:00"}`, w.ProfA), http.StatusOK)

	// Signin routes on a link: not public.
	signin := f.newSurvey(t, class, "")
	want(t, f.do("POST", signin+"/public-link/token", "", w.ProfA), http.StatusConflict, "not_public")
	want(t, f.do("PUT", signin+"/public-link", `{"paused":true}`, w.ProfA), http.StatusConflict, "not_public")

	// Both: the students answer it (and are told), the public link too.
	both := f.newSurvey(t, class, "")
	sv = survey(t, f.do("PUT", both+"/access", `{"access":"both","public_cap":5}`, w.ProfA), http.StatusOK)
	bothToken := sv.PublicLink.Token
	f.open(t, both)
	if n := len(nt.Payloads(t, f.owner, w.StudentA.ID, notify.SurveyOpened)); n != 2 { // the signin survey "late" above, then this one
		t.Errorf("both: students told %d", n)
	}
	mine(t, f.do("POST", meOf(both)+"/responses", `{"answers":{"name":"Classe"}}`, w.StudentAC), http.StatusCreated)
	psb, devb := f.publicForm(t, bothToken, nil)
	f.later()
	want(t, f.publicSubmit(bothToken, psb, `{"name":"Public"}`, devb, ""), http.StatusCreated, "")
	sv = survey(t, f.do("GET", both, "", w.ProfA), http.StatusOK)
	if sv.Counts.Class != 1 || sv.Counts.Public != 1 {
		t.Errorf("both counts: %+v", sv.Counts)
	}
	// The duplicate of a public survey keeps its mode, with a new token.
	dup := survey(t, f.do("POST", both+"/duplicate", "", w.ProfA), http.StatusCreated)
	if dup.Access != "both" || dup.PublicLink == nil || dup.PublicLink.Token == bothToken || dup.Counts.Public != 0 {
		t.Errorf("duplicate of a public survey: %+v", dup)
	}
	// Back to signin: the token goes.
	sv = survey(t, f.do("PUT", "/app/classes/"+class.String()+"/surveys/"+dup.ID.String()+"/access", `{"access":"signin"}`, w.ProfA), http.StatusOK)
	if sv.Access != "signin" || sv.PublicLink != nil {
		t.Errorf("signin again: %+v", sv)
	}
	for _, a := range []string{"survey.access_changed", "survey.public_link_regenerated", "survey.public_link_paused"} {
		if audits(t, f, a) == 0 {
			t.Errorf("no %s audit", a)
		}
	}
}

// The public rate limits: per client IP and per link, 429 with Retry-After.
func TestSurveyPublicRateLimits(t *testing.T) {
	f := newFixture(t, surveys.Config{ReadPerIPMin: 3, SubmitPerIPMin: 2})
	w := f.w
	class, _ := f.class(t, "L3")
	f.exec(t, `UPDATE orgs SET public_surveys_enabled = true`)
	base := f.newSurvey(t, class, "")
	sv := survey(t, f.do("PUT", base+"/access", `{"access":"public","public_cap":100,"proof_of_work":false}`, w.ProfA), http.StatusOK)
	f.open(t, base)
	token := sv.PublicLink.Token
	for i := range 3 {
		if rec := f.do("GET", "/public/surveys/"+token, "", nil); rec.Code != http.StatusOK {
			t.Fatalf("read %d: %d", i, rec.Code)
		}
	}
	rec := f.do("GET", "/public/surveys/"+token, "", nil)
	want(t, rec, http.StatusTooManyRequests, "rate_limited")
	if rec.Header().Get("Retry-After") == "" {
		t.Error("no Retry-After")
	}
	// Unknown links count against the IP too (no free probing).
	want(t, f.do("GET", "/public/surveys/"+strings.Repeat("B", 32), "", nil), http.StatusTooManyRequests, "rate_limited")
	// Another IP reads.
	r := httptest.NewRequest("GET", "/public/surveys/"+token, nil)
	r.RemoteAddr = "198.51.100.7:1"
	other := httptest.NewRecorder()
	f.h.ServeHTTP(other, r)
	if other.Code != http.StatusOK {
		t.Errorf("another IP: %d", other.Code)
	}
	for range 2 {
		f.do("POST", "/public/surveys/"+token+"/responses", `{"answers":{}}`, nil)
	}
	want(t, f.do("POST", "/public/surveys/"+token+"/responses", `{"answers":{}}`, nil), http.StatusTooManyRequests, "rate_limited")
}

// TestSurveyBoundedReads: the lists and a form read in a fixed number of
// statements, whatever the number of surveys, questions or options (no N+1).
func TestSurveyBoundedReads(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3")
	path := fmt.Sprintf("/app/classes/%s/surveys", class)
	statements := func(method, p string, c *http.Cookie) int64 {
		t.Helper()
		before := f.queries.Count()
		if rec := f.do(method, p, "", c); rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, p, rec.Code, rec.Body)
		}
		return f.queries.Count() - before
	}
	small := survey(t, f.do("POST", path, `{"title":"S"}`, w.ProfA), http.StatusCreated)
	survey(t, f.do("PUT", path+"/"+small.ID.String()+"/form", `{"pages":[{"questions":[{"type":"yes_no","label":"Y"}]}]}`, w.ProfA), http.StatusOK)
	f.open(t, path+"/"+small.ID.String())
	oneList, oneMine := statements("GET", path, w.ProfA), statements("GET", meOf(path), w.StudentAC)
	smallRead, smallMine := statements("GET", path+"/"+small.ID.String(), w.ProfA), statements("GET", meOf(path)+"/"+small.ID.String(), w.StudentAC)

	// A big form: 10 pages, 100 questions with options and rules.
	var pages []string
	for p := range 10 {
		var qs []string
		for i := range 10 {
			k := fmt.Sprintf("q%d_%d", p, i)
			rule := ""
			if p > 0 {
				rule = fmt.Sprintf(`,"logic":{"action":"show","when":{"question":"q%d_0","op":"equals","value":"a"}}`, p-1)
			}
			qs = append(qs, fmt.Sprintf(`{"key":%q,"type":"single_choice","label":"Q","options":[{"value":"a","label":"A"},{"value":"b","label":"B"},{"value":"c","label":"C"}]%s}`, k, rule))
		}
		pages = append(pages, `{"questions":[`+strings.Join(qs, ",")+`]}`)
	}
	big := f.newSurvey(t, class, "")
	survey(t, f.do("PUT", big+"/form", `{"pages":[`+strings.Join(pages, ",")+`]}`, w.ProfA), http.StatusOK)
	f.open(t, big)
	for range 5 {
		f.open(t, f.newSurvey(t, class, ""))
	}
	if n := statements("GET", path, w.ProfA); n != oneList {
		t.Errorf("professor list: %d statements for 7 surveys, %d for 1", n, oneList)
	}
	if n := statements("GET", meOf(path), w.StudentAC); n != oneMine {
		t.Errorf("student list: %d statements for 7 surveys, %d for 1", n, oneMine)
	}
	if n := statements("GET", big, w.ProfA); n != smallRead {
		t.Errorf("professor read: %d statements for 100 questions, %d for 1", n, smallRead)
	}
	if n := statements("GET", meOf(big), w.StudentAC); n != smallMine {
		t.Errorf("student read: %d statements for 100 questions, %d for 1", n, smallMine)
	}
}

// TestSurveyScaleLabels: once answered, a scale's end labels are wording
// (they change); its bounds are structure (they do not).
func TestSurveyScaleLabels(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3")
	sv := survey(t, f.do("POST", fmt.Sprintf("/app/classes/%s/surveys", class), `{"title":"Échelle"}`, w.ProfA), http.StatusCreated)
	base := fmt.Sprintf("/app/classes/%s/surveys/%s", class, sv.ID)
	sv = survey(t, f.do("PUT", base+"/form", `{"pages":[{"questions":[
		{"key":"r","type":"rating","label":"Note","settings":{"min_label":"Mauvais","max_label":"Excellent"}},
		{"key":"s","type":"slider","label":"Curseur","settings":{"max_label":"Beaucoup"}}]}]}`, w.ProfA), http.StatusOK)
	f.open(t, base)
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"r":4,"s":30}}`, w.StudentAC), http.StatusCreated)
	form, _ := json.Marshal(sv.Form)
	words := strings.Replace(strings.Replace(string(form), `"Excellent"`, `"Parfait"`, 1), `"Beaucoup"`, `"Énormément"`, 1)
	sv = survey(t, f.do("PUT", base+"/form", words, w.ProfA), http.StatusOK)
	if q := sv.Form.Pages[0].Questions; q[0].Settings.MaxLabel != "Parfait" || q[0].Settings.MinLabel != "Mauvais" || q[1].Settings.MaxLabel != "Énormément" {
		t.Errorf("labels: %+v %+v", q[0].Settings, q[1].Settings)
	}
	bounds := strings.Replace(string(form), `"max":5`, `"max":10`, 1)
	if bounds == string(form) {
		t.Fatalf("no rating max in %s", form)
	}
	want(t, f.do("PUT", base+"/form", bounds, w.ProfA), http.StatusConflict, "survey_has_responses")
}

// TestSurveyAnonymousInstitutionalID: an anonymous survey never asks for
// the institutional ID (the answer would name every anonymous author): not
// by its form, not by making it anonymous, not by a template, and a survey
// saved before the rule is neither opened nor copied.
func TestSurveyAnonymousInstitutionalID(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "Classe Anonyme")
	base := f.newSurvey(t, class, "")
	sid := base[strings.LastIndexByte(base, '/')+1:]
	inst := strings.Replace(testForm, `"required":true,`, `"required":true,"institutional_id":true,`, 1)
	anonymous := func() bool {
		return f.count(t, `SELECT count(*) FROM surveys WHERE id = $1 AND anonymous`, sid) == 1
	}

	// An identified survey asks for it; it is then not made anonymous.
	survey(t, f.do("PUT", base+"/form", inst, w.ProfA), http.StatusOK)
	want(t, f.do("PUT", base, `{"title":"Avis","anonymous":true}`, w.ProfA), http.StatusConflict, "anonymous_forbidden_question")
	if anonymous() {
		t.Fatal("made anonymous with an institutional-ID question")
	}
	// Another settings change still passes.
	survey(t, f.do("PUT", base, `{"title":"Avis 2"}`, w.ProfA), http.StatusOK)

	// Without the question it is made anonymous; the form then refuses it.
	survey(t, f.do("PUT", base+"/form", testForm, w.ProfA), http.StatusOK)
	if sv := survey(t, f.do("PUT", base, `{"title":"Avis","anonymous":true}`, w.ProfA), http.StatusOK); !sv.Anonymous {
		t.Fatal("not anonymous")
	}
	want(t, f.do("PUT", base+"/form", inst, w.ProfA), http.StatusConflict, "anonymous_forbidden_question")
	if n := f.count(t, `SELECT count(*) FROM survey_questions WHERE survey_id = $1 AND institutional_id`, sid); n != 0 {
		t.Fatalf("institutional-ID questions stored: %d", n)
	}

	// A survey saved before the rule: neither opened nor duplicated, until
	// the question goes.
	f.exec(t, `UPDATE survey_questions SET institutional_id = true WHERE survey_id = $1 AND key = 'name'`, sid)
	want(t, f.do("POST", base+"/open", "", w.ProfA), http.StatusConflict, "anonymous_forbidden_question")
	want(t, f.do("POST", base+"/duplicate", "", w.ProfA), http.StatusConflict, "anonymous_forbidden_question")
	if n := f.count(t, `SELECT count(*) FROM surveys WHERE class_id = $1`, class); n != 1 {
		t.Fatalf("surveys after refused duplicate: %d", n)
	}
	survey(t, f.do("PUT", base+"/form", testForm, w.ProfA), http.StatusOK)
	survey(t, f.do("POST", base+"/duplicate", "", w.ProfA), http.StatusCreated)
	f.open(t, base)

	// Every template makes an anonymous survey: none asks for the ID.
	path := fmt.Sprintf("/app/classes/%s/surveys", class)
	for _, locale := range []string{"fr", "ar"} {
		var list struct {
			Templates []struct{ Key string }
		}
		rec := f.do("GET", "/app/surveys/templates?locale="+locale, "", w.ProfA)
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Templates) == 0 {
			t.Fatalf("templates: %d %s", rec.Code, rec.Body)
		}
		for _, tp := range list.Templates {
			body := `{"template":"` + tp.Key + `","locale":"` + locale + `","anonymous":true}`
			if sv := survey(t, f.do("POST", path, body, w.ProfA), http.StatusCreated); !sv.Anonymous {
				t.Fatalf("%s: not anonymous", tp.Key)
			}
		}
	}
}
