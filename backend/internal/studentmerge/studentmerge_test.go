package studentmerge_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/studentmerge"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
	sem   uuid.UUID
	n     *int
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	studentmerge.New(api).Routes(authz.NewRegistry(mux, authn))
	w := authztest.NewWorld(t, authn, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: w.A.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: w.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return fixture{h: mux, owner: owner, api: api, world: w, sem: sem.ID, n: new(int)}
}

func (f fixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// student creates a student account of org A.
func (f fixture) student(t *testing.T, name, status string) uuid.UUID {
	t.Helper()
	*f.n++
	id := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status, email_verified_at, deletion_requested_at)
		VALUES ($1, 'student', $2, $3, $4, $5, now(), CASE WHEN $5 = 'pending_deletion' THEN now() END)`,
		id, f.world.A.Org.ID, fmt.Sprintf("s%d-%s@merge.test", *f.n, strings.ToLower(strings.ReplaceAll(name, " ", ""))), name, status)
	return id
}

// class creates a class of A's professor.
func (f fixture) class(t *testing.T, title string) uuid.UUID {
	t.Helper()
	*f.n++
	course, class := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'Algo', 'fr')`, course, f.world.A.Professor.ID)
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		class, f.world.A.Org.ID, course, f.sem, f.world.A.Professor.ID, title, joinCode(*f.n))
	return class
}

// joinCode is the n-th valid join code (8 of A-H).
func joinCode(n int) string {
	b := []byte("AAAAAAAA")
	for i := 7; n > 0; i-- {
		b[i] = "ABCDEFGH"[n%8]
		n /= 8
	}
	return string(b)
}

func (f fixture) member(t *testing.T, class, account uuid.UUID, status string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, id, f.world.A.Org.ID, class, account, status)
	return id
}

