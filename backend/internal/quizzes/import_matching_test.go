package quizzes_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

// TestImportMatchingOrdering (M10-T02a): a quiz holding a matching and an
// ordering question imports into another course with each question copied
// as it is: the kind, the data and the key with their ids.
func TestImportMatchingOrdering(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.importWorld(t)
	insert := func(kind, prompt, data, key string) uuid.UUID {
		id := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb)`,
			id, w.c1, w.prof, kind, prompt, data, key); err != nil {
			t.Fatal(err)
		}
		return id
	}
	match := insert("matching", "Capitales.", `{"premises":[{"id":"p1","text":"Rabat"},{"id":"p2","text":"Paris"}],"responses":[{"id":"r1","text":"France"},{"id":"r2","text":"Maroc"}],"partial_credit":true}`, `{"pairs":{"p1":"r2","p2":"r1"}}`)
	order := insert("ordering", "Le cycle.", `{"items":[{"id":"i2","text":"Code"},{"id":"i1","text":"Analyse"}]}`, `{"order":["i1","i2"]}`)
	qz := f.newQuiz(t, w.src, "Quiz M", [][2]any{{match, 2}, {order, 3}}, "")
	rec, out := f.importQuizzes(t, w.other, w.src, qz)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsCopied: 2}) {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	for _, q := range []uuid.UUID{match, order} {
		cp := f.copyOf(t, w.c2, q)
		if cp == uuid.Nil {
			t.Fatalf("no copy of %s", q)
		}
		var same bool
		if err := f.owner.QueryRow(ctx, `SELECT c.kind = o.kind AND c.data = o.data AND c.answer_key = o.answer_key AND c.prompt_md = o.prompt_md
			FROM questions c, questions o WHERE c.id = $1 AND o.id = $2`, cp, q).Scan(&same); err != nil || !same {
			t.Errorf("the copy of %s differs from its source: %v", q, err)
		}
	}
	// A second import copies nothing again.
	_, again := f.importQuizzes(t, w.other, w.src, qz)
	if again.Copied.QuestionsCopied != 0 || again.Copied.QuestionsReused != 2 {
		t.Errorf("second import: %+v", again.Copied)
	}
}
