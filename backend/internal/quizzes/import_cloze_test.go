package quizzes_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

// TestImportCloze (M10-T03a): a quiz holding a cloze question imports into
// another course with the question copied as it is: kind, prompt markers,
// data and key with their ids.
func TestImportCloze(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.importWorld(t)
	id := db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key) VALUES ($1, $2, $3, 'cloze', $4, $5::jsonb, $6::jsonb)`,
		id, w.c1, w.prof, "{{1}} et {{2}}",
		`{"cloze":[{"kind":"text"},{"kind":"list","options":[{"id":"o1","text":"Fès"},{"id":"o2","text":"Rabat"}]}],"partial_credit":true}`,
		`{"cloze":[{"accepted":["Rabat","الرباط"]},{"correct":"o2"}]}`); err != nil {
		t.Fatal(err)
	}
	qz := f.newQuiz(t, w.src, "Quiz C", [][2]any{{id, 2}}, "")
	rec, out := f.importQuizzes(t, w.other, w.src, qz)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsCopied: 1}) {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	cp := f.copyOf(t, w.c2, id)
	if cp == uuid.Nil {
		t.Fatal("no copy")
	}
	var same bool
	if err := f.owner.QueryRow(ctx, `SELECT c.kind = o.kind AND c.data = o.data AND c.answer_key = o.answer_key AND c.prompt_md = o.prompt_md
		FROM questions c, questions o WHERE c.id = $1 AND o.id = $2`, cp, id).Scan(&same); err != nil || !same {
		t.Errorf("the copy differs from its source: %v", err)
	}
}
