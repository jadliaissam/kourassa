package attendance_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// quizData is what seedQuizData wrote for one member (M3-T19a).
type quizData struct {
	quiz, exam, draft, attempt uuid.UUID
}

// seedQuizData gives a member quiz and grade records, written as the owner
// (the routes that write them are tested in their own packages): a quiz
// with published grades, one scored attempt (12.5 of 20 points, two
// devices named DEVICE-ONE-<reason> and DEVICE-TWO-<reason>, one answer
// holding answerText) and an override with reason; a
// published manual column with a grade of 15 of 40; and a draft manual
// column with a grade of 7 of 10 and an override, whose values are 7.77 and
// 3.33 so a test can look for them.
func seedQuizData(t *testing.T, f fixture, class, member uuid.UUID, answerText, reason string) quizData {
	t.Helper()
	ctx := context.Background()
	w := f.world
	d := quizData{quiz: uuid.New(), exam: uuid.New(), draft: uuid.New(), attempt: uuid.New()}
	question := uuid.New()
	for _, x := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, opens_at, closes_at, state, published_at, grades_published_at)
		  VALUES ($1, $2, $3, 'quiz', 'Quiz publié', 20, now() - interval '2 hours', now() - interval '1 hour', 'closed', now() - interval '3 hours', now())`,
			[]any{d.quiz, w.A.Org.ID, class}},
		{`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, grades_published_at) VALUES ($1, $2, $3, 'manual', 'Examen publié', 40, now())`,
			[]any{d.exam, w.A.Org.ID, class}},
		{`INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) VALUES ($1, $2, $3, 'manual', 'Oral brouillon', 10)`,
			[]any{d.draft, w.A.Org.ID, class}},
		{`INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score, device_log)
		  VALUES ($1, $2, $3, $4, $5, 1, now() - interval '90 minutes', now() - interval '60 minutes', 'scored', now() - interval '70 minutes', 12.5,
		          jsonb_build_array(jsonb_build_object('at', '2026-11-13T10:00:00Z', 'fp', 'DEVICE-ONE-' || $6::text), jsonb_build_object('at', '2026-11-13T10:05:00Z', 'fp', 'DEVICE-TWO-' || $6::text)))`,
			[]any{d.attempt, w.A.Org.ID, class, d.quiz, member, reason}},
		{`INSERT INTO attempt_questions (attempt_id, org_id, position, question_id, points, snapshot) VALUES ($1, $2, 0, $3, 20, '{"kind":"short_text","prompt_md":"Capitale ?"}')`,
			[]any{d.attempt, w.A.Org.ID, question}},
		{`INSERT INTO attempt_answers (attempt_id, org_id, question_id, rev, answer) VALUES ($1, $2, $3, 1, to_jsonb($4::text))`,
			[]any{d.attempt, w.A.Org.ID, question, answerText}},
		{`INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, reason, updated_by) VALUES ($1, $2, $3, $4, 14, $5, $6)`,
			[]any{d.quiz, member, w.A.Org.ID, class, reason, w.A.Professor.ID}},
		{`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 15, $5)`,
			[]any{d.exam, member, w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 7.77, $5)`,
			[]any{d.draft, member, w.A.Org.ID, class, w.A.Professor.ID}},
		{`INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, reason, updated_by) VALUES ($1, $2, $3, $4, 3.33, $5, $6)`,
			[]any{d.draft, member, w.A.Org.ID, class, reason, w.A.Professor.ID}},
	} {
		if _, err := f.owner.Exec(ctx, x.q, x.args...); err != nil {
			t.Fatalf("seedQuizData: %v\n%s", err, x.q)
		}
	}
	return d
}
