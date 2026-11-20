package questions_test

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

func optID(d questions.Data, blank int, text string) string {
	return choiceID(d.Cloze[blank].Options, text)
}

func TestBuildCloze(t *testing.T) {
	for name, tc := range map[string]struct {
		in     string
		stored string
		kinds  string // t: typed, l: list
		back   string // as the professor reads it back; "" = same as in
		want   string // an error code
	}{
		"typed":               {in: "La capitale est {{Rabat}}.", stored: "La capitale est {{1}}.", kinds: "t"},
		"alternatives":        {in: "{{Rabat|الرباط}} et {{ Fès | Fez }}", stored: "{{1}} et {{2}}", kinds: "tt", back: "{{Rabat|الرباط}} et {{Fès|Fez}}"},
		"list":                {in: "Capitale : {{Rabat|~Fès|~Tanger}}", stored: "Capitale : {{1}}", kinds: "l", back: "Capitale : {{Rabat|~Fès|~Tanger}}"},
		"list, right last":    {in: "{{~Fès|Rabat|~Tanger}}", stored: "{{1}}", kinds: "l", back: "{{Rabat|~Fès|~Tanger}}"},
		"mixed":               {in: "{{a}} {{b|~c}} {{d|e}}", stored: "{{1}} {{2}} {{3}}", kinds: "tlt"},
		"equal answers once":  {in: "{{Épée|epee|ÉPÉE.}}", stored: "{{1}}", kinds: "t", back: "{{Épée}}"},
		"escaped braces":      {in: `Écrire \{\{x}} et {{a}}`, stored: `Écrire \{\{x}} et {{1}}`, kinds: "t"},
		"escaped backslash":   {in: `\\{{a}}`, stored: `\\{{1}}`, kinds: "t"},
		"a marker in code":    {in: "```\nx = {{2}}\n```\n{{y}}", stored: "```\nx = {{1}}\n```\n{{2}}", kinds: "tt", back: "```\nx = {{2}}\n```\n{{y}}"},
		"in a link":           {in: "[{{a}}](https://x.y)", stored: "[{{1}}](https://x.y)", kinds: "t"},
		"in an image alt":     {in: "![{{a}}](https://x.y/i.png)", stored: "![{{1}}](https://x.y/i.png)", kinds: "t"},
		"a word bag stays":    {in: "{{a}} [[b]]", stored: "{{1}} [[b]]", kinds: "t"},
		"arabic":              {in: "عاصمة المغرب {{الرِّباط|الرباط}}", stored: "عاصمة المغرب {{1}}", kinds: "t", back: "عاصمة المغرب {{الرِّباط}}"},
		"twenty blanks":       {in: strings.Repeat("{{a}} ", 20), stored: strings.TrimSpace(strings.Repeat("{{#}} ", 20)), kinds: strings.Repeat("t", 20), back: strings.Repeat("{{a}} ", 20)},
		"none":                {in: "No blank [[x]]", want: "invalid_blanks"},
		"only escaped":        {in: `\{\{x}}`, want: "invalid_blanks"},
		"twenty-one":          {in: strings.Repeat("{{a}} ", 21), want: "invalid_blanks"},
		"empty":               {in: "{{}}", want: "invalid_blanks"},
		"blank spaces":        {in: "{{   }}", want: "invalid_blanks"},
		"empty alternative":   {in: "{{a|}}", want: "invalid_blanks"},
		"unclosed":            {in: "x {{a", want: "invalid_blanks"},
		"unclosed on a line":  {in: "x {{a\nb}}", want: "invalid_blanks"},
		"a brace inside":      {in: "{{a}b}}", want: "invalid_blanks"},
		"nested":              {in: "{{a {{b}}", want: "invalid_blanks"},
		"a control character": {in: "{{a\tb}}", want: "invalid_blanks"},
		"a bidi override":     {in: "{{a‮b}}", want: "invalid_blanks"},
		"list, no wrong":      {in: "{{~a}}", want: "invalid_blanks"},
		"list, no right":      {in: "{{~a|~b}}", want: "invalid_blanks"},
		"list, two right":     {in: "{{a|b|~c}}", want: "invalid_blanks"},
		"list, empty wrong":   {in: "{{a|~}}", want: "invalid_blanks"},
		"list, twice":         {in: "{{a|~A}}", want: "invalid_blanks"},
		"list, ten wrong":     {in: "{{a|~1|~2|~3|~4|~5|~6|~7|~8|~9|~10}}", want: "invalid_blanks"},
		"list, nine wrong":    {in: "{{a|~1|~2|~3|~4|~5|~6|~7|~8|~9}}", stored: "{{1}}", kinds: "l", back: "{{a|~1|~2|~3|~4|~5|~6|~7|~8|~9}}"},
		"option too long":     {in: "{{a|~" + strings.Repeat("x", 101) + "}}", want: "invalid_blanks"},
		"option 100":          {in: "{{a|~" + strings.Repeat("x", 100) + "}}", stored: "{{1}}", kinds: "l"},
		"answer too long":     {in: "{{" + strings.Repeat("x", 201) + "}}", want: "invalid_answer"},
		"answer 200":          {in: "{{" + strings.Repeat("x", 200) + "}}", stored: "{{1}}", kinds: "t"},
		"eleven answers":      {in: "{{1|2|3|4|5|6|7|8|9|10|11}}", want: "invalid_answer"},
		"ten answers":         {in: "{{1|2|3|4|5|6|7|8|9|10}}", stored: "{{1}}", kinds: "t"},
		"an answer of marks":  {in: "{{..|a}}", want: "invalid_answer"},
	} {
		t.Run(name, func(t *testing.T) {
			stored, d, k, err := questions.BuildCloze(tc.in, true, nil, ids())
			if tc.want != "" {
				if code(err) != tc.want {
					t.Fatalf("want %s, got %v", tc.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := tc.stored
			if name == "twenty blanks" {
				want = ""
				for i := 1; i <= 20; i++ {
					want += "{{" + strconv.Itoa(i) + "}} "
				}
				_ = want
			}
			if stored != want {
				t.Errorf("stored %q, want %q", stored, want)
			}
			var kinds string
			for _, b := range d.Cloze {
				kinds += map[string]string{questions.ClozeText: "t", questions.ClozeList: "l"}[b.Kind]
			}
			if kinds != tc.kinds || len(k.Cloze) != len(d.Cloze) || !d.PartialCredit {
				t.Errorf("kinds %q data %+v key %+v", kinds, d, k)
			}
			back := tc.back
			if back == "" {
				back = tc.in
			}
			got, blanks := questions.AuthoredCloze(stored, d, k)
			if got != back || len(blanks) != len(d.Cloze) {
				t.Errorf("authored %q (%d blanks), want %q", got, len(blanks), back)
			}
			// What is read back builds the same question.
			stored2, d2, k2, err := questions.BuildCloze(got, true, &d, ids())
			if err != nil || stored2 != stored || len(d2.Cloze) != len(d.Cloze) || len(k2.Cloze) != len(k.Cloze) {
				t.Errorf("round trip: %v %q", err, stored2)
			}
		})
	}
}

func TestBuildClozeStoredShape(t *testing.T) {
	stored, d, k, err := questions.BuildCloze("{{Rabat|الرباط}} / {{Rabat|~Fès|~Tanger}}", true, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	if stored != "{{1}} / {{2}}" || len(d.Cloze) != 2 || d.Cloze[0].Kind != "text" || len(d.Cloze[0].Options) != 0 {
		t.Fatalf("stored %q data %+v", stored, d)
	}
	// Options ordered by text (an order that says nothing), the key names the right id.
	o := d.Cloze[1].Options
	if len(o) != 3 || o[0].Text != "Fès" || o[1].Text != "Rabat" || o[2].Text != "Tanger" {
		t.Fatalf("options %+v", o)
	}
	if k.Cloze[0].Accepted[1] != "الرباط" || k.Cloze[0].Correct != "" || k.Cloze[1].Correct != optID(d, 1, "Rabat") || len(k.Cloze[1].Accepted) != 0 {
		t.Errorf("key %+v", k)
	}
	// An id is never in the student's part of the data besides the options'.
	back, blanks := questions.AuthoredCloze(stored, d, k)
	if back != "{{Rabat|الرباط}} / {{Rabat|~Fès|~Tanger}}" || len(blanks[1].Options) != 3 || !blanks[1].Options[0].Correct || blanks[1].Options[0].Text != "Rabat" || blanks[0].Accepted[0] != "Rabat" {
		t.Errorf("authored %q %+v", back, blanks)
	}
	// The same text in two lists is two copies, one id each.
	_, d3, _, _ := questions.BuildCloze("{{a|~b}} {{a|~b}}", false, nil, ids())
	if optID(d3, 0, "a") == optID(d3, 1, "a") {
		t.Error("an option id is shared by two blanks")
	}
}

func TestBuildClozeIDsStable(t *testing.T) {
	_, d, k, _ := questions.BuildCloze("{{Rabat|~Fès|~Tanger}} et {{x|~Fès}}", true, nil, ids())
	next := ids()
	// Reorder the blanks, drop an option, add one: the ids of the options still
	// there are kept (one id per copy), the new one gets a new id.
	_, d2, k2, err := questions.BuildCloze("{{x|~Fès}} puis {{Rabat|~Tanger|~Meknès}}", true, &d, func() string { return "n" + next() })
	if err != nil {
		t.Fatal(err)
	}
	if optID(d2, 1, "Rabat") != optID(d, 0, "Rabat") || optID(d2, 1, "Tanger") != optID(d, 0, "Tanger") || optID(d2, 0, "x") != optID(d, 1, "x") {
		t.Errorf("ids not stable: %+v vs %+v", d2, d)
	}
	if !strings.HasPrefix(optID(d2, 1, "Meknès"), "n") {
		t.Errorf("a new option has no new id: %+v", d2)
	}
	// "Fès" was in both lists: each copy served once.
	if optID(d2, 0, "Fès") == optID(d2, 1, "Fès") || optID(d2, 0, "Fès") == "" {
		t.Errorf("a copy served twice: %+v", d2)
	}
	if k2.Cloze[1].Correct != optID(d2, 1, "Rabat") || k.Cloze[0].Correct != optID(d, 0, "Rabat") {
		t.Errorf("key %+v", k2)
	}
}

func TestGradeCloze(t *testing.T) {
	_, d, k, err := questions.BuildCloze("{{Rabat|الرباط}} {{Fès|~Tanger|~Oujda}} {{Épée}}", true, nil, ids())
	if err != nil {
		t.Fatal(err)
	}
	right, wrong := optID(d, 1, "Fès"), optID(d, 1, "Tanger")
	nop := d
	nop.PartialCredit = false
	for name, tc := range map[string]struct {
		d    questions.Data
		a    []string
		want float64
	}{
		"all":                       {d, []string{"Rabat", right, "epee"}, 1},
		"all, alternative":          {d, []string{"الرباط", right, "Épée"}, 1},
		"arabic with diacritics":    {d, []string{"الرِّبَاط", right, "épée"}, 1},
		"one wrong list":            {d, []string{"Rabat", wrong, "epee"}, 2.0 / 3},
		"a list left empty":         {d, []string{"Rabat", "", "epee"}, 2.0 / 3},
		"some":                      {d, []string{"Rabat", "", ""}, 1.0 / 3},
		"none":                      {d, []string{"Fès", wrong, "x"}, 0},
		"empty":                     {d, []string{"", "", ""}, 0},
		"a list id in typed blanks": {d, []string{right, right, right}, 1.0 / 3},
		"typed text as list":        {d, []string{"Rabat", "Fès", "epee"}, 2.0 / 3},
		"short answer":              {d, []string{"Rabat"}, 1.0 / 3},
		"a long answer":             {d, []string{"Rabat", right, "epee", "x"}, 1},
		"partial credit off, all":   {nop, []string{"Rabat", right, "epee"}, 1},
		"partial credit off, two":   {nop, []string{"Rabat", wrong, "epee"}, 0},
		"partial credit off, none":  {nop, nil, 0},
		"trailing punctuation":      {d, []string{" rabat. ", right, "EPEE"}, 1},
	} {
		got := questions.Grade(questions.Cloze, tc.d, k, questions.Answer{Cloze: tc.a})
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
	// An option id of another blank is wrong.
	_, d2, k2, _ := questions.BuildCloze("{{a|~b}} {{c|~d}}", true, nil, ids())
	if got := questions.Grade(questions.Cloze, d2, k2, questions.Answer{Cloze: []string{optID(d2, 1, "c"), optID(d2, 0, "a")}}); got != 0 {
		t.Errorf("ids of the other blank: %v", got)
	}
	if got := questions.Grade(questions.Cloze, questions.Data{}, questions.Key{}, questions.Answer{Cloze: []string{"a"}}); got != 0 {
		t.Errorf("no blanks: %v", got)
	}
}

func TestClozeKindListed(t *testing.T) {
	if !strings.Contains(strings.Join(questions.Kinds, ","), "cloze") {
		t.Fatal("cloze is not a kind")
	}
	// Build itself refuses the kind (it goes through BuildCloze, as the word bag does).
	if _, _, err := questions.Build(questions.Cloze, questions.Input{}, nil, ids()); code(err) != "invalid_kind" {
		t.Errorf("%v", err)
	}
}
