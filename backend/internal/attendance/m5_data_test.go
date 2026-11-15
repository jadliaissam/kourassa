package attendance_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/datarights"
)

// m5Data is what seedM5Data wrote for one member (M5-T07a).
type m5Data struct {
	reviewQuiz, scoreQuiz, assignment uuid.UUID
}

// seedM5Data gives a member M5 records, written as the owner (the routes
// that write them are tested in their own packages), every text prefixed
// with tag so a test can look for it:
//   - a quiz in "answers" review mode with "Montrer la grille", closed and
//     published (its review open): an essay answer graded 7 of 10 with the
//     comment <tag>-ESSAY-COMMENT and a rubric level (comment
//     <tag>-CRIT-ANSWER) over the question's snapshot; the grading notes
//     <tag>-GUIDANCE in the question;
//   - a quiz in "score" mode, closed and published: an essay graded with the
//     comment <tag>-SCORE-ONLY (never shown);
//   - an open assignment with "Montrer la grille", published: two revisions
//     (the second with the file <tag>-rapport.pdf of 2048 bytes), a grade
//     of 15 of 20, feedback <tag>-FEEDBACK with a rubric level (comment
//     <tag>-CRIT-ASG), an extension until 2030;
//   - a draft column's assignment (unpublished) with feedback
//     <tag>-DRAFT-FEEDBACK;
//   - a published assignment with an override: feedback <tag>-OVERRIDDEN
//     and scores whose comment <tag>-CRIT-OVERRIDDEN is never shown.
func seedM5Data(t *testing.T, f fixture, class, member uuid.UUID, tag string) m5Data {
	t.Helper()
	ctx := context.Background()
	w := f.world
	d := m5Data{reviewQuiz: uuid.New(), scoreQuiz: uuid.New(), assignment: uuid.New()}
	course, essay, plain := uuid.New(), uuid.New(), uuid.New()
	src, crit, lvl := uuid.NewString(), uuid.NewString(), uuid.NewString()
	snap := `{"source_id":"` + src + `","source_rev":1,"title":"Grille ` + tag + `","description":"","criteria":[{"id":"` + crit +
		`","title":"Argumentation","description":"","levels":[{"id":"` + lvl + `","title":"Solide","description":"","points":7},{"id":"` + uuid.NewString() +
		`","title":"UNCHOSEN-LEVEL","description":"","points":10}]}],"total_points":10,"attached_at":"2026-04-01T10:00:00.000Z"}`
	scores := func(comment string) string {
		return `{"source_id":"` + src + `","attached_at":"2026-04-01T10:00:00.000Z","criteria":[{"criterion_id":"` + crit + `","level_id":"` + lvl +
			`","points":null,"comment":"` + comment + `"}]}`
	}
	reviewAttempt, scoreAttempt := uuid.New(), uuid.New()
	asgDraft, asgOver := uuid.New(), uuid.New()
	file := uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'Rédaction', 'fr')`, []any{course, w.A.Professor.ID}},
		{`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, rubric)
		  VALUES ($1, $2, $3, 'essay', 'Discutez.', '{"max_words":100}', jsonb_build_object('guidance', $4::text || '-GUIDANCE'), $5::jsonb)`,
			[]any{essay, course, w.A.Professor.ID, tag, snap}},
		{`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key) VALUES ($1, $2, $3, 'essay', 'Racontez.', '{}', '{}')`,
			[]any{plain, course, w.A.Professor.ID}},
		// The quizzes: one whose review is open, one in "score" mode.
		{`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, opens_at, closes_at, state, published_at, grades_published_at, review_mode, show_rubric)
		  VALUES ($1, $2, $3, 'quiz', 'Quiz rédaction', 20, now() - interval '3 hours', now() - interval '2 hours', 'closed', now() - interval '4 hours', now(), 'answers', true),
		         ($4, $2, $3, 'quiz', 'Quiz score', 20, now() - interval '3 hours', now() - interval '2 hours', 'closed', now() - interval '4 hours', now(), 'score', true)`,
			[]any{d.reviewQuiz, w.A.Org.ID, class, d.scoreQuiz}},
		{`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		  VALUES ($1, $3, $4, $5, $7, 1, now() - interval '170 minutes', now() - interval '130 minutes', 'scored', now() - interval '140 minutes', 7),
		         ($2, $3, $4, $6, $7, 1, now() - interval '170 minutes', now() - interval '130 minutes', 'scored', now() - interval '140 minutes', 5)`,
			[]any{reviewAttempt, scoreAttempt, w.A.Org.ID, class, d.reviewQuiz, d.scoreQuiz, member}},
		{`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot)
		  VALUES ($1, $3, 0, $4, 10, '{"kind":"essay","prompt_md":"Discutez."}'), ($2, $3, 0, $5, 10, '{"kind":"essay","prompt_md":"Racontez."}')`,
			[]any{reviewAttempt, scoreAttempt, w.A.Org.ID, essay, plain}},
		{`INSERT INTO attempt_answers (attempt_id, org_id, question_id, rev, answer)
		  VALUES ($1, $3, $4, 1, to_jsonb($6::text || ' essai')), ($2, $3, $5, 1, to_jsonb($6::text || ' récit'))`,
			[]any{reviewAttempt, scoreAttempt, w.A.Org.ID, essay, plain, tag}},
		{`INSERT INTO answer_grades (attempt_id, question_id, org_id, class_id, points, comment, rubric_scores, graded_by)
		  VALUES ($1, $3, $5, $6, 7, $7 || '-ESSAY-COMMENT', $8::jsonb, $9), ($2, $4, $5, $6, 5, $7 || '-SCORE-ONLY', NULL, $9)`,
			[]any{reviewAttempt, scoreAttempt, essay, plain, w.A.Org.ID, class, tag, scores(tag + "-CRIT-ANSWER"), w.A.Professor.ID}},
		// The assignment, published, with "Montrer la grille".
		{`WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at, grades_published_at, show_rubric)
		    VALUES ($1, $2, $3, 'manual', 'Rapport', 20, now() - interval '1 day', now(), true) RETURNING id)
		  INSERT INTO assignments (assessment_id, org_id, class_id, state, rubric) SELECT c.id, $2, $3, 'open', $4::jsonb FROM c`,
			[]any{d.assignment, w.A.Org.ID, class, snap}},
		{`INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		  SELECT $1::uuid, 'org', $2, m.account_id, 'assignment_submission', 'orgs/x/' || $1::uuid::text, $4::text || '-rapport.pdf', 'application/pdf', 2048, '2026-04-02T09:00:00Z'
		  FROM class_members m WHERE m.id = $3`, []any{file, w.A.Org.ID, member, tag}},
		{`WITH s AS (INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev, text_md) VALUES (gen_random_uuid(), $1, $2, $3, $4, 2, '=' || $5 || ' version 2') RETURNING id),
		      r1 AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md, created_at) SELECT gen_random_uuid(), $1, $2, s.id, 1, $5 || ' brouillon', now() - interval '2 days' FROM s),
		      r2 AS (INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev, text_md, created_at) SELECT gen_random_uuid(), $1, $2, s.id, 2, '=' || $5 || ' version 2', now() - interval '1 day 1 hour' FROM s RETURNING id)
		  INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position) SELECT r2.id, $6, $1, $2, 0 FROM r2`,
			[]any{w.A.Org.ID, class, d.assignment, member, tag, file}},
		{`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 15, $5)`,
			[]any{d.assignment, member, w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, rubric_scores, updated_by) VALUES ($1, $2, $3, $4, $5 || '-FEEDBACK', $6::jsonb, $7)`,
			[]any{d.assignment, member, w.A.Org.ID, class, tag, scores(tag + "-CRIT-ASG"), w.A.Professor.ID}},
		{`INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, '2030-01-01T10:00:00Z', $5)`,
			[]any{d.assignment, member, w.A.Org.ID, class, w.A.Professor.ID}},
		// A draft column's assignment and an overridden one.
		{`WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at, show_rubric)
		    VALUES ($1, $2, $3, 'manual', 'Devoir brouillon', 20, now() + interval '1 day', true) RETURNING id),
		      a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT c.id, $2, $3, 'open' FROM c RETURNING assessment_id)
		  INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, updated_by) SELECT a.assessment_id, $4, $2, $3, $5 || '-DRAFT-FEEDBACK', $6 FROM a`,
			[]any{asgDraft, w.A.Org.ID, class, member, tag, w.A.Professor.ID}},
		{`WITH c AS (INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at, grades_published_at, show_rubric)
		    VALUES ($1, $2, $3, 'manual', 'Devoir corrigé', 20, now() - interval '1 day', now(), true) RETURNING id),
		      a AS (INSERT INTO assignments (assessment_id, org_id, class_id, state, rubric) SELECT c.id, $2, $3, 'open', $7::jsonb FROM c RETURNING assessment_id),
		      o AS (INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, reason, updated_by) SELECT a.assessment_id, $4, $2, $3, 18, 'erreur', $6 FROM a)
		  INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, rubric_scores, updated_by) SELECT a.assessment_id, $4, $2, $3, $5 || '-OVERRIDDEN', $8::jsonb, $6 FROM a`,
			[]any{asgOver, w.A.Org.ID, class, member, tag, w.A.Professor.ID, snap, scores(tag + "-CRIT-OVERRIDDEN")}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("seedM5Data: %v\n%s", err, x.q)
		}
	}
	return d
}

