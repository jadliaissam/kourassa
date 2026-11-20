package questions_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

func pairs(texts ...string) []questions.PairInput {
	var out []questions.PairInput
	for i := 0; i+1 < len(texts); i += 2 {
		out = append(out, questions.PairInput{Premise: texts[i], Response: texts[i+1]})
	}
	return out
}

func choiceID(list []questions.Choice, text string) string {
	for _, c := range list {
		if c.Text == text {
			return c.ID
		}
	}
	return ""
}

func TestBuildMatching(t *testing.T) {
	in := questions.Input{Pairs: pairs("Rabat", "Maroc", " Paris ", "France", "Rome", "Italie"), Distractors: []string{" Portugal ", "", "Portugal", "Grèce"}, PartialCredit: true}
	d, k, err := questions.Build(questions.Matching, in, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Premises) != 3 || len(d.Responses) != 5 || len(k.Pairs) != 3 || !d.PartialCredit {
		t.Fatalf("data %+v key %+v", d, k)
	}
	// Premises in the author's order; responses ordered by text (no hint of the pairs).
	var texts []string
	for _, r := range d.Responses {
		texts = append(texts, r.Text)
	}
	if d.Premises[1].Text != "Paris" || strings.Join(texts, "|") != "France|Grèce|Italie|Maroc|Portugal" {
		t.Errorf("premises %+v responses %v", d.Premises, texts)
	}
	if k.Pairs[choiceID(d.Premises, "Rabat")] != choiceID(d.Responses, "Maroc") {
		t.Errorf("key %+v", k)
	}
	// The professor reads back what was written.
	back, extra := questions.AuthoredPairs(d, k)
	if len(back) != 3 || back[0] != (questions.AuthoredPair{ID: d.Premises[0].ID, Premise: "Rabat", Response: "Maroc"}) || strings.Join(extra, "|") != "Grèce|Portugal" {
		t.Errorf("authored %+v %v", back, extra)
	}
	// An update: premises sent with their id keep it, a response keeps its id by
	// its text, a new one gets a new id; an unknown premise id is refused.
	next := ids()
	up := questions.Input{Pairs: []questions.PairInput{
		{ID: d.Premises[2].ID, Premise: "Rome", Response: "Italie"},
		{ID: d.Premises[0].ID, Premise: "Rabat", Response: "Maroc"},
		{Premise: "Berlin", Response: "Allemagne"},
	}, Distractors: []string{"Portugal"}}
	d2, k2, err := questions.Build(questions.Matching, up, &d, func() string { return "n" + next() })
	if err != nil {
		t.Fatal(err)
	}
	if choiceID(d2.Premises, "Rome") != d.Premises[2].ID || choiceID(d2.Responses, "Maroc") != choiceID(d.Responses, "Maroc") ||
		choiceID(d2.Responses, "Portugal") != choiceID(d.Responses, "Portugal") || !strings.HasPrefix(choiceID(d2.Premises, "Berlin"), "n") || d2.PartialCredit {
		t.Errorf("ids not stable: %+v", d2)
	}
	if k2.Pairs[choiceID(d2.Premises, "Rome")] != choiceID(d.Responses, "Italie") {
		t.Errorf("key %+v", k2)
	}
	for name, tc := range map[string]struct {
		in   questions.Input
		want string
	}{
		"one pair":         {questions.Input{Pairs: pairs("a", "b")}, "invalid_pairs"},
		"eleven pairs":     {questions.Input{Pairs: pairs("a", "1", "b", "2", "c", "3", "d", "4", "e", "5", "f", "6", "g", "7", "h", "8", "i", "9", "j", "10", "k", "11")}, "invalid_pairs"},
		"empty premise":    {questions.Input{Pairs: pairs("a", "1", " ", "2")}, "invalid_pairs"},
		"empty response":   {questions.Input{Pairs: pairs("a", "1", "b", "")}, "invalid_pairs"},
		"two lines":        {questions.Input{Pairs: pairs("a", "1", "b\nc", "2")}, "invalid_pairs"},
		"bidi override":    {questions.Input{Pairs: pairs("a", "1", "b‮", "2")}, "invalid_pairs"},
		"too long":         {questions.Input{Pairs: pairs("a", "1", strings.Repeat("x", 301), "2")}, "invalid_pairs"},
		"same premise":     {questions.Input{Pairs: pairs("a", "1", "a", "2")}, "duplicate_pairs"},
		"same response":    {questions.Input{Pairs: pairs("a", "1", "b", " 1")}, "duplicate_pairs"},
		"unknown id":       {questions.Input{Pairs: []questions.PairInput{{ID: "x", Premise: "a", Response: "1"}, {Premise: "b", Response: "2"}}}, "invalid_pairs"},
		"distractor right": {questions.Input{Pairs: pairs("a", "1", "b", "2"), Distractors: []string{"2"}}, "invalid_distractors"},
		"six distractors":  {questions.Input{Pairs: pairs("a", "1", "b", "2"), Distractors: []string{"p", "q", "r", "s", "t", "u"}}, "invalid_distractors"},
		"long distractor":  {questions.Input{Pairs: pairs("a", "1", "b", "2"), Distractors: []string{strings.Repeat("x", 301)}}, "invalid_distractors"},
	} {
		if _, _, err := questions.Build(questions.Matching, tc.in, nil, ids()); code(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
	// A premise id of one update twice.
	if _, _, err := questions.Build(questions.Matching, questions.Input{Pairs: []questions.PairInput{
		{ID: d.Premises[0].ID, Premise: "a", Response: "1"}, {ID: d.Premises[0].ID, Premise: "b", Response: "2"}}}, &d, ids()); code(err) != "invalid_pairs" {
		t.Errorf("repeated id: %v", err)
	}
}

func TestBuildOrdering(t *testing.T) {
	items := func(texts ...string) []questions.ItemInput {
		var out []questions.ItemInput
		for _, s := range texts {
			out = append(out, questions.ItemInput{Text: s})
		}
		return out
	}
	d, k, err := questions.Build(questions.Ordering, questions.Input{Items: items("A", " B ", "C", "D"), PartialCredit: true}, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Items) != 4 || len(k.Order) != 4 || !d.PartialCredit {
		t.Fatalf("%+v %+v", d, k)
	}
	right := questions.AuthoredItems(d, k)
	var texts []string
	for _, c := range right {
		texts = append(texts, c.Text)
	}
	if strings.Join(texts, "") != "ABCD" {
		t.Errorf("authored %v", texts)
	}
	// Stored sorted by id, not in the right order (ids are random in production).
	if !slices.IsSortedFunc(d.Items, func(a, b questions.Choice) int { return strings.Compare(a.ID, b.ID) }) {
		t.Errorf("stored order: %+v", d.Items)
	}
	// An update: ids kept across a reorder.
	next := ids()
	up := []questions.ItemInput{{ID: choiceID(d.Items, "C"), Text: "C"}, {ID: choiceID(d.Items, "A"), Text: "A"}, {Text: "E"}}
	d2, k2, err := questions.Build(questions.Ordering, questions.Input{Items: up}, &d, func() string { return "n" + next() })
	if err != nil {
		t.Fatal(err)
	}
	if k2.Order[0] != choiceID(d.Items, "C") || k2.Order[1] != choiceID(d.Items, "A") || choiceID(d2.Items, "E") != "nc1" || d2.PartialCredit {
		t.Errorf("update: %+v %+v", d2, k2)
	}
	for name, tc := range map[string]struct {
		in   questions.Input
		want string
	}{
		"one":         {questions.Input{Items: items("A")}, "invalid_items"},
		"two":         {questions.Input{Items: items("A", "B")}, "invalid_items"},
		"eleven":      {questions.Input{Items: items("a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k")}, "invalid_items"},
		"empty":       {questions.Input{Items: items("A", "B", " ")}, "invalid_items"},
		"two lines":   {questions.Input{Items: items("A", "B", "C\nD")}, "invalid_items"},
		"control":     {questions.Input{Items: items("A", "B", "C\x07")}, "invalid_items"},
		"too long":    {questions.Input{Items: items("A", "B", strings.Repeat("é", 301))}, "invalid_items"},
		"same":        {questions.Input{Items: items("A", "B", " A")}, "duplicate_items"},
		"unknown id":  {questions.Input{Items: []questions.ItemInput{{ID: "x", Text: "A"}, {Text: "B"}, {Text: "C"}}}, "invalid_items"},
		"repeated id": {questions.Input{Items: []questions.ItemInput{{ID: d.Items[0].ID, Text: "A"}, {ID: d.Items[0].ID, Text: "B"}, {Text: "C"}}}, "invalid_items"},
	} {
		if _, _, err := questions.Build(questions.Ordering, tc.in, &d, ids()); code(err) != tc.want {
			t.Errorf("%s: %v, want %s", name, err, tc.want)
		}
	}
}

func TestGradeMatching(t *testing.T) {
	d := questions.Data{PartialCredit: true}
	k := questions.Key{Pairs: map[string]string{"p1": "r1", "p2": "r2", "p3": "r3", "p4": "r4"}}
	for name, tc := range map[string]struct {
		pairs   map[string]string
		partial bool
		want    float64
	}{
		"all right":                {map[string]string{"p1": "r1", "p2": "r2", "p3": "r3", "p4": "r4"}, true, 1},
		"one wrong":                {map[string]string{"p1": "r1", "p2": "r2", "p3": "r3", "p4": "r1"}, true, 0.75},
		"one left out":             {map[string]string{"p1": "r1", "p2": "r2", "p3": "r3"}, true, 0.75},
		"a response used twice":    {map[string]string{"p1": "r1", "p2": "r1", "p3": "r3", "p4": "r4"}, true, 0.75},
		"none":                     {nil, true, 0},
		"unknown ids":              {map[string]string{"x": "r1", "p1": "zz"}, true, 0},
		"all wrong":                {map[string]string{"p1": "r2", "p2": "r1", "p3": "r4", "p4": "r3"}, true, 0},
		"partial off, one wrong":   {map[string]string{"p1": "r1", "p2": "r2", "p3": "r3", "p4": "r1"}, false, 0},
		"partial off, all right":   {map[string]string{"p1": "r1", "p2": "r2", "p3": "r3", "p4": "r4"}, false, 1},
		"partial off, one missing": {map[string]string{"p1": "r1", "p2": "r2", "p3": "r3"}, false, 0},
	} {
		d.PartialCredit = tc.partial
		if got := questions.Grade(questions.Matching, d, k, questions.Answer{Pairs: tc.pairs}); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestGradeOrdering(t *testing.T) {
	d := questions.Data{PartialCredit: true}
	k := questions.Key{Order: []string{"a", "b", "c", "d", "e"}}
	for name, tc := range map[string]struct {
		order   []string
		partial bool
		want    float64
	}{
		"exact":                   {[]string{"a", "b", "c", "d", "e"}, true, 1},
		"last moved to the front": {[]string{"e", "a", "b", "c", "d"}, true, 0.75},
		"middle moved to the end": {[]string{"a", "b", "d", "e", "c"}, true, 0.5},
		"two neighbours swapped":  {[]string{"a", "c", "b", "d", "e"}, true, 0.25},
		"reversed":                {[]string{"e", "d", "c", "b", "a"}, true, 0},
		"a rotation":              {[]string{"c", "d", "e", "a", "b"}, true, 0.75},
		"not a permutation":       {[]string{"a", "b", "c", "d", "d"}, true, 0},
		"short":                   {[]string{"a", "b"}, true, 0},
		"unknown":                 {[]string{"a", "b", "c", "d", "x"}, true, 0},
		"none":                    {nil, true, 0},
		"off, exact":              {[]string{"a", "b", "c", "d", "e"}, false, 1},
		"off, nearly":             {[]string{"e", "a", "b", "c", "d"}, false, 0},
	} {
		d.PartialCredit = tc.partial
		if got := questions.Grade(questions.Ordering, d, k, questions.Answer{Order: tc.order}); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// A stored order says nothing: the key alone decides, whatever d.Items holds.
	d.Items = []questions.Choice{{ID: "e"}, {ID: "c"}, {ID: "a"}, {ID: "d"}, {ID: "b"}}
	if got := questions.Grade(questions.Ordering, d, k, questions.Answer{Order: []string{"a", "b", "c", "d", "e"}}); got != 1 {
		t.Errorf("shuffled stored order: %v", got)
	}
	// A two-item question: the single neighbouring pair is all or nothing.
	two := questions.Key{Order: []string{"a", "b"}}
	if questions.Grade(questions.Ordering, d, two, questions.Answer{Order: []string{"b", "a"}}) != 0 || questions.Grade(questions.Ordering, d, two, questions.Answer{Order: []string{"a", "b"}}) != 1 {
		t.Error("two items")
	}
}
