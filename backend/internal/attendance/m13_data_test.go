package attendance_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
)

// phdSeed is what seedPhd wrote, for the leak checks.
type phdSeed struct {
	record, stage, report, file uuid.UUID
}

// seedPhd gives the student account a PhD record of the org's professor
// (supervisor), with the co-supervisor linked, written as the owner (the
// routes that write them are tested in internal/phd): two stages (the first
// done), a reviewed yearly report with one file, two deliverables (one by the
// student, one by the supervisor), her comment on the first stage, the
// supervisor's and the co-supervisor's comments. Every text carries tag; the
// texts that may start a formula start with "=".
func seedPhd(t *testing.T, f fixture, student, cosup uuid.UUID, tag string) phdSeed {
	t.Helper()
	ctx := context.Background()
	w := f.world
	s := phdSeed{uuid.New(), uuid.New(), uuid.New(), uuid.New()}
	if _, err := f.owner.Exec(ctx, `
		WITH r AS (INSERT INTO phd_records (id, org_id, supervisor_id, student_id, title, abstract_md, laboratory, specialty, enrollment_year, state, started_on, created_at)
		           VALUES ($1, $2, $3, $4, '=Thèse '||$9::text, '=Résumé '||$9::text, '=Labo '||$9::text, 'IA', 2024, 'active', '2024-10-01', '2024-10-01T08:00:00Z') RETURNING id),
		     cs AS (INSERT INTO phd_cosupervisors (phd_id, org_id, professor_id) SELECT r.id, $2, $5 FROM r),
		     s1 AS (INSERT INTO phd_stages (id, org_id, phd_id, title, description_md, position, status, completed_at, created_by)
		            SELECT $6, $2, r.id, '=Revue '||$9::text, '=Lire '||$9::text, 0, 'done', '2025-01-10T10:00:00Z', $3 FROM r),
		     s2 AS (INSERT INTO phd_stages (id, org_id, phd_id, title, due_on, position, created_by)
		            SELECT gen_random_uuid(), $2, r.id, 'Chapitre '||$9::text, '2026-06-30', 1, $3 FROM r),
		     y AS (INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md, state, reviewer_note_md, reviewed_at, reviewed_by)
		           SELECT $7, $2, r.id, '2024-2025', '=Bilan '||$9::text, 'reviewed', '=Avis '||$9::text, '2025-07-01T10:00:00Z', $3 FROM r RETURNING id, phd_id),
		     fl AS (INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		            VALUES ($8, 'org', $2, $4, 'phd_report', 'orgs/x/' || gen_random_uuid()::text, '=annuel-'||$9::text||'.pdf', 'application/pdf', 100, now())),
		     yf AS (INSERT INTO phd_yearly_report_files (report_id, file_id, org_id, phd_id, position) SELECT y.id, $8, $2, y.phd_id, 0 FROM y),
		     d1 AS (INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, venue, year, status, doi_or_url, authors_text, notes_md, created_by_role, created_at)
		            SELECT gen_random_uuid(), $2, r.id, 'journal', '=Article '||$9::text, '=Revue X', 2025, 'submitted', '10.1234/abc', '=Auteurs '||$9::text, '=Notes '||$9::text, 'student', '2025-02-01T10:00:00Z' FROM r),
		     d2 AS (INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, created_by_role, created_at)
		            SELECT gen_random_uuid(), $2, r.id, 'conference', 'Conf '||$9::text, 'supervisor', '2025-03-01T10:00:00Z' FROM r),
		     c1 AS (INSERT INTO phd_comments (id, org_id, phd_id, author_id, target_kind, target_id, body_md, created_at)
		            SELECT gen_random_uuid(), $2, r.id, $4, 'stage', $6, '=Mon avis '||$9::text, '2025-01-11T10:00:00Z' FROM r),
		     c2 AS (INSERT INTO phd_comments (id, org_id, phd_id, author_id, body_md) SELECT gen_random_uuid(), $2, r.id, $3, 'SUP-COMMENT-'||$9::text FROM r)
		INSERT INTO phd_comments (id, org_id, phd_id, author_id, body_md) SELECT gen_random_uuid(), $2, r.id, $5, 'COSUP-COMMENT-'||$9::text FROM r`,
		s.record, w.A.Org.ID, w.A.Professor.ID, student, cosup, s.stage, s.report, s.file, tag); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestStudentExportM13 (M13-T06a): her PhD records, stages, yearly reports
// (file names, review), deliverables and the comments she wrote are in the
// CSV files and data.json, CSV text neutralized; never another student's
// record, the supervisor's or co-supervisor's comment, a co-supervisor's
// email, nor an id. A PhD notification names its item. Audited with the
// counts. After a merge, the kept account's export holds the absorbed
// account's PhD data as its own.
func TestStudentExportM13(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	other, otherTD, _ := f.class(t, 0, 0)
	amina, aminaM := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrM := f.namedStudent(t, class, td1, "active", "Badr")
	aminaID, badrID := f.accountOf(t, aminaM), f.accountOf(t, badrM)
	cosup := w.B.Professor
	a := seedPhd(t, f, aminaID, cosup.ID, "A")
	b := seedPhd(t, f, badrID, cosup.ID, "BADR")
	if _, err := f.owner.Exec(ctx, `INSERT INTO notifications (id, org_id, account_id, kind, payload)
		VALUES (gen_random_uuid(), $1, $2, 'phd.stage', jsonb_build_object('phd', $3::text, 'phd_title', '=Thèse A', 'stage', $4::text, 'stage_title', '=Revue A', 'event', 'completed'))`,
		w.A.Org.ID, aminaID, a.record, a.stage); err != nil {
		t.Fatal(err)
	}

	files, e := exportFiles(t, f, amina)
	var all strings.Builder
	for name, body := range files {
		all.WriteString(name + "\n" + body + "\n")
	}
	if len(e.PhdRecords) != 1 || e.PhdRecords[0].Title != "=Thèse A" || e.PhdRecords[0].Supervisor != w.A.Professor.DisplayName ||
		e.PhdRecords[0].Cosupervisors != cosup.DisplayName || e.PhdRecords[0].Laboratory != "=Labo A" || e.PhdRecords[0].EnrollmentYear != 2024 ||
		e.PhdRecords[0].State != "active" || e.PhdRecords[0].StartedOn == nil || e.PhdRecords[0].DefendedOn != nil || e.PhdRecords[0].Abstract != "=Résumé A" {
		t.Errorf("phd records: %+v", e.PhdRecords)
	}
	if len(e.PhdStages) != 2 || e.PhdStages[0].Position != 1 || e.PhdStages[1].Position != 2 || e.PhdStages[0].Title != "=Revue A" || e.PhdStages[0].Status != "done" || e.PhdStages[0].CompletedAt == nil ||
		e.PhdStages[1].Title != "Chapitre A" || e.PhdStages[1].DueOn == nil || e.PhdStages[1].CompletedAt != nil {
		t.Errorf("phd stages: %+v", e.PhdStages)
	}
	if len(e.PhdYearlyReports) != 1 || e.PhdYearlyReports[0].YearLabel != "2024-2025" || e.PhdYearlyReports[0].Summary != "=Bilan A" ||
		e.PhdYearlyReports[0].Files != "=annuel-A.pdf" || e.PhdYearlyReports[0].State != "reviewed" || e.PhdYearlyReports[0].ReviewerNote != "=Avis A" ||
		e.PhdYearlyReports[0].ReviewedAt == nil {
		t.Errorf("phd reports: %+v", e.PhdYearlyReports)
	}
	if len(e.PhdDeliverables) != 2 || e.PhdDeliverables[0].Title != "=Article A" || e.PhdDeliverables[0].AddedBy != "student" ||
		e.PhdDeliverables[0].Year == nil || *e.PhdDeliverables[0].Year != 2025 || e.PhdDeliverables[1].Title != "Conf A" ||
		e.PhdDeliverables[1].AddedBy != "supervisor" || e.PhdDeliverables[1].Year != nil {
		t.Errorf("phd deliverables: %+v", e.PhdDeliverables)
	}
	if len(e.PhdComments) != 1 || e.PhdComments[0].Body != "=Mon avis A" || e.PhdComments[0].TargetKind != "stage" || e.PhdComments[0].Target != "=Revue A" {
		t.Errorf("phd comments: %+v", e.PhdComments)
	}
	for name, want := range map[string][]string{
		"phd_records.csv": {"\xef\xbb\xbftitle,supervisor,cosupervisors,laboratory,specialty,enrollment_year,state,started_on,defended_on,abstract,created_at\n",
			"'=Thèse A," + w.A.Professor.DisplayName + "," + cosup.DisplayName + ",'=Labo A,IA,2024,active,2024-10-01,,'=Résumé A,2024-10-01T08:00:00Z\n"},
		"phd_stages.csv": {"\xef\xbb\xbfphd,position,title,description,status,due_on,completed_at\n",
			"'=Thèse A,1,'=Revue A,'=Lire A,done,,2025-01-10T10:00:00Z\n", "'=Thèse A,2,Chapitre A,,todo,2026-06-30,\n"},
		"phd_yearly_reports.csv": {"\xef\xbb\xbfphd,year,summary,files,state,reviewer_note,reviewed_at,created_at,updated_at\n",
			"'=Thèse A,2024-2025,'=Bilan A,'=annuel-A.pdf,reviewed,'=Avis A,2025-07-01T10:00:00Z,"},
		"phd_deliverables.csv": {"\xef\xbb\xbfphd,kind,title,venue,year,status,doi_or_url,authors,notes,added_by,created_at,updated_at\n",
			"'=Thèse A,journal,'=Article A,'=Revue X,2025,submitted,10.1234/abc,'=Auteurs A,'=Notes A,student,2025-02-01T10:00:00Z,",
			"'=Thèse A,conference,Conf A,,,draft,,,,supervisor,2025-03-01T10:00:00Z,"},
		"phd_comments.csv":  {"\xef\xbb\xbfphd,target_kind,target,comment,created_at\n", "'=Thèse A,stage,'=Revue A,'=Mon avis A,2025-01-11T10:00:00Z\n"},
		"notifications.csv": {",phd.stage,'=Revue A,"},
	} {
		for _, s := range want {
			if !strings.Contains(files[name], s) {
				t.Errorf("%s lacks %q:\n%s", name, s, files[name])
			}
		}
	}
	if !strings.Contains(files["README.txt"], "doctorat") {
		t.Errorf("README does not name the PhD lists")
	}
	for _, leak := range []string{"BADR", "SUP-COMMENT-", "COSUP-COMMENT-", cosup.Email, w.A.Professor.Email,
		a.record.String(), a.stage.String(), a.report.String(), a.file.String(), b.record.String(), aminaID.String(), cosup.ID.String()} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'student.data_exported' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"phd_records": 1`) || !strings.Contains(meta, `"phd_stages": 2`) || !strings.Contains(meta, `"phd_yearly_reports": 1`) ||
		!strings.Contains(meta, `"phd_deliverables": 2`) || !strings.Contains(meta, `"phd_comments": 1`) {
		t.Errorf("audit meta: %s %v", meta, err)
	}

	// Merge: Amina's duplicate account (in another class) with its own PhD
	// record; the kept account's export then holds both records and both
	// of her comments.
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	studentmerge.New(f.api).Routes(reg)
	_, dupM := f.namedStudent(t, other, otherTD, "active", "Amina-Dup")
	dupID := f.accountOf(t, dupM)
	seedPhd(t, f, dupID, cosup.ID, "DUP")
	if _, err := f.owner.Exec(ctx, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	if rec := authztest.Request(mux, "POST", "/app/admin/orgs/"+w.A.Org.ID.String()+"/student-merges",
		fmt.Sprintf(`{"keep_id":%q,"absorb_id":%q}`, aminaID, dupID), w.AdminC); rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	files, e = exportFiles(t, f, amina)
	if len(e.PhdRecords) != 2 || len(e.PhdStages) != 4 || len(e.PhdYearlyReports) != 2 || len(e.PhdDeliverables) != 4 || len(e.PhdComments) != 2 ||
		!strings.Contains(files["phd_records.csv"], "'=Thèse DUP,") || !strings.Contains(files["phd_comments.csv"], ",'=Mon avis DUP,") ||
		!strings.Contains(files["phd_yearly_reports.csv"], ",'=annuel-DUP.pdf,") || !strings.Contains(files["phd_comments.csv"], ",'=Mon avis A,") {
		t.Errorf("after the merge: %+v %+v %+v", e.PhdRecords, e.PhdComments, e.PhdYearlyReports)
	}
}

// TestStudentDeletionM13 (M13-T06a): after her purge the record, its stages,
// reports (summary and review), deliverables and her comments stay with the
// org's "former" account (as project reports do), the text she wrote kept
// as written; no PhD row or file points at her account, which is gone, and
// the "former" account holds neither her name nor her email; her report file
// and its link are gone; another student's record is untouched.
func TestStudentDeletionM13(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	_, aminaM := f.namedStudent(t, class, td1, "active", "Amina-Purged")
	_, badrM := f.namedStudent(t, class, td1, "active", "Badr")
	aminaID, badrID := f.accountOf(t, aminaM), f.accountOf(t, badrM)
	var email string
	if err := f.owner.QueryRow(ctx, `SELECT email FROM accounts WHERE id = $1`, aminaID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	a := seedPhd(t, f, aminaID, w.B.Professor.ID, "A")
	b := seedPhd(t, f, badrID, w.B.Professor.ID, "B")
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}
	var tomb uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT app_purge_student($1)`, aminaID).Scan(&tomb); err != nil || tomb == uuid.Nil {
		t.Fatalf("purge: %s %v", tomb, err)
	}
	var student, author uuid.UUID
	var stages, reports, links, deliverables, comments, file int
	var summary string
	if err := f.owner.QueryRow(ctx, `SELECT r.student_id,
		  (SELECT count(*) FROM phd_stages WHERE phd_id = r.id),
		  (SELECT count(*) FROM phd_yearly_reports WHERE phd_id = r.id),
		  (SELECT summary_md FROM phd_yearly_reports WHERE phd_id = r.id),
		  (SELECT count(*) FROM phd_yearly_report_files WHERE phd_id = r.id),
		  (SELECT count(*) FROM phd_deliverables WHERE phd_id = r.id),
		  (SELECT count(*) FROM phd_comments WHERE phd_id = r.id),
		  (SELECT author_id FROM phd_comments WHERE phd_id = r.id AND body_md LIKE '=Mon avis%'),
		  (SELECT count(*) FROM files WHERE id = $2)
		FROM phd_records r WHERE r.id = $1`, a.record, a.file).Scan(&student, &stages, &reports, &summary, &links, &deliverables, &comments, &author, &file); err != nil {
		t.Fatal(err)
	}
	if student != tomb || author != tomb || stages != 2 || reports != 1 || summary != "=Bilan A" || links != 0 || deliverables != 2 || comments != 3 || file != 0 {
		t.Errorf("after the purge: student %s author %s (tomb %s) stages %d reports %d %q links %d deliverables %d comments %d file %d",
			student, author, tomb, stages, reports, summary, links, deliverables, comments, file)
	}
	// Identity: no PhD row points at her account any more, the account is
	// gone, and the "former" account carries neither her name nor her email.
	var refs, accounts int
	var tombName, tombEmail string
	if err := f.owner.QueryRow(ctx, `SELECT
		  (SELECT count(*) FROM phd_records WHERE student_id = $1) + (SELECT count(*) FROM phd_comments WHERE author_id = $1) +
		  (SELECT count(*) FROM files WHERE owner_id = $1),
		  (SELECT count(*) FROM accounts WHERE id = $1),
		  (SELECT display_name FROM accounts WHERE id = $2), (SELECT coalesce(email, '') FROM accounts WHERE id = $2)`, aminaID, tomb).
		Scan(&refs, &accounts, &tombName, &tombEmail); err != nil || refs != 0 || accounts != 0 ||
		strings.Contains(tombName, "Amina-Purged") || tombEmail == email {
		t.Errorf("her identity after the purge: refs %d account %d former %q %q %v", refs, accounts, tombName, tombEmail, err)
	}
	// Free text she wrote stays as written (documented convention: the
	// supervision's record, as project report notes): her comment, her
	// report's summary and her deliverable's authors.
	var body, authors string
	if err := f.owner.QueryRow(ctx, `SELECT
		  (SELECT body_md FROM phd_comments WHERE phd_id = $1 AND author_id = $2),
		  (SELECT authors_text FROM phd_deliverables WHERE phd_id = $1 AND created_by_role = 'student')`, a.record, tomb).
		Scan(&body, &authors); err != nil || body != "=Mon avis A" || authors != "=Auteurs A" {
		t.Errorf("her text after the purge: %q %q %v", body, authors, err)
	}
	var badrStudent uuid.UUID
	var badrLinks int
	if err := f.owner.QueryRow(ctx, `SELECT student_id, (SELECT count(*) FROM phd_yearly_report_files WHERE phd_id = $1) FROM phd_records WHERE id = $1`, b.record).
		Scan(&badrStudent, &badrLinks); err != nil || badrStudent != badrID || badrLinks != 1 {
		t.Errorf("Badr's record: %s %d %v", badrStudent, badrLinks, err)
	}
}
