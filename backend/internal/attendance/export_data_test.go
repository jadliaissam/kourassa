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
// student's, nor the professor's private note (Round 102); CSV text never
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
	for _, name := range []string{"README.txt", "data.json", "account.csv", "classes.csv", "attendance.csv", "justifications.csv", "participation.csv"} {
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
		len(e.Participation) != 1 || e.Participation[0].Value != 1 || len(e.Truncated) != 0 {
		t.Errorf("data.json: %+v", e)
	}
	// No professor-written note (Round 102): the private note (both stores)
	// nor a mark's; nothing of Badr's.
	for _, leak := range []string{"PRIVATE-NOTE", "LEGACY-NOTE", "Bonne réponse", "Badr-Secret", "BADR-MARK"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	if !strings.Contains(files["account.csv"], "display_name,'=Amina") {
		t.Errorf("formula not neutralized: %q", files["account.csv"])
	}
	if !strings.Contains(files["participation.csv"], "+1,answer,") {
		t.Errorf("participation.csv: %q", files["participation.csv"])
	}
	if n := f.audits(t, "student.data_exported"); n != 1 {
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
	if n := f.audits(t, "student.data_exported"); n != 1 {
		t.Errorf("audit after the refusals: %d", n)
	}
}
