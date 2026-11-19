package attendance_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/datarights"
)

// aiRequest inserts a done grading-suggestion request of org A's professor
// (an org key, so the request names the class: the link the class purge
// clears) with its tokens, and returns its id.
func (f fixture) aiRequest(t *testing.T, class uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	w := f.world
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO ai_requests (id, owner_id, key_org_id, class_id, kind, key_source, key_id, provider, model, status, tokens_in, tokens_out, started_at, finished_at)
		VALUES ($1, $2, $3, $4, 'suggest', 'org', gen_random_uuid(), 'openai', 'gpt-test', 'done', 700, 90, now(), now())`, id, w.A.Professor.ID, w.A.Org.ID, class); err != nil {
		t.Fatal(err)
	}
	return id
}

// assignmentSuggestion inserts a done suggestion on the member's assignment
// submission (the first it finds) whose comment, and its one criterion's,
// are comment and comment+"-CRIT"; it returns its request's id.
func (f fixture) assignmentSuggestion(t *testing.T, class, member uuid.UUID, comment string) uuid.UUID {
	t.Helper()
	w := f.world
	id := f.aiRequest(t, class)
	tag, err := f.owner.Exec(context.Background(), `INSERT INTO ai_suggestions (request_id, org_id, class_id, owner_id, assessment_id, member_id, target, language, submission_rev, max_points, points, criteria, dropped, comment)
		SELECT $1, $2, $3, $4, s.assessment_id, s.member_id, 'assignment', 'fr', 1, 20, 12.5,
		  jsonb_build_array(jsonb_build_object('criterion_id', gen_random_uuid(), 'level_id', gen_random_uuid(), 'comment', $6::text || '-CRIT')), 0, $6
		FROM assignment_submissions s WHERE s.member_id = $5 AND s.class_id = $3 LIMIT 1`, id, w.A.Org.ID, class, w.A.Professor.ID, member, comment)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("assignment suggestion: %v %v", tag, err)
	}
	return id
}

// answerSuggestion inserts a done suggestion on the attempt's first question.
func (f fixture) answerSuggestion(t *testing.T, class, member, attempt uuid.UUID, comment string) uuid.UUID {
	t.Helper()
	w := f.world
	id := f.aiRequest(t, class)
	tag, err := f.owner.Exec(context.Background(), `INSERT INTO ai_suggestions (request_id, org_id, class_id, owner_id, assessment_id, member_id, target, attempt_id, question_id, language, submission_rev, max_points, points, criteria, dropped, comment)
		SELECT $1, $2, $3, $4, t.assessment_id, t.member_id, 'answer', t.id, (SELECT q.question_id FROM attempt_questions q WHERE q.attempt_id = t.id ORDER BY q.position LIMIT 1),
		  'fr', NULL, 20, 8, '[]', 0, $6
		FROM attempts t WHERE t.id = $5 AND t.member_id = $7`, id, w.A.Org.ID, class, w.A.Professor.ID, attempt, comment, member)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("answer suggestion: %v %v", tag, err)
	}
	return id
}

// seedAssignment gives the member an assignment (a new one) with a
// submission holding text.
func (f fixture) seedAssignment(t *testing.T, class, member uuid.UUID, text string) {
	t.Helper()
	w := f.world
	if _, err := f.owner.Exec(context.Background(), `WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES (gen_random_uuid(), $1, $2, 'manual', 'Devoir IA', 20, now() + interval '1 day') RETURNING id),
		a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $1, $2, 'open' FROM c RETURNING assessment_id),
		s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, a.assessment_id, $3, 1, $4 FROM a RETURNING id)
		INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md) SELECT gen_random_uuid(), $1, $2, s.id, 1, $4 FROM s`, w.A.Org.ID, class, member, text); err != nil {
		t.Fatal(err)
	}
}

// columnsHolding counts the text, json, network and uuid columns of every
// table (the audit log's actor and target ids aside) that hold m.
func (f fixture) columnsHolding(t *testing.T, m string) int {
	t.Helper()
	ctx := context.Background()
	rows, err := f.owner.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns c
		JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE c.table_schema = 'public' AND t.table_type = 'BASE TABLE'
		  AND c.data_type IN ('text', 'character varying', 'jsonb', 'json', 'inet', 'uuid', 'ARRAY')`)
	if err != nil {
		t.Fatal(err)
	}
	var cols [][2]string
	for rows.Next() {
		var tb, col string
		_ = rows.Scan(&tb, &col)
		cols = append(cols, [2]string{tb, col})
	}
	rows.Close()
	found := 0
	for _, c := range cols {
		if c[0] == "audit_log" && (c[1] == "actor_id" || c[1] == "target_id") {
			continue
		}
		var n int
		q := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s::text ILIKE '%%' || $1 || '%%'`, pgx.Identifier{c[0]}.Sanitize(), pgx.Identifier{c[1]}.Sanitize())
		if err := f.owner.QueryRow(ctx, q, m).Scan(&n); err != nil {
			t.Fatalf("%s.%s: %v", c[0], c[1], err)
		}
		if n > 0 {
			found++
		}
	}
	return found
}

// TestStudentExportM9 (M9-T08a, decision 12): a grading suggestion is the
// professor's transient draft, not the student's data: her export holds her
// work (the assignment's text) but no suggestion, no AI comment, level or
// points, and no AI request's id.
func TestStudentExportM9(t *testing.T) {
	f := newFixture(t)
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	f.seedAssignment(t, class, aminaID, "DEVOIR-M9-TEXT")
	qd := seedQuizData(t, f, class, aminaID, "Rabat", "raison")
	r1 := f.assignmentSuggestion(t, class, aminaID, "AI-COMMENT-ASG")
	r2 := f.answerSuggestion(t, class, aminaID, qd.attempt, "AI-COMMENT-ANS")

	files, e := exportFiles(t, f, amina)
	var all strings.Builder
	for name, b := range files {
		all.WriteString(name + "\n" + b + "\n")
	}
	if !strings.Contains(all.String(), "DEVOIR-M9-TEXT") || len(e.AssignmentRevisions) == 0 {
		t.Fatalf("the export lacks her assignment (the suggested work): %d revisions", len(e.AssignmentRevisions))
	}
	for _, leak := range []string{"AI-COMMENT", "-CRIT", r1.String(), r2.String(), "criterion_id", "gpt-test"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}
	for name := range files {
		if strings.Contains(strings.ToLower(name), "suggest") || strings.Contains(strings.ToLower(name), "ai_") {
			t.Errorf("the export has a file %q about AI", name)
		}
	}
}

// TestStudentDeletionM9 (M9-T08a, decision 12): her deletion removes the
// suggestions on her work (an assignment's and a quiz answer's) though her
// membership stays with the "former" account: no suggestion row, no AI
// comment anywhere in the database; the requests stay with ids, the
// professor, tokens and nothing naming her; a classmate's suggestions are
// untouched.
func TestStudentDeletionM9(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	_, aminaID := f.namedStudent(t, class, td1, "active", "Amina-M9")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr-M9")
	var acct uuid.UUID
	var email string
	if err := f.owner.QueryRow(ctx, `SELECT a.id, a.email FROM class_members m JOIN accounts a ON a.id = m.account_id WHERE m.id = $1`, aminaID).Scan(&acct, &email); err != nil {
		t.Fatal(err)
	}
	f.seedAssignment(t, class, aminaID, "texte amina")
	f.seedAssignment(t, class, badrID, "texte badr")
	qa := seedQuizData(t, f, class, aminaID, "Rabat", "raison A")
	qb := seedQuizData(t, f, class, badrID, "Fès", "raison B")
	hers := []uuid.UUID{
		f.assignmentSuggestion(t, class, aminaID, "AMINA-AI-COMMENT-ASG"),
		f.answerSuggestion(t, class, aminaID, qa.attempt, "AMINA-AI-COMMENT-ANS"),
	}
	badrs := []uuid.UUID{
		f.assignmentSuggestion(t, class, badrID, "BADR-AI-COMMENT-ASG"),
		f.answerSuggestion(t, class, badrID, qb.attempt, "BADR-AI-COMMENT-ANS"),
	}
	for _, m := range []string{"AMINA-AI-COMMENT-ASG", "AMINA-AI-COMMENT-ANS", "BADR-AI-COMMENT-ASG", "BADR-AI-COMMENT-ANS"} {
		if f.columnsHolding(t, m) == 0 {
			t.Fatalf("before the deletion, %q is nowhere: the scan proves nothing", m)
		}
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_suggestions WHERE member_id = $1`, aminaID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("her suggestions before: %d %v", n, err)
	}

	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, acct); err != nil {
		t.Fatal(err)
	}
	if err := datarights.New(f.api, datarights.Config{Store: &deletedStore{}}).PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, acct).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the account is still there: %d %v", n, err)
	}
	// The member stays (the "former" student's records), without a suggestion.
	var memberAccount uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT account_id FROM class_members WHERE id = $1`, aminaID).Scan(&memberAccount); err != nil || memberAccount == acct {
		t.Fatalf("her member after: %v %v", memberAccount, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_suggestions WHERE member_id = $1 OR request_id = ANY ($2)`, aminaID, hers).Scan(&n); err != nil || n != 0 {
		t.Errorf("her suggestions are still there: %d %v", n, err)
	}
	for _, m := range []string{"AMINA-AI-COMMENT", "AMINA-AI-COMMENT-ASG-CRIT"} {
		if c := f.columnsHolding(t, m); c != 0 {
			t.Errorf("%q is still in %d column(s)", m, c)
		}
	}
	// A classmate's suggestions: both there, text intact.
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_suggestions WHERE member_id = $1 AND request_id = ANY ($2) AND comment LIKE 'BADR-AI-COMMENT-%' AND jsonb_typeof(criteria) = 'array'`, badrID, badrs).Scan(&n); err != nil || n != 2 {
		t.Errorf("Badr's suggestions: %d %v", n, err)
	}
	// Every request stays (hers too), with ids, the professor, the provider
	// and the tokens; her class link is the class's (the class stays); none
	// of her data in the row.
	var kept, withTokens int
	if err := f.owner.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE owner_id = $2 AND status = 'done' AND tokens_in = 700 AND tokens_out = 90 AND class_id = $3)
		FROM ai_requests WHERE id = ANY ($1)`, append(append([]uuid.UUID{}, hers...), badrs...), w.A.Professor.ID, class).Scan(&kept, &withTokens); err != nil || kept != 4 || withTokens != 4 {
		t.Errorf("requests kept: %d, with their tokens %d, %v", kept, withTokens, err)
	}
	var row string
	if err := f.owner.QueryRow(ctx, `SELECT string_agg(to_jsonb(r)::text, ' ') FROM ai_requests r WHERE id = ANY ($1)`, hers).Scan(&row); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{acct.String(), aminaID.String(), email, "Amina"} {
		if strings.Contains(row, leak) {
			t.Errorf("her requests name %q: %s", leak, row)
		}
	}
	// The other ai_requests columns hold no text of hers: the scan above
	// (every text column) found none of her comments.
}
