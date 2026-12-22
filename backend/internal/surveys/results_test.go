package surveys_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
)

func results(t *testing.T, rec *httptest.ResponseRecorder) surveys.Results {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("results: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Results surveys.Results }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Results
}

type responseList struct {
	Responses []surveys.ResponseView
	Counts    surveys.ResultCounts
}

func responses(t *testing.T, rec *httptest.ResponseRecorder) responseList {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("responses: %d %s", rec.Code, rec.Body)
	}
	var v responseList
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func question(t *testing.T, r surveys.Results, key string) surveys.QuestionResult {
	t.Helper()
	for _, q := range r.Questions {
		if q.Key == key {
			return q
		}
	}
	t.Fatalf("no question %s in %+v", key, r.Questions)
	return surveys.QuestionResult{}
}

// group puts members in a new group of class.
func (f fixture) group(t *testing.T, class uuid.UUID, members ...uuid.UUID) uuid.UUID {
	t.Helper()
	g := uuid.New()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', 'TD1')`, g, f.w.A.Org.ID, class)
	for _, m := range members {
		f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, m, g, class, f.w.A.Org.ID)
	}
	return g
}

func today() string {
	paris, _ := time.LoadLocation("Europe/Paris")
	return time.Now().In(paris).Format("2006-01-02")
}

