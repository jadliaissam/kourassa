package questions_test

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

func code(err error) string {
	var e *httpx.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

func ids() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("c%d", n) }
}

func ptr[T any](v T) *T { return &v }

func TestBuildChoices(t *testing.T) {
	in := questions.Input{Choices: []questions.ChoiceInput{{Text: " O(n) "}, {Text: "O(n log n)", Correct: true}, {Text: "O(n²)"}}, PartialCredit: true}
	d, k, err := questions.Build(questions.Single, in, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Choices) != 3 || d.Choices[0] != (questions.Choice{ID: "c1", Text: "O(n)"}) || d.PartialCredit || len(k.Correct) != 1 || k.Correct[0] != "c2" {
		t.Fatalf("single: %+v %+v", d, k)
	}
	// An update: the choices reordered and reworded keep their IDs, a new
	// one gets a fresh ID, and the key follows the IDs.
	next := ids()
	upd := questions.Input{Choices: []questions.ChoiceInput{{ID: "c3", Text: "quadratique"}, {Text: "constante"}, {ID: "c2", Text: "O(n log n)", Correct: true}}}
	d2, k2, err := questions.Build(questions.Single, upd, &d, func() string { return "new-" + next() })
	if err != nil {
		t.Fatal(err)
	}
	if d2.Choices[0].ID != "c3" || d2.Choices[1].ID != "new-c1" || d2.Choices[2].ID != "c2" || k2.Correct[0] != "c2" {
		t.Fatalf("update: %+v %+v", d2, k2)
	}
	two := func(a, b questions.ChoiceInput) questions.Input {
		return questions.Input{Choices: []questions.ChoiceInput{a, b}}
	}
	for name, tc := range map[string]struct {
		kind string
		in   questions.Input
		prev *questions.Data
		want string
	}{
		"one choice":         {questions.Single, questions.Input{Choices: []questions.ChoiceInput{{Text: "a", Correct: true}}}, nil, "invalid_choices"},
		"eleven choices":     {questions.Multiple, questions.Input{Choices: make([]questions.ChoiceInput, 11)}, nil, "invalid_choices"},
		"empty text":         {questions.Single, two(questions.ChoiceInput{Text: " ", Correct: true}, questions.ChoiceInput{Text: "b"}), nil, "invalid_choices"},
		"long text":          {questions.Single, two(questions.ChoiceInput{Text: strings.Repeat("é", 501), Correct: true}, questions.ChoiceInput{Text: "b"}), nil, "invalid_choices"},
		"a bidi override":    {questions.Single, two(questions.ChoiceInput{Text: "a\u202eb", Correct: true}, questions.ChoiceInput{Text: "b"}), nil, "invalid_choices"},
		"two lines":          {questions.Single, two(questions.ChoiceInput{Text: "a\nb", Correct: true}, questions.ChoiceInput{Text: "b"}), nil, "invalid_choices"},
		"same text":          {questions.Single, two(questions.ChoiceInput{Text: "a", Correct: true}, questions.ChoiceInput{Text: " a "}), nil, "duplicate_choices"},
		"single, none right": {questions.Single, two(questions.ChoiceInput{Text: "a"}, questions.ChoiceInput{Text: "b"}), nil, "invalid_answer"},
		"single, two right":  {questions.Single, two(questions.ChoiceInput{Text: "a", Correct: true}, questions.ChoiceInput{Text: "b", Correct: true}), nil, "invalid_answer"},
		"multiple, none":     {questions.Multiple, two(questions.ChoiceInput{Text: "a"}, questions.ChoiceInput{Text: "b"}), nil, "invalid_answer"},
		"an id on a create":  {questions.Single, two(questions.ChoiceInput{ID: "mine", Text: "a", Correct: true}, questions.ChoiceInput{Text: "b"}), nil, "invalid_choices"},
		"an unknown id":      {questions.Single, two(questions.ChoiceInput{ID: "mine", Text: "a", Correct: true}, questions.ChoiceInput{Text: "b"}), &d, "invalid_choices"},
		"an id twice":        {questions.Single, two(questions.ChoiceInput{ID: "c1", Text: "a", Correct: true}, questions.ChoiceInput{ID: "c1", Text: "b"}), &d, "invalid_choices"},
		"true/false, unset":  {questions.TrueFalse, questions.Input{}, nil, "invalid_answer"},
		"an unknown kind":    {"matching", questions.Input{}, nil, "invalid_kind"},
		"word bag, by Build": {questions.WordBag, questions.Input{}, nil, "invalid_kind"},
	} {
		if _, _, err := questions.Build(tc.kind, tc.in, tc.prev, ids()); code(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
	// Multiple keeps partial credit; true/false stores its value only.
	in.Choices[0].Correct = true
	if d, k, err := questions.Build(questions.Multiple, in, nil, ids()); err != nil || !d.PartialCredit || len(k.Correct) != 2 {
		t.Errorf("multiple: %+v %+v %v", d, k, err)
	}
	if d, k, err := questions.Build(questions.TrueFalse, questions.Input{Value: ptr(false), Choices: in.Choices}, nil, ids()); err != nil || len(d.Choices) != 0 || k.Value == nil || *k.Value {
		t.Errorf("true/false: %+v %+v %v", d, k, err)
	}
}

// TestGradeByID is the task's acceptance check: grading names choices by ID,
// so the order of the choices (the stored one, or a student's shuffle) and
// the order of the picks change nothing.
func TestGradeByID(t *testing.T) {
	d := questions.Data{Choices: []questions.Choice{{ID: "a", Text: "A"}, {ID: "b", Text: "B"}, {ID: "c", Text: "C"}, {ID: "d", Text: "D"}}}
	shuffled := questions.Data{Choices: []questions.Choice{d.Choices[3], d.Choices[1], d.Choices[0], d.Choices[2]}}
	single := questions.Key{Correct: []string{"c"}}
	multi := questions.Key{Correct: []string{"a", "c"}}
	partial := func(x questions.Data) questions.Data { x.PartialCredit = true; return x }
	for name, tc := range map[string]struct {
		kind string
		d    questions.Data
		k    questions.Key
		a    questions.Answer
		want float64
	}{
		"single right":                     {questions.Single, d, single, questions.Answer{Choices: []string{"c"}}, 1},
		"single right, shuffled":           {questions.Single, shuffled, single, questions.Answer{Choices: []string{"c"}}, 1},
		"single wrong":                     {questions.Single, d, single, questions.Answer{Choices: []string{"a"}}, 0},
		"single, the first of the shuffle": {questions.Single, shuffled, single, questions.Answer{Choices: []string{"d"}}, 0},
		"single, two picks":                {questions.Single, d, single, questions.Answer{Choices: []string{"c", "a"}}, 0},
		"single, none":                     {questions.Single, d, single, questions.Answer{}, 0},
		"multiple exact":                   {questions.Multiple, d, multi, questions.Answer{Choices: []string{"c", "a"}}, 1},
		"multiple exact, shuffled":         {questions.Multiple, shuffled, multi, questions.Answer{Choices: []string{"a", "c"}}, 1},
		"multiple, a pick twice":           {questions.Multiple, d, multi, questions.Answer{Choices: []string{"a", "a", "c"}}, 1},
		"multiple, one missing":            {questions.Multiple, d, multi, questions.Answer{Choices: []string{"a"}}, 0},
		"multiple, one extra":              {questions.Multiple, d, multi, questions.Answer{Choices: []string{"a", "c", "d"}}, 0},
		"partial, one of two":              {questions.Multiple, partial(d), multi, questions.Answer{Choices: []string{"a"}}, 0.5},
		"partial, right and wrong":         {questions.Multiple, partial(d), multi, questions.Answer{Choices: []string{"a", "c", "d"}}, 0.5},
		"partial, everything ticked":       {questions.Multiple, partial(d), multi, questions.Answer{Choices: []string{"a", "b", "c", "d"}}, 0},
		"partial, only wrong":              {questions.Multiple, partial(d), multi, questions.Answer{Choices: []string{"b", "d"}}, 0},
		"partial, an unknown pick":         {questions.Multiple, partial(d), multi, questions.Answer{Choices: []string{"a", "c", "zz"}}, 0.5},
		"partial, all right, all ticked":   {questions.Multiple, partial(d), questions.Key{Correct: []string{"a", "b", "c", "d"}}, questions.Answer{Choices: []string{"a", "b", "c", "d"}}, 1},
		"partial, none":                    {questions.Multiple, partial(d), multi, questions.Answer{}, 0},
		"true right":                       {questions.TrueFalse, questions.Data{}, questions.Key{Value: ptr(true)}, questions.Answer{Value: ptr(true)}, 1},
		"false right":                      {questions.TrueFalse, questions.Data{}, questions.Key{Value: ptr(false)}, questions.Answer{Value: ptr(false)}, 1},
		"true/false wrong":                 {questions.TrueFalse, questions.Data{}, questions.Key{Value: ptr(false)}, questions.Answer{Value: ptr(true)}, 0},
		"true/false unanswered":            {questions.TrueFalse, questions.Data{}, questions.Key{Value: ptr(false)}, questions.Answer{}, 0},
		"an unknown kind":                  {"essay", d, single, questions.Answer{Choices: []string{"c"}}, 0},
	} {
		if got := questions.Grade(tc.kind, tc.d, tc.k, tc.a); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestPromptTagsPoints(t *testing.T) {
	if p, err := questions.Prompt("Quelle est la complexité ?\r\n\r\n```go\nx\n```\r\n  "); err != nil || p != "Quelle est la complexité ?\n\n```go\nx\n```" {
		t.Errorf("prompt: %q %v", p, err)
	}
	for _, bad := range []string{"", " \n ", strings.Repeat("ض", questions.MaxPrompt+1), "a\x00b"} {
		if _, err := questions.Prompt(bad); code(err) != "invalid_prompt" {
			t.Errorf("prompt %.10q: %v", bad, err)
		}
	}
	tags, err := questions.Tags([]string{" Tris ", "tris", "", "الفصل  الأول", "Chapitre 2"})
	if err != nil || strings.Join(tags, "|") != "Tris|الفصل الأول|Chapitre 2" {
		t.Errorf("tags: %q %v", tags, err)
	}
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprint("t", i)
	}
	for name, in := range map[string][]string{"long": {strings.Repeat("x", 41)}, "comma": {"a,b"}, "many": many, "control": {"a\x00b"}, "arabic comma": {"أ،ب"}, "bidi override": {"a\u202eb"}} {
		if _, err := questions.Tags(in); code(err) != "invalid_tags" {
			t.Errorf("tags %s: %v", name, err)
		}
	}
	for in, want := range map[float64]int64{1: 100, 0.5: 50, 2.25: 225, 100: 10000, 0.01: 1} {
		if got, err := questions.Points(&in); err != nil || got != want {
			t.Errorf("points %v: %d %v", in, got, err)
		}
	}
	if got, err := questions.Points(nil); err != nil || got != 100 {
		t.Errorf("default points: %d %v", got, err)
	}
	for _, in := range []float64{0, -1, 100.01, 0.005, 1.234, math.NaN(), math.Inf(1)} {
		if _, err := questions.Points(&in); code(err) != "invalid_points" {
			t.Errorf("points %v: %v", in, err)
		}
	}
}

// TestBuildManual (M5-T01a): an essay's word limit, a code question's
// language, the grading notes of both (the key's); never auto-graded.
func TestBuildManual(t *testing.T) {
	d, k, err := questions.Build(questions.Essay, questions.Input{MaxWords: ptr(300), Guidance: " Plan, arguments,\r\nconclusion. "}, nil, ids())
	if err != nil || d.MaxWords != 300 || d.Language != "" || k.Guidance != "Plan, arguments,\nconclusion." || len(k.Correct) != 0 {
		t.Fatalf("essay: %+v %+v %v", d, k, err)
	}
	d, k, err = questions.Build(questions.Essay, questions.Input{}, nil, ids())
	if err != nil || d.MaxWords != 0 || k.Guidance != "" {
		t.Fatalf("an essay without limit or notes: %+v %+v %v", d, k, err)
	}
	d, _, err = questions.Build(questions.Code, questions.Input{Language: "python", MaxWords: ptr(0)}, nil, ids())
	if err != nil || d.Language != "python" || d.MaxWords != 0 {
		t.Fatalf("code: %+v %v", d, err)
	}
	for name, tc := range map[string]struct {
		kind string
		in   questions.Input
		code string
	}{
		"negative limit":      {questions.Essay, questions.Input{MaxWords: ptr(-1)}, "invalid_max_words"},
		"limit too high":      {questions.Essay, questions.Input{MaxWords: ptr(questions.MaxWords + 1)}, "invalid_max_words"},
		"an essay's language": {questions.Essay, questions.Input{Language: "python"}, "invalid_language"},
		"no language":         {questions.Code, questions.Input{}, "invalid_language"},
		"unknown language":    {questions.Code, questions.Input{Language: "brainfuck"}, "invalid_language"},
		"code with a limit":   {questions.Code, questions.Input{Language: "c", MaxWords: ptr(10)}, "invalid_max_words"},
		"long notes":          {questions.Essay, questions.Input{Guidance: strings.Repeat("é", questions.MaxGuidance+1)}, "invalid_guidance"},
		"control character":   {questions.Code, questions.Input{Language: "c", Guidance: "a\x00b"}, "invalid_guidance"},
	} {
		if _, _, err := questions.Build(tc.kind, tc.in, nil, ids()); code(err) != tc.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !questions.Manual(questions.Essay) || !questions.Manual(questions.Code) || questions.Manual(questions.ShortText) {
		t.Error("Manual")
	}
	if g := questions.Grade(questions.Essay, questions.Data{}, questions.Key{}, questions.Answer{Text: "réponse"}); g != 0 {
		t.Errorf("an essay is not auto-graded: %v", g)
	}
}
