package quizzes_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// TestQuizImportKeepsRubric (M5-T03b): an essay question copied into
// another course's bank by a quiz import keeps its rubric's snapshot, as it
// was (ids, points, source); the source's later detach leaves the copy's.
func TestQuizImportKeepsRubric(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.importWorld(t)
	essay := db.NewID()
	snap := `{"source_id":"` + uuid.NewString() + `","source_rev":3,"title":"Grille","description":"","criteria":[{"id":"` + uuid.NewString() +
		`","title":"Fond","description":"","levels":[{"id":"` + uuid.NewString() + `","title":"Bien","description":"","points":4}]}],"total_points":4,"attached_at":"2026-04-01T10:00:00Z"}`
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, rubric)
		VALUES ($1, $2, $3, 'essay', 'Expliquez.', '{"max_words":100}', '{}', $4::jsonb)`, essay, w.c1, w.prof, snap); err != nil {
		t.Fatal(err)
	}
	qa := f.newQuiz(t, w.src, "Quiz A", [][2]any{{essay, 4}, {w.q1, 1}}, "")
	rec, out := f.importQuizzes(t, w.other, w.src, qa)
	if rec.Code != http.StatusCreated || out.Copied.QuestionsCopied != 2 {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	cp := f.copyOf(t, w.c2, essay)
	var same bool
	if err := f.owner.QueryRow(ctx, `SELECT c.rubric = s.rubric FROM questions c, questions s WHERE c.id = $1 AND s.id = $2`, cp, essay).Scan(&same); err != nil || !same {
		t.Fatalf("the copy's rubric: %v %v", same, err)
	}
	// The single-choice question copied carries none.
	if n := f.count(t, `SELECT count(*) FROM questions WHERE id = $1 AND rubric IS NULL`, f.copyOf(t, w.c2, w.q1)); n != 1 {
		t.Errorf("single copy: %d", n)
	}
	// Detaching the source's leaves the copy's.
	if rec := f.do("DELETE", "/app/courses/"+w.c1.String()+"/questions/"+essay.String()+"/rubric", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("detach: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM questions WHERE id = $1 AND rubric IS NOT NULL`, cp); n != 1 {
		t.Errorf("the copy lost its rubric")
	}
}