// TestSurveyResults (SV-T02s): the summaries per type, the filters, the
// response list, a single response, the respondents and the isolation.
func TestSurveyResults(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	f.exec(t, `UPDATE accounts SET display_name = 'Amina' WHERE id = $1`, w.StudentA.ID)
	base := f.newSurvey(t, class, "")
	f.open(t, base)
	me := meOf(base)
	_, memberB, cB := f.student(t, class, "active")
	_, _, cC := f.student(t, class, "active")
	g := f.group(t, class, memberB)

	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Amina","age":20,"fav":"a","grid":{"r1":"1","r2":"2"}}}`, w.StudentAC), http.StatusCreated)
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Badr","age":30,"fav":"b","why":"car","grid":{"r1":"1","r2":"1"}}}`, cB), http.StatusCreated)
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Chama","fav":"b","why":"oui"}}`, cC), http.StatusCreated)

	r := results(t, f.do("GET", base+"/results", "", w.ProfA))
	if c := r.Counts; c.Responses != 3 || c.Class != 3 || c.Public != 0 || c.Withheld != 0 || c.Targeted != 3 || c.Respondents != 3 || c.Rate == nil || *c.Rate != 1 {
		t.Errorf("counts: %+v", c)
	}
	if len(r.Questions) != 5 || r.MinAnonymous != surveys.MinAnonymousResults || r.Timezone != "Europe/Paris" {
		t.Fatalf("results: %+v", r)
	}
	if q := question(t, r, "name"); q.Answered != 3 || len(q.Texts) != 3 {
		t.Errorf("name: %+v", q)
	}
	if q := question(t, r, "age"); q.Answered != 2 || q.Numbers == nil || q.Numbers.Count != 2 || q.Numbers.Mean != 25 || q.Numbers.Median != 25 ||
		q.Numbers.Min != "20" || q.Numbers.Max != "30" {
		t.Errorf("age: %+v %+v", q, q.Numbers)
	}
	if q := question(t, r, "fav"); q.Answered != 3 || len(q.Options) != 2 || q.Options[0].Count != 1 || q.Options[0].Percent != 33.3 ||
		q.Options[1].Count != 2 || q.Options[1].Percent != 66.7 || q.Options[1].Label != "B" {
		t.Errorf("fav: %+v", q)
	}
	if q := question(t, r, "why"); q.Answered != 2 || len(q.Texts) != 2 {
		t.Errorf("why: %+v", q)
	}
	q := question(t, r, "grid")
	if q.Answered != 2 || len(q.Rows) != 2 || q.Rows[0].Answered != 2 || q.Rows[0].Options[0].Count != 2 || q.Rows[0].Options[0].Percent != 100 ||
		q.Rows[1].Options[0].Count != 1 || q.Rows[1].Options[1].Count != 1 {
		t.Errorf("grid: %+v", q)
	}

	// Filters.
	if r := results(t, f.do("GET", base+"/results?group="+g.String(), "", w.ProfA)); r.Counts.Responses != 1 || question(t, r, "name").Texts[0] != "Badr" {
		t.Errorf("group filter: %+v", r.Counts)
	}
	if r := results(t, f.do("GET", base+"/results?source=public", "", w.ProfA)); r.Counts.Responses != 0 || question(t, r, "fav").Answered != 0 {
		t.Errorf("source filter: %+v", r.Counts)
	}
	if r := results(t, f.do("GET", base+"/results?from="+today()+"&to="+today(), "", w.ProfA)); r.Counts.Responses != 3 {
		t.Errorf("today: %+v", r.Counts)
	}
	if r := results(t, f.do("GET", base+"/results?to=2026-01-01", "", w.ProfA)); r.Counts.Responses != 0 {
		t.Errorf("before: %+v", r.Counts)
	}
	want(t, f.do("GET", base+"/results?source=x", "", w.ProfA), http.StatusBadRequest, "invalid_filter")
	want(t, f.do("GET", base+"/results?group="+uuid.NewString(), "", w.ProfA), http.StatusBadRequest, "unknown_group")
	want(t, f.do("GET", base+"/results?from=2026-13-01", "", w.ProfA), http.StatusBadRequest, "invalid_filter")
	want(t, f.do("GET", base+"/results?from=2026-12-02&to=2026-12-01", "", w.ProfA), http.StatusBadRequest, "invalid_filter")

	// The response list and one response: identified, with the names.
	l := responses(t, f.do("GET", base+"/responses", "", w.ProfA))
	if len(l.Responses) != 3 || l.Counts.Responses != 3 || l.Responses[2].Member == nil || l.Responses[2].Member.Name != "Amina" ||
		string(l.Responses[2].Answers["name"]) != `"Amina"` {
		t.Fatalf("list: %+v", l)
	}
	if l := responses(t, f.do("GET", base+"/responses?limit=2&offset=1", "", w.ProfA)); len(l.Responses) != 2 {
		t.Errorf("page: %d", len(l.Responses))
	}
	want(t, f.do("GET", base+"/responses?limit=0", "", w.ProfA), http.StatusBadRequest, "invalid_filter")
	rec := f.do("GET", base+"/responses/"+l.Responses[0].ID.String(), "", w.ProfA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Chama"`) {
		t.Errorf("one: %d %s", rec.Code, rec.Body)
	}
	want(t, f.do("GET", base+"/responses/"+uuid.NewString(), "", w.ProfA), http.StatusNotFound, "not_found")
	other := f.newSurvey(t, class, "")
	want(t, f.do("GET", other+"/responses/"+l.Responses[0].ID.String(), "", w.ProfA), http.StatusNotFound, "not_found")

	// Who answered.
	rec = f.do("GET", base+"/respondents", "", w.ProfA)
	var rs struct {
		Respondents []surveys.Respondent
		Answered    int
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &rs) != nil || len(rs.Respondents) != 3 || rs.Answered != 3 {
		t.Errorf("respondents: %d %s", rec.Code, rec.Body)
	}

	// Isolation: another org's professor 404, a student and the admin 403.
	for _, p := range []string{"/results", "/responses", "/respondents", "/responses/" + l.Responses[0].ID.String()} {
		want(t, f.do("GET", base+p, "", w.ProfB), http.StatusNotFound, "")
		want(t, f.do("GET", base+p, "", w.StudentAC), http.StatusForbidden, "")
		want(t, f.do("GET", base+p, "", w.AdminC), http.StatusForbidden, "")
	}
}