// mark gives the member a participation mark (a record).
func (f fixture) mark(t *testing.T, class, member uuid.UUID) {
	t.Helper()
	f.exec(t, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES (gen_random_uuid(), $1, $2, $3, 1, $4)`,
		f.world.A.Org.ID, class, member, f.world.A.Professor.ID)
}

func (f fixture) reauth(t *testing.T) {
	t.Helper()
	f.exec(t, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, f.world.Admin.ID)
}

func (f fixture) reauthenticated(t *testing.T) bool {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM sessions WHERE account_id = $1 AND reauthenticated_at IS NOT NULL`, f.world.Admin.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func mergePath(org uuid.UUID) string { return "/app/admin/orgs/" + org.String() + "/student-merges" }

func pairBody(keep, absorb uuid.UUID) string {
	return fmt.Sprintf(`{"keep_id":%q,"absorb_id":%q}`, keep, absorb)
}

func (f fixture) merge(keep, absorb uuid.UUID) *httptest.ResponseRecorder {
	return f.do("POST", mergePath(f.world.A.Org.ID), pairBody(keep, absorb), f.world.AdminC)
}

func (f fixture) preview(t *testing.T, keep, absorb uuid.UUID) (int, string, studentmerge.Preview) {
	t.Helper()
	rec := f.do("POST", mergePath(f.world.A.Org.ID)+"/preview", pairBody(keep, absorb), f.world.AdminC)
	var p studentmerge.Preview
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, errCode(rec), p
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// dump is the content of every table (sessions aside, which a request
// touches; accounts without last_seen_at, likewise): a refusal must leave
// it unchanged.
func (f fixture) dump(t *testing.T) map[string]string {
	t.Helper()
	ctx := context.Background()
	rows, err := f.owner.Query(ctx, `SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name NOT IN ('sessions', 'accounts')`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, tb := range tables {
		var h string
		q := fmt.Sprintf(`SELECT coalesce(md5(string_agg(x::text, ',' ORDER BY x::text)), '') FROM %s x`, pgx.Identifier{tb}.Sanitize())
		if err := f.owner.QueryRow(ctx, q).Scan(&h); err != nil {
			t.Fatalf("%s: %v", tb, err)
		}
		out[tb] = h
	}
	var h string
	if err := f.owner.QueryRow(ctx, `SELECT md5(string_agg(concat_ws('|', id, kind, org_id, email, display_name, status, photo_file_id, deletion_requested_at), ',' ORDER BY id)) FROM accounts`).Scan(&h); err != nil {
		t.Fatal(err)
	}
	out["accounts"] = h
	return out
}

func diff(a, b map[string]string) []string {
	var out []string
	for k, v := range a {
		if b[k] != v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// TestMergeCoversEveryAccountReference: every column that can hold an
// account or a membership id is classified, from the catalog. A table added
// later with such a column fails here until the merge says what happens to
// it; a classification that no longer matches a column fails too.
func TestMergeCoversEveryAccountReference(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	const (
		followsMembership = "follows_membership" // references class_members: moves with the one update
		moved             = "moved"              // app_merge_students re-points it to the kept account
		goesWithAccount   = "goes_with_account"  // deleted with the absorbed account (cascade or the purge's steps)
		notStudent        = "not_student"        // a professor's or the admin's: untouched (NO ACTION rolls back)
		history           = "history"            // the audit log: ids kept as they are
		notAccount        = "not_account"        // an array of other ids (caught by the uuid[] rule)
	)
	want := map[string]string{
		// The membership's records.
		"absence_alerts.member_id": followsMembership, "absence_justifications.member_id": followsMembership,
		"ai_suggestions.member_id": followsMembership, "assessment_extensions.member_id": followsMembership,
		"assignment_extensions.member_id": followsMembership, "assignment_feedback.member_id": followsMembership,
		"assignment_submissions.member_id": followsMembership, "attempts.member_id": followsMembership,
		"attendance_records.member_id": followsMembership, "chat_channels.member_id": followsMembership,
		"grade_overrides.member_id": followsMembership, "grades.member_id": followsMembership,
		"item_progress.member_id": followsMembership, "lab_extensions.member_id": followsMembership,
		"lab_submissions.member_id": followsMembership, "member_groups.member_id": followsMembership,
		"lab_help_requests.member_id": followsMembership, // UX10-T02s
		"member_notes.member_id":      followsMembership, "participation_marks.member_id": followsMembership,
		"member_badges.member_id":       followsMembership, // M11-T02a; the opt-in is a column of the membership
		"member_flag_snoozes.member_id": followsMembership, // M11-T03a
		"roster_entries.claimed_by":     followsMembership,
		"student_reminders.member_id":   followsMembership, // UX4-T05s
		// PR-T01s: a presentation's group, marks and resources.
		"presentation_assignees.member_id": followsMembership, "presentation_marks.member_id": followsMembership, "presentation_resources.member_id": followsMembership,
		// SV-T01s: a survey's responses (identified), respondents and drafts.
		"survey_responses.member_id": followsMembership, "survey_respondents.member_id": followsMembership, "survey_drafts.member_id": followsMembership,
		// WE-T01: the scans of a written exam copy.
		"written_exam_copies.member_id": followsMembership,
		// Moved (decision 3).
		"class_members.account_id": moved, "files.owner_id": moved, "chat_messages.sender_id": moved,
		"chat_messages.deleted_by": moved, "chat_reads.account_id": moved, "chat_reactions.account_id": moved, "chat_reports.reporter_id": moved, "chat_reports.author_id": moved,
		"notifications.account_id": moved, "absence_alerts.account_id": moved, "feedback.account_id": moved, "phd_comments.author_id": moved, "phd_records.student_id": moved, "project_reports.submitted_by": moved, "project_students.account_id": moved,
		// Gone with the absorbed account.
		"sessions.account_id": goesWithAccount, "student_profiles.account_id": goesWithAccount,
		"institutional_email_codes.account_id": goesWithAccount, "identity_reviews.account_id": goesWithAccount,
		"email_verifications.account_id": goesWithAccount, "password_resets.account_id": goesWithAccount,
		"notification_prefs.account_id": goesWithAccount, "calendar_feeds.account_id": goesWithAccount,
		"ws_dedupe.account_id": goesWithAccount, "impersonations.account_id": goesWithAccount,
		"student_data_requests.student_id": goesWithAccount, // DR-T01s: a request about a duplicate never moves onto the kept account
		"account_emails.account_id":        goesWithAccount, // a duplicate's login emails go with it (the admin adds them again to the kept account)
		// Professors' and the admin's.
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
		"account_emails.created_by":          notStudent,                                                 // the admin who added a login email
		"student_data_requests.requested_by": notStudent, "student_data_requests.decided_by": notStudent, // DR-T01s: the professor, the admin
		// MCP-T01: the MCP connector's rows are a professor's (grants, tokens,
		// limits, usage, alerts) or the admin's (providers, settings).
		"mcp_alerts.account_id": notStudent, "mcp_confirmations.account_id": notStudent, "mcp_files.account_id": notStudent, "mcp_tasks.account_id": notStudent, "mcp_grants.account_id": notStudent, "mcp_grants.revoked_by": notStudent,
		"mcp_limit_overrides.account_id": notStudent, "mcp_limit_overrides.updated_by": notStudent, "mcp_providers.created_by": notStudent,
		"mcp_settings.updated_by": notStudent, "mcp_usage.account_id": notStudent, "mcp_usage_daily.account_id": notStudent, "mcp_usage_hourly.account_id": notStudent,
		"oauth_auth_requests.account_id": notStudent, "oauth_codes.account_id": notStudent, "oauth_tokens.account_id": notStudent,
		// History.
		"audit_log.actor_id": history, "audit_log.target_id": history,
		// uuid[] columns: none holds an account.
		"ai_generations.item_ids": notAccount, "ai_generations.example_ids": notAccount, "grade_publications.assessment_ids": notAccount, "roster_entries.group_ids": notAccount, "surveys.group_ids": notAccount,
	}
	// A not_student FK whose deletion would not fail on the absorbed id (it
	// cascades or sets null): allowed only for these, each for a reason.
	// Every other not_student FK must be NO ACTION, so a student id found
	// there rolls the merge back instead of silently losing a row.
	notStudentOnDelete := map[string]string{
		"ai_requests.owner_id":               "c", // a professor's AI usage: the professor's own rows, never a student's
		"ai_generations.owner_id":            "c", // a professor's AI question generation
		"ai_question_drafts.owner_id":        "c", // a professor's AI question drafts
		"professor_ai_settings.owner_id":     "c", // M9-T09s: a professor's own AI prompt
		"class_ai_prompts.owner_id":          "c", // a professor's prompt for a class
		"course_section_ai_prompts.owner_id": "c", // a professor's prompt for a section of their course
		"ai_section_drafts.owner_id":         "c", // a professor's generated section drafts
		"ai_page_generations.owner_id":       "c", // AI-T02s: a professor's page generations (1 hour)
		"ai_roster_photos.owner_id":          "c", // a professor's class list read from a photo (1 hour)
		"office_hours.owner_id":              "c", // UX12-T02s: a professor's office hours
		"weekly_summary_sends.account_id":    "c", // UX12-T07s: the professor's weekly summary marker
		"ai_suggestions.owner_id":            "c", // the professor who asked for a grading suggestion
		"professor_ai_keys.owner_id":         "c", // a professor's own provider keys
		// MCP-T01: a professor's MCP rows go with the professor's account; the
		// admin who revoked or edited is set null.
		"mcp_alerts.account_id": "c", "mcp_confirmations.account_id": "c", "mcp_files.account_id": "c", "mcp_tasks.account_id": "c", "mcp_grants.account_id": "c", "mcp_limit_overrides.account_id": "c", "mcp_usage.account_id": "c",
		"mcp_usage_daily.account_id": "c", "mcp_usage_hourly.account_id": "c", "oauth_auth_requests.account_id": "c", "oauth_codes.account_id": "c", "oauth_tokens.account_id": "c",
		"mcp_grants.revoked_by": "n", "mcp_limit_overrides.updated_by": "n", "mcp_providers.created_by": "n", "mcp_settings.updated_by": "n",
		"sessions.impersonator_id":     "c", // the admin impersonating: a platform admin, never a student
		"password_resets.requested_by": "n", // the admin who sent a professor a reset link
		"chat_reports.handled_by":      "n", // the class's professor who handled a report
		"chat_pins.pinned_by":          "n", // the class's owner who pinned a message
		"chat_answers.marked_by":       "n", // the class's owner who marked an answer
		"org_ai_keys.created_by":       "n", // the admin who set an org's key
		"org_ai_budgets.updated_by":    "n", // the admin who set an org's AI budget
		"account_emails.created_by":    "n", // the admin who added a login email
	}
	// Not account references, though named like one: excluded from the scan.
	excluded := map[string]string{
		"audit_log.impersonator_id":        "history: the admin of an impersonation, kept as is like actor_id",
		"impersonations.admin_id":          "the platform admin who impersonated, never a student",
		"sessions.parent_session_id":       "a session id, not an account",
		"password_resets.account_email_id": "a login email's id, not an account (gone with the login email)",
	}
	// Every column with a FK to accounts or class_members (the org and class
	// parts of a composite key aside), the known account columns without
	// one, and every uuid column named like an account.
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
		           OR c.column_name IN ('sender_id', 'reporter_id')
		           OR c.table_name || '.' || c.column_name IN ('answer_grades.graded_by', 'assignment_extensions.granted_by', 'assignment_feedback.updated_by',
		             'audit_log.actor_id', 'audit_log.target_id', 'impersonations.account_id', 'lab_extensions.granted_by', 'lab_feedback.given_by'))))`)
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
		if _, skip := excluded[col]; skip {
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
	if err := pool.QueryRow(ctx, `SELECT prosrc FROM pg_proc WHERE proname = 'app_merge_students'`).Scan(&src); err != nil {
		t.Fatal(err)
	}
	cols := slices.Sorted(func(yield func(string) bool) {
		for c := range found {
			if !yield(c) {
				return
			}
		}
	})
	for _, col := range cols {
		kind, ok := want[col]
		if !ok {
			t.Errorf("%s references an account or a membership and the merge does not say what happens to it: classify it here and handle it in app_merge_students", col)
			continue
		}
		table, column, _ := strings.Cut(col, ".")
		r := found[col]
		switch kind {
		case followsMembership:
			if r.target != "class_members" {
				t.Errorf("%s is classified %s but has no FK to class_members", col, kind)
			}
		case moved:
			if !strings.Contains(src, "UPDATE "+table+" SET "+column+" = p_keep") {
				t.Errorf("%s is classified %s but app_merge_students does not re-point it", col, kind)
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
				t.Errorf("%s is classified %s: its FK's ON DELETE is %q, want %q (NO ACTION, so a student id there rolls the merge back; or allow-list it with a reason)", col, kind, r.onDelete, want)
			}
		case goesWithAccount:
			if r.target == "accounts" && r.onDelete != "c" {
				t.Errorf("%s is classified %s but its FK does not cascade (%q)", col, kind, r.onDelete)
			}
			if r.target == "" && !strings.Contains(src, "DELETE FROM "+table+" WHERE "+column+" = p_absorb") {
				t.Errorf("%s is classified %s but has no FK and app_merge_students does not delete it", col, kind)
			}
		}
	}
	for col := range notStudentOnDelete {
		if want[col] != notStudent {
			t.Errorf("%s is allow-listed for its ON DELETE but is not classified not_student", col)
		}
	}
	for col := range want {
		if _, ok := found[col]; !ok {
			t.Errorf("%s is classified but no longer exists (or no longer looks like an account reference)", col)
		}
	}
}

// TestLookup: name, email or institutional ID, case-insensitive, wildcards
// literal; the org's students only, never a former account; 2 to 100
// characters.
func TestLookup(t *testing.T) {
	f := newFixture(t)
	w := f.world
	amina := f.student(t, "Amina Lookup", "active")
	f.exec(t, `INSERT INTO student_profiles (account_id, org_id, institutional_id) VALUES ($1, $2, 'K1234567')`, amina, w.A.Org.ID)
	c1, c2 := f.class(t, "C1"), f.class(t, "C2")
	f.member(t, c1, amina, "active")
	f.member(t, c2, amina, "pending")
	disabled := f.student(t, "Amina Disabled", "disabled")
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status) VALUES (gen_random_uuid(), 'student', $1, 'former-' || gen_random_uuid() || '@deleted.invalid', 'Amina former', 'disabled')`, w.A.Org.ID)
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES (gen_random_uuid(), 'student', $1, 'amina@other.test', 'Amina Other Org')`, w.B.Org.ID)
	f.student(t, "Percent 100%", "active")

	search := func(org uuid.UUID, q string) (int, string, []studentmerge.Student) {
		rec := f.do("GET", "/app/admin/orgs/"+org.String()+"/students?q="+q, "", w.AdminC)
		var b struct{ Students []studentmerge.Student }
		_ = json.Unmarshal(rec.Body.Bytes(), &b)
		return rec.Code, errCode(rec), b.Students
	}
	names := func(s []studentmerge.Student) string {
		var out []string
		for _, x := range s {
			out = append(out, x.DisplayName)
		}
		return strings.Join(out, ",")
	}
	if code, _, s := search(w.A.Org.ID, "AMINA"); code != http.StatusOK || names(s) != "Amina Disabled,Amina Lookup" {
		t.Errorf("by name: %d %s", code, names(s))
	}
	if _, _, s := search(w.A.Org.ID, "k12345"); names(s) != "Amina Lookup" || s[0].Classes != 2 || s[0].InstitutionalID == nil || *s[0].InstitutionalID != "K1234567" || s[0].ID != amina {
		t.Errorf("by institutional ID: %+v", s)
	}
	if _, _, s := search(w.A.Org.ID, "-aminadisabled@MERGE"); len(s) != 1 || s[0].ID != disabled || s[0].Status != "disabled" {
		t.Errorf("by email: %+v", s)
	}
	if _, _, s := search(w.A.Org.ID, "0%25"); names(s) != "Percent 100%" {
		t.Errorf("a literal %%: %s", names(s))
	}
	if _, _, s := search(w.A.Org.ID, "%25%25"); len(s) != 0 {
		t.Errorf("%%%% matched: %s", names(s))
	}
	if _, _, s := search(w.A.Org.ID, "former"); len(s) != 0 {
		t.Errorf("a former account listed: %s", names(s))
	}
	for _, q := range []string{"a", "%20a%20", strings.Repeat("x", 101), ""} {
		if code, e, _ := search(w.A.Org.ID, q); code != http.StatusBadRequest || e != "invalid_query" {
			t.Errorf("q=%q: %d %s", q, code, e)
		}
	}
	if code, _, _ := search(uuid.New(), "amina"); code != http.StatusNotFound {
		t.Errorf("unknown org: %d", code)
	}
	if code, _, _ := search(w.B.Org.ID, "lookup"); code != http.StatusOK {
		t.Errorf("org B: %d", code)
	}
}

// TestMergeAccess: the admin only; professors, students and an
// impersonation get 403 on the three routes.
func TestMergeAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	keep, absorb := f.student(t, "Keep", "active"), f.student(t, "Absorb", "active")
	f.reauth(t)
	for _, rt := range []struct{ method, path, body string }{
		{"GET", "/app/admin/orgs/" + w.A.Org.ID.String() + "/students?q=keep", ""},
		{"POST", mergePath(w.A.Org.ID) + "/preview", pairBody(keep, absorb)},
		{"POST", mergePath(w.A.Org.ID), pairBody(keep, absorb)},
	} {
		w.EnsureImpersonation(t)
		for who, c := range map[string]*http.Cookie{"professor": w.ProfA, "student": w.StudentAC, "impersonation": w.ImpersonatingA} {
			if rec := f.do(rt.method, rt.path, rt.body, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s: %d %s", rt.method, rt.path, who, rec.Code, rec.Body)
			}
		}
		if rec := f.do(rt.method, rt.path, rt.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s anonymous: %d", rt.method, rt.path, rec.Code)
		}
	}
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM accounts WHERE id IN ($1, $2)`, keep, absorb).Scan(&n); err != nil || n != 2 || !f.reauthenticated(t) {
		t.Errorf("something merged or spent: %d %v", n, err)
	}
}

// TestMergeRefusals: each refusal answers its code and writes nothing (a
// dump of every table is unchanged), and does not spend the
// re-authentication; the preview answers the same, a conflict as a 200.
func TestMergeRefusals(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	keep, absorb := f.student(t, "Keep", "active"), f.student(t, "Absorb", "active")
	other := f.student(t, "Other", "active")
	// Both active in one class.
	both := f.class(t, "Both active")
	f.member(t, both, keep, "active")
	f.member(t, both, absorb, "active")
	// Both holding a record in one attendance session (the absorbed one
	// since removed).
	session := f.class(t, "One session")
	absorb2 := f.student(t, "Absorb2", "active")
	f.member(t, session, other, "active")
	f.member(t, session, absorb2, "removed")
	sid := uuid.New()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, secret, created_by, late_after_minutes, opened_at, ends_at, closed_at)
		VALUES ($1, $2, $3, 'closed', sha256('secret'::bytea), $4, 10, now() - interval '2 hours', now() - interval '1 hour', now() - interval '1 hour')`,
		sid, w.A.Org.ID, session, w.A.Professor.ID)
	f.exec(t, `INSERT INTO attendance_records (session_id, org_id, class_id, member_id, status, source) SELECT $1, $2, $3, m.id, 'present', 'manual' FROM class_members m WHERE m.class_id = $3`,
		sid, w.A.Org.ID, session)
	// A request holding a record next to an active membership.
	held := f.class(t, "Held request")
	keep3, absorb3 := f.student(t, "Keep3", "active"), f.student(t, "Absorb3", "active")
	f.member(t, held, keep3, "active")
	f.mark(t, held, f.member(t, held, absorb3, "pending"))

	disabled := f.student(t, "Disabled", "disabled")
	pendingDel := f.student(t, "Leaving", "pending_deletion")
	former := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name, status) VALUES ($1::uuid, 'student', $2, 'former-' || $1::uuid::text || '@deleted.invalid', 'Ancien étudiant #1', 'disabled')`, former, w.A.Org.ID)
	otherOrg := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, 'b@other.test', 'B')`, otherOrg, w.B.Org.ID)
	lone1, lone2 := f.student(t, "Lone1", "active"), f.student(t, "Lone2", "active")

	cases := []struct {
		name         string
		keep, absorb uuid.UUID
		body         string
		org          uuid.UUID
		status       int
		code         string
		conflict     string // the class named, for merge_conflict
		noReauth     bool
	}{
		{name: "both active in one class", keep: keep, absorb: absorb, status: 409, code: "merge_conflict", conflict: "Both active"},
		{name: "both with records in one session", keep: other, absorb: absorb2, status: 409, code: "merge_conflict", conflict: "One session"},
		{name: "a request holding a record", keep: keep3, absorb: absorb3, status: 409, code: "merge_conflict", conflict: "Held request"},
		{name: "kept disabled", keep: disabled, absorb: lone1, status: 409, code: "account_not_active"},
		{name: "kept pending deletion", keep: pendingDel, absorb: lone1, status: 409, code: "pending_deletion"},
		{name: "absorbed pending deletion", keep: lone1, absorb: pendingDel, status: 409, code: "pending_deletion"},
		{name: "a former account kept", keep: former, absorb: lone1, status: 404, code: "not_found"},
		{name: "a former account absorbed", keep: lone1, absorb: former, status: 404, code: "not_found"},
		{name: "same id", keep: lone1, absorb: lone1, status: 400, code: "same_account"},
		{name: "another org's student", keep: lone1, absorb: otherOrg, status: 404, code: "not_found"},
		{name: "a professor's id", keep: lone1, absorb: w.A.Professor.ID, status: 404, code: "not_found"},
		{name: "an unknown id", keep: uuid.New(), absorb: lone1, status: 404, code: "not_found"},
		{name: "unknown org", keep: lone1, absorb: lone2, org: uuid.New(), status: 404, code: "not_found"},
		{name: "missing id", body: `{"keep_id":"` + lone1.String() + `"}`, status: 400, code: "invalid_ids"},
		{name: "malformed id", body: `{"keep_id":"x","absorb_id":"` + lone2.String() + `"}`, status: 400, code: "invalid_ids"},
		{name: "no re-authentication", keep: lone1, absorb: lone2, status: 403, code: "reauth_required", noReauth: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			org, body := w.A.Org.ID, c.body
			if c.org != uuid.Nil {
				org = c.org
			}
			if body == "" {
				body = pairBody(c.keep, c.absorb)
			}
			if c.noReauth {
				f.exec(t, `UPDATE sessions SET reauthenticated_at = NULL WHERE account_id = $1`, w.Admin.ID)
			} else {
				f.reauth(t)
			}
			before := f.dump(t)
			rec := f.do("POST", mergePath(org), body, w.AdminC)
			if rec.Code != c.status || errCode(rec) != c.code {
				t.Fatalf("merge: %d %s, want %d %s", rec.Code, rec.Body, c.status, c.code)
			}
			if c.conflict != "" {
				var b struct{ Conflicts []studentmerge.Conflict }
				_ = json.Unmarshal(rec.Body.Bytes(), &b)
				if len(b.Conflicts) != 1 || b.Conflicts[0].Title != c.conflict {
					t.Errorf("conflicts: %s", rec.Body)
				}
			}
			if d := diff(before, f.dump(t)); len(d) > 0 {
				t.Errorf("a refusal wrote to %v", d)
			}
			if !c.noReauth && !f.reauthenticated(t) {
				t.Error("a refusal spent the re-authentication")
			}
			// The preview: the same refusal, a conflict as a 200.
			prec := f.do("POST", mergePath(org)+"/preview", body, w.AdminC)
			switch {
			case c.code == "merge_conflict":
				var p studentmerge.Preview
				_ = json.Unmarshal(prec.Body.Bytes(), &p)
				if prec.Code != http.StatusOK || len(p.Conflicts) != 1 || p.Conflicts[0].Title != c.conflict || p.Conflicts[0].KeepStatus == "" || p.Conflicts[0].AbsorbStatus == "" {
					t.Errorf("preview: %d %s", prec.Code, prec.Body)
				}
			case c.code == "reauth_required":
				if prec.Code != http.StatusOK {
					t.Errorf("the preview needs no re-authentication: %d %s", prec.Code, prec.Body)
				}
			case prec.Code != c.status || errCode(prec) != c.code:
				t.Errorf("preview: %d %s, want %d %s", prec.Code, prec.Body, c.status, c.code)
			}
		})
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'student.merged'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("audited: %d %v", n, err)
	}
}

// TestMergeDropsRequests: a request holding nothing next to the other
// account's membership is deleted and the merge runs: the kept account's
// pending request (the absorbed account's active membership moves), the
// absorbed account's rejected one, and of two requests the absorbed one's.
// A disabled account can be absorbed. The re-authentication is spent.
func TestMergeDropsRequests(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	keep, absorb := f.student(t, "Keep", "active"), f.student(t, "Absorb", "disabled")
	x, y, z, solo := f.class(t, "X"), f.class(t, "Y"), f.class(t, "Z"), f.class(t, "Solo")
	keepX := f.member(t, x, keep, "pending")
	absorbX := f.member(t, x, absorb, "active")
	f.mark(t, x, absorbX)
	keepY := f.member(t, y, keep, "active")
	absorbY := f.member(t, y, absorb, "rejected")
	// The rejected request's DM holds a message of the absorbed account: the
	// drop takes it (the channel cascades), so neither the preview nor the
	// merge counts it; its message in Solo's class channel moves.
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind, member_id) VALUES (gen_random_uuid(), $1, $2, 'dm', $3)`, w.A.Org.ID, y, absorbY)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		SELECT app_uuid_v7(), $1, $2, ch.id, $3, 'dropped-dm', 'Hors classe' FROM chat_channels ch WHERE ch.member_id = $4`, w.A.Org.ID, y, absorb, absorbY)
	keepZ := f.member(t, z, keep, "pending")
	absorbZ := f.member(t, z, absorb, "pending")
	absorbSolo := f.member(t, solo, absorb, "active")
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES (gen_random_uuid(), $1, $2, 'class')`, w.A.Org.ID, solo)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		SELECT app_uuid_v7(), $1, $2, ch.id, $3, 'solo-1', 'Bonjour' FROM chat_channels ch WHERE ch.class_id = $2 AND ch.kind = 'class'`, w.A.Org.ID, solo, absorb)
	// The kept request's roster claim is released.
	f.exec(t, `INSERT INTO roster_entries (id, org_id, class_id, name, email, claimed_by) VALUES (gen_random_uuid(), $1, $2, 'Keep', 'k@roster.test', $3)`, w.A.Org.ID, x, keepX)

	code, e, p := f.preview(t, keep, absorb)
	if code != http.StatusOK || len(p.Conflicts) != 0 || len(p.DroppedRequests) != 3 || len(p.Classes) != 2 || p.Counts.Memberships != 2 || p.Counts.Participation != 1 || p.Counts.ChatMessages != 1 {
		t.Fatalf("preview: %d %s %+v", code, e, p)
	}
	sides := map[string]string{}
	for _, d := range p.DroppedRequests {
		sides[d.Title] = d.Side
	}
	if sides["X"] != "keep" || sides["Y"] != "absorb" || sides["Z"] != "absorb" {
		t.Errorf("dropped: %+v", p.DroppedRequests)
	}
	if p.Keep.ID != keep || p.Absorb.ID != absorb || p.Absorb.Status != "disabled" {
		t.Errorf("accounts: %+v %+v", p.Keep, p.Absorb)
	}

	f.reauth(t)
	rec := f.merge(keep, absorb)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	var res studentmerge.Result
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res.KeptID != keep || res.Counts != p.Counts {
		t.Errorf("result: %+v, preview %+v", res, p.Counts)
	}
	if f.reauthenticated(t) {
		t.Error("the re-authentication was not spent")
	}
	var moved, dropped int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_messages WHERE sender_id = $1),
		  (SELECT (meta->>'dropped')::int FROM audit_log WHERE action = 'student.merged' AND target_id = $1)`, keep).Scan(&moved, &dropped); err != nil || moved != 1 || dropped != 3 {
		t.Errorf("messages moved %d (counted %d), audit dropped %d, %v", moved, res.Counts.ChatMessages, dropped, err)
	}
	rows, err := f.owner.Query(ctx, `SELECT id, account_id, status FROM class_members WHERE class_id = ANY ($1) ORDER BY id`, []uuid.UUID{x, y, z, solo})
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]string{}
	for rows.Next() {
		var id, acct uuid.UUID
		var status string
		_ = rows.Scan(&id, &acct, &status)
		who := "keep"
		if acct != keep {
			who = acct.String()
		}
		got[id] = who + ":" + status
	}
	wantRows := map[uuid.UUID]string{absorbX: "keep:active", keepY: "keep:active", keepZ: "keep:pending", absorbSolo: "keep:active"}
	if fmt.Sprint(got) != fmt.Sprint(wantRows) {
		t.Errorf("memberships: %v, want %v (gone: %v %v %v)", got, wantRows, keepX, absorbY, absorbZ)
	}
	var claimed, accounts int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM roster_entries WHERE class_id = $1 AND claimed_by IS NOT NULL`, x).Scan(&claimed)
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, absorb).Scan(&accounts)
	if claimed != 0 || accounts != 0 {
		t.Errorf("roster claim %d, absorbed account %d", claimed, accounts)
	}
	// One membership.changed per moved class on the kept account's topic.
	var events []string
	erows, err := f.owner.Query(ctx, `SELECT payload->>'class' || ':' || (payload->>'status') FROM events WHERE topic = $1 AND type = 'membership.changed' ORDER BY seq`, "user:"+keep.String())
	if err != nil {
		t.Fatal(err)
	}
	for erows.Next() {
		var s string
		_ = erows.Scan(&s)
		events = append(events, s)
	}
	sort.Strings(events)
	wantEvents := []string{x.String() + ":active", solo.String() + ":active"}
	sort.Strings(wantEvents)
	if !slices.Equal(events, wantEvents) {
		t.Errorf("events: %v, want %v", events, wantEvents)
	}
	// Merging again: the absorbed account is gone.
	f.reauth(t)
	if rec := f.merge(keep, absorb); rec.Code != http.StatusNotFound {
		t.Errorf("again: %d %s", rec.Code, rec.Body)
	}
}

// TestMergeDeadlockRetried: a professor's decision on the absorbed
// account's request (its membership row, then a notification needing the
// account's key) taken against the merge's lock order deadlocks with it;
// the merge, made the victim (the other side waits longer before checking),
// is retried and succeeds after the decision commits, with the decision's
// notification moved.
func TestMergeDeadlockRetried(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	keep, absorb := f.student(t, "Keep", "active"), f.student(t, "Absorb", "active")
	class := f.class(t, "Decided")
	member := f.member(t, class, absorb, "pending")
	decision, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = decision.Rollback(ctx) }()
	if _, err := decision.Exec(ctx, `SET LOCAL deadlock_timeout = '10s'`); err != nil {
		t.Fatal(err)
	}
	if _, err := decision.Exec(ctx, `UPDATE class_members SET status = 'active', updated_at = now() WHERE id = $1`, member); err != nil {
		t.Fatal(err)
	}
	f.reauth(t)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.merge(keep, absorb) }()
	time.Sleep(300 * time.Millisecond) // the merge holds both accounts and waits on the membership
	if _, err := decision.Exec(ctx, `INSERT INTO notifications (id, account_id, org_id, class_id, kind, payload) VALUES (app_uuid_v7(), $1, $2, $3, 'join.approved', '{}')`,
		absorb, w.A.Org.ID, class); err != nil {
		t.Fatalf("the decision was the deadlock's victim: %v", err)
	}
	if err := decision.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	var res studentmerge.Result
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusOK || res.Counts.Memberships != 1 || res.Counts.Notifications != 1 {
		t.Fatalf("the merge after a deadlock: %d %s", rec.Code, rec.Body)
	}
	var status string
	var bells int
	if err := f.owner.QueryRow(ctx, `SELECT (SELECT status FROM class_members WHERE id = $1 AND account_id = $2), (SELECT count(*) FROM notifications WHERE account_id = $2)`,
		member, keep).Scan(&status, &bells); err != nil || status != "active" || bells != 1 {
		t.Errorf("after: %q %d %v", status, bells, err)
	}
	if f.reauthenticated(t) {
		t.Error("the re-authentication was not spent")
	}
}

// TestMergeRace: a join of the absorbed account to a new class racing the
// merge either lands first (and moves with the account) or fails after it
// (its account is gone); never a membership left on a deleted account.
func TestMergeRace(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()

	// The join first: its uncommitted membership holds the absorbed
	// account's key; the merge waits for it, then moves it.
	keep, absorb := f.student(t, "Keep", "active"), f.student(t, "Absorb", "active")
	early := f.class(t, "Early")
	join, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	joined := uuid.New()
	if _, err := join.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, joined, w.A.Org.ID, early, absorb); err != nil {
		t.Fatal(err)
	}
	f.reauth(t)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f.merge(keep, absorb) }()
	select {
	case rec := <-done:
		t.Fatalf("the merge did not wait for the join: %d %s", rec.Code, rec.Body)
	case <-time.After(300 * time.Millisecond):
	}
	if err := join.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	var res studentmerge.Result
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	var owner uuid.UUID
	_ = f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, joined).Scan(&owner)
	if rec.Code != http.StatusOK || res.Counts.Memberships != 1 || owner != keep {
		t.Errorf("join first: %d %s, the membership's account %v", rec.Code, rec.Body, owner)
	}

	// The merge first (holding the lock, uncommitted): the join waits, then
	// fails on the deleted account.
	keep2, absorb2 := f.student(t, "Keep2", "active"), f.student(t, "Absorb2", "active")
	late := f.class(t, "Late")
	joinErr := make(chan error, 1)
	err = db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: w.Admin.ID, Role: db.RolePlatformAdmin}, func(tx pgx.Tx) error {
		raw, err := dbq.New(tx).MergeStudents(ctx, dbq.MergeStudentsParams{OrgID: w.A.Org.ID, KeepID: keep2, AbsorbID: absorb2, ActorID: w.Admin.ID})
		if err != nil || strings.Contains(string(raw), "error") {
			return fmt.Errorf("merge: %s %v", raw, err)
		}
		go func() {
			_, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'active')`, w.A.Org.ID, late, absorb2)
			joinErr <- err
		}()
		select {
		case err := <-joinErr:
			return fmt.Errorf("the join did not wait for the merge: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		return nil // commit: the join goes on
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-joinErr:
		if err == nil {
			t.Error("the join after the merge succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the join is still waiting")
	}
	var orphans int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members m WHERE NOT EXISTS (SELECT 1 FROM accounts a WHERE a.id = m.account_id)`).Scan(&orphans); err != nil || orphans != 0 {
		t.Errorf("orphan memberships: %d %v", orphans, err)
	}
	var lateMembers int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM class_members WHERE class_id = $1`, late).Scan(&lateMembers)
	if lateMembers != 0 {
		t.Errorf("the late join landed: %d", lateMembers)
	}
}

// TestMergeKeepsNames (N-T01s): the kept account keeps its two names; the
// absorbed account's names go with it.
func TestMergeKeepsNames(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	keep, absorb := f.student(t, "Keep Name", "active"), f.student(t, "Absorb Name", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = CASE WHEN id = $1 THEN 'الاسم المحفوظ' ELSE 'الاسم المدمج' END WHERE id IN ($1, $2)`, keep, absorb)
	f.member(t, f.class(t, "Names"), absorb, "active")
	f.reauth(t)
	if rec := f.merge(keep, absorb); rec.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rec.Code, rec.Body)
	}
	var name, nameAr string
	var left int
	if err := f.owner.QueryRow(ctx, `SELECT display_name, display_name_ar, (SELECT count(*) FROM accounts WHERE display_name_ar = 'الاسم المدمج' OR id = $2)
		FROM accounts WHERE id = $1`, keep, absorb).Scan(&name, &nameAr, &left); err != nil || name != "Keep Name" || nameAr != "الاسم المحفوظ" || left != 0 {
		t.Errorf("kept %q %q, absorbed left %d, %v", name, nameAr, left, err)
	}
}
