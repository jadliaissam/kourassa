package attempts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// built runs the bank's Build for a matching or an ordering question and
// returns its stored data and key as JSON.
func built(t *testing.T, kind string, in questions.Input) (string, string) {
	t.Helper()
	d, k, err := questions.Build(kind, in, nil, uuid.NewString)
	if err != nil {
		t.Fatal(err)
	}
	db, _ := json.Marshal(d)
	kb, _ := json.Marshal(k)
	return string(db), string(kb)
}

var (
	pairsIn = []questions.PairInput{
		{Premise: "Rabat", Response: "Maroc"}, {Premise: "Paris", Response: "France"},
		{Premise: "Madrid", Response: "Espagne"}, {Premise: "Rome", Response: "Italie"},
	}
	itemsIn = []questions.ItemInput{{Text: "Analyse"}, {Text: "Conception"}, {Text: "Code"}, {Text: "Tests"}, {Text: "Livraison"}}
)

// TestMatchingOrderingAttempt (M10-T02a): the start sends premises, shuffled
// responses and shuffled items under fresh IDs, never the key, never the
// partial-credit flag; the autosave refuses malformed answers; scoring gives
// partial credit (3 of 4 pairs, 3 of 4 neighbours); the professor's read and
// the student's review (key mode only) carry the key in the attempt's IDs.
func TestMatchingOrderingAttempt(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	var match, order uuid.UUID
	x := f.worldWith(t, true, func(add func(kind, prompt, data, key string) uuid.UUID) []string {
		md, mk := built(t, questions.Matching, questions.Input{Pairs: pairsIn, Distractors: []string{"Portugal"}, PartialCredit: true})
		od, ok := built(t, questions.Ordering, questions.Input{Items: itemsIn, PartialCredit: true})
		match = add("matching", "Capitales.", md, mk)
		order = add("ordering", "Ordonnez le cycle.", od, ok)
		return []string{fmt.Sprintf(`{"question_id":%q,"points":4}`, match), fmt.Sprintf(`{"question_id":%q,"points":4}`, order)}
	})
	*f.now = at(9, 30)
	rec := f.do("POST", x.start, "", w.StudentAC)
	a := attempt(t, rec)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	for _, leak := range []string{`"pairs"`, `"order"`, `"key"`, `"partial_credit"`, `"answer_key"`} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("the student receives %s: %s", leak, rec.Body)
		}
	}
	var mq, oq attempts.Question
	for _, q := range a.Questions {
		switch q.QuestionID {
		case match:
			mq = q
		case order:
			oq = q
		}
	}
	if len(mq.Premises) != 4 || len(mq.Responses) != 5 || len(oq.Items) != 5 || len(mq.Items) != 0 || len(oq.Premises) != 0 {
		t.Fatalf("shape: %+v %+v", mq, oq)
	}
	// The attempt's own IDs: the bank's are not sent.
	var bankData string
	_ = f.owner.QueryRow(ctx, `SELECT data::text FROM questions WHERE id = $1`, match).Scan(&bankData)
	for _, c := range append(slices.Clone(mq.Premises), mq.Responses...) {
		if strings.Contains(bankData, c.ID) {
			t.Errorf("a bank id reached the student: %s", c.ID)
		}
	}
	// The key, in the attempt's ids, read from the snapshot.
	var keyJSON string
	if err := f.owner.QueryRow(ctx, `SELECT snapshot->>'key' FROM attempt_questions WHERE attempt_id = $1 AND question_id = $2`, a.ID, match).Scan(&keyJSON); err != nil {
		t.Fatal(err)
	}
	var mk questions.Key
	_ = json.Unmarshal([]byte(keyJSON), &mk)
	if err := f.owner.QueryRow(ctx, `SELECT snapshot->>'key' FROM attempt_questions WHERE attempt_id = $1 AND question_id = $2`, a.ID, order).Scan(&keyJSON); err != nil {
		t.Fatal(err)
	}
	var ok questions.Key
	_ = json.Unmarshal([]byte(keyJSON), &ok)
	text := map[string]string{}
	for _, c := range slices.Concat(mq.Premises, mq.Responses, oq.Items) {
		text[c.ID] = c.Text
	}
	for p, r := range mk.Pairs {
		if map[string]string{"Rabat": "Maroc", "Paris": "France", "Madrid": "Espagne", "Rome": "Italie"}[text[p]] != text[r] {
			t.Errorf("the snapshot's key does not follow the fresh ids: %s -> %s", text[p], text[r])
		}
	}
	var rightOrder []string
	for _, id := range ok.Order {
		rightOrder = append(rightOrder, text[id])
	}
	if strings.Join(rightOrder, ",") != "Analyse,Conception,Code,Tests,Livraison" {
		t.Errorf("ordering key: %v", rightOrder)
	}

	s := f.socket(t, srv, w.StudentAC)
	// Malformed answers are refused.
	itemIDs := func() []string {
		var l []string
		for _, c := range oq.Items {
			l = append(l, c.ID)
		}
		return l
	}()
	for name, tc := range map[string]struct {
		q   uuid.UUID
		ans any
	}{
		"matching, unknown premise":         {match, map[string]string{"nope": mq.Responses[0].ID}},
		"matching, unknown response":        {match, map[string]string{mq.Premises[0].ID: "nope"}},
		"matching, empty response":          {match, map[string]string{mq.Premises[0].ID: ""}},
		"matching, an array":                {match, []string{mq.Premises[0].ID}},
		"matching, a premise as a response": {match, map[string]string{mq.Premises[0].ID: mq.Premises[1].ID}},
		"ordering, a missing item":          {order, itemIDs[:4]},
		"ordering, a doubled item":          {order, append(slices.Clone(itemIDs[:4]), itemIDs[0])},
		"ordering, an unknown item":         {order, append(slices.Clone(itemIDs[:4]), "nope")},
		"ordering, an object":               {order, map[string]string{}},
		"ordering, empty":                   {order, []string{}},
	} {
		if m := s.save(a.ID, tc.q, 1, tc.ans); code(m) != "invalid_answer" {
			t.Errorf("%s: %+v", name, m)
		}
	}
	// A premise left out and a response given twice are fine.
	pr := map[string]string{}
	for _, c := range mq.Premises {
		pr[text[c.ID]] = c.ID
	}
	rs := map[string]string{}
	for _, c := range mq.Responses {
		rs[c.Text] = c.ID
	}
	if r := s.rev(s.save(a.ID, match, 1, map[string]string{pr["Rabat"]: rs["Maroc"], pr["Paris"]: rs["France"], pr["Madrid"]: rs["Espagne"], pr["Rome"]: rs["Maroc"]})); r != 1 {
		t.Fatalf("matching save: %d", r)
	}
	// 3 of 4 pairs; then a null clears and a later save sets it again.
	if r := s.rev(s.save(a.ID, match, 2, nil)); r != 2 {
		t.Fatalf("clear: %d", r)
	}
	// An empty object is stored as unanswered (null), like a clear.
	if r := s.rev(s.save(a.ID, match, 3, map[string]string{})); r != 3 {
		t.Fatalf("empty save: %d", r)
	}
	if _, got := storedAnswer(attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC)), match); got != "null" {
		t.Errorf("an empty matching answer is stored as %s", got)
	}
	if r := s.rev(s.save(a.ID, match, 4, map[string]string{pr["Rabat"]: rs["Maroc"], pr["Paris"]: rs["France"], pr["Madrid"]: rs["Espagne"], pr["Rome"]: rs["Portugal"]})); r != 4 {
		t.Fatalf("matching save 4: %d", r)
	}
	// The last item moved to the front: 3 of 4 neighbours.
	byText := map[string]string{}
	for _, c := range oq.Items {
		byText[c.Text] = c.ID
	}
	moved := []string{byText["Livraison"], byText["Analyse"], byText["Conception"], byText["Code"], byText["Tests"]}
	if r := s.rev(s.save(a.ID, order, 1, moved)); r != 1 {
		t.Fatalf("ordering save: %d", r)
	}
	// A second device resumes from the stored answers.
	b := attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC))
	if _, got := storedAnswer(b, order); got != mustJSON(moved) {
		t.Errorf("stored ordering: %s", got)
	}
	// The sequence of the items on the screen is not the right order.
	if slices.Equal(itemIDs, ok.Order) {
		t.Error("the items are shown in the right order")
	}

	// Submit: 4 × 3/4 + 4 × 3/4 = 6.
	if b := attempt(t, f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)); b.State != attempts.Scored {
		t.Fatalf("submit: %+v", b)
	}
	var score float64
	if err := f.owner.QueryRow(ctx, `SELECT score FROM attempts WHERE id = $1`, a.ID).Scan(&score); err != nil || math.Abs(score-6) > 1e-9 {
		t.Fatalf("score: %v %v", score, err)
	}

	// The professor reads the attempt with the key, in the attempt's ids.
	quiz := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String()
	prof := f.do("GET", quiz+"/attempts/"+a.ID.String(), "", w.ProfA)
	if prof.Code != http.StatusOK {
		t.Errorf("the professor's read: %d %s", prof.Code, prof.Body)
	}
	var pv reviewResp
	_ = json.Unmarshal(prof.Body.Bytes(), &pv)
	for _, q := range pv.Attempt.Questions {
		if q.QuestionID == match && (len(q.Key.Pairs) != 4 || q.Earned == nil || math.Abs(*q.Earned-3) > 1e-9) {
			t.Errorf("professor, matching: %+v", q)
		}
		if q.QuestionID == order && (len(q.Key.Order) != 5 || q.Earned == nil || math.Abs(*q.Earned-3) > 1e-9) {
			t.Errorf("professor, ordering: %+v", q)
		}
	}

	// The student's review: closed, published; "answers" has no key, "key" has it.
	*f.now = at(11, 10)
	if _, err := f.owner.Exec(ctx, `UPDATE assessments SET grades_published_at = now() WHERE id = $1`, x.quiz); err != nil {
		t.Fatal(err)
	}
	review := "/app/me/classes/" + x.class.String() + "/quizzes/" + x.quiz.String() + "/review"
	readReview := func(mode string) (string, map[uuid.UUID]attempts.ReviewItem) {
		t.Helper()
		if rec := f.do("PUT", quiz+"/review", `{"review_mode":"`+mode+`"}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("mode: %d %s", rec.Code, rec.Body)
		}
		rec := f.do("GET", review, "", w.StudentAC)
		var v reviewBody
		_ = json.Unmarshal(rec.Body.Bytes(), &v)
		if rec.Code != http.StatusOK || len(v.Review.Attempts) != 1 {
			t.Fatalf("review %s: %d %s", mode, rec.Code, rec.Body)
		}
		got := map[uuid.UUID]attempts.ReviewItem{}
		for _, q := range v.Review.Attempts[0].Questions {
			got[q.QuestionID] = q
		}
		return rec.Body.String(), got
	}
	body, got := readReview("answers")
	for _, leak := range []string{`"key"`, `"pairs"`, `"order"`, "partial_credit"} {
		if strings.Contains(body, leak) {
			t.Errorf("answers mode sends %s", leak)
		}
	}
	if q := got[match]; len(q.Premises) != 4 || len(q.Responses) != 5 || q.Earned == nil || math.Abs(*q.Earned-3) > 1e-9 {
		t.Errorf("answers, matching: %+v", q)
	}
	body, got = readReview("key")
	if q := got[match]; q.Key == nil || len(q.Key.Pairs) != 4 || q.Key.Pairs[pr["Rabat"]] != rs["Maroc"] {
		t.Errorf("key, matching: %+v", q.Key)
	}
	if q := got[order]; q.Key == nil || !slices.Equal(q.Key.Order, ok.Order) || len(q.Items) != 5 {
		t.Errorf("key, ordering: %+v", q.Key)
	}
	if strings.Contains(body, "partial_credit") {
		t.Error("the key mode sends partial_credit")
	}
}