// TestSurveyResultsAnonymity (SV-T02s): an anonymous survey's answers show
// only from MinAnonymousResults responses on, never with a student.
func TestSurveyResultsAnonymity(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, memberA := f.class(t, "L3 Info")
	base := f.newSurvey(t, class, `{"anonymous":true}`)
	f.open(t, base)
	me := meOf(base)
	cookies := []*http.Cookie{w.StudentAC}
	members := []uuid.UUID{memberA}
	for i := range 4 {
		acc, m, c := f.student(t, class, "active")
		f.exec(t, `UPDATE accounts SET display_name = $2 WHERE id = $1`, acc, fmt.Sprintf("Etudiant%d", i))
		cookies, members = append(cookies, c), append(members, m)
	}
	g := f.group(t, class, members[1])
	for i, c := range cookies[:4] {
		mine(t, f.do("POST", me+"/responses", fmt.Sprintf(`{"answers":{"name":"Secret%d","age":%d}}`, i, 20+i), c), http.StatusCreated)
	}

	// Four: withheld everywhere.
	r := results(t, f.do("GET", base+"/results", "", w.ProfA))
	if c := r.Counts; c.Responses != 0 || c.Anonymous != 4 || c.Withheld != 4 || c.Respondents != 4 {
		t.Errorf("counts below the floor: %+v", c)
	}
	if q := question(t, r, "name"); q.Answered != 0 || len(q.Texts) != 0 {
		t.Errorf("name below the floor: %+v", q)
	}
	if l := responses(t, f.do("GET", base+"/responses", "", w.ProfA)); len(l.Responses) != 0 || l.Counts.Withheld != 4 {
		t.Errorf("list below the floor: %+v", l)
	}
	var rid uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM survey_responses LIMIT 1`).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	want(t, f.do("GET", base+"/responses/"+rid.String(), "", w.ProfA), http.StatusNotFound, "not_found")
	// Who answered stays visible (never what).
	if rec := f.do("GET", base+"/respondents", "", w.ProfA); !strings.Contains(rec.Body.String(), `"submitted_count":1`) {
		t.Errorf("respondents: %s", rec.Body)
	}

	// Five: shown, never with a member.
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Secret4"}}`, cookies[4]), http.StatusCreated)
	r = results(t, f.do("GET", base+"/results", "", w.ProfA))
	if c := r.Counts; c.Responses != 5 || c.Withheld != 0 {
		t.Errorf("counts at the floor: %+v", c)
	}
	if q := question(t, r, "name"); q.Answered != 5 || len(q.Texts) != 5 {
		t.Errorf("name at the floor: %+v", q)
	}
	rec := f.do("GET", base+"/responses", "", w.ProfA)
	l := responses(t, rec)
	if len(l.Responses) != 5 {
		t.Fatalf("list at the floor: %+v", l)
	}
	for _, x := range l.Responses {
		if x.Member != nil {
			t.Errorf("anonymous response: %+v", x)
		}
	}
	for _, m := range members {
		if strings.Contains(rec.Body.String(), m.String()) {
			t.Errorf("a member id in the anonymous list")
		}
	}
	if strings.Contains(rec.Body.String(), "Etudiant") || strings.Contains(rec.Body.String(), w.StudentA.ID.String()) {
		t.Errorf("a student in the anonymous list: %s", rec.Body)
	}
	rec = f.do("GET", base+"/responses/"+rid.String(), "", w.ProfA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"member":null`) {
		t.Errorf("one anonymous: %d %s", rec.Code, rec.Body)
	}
	// A group filter cannot single out anyone: anonymous responses have no member.
	if r := results(t, f.do("GET", base+"/results?group="+g.String(), "", w.ProfA)); r.Counts.Responses != 0 || r.Counts.Anonymous != 0 {
		t.Errorf("group filter on an anonymous survey: %+v", r.Counts)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE member_id IS NOT NULL`); n != 0 {
		t.Errorf("anonymous responses with a member: %d", n)
	}
}

