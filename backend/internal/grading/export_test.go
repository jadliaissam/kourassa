package grading_test

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestGradebookExport (M3-T22): the CSV is the gradebook as its professor
// reads it (the engine's numbers): one line per active student with their
// institutional ID, each column on 20 (missing a 0, excused, pending
// empty), the category averages, the final and the result; drafts marked;
// text never a formula; audited. Another professor, a student and an
// impersonation are refused.
func TestGradebookExport(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	f.exec(t, `UPDATE classes SET grading_config = '{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0}' WHERE id = $1`, f.class)
	exam := f.category(t, "Examen", 100, 0)
	past := f.now.Add(-time.Hour)
	m1 := f.manual(t, &exam, 40, &past) // "Examen écrit", over: an empty cell is missing
	m2 := f.manual(t, &exam, 20, nil)   // no date: an empty cell is pending
	f.exec(t, `UPDATE assessments SET grades_published_at = $2 WHERE id = $1`, m1, f.now)
	amina, bilal, chadia := f.member(t, "=Amina", "active"), f.member(t, "Bilal", "active"), f.member(t, "Chadia", "active")
	f.member(t, "Driss", "removed")
	f.grade(t, m1, amina, 30) // 15 / 20
	f.grade(t, m2, amina, 12) // 12 / 20
	f.override(t, m1, chadia, nil, "certificat")
	// A rattrapage of the written exam: Bilal, missing at the exam (0), gets 14.
	ratt := f.manual(t, nil, 20, nil) // a rattrapage has no category or date of its own
	f.exec(t, `UPDATE assessments SET title = 'Rattrapage', replaces_assessment_id = $2 WHERE id = $1`, ratt, m1)
	f.grade(t, ratt, bilal, 14)
	f.grade(t, ratt, amina, 10)
	// Amina's institutional ID is confirmed; Bilal's typed one is not: left out.
	f.exec(t, `INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_id_confirmed_at) SELECT account_id, org_id, 'E123456', now() FROM class_members WHERE id = $1`, amina)
	f.exec(t, `INSERT INTO student_profiles (account_id, org_id, institutional_id) SELECT account_id, org_id, 'E999999' FROM class_members WHERE id = $1`, bilal)

	path := "/app/classes/" + f.class.String() + "/gradebook/export"
	// The file name: class, semester, prefix, the export time in the org's zone.
	f.exec(t, `UPDATE orgs SET timezone = 'Asia/Tokyo' WHERE id = $1`, w.A.Org.ID)
	f.exec(t, `UPDATE academic_years SET label = '2026-2027' WHERE id = (SELECT year_id FROM semesters s JOIN classes c ON c.semester_id = s.id WHERE c.id = $1)`, f.class)
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	wantName := func(ext string) string {
		return "L3_S1-2026-2027_notes_" + f.now.In(tokyo).Format("2006-01-02_1504") + "." + ext
	}
	nameOK := func(rec *httptest.ResponseRecorder, ext string) bool {
		cd := rec.Header().Get("Content-Disposition")
		_, p, err := mime.ParseMediaType(cd)
		return err == nil && p["filename"] == wantName(ext) && strings.Contains(cd, `filename="`+wantName(ext)+`"; filename*=UTF-8''`+wantName(ext))
	}
	rec := f.do("GET", path+"?format=csv", "", w.ProfA)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !nameOK(rec, "csv") {
		t.Fatalf("export: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	body := rec.Body.Bytes()
	if !bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}) {
		t.Error("no BOM")
	}
	r := csv.NewReader(bytes.NewReader(body[3:]))
	r.Comma = ';'
	lines, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// Each column under its category; the rattrapage names the exam (and is
	// listed under its category, as in the grid); a decimal comma.
	want := [][]string{
		{"Nom", "Nom en arabe", "N° étudiant", "Examen — Examen écrit (/20)", "Examen — Rattrapage (/20) [rattrapage de Examen écrit] [brouillon]", "Examen — Examen écrit (/20) [brouillon]", "Moyenne Examen (/20)", "Moyenne générale (/20)", "Résultat"},
		{"'=Amina", "", "E123456", "15", "10", "12", "13,5", "13,5", "Validé"},
		{"Bilal", "", "", "0 (Absent) → compte 14", "14", "", "14", "14", "Validé"},
		{"Chadia", "", "", "Dispensé", "", "", "", "", ""},
	}
	if len(lines) != len(want) {
		t.Fatalf("lines: %q", lines)
	}
	for i := range want {
		if strings.Join(lines[i], "|") != strings.Join(want[i], "|") {
			t.Errorf("line %d:\n got %q\nwant %q", i, lines[i], want[i])
		}
	}
	if f.audits(t, "gradebook.exported") != 1 {
		t.Error("not audited")
	}

	// Excel, the default (owner, Round 104): the same lines; grades,
	// averages and the final are number cells (Excel shows them with the
	// reader's decimal mark), an absence and an excusal text.
	x := f.do("GET", path, "", w.ProfA)
	if x.Code != http.StatusOK || x.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || !nameOK(x, "xlsx") {
		t.Fatalf("xlsx: %d %v", x.Code, x.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(x.Body.Bytes()), int64(x.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var sheet string
	for _, zf := range z.File {
		if zf.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := zf.Open()
			b, _ := io.ReadAll(rc)
			sheet = string(b)
		}
	}
	for _, want := range []string{
		`<t xml:space="preserve">Examen — Examen écrit (/20)</t>`,
		`<t xml:space="preserve">&#39;=Amina</t>`,                                              // the name, never a formula
		`<c><v>15</v></c><c><v>10</v></c><c><v>12</v></c><c><v>13.5</v></c><c><v>13.5</v></c>`, // Amina's grades, average and final: numbers
		`<t xml:space="preserve">0 (Absent) → compte 14</t>`,
		`<t xml:space="preserve">Dispensé</t>`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet lacks %s:\n%s", want, sheet)
		}
	}
	if rec := f.do("GET", path+"?format=pdf", "", w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown format: %d", rec.Code)
	}
	// Arabic labels.
	if b := f.do("GET", path+"?format=csv&lang=ar", "", w.ProfA).Body.String(); !strings.Contains(b, "الاسم بالحروف اللاتينية") || !strings.Contains(b, "معفى") {
		t.Errorf("ar: %s", b)
	}

	// Refused: another professor (404), a student and the admin (403), an
	// impersonation (a write: the audit row); nothing more audited.
	if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	for name, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
		if rec := f.do("GET", path, "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "gradebook.exported"); n != 3 { // csv, xlsx, csv in ar
		t.Errorf("audits: %d", n)
	}
}

// A cell the category's drop-lowest left out is marked in the file, and the
// average agrees with the book (M10-T05).
func TestGradebookExportDropLowest(t *testing.T) {
	f := newBookFixture(t)
	f.exec(t, `UPDATE classes SET grading_config = '{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0}' WHERE id = $1`, f.class)
	cc := f.category(t, "CC", 1, 0)
	f.exec(t, `UPDATE grade_categories SET drop_lowest = 1 WHERE id = $1`, cc)
	past := f.now.Add(-time.Hour)
	a, b := f.manual(t, &cc, 20, &past), f.manual(t, &cc, 20, &past)
	amina := f.member(t, "Amina", "active")
	f.grade(t, a, amina, 12)
	f.grade(t, b, amina, 4)
	rec := f.do("GET", "/app/classes/"+f.class.String()+"/gradebook/export?format=csv", "", f.w.ProfA)
	r := csv.NewReader(bytes.NewReader(rec.Body.Bytes()[3:]))
	r.Comma = ';'
	lines, err := r.ReadAll()
	if err != nil || len(lines) != 2 {
		t.Fatalf("lines %q %v", lines, err)
	}
	if got := strings.Join(lines[1], "|"); got != "Amina|||12|4 (non comptée)|12|12|Validé" {
		t.Errorf("line: %q", got)
	}
}

// An exam dropped through its rattrapage count is marked once, after the
// "→ compte" text (M10-T05).
func TestGradebookExportDropLowestRattrapage(t *testing.T) {
	f := newBookFixture(t)
	f.exec(t, `UPDATE classes SET grading_config = '{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0}' WHERE id = $1`, f.class)
	cc := f.category(t, "CC", 1, 0)
	f.exec(t, `UPDATE grade_categories SET drop_lowest = 1 WHERE id = $1`, cc)
	past := f.now.Add(-time.Hour)
	exam, other := f.manual(t, &cc, 20, &past), f.manual(t, &cc, 20, &past)
	ratt := f.manual(t, nil, 20, nil)
	f.exec(t, `UPDATE assessments SET title = 'Rattrapage', replaces_assessment_id = $2 WHERE id = $1`, ratt, exam)
	amina := f.member(t, "Amina", "active")
	f.grade(t, exam, amina, 6)
	f.grade(t, ratt, amina, 8)
	f.grade(t, other, amina, 15)
	rec := f.do("GET", "/app/classes/"+f.class.String()+"/gradebook/export?format=csv", "", f.w.ProfA)
	r := csv.NewReader(bytes.NewReader(rec.Body.Bytes()[3:]))
	r.Comma = ';'
	lines, err := r.ReadAll()
	if err != nil || len(lines) != 2 {
		t.Fatalf("lines %q %v", lines, err)
	}
	if got := strings.Join(lines[1], "|"); !strings.Contains(got, "6 → compte 8 (non comptée)") || strings.Count(got, "non comptée") != 1 {
		t.Errorf("line: %q", got)
	}
}

// Both versions of a name (docs/plans/NAMES.md decision 7, N-T04s): the
// export's language's version first, the rows sorted by it, the other one
// second (empty without an Arabic name), both formula-escaped.
func TestGradebookExportNames(t *testing.T) {
	f := newBookFixture(t)
	amina, bilal := f.member(t, "=Amina", "active"), f.member(t, "Bilal", "active")
	f.member(t, "Chadia", "active")
	for m, ar := range map[uuid.UUID]string{amina: "ياسمين", bilal: "بلال"} {
		f.exec(t, `UPDATE accounts SET display_name_ar = $2 WHERE id = (SELECT account_id FROM class_members WHERE id = $1)`, m, ar)
	}
	path := "/app/classes/" + f.class.String() + "/gradebook/export?format=csv&lang="
	read := func(lang string) [][]string {
		t.Helper()
		rec := f.do("GET", path+lang, "", f.w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", lang, rec.Code, rec.Body)
		}
		r := csv.NewReader(bytes.NewReader(rec.Body.Bytes()[3:]))
		r.Comma = ';'
		lines, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		out := make([][]string, len(lines))
		for i, l := range lines {
			out[i] = l[:2]
		}
		return out
	}
	for lang, want := range map[string][][]string{
		"fr": {{"Nom", "Nom en arabe"}, {"'=Amina", "ياسمين"}, {"Bilal", "بلال"}, {"Chadia", ""}},
		"ar": {{"الاسم", "الاسم بالحروف اللاتينية"}, {"Chadia", ""}, {"بلال", "Bilal"}, {"ياسمين", "'=Amina"}},
	} {
		if got := read(lang); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s:\n got %q\nwant %q", lang, got, want)
		}
	}
}
