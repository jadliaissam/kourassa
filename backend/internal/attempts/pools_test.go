package attempts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// drawLayout adds a draw of pick out of n new true/false questions, each
// worth points, after a quiz's items (M10-T01a).
func drawLayout(pick, n int, points float64) func(add func(kind, prompt, data, key string) uuid.UUID) []string {
	return func(add func(kind, prompt, data, key string) uuid.UUID) []string {
		ids := make([]string, n)
		for i := range ids {
			ids[i] = fmt.Sprintf("%q", add("true_false", fmt.Sprintf("Tirée %d", i), `{}`, `{"value":true}`))
		}
		return []string{fmt.Sprintf(`{"pool":{"title":"Tirage","pick_count":%d,"points":%v,"question_ids":[%s]}}`, pick, points, strings.Join(ids, ","))}
	}
}

// TestPoolDraws (M10-T01a): each attempt of a quiz with a 5-of-12 draw
// holds 5 distinct candidates beside the hand-picked questions, every
// attempt has the quiz's total, over many starts every candidate is drawn,
// the draw is recorded for the professor and never sent to the student.
func TestPoolDraws(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.worldWith(t, true, drawLayout(5, 12, 1.5))
	*f.now = at(9, 30)
	var maxPoints float64
	if err := f.owner.QueryRow(ctx, `SELECT max_points FROM assessments WHERE id = $1`, x.quiz).Scan(&maxPoints); err != nil || maxPoints != 17.5 {
		t.Fatalf("max_points %v: %v", maxPoints, err)
	}
	// The student's list counts what an attempt holds, never the candidates.
	if got := myQuizzes(t, f.do("GET", "/app/me/classes/"+x.class.String()+"/quizzes", "", w.StudentAC)); len(got) != 1 || got[0].Questions != 9 {
		t.Errorf("the class list: %+v", got)
	}
	fixed := map[uuid.UUID]bool{}
	for _, id := range x.questions {
		fixed[id] = true
	}
	seen := map[uuid.UUID]int{}
	for i := 0; i < 30; i++ {
		rec := f.do("POST", x.start, "", w.StudentAC)
		if rec.Code != http.StatusCreated {
			t.Fatalf("start %d: %d %s", i, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "pool") {
			t.Fatalf("the student's attempt names a draw: %s", rec.Body)
		}
		a := attempt(t, rec)
		if len(a.Questions) != 9 {
			t.Fatalf("attempt %d holds %d questions, want 4 + 5", i, len(a.Questions))
		}
		sum := 0.0
		got := map[uuid.UUID]bool{}
		drawn := 0
		for _, q := range a.Questions {
			if got[q.QuestionID] {
				t.Fatalf("attempt %d holds %s twice", i, q.QuestionID)
			}
			got[q.QuestionID] = true
			sum += q.Points
			if !fixed[q.QuestionID] {
				drawn++
				seen[q.QuestionID]++
				if q.Points != 1.5 {
					t.Errorf("a drawn question is worth %v", q.Points)
				}
			}
		}
		if drawn != 5 || sum != maxPoints {
			t.Fatalf("attempt %d: %d drawn, total %v, want 5 and %v", i, drawn, sum, maxPoints)
		}
		for _, id := range x.questions {
			if !got[id] {
				t.Fatalf("attempt %d lacks the hand-picked %s", i, id)
			}
		}
		// The draw is recorded, for the drawn questions only.
		var inPool, outPool int
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE pool_id IS NOT NULL), count(*) FILTER (WHERE pool_id IS NULL) FROM attempt_questions WHERE attempt_id = $1`, a.ID).Scan(&inPool, &outPool); err != nil ||
			inPool != 5 || outPool != 4 {
			t.Fatalf("pool_id recorded on %d, none on %d: %v", inPool, outPool, err)
		}
		// The next start draws again: drop this attempt (the quiz allows 2).
		if _, err := f.owner.Exec(ctx, `DELETE FROM attempts WHERE id = $1`, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 12 {
		t.Errorf("only %d of the 12 candidates were ever drawn", len(seen))
	}
	// Uniform enough that no candidate is starved or always taken (30 × 5 / 12 = 12.5 on average).
	for id, n := range seen {
		if n < 3 || n > 25 {
			t.Errorf("candidate %s drawn %d times of 30", id, n)
		}
	}
	// Resuming an attempt gives the same draw (it is stored).
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	b := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	if order(a) != order(b) || a.ID != b.ID {
		t.Errorf("a resumed attempt changed its draw")
	}
	// A bank edit after the opening does not reach the started attempt.
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET prompt_md = 'CHANGÉ' WHERE course_id = $1`, x.course); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC)))
	if strings.Contains(string(raw), "CHANGÉ") {
		t.Error("a bank edit reached a started attempt")
	}
}

