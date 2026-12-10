package surveys_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
)

// readCSV parses an exported CSV.
func readCSV(t *testing.T, rec *httptest.ResponseRecorder, comma rune) [][]string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	rd := csv.NewReader(bytes.NewReader(rec.Body.Bytes()))
	rd.Comma = comma
	rd.FieldsPerRecord = -1
	rows, err := rd.ReadAll()
	if err != nil {
		t.Fatalf("csv: %v %q", err, rec.Body)
	}
	return rows
}

func readJSON(t *testing.T, rec *httptest.ResponseRecorder) []map[string]any {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	var out []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v %s", err, rec.Body)
	}
	return out
}

type preview struct {
	Columns []struct {
		Name, Source, Type string
	}
	Rows       [][]any
	TotalRows  int `json:"total_rows"`
	Dictionary []surveys.DictionaryEntry
	Log        []surveys.LogEntry
	Counts     surveys.ResultCounts
	Available  []surveys.Available
}

func previewOf(t *testing.T, rec *httptest.ResponseRecorder) preview {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Preview preview }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Preview
}

// TestSurveyExport (SV-T05s): the formats and layouts, the column control,
// a missing rule, a replacement and one-hot in the file, the identity
// columns, formula injection, the filters, the preview, the audit and the
// isolation.
func TestSurveyExport(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, memberA := f.class(t, "L3 Info")
	f.exec(t, `UPDATE accounts SET display_name = 'Amina' WHERE id = $1`, w.StudentA.ID)
	f.exec(t, `INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_id_confirmed_at) VALUES ($1, $2, 'E123', now())`,
		w.StudentA.ID, w.A.Org.ID)
	g := f.group(t, class, memberA)
	base := f.newSurvey(t, class, "")
	f.open(t, base)
	me := meOf(base)
	accB, _, cB := f.student(t, class, "active")
	f.exec(t, `UPDATE accounts SET display_name = 'Badr' WHERE id = $1`, accB)
	_, _, cC := f.student(t, class, "active")
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"=cmd|' /C calc'!A0","age":20,"fav":"a","grid":{"r1":"1","r2":"2"}}}`, w.StudentAC), http.StatusCreated)
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Badr","age":30,"fav":"b","why":"car","grid":{"r1":"1"}}}`, cB), http.StatusCreated)
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Chama","fav":"b","why":"oui"}}`, cC), http.StatusCreated)
	exports := 0

	// The default: CSV, wide, the metadata and every question, oldest first.
	rec := f.do("POST", base+"/export", `{}`, w.ProfA)
	exports++
	if ct := rec.Header().Get("Content-Type"); ct != "text/csv; charset=utf-8" || !strings.Contains(rec.Header().Get("Content-Disposition"), "enquete") {
		t.Errorf("headers: %v", rec.Header())
	}
	rows := readCSV(t, rec, ',')
	if !slices.Equal(rows[0], []string{"response_id", "source", "submitted_at", "name", "age", "fav", "why", "grid"}) || len(rows) != 4 {
		t.Fatalf("default: %q", rows)
	}
	if r := rows[1]; r[3] != "'=cmd|' /C calc'!A0" || r[4] != "20" || r[5] != "a" || r[6] != "" || r[7] != "r1=1; r2=2" || r[1] != "class" {
		t.Errorf("first row (formula prefixed): %q", r)
	}
	if strings.Contains(rec.Body.String(), "Amina") {
		t.Error("no identity column unless asked")
	}

	// The column control: identity, a rename with a replacement, a type with
	// a missing rule and its flag, one-hot; ";" separated.
	cfg := `{"config":{"columns":[{"source":"_student_name"},{"source":"_student_id"},{"source":"_groups"},
		{"source":"name","name":"Nom","pipeline":[{"op":"replace","rules":[{"from":"Badr","to":"B."}]}]},
		{"source":"age","type":"integer","missing":{"action":"mean","flag":true}},
		{"source":"fav","onehot":{}},{"source":"why","include":false}],
		"rows":[{"op":"filter","conditions":[{"column":"age","op":"gt","value":"0"}]}],
		"format":{"type":"csv","delimiter":";"}}}`
	rows = readCSV(t, f.do("POST", base+"/export", cfg, w.ProfA), ';')
	exports++
	if !slices.Equal(rows[0], []string{"student_name", "student_id", "groups", "Nom", "age", "age_is_missing", "fav_a", "fav_b"}) || len(rows) != 4 {
		t.Fatalf("configured: %q", rows)
	}
	if !slices.Equal(rows[1], []string{"Amina", "E123", "TD1", "'=cmd|' /C calc'!A0", "20", "0", "1", "0"}) ||
		!slices.Equal(rows[2][3:], []string{"B.", "30", "0", "0", "1"}) || rows[2][1] != "" ||
		!slices.Equal(rows[3][3:], []string{"Chama", "25", "1", "0", "1"}) {
		t.Errorf("configured rows: %q", rows)
	}

	// JSON: typed values, no prefix; JSON Lines.
	recs := readJSON(t, f.do("POST", base+"/export", `{"config":{"format":{"type":"json"}}}`, w.ProfA))
	exports++
	if len(recs) != 3 || recs[0]["name"] != "=cmd|' /C calc'!A0" || recs[0]["age"] != 20.0 || recs[2]["age"] != nil {
		t.Errorf("json: %+v", recs)
	}
	rec = f.do("POST", base+"/export", `{"config":{"format":{"type":"json","lines":true}}}`, w.ProfA)
	exports++
	if rec.Code != http.StatusOK || strings.Count(rec.Body.String(), "\n") != 3 || rec.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Errorf("json lines: %d %q", rec.Code, rec.Body)
	}

	// XLSX with the dictionary and the log.
	rec = f.do("POST", base+"/export", `{"config":{"format":{"type":"xlsx","dictionary":true,"log":true}}}`, w.ProfA)
	exports++
	if rec.Code != http.StatusOK {
		t.Fatalf("xlsx: %d %s", rec.Code, rec.Body)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil || len(z.File) != 7 || z.File[0].Name != "[Content_Types].xml" {
		t.Fatalf("xlsx zip: %v", err)
	}
	// A reader's view: the workbook names three sheets, each a part with rows.
	parts := map[string]string{}
	for _, zf := range z.File {
		rc, _ := zf.Open()
		var b bytes.Buffer
		_, _ = b.ReadFrom(rc)
		parts[zf.Name] = b.String()
	}
	if wb := parts["xl/workbook.xml"]; strings.Count(wb, "<sheet ") != 3 || !strings.Contains(wb, `name="dictionary"`) {
		t.Errorf("workbook: %s", wb)
	}
	for i, want := range []int{4, 9, 2} { // the dictionary: a header and the 8 columns
		sheet := parts[fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)]
		if n := strings.Count(sheet, "<row "); (i == 0 && n != want) || (i > 0 && n < want) {
			t.Errorf("sheet %d: %d rows", i+1, n)
		}
	}

	// Long and expanded.
	recs = readJSON(t, f.do("POST", base+"/export", `{"config":{"layout":"long","format":{"type":"json"}}}`, w.ProfA))
	exports++
	if len(recs) != 18 {
		t.Fatalf("long: %d %+v", len(recs), recs)
	}
	found := false
	for _, x := range recs {
		if x["question"] == "grid" && x["item"] == "r2" && x["value"] == "2" {
			found = true
		}
	}
	if !found {
		t.Errorf("long grid row: %+v", recs)
	}
	recs = readJSON(t, f.do("POST", base+"/export", `{"config":{"multi":"expanded","format":{"type":"json"}}}`, w.ProfA))
	exports++
	if recs[0]["grid_r2"] != "2" || recs[1]["grid_r2"] != nil {
		t.Errorf("expanded: %+v", recs)
	}

	// Filters.
	if recs := readJSON(t, f.do("POST", base+"/export?group="+g.String(), `{"config":{"format":{"type":"json"}}}`, w.ProfA)); len(recs) != 1 {
		t.Errorf("group filter: %+v", recs)
	}
	exports++
	if recs := readJSON(t, f.do("POST", base+"/export?source=public", `{"config":{"format":{"type":"json"}}}`, w.ProfA)); len(recs) != 0 {
		t.Errorf("source filter: %+v", recs)
	}
	exports++
	want(t, f.do("POST", base+"/export?source=x", `{}`, w.ProfA), http.StatusBadRequest, "invalid_filter")

	// The preview: rows after the row steps, the dictionary, the columns available.
	p := previewOf(t, f.do("POST", base+"/export/preview", `{"config":{"rows":[{"op":"sort","by":[{"column":"age","desc":true}]}]}}`, w.ProfA))
	if p.TotalRows != 3 || len(p.Rows) != 3 || p.Rows[0][4] != 30.0 || len(p.Dictionary) != len(p.Columns) || p.Counts.Responses != 3 ||
		!slices.ContainsFunc(p.Available, func(a surveys.Available) bool { return a.ID == "_student_name" && a.Identity }) {
		t.Errorf("preview: %+v", p)
	}

	// Errors.
	want(t, f.do("POST", base+"/export", `{"config":{"columns":[{"source":"nope"}],"format":{}}}`, w.ProfA), http.StatusBadRequest, "unknown_column")
	want(t, f.do("POST", base+"/export", `{"config":{"format":{"type":"pdf"}}}`, w.ProfA), http.StatusBadRequest, "invalid_recipe")
	want(t, f.do("POST", base+"/export", `{"config":{"format":{}},"recipe_id":"`+uuid.NewString()+`"}`, w.ProfA), http.StatusBadRequest, "invalid_recipe")
	want(t, f.do("POST", base+"/export", `{"recipe_id":"`+uuid.NewString()+`"}`, w.ProfA), http.StatusNotFound, "not_found")
	want(t, f.do("POST", base+"/export", `{"config":{"columns":[{"source":"name","name":"x"},{"source":"age","name":"x"}],"format":{}}}`, w.ProfA),
		http.StatusBadRequest, "duplicate_column_name")
	big := `{"config":{"format":{},"separator":"` + strings.Repeat("x", 70000) + `"}}`
	want(t, f.do("POST", base+"/export", big, w.ProfA), http.StatusBadRequest, "bad_request")

	// The audit: ids and counts, never a value.
	if n := audits(t, f, "survey.exported"); n != exports {
		t.Errorf("audits: %d, want %d", n, exports)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'survey.exported' AND (meta::text LIKE '%Amina%' OR meta::text LIKE '%cmd%' OR meta::text LIKE '%Badr%')`); n != 0 {
		t.Errorf("a value in the audit")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'survey.exported' AND meta->>'rows' = '3' AND meta->>'format' = 'csv' AND meta ? 'columns'`); n != 2 {
		t.Errorf("audit meta: %d", n)
	}

	// Isolation: another org's professor 404; a student and the admin 403;
	// impersonation 403 (a POST is a write under impersonation).
	for _, p := range []string{"/export", "/export/preview"} {
		want(t, f.do("POST", base+p, `{}`, w.ProfB), http.StatusNotFound, "")
		want(t, f.do("POST", base+p, `{}`, w.StudentAC), http.StatusForbidden, "")
		want(t, f.do("POST", base+p, `{}`, w.AdminC), http.StatusForbidden, "")
	}
	w.EnsureImpersonation(t)
	want(t, f.do("POST", base+"/export", `{}`, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	want(t, f.do("POST", base+"/export/preview", `{}`, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	// Another professor of the same org: not found either (ownership).
	_, colleague := f.colleague(t, "colleague-export")
	want(t, f.do("POST", base+"/export", `{}`, colleague), http.StatusNotFound, "not_found")
	want(t, f.do("POST", base+"/export/preview", `{}`, colleague), http.StatusNotFound, "not_found")
	// Another survey of the class: its own responses only (none).
	other := f.newSurvey(t, class, "")
	if recs := readJSON(t, f.do("POST", other+"/export", `{"config":{"format":{"type":"json"}}}`, w.ProfA)); len(recs) != 0 {
		t.Errorf("another survey: %+v", recs)
	}
	// An archived class still exports (a read).
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if rec := f.do("POST", base+"/export", `{}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// colleague signs in another professor of org A (not the class's owner).
func (f fixture) colleague(t *testing.T, token string) (uuid.UUID, *http.Cookie) {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Colleague')`, id, token+"@a.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.w.A.Org.ID, id)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`,
		id, token, f.w.A.Org.ID)
	return id, &http.Cookie{Name: auth.CookieName, Value: token}
}

// TestSurveyExportOneHotList (SV-T05s): one-hot of a multiple choice in
// the joined layout counts each chosen value.
func TestSurveyExportOneHotList(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	sv := survey(t, f.do("POST", fmt.Sprintf("/app/classes/%s/surveys", class), `{"title":"Choix"}`, w.ProfA), http.StatusCreated)
	base := fmt.Sprintf("/app/classes/%s/surveys/%s", class, sv.ID)
	survey(t, f.do("PUT", base+"/form", `{"pages":[{"title":"P","questions":[{"key":"multi","type":"multiple_choice","label":"M",
		"settings":{"allow_other":true},"options":[{"value":"x","label":"X"},{"value":"y","label":"Y"},{"value":"z","label":"Z"}]}]}]}`, w.ProfA), http.StatusOK)
	f.open(t, base)
	_, _, cB := f.student(t, class, "active")
	_, _, cC := f.student(t, class, "active")
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"multi":["x","y"]}}`, w.StudentAC), http.StatusCreated)
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"multi":{"values":["z"],"other":"autre"}}}`, cB), http.StatusCreated)
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{}}`, cC), http.StatusCreated)
	recs := readJSON(t, f.do("POST", base+"/export", `{"config":{"columns":[{"source":"multi","onehot":{"missing_column":true}}],"format":{"type":"json"}}}`, w.ProfA))
	type row = map[string]any
	wantRows := []row{
		{"multi_x": 1.0, "multi_y": 1.0, "multi_z": 0.0, "multi_other": 0.0, "multi__missing": 0.0},
		{"multi_x": 0.0, "multi_y": 0.0, "multi_z": 1.0, "multi_other": 1.0, "multi__missing": 0.0},
		{"multi_x": 0.0, "multi_y": 0.0, "multi_z": 0.0, "multi_other": 0.0, "multi__missing": 1.0},
	}
	if len(recs) != 3 {
		t.Fatalf("rows: %+v", recs)
	}
	for i, wr := range wantRows {
		if len(recs[i]) != len(wr) {
			t.Errorf("row %d: %+v", i, recs[i])
		}
		for k, v := range wr {
			if recs[i][k] != v {
				t.Errorf("row %d %s: %v, want %v (%+v)", i, k, recs[i][k], v, recs[i])
			}
		}
	}
}

// TestSurveyExportAnonymity (SV-T05s): an anonymous survey has no identity
// column and shows its responses only from MinAnonymousResults on, never
// with a member; their times are kept to the day.
func TestSurveyExportAnonymity(t *testing.T) {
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
	jsonCfg := `{"config":{"format":{"type":"json"}}}`
	if recs := readJSON(t, f.do("POST", base+"/export", jsonCfg, w.ProfA)); len(recs) != 0 {
		t.Errorf("below the floor: %+v", recs)
	}
	if p := previewOf(t, f.do("POST", base+"/export/preview", `{}`, w.ProfA)); p.TotalRows != 0 || p.Counts.Withheld != 4 ||
		slices.ContainsFunc(p.Available, func(a surveys.Available) bool { return a.Identity }) {
		t.Errorf("preview below the floor: %+v", p)
	}
	for _, id := range []string{"_student_name", "_student_id", "_groups"} {
		want(t, f.do("POST", base+"/export", `{"config":{"columns":[{"source":"`+id+`"}],"format":{}}}`, w.ProfA), http.StatusBadRequest,
			"identity_on_anonymous")
	}
	mine(t, f.do("POST", me+"/responses", `{"answers":{"name":"Secret4"}}`, cookies[4]), http.StatusCreated)
	rec := f.do("POST", base+"/export", `{"config":{"columns":[{"source":"_response_id"},{"source":"_submitted_at"},{"source":"_updated_at"},
		{"source":"name"},{"source":"age"}],"format":{"type":"json"}}}`, w.ProfA)
	recs := readJSON(t, rec)
	if len(recs) != 5 {
		t.Fatalf("at the floor: %+v", recs)
	}
	for _, x := range recs {
		if s, _ := x["submitted_at"].(string); len(s) != len("2026-12-07") {
			t.Errorf("an anonymous time kept to the day: %v", x["submitted_at"])
		}
	}
	body := rec.Body.String()
	for _, m := range members {
		if strings.Contains(body, m.String()) {
			t.Error("a member id in the anonymous export")
		}
	}
	if strings.Contains(body, "Etudiant") || strings.Contains(body, w.StudentA.ID.String()) {
		t.Errorf("a student in the anonymous export: %s", body)
	}
	// A group filter cannot single anyone out.
	if recs := readJSON(t, f.do("POST", base+"/export?group="+g.String(), jsonCfg, w.ProfA)); len(recs) != 0 {
		t.Errorf("group filter: %+v", recs)
	}
	// A filter leaving one to four anonymous responses out withholds the rest.
	f.exec(t, `UPDATE survey_responses SET submitted_at = '2026-01-10' WHERE id = (SELECT id FROM survey_responses ORDER BY id LIMIT 1)`)
	if recs := readJSON(t, f.do("POST", base+"/export?from=2026-02-01", jsonCfg, w.ProfA)); len(recs) != 0 {
		t.Errorf("filter floor: %+v", recs)
	}
}

// TestSurveyExportBounds (SV-T05s): more than MaxExportResponses responses
// in the filtered set are refused; the filters narrow it.
func TestSurveyExportBounds(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	base := f.newSurvey(t, class, "")
	sid := uuid.MustParse(path.Base(base))
	f.exec(t, `INSERT INTO survey_responses (id, survey_id, org_id, class_id, source, submitted_at)
		SELECT gen_random_uuid(), $1, $2, $3, 'public', '2026-03-01' FROM generate_series(1, $4::int)`, sid, w.A.Org.ID, class,
		surveys.MaxExportResponses+1)
	want(t, f.do("POST", base+"/export", `{}`, w.ProfA), http.StatusConflict, "too_many_responses")
	want(t, f.do("POST", base+"/export/preview", `{}`, w.ProfA), http.StatusConflict, "too_many_responses")
	if recs := readJSON(t, f.do("POST", base+"/export?to=2026-01-01", `{"config":{"format":{"type":"json"}}}`, w.ProfA)); len(recs) != 0 {
		t.Errorf("narrowed: %d", len(recs))
	}
	f.exec(t, `DELETE FROM survey_responses WHERE id = (SELECT id FROM survey_responses WHERE survey_id = $1 LIMIT 1)`, sid)
	// One-hot of the response id: past the columns, or (left out of the
	// file) past the table's cells, refused before the columns are made.
	want(t, f.do("POST", base+"/export", `{"config":{"columns":[{"source":"_response_id","onehot":{}}],"format":{}}}`, w.ProfA),
		http.StatusBadRequest, "too_many_columns")
	want(t, f.do("POST", base+"/export", `{"config":{"columns":[{"source":"_response_id","include":false,"onehot":{}},{"source":"name"}],"format":{}}}`, w.ProfA),
		http.StatusConflict, "export_too_large")
	if recs := readJSON(t, f.do("POST", base+"/export", `{"config":{"format":{"type":"json"}}}`, w.ProfA)); len(recs) != surveys.MaxExportResponses {
		t.Errorf("at the bound: %d", len(recs))
	}
}

// TestSurveyExportRecipes (SV-T05s): create, list, rename, export with,
// copy onto another survey (keys checked), delete; the bounds, the names,
// the isolation and the audit.
func TestSurveyExportRecipes(t *testing.T) {
	f := newFixture(t, surveys.Config{})
	w := f.w
	class, _ := f.class(t, "L3 Info")
	base := f.newSurvey(t, class, "")
	f.open(t, base)
	mine(t, f.do("POST", meOf(base)+"/responses", `{"answers":{"name":"Amina","age":20}}`, w.StudentAC), http.StatusCreated)
	type recipe struct {
		ID     uuid.UUID
		Name   string
		Config json.RawMessage
	}
	one := func(rec *httptest.ResponseRecorder, status int) recipe {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("want %d, got %d %s", status, rec.Code, rec.Body)
		}
		var v struct{ Recipe recipe }
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return v.Recipe
	}
	cfg := `{"columns":[{"source":"name","name":"Nom"},{"source":"age"}],"format":{"type":"json"}}`
	r1 := one(f.do("POST", base+"/export/recipes", `{"name":" Base ","config":`+cfg+`}`, w.ProfA), http.StatusCreated)
	if r1.Name != "Base" || !strings.Contains(string(r1.Config), `"layout":"wide"`) {
		t.Errorf("created: %+v %s", r1, r1.Config)
	}
	want(t, f.do("POST", base+"/export/recipes", `{"name":"Base","config":`+cfg+`}`, w.ProfA), http.StatusConflict, "recipe_name_taken")
	want(t, f.do("POST", base+"/export/recipes", `{"name":"","config":`+cfg+`}`, w.ProfA), http.StatusBadRequest, "invalid_recipe")
	want(t, f.do("POST", base+"/export/recipes", `{"name":"x"}`, w.ProfA), http.StatusBadRequest, "invalid_recipe")
	want(t, f.do("POST", base+"/export/recipes", `{"name":"x","config":{"columns":[{"source":"zz"}],"format":{}}}`, w.ProfA), http.StatusBadRequest, "unknown_column")
	want(t, f.do("POST", base+"/export/recipes", `{"name":"x","config":{"format":{"type":"csv","oops":1}}}`, w.ProfA), http.StatusBadRequest, "bad_request")

	// Export with it: the file follows it, the audit names it.
	recs := readJSON(t, f.do("POST", base+"/export", `{"recipe_id":"`+r1.ID.String()+`"}`, w.ProfA))
	if len(recs) != 1 || recs[0]["Nom"] != "Amina" || len(recs[0]) != 2 {
		t.Errorf("with the recipe: %+v", recs)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'survey.exported' AND meta->>'recipe' = $1`, r1.ID.String()); n != 1 {
		t.Errorf("audit recipe: %d", n)
	}

	// Update, the name check excepting itself.
	r2 := one(f.do("POST", base+"/export/recipes", `{"name":"Autre","config":{"format":{}}}`, w.ProfA), http.StatusCreated)
	if r := one(f.do("PUT", base+"/export/recipes/"+r1.ID.String(), `{"name":"Base","config":{"layout":"long","format":{}}}`, w.ProfA), http.StatusOK); !strings.Contains(string(r.Config), `"long"`) {
		t.Errorf("updated: %s", r.Config)
	}
	want(t, f.do("PUT", base+"/export/recipes/"+r1.ID.String(), `{"name":"Autre","config":{"format":{}}}`, w.ProfA), http.StatusConflict, "recipe_name_taken")
	want(t, f.do("PUT", base+"/export/recipes/"+uuid.NewString(), `{"name":"Z","config":{"format":{}}}`, w.ProfA), http.StatusNotFound, "not_found")
	rec := f.do("GET", base+"/export/recipes", "", w.ProfA)
	var list struct{ Recipes []recipe }
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Recipes) != 2 || list.Recipes[0].Name != "Autre" {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
	// Put the columns back for the copies.
	one(f.do("PUT", base+"/export/recipes/"+r1.ID.String(), `{"name":"Base","config":`+cfg+`}`, w.ProfA), http.StatusOK)

	// Copy onto another survey: its keys match; onto one without them, refused.
	same := f.newSurvey(t, class, "")
	if r := one(f.do("POST", same+"/export/recipes", `{"name":"Copie","from":"`+r1.ID.String()+`"}`, w.ProfA), http.StatusCreated); r.ID == r1.ID {
		t.Error("a copy has its own id")
	}
	sv := survey(t, f.do("POST", fmt.Sprintf("/app/classes/%s/surveys", class), `{"title":"Autre"}`, w.ProfA), http.StatusCreated)
	diff := fmt.Sprintf("/app/classes/%s/surveys/%s", class, sv.ID)
	survey(t, f.do("PUT", diff+"/form", `{"pages":[{"title":"P","questions":[{"key":"other","type":"short_text","label":"X"}]}]}`, w.ProfA), http.StatusOK)
	want(t, f.do("POST", diff+"/export/recipes", `{"name":"Copie","from":"`+r1.ID.String()+`"}`, w.ProfA), http.StatusBadRequest, "unknown_column")
	want(t, f.do("POST", diff+"/export/recipes", `{"name":"Copie","from":"`+uuid.NewString()+`"}`, w.ProfA), http.StatusNotFound, "not_found")
	// Another professor of the same org cannot copy it onto their own survey.
	colID, colleague := f.colleague(t, "colleague-recipes")
	theirs, _ := f.class(t, "Autre classe")
	f.exec(t, `UPDATE classes SET owner_id = $2 WHERE id = $1`, theirs, colID)
	sv2 := survey(t, f.do("POST", fmt.Sprintf("/app/classes/%s/surveys", theirs), `{"title":"Leur"}`, colleague), http.StatusCreated)
	theirBase := fmt.Sprintf("/app/classes/%s/surveys/%s", theirs, sv2.ID)
	survey(t, f.do("PUT", theirBase+"/form", testForm, colleague), http.StatusOK)
	want(t, f.do("POST", theirBase+"/export/recipes", `{"name":"Vol","from":"`+r1.ID.String()+`"}`, colleague), http.StatusNotFound, "not_found")
	want(t, f.do("GET", base+"/export/recipes", "", colleague), http.StatusNotFound, "not_found")
	want(t, f.do("POST", diff+"/export/recipes", `{"name":"Copie","from":"`+r1.ID.String()+`","config":{"format":{}}}`, w.ProfA), http.StatusBadRequest, "invalid_recipe")

	// The professor's recipes across surveys; another professor sees none.
	var mineList struct{ Recipes []surveys.MyRecipe }
	rec = f.do("GET", "/app/surveys/export-recipes", "", w.ProfA)
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &mineList) != nil || len(mineList.Recipes) != 3 || mineList.Recipes[0].SurveyTitle == "" {
		t.Errorf("my recipes: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/surveys/export-recipes", "", w.ProfB); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), r1.ID.String()) {
		t.Errorf("another professor's list: %d %s", rec.Code, rec.Body)
	}

	// Isolation.
	want(t, f.do("GET", base+"/export/recipes", "", w.ProfB), http.StatusNotFound, "")
	want(t, f.do("POST", base+"/export/recipes", `{"name":"B","config":{"format":{}}}`, w.ProfB), http.StatusNotFound, "")
	want(t, f.do("DELETE", base+"/export/recipes/"+r1.ID.String(), "", w.ProfB), http.StatusNotFound, "")
	want(t, f.do("POST", base+"/export", `{"recipe_id":"`+r1.ID.String()+`"}`, w.ProfB), http.StatusNotFound, "")
	want(t, f.do("GET", base+"/export/recipes", "", w.StudentAC), http.StatusForbidden, "")
	want(t, f.do("GET", "/app/surveys/export-recipes", "", w.StudentAC), http.StatusForbidden, "")
	want(t, f.do("GET", base+"/export/recipes", "", w.AdminC), http.StatusForbidden, "")
	// A recipe of another survey is not this survey's.
	want(t, f.do("PUT", same+"/export/recipes/"+r1.ID.String(), `{"name":"Z","config":{"format":{}}}`, w.ProfA), http.StatusNotFound, "not_found")
	want(t, f.do("POST", same+"/export", `{"recipe_id":"`+r1.ID.String()+`"}`, w.ProfA), http.StatusNotFound, "not_found")
	w.EnsureImpersonation(t)
	want(t, f.do("POST", base+"/export/recipes", `{"name":"I","config":{"format":{}}}`, w.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// Delete.
	if rec := f.do("DELETE", base+"/export/recipes/"+r2.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	want(t, f.do("DELETE", base+"/export/recipes/"+r2.ID.String(), "", w.ProfA), http.StatusNotFound, "not_found")

	// At most MaxRecipes per survey.
	for i := 1; i < surveys.MaxRecipes; i++ {
		one(f.do("POST", base+"/export/recipes", fmt.Sprintf(`{"name":"R%d","config":{"format":{}}}`, i), w.ProfA), http.StatusCreated)
	}
	want(t, f.do("POST", base+"/export/recipes", `{"name":"Trop","config":{"format":{}}}`, w.ProfA), http.StatusConflict, "too_many_recipes")

	// The audit, and a read-only class refuses the writes.
	if n := audits(t, f, "survey.recipe_created"); n != 1+1+1+surveys.MaxRecipes-1 {
		t.Errorf("audit created: %d", n)
	}
	if audits(t, f, "survey.recipe_updated") != 2 || audits(t, f, "survey.recipe_deleted") != 1 {
		t.Error("audit update and delete")
	}
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	want(t, f.do("POST", same+"/export/recipes", `{"name":"Late","config":{"format":{}}}`, w.ProfA), http.StatusConflict, "class_read_only")
	if rec := f.do("GET", base+"/export/recipes", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("read on an archived class: %d", rec.Code)
	}
}