// TestSurveyJobs (SV-T02s): the scheduled opening's notice, the reminder
// and the closing job, each once however often the sweeper runs.
func TestSurveyJobs(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	ctx := context.Background()
	class, _ := f.class(t, "L3 Info")
	accB, _, cB := f.student(t, class, "active")
	base := f.newSurvey(t, class, `{"reminder_hours":24}`)
	sid := base[strings.LastIndex(base, "/")+1:]
	run := func() {
		t.Helper()
		if err := f.svc.RunDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	told := func(account uuid.UUID, kind string) int {
		t.Helper()
		return len(nt.Payloads(t, f.owner, account, kind))
	}

	// A scheduled opening: told when it comes, once.
	f.exec(t, `UPDATE surveys SET opens_at = now() + interval '1 day' WHERE id = $1`, sid)
	f.open(t, base)
	run()
	if told(w.StudentA.ID, notify.SurveyOpened) != 0 {
		t.Fatal("told before the opening")
	}
	f.exec(t, `UPDATE surveys SET opens_at = now() - interval '1 minute' WHERE id = $1`, sid)
	run()
	run()
	if told(w.StudentA.ID, notify.SurveyOpened) != 1 || told(accB, notify.SurveyOpened) != 1 {
		t.Errorf("opening notices: %d %d", told(w.StudentA.ID, notify.SurveyOpened), told(accB, notify.SurveyOpened))
	}

	// The reminder: reminder_hours before the closing date, to those who
	// have not answered, once.
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"name":"Badr"}}`, cB), http.StatusCreated)
	f.exec(t, `UPDATE surveys SET closes_at = now() + interval '30 hours' WHERE id = $1`, sid)
	run()
	if told(w.StudentA.ID, notify.SurveyReminder) != 0 {
		t.Fatal("reminded too early")
	}
	f.exec(t, `UPDATE surveys SET closes_at = now() + interval '2 hours' WHERE id = $1`, sid)
	run()
	run()
	if ps := nt.Payloads(t, f.owner, w.StudentA.ID, notify.SurveyReminder); len(ps) != 1 || ps[0]["closes_at"] == nil || ps[0]["survey"] != sid {
		t.Errorf("reminder: %+v", ps)
	}
	if told(accB, notify.SurveyReminder) != 0 {
		t.Error("a student who answered was reminded")
	}
	// A new closing date: the reminder goes again.
	paris, _ := time.LoadLocation("Europe/Paris")
	closes := time.Now().Add(3 * time.Hour).In(paris).Format("2006-01-02T15:04")
	survey(t, f.do("PUT", base, fmt.Sprintf(`{"title":"Avis","closes_at":%q,"reminder_hours":24}`, closes), w.ProfA), http.StatusOK)
	run()
	if told(w.StudentA.ID, notify.SurveyReminder) != 2 {
		t.Errorf("reminder after a new closing date: %d", told(w.StudentA.ID, notify.SurveyReminder))
	}
	// A new delay alone, the same closing date: again.
	survey(t, f.do("PUT", base, fmt.Sprintf(`{"title":"Avis","closes_at":%q,"reminder_hours":12}`, closes), w.ProfA), http.StatusOK)
	run()
	if told(w.StudentA.ID, notify.SurveyReminder) != 3 {
		t.Errorf("reminder after a new delay: %d", told(w.StudentA.ID, notify.SurveyReminder))
	}

	// The closing date passes: closed, the professor told the count, once.
	before := audits(t, f, "survey.closed")
	f.exec(t, `UPDATE surveys SET opens_at = NULL, closes_at = now() - interval '1 minute' WHERE id = $1`, sid)
	run()
	run()
	if n := f.count(t, `SELECT count(*) FROM surveys WHERE id = $1 AND status = 'closed' AND closed_at IS NOT NULL AND close_notified_at IS NOT NULL`, sid); n != 1 {
		t.Errorf("not closed: %d", n)
	}
	ps := nt.Payloads(t, f.owner, w.A.Professor.ID, notify.SurveyClosed)
	if len(ps) != 1 || fmt.Sprint(ps[0]["responses"]) != "1" || ps[0]["survey_title"] != "Avis" {
		t.Errorf("closing notice: %+v", ps)
	}
	if audits(t, f, "survey.closed") != before+1 {
		t.Error("closing not audited once")
	}
	if s := survey(t, f.do("GET", base, "", w.ProfA), http.StatusOK); s.State != "closed" {
		t.Errorf("state: %s", s.State)
	}
	// A public-only survey's opening tells no student.
	f.exec(t, `UPDATE orgs SET public_surveys_enabled = true WHERE id = $1`, w.A.Org.ID)
	pub := f.newSurvey(t, class, "")
	survey(t, f.do("PUT", pub+"/access", `{"access":"public","public_cap":10}`, w.ProfA), http.StatusOK)
	f.open(t, pub)
	f.exec(t, `UPDATE surveys SET open_notified_at = NULL WHERE id = $1`, pub[strings.LastIndex(pub, "/")+1:])
	run()
	if told(w.StudentA.ID, notify.SurveyOpened) != 1 {
		t.Error("a public survey told the students")
	}
}

// TestSurveyDataRights (SV-T02s): the student's export (identified answers,
// participation, drafts; never an anonymous answer), the merge, the member
// delete and the purge.
func TestSurveyDataRights(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	ctx := context.Background()
	org := w.A.Org.ID
	class, memberA := f.class(t, "L3 Info")
	idBase := f.newSurvey(t, class, "")
	anBase := f.newSurvey(t, class, `{"anonymous":true}`)
	drBase := f.newSurvey(t, class, `{"anonymous":true}`)
	for _, b := range []string{idBase, anBase, drBase} {
		f.open(t, b)
	}
	mine(t, f.do("POST", meOf(idBase)+"/responses", `{"answers":{"name":"Amina"}}`, w.StudentAC), http.StatusCreated)
	mine(t, f.do("POST", meOf(anBase)+"/responses", `{"answers":{"name":"Secret"}}`, w.StudentAC), http.StatusCreated)
	mine(t, f.do("PUT", meOf(drBase)+"/draft", `{"answers":{"name":"Brouillon"}}`, w.StudentAC), http.StatusOK)
	// An identified response with an "other" text and a number, for the purge.
	otBase := f.newSurvey(t, class, "")
	survey(t, f.do("PUT", otBase+"/form", `{"pages":[{"questions":[{"key":"n","type":"number","label":"N"},
		{"key":"c","type":"single_choice","label":"C","settings":{"allow_other":true},"options":[{"value":"a","label":"A"}]}]}]}`, w.ProfA), http.StatusOK)
	f.open(t, otBase)
	mine(t, f.do("POST", meOf(otBase)+"/responses", `{"answers":{"n":7,"c":{"other":"Mon adresse"}}}`, w.StudentAC), http.StatusCreated)

	dr := datarights.New(f.api, datarights.Config{})
	export := func(account uuid.UUID) (datarights.Export, string) {
		t.Helper()
		var buf bytes.Buffer
		e, err := dr.Archive(ctx, &buf, account, org)
		if err != nil {
			t.Fatal(err)
		}
		return e, buf.String()
	}
	e, zip := export(w.StudentA.ID)
	if len(e.SurveyAnswers) != 3 || e.SurveyAnswers[0].Value != "Amina" || e.SurveyAnswers[0].Question != "name" || e.SurveyAnswers[2].Other != "Mon adresse" {
		t.Errorf("export answers: %+v", e.SurveyAnswers)
	}
	if len(e.SurveyParticipation) != 3 || e.SurveyParticipation[0].Responses != 1 {
		t.Errorf("export participation: %+v", e.SurveyParticipation)
	}
	if len(e.SurveyDrafts) != 1 || !e.SurveyDrafts[0].Anonymous || !strings.Contains(string(e.SurveyDrafts[0].Answers), "Brouillon") {
		t.Errorf("export drafts: %+v", e.SurveyDrafts)
	}
	for _, name := range []string{"survey_answers.csv", "survey_participation.csv", "survey_drafts.csv"} {
		if !strings.Contains(zip, name) {
			t.Errorf("%s not in the archive", name)
		}
	}
	if b, _ := json.Marshal(e); strings.Contains(string(b), "Secret") {
		t.Error("an anonymous answer in the export")
	}

	// The merge: the absorbed account's responses follow its membership.
	absorb, memberX, cX := f.student(t, class, "active")
	mine(t, f.do("POST", meOf(idBase)+"/responses", `{"answers":{"name":"Xavier"}}`, cX), http.StatusCreated)
	mine(t, f.do("POST", meOf(anBase)+"/responses", `{"answers":{"name":"SecretX"}}`, cX), http.StatusCreated)
	keep := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'K')`, keep, org, keep.String()+"@etu.test")
	var res string
	if err := f.owner.QueryRow(ctx, `SELECT app_merge_students($1, $2, $3, $4)::text`, org, keep, absorb, w.Admin.ID).Scan(&res); err != nil || strings.Contains(res, "error") {
		t.Fatalf("merge: %s %v", res, err)
	}
	if e, _ := export(keep); len(e.SurveyAnswers) != 1 || e.SurveyAnswers[0].Value != "Xavier" {
		t.Errorf("merged export: %+v", e.SurveyAnswers)
	}

	// The member delete: the member's identified responses, respondent rows
	// and drafts go; the anonymous responses (no member) stay.
	if err := f.owner.QueryRow(ctx, `SELECT app_delete_class_member($1, $2, $3, $4)::text`, org, class, memberX, w.A.Professor.ID).Scan(&res); err != nil || strings.Contains(res, "error") {
		t.Fatalf("member delete: %s %v", res, err)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE member_id = $1`, memberX); n != 0 {
		t.Errorf("identified responses after the member delete: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_respondents WHERE member_id = $1`, memberX); n != 0 {
		t.Errorf("respondents after the member delete: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses WHERE member_id IS NULL`); n != 2 {
		t.Errorf("anonymous responses after the member delete: %d", n)
	}

	// The purge: her drafts go; her identified response and respondent rows
	// stay with the "former" member.
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, w.StudentA.ID)
	var former *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, w.StudentA.ID).Scan(&former); err != nil || former == nil {
		t.Fatalf("purge: %v %v", former, err)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_drafts WHERE member_id = $1`, memberA); n != 0 {
		t.Errorf("drafts after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_responses r JOIN class_members m ON m.id = r.member_id WHERE r.member_id = $1 AND m.account_id = $2`, memberA, *former); n != 2 {
		t.Errorf("identified response after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_respondents WHERE member_id = $1`, memberA); n != 3 {
		t.Errorf("respondents after the purge: %d", n)
	}
	// Her free texts are cleared, the rows and the other values kept.
	if n := f.count(t, `SELECT count(*) FROM survey_answers a JOIN survey_responses r ON r.id = a.response_id
		WHERE r.member_id = $1 AND (a.value_text <> '' OR a.value_other <> '')`, memberA); n != 0 {
		t.Errorf("free texts after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_answers a JOIN survey_responses r ON r.id = a.response_id
		WHERE r.member_id = $1 AND (a.value_number = 7 OR a.value_other = '' OR a.value_text = '')`, memberA); n != 3 {
		t.Errorf("answer rows after the purge: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM survey_answers WHERE value_text = 'Secret' OR value_text = 'SecretX'`); n != 2 {
		t.Errorf("anonymous answers after the purge: %d", n)
	}
}

// TestSurveyResultTypes (SV-T02s): the summaries of a ranking, a rating,
// yes/no, a date and a multiple choice with "other".
func TestSurveyResultTypes(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	sv := survey(t, f.do("POST", fmt.Sprintf("/app/classes/%s/surveys", class), `{"title":"Types"}`, w.ProfA), http.StatusCreated)
	base := fmt.Sprintf("/app/classes/%s/surveys/%s", class, sv.ID)
	survey(t, f.do("PUT", base+"/form", `{"pages":[{"questions":[
		{"key":"rk","type":"ranking","label":"R","options":[{"value":"a","label":"A"},{"value":"b","label":"B"},{"value":"c","label":"C"}]},
		{"key":"note","type":"rating","label":"N"},
		{"key":"ok","type":"yes_no","label":"Y"},
		{"key":"day","type":"date","label":"D"},
		{"key":"many","type":"multiple_choice","label":"M","settings":{"allow_other":true},"options":[{"value":"x","label":"X"},{"value":"y","label":"Y"}]}
	]}]}`, w.ProfA), http.StatusOK)
	f.open(t, base)
	_, _, cB := f.student(t, class, "active")
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"rk":["a","b","c"],"note":4,"ok":true,"day":"2026-03-01","many":{"values":["x"],"other":"Autre"}}}`, w.StudentAC), http.StatusCreated)
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"rk":["b","a","c"],"note":5,"ok":false,"day":"2026-05-01","many":["x","y"]}}`, cB), http.StatusCreated)

	r := results(t, f.do("GET", base+"/results", "", w.ProfA))
	rk := question(t, r, "rk")
	if len(rk.Ranking) != 3 || rk.Ranking[0].MeanPosition != 1.5 || rk.Ranking[0].First != 1 || rk.Ranking[2].MeanPosition != 3 || rk.Ranking[2].First != 0 {
		t.Errorf("ranking: %+v", rk.Ranking)
	}
	note := question(t, r, "note")
	if note.Numbers == nil || note.Numbers.Mean != 4.5 || note.Numbers.Min != "4" || note.Numbers.Max != "5" || len(note.Options) != 2 || note.Options[0].Value != "4" || note.Options[0].Percent != 50 {
		t.Errorf("rating: %+v %+v", note, note.Numbers)
	}
	if ok := question(t, r, "ok"); ok.Options[0].Count != 1 || ok.Options[1].Count != 1 || ok.Answered != 2 {
		t.Errorf("yes/no: %+v", ok)
	}
	if day := question(t, r, "day"); day.Range == nil || day.Range.Min != "2026-03-01" || day.Range.Max != "2026-05-01" {
		t.Errorf("date: %+v", day)
	}
	many := question(t, r, "many")
	if many.Options[0].Count != 2 || many.Options[0].Percent != 100 || many.Options[1].Count != 1 || many.Other == nil || *many.Other != 1 ||
		len(many.Texts) != 1 || many.Texts[0] != "Autre" {
		t.Errorf("multiple: %+v", many)
	}
}

