package grading_test

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
	"time"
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
	rec := f.do("GET", path, "", w.ProfA)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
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
		{"Étudiant", "N° étudiant", "Examen — Examen écrit (/20)", "Examen — Rattrapage (/20) [rattrapage de Examen écrit] [brouillon]", "Examen — Examen écrit (/20) [brouillon]", "Moyenne Examen (/20)", "Moyenne générale (/20)", "Résultat"},
		{"'=Amina", "E123456", "15", "10", "12", "13,5", "13,5", "Validé"},
		{"Bilal", "", "0 (Absent) → compte 14", "14", "", "14", "14", "Validé"},
		{"Chadia", "", "Dispensé", "", "", "", "", ""},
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
	// Arabic labels.
	if b := f.do("GET", path+"?lang=ar", "", w.ProfA).Body.String(); !strings.Contains(b, "الطالب") || !strings.Contains(b, "معفى") {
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
	if n := f.audits(t, "gradebook.exported"); n != 2 { // fr and ar
		t.Errorf("audits: %d", n)
	}
}
