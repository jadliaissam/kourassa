package questions_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

func bagID(d questions.Data, text string, nth int) string {
	for _, w := range d.Words {
		if w.Text == text {
			if nth == 0 {
				return w.ID
			}
			nth--
		}
	}
	return ""
}

func TestBuildWordBag(t *testing.T) {
	authored := "Le tri [[fusion]] est en O(n [[ log ]] n) ; le tri [[rapide]] aussi, en moyenne."
	stored, d, k, err := questions.BuildWordBag(authored, []string{" bulles ", "", "tas", "bulles"}, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	if stored != "Le tri [[1]] est en O(n [[2]] n) ; le tri [[3]] aussi, en moyenne." || d.Blanks != 3 || len(d.Words) != 5 || len(k.Blanks) != 3 {
		t.Fatalf("stored %q, data %+v, key %+v", stored, d, k)
	}
	// The stored prompt and the bag's order say nothing of the answers.
	var texts []string
	for _, w := range d.Words {
		texts = append(texts, w.Text)
	}
	if strings.Join(texts, "|") != "bulles|fusion|log|rapide|tas" || strings.Contains(stored, "fusion") {
		t.Errorf("bag order %v, stored %q", texts, stored)
	}
	if k.Blanks[0] != bagID(d, "fusion", 0) || k.Blanks[1] != bagID(d, "log", 0) || k.Blanks[2] != bagID(d, "rapide", 0) {
		t.Errorf("key %+v for %+v", k, d)
	}
	// Nor do the IDs: they follow the bag's order, not the blanks' (with
	// time-ordered IDs given to the right words first, sorting the bag by ID
	// would give the key).
	for i, w := range d.Words {
		if want := "c" + strconv.Itoa(i+1); w.ID != want {
			t.Errorf("word %q has id %s, want %s (ids in the bag's order)", w.Text, w.ID, want)
		}
	}
	// The professor reads back what was written.
	back, distractors := questions.Authored(stored, d, k)
	if back != "Le tri [[fusion]] est en O(n [[log]] n) ; le tri [[rapide]] aussi, en moyenne." || strings.Join(distractors, "|") != "bulles|tas" {
		t.Errorf("authored %q, distractors %v", back, distractors)
	}
	// An update: the words kept keep their IDs wherever their blanks go; a
	// new word gets a new ID.
	next := ids()
	_, d2, k2, err := questions.BuildWordBag("Le tri [[rapide]] puis le tri [[fusion]] et le tri par [[insertion]].", []string{"tas"}, &d, func() string { return "new-" + next() })
	if err != nil {
		t.Fatal(err)
	}
	if bagID(d2, "fusion", 0) != bagID(d, "fusion", 0) || bagID(d2, "tas", 0) != bagID(d, "tas", 0) || k2.Blanks[0] != bagID(d, "rapide", 0) ||
		k2.Blanks[2] != "new-c1" || bagID(d2, "bulles", 0) != "" || len(d2.Words) != 4 {
		t.Errorf("update: %+v %+v", d2, k2)
	}
	// The same word in two blanks: two tiles, two IDs.
	_, twice, kt, err := questions.BuildWordBag("[[a]] puis [[b]] puis [[a]]", nil, nil, ids())
	if err != nil || len(twice.Words) != 3 || kt.Blanks[0] == kt.Blanks[2] || bagID(twice, "a", 1) == "" {
		t.Errorf("a word twice: %+v %+v %v", twice, kt, err)
	}
	many := strings.Repeat("[[x]] ", 21)
	lots := make([]string, 21)
	for i := range lots {
		lots[i] = "d" + string(rune('a'+i))
	}
	for name, tc := range map[string]struct {
		prompt      string
		distractors []string
		want        string
	}{
		"no blank":                {"Le tri fusion.", nil, "invalid_blanks"},
		"an empty blank":          {"Le tri [[ ]].", nil, "invalid_blanks"},
		"a long word":             {"[[" + strings.Repeat("é", 61) + "]]", nil, "invalid_blanks"},
		"too many blanks":         {many, nil, "invalid_blanks"},
		"a long distractor":       {"[[a]]", []string{strings.Repeat("x", 61)}, "invalid_distractors"},
		"a bracket":               {"[[a]]", []string{"b]"}, "invalid_distractors"},
		"a right word as a wrong": {"[[a]] [[b]]", []string{"b"}, "invalid_distractors"},
		"too many distractors":    {"[[a]]", lots, "invalid_distractors"},
	} {
		if _, _, _, err := questions.BuildWordBag(tc.prompt, tc.distractors, nil, ids()); code(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
}

// TestGradeWordBag is M3-T03's acceptance check: one share per blank holding
// its word.
func TestGradeWordBag(t *testing.T) {
	_, d, k, err := questions.BuildWordBag("[[a]] [[b]] [[a]] [[c]]", []string{"x", "y"}, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	a0, a1, b, c, x := k.Blanks[0], k.Blanks[2], k.Blanks[1], k.Blanks[3], bagID(d, "x", 0)
	for name, tc := range map[string]struct {
		blanks []string
		want   float64
	}{
		"all right":                         {[]string{a0, b, a1, c}, 1},
		"the twin tiles swapped":            {[]string{a1, b, a0, c}, 1},
		"one wrong":                         {[]string{a0, x, a1, c}, 0.75},
		"two swapped":                       {[]string{b, a0, a1, c}, 0.5},
		"one empty":                         {[]string{a0, "", a1, c}, 0.75},
		"a short answer":                    {[]string{a0, b}, 0.5},
		"a long answer":                     {[]string{a0, b, a1, c, x, x}, 1},
		"nothing":                           {nil, 0},
		"all empty":                         {[]string{"", "", "", ""}, 0},
		"only distractors":                  {[]string{x, x, x, x}, 0},
		"a tile used twice counts once":     {[]string{a0, b, a0, c}, 0.75},
		"one tile everywhere":               {[]string{a0, a0, a0, a0}, 0.25},
		"an unknown word":                   {[]string{"zz", b, a1, c}, 0.75},
		"an unknown word, then its real id": {[]string{"zz", "zz", a0, c}, 0.5},
	} {
		if got := questions.Grade(questions.WordBag, d, k, questions.Answer{Blanks: tc.blanks}); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// The bag's order (the stored one, or a student's shuffle) changes nothing.
	shuffled := questions.Data{Blanks: d.Blanks, Words: append([]questions.Choice{}, d.Words...)}
	for i, j := 0, len(shuffled.Words)-1; i < j; i, j = i+1, j-1 {
		shuffled.Words[i], shuffled.Words[j] = shuffled.Words[j], shuffled.Words[i]
	}
	if got := questions.Grade(questions.WordBag, shuffled, k, questions.Answer{Blanks: []string{a0, b, a1, c}}); got != 1 {
		t.Errorf("shuffled bag: %v", got)
	}
	if got := questions.Grade(questions.WordBag, questions.Data{}, questions.Key{}, questions.Answer{Blanks: []string{a0}}); got != 0 {
		t.Errorf("no key: %v", got)
	}
}
