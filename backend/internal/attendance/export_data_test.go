package attendance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/datarights"
)

// TestStudentExport (M1-T23a acceptance; here for the attendance fixture):
// the export holds the student's own data in their org, never another
// student's, nor the professor's private note or participation marks
// (Round 102); CSV text never starts a formula. No route serves it while
// the data requests are withdrawn (DR-T03s): datarights.Archive is read.
func TestStudentExport(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "=Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr-Secret")
	// Both names are personal data (N-T01s); Badr's Arabic one stays out.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts a SET display_name_ar = CASE WHEN m.id = $1 THEN 'أمينة بنعلي' ELSE 'بدر سري' END
		FROM class_members m WHERE m.account_id = a.id AND m.id IN ($1, $2)`, aminaID, badrID); err != nil {
		t.Fatal(err)
	}
	// The name parts too (NM-T01s): the Arabic pair composes the full name;
	// the Latin pair does not (a row an older binary changed), so it is
	// exported as null, as the API answers it.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts a SET first_name = '=Amina', last_name = 'Benali', first_name_ar = 'أمينة', last_name_ar = 'بنعلي'
		FROM class_members m WHERE m.account_id = a.id AND m.id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}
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

	// Labs (M4-T09a): Amina's answer in two revisions (a file and the
	// professor's mark on the second), her reopen; Badr's answer and mark.
	for _, x := range []struct {
		member  any
		text    string
		comment string
		help    string
	}{{aminaID, "=SELECT 1", "Revoir la jointure", "=Aide"}, {badrID, "BADR-LAB", "BADR-FEEDBACK", "BADR-HELP"}} {
		if _, err := f.owner.Exec(ctx, `WITH l AS (INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES (gen_random_uuid(), $1, $2, 'normal', 'TP Jointures', 'open') RETURNING id),
		      e AS (INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), $1, $2, l.id, 1, 'Jointure' FROM l RETURNING id, lab_id),
		      s AS (INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, e.lab_id, e.id, $3, 2, $4 FROM e RETURNING id, lab_id),
		      r1 AS (INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md, created_at) SELECT gen_random_uuid(), $1, $2, s.id, 1, 'premier jet', now() - interval '1 hour' FROM s),
		      r2 AS (INSERT INTO lab_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 2, $4 FROM s RETURNING id),
		      fl AS (INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		             SELECT gen_random_uuid(), 'org', $1, m.account_id, 'lab_submission', 'orgs/x/' || gen_random_uuid()::text, 'capture.png', 'image/png', 10, now() FROM class_members m WHERE m.id = $3 RETURNING id),
		      rf AS (INSERT INTO lab_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r2.id, fl.id, $1, $2, 0 FROM r2, fl),
		      h AS (INSERT INTO lab_help_requests (id, org_id, class_id, lab_id, member_id, exercise_id, note, state, taken_by, taken_at, closed_at, closed_reason)
		            SELECT gen_random_uuid(), $1, $2, e.lab_id, $3, e.id, $6, 'closed', '00000000-0000-0000-0000-0000000000aa', '2030-01-02T09:55:00Z', '2030-01-02T10:00:00Z', 'resolved' FROM e),
		      x AS (INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) SELECT s.lab_id, $3, $1, $2, '2030-01-01T10:00:00Z', gen_random_uuid() FROM s)
		  INSERT INTO lab_feedback (submission_id, org_id, class_id, status, comment, rev, given_by) SELECT s.id, $1, $2, 'redo', $5, 2, gen_random_uuid() FROM s`,
			w.A.Org.ID, class, x.member, x.text, x.comment, x.help); err != nil {
			t.Fatal(err)
		}
	}

	// Her iCal feed (M7-T05b): the export says it exists and since when,
	// never its token's hash.
	feedAt := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	if _, err := f.owner.Exec(ctx, `INSERT INTO calendar_feeds (account_id, token_hash, created_at) SELECT account_id, sha256('feed-secret'::bytea), $2 FROM class_members WHERE id = $1`,
		aminaID, feedAt); err != nil {
		t.Fatal(err)
	}

	// Projects / internships (M12-T07a): Amina's linked project with a
	// teammate (PEER-SECRET-NAME must never leak), a meeting, two report
	// revisions (one by Amina, one by the teammate) with files and feedback,
	// a project notification, and Badr's unlinked project.
	_, peerID := f.namedStudent(t, class, td1, "active", "PEER-SECRET-NAME")
	if _, err := f.owner.Exec(ctx, `
		WITH amina AS (SELECT account_id FROM class_members WHERE id = $2),
		     peer  AS (SELECT account_id FROM class_members WHERE id = $3),
		     badr  AS (SELECT account_id FROM class_members WHERE id = $4),
		     p1 AS (INSERT INTO projects (id, org_id, supervisor_id, title, kind, state, company_name, starts_on, ends_on)
		            VALUES (gen_random_uuid(), $1, $5, '=PFE IA', 'pfe', 'active', '=Acme', '2026-02-01', '2026-06-30') RETURNING id),
		     ps1 AS (INSERT INTO project_students (project_id, org_id, account_id)
		             SELECT p1.id, $1, amina.account_id FROM p1, amina
		             UNION ALL
		             SELECT p1.id, $1, peer.account_id FROM p1, peer),
		     pm1 AS (INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, location, agenda_md, minutes_md, state, created_by)
		             SELECT gen_random_uuid(), $1, p1.id, '=Réunion cadrage', '2026-03-01T10:00:00Z', '=Salle 1', '=Ordre', '=Compte rendu', 'held', $5 FROM p1),
		     r1 AS (INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by, created_at)
		            SELECT gen_random_uuid(), $1, p1.id, 1, '=Version 1', amina.account_id, '2026-03-10T10:00:00Z' FROM p1, amina RETURNING id, project_id),
		     r2 AS (INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by, created_at)
		            SELECT gen_random_uuid(), $1, p1.id, 2, 'Version 2', peer.account_id, '2026-03-15T10:00:00Z' FROM p1, peer RETURNING id, project_id),
		     f1 AS (INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		            SELECT gen_random_uuid(), 'org', $1, amina.account_id, 'project_report', 'orgs/x/' || gen_random_uuid()::text, 'rapport_v1.pdf', 'application/pdf', 100, now() FROM amina RETURNING id),
		     f2 AS (INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		            SELECT gen_random_uuid(), 'org', $1, amina.account_id, 'project_report', 'orgs/x/' || gen_random_uuid()::text, 'annexe.csv', 'text/csv', 50, now() FROM amina RETURNING id),
		     f3 AS (INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		            SELECT gen_random_uuid(), 'org', $1, peer.account_id, 'project_report', 'orgs/x/' || gen_random_uuid()::text, 'rapport_v2.pdf', 'application/pdf', 120, now() FROM peer RETURNING id),
		     rf AS (INSERT INTO project_report_files (report_id, file_id, org_id, project_id, position)
		            SELECT r1.id, f1.id, $1, r1.project_id, 0 FROM r1, f1
		            UNION ALL
		            SELECT r1.id, f2.id, $1, r1.project_id, 1 FROM r1, f2
		            UNION ALL
		            SELECT r2.id, f3.id, $1, r2.project_id, 0 FROM r2, f3),
		     fb AS (INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md, created_at)
		            SELECT gen_random_uuid(), $1, r1.project_id, r1.id, $5, 'needs_revision', '=À compléter', '2026-03-11T10:00:00Z'::timestamptz FROM r1
		            UNION ALL
		            SELECT gen_random_uuid(), $1, r2.project_id, r2.id, $5, 'approved', 'Validé', '2026-03-16T10:00:00Z'::timestamptz FROM r2),
		     nt AS (INSERT INTO notifications (id, org_id, account_id, kind, payload)
		            SELECT gen_random_uuid(), $1, amina.account_id, 'project.meeting_scheduled', '{"project_title":"=PFE IA","meeting_title":"=Réunion cadrage"}'::jsonb FROM amina),
		     p2 AS (INSERT INTO projects (id, org_id, supervisor_id, title, kind, state)
		            VALUES (gen_random_uuid(), $1, $5, 'BADR-PROJECT', 'internship', 'active') RETURNING id),
		     ps2 AS (INSERT INTO project_students (project_id, org_id, account_id)
		             SELECT p2.id, $1, badr.account_id FROM p2, badr),
		     pm2 AS (INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, created_by)
		             SELECT gen_random_uuid(), $1, p2.id, 'BADR-MEETING', '2026-04-01T10:00:00Z', $5 FROM p2),
		     r3 AS (INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by)
		            SELECT gen_random_uuid(), $1, p2.id, 1, 'BADR-REPORT', badr.account_id FROM p2, badr RETURNING id, project_id)
		INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md)
		SELECT gen_random_uuid(), $1, r3.project_id, r3.id, $5, 'commented', 'BADR-REPORT-FEEDBACK' FROM r3`,
		w.A.Org.ID, aminaID, peerID, badrID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}

	body := exportZip(t, f, amina)
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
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
	for _, name := range []string{"README.txt", "data.json", "account.csv", "classes.csv", "attendance.csv", "justifications.csv", "attempts.csv", "answers.csv", "grades.csv", "lab_answers.csv", "lab_reopens.csv", "lab_help_requests.csv", "projects.csv", "project_meetings.csv", "project_reports.csv"} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s (have %v)", name, len(files))
		}
	}
	var e datarights.Export
	if err := json.Unmarshal([]byte(files["data.json"]), &e); err != nil {
		t.Fatal(err)
	}
	if !e.Account.CalendarFeed || e.Account.CalendarFeedCreatedAt == nil || !e.Account.CalendarFeedCreatedAt.Equal(feedAt) ||
		!strings.Contains(files["account.csv"], "calendar_feed,true") || !strings.Contains(files["account.csv"], "calendar_feed_created_at,2026-11-01T09:00:00Z") {
		t.Errorf("calendar feed: %+v\n%s", e.Account, files["account.csv"])
	}
	feedHash := sha256.Sum256([]byte("feed-secret"))
	for _, enc := range []string{hex.EncodeToString(feedHash[:]), base64.StdEncoding.EncodeToString(feedHash[:])} {
		if strings.Contains(all.String(), enc) {
			t.Errorf("the feed's hash is in the export")
		}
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
	// Labs: both revisions in order, the file and the mark on the second
	// only (the exercise numbered by its place), the reopen; a formula
	// neutralized in the CSV.
	if len(e.LabAnswers) != 2 || e.LabAnswers[0].Revision != 1 || e.LabAnswers[0].Text != "premier jet" || e.LabAnswers[0].FeedbackStatus != nil || e.LabAnswers[0].Files != "" ||
		e.LabAnswers[1].Revision != 2 || e.LabAnswers[1].Exercise != 2 || e.LabAnswers[1].Lab != "TP Jointures" || e.LabAnswers[1].Files != "capture.png" ||
		e.LabAnswers[1].FeedbackStatus == nil || *e.LabAnswers[1].FeedbackStatus != "redo" || *e.LabAnswers[1].FeedbackComment != "Revoir la jointure" {
		t.Errorf("lab answers: %+v", e.LabAnswers)
	}
	if len(e.LabReopens) != 1 || e.LabReopens[0].Lab != "TP Jointures" || e.LabReopens[0].Until.Year() != 2030 {
		t.Errorf("lab reopens: %+v", e.LabReopens)
	}
	// Her help request (UX10-T02s): the exercise by its place, the note
	// neutralized in the CSV.
	if len(e.LabHelp) != 1 || e.LabHelp[0].Exercise != 2 || e.LabHelp[0].Note != "=Aide" || e.LabHelp[0].State != "closed" ||
		e.LabHelp[0].TakenAt == nil || e.LabHelp[0].ClosedReason == nil || *e.LabHelp[0].ClosedReason != "resolved" || e.LabHelp[0].ClosedAt == nil ||
		!strings.Contains(files["lab_help_requests.csv"], "TP Jointures,2,'=Aide,closed,resolved,") ||
		strings.Contains(all.String(), "00000000-0000-0000-0000-0000000000aa") {
		t.Errorf("lab help: %+v %q", e.LabHelp, files["lab_help_requests.csv"])
	}
	if !strings.Contains(files["lab_answers.csv"], ",2,Jointure,2,'=SELECT 1,capture.png,") || !strings.Contains(files["lab_answers.csv"], ",redo,Revoir la jointure") ||
		!strings.Contains(files["lab_reopens.csv"], "TP Jointures,2030-01-01T10:00:00Z") {
		t.Errorf("lab csv: %q %q", files["lab_answers.csv"], files["lab_reopens.csv"])
	}
	if !strings.Contains(files["attempts.csv"], ",scored,12.5,20") || !strings.Contains(files["grades.csv"], "Examen publié,manual,grade,15,40,false") ||
		!strings.Contains(files["answers.csv"], `,1,"""=Rabat""",`) || strings.Contains(files["grades.csv"], "7.77") || strings.Contains(files["grades.csv"], "3.33") {
		t.Errorf("csv: %q %q %q", files["attempts.csv"], files["grades.csv"], files["answers.csv"])
	}
	// Projects / internships (M12-T07a): linked project, meeting, report
	// versions with files and feedback, project notification, formula
	// neutralization, and no teammate PII or unlinked project data.
	if len(e.Projects) != 1 || e.Projects[0].Title != "=PFE IA" || e.Projects[0].Kind != "pfe" || e.Projects[0].State != "active" ||
		e.Projects[0].CompanyName != "=Acme" || e.Projects[0].StartsOn == nil || e.Projects[0].EndsOn == nil ||
		len(e.ProjectMeetings) != 1 || e.ProjectMeetings[0].Title != "=Réunion cadrage" || e.ProjectMeetings[0].State != "held" ||
		len(e.ProjectReports) != 2 || e.ProjectReports[0].Revision != 1 || !e.ProjectReports[0].SubmittedByMe || e.ProjectReports[0].Files != "rapport_v1.pdf; annexe.csv" ||
		e.ProjectReports[1].Revision != 2 || e.ProjectReports[1].SubmittedByMe || e.ProjectReports[1].Files != "rapport_v2.pdf" || e.ProjectReports[1].Feedback != "approved: Validé" {
		t.Errorf("projects data.json: %+v %+v %+v", e.Projects, e.ProjectMeetings, e.ProjectReports)
	}
	if !strings.Contains(files["projects.csv"], "'=PFE IA,pfe,active,") || !strings.Contains(files["projects.csv"], ",'=Acme,2026-02-01,2026-06-30,") ||
		!strings.Contains(files["project_meetings.csv"], "'=PFE IA,'=Réunion cadrage,2026-03-01T10:00:00Z,'=Salle 1,held,'=Ordre,'=Compte rendu") ||
		!strings.Contains(files["project_reports.csv"], "'=PFE IA,1,true,'=Version 1,rapport_v1.pdf; annexe.csv,needs_revision: =À compléter,") ||
		!strings.Contains(files["project_reports.csv"], "'=PFE IA,2,false,Version 2,rapport_v2.pdf,approved: Validé,") ||
		!strings.Contains(files["notifications.csv"], ",project.meeting_scheduled,'=Réunion cadrage,") {
		t.Errorf("projects csv: projects=%q meetings=%q reports=%q notifications=%q", files["projects.csv"], files["project_meetings.csv"], files["project_reports.csv"], files["notifications.csv"])
	}
	// A quiz whose publication is withdrawn: the attempt stays, without its
	// score; its override leaves the export.
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = NULL WHERE id = $1`, qd.quiz); err != nil {
		t.Fatal(err)
	}
	again := exportZip(t, f, amina)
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
		"OVERRIDE-REASON", "Oral brouillon", "DEVICE-ONE", "BADR-LAB", "BADR-FEEDBACK", "BADR-HELP",
		"PEER-SECRET-NAME", "BADR-PROJECT", "BADR-MEETING", "BADR-REPORT", "BADR-REPORT-FEEDBACK", "بدر سري"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	if !strings.Contains(files["account.csv"], "display_name,'=Amina") {
		t.Errorf("formula not neutralized: %q", files["account.csv"])
	}
	if e.Account.DisplayNameAr == nil || *e.Account.DisplayNameAr != "أمينة بنعلي" || !strings.Contains(files["account.csv"], "display_name_ar,أمينة") {
		t.Errorf("Arabic name: %v %q", e.Account.DisplayNameAr, files["account.csv"])
	}
	if a := e.Account; a.FirstName != nil || a.LastName != nil || a.FirstNameAr == nil || *a.FirstNameAr != "أمينة" ||
		a.LastNameAr == nil || *a.LastNameAr != "بنعلي" {
		t.Errorf("name parts: %+v", a)
	}
	csv := strings.ReplaceAll(files["account.csv"], "\r\n", "\n")
	for _, want := range []string{"\nfirst_name,\n", "\nlast_name,\n", "first_name_ar,أمينة", "last_name_ar,بنعلي"} {
		if !strings.Contains(csv, want) {
			t.Errorf("account.csv lacks %q: %q", want, files["account.csv"])
		}
	}
}