// TestSurveyResultsFilterFloor (SV-T02s): a filter that leaves out one to
// four anonymous responses withholds the filtered set's anonymous ones, so
// the difference with the whole results shows no answer (a both survey).
func TestSurveyResultsFilterFloor(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	f.exec(t, `UPDATE orgs SET public_surveys_enabled = true WHERE id = $1`, w.A.Org.ID)
	base := f.newSurvey(t, class, `{"anonymous":true}`)
	survey(t, f.do("PUT", base+"/access", `{"access":"both","public_cap":100}`, w.ProfA), http.StatusOK)
	f.open(t, base)
	sid := base[strings.LastIndex(base, "/")+1:]
	cookies := []*http.Cookie{w.StudentAC}
	for range 4 {
		_, _, c := f.student(t, class, "active")
		cookies = append(cookies, c)
	}
	for i, c := range cookies {
		mine(t, f.do("POST", meOf(base)+"/responses", fmt.Sprintf(`{"answers":{"name":"Classe%d"}}`, i), c), http.StatusCreated)
	}
	// Two public responses (as the public submit stores them).
	for i := range 2 {
		rid := uuid.New()
		f.exec(t, `INSERT INTO survey_responses (id, survey_id, org_id, class_id, source, submitted_at, updated_at)
			VALUES ($1, $2, $3, $4, 'public', date_trunc('day', now()), date_trunc('day', now()))`, rid, sid, w.A.Org.ID, class)
		f.exec(t, `INSERT INTO survey_answers (response_id, question_id, survey_id, org_id, class_id, value_text)
			SELECT $1, q.id, q.survey_id, q.org_id, q.class_id, $2 FROM survey_questions q WHERE q.survey_id = $3 AND q.key = 'name'`,
			rid, fmt.Sprintf("Public%d", i), sid)
	}
	check := func(query string, shown, withheld int64) {
		t.Helper()
		r := results(t, f.do("GET", base+"/results"+query, "", w.ProfA))
		if r.Counts.Responses != shown || r.Counts.Withheld != withheld || question(t, r, "name").Answered != shown {
			t.Errorf("%q: %+v", query, r.Counts)
		}
		if l := responses(t, f.do("GET", base+"/responses"+query, "", w.ProfA)); int64(len(l.Responses)) != shown {
			t.Errorf("%q list: %d", query, len(l.Responses))
		}
	}
	check("", 7, 0)
	// The day of the public responses' stamp (a UTC midnight) in the org's
	// zone: between 23:00 and midnight UTC it is the day before today().
	var day string
	if err := f.owner.QueryRow(context.Background(), `SELECT to_char(date_trunc('day', now()) AT TIME ZONE 'Europe/Paris', 'YYYY-MM-DD')`).Scan(&day); err != nil {
		t.Fatal(err)
	}
	check("?from="+day, 7, 0)
	check("?source=class", 0, 5) // five shown, but two left out: their difference is the public answers
	check("?source=public", 0, 2)
}