// exportFiles downloads the student's export and reads its files.
func exportFiles(t *testing.T, f fixture, c *http.Cookie) (map[string]string, datarights.Export) {
	t.Helper()
	rec := f.do("GET", "/app/me/export", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("export: %d %s", rec.Code, rec.Body)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, zf := range z.File {
		r, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		out[zf.Name] = string(b)
	}
	var e datarights.Export
	if err := json.Unmarshal([]byte(out["data.json"]), &e); err != nil {
		t.Fatal(err)
	}
	return out, e
}

// TestStudentExportM5 (M5-T07a): the export holds the student's essay and
// code grades while the quiz's review is open (the comment, the rubric's
// detail with "Montrer la grille"), their assignment submissions (every
// revision, the files' names, types and sizes, never their bytes), the
// feedback of published assignments as their Grades show it, and their
// extensions; never the grading notes, an unchosen level, a draft's
// feedback, an overridden cell's detail, nor anything of a classmate's.
func TestStudentExportM5(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	_, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	ad := seedM5Data(t, f, class, aminaID, "AMINA")
	seedM5Data(t, f, class, badrID, "BADR")

	files, e := exportFiles(t, f, amina)
	for _, name := range []string{"answer_grades.csv", "assignment_submissions.csv", "assignment_files.csv", "assignment_feedback.csv", "rubric_detail.csv", "assignment_extensions.csv"} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
	// The essay answer itself is in the answers (as stored).
	if len(e.Answers) != 2 {
		t.Errorf("answers: %+v", e.Answers)
	}
	// Its grade, from the quiz whose review is open only: the points, the
	// comment, the level reached.
	if len(e.AnswerGrades) != 1 {
		t.Fatalf("answer grades: %+v", e.AnswerGrades)
	}
	g := e.AnswerGrades[0]
	if g.Quiz != "Quiz rédaction" || g.AttemptNo != 1 || g.Question != 1 || g.Points != 7 || g.MaxPoints != 10 || g.Comment != "AMINA-ESSAY-COMMENT" ||
		g.Rubric == nil || g.Rubric.Title != "Grille AMINA" || len(g.Rubric.Criteria) != 1 || g.Rubric.Criteria[0].Level != "Solide" ||
		g.Rubric.Criteria[0].Points != 7 || g.Rubric.Criteria[0].MaxPoints != 10 || g.Rubric.Criteria[0].Comment != "AMINA-CRIT-ANSWER" || g.Rubric.Total != 7 {
		t.Errorf("answer grade: %+v %+v", g, g.Rubric)
	}
	// The submission: both revisions in order, the file on the second.
	if len(e.AssignmentRevisions) != 2 || e.AssignmentRevisions[0].Revision != 1 || e.AssignmentRevisions[0].Text != "AMINA brouillon" || e.AssignmentRevisions[0].Files != "" ||
		e.AssignmentRevisions[1].Revision != 2 || e.AssignmentRevisions[1].Assignment != "Rapport" || e.AssignmentRevisions[1].Files != "AMINA-rapport.pdf" {
		t.Errorf("assignment revisions: %+v", e.AssignmentRevisions)
	}
	if len(e.AssignmentFiles) != 1 || e.AssignmentFiles[0].Revision != 2 || e.AssignmentFiles[0].Position != 1 || e.AssignmentFiles[0].Name != "AMINA-rapport.pdf" ||
		e.AssignmentFiles[0].Type != "application/pdf" || e.AssignmentFiles[0].Size != 2048 || e.AssignmentFiles[0].UploadedAt == nil {
		t.Errorf("assignment files: %+v", e.AssignmentFiles)
	}
	// The feedback: the published assignment's comment and detail; the
	// overridden one's comment only; nothing of the draft.
	if len(e.AssignmentFeedback) != 2 {
		t.Fatalf("assignment feedback: %+v", e.AssignmentFeedback)
	}
	for _, fb := range e.AssignmentFeedback {
		switch {
		case fb.Assignment == "Rapport" && fb.Comment == "AMINA-FEEDBACK" && fb.Rubric != nil && len(fb.Rubric.Criteria) == 1 &&
			fb.Rubric.Criteria[0].Comment == "AMINA-CRIT-ASG" && fb.PublishedAt != nil:
		case fb.Assignment == "Devoir corrigé" && fb.Comment == "AMINA-OVERRIDDEN" && fb.Rubric == nil:
		default:
			t.Errorf("feedback: %+v", fb)
		}
	}
	// The grade itself is the column's (grades.csv): 15 of 20; the override 18.
	if !strings.Contains(files["grades.csv"], "Rapport,manual,grade,15,20,false") || !strings.Contains(files["grades.csv"], "Devoir corrigé,manual,override,18,20,false") {
		t.Errorf("grades.csv: %q", files["grades.csv"])
	}
	if len(e.AssignmentExtensions) != 1 || e.AssignmentExtensions[0].Assignment != "Rapport" || e.AssignmentExtensions[0].Until.Year() != 2030 {
		t.Errorf("assignment extensions: %+v", e.AssignmentExtensions)
	}
	// The CSV files: a formula neutralized, the detail one row per criterion.
	for name, want := range map[string]string{
		"answer_grades.csv":          "Quiz rédaction,1,1,7,10,AMINA-ESSAY-COMMENT",
		"assignment_submissions.csv": "Rapport,2,'=AMINA version 2,AMINA-rapport.pdf,",
		"assignment_files.csv":       "Rapport,2,1,AMINA-rapport.pdf,application/pdf,2048,2026-04-02T09:00:00Z",
		"assignment_feedback.csv":    "Rapport,AMINA-FEEDBACK,",
		"assignment_extensions.csv":  "Rapport,2030-01-01T10:00:00Z,",
	} {
		if !strings.Contains(files[name], want) {
			t.Errorf("%s: %q lacks %q", name, files[name], want)
		}
	}
	for _, want := range []string{"quiz,", ",Quiz rédaction,1,1,Grille AMINA,Argumentation,Solide,7,10,AMINA-CRIT-ANSWER,7,false",
		"assignment,", ",Rapport,,,Grille AMINA,Argumentation,Solide,7,10,AMINA-CRIT-ASG,7,false"} {
		if !strings.Contains(files["rubric_detail.csv"], want) {
			t.Errorf("rubric_detail.csv: %q lacks %q", files["rubric_detail.csv"], want)
		}
	}
	var all strings.Builder
	for _, b := range files {
		all.WriteString(b)
	}
	for _, leak := range []string{"GUIDANCE", "UNCHOSEN-LEVEL", "AMINA-SCORE-ONLY", "AMINA-DRAFT-FEEDBACK", "AMINA-CRIT-OVERRIDDEN", "BADR"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("the export holds %q", leak)
		}
	}

	// "Montrer la grille" off: the comments stay, no detail anywhere.
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET show_rubric = false WHERE id = ANY($1)`, []uuid.UUID{ad.reviewQuiz, ad.assignment}); err != nil {
		t.Fatal(err)
	}
	files, e = exportFiles(t, f, amina)
	if len(e.AnswerGrades) != 1 || e.AnswerGrades[0].Rubric != nil || e.AnswerGrades[0].Comment != "AMINA-ESSAY-COMMENT" {
		t.Errorf("off: answer grades %+v", e.AnswerGrades)
	}
	for _, fb := range e.AssignmentFeedback {
		if fb.Rubric != nil {
			t.Errorf("off: feedback %+v", fb)
		}
	}
	if strings.Contains(files["rubric_detail.csv"], "CRIT") {
		t.Errorf("off: rubric_detail.csv %q", files["rubric_detail.csv"])
	}
	// The review closed (an extension running) and the publications
	// withdrawn: no essay grade, no feedback; the submissions stay.
	if _, err := f.owner.Exec(ctx, `INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 14400, $5)`,
		ad.reviewQuiz, f.world.A.Org.ID, class, badrID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = NULL WHERE class_id = $1 AND kind = 'manual'`, class); err != nil {
		t.Fatal(err)
	}
	files, e = exportFiles(t, f, amina)
	if len(e.AnswerGrades) != 0 || len(e.AssignmentFeedback) != 0 || len(e.AssignmentRevisions) != 2 || len(e.AssignmentExtensions) != 1 ||
		strings.Contains(files["answer_grades.csv"], "AMINA") || strings.Contains(files["assignment_feedback.csv"], "AMINA") {
		t.Errorf("closed and withdrawn: %+v %+v", e.AnswerGrades, e.AssignmentFeedback)
	}
	if n := f.audits(t, "student.data_exported"); n != 3 {
		t.Errorf("audit: %d", n)
	}
}
