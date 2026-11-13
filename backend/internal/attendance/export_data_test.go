package attendance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
)

// TestStudentExport (M1-T23a acceptance; here for the attendance fixture):
// the export holds the student's own data in their org, never another
// student's, nor the professor's private note or participation marks
// (Round 102); CSV text never
// starts a formula; audited; a student route only.
func TestStudentExport(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "=Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr-Secret")
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/me/classes/"+class.String()+"/justifications", fmt.Sprintf(`{"session_id":%q,"note":"Malade"}`, s1.ID), amina); rec.Code != http.StatusCreated {
		t.Fatalf("justify: %d %s", rec.Code, rec.Body)
	}
	for _, x := range []struct {
		member any
		note   string
	}{{aminaID, "Bonne réponse"}, {badrID, "BADR-MARK"}} {
		if _, err := f.owner.Exec(ctx, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, note, created_by)
			VALUES (gen_random_uuid(), $1, $2, $3, 1, 'answer', $4, $5)`, w.A.Org.ID, class, x.member, x.note, w.A.Professor.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($1, $2, $3, 'PRIVATE-NOTE', $4)`,
		aminaID, w.A.Org.ID, class, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE class_members SET professor_note = 'LEGACY-NOTE' WHERE id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}

	// Quizzes and grades (M3-T19a): Amina's and Badr's.
	qd := seedQuizData(t, f, class, aminaID, "=Rabat", "OVERRIDE-REASON")
	seedQuizData(t, f, class, badrID, "BADR-ANSWER", "BADR-REASON")

	rec := f.do("GET", "/app/me/export", "", amina)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %d %v", rec.Code, rec.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	var all strings.Builder
	for _, zf := range z.File {
		r, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		files[zf.Name] = string(b)
		all.Write(b)
	}
	for _, name := range []string{"README.txt", "data.json", "account.csv", "classes.csv", "attendance.csv", "justifications.csv", "attempts.csv", "answers.csv", "grades.csv"} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s (have %v)", name, len(files))
		}
	}
	var e datarights.Export
	if err := json.Unmarshal([]byte(files["data.json"]), &e); err != nil {
		t.Fatal(err)
	}
	if e.Account.DisplayName != "=Amina" || e.Account.Organization != w.A.Org.Name || len(e.Classes) != 1 || len(e.Attendance) != 1 ||
		e.Attendance[0].Status != "absent" || len(e.Justifications) != 1 || *e.Justifications[0].Note != "Malade" ||
		len(e.Truncated) != 0 {
		t.Errorf("data.json: %+v", e)
	}
	// Quizzes and grades: her attempt with its released score, her answer as
	// she gave it (stored JSON: quoted, so never a formula), the published grade and the override without its reason;
	// nothing of the draft column (its grade 7.77, its override 3.33).
	if len(e.Attempts) != 1 || e.Attempts[0].Quiz != "Quiz publié" || e.Attempts[0].State != "scored" || e.Attempts[0].Score == nil || *e.Attempts[0].Score != 12.5 || e.Attempts[0].MaxPoints != 20 ||
		len(e.Answers) != 1 || e.Answers[0].Question != 1 || string(e.Answers[0].Answer) != `"=Rabat"` {
		t.Errorf("attempts: %+v %+v", e.Attempts, e.Answers)
	}
	if len(e.Grades) != 2 {
		t.Fatalf("grades: %+v", e.Grades)
	}
	for _, g := range e.Grades {
		switch {
		case g.Source == "grade" && g.Column == "Examen publié" && g.Kind == "manual" && g.Value != nil && *g.Value == 15 && g.MaxPoints == 40 && !g.Excused && g.PublishedAt != nil:
		case g.Source == "override" && g.Column == "Quiz publié" && g.Kind == "quiz" && g.Value != nil && *g.Value == 14 && g.MaxPoints == 20:
		default:
			t.Errorf("grade: %+v", g)
		}
	}
	if !strings.Contains(files["attempts.csv"], ",scored,12.5,20") || !strings.Contains(files["grades.csv"], "Examen publié,manual,grade,15,40,false") ||
		!strings.Contains(files["answers.csv"], `,1,"""=Rabat""",`) || strings.Contains(files["grades.csv"], "7.77") || strings.Contains(files["grades.csv"], "3.33") {
		t.Errorf("csv: %q %q %q", files["attempts.csv"], files["grades.csv"], files["answers.csv"])
	}
	// A quiz whose publication is withdrawn: the attempt stays, without its
	// score; its override leaves the export.
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = NULL WHERE id = $1`, qd.quiz); err != nil {
		t.Fatal(err)
	}
	again := f.do("GET", "/app/me/export", "", amina).Body.Bytes()
	z2, err := zip.NewReader(bytes.NewReader(again), int64(len(again)))
	if err != nil {
		t.Fatal(err)
	}
	for _, zf := range z2.File {
		r, _ := zf.Open()
		b, _ := io.ReadAll(r)
		c := string(b)
		if zf.Name == "attempts.csv" && !strings.Contains(c, ",scored,,20") {
			t.Errorf("withdrawn: attempts.csv %q", c)
		}
		if zf.Name == "grades.csv" && (strings.Contains(c, "override") || !strings.Contains(c, "Examen publié,manual,grade,15,40,false")) {
			t.Errorf("withdrawn: grades.csv %q", c)
		}
		if zf.Name == "data.json" {
			var e2 datarights.Export
			if err := json.Unmarshal(b, &e2); err != nil || len(e2.Attempts) != 1 || e2.Attempts[0].Score != nil || len(e2.Grades) != 1 || e2.Grades[0].Source != "grade" {
				t.Errorf("withdrawn: data.json %+v %v", e2, err)
			}
		}
	}
	// No professor-written note nor participation mark (Round 102); nothing
	// of Badr's.
	if _, ok := files["participation.csv"]; ok {
		t.Error("participation.csv is in the export")
	}
	for _, leak := range []string{"PRIVATE-NOTE", "LEGACY-NOTE", "Bonne réponse", "Badr-Secret", "BADR-MARK", "BADR-ANSWER", "BADR-REASON",
		"OVERRIDE-REASON", "Oral brouillon", "DEVICE-ONE"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	if !strings.Contains(files["account.csv"], "display_name,'=Amina") {
		t.Errorf("formula not neutralized: %q", files["account.csv"])
	}
	if n := f.audits(t, "student.data_exported"); n != 2 {
		t.Errorf("audit: %d", n)
	}
	// Refused: a professor, the admin, and an admin impersonating Amina
	// (nothing audited).
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "admin": w.AdminC} {
		if rec := f.do("GET", "/app/me/export", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	const token = "export-impersonation-token"
	if _, err := f.owner.Exec(ctx, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id, impersonator_id, impersonation_reason)
		SELECT gen_random_uuid(), m.account_id, sha256($1::bytea), now() + interval '1 hour', $2, $3, 'test' FROM class_members m WHERE m.id = $4`,
		token, w.A.Org.ID, w.Admin.ID, aminaID); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("GET", "/app/me/export", "", &http.Cookie{Name: auth.CookieName, Value: token}); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "student.data_exported"); n != 2 {
		t.Errorf("audit after the refusals: %d", n)
	}
}