// TestPoolOrder: with shuffling off the attempt follows the layout, a
// draw's questions at its place; the draw's order is still random.
func TestPoolOrder(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.worldWith(t, false, drawLayout(3, 6, 1))
	// The layout is: 4 items, the draw. Move to: item, draw, 3 items.
	var cands []uuid.UUID
	rows, err := f.owner.Query(ctx, `SELECT question_id FROM assessment_pool_questions ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		cands = append(cands, id)
	}
	rows.Close()
	// Rebuild the quiz as a draft with the draw second.
	one := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String()
	if rec := f.do("POST", one+"/unpublish", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	ids := make([]string, len(cands))
	for i, c := range cands {
		ids[i] = fmt.Sprintf("%q", c)
	}
	body := fmt.Sprintf(`{"items":[{"question_id":%q,"points":1},{"pool":{"title":"T","pick_count":3,"points":1,"question_ids":[%s]}},{"question_id":%q,"points":1},{"question_id":%q,"points":1}]}`,
		x.questions[0], strings.Join(ids, ","), x.questions[1], x.questions[2])
	if rec := f.do("PUT", one+"/items", body, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	*f.now = at(9, 30)
	isCand := map[uuid.UUID]bool{}
	for _, c := range cands {
		isCand[c] = true
	}
	drawnOrders := map[string]bool{}
	for i := 0; i < 5; i++ {
		a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
		var drawnIDs []string
		for _, q := range a.Questions {
			if isCand[q.QuestionID] {
				drawnIDs = append(drawnIDs, q.QuestionID.String())
			}
		}
		drawnOrders[strings.Join(drawnIDs, ",")] = true
		var kinds []string
		for _, q := range a.Questions {
			switch {
			case isCand[q.QuestionID]:
				kinds = append(kinds, "d")
			case q.QuestionID == x.questions[0]:
				kinds = append(kinds, "0")
			case q.QuestionID == x.questions[1]:
				kinds = append(kinds, "1")
			case q.QuestionID == x.questions[2]:
				kinds = append(kinds, "2")
			default:
				kinds = append(kinds, "?")
			}
		}
		if got := strings.Join(kinds, ""); got != "0ddd12" {
			t.Fatalf("layout order %q, want 0ddd12", got)
		}
		if _, err := f.owner.Exec(ctx, `DELETE FROM attempts WHERE id = $1`, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	if len(drawnOrders) < 2 {
		t.Errorf("five starts drew the same questions in the same order: %v", drawnOrders)
	}
}

// TestPoolGradingQueue: the grading queue's header finds an essay that is
// only a candidate of a draw, before and after attempts hold it.
func TestPoolGradingQueue(t *testing.T) {
	f := newFixture(t)
	w := f.w
	var essay uuid.UUID
	x := f.worldWith(t, false, func(add func(kind, prompt, data, key string) uuid.UUID) []string {
		essay = add("essay", "Expliquez.", `{"max_words":100}`, `{}`)
		other := add("essay", "Justifiez.", `{"max_words":100}`, `{}`)
		return []string{fmt.Sprintf(`{"pool":{"title":"Rédaction","pick_count":1,"points":4,"question_ids":[%q,%q]}}`, essay, other)}
	})
	queue := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/questions/" + essay.String() + "/grading"
	rec := f.do("GET", queue, "", w.ProfA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Expliquez.") {
		t.Fatalf("queue of a candidate before any attempt: %d %s", rec.Code, rec.Body)
	}
	// A question of neither the items nor a draw is still unknown.
	if rec := f.do("GET", strings.Replace(queue, essay.String(), uuid.NewString(), 1), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown question: %d", rec.Code)
	}
	// Another professor still sees nothing.
	if rec := f.do("GET", queue, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
}

// TestPoolEmptyDrawRefusesStart (M10-T01b): a draw with no candidate left in
// the database is not skipped silently: the start is refused and no attempt
// is written.
func TestPoolEmptyDrawRefusesStart(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	x := f.worldWith(t, true, drawLayout(2, 4, 1))
	*f.now = at(9, 30)
	if _, err := f.owner.Exec(ctx, `DELETE FROM assessment_pool_questions`); err != nil {
		t.Fatal(err)
	}
	rec := f.do("POST", x.start, "", w.StudentAC)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "pool_too_small") {
		t.Fatalf("start with an empty draw: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM attempts WHERE assessment_id = $1`, x.quiz).Scan(&n); err != nil || n != 0 {
		t.Errorf("a refused start wrote %d attempts: %v", n, err)
	}
}

// TestPoolTitleInProfessorRead (M10-T01c): the professor's read of an attempt
// names the draw of each drawn question and nothing for a hand-picked one.
func TestPoolTitleInProfessorRead(t *testing.T) {
	f := newFixture(t)
	w := f.w
	x := f.worldWith(t, true, drawLayout(2, 4, 1))
	*f.now = at(9, 30)
	a := attempt(t, f.do("POST", x.start, "", w.StudentAC))
	var out struct {
		Attempt struct {
			Questions []struct {
				QuestionID uuid.UUID `json:"question_id"`
				PoolTitle  *string   `json:"pool_title"`
			} `json:"questions"`
		} `json:"attempt"`
	}
	rec := f.do("GET", "/app/classes/"+x.class.String()+"/quizzes/"+x.quiz.String()+"/attempts/"+a.ID.String(), "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("read: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	fixed := map[uuid.UUID]bool{}
	for _, id := range x.questions {
		fixed[id] = true
	}
	drawn := 0
	for _, q := range out.Attempt.Questions {
		switch {
		case fixed[q.QuestionID] && q.PoolTitle != nil:
			t.Errorf("a hand-picked question has the draw title %q", *q.PoolTitle)
		case !fixed[q.QuestionID]:
			drawn++
			if q.PoolTitle == nil || *q.PoolTitle != "Tirage" {
				t.Errorf("a drawn question's pool_title %v", q.PoolTitle)
			}
		}
	}
	if drawn != 2 {
		t.Errorf("%d drawn questions, want 2", drawn)
	}
}
