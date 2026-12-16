package attendance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// m10Data is what seedM10 wrote for one member (M10-T08a).
type m10Data struct {
	quiz, attempt, pool, drawn, item uuid.UUID
}

// seedM10 gives a member M10's data, written as the owner (the routes that
// write them are tested in their own packages), every text tagged with tag:
//   - a closed quiz with published grades, holding a draw ("TIRAGE-<tag>")
//     of one question of the class's course, and one scored attempt of four
//     questions: a matching, an ordering and a cloze (fixed) and the drawn
//     one (pool_id set), each snapshot holding a key "SNAPKEY-<tag>"; four
//     answers ({"MP-<tag>": "MR-<tag>"}, ["ORD1-<tag>", "ORD2-<tag>"],
//     ["CLOZE-<tag>", "OPT-<tag>"], "DRAWN-<tag>"); points 2, 3, 4 and 1;
//   - a "drop the lowest 1" category "CC-<tag>" with two published manual
//     columns graded 5 of 20 and 15 of 20;
//   - a page "PAGE-<tag>" of the class's course marked done, the
//     prerequisite of a section released after it (M10-T06).
func seedM10(t *testing.T, f fixture, class, member uuid.UUID, tag string) m10Data {
	t.Helper()
	ctx := context.Background()
	w := f.world
	d := m10Data{quiz: uuid.New(), attempt: uuid.New(), pool: uuid.New(), drawn: uuid.New(), item: uuid.New()}
	cat := uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, opens_at, closes_at, state, published_at, grades_published_at)
		  VALUES ($1, $2, $3, 'quiz', 'Quiz M10 ' || $4::text, 20, now() - interval '2 hours', now() - interval '1 hour', 'closed', now() - interval '3 hours', now())`,
			[]any{d.quiz, w.A.Org.ID, class, tag}},
		{`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key)
		  SELECT $1, c.course_id, c.owner_id, 'short_text', 'Candidate ' || $3::text, jsonb_build_object('accepted', jsonb_build_array('SNAPKEY-' || $3::text)) FROM classes c WHERE c.id = $2`,
			[]any{d.drawn, class, tag}},
		{`INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, title, pick_count, points, position) VALUES ($1, $2, $3, $4, 'TIRAGE-' || $5::text, 1, 1, 0)`,
			[]any{d.pool, d.quiz, w.A.Org.ID, class, tag}},
		{`INSERT INTO assessment_pool_questions (pool_id, org_id, question_id, position) VALUES ($1, $2, $3, 0)`,
			[]any{d.pool, w.A.Org.ID, d.drawn}},
		{`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		  VALUES ($1, $2, $3, $4, $5, 1, now() - interval '90 minutes', now() - interval '60 minutes', 'scored', now() - interval '70 minutes', 7.5)`,
			[]any{d.attempt, w.A.Org.ID, class, d.quiz, member}},
		{`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot, pool_id)
		  SELECT $1, $2, x.pos, x.q, x.pts, jsonb_build_object('kind', x.kind, 'prompt_md', 'Q', 'key', 'SNAPKEY-' || $5::text), x.pool
		  FROM (VALUES (0, gen_random_uuid(), 2, 'matching', NULL::uuid), (1, gen_random_uuid(), 3, 'ordering', NULL), (2, gen_random_uuid(), 4, 'cloze', NULL),
		               (3, $3::uuid, 1, 'short_text', $4::uuid)) AS x (pos, q, pts, kind, pool)`,
			[]any{d.attempt, w.A.Org.ID, d.drawn, d.pool, tag}},
		{`INSERT INTO attempt_answers (attempt_id, org_id, question_id, rev, answer)
		  SELECT q.attempt_id, q.org_id, q.question_id, 1, CASE q.position
		    WHEN 0 THEN jsonb_build_object('MP-' || $2::text, 'MR-' || $2::text)
		    WHEN 1 THEN jsonb_build_array('ORD1-' || $2::text, 'ORD2-' || $2::text)
		    WHEN 2 THEN jsonb_build_array('CLOZE-' || $2::text, 'OPT-' || $2::text)
		    ELSE to_jsonb('DRAWN-' || $2::text) END
		  FROM attempt_questions q WHERE q.attempt_id = $1`,
			[]any{d.attempt, tag}},
		{`INSERT INTO grade_categories (id, org_id, class_id, name, weight, position, drop_lowest) VALUES ($1, $2, $3, 'CC-' || $4::text, 1, 0, 1)`,
			[]any{cat, w.A.Org.ID, class, tag}},
		{`WITH a AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, category_id, grades_published_at)
		    VALUES (gen_random_uuid(), $1, $2, 'manual', 'CC1-' || $5::text, 20, $3, now()), (gen_random_uuid(), $1, $2, 'manual', 'CC2-' || $5::text, 20, $3, now()) RETURNING id, title)
		  INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by)
		  SELECT a.id, $4, $1, $2, CASE WHEN a.title LIKE 'CC1-%' THEN 5 ELSE 15 END, $6 FROM a`,
			[]any{w.A.Org.ID, class, cat, member, tag, w.A.Professor.ID}},
		{`WITH s AS (INSERT INTO course_sections (id, course_id, owner_id, title, position)
		    SELECT gen_random_uuid(), c.course_id, c.owner_id, 'S-' || $3::text, 0 FROM classes c WHERE c.id = $2 RETURNING id, course_id, owner_id),
		  s2 AS (INSERT INTO course_sections (id, course_id, owner_id, title, position)
		    SELECT gen_random_uuid(), s.course_id, s.owner_id, 'APRES-' || $3::text, 1 FROM s RETURNING id),
		  i AS (INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position)
		    SELECT $4, s.course_id, s.owner_id, s.id, 'page', 'PAGE-' || $3::text, 0 FROM s RETURNING id),
		  r AS (INSERT INTO class_section_release (class_id, org_id, section_id, mode, prerequisite_item_id, updated_by)
		    SELECT $2, $1, s2.id, 'after_item', i.id, $6 FROM s2, i)
		  INSERT INTO item_progress (member_id, item_id, class_id, org_id) SELECT $5, i.id, $2, $1 FROM i`,
			[]any{w.A.Org.ID, class, tag, d.item, member, w.A.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("seedM10: %v\n%s", err, x.q)
		}
	}
	return d
}

// TestStudentExportM10 (M10-T08a): the new answer shapes (matching,
// ordering, cloze) and a drawn question's answer are in the export as
// stored, numbered by the attempt's own order; the attempt's max counts the
// drawn question; never the draw (its id or title), a snapshot's key, a
// question id nor a classmate's data. Both grades of a drop-lowest category
// are hers (the drop is computed, not data). Her item progress is listed
// (class, item, date), a classmate's is not; the definer answers for the
// transaction's own account only. Audited with the count.
func TestStudentExportM10(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	a := seedM10(t, f, class, aminaID, "A")
	b := seedM10(t, f, class, badrID, "B")

	files, e := exportFiles(t, f, amina)
	var all strings.Builder
	for name, body := range files {
		all.WriteString(name + "\n" + body + "\n")
	}
	got := map[int]string{}
	for _, x := range e.Answers {
		if strings.HasPrefix(x.Quiz, "Quiz M10") {
			var c bytes.Buffer
			if err := json.Compact(&c, x.Answer); err != nil {
				t.Fatal(err)
			}
			got[int(x.Question)] = c.String()
		}
	}
	want := map[int]string{1: `{"MP-A":"MR-A"}`, 2: `["ORD1-A","ORD2-A"]`, 3: `["CLOZE-A","OPT-A"]`, 4: `"DRAWN-A"`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("answers: %v, want %v", got, want)
	}
	var att *datarights.Attempt
	for i := range e.Attempts {
		if strings.HasPrefix(e.Attempts[i].Quiz, "Quiz M10") {
			att = &e.Attempts[i]
		}
	}
	if att == nil || att.MaxPoints != 10 || att.Score == nil || *att.Score != 7.5 {
		t.Errorf("the attempt (max with the drawn question 10, score 7.5): %+v", att)
	}
	if !strings.Contains(files["answers.csv"], "DRAWN-A") || !strings.Contains(files["answers.csv"], "CLOZE-A") {
		t.Errorf("answers.csv lacks the new kinds:\n%s", files["answers.csv"])
	}
	var cc []string
	for _, g := range e.Grades {
		if strings.HasPrefix(g.Column, "CC") {
			cc = append(cc, g.Column)
		}
	}
	slices.Sort(cc)
	if !reflect.DeepEqual(cc, []string{"CC1-A", "CC2-A"}) {
		t.Errorf("drop-lowest grades: %v, want both (the dropped one is still hers)", cc)
	}
	if len(e.ItemProgress) != 1 || e.ItemProgress[0].Item != "PAGE-A" || e.ItemProgress[0].Class == "" || e.ItemProgress[0].DoneAt.IsZero() {
		t.Errorf("item progress: %+v", e.ItemProgress)
	}
	if !strings.HasPrefix(files["item_progress.csv"], "\xef\xbb\xbfclass,item,done_at\n") || !strings.Contains(files["item_progress.csv"], "PAGE-A") {
		t.Errorf("item_progress.csv:\n%q", files["item_progress.csv"])
	}
	for _, leak := range []string{"SNAPKEY", "TIRAGE", "APRES-", a.pool.String(), a.drawn.String(), a.item.String(), a.attempt.String(),
		"-B\"", "MR-B", "ORD1-B", "CLOZE-B", "DRAWN-B", "PAGE-B", "CC1-B", b.pool.String(), "Badr"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	// The definer answers for the transaction's own account only: in Amina's
	// scope it gives her own row and nothing for Badr's account (who has one);
	// without a scope it gives nothing.
	var aminaAcct, badrAcct uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT account_id FROM class_members WHERE id = $1), (SELECT account_id FROM class_members WHERE id = $2)`, aminaID, badrID).Scan(&aminaAcct, &badrAcct); err != nil {
		t.Fatal(err)
	}
	progressRows := func(scope *uuid.UUID, who uuid.UUID) int {
		t.Helper()
		tx, err := f.api.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if scope != nil {
			if _, err := tx.Exec(ctx, `SELECT set_config('app.org_id', $1, true), set_config('app.account_id', $2, true), set_config('app.role', 'student', true)`, f.world.A.Org.ID.String(), scope.String()); err != nil {
				t.Fatal(err)
			}
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_export_item_progress($1, $2, 100)`, f.world.A.Org.ID, who).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := progressRows(&aminaAcct, aminaAcct); got != 1 {
		t.Errorf("the definer in her own scope: %d rows, want 1", got)
	}
	if got := progressRows(&aminaAcct, badrAcct); got != 0 {
		t.Errorf("the definer in her scope for Badr's account: %d rows, want 0", got)
	}
	if got := progressRows(nil, badrAcct); got != 0 {
		t.Errorf("the definer without a scope: %d rows, want 0", got)
	}
}

// TestStudentDeletionM10 (M10-T08a): her deletion keeps M10's records with
// the "former" member like every answer and record (the drawn question and
// its draw link, the answers of the new kinds, both drop-lowest grades, the
// item progress), so the gradebook (the dropped grade included) reads the
// same; none of her name or email anywhere; a classmate's untouched.
func TestStudentDeletionM10(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	grading.New(f.api).Routes(reg)
	class, td1, _ := f.class(t, 0, 0)
	_, aminaID := f.namedStudent(t, class, td1, "active", "Amina-M10")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr-M10")
	acct := f.accountOf(t, aminaID)
	var email string
	if err := f.owner.QueryRow(ctx, `SELECT email FROM accounts WHERE id = $1`, acct).Scan(&email); err != nil {
		t.Fatal(err)
	}
	a := seedM10(t, f, class, aminaID, "A")
	seedM10(t, f, class, badrID, "B")
	book := func() any {
		t.Helper()
		rec := authztest.Request(mux, "GET", "/app/classes/"+class.String()+"/gradebook", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("gradebook: %d %s", rec.Code, rec.Body)
		}
		var v any
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		return scrub(v)
	}
	records := func(member uuid.UUID) [5]int {
		t.Helper()
		var r [5]int
		if err := f.owner.QueryRow(ctx, `SELECT
			  (SELECT count(*) FROM attempt_questions q JOIN attempts t ON t.id = q.attempt_id WHERE t.member_id = $1),
			  (SELECT count(*) FROM attempt_questions q JOIN attempts t ON t.id = q.attempt_id WHERE t.member_id = $1 AND q.pool_id = $2),
			  (SELECT count(*) FROM attempt_answers x JOIN attempts t ON t.id = x.attempt_id WHERE t.member_id = $1),
			  (SELECT count(*) FROM grades WHERE member_id = $1),
			  (SELECT count(*) FROM item_progress WHERE member_id = $1)`, member, a.pool).Scan(&r[0], &r[1], &r[2], &r[3], &r[4]); err != nil {
			t.Fatal(err)
		}
		return r
	}
	before, badrBefore, bookBefore := records(aminaID), records(badrID), book()
	if before != [5]int{4, 1, 4, 2, 1} {
		t.Fatalf("her records before: %v", before)
	}
	for _, m := range []string{"Amina-M10", email} {
		if f.columnsHolding(t, m) == 0 {
			t.Fatalf("before the deletion, %q is nowhere: the scan proves nothing", m)
		}
	}

	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, acct); err != nil {
		t.Fatal(err)
	}
	if err := datarights.New(f.api, datarights.Config{Store: &deletedStore{}}).PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, acct).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the account is still there: %d %v", n, err)
	}
	if after := records(aminaID); after != before {
		t.Errorf("her records with the former member: %v, before %v", after, before)
	}
	if after := records(badrID); after != badrBefore {
		t.Errorf("Badr's records: %v, before %v", after, badrBefore)
	}
	if after := book(); !reflect.DeepEqual(bookBefore, after) {
		t.Errorf("the gradebook changed:\n%v\n%v", bookBefore, after)
	}
	for _, m := range []string{"Amina-M10", email} {
		if c := f.columnsHolding(t, m); c != 0 {
			t.Errorf("%q is still in %d column(s)", m, c)
		}
	}
}

// TestStudentPurgeCoversEveryAccountReference (M10-T08a): every column that
// can hold a student's account or membership id is classified for
// app_purge_student, from the catalog (the merge's scan, M10-T07a). A table
// added later with such a column fails here until the purge says what
// happens to it; a classification that no longer matches fails too. It
// proves, among others, that course_collaborators (M10-T04a) and every
// other professor's row are NO ACTION: a student id there would roll the
// purge back, never lose a row silently.
func TestStudentPurgeCoversEveryAccountReference(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	const (
		kept       = "kept"        // references class_members: stays with the "former" member, unedited
		scrubbed   = "scrubbed"    // references class_members: stays, what was written about her cleared (UPDATE)
		deleted    = "deleted"     // deleted by the purge (DELETE FROM)
		moved      = "moved"       // class_members.account_id: re-pointed to the "former" account
		setNull    = "set_null"    // ON DELETE SET NULL, the row scrubbed first (UPDATE)
		cascade    = "cascade"     // ON DELETE CASCADE from the account
		notStudent = "not_student" // a professor's or the admin's: NO ACTION rolls the purge back
		history    = "history"     // the audit log: ids kept as they are
		notAccount = "not_account" // an array of other ids
	)
	want := map[string]string{
		// The membership's records (the membership moves to the "former" account).
		"absence_alerts.member_id": kept, "assessment_extensions.member_id": kept, "assignment_extensions.member_id": kept,
		"assignment_submissions.member_id": kept, "grades.member_id": kept, "item_progress.member_id": kept,
		"lab_extensions.member_id": kept, "lab_submissions.member_id": kept, "member_groups.member_id": kept,
		"lab_help_requests.member_id": kept, // UX10-T02s: the student's own writing, as the answers
		// PR-T01s: her presentation group and marks stay with the "former"
		// member (the motif of her presentations scrubbed); the resources
		// she uploaded go with their files.
		"presentation_assignees.member_id": kept, "presentation_marks.member_id": kept, "presentation_resources.member_id": deleted,
		// SV-T01s, SV-T02s: her identified survey responses (their free
		// texts cleared in survey_answers, 00173) and respondent counts stay
		// with the "former" member; her drafts are deleted.
		"survey_responses.member_id": kept, "survey_respondents.member_id": kept, "survey_drafts.member_id": deleted,
		// WE-T01: the scans of her written exam copies go with their files
		// (her marks are grades, kept as the others).
		"written_exam_copies.member_id":    deleted,
		"absence_justifications.member_id": deleted,
		// Badges (M11-T02a) and the professor's risk snoozes with their notes
		// (M11-T03a): deleted from the "former" member (M11-T04a, 00119).
		"student_reminders.member_id": kept, // UX4-T05s: ids and a time, the row stays with the "former" member
		"member_badges.member_id":     deleted, "member_flag_snoozes.member_id": deleted, "ai_suggestions.member_id": deleted, "chat_channels.member_id": deleted,
		"member_notes.member_id":        deleted,
		"assignment_feedback.member_id": scrubbed, "attempts.member_id": scrubbed, "attendance_records.member_id": scrubbed,
		"grade_overrides.member_id": scrubbed, "participation_marks.member_id": scrubbed, "roster_entries.claimed_by": scrubbed,
		// The account's own rows.
		"class_members.account_id": moved, "files.owner_id": deleted, "impersonations.account_id": deleted,
		"phd_comments.author_id": moved, "phd_records.student_id": moved, "project_reports.submitted_by": moved, "project_students.account_id": moved,
		"chat_messages.sender_id": setNull, "chat_messages.deleted_by": setNull, "chat_reports.author_id": setNull,
		"absence_alerts.account_id": cascade, "calendar_feeds.account_id": cascade, "chat_reads.account_id": cascade,
		"chat_reports.reporter_id": cascade, "chat_reactions.account_id": cascade, "email_verifications.account_id": cascade, "identity_reviews.account_id": cascade,
		"institutional_email_codes.account_id": cascade, "notification_prefs.account_id": cascade, "notifications.account_id": cascade,
		"password_resets.account_id": cascade, "sessions.account_id": cascade, "student_profiles.account_id": cascade,
		"ws_dedupe.account_id":             cascade,
		"account_emails.account_id":        cascade,    // her login emails go with her
		"account_emails.created_by":        notStudent, // the admin who added a login email
		"student_data_requests.student_id": cascade,    // DR-T01s: the staff requests about her go with her (reason and note)
		// Professors' and the admin's (feedback: professors only, M1-T24).
		"feedback.account_id":               notStudent,
		"absence_justifications.decided_by": notStudent, "ai_generations.owner_id": notStudent,
		"ai_question_drafts.owner_id": notStudent, "ai_requests.owner_id": notStudent, "ai_suggestions.owner_id": notStudent,
		"professor_ai_settings.owner_id": notStudent, "class_ai_prompts.owner_id": notStudent, "course_section_ai_prompts.owner_id": notStudent, "ai_section_drafts.owner_id": notStudent, // M9-T09s: a professor's prompts and section drafts
		"ai_page_generations.owner_id":    notStudent, // AI-T02s: a professor's page generations
		"ai_roster_photos.owner_id":       notStudent, // a professor's class list read from a photo (1 hour)
		"office_hours.owner_id":           notStudent, // UX12-T02s: a professor's office hours
		"surveys.owner_id":                notStudent, // SG-T01s: a global survey's owner, a professor
		"weekly_summary_sends.account_id": notStudent, // UX12-T07s: the professor's weekly summary marker
		"announcements.author_id":         notStudent, "answer_grades.graded_by": notStudent,
		"assessment_extensions.updated_by": notStudent, "assignment_extensions.granted_by": notStudent,
		"assignment_feedback.updated_by": notStudent, "attendance_records.corrected_by": notStudent, "assignment_annotations.author_id": notStudent, "lab_help_requests.taken_by": notStudent,
		"attendance_sessions.closed_by": notStudent, "attendance_sessions.cancelled_by": notStudent, "attendance_sessions.created_by": notStudent,
		"chat_reports.handled_by": notStudent, "chat_pins.pinned_by": notStudent, "chat_answers.marked_by": notStudent, "class_section_release.updated_by": notStudent, "class_engagement.updated_by": notStudent,
		"class_risk.updated_by": notStudent, "member_flag_snoozes.snoozed_by": notStudent,
		"classes.owner_id": notStudent, "course_collaborators.created_by": notStudent,
		"course_collaborators.owner_id": notStudent, "course_collaborators.professor_id": notStudent,
		"course_files.owner_id": notStudent, "course_items.owner_id": notStudent, "course_sections.owner_id": notStudent,
		"courses.owner_id": notStudent, "feedback.handled_by": notStudent, "grade_overrides.updated_by": notStudent,
		"grade_publications.published_by": notStudent, "grades.updated_by": notStudent,
		"identity_reviews.decided_by": notStudent, "invites.invited_by": notStudent, "lab_extensions.granted_by": notStudent,
		"lab_feedback.given_by": notStudent, "member_notes.updated_by": notStudent, "org_ai_budgets.updated_by": notStudent,
		"org_ai_keys.created_by": notStudent, "org_memberships.professor_id": notStudent,
		"participation_marks.created_by": notStudent, "password_resets.requested_by": notStudent,
		"professor_ai_keys.owner_id": notStudent, "phd_cosupervisors.professor_id": notStudent, "phd_records.supervisor_id": notStudent, "phd_stages.created_by": notStudent, "phd_yearly_reports.reviewed_by": notStudent, "project_meetings.created_by": notStudent, "project_milestones.created_by": notStudent, "project_report_feedback.author_id": notStudent, "projects.supervisor_id": notStudent, "questions.owner_id": notStudent, "roster_imports.created_by": notStudent, "roster_invites.sent_by": notStudent, "student_reminders.sent_by": notStudent,
		"rubrics.owner_id": notStudent, "sessions.impersonator_id": notStudent,
		"student_data_requests.requested_by": notStudent, "student_data_requests.decided_by": notStudent, // DR-T01s: the professor, the admin
		// MCP-T01: the MCP connector's rows are a professor's (grants, tokens,
		// limits, usage, alerts) or the admin's (providers, settings).
		"mcp_alerts.account_id": notStudent, "mcp_confirmations.account_id": notStudent, "mcp_files.account_id": notStudent, "mcp_tasks.account_id": notStudent, "mcp_grants.account_id": notStudent, "mcp_grants.revoked_by": notStudent,
		"mcp_limit_overrides.account_id": notStudent, "mcp_limit_overrides.updated_by": notStudent, "mcp_providers.created_by": notStudent,
		"mcp_settings.updated_by": notStudent, "mcp_usage.account_id": notStudent, "mcp_usage_daily.account_id": notStudent, "mcp_usage_hourly.account_id": notStudent,
		"oauth_auth_requests.account_id": notStudent, "oauth_codes.account_id": notStudent, "oauth_tokens.account_id": notStudent,
		"audit_log.actor_id": history, "audit_log.target_id": history,
		"ai_generations.item_ids": notAccount, "ai_generations.example_ids": notAccount, "grade_publications.assessment_ids": notAccount, "roster_entries.group_ids": notAccount, "surveys.group_ids": notAccount,
	}
	// A not_student FK that does not fail on a deleted account: allowed only
	// for these (the merge's list, each a professor's or the admin's row).
	notStudentOnDelete := map[string]string{
		"ai_requests.owner_id": "c", "ai_generations.owner_id": "c", "ai_question_drafts.owner_id": "c",
		"professor_ai_settings.owner_id": "c", "class_ai_prompts.owner_id": "c", "course_section_ai_prompts.owner_id": "c", "ai_section_drafts.owner_id": "c", "ai_page_generations.owner_id": "c", "ai_roster_photos.owner_id": "c", "office_hours.owner_id": "c", "weekly_summary_sends.account_id": "c",
		"ai_suggestions.owner_id": "c", "professor_ai_keys.owner_id": "c", "sessions.impersonator_id": "c",
		// MCP-T01: a professor's MCP rows go with the professor's account; the
		// admin who revoked or edited is set null.
		"mcp_alerts.account_id": "c", "mcp_confirmations.account_id": "c", "mcp_files.account_id": "c", "mcp_tasks.account_id": "c", "mcp_grants.account_id": "c", "mcp_limit_overrides.account_id": "c", "mcp_usage.account_id": "c",
		"mcp_usage_daily.account_id": "c", "mcp_usage_hourly.account_id": "c", "oauth_auth_requests.account_id": "c", "oauth_codes.account_id": "c", "oauth_tokens.account_id": "c",
		"mcp_grants.revoked_by": "n", "mcp_limit_overrides.updated_by": "n", "mcp_providers.created_by": "n", "mcp_settings.updated_by": "n",
		"password_resets.requested_by": "n", "account_emails.created_by": "n", "chat_reports.handled_by": "n", "chat_pins.pinned_by": "n", "chat_answers.marked_by": "n", "org_ai_keys.created_by": "n", "org_ai_budgets.updated_by": "n",
	}
	excluded := map[string]bool{"audit_log.impersonator_id": true, "impersonations.admin_id": true, "sessions.parent_session_id": true, "password_resets.account_email_id": true}
	rows, err := pool.Query(ctx, `
		SELECT c.conrelid::regclass::text || '.' || a.attname, c.confrelid::regclass::text, c.confdeltype::text
		FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = ANY (c.conkey)
		JOIN pg_attribute r ON r.attrelid = c.confrelid AND r.attnum = c.confkey[array_position(c.conkey, a.attnum)]
		WHERE c.contype = 'f' AND c.confrelid IN ('accounts'::regclass, 'class_members'::regclass) AND r.attname = 'id'
		UNION
		SELECT c.table_name || '.' || c.column_name, '', ''
		FROM information_schema.columns c JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE'
		  AND ((c.data_type = 'ARRAY' AND c.udt_name = '_uuid')
		    OR (c.data_type = 'uuid'
		      AND (c.column_name ~ '(account|student|member|user|recipient|viewer|actor|creator|author|admin|owner)' OR c.column_name LIKE '%\_by'
		           OR c.column_name IN ('sender_id', 'reporter_id') OR c.table_name || '.' || c.column_name = 'audit_log.target_id')))`)
	if err != nil {
		t.Fatal(err)
	}
	type ref struct{ target, onDelete string }
	found := map[string]ref{}
	for rows.Next() {
		var col, target, del string
		if err := rows.Scan(&col, &target, &del); err != nil {
			t.Fatal(err)
		}
		if excluded[col] {
			continue
		}
		if r, ok := found[col]; !ok || r.target == "" {
			found[col] = ref{target, del}
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(found) < 60 {
		t.Fatalf("only %d columns found: the catalog query is broken", len(found))
	}
	var src string
	if err := pool.QueryRow(ctx, `SELECT prosrc FROM pg_proc WHERE proname = 'app_purge_student'`).Scan(&src); err != nil {
		t.Fatal(err)
	}
	cols := make([]string, 0, len(found))
	for c := range found {
		cols = append(cols, c)
	}
	slices.Sort(cols)
	for _, col := range cols {
		kind, ok := want[col]
		if !ok {
			t.Errorf("%s references an account or a membership and app_purge_student does not say what happens to it: classify it here and handle it there", col)
			continue
		}
		table, column, _ := strings.Cut(col, ".")
		r := found[col]
		member := r.target == "class_members"
		switch kind {
		case kept:
			if !member {
				t.Errorf("%s is classified %s but has no FK to class_members", col, kind)
			}
		case scrubbed:
			if !member || !strings.Contains(src, "UPDATE "+table+" ") {
				t.Errorf("%s is classified %s but is not a membership record app_purge_student updates", col, kind)
			}
		case deleted:
			if !strings.Contains(src, "DELETE FROM "+table+" ") {
				t.Errorf("%s is classified %s but app_purge_student does not delete from %s", col, kind, table)
			}
		case moved:
			if !strings.Contains(src, "UPDATE "+table+" SET "+column+" = v_tomb") {
				t.Errorf("%s is classified %s but app_purge_student does not re-point it", col, kind)
			}
		case setNull:
			if r.onDelete != "n" || !strings.Contains(src, "UPDATE "+table+" SET") {
				t.Errorf("%s is classified %s: ON DELETE %q, and the purge must scrub the row first", col, kind, r.onDelete)
			}
		case cascade:
			if r.target != "accounts" || r.onDelete != "c" {
				t.Errorf("%s is classified %s but its FK is %q ON DELETE %q", col, kind, r.target, r.onDelete)
			}
		case notStudent:
			if r.target == "" {
				break
			}
			want := "a"
			if d, ok := notStudentOnDelete[col]; ok {
				want = d
			}
			if r.onDelete != want {
				t.Errorf("%s is classified %s: its FK's ON DELETE is %q, want %q", col, kind, r.onDelete, want)
			}
		}
	}
	for col := range want {
		if _, ok := found[col]; !ok {
			t.Errorf("%s is classified but no longer exists (or no longer looks like an account reference)", col)
		}
	}
}

// TestStudentMergeThenDeletion (M10-T08a): after a merge the kept account's
// export holds the moved M10 records once (the absorbed account's attempt
// with its drawn question and new-kind answers, its drop-lowest grades, its
// item progress) beside its own; deleting the kept account then takes both
// accounts' records to the "former" member like any student's (none of
// either account's name or email anywhere, the records kept anonymous).
func TestStudentMergeThenDeletion(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	studentmerge.New(f.api).Routes(reg)
	keepClass, keepTD, _ := f.class(t, 0, 0)
	dupClass, dupTD, _ := f.class(t, 0, 0)
	keepC, keepM := f.namedStudent(t, keepClass, keepTD, "active", "Amina-Keep")
	_, dupM := f.namedStudent(t, dupClass, dupTD, "active", "Amina-Dup")
	keep, dup := f.accountOf(t, keepM), f.accountOf(t, dupM)
	seedM10(t, f, keepClass, keepM, "K")
	seedM10(t, f, dupClass, dupM, "D")
	var keepEmail, dupEmail string
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT email FROM accounts WHERE id = $1), (SELECT email FROM accounts WHERE id = $2)`, keep, dup).Scan(&keepEmail, &dupEmail); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	rec := authztest.Request(mux, "POST", "/app/admin/orgs/"+w.A.Org.ID.String()+"/student-merges", fmt.Sprintf(`{"keep_id":%q,"absorb_id":%q}`, keep, dup), w.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}

	_, e := exportFiles(t, f, keepC)
	count := func(quiz string) int {
		n := 0
		for _, x := range e.Answers {
			if x.Quiz == quiz {
				n++
			}
		}
		return n
	}
	var cc, items []string
	for _, g := range e.Grades {
		if strings.HasPrefix(g.Column, "CC") {
			cc = append(cc, g.Column)
		}
	}
	for _, x := range e.ItemProgress {
		items = append(items, x.Item)
	}
	slices.Sort(cc)
	slices.Sort(items)
	if count("Quiz M10 K") != 4 || count("Quiz M10 D") != 4 || len(e.Attempts) != 2 {
		t.Errorf("answers after the merge: own %d, moved %d (want 4 each, once), attempts %d", count("Quiz M10 K"), count("Quiz M10 D"), len(e.Attempts))
	}
	if !reflect.DeepEqual(cc, []string{"CC1-D", "CC1-K", "CC2-D", "CC2-K"}) || !reflect.DeepEqual(items, []string{"PAGE-D", "PAGE-K"}) {
		t.Errorf("after the merge: grades %v, progress %v", cc, items)
	}

	// The kept account deleted: both memberships go to the "former" account
	// with their records; neither account's name nor email is left.
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, keep); err != nil {
		t.Fatal(err)
	}
	if err := datarights.New(f.api, datarights.Config{Store: &deletedStore{}}).PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	var accounts, former, answers, progress int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM accounts WHERE id = ANY ($1)),
		  (SELECT count(DISTINCT a.id) FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.id = ANY ($2) AND a.display_name LIKE 'Ancien étudiant #%' AND a.status = 'disabled'),
		  (SELECT count(*) FROM attempt_answers x JOIN attempts t ON t.id = x.attempt_id WHERE t.member_id = ANY ($2)),
		  (SELECT count(*) FROM item_progress WHERE member_id = ANY ($2))`,
		[]uuid.UUID{keep, dup}, []uuid.UUID{keepM, dupM}).Scan(&accounts, &former, &answers, &progress); err != nil {
		t.Fatal(err)
	}
	if accounts != 0 || former != 1 || answers != 8 || progress != 2 {
		t.Errorf("after the deletion: accounts %d, former accounts holding both memberships %d, answers %d, progress %d", accounts, former, answers, progress)
	}
	for _, m := range []string{"Amina-Keep", "Amina-Dup", keepEmail, dupEmail} {
		if c := f.columnsHolding(t, m); c != 0 {
			t.Errorf("%q is still in %d column(s)", m, c)
		}
	}
}
