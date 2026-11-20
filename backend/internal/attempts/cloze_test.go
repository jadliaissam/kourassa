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

// TestClozeAttempt (M10-T03a): the start sends each blank's kind and the
// list options under fresh ids, nothing of the typed answers and no right
// option, never the key nor partial_credit; the autosave refuses malformed
// answers; scoring gives partial credit; the review's key mode (not the
// answers mode) and the professor's read carry the key in the attempt's ids.
func TestClozeAttempt(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	ctx := context.Background()
	var cl, cl2 uuid.UUID
	x := f.worldWith(t, true, func(add func(kind, prompt, data, key string) uuid.UUID) []string {
		build := func(authored string, partial bool) (string, string, string) {
			stored, d, k, err := questions.BuildCloze(authored, partial, nil, uuid.NewString)
			if err != nil {
				t.Fatal(err)
			}
			db, _ := json.Marshal(d)
			kb, _ := json.Marshal(k)
			return stored, string(db), string(kb)
		}
		p, d, k := build("Capitale : {{Rabat|الرباط}}. Ville : {{Fès|~Tanger|~Oujda}}. Plat : {{Tajine|Couscous}}.", true)
		cl = add("cloze", p, d, k)
		p, d, k = build("{{Rabat}} {{Fès|~Tanger}}", false)
		cl2 = add("cloze", p, d, k)
		return []string{fmt.Sprintf(`{"question_id":%q,"points":6}`, cl), fmt.Sprintf(`{"question_id":%q,"points":2}`, cl2)}
	})
	*f.now = at(9, 30)
	rec := f.do("POST", x.start, "", w.StudentAC)
	a := attempt(t, rec)
	if rec.Code != http.StatusCreated {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}
	for _, leak := range []string{`"accepted"`, `"correct"`, `"key"`, `"partial_credit"`, `"answer_key"`, "الرباط", "Couscous", "Tajine", "Rabat|"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("the student receives %s: %s", leak, rec.Body)
		}
	}
	var q, q2 attempts.Question
	for _, aq := range a.Questions {
		switch aq.QuestionID {
		case cl:
			q = aq
		case cl2:
			q2 = aq
		}
	}
	if len(q.Cloze) != 3 || q.Cloze[0].Kind != "text" || q.Cloze[1].Kind != "list" || len(q.Cloze[1].Options) != 3 || len(q.Cloze[0].Options) != 0 || q.Cloze[2].Kind != "text" || len(q2.Cloze) != 2 {
		t.Fatalf("shape: %+v %+v", q, q2)
	}
	if !strings.Contains(q.PromptMD, "{{1}}") || !strings.Contains(q.PromptMD, "{{3}}") || strings.Contains(q.PromptMD, "Rabat") {
		t.Errorf("prompt: %q", q.PromptMD)
	}
	// Fresh ids: none of the bank's options reached the student.
	var bankData string
	_ = f.owner.QueryRow(ctx, `SELECT data::text FROM questions WHERE id = $1`, cl).Scan(&bankData)
	opt := map[string]string{}
	for _, o := range q.Cloze[1].Options {
		opt[o.Text] = o.ID
		if strings.Contains(bankData, o.ID) {
			t.Errorf("a bank id reached the student: %s", o.ID)
		}
	}
	// The snapshot's key follows the fresh ids.
	var keyJSON string
	if err := f.owner.QueryRow(ctx, `SELECT snapshot->>'key' FROM attempt_questions WHERE attempt_id = $1 AND question_id = $2`, a.ID, cl).Scan(&keyJSON); err != nil {
		t.Fatal(err)
	}
	var key questions.Key
	_ = json.Unmarshal([]byte(keyJSON), &key)
	if len(key.Cloze) != 3 || key.Cloze[1].Correct != opt["Fès"] || key.Cloze[0].Accepted[1] != "الرباط" {
		t.Errorf("snapshot key %+v", key)
	}

	s := f.socket(t, srv, w.StudentAC)
	other := ""
	for _, o := range q2.Cloze[1].Options {
		other = o.ID
	}
	for name, tc := range map[string]struct {
		q   uuid.UUID
		ans any
	}{
		"too few":                {cl, []string{"a", ""}},
		"too many":               {cl, []string{"a", "", "", ""}},
		"empty array":            {cl, []string{}},
		"an object":              {cl, map[string]string{}},
		"a number":               {cl, []int{1, 2, 3}},
		"unknown option":         {cl, []string{"a", "nope", ""}},
		"another blank's option": {cl, []string{"", other, ""}},
		"an option of a typed":   {cl2, []string{"a", "nope"}},
		"too long":               {cl, []string{strings.Repeat("x", 201), "", ""}},
		"a nul":                  {cl, []string{"a\u0000", "", ""}},
	} {
		if m := s.save(a.ID, tc.q, 1, tc.ans); code(m) != "invalid_answer" {
			t.Errorf("%s: %+v", name, m)
		}
	}
	// A typed blank accepts anything within 200 characters.
	if r := s.rev(s.save(a.ID, cl, 1, []string{"الرِّباط", opt["Tanger"], ""})); r != 1 {
		t.Fatalf("save: %d", r)
	}
	// A clear and a later save.
	if r := s.rev(s.save(a.ID, cl, 2, nil)); r != 2 {
		t.Fatalf("clear: %d", r)
	}
	// Every blank empty is stored as unanswered (null), like a clear.
	if r := s.rev(s.save(a.ID, cl, 3, []string{" ", "", ""})); r != 3 {
		t.Fatalf("empty save: %d", r)
	}
	if _, got := storedAnswer(attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC)), cl); got != "null" {
		t.Errorf("an empty cloze answer is stored as %s", got)
	}
	if r := s.rev(s.save(a.ID, cl, 4, []string{" rabat. ", opt["Fès"], "pizza"})); r != 4 {
		t.Fatalf("save 4: %d", r)
	}
	var o2 string
	for _, o := range q2.Cloze[1].Options {
		if o.Text == "Fès" {
			o2 = o.ID
		}
	}
	if r := s.rev(s.save(a.ID, cl2, 1, []string{"RABAT", o2})); r != 1 {
		t.Fatalf("save cl2: %d", r)
	}
	// A second device resumes from the stored answers.
	b := attempt(t, f.do("GET", "/app/attempts/"+a.ID.String(), "", w.StudentAC))
	if _, got := storedAnswer(b, cl); got != mustJSON([]string{" rabat. ", opt["Fès"], "pizza"}) {
		t.Errorf("stored: %s", got)
	}

	// Submit: 6 x 2/3 + 2 x 1 = 6.
	if b := attempt(t, f.do("POST", "/app/attempts/"+a.ID.String()+"/submit", `{"revs":{}}`, w.StudentAC)); b.State != attempts.Scored {
		t.Fatalf("submit: %+v", b)
	}
	var score float64
	if err := f.owner.QueryRow(ctx, `SELECT score FROM attempts WHERE id = $1`, a.ID).Scan(&score); err != nil || math.Abs(score-6) > 1e-9 {
		t.Fatalf("score: %v %v", score, err)
	}

	// The professor's read has the key in the attempt's ids.
	quiz := "/app/classes/" + x.class.String() + "/quizzes/" + x.quiz.String()
	prof := f.do("GET", quiz+"/attempts/"+a.ID.String(), "", w.ProfA)
	var pv reviewResp
	_ = json.Unmarshal(prof.Body.Bytes(), &pv)
	if prof.Code != http.StatusOK {
		t.Fatalf("professor: %d %s", prof.Code, prof.Body)
	}
	for _, aq := range pv.Attempt.Questions {
		if aq.QuestionID == cl && (len(aq.Key.Cloze) != 3 || aq.Key.Cloze[1].Correct != opt["Fès"] || aq.Earned == nil || math.Abs(*aq.Earned-4) > 1e-9) {
			t.Errorf("professor, cloze: %+v", aq)
		}
	}

	// The student's review: "answers" has no key, "key" has it.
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
		for _, aq := range v.Review.Attempts[0].Questions {
			got[aq.QuestionID] = aq
		}
		return rec.Body.String(), got
	}
	body, got := readReview("answers")
	for _, leak := range []string{`"key"`, `"accepted"`, `"correct"`, "partial_credit", "الرباط", "Couscous"} {
		if strings.Contains(body, leak) {
			t.Errorf("answers mode sends %s", leak)
		}
	}
	if r := got[cl]; len(r.Cloze) != 3 || r.Earned == nil || math.Abs(*r.Earned-4) > 1e-9 {
		t.Errorf("answers, cloze: %+v", r)
	}
	body, got = readReview("key")
	r := got[cl]
	if r.Key == nil || len(r.Key.Cloze) != 3 || !slices.Equal(r.Key.Cloze[0].Accepted, []string{"Rabat", "الرباط"}) || r.Key.Cloze[1].Correct != opt["Fès"] || r.Key.Cloze[2].Accepted[0] != "Tajine" {
		t.Errorf("key, cloze: %+v", r.Key)
	}
	if strings.Contains(body, "partial_credit") {
		t.Error("the key mode sends partial_credit")
	}
}
