package surveys

// The answer engine and the form checks (unit, no database): every type,
// each refusal code, the bounds, the patterns (anchoring, size, complexity,
// linear time), numbers (exactness, steps, decimals), dates in a zone,
// choices, grids, rankings and the show and hide rules.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// compile checks a form written as JSON, as PUT …/form does.
func compile(t *testing.T, js string) *compiled {
	t.Helper()
	var f Form
	if err := json.Unmarshal([]byte(js), &f); err != nil {
		t.Fatalf("form JSON: %v", err)
	}
	cf, err := checkInput(&f, map[uuid.UUID]bool{})
	if err != nil {
		t.Fatalf("form refused: %v", err)
	}
	return cf
}

// formErr returns the refusal of a form ("" when accepted).
func formErr(js string) string {
	var f Form
	if err := json.Unmarshal([]byte(js), &f); err != nil {
		return "json: " + err.Error()
	}
	if _, err := checkInput(&f, map[uuid.UUID]bool{}); err != nil {
		return err.Error()
	}
	return ""
}

// one is a one-question form.
func oneQ(typ, settings, extra string) string {
	if settings == "" {
		settings = "{}"
	}
	return fmt.Sprintf(`{"pages":[{"questions":[{"key":"q","type":%q,"label":"Q","settings":%s%s}]}]}`, typ, settings, extra)
}

var (
	paris  = mustZone("Europe/Paris")
	testAt = time.Date(2026, 12, 9, 10, 0, 0, 0, paris) // the org's wall clock
)

func mustZone(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// run checks answers (a JSON object by key) as a submit or a draft.
func run(t *testing.T, cf *compiled, answers string, submit bool) Result {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(answers), &m); err != nil {
		t.Fatalf("answers JSON: %v", err)
	}
	return cf.Check(m, submit, testAt, paris)
}

// codes writes a result's refusals as key[/item]:code.
func codes(r Result) string {
	var out []string
	for _, e := range r.Errors {
		k := e.Key
		if e.Item != "" {
			k += "/" + e.Item
		}
		out = append(out, k+":"+e.Code)
	}
	return strings.Join(out, ",")
}

type answerCase struct {
	answer string // the JSON answer of question q
	code   string // the refusal code, "" when accepted
	stored string // when accepted: the answer as the API gives it back ("" skips)
}

func runCases(t *testing.T, name, form string, cases []answerCase) {
	t.Helper()
	cf := compile(t, form)
	for _, c := range cases {
		res := run(t, cf, `{"q":`+c.answer+`}`, true)
		want := ""
		if c.code != "" {
			want = "q:" + c.code
		}
		if got := codes(res); got != want {
			t.Errorf("%s %s: refusals %q, want %q", name, c.answer, got, want)
			continue
		}
		if c.code == "" && c.stored != "" {
			if got := string(res.Answers["q"]); got != c.stored {
				t.Errorf("%s %s: stored %s, want %s", name, c.answer, got, c.stored)
			}
		}
	}
}

func TestEngineText(t *testing.T) {
	runCases(t, "short_text", oneQ(ShortText, `{"min_length":2,"max_length":5}`, ""), []answerCase{
		{`"ab"`, "", `"ab"`},
		{`"  ab  "`, "", `"ab"`}, // trimmed by default
		{`"a"`, "too_short", ""},
		{`"abcdef"`, "too_long", ""},
		{`"a\nb"`, "not_single_line", ""},
		{`"a\tb"`, "not_single_line", ""},
		{`"a\u0001b"`, "invalid_characters", ""},
		{`5`, "not_a_string", ""},
		{`true`, "not_a_string", ""},
		{`"éèçà"`, "", `"éèçà"`}, // characters, not bytes
	})
	runCases(t, "short_text no trim", oneQ(ShortText, `{"trim":false}`, ""), []answerCase{
		{`" a "`, "", `" a "`},
	})
	runCases(t, "long_text", oneQ(LongText, `{"max_length":10}`, ""), []answerCase{
		{`"a\r\nb"`, "", `"a\nb"`}, // CR LF made LF, newlines allowed
		{`"a\tb"`, "", ""},
		{`"` + strings.Repeat("x", 11) + `"`, "too_long", ""},
	})
	// The hard cap: 10,000 characters, whatever the setting.
	runCases(t, "long_text default", oneQ(LongText, "", ""), []answerCase{
		{`"` + strings.Repeat("x", 5000) + `"`, "", ""},
		{`"` + strings.Repeat("x", 5001) + `"`, "too_long", ""},
	})
	runCases(t, "long_text cap", oneQ(LongText, `{"max_length":10000}`, ""), []answerCase{
		{`"` + strings.Repeat("ب", 10000) + `"`, "", ""},
		{`"` + strings.Repeat("ب", 10001) + `"`, "too_long", ""},
	})
	if e := formErr(oneQ(LongText, `{"max_length":10001}`, "")); !strings.Contains(e, "max_length") {
		t.Errorf("long_text max_length 10001 accepted: %q", e)
	}
	if e := formErr(oneQ(ShortText, `{"max_length":1001}`, "")); !strings.Contains(e, "max_length") {
		t.Errorf("short_text max_length 1001 accepted: %q", e)
	}
	if e := formErr(oneQ(ShortText, `{"min_length":6,"max_length":5}`, "")); !strings.Contains(e, "min_length") {
		t.Errorf("min_length above max_length accepted: %q", e)
	}
}

func TestEngineCharsets(t *testing.T) {
	runCases(t, "letters", oneQ(ShortText, `{"charset":"letters"}`, ""), []answerCase{
		{`"Jean-Luc O’Neil"`, "", ""},
		{`"محمد أمين"`, "", ""},
		{`"abc1"`, "invalid_characters", ""},
		{`"a_b"`, "invalid_characters", ""},
	})
	runCases(t, "alphanumeric", oneQ(ShortText, `{"charset":"alphanumeric"}`, ""), []answerCase{
		{`"abc 123"`, "", ""},
		{`"a@b"`, "invalid_characters", ""},
	})
	runCases(t, "digits", oneQ(ShortText, `{"charset":"digits"}`, ""), []answerCase{
		{`"0123"`, "", `"0123"`},
		{`"12 3"`, "invalid_characters", ""},
		{`"١٢٣"`, "invalid_characters", ""}, // 0-9 only
	})
	runCases(t, "no_emoji", oneQ(LongText, `{"charset":"no_emoji"}`, ""), []answerCase{
		{`"Très bien, merci !"`, "", ""},
		{`"مرحبا"`, "", ""},
		{`"super 😀"`, "invalid_characters", ""},
		{`"ok ❤"`, "invalid_characters", ""},
	})
	if e := formErr(oneQ(ShortText, `{"charset":"hex"}`, "")); !strings.Contains(e, "charset") {
		t.Errorf("unknown charset accepted: %q", e)
	}
}

func TestEnginePatterns(t *testing.T) {
	runCases(t, "pattern", oneQ(ShortText, `{"pattern":"[A-Z]{2}[0-9]{3}"}`, ""), []answerCase{
		{`"AB123"`, "", ""},
		{`"AB1234"`, "pattern_mismatch", ""}, // anchored on the whole answer
		{`"xAB123"`, "pattern_mismatch", ""},
		{`"ab123"`, "pattern_mismatch", ""},
	})
	// An alternation is anchored as a whole, not its first branch only.
	runCases(t, "alternation", oneQ(ShortText, `{"pattern":"a|b"}`, ""), []answerCase{
		{`"a"`, "", ""},
		{`"b"`, "", ""},
		{`"ab"`, "pattern_mismatch", ""},
	})
	bad := map[string]string{
		strings.Repeat("a", 201):   "at most 200 characters", // length
		`[a-z]{1000}[0-9]{1000}`:   "too complex",            // the program's size
		`(?:(?:a{100}){100}){100}`: "",                       // the parser's own repeat bound
		`(a)\1`:                    "not a valid pattern",    // backreferences are not RE2
		`(?=a)b`:                   "not a valid pattern",    // nor lookarounds
		`[`:                        "not a valid pattern",
	}
	for p, want := range bad {
		js, _ := json.Marshal(p)
		e := formErr(oneQ(ShortText, `{"pattern":`+string(js)+`}`, ""))
		if e == "" || !strings.Contains(e, "settings.pattern") || (want != "" && !strings.Contains(e, want)) {
			t.Errorf("pattern %.40q: %q, want a refusal %q", p, e, want)
		}
	}
	if e := formErr(oneQ(ShortText, `{"pattern":"`+strings.Repeat("a", 200)+`"}`, "")); e != "" {
		t.Errorf("a 200-character pattern refused: %s", e)
	}
	// The classic catastrophic-backtracking patterns run in linear time.
	for _, p := range []string{`(a+)+b`, `(a|aa)*b`, `(a*)*b`, `([a-z]+)*[0-9]`} {
		cf := compile(t, oneQ(LongText, `{"pattern":"`+p+`","max_length":10000}`, ""))
		start := time.Now()
		res := run(t, cf, `{"q":"`+strings.Repeat("a", 9999)+`!"}`, true)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("pattern %s took %v", p, d)
		}
		if codes(res) != "q:pattern_mismatch" {
			t.Errorf("pattern %s: %s", p, codes(res))
		}
	}
}

func TestEngineNumbers(t *testing.T) {
	runCases(t, "number", oneQ(Number, `{"min":0,"max":10,"step":0.5,"decimals":1}`, ""), []answerCase{
		{`2.5`, "", `2.5`},
		{`2.50`, "", `2.5`}, // trailing zeros dropped
		{`0`, "", `0`},
		{`10`, "", `10`},
		{`10.5`, "too_large", ""},
		{`-0.5`, "too_small", ""},
		{`2.25`, "too_many_decimals", ""},
		{`2.3`, "step_mismatch", ""},
		{`"3"`, "not_a_number", ""},
		{`1e1`, "not_a_number", ""}, // no exponent
		{`true`, "not_a_number", ""},
		{`1234567890123456`, "out_of_range", ""}, // beyond 15 digits
		{`1.12345678901`, "out_of_range", ""},    // beyond 10 decimals
	})
	runCases(t, "integer", oneQ(Number, `{"integer":true}`, ""), []answerCase{
		{`-7`, "", `-7`},
		{`2.0`, "", `2`},
		{`2.5`, "not_an_integer", ""},
		{`-0`, "", `0`},
		{`999999999999999`, "", `999999999999999`},
	})
	// Exact: 0.1 + 0.2 counts as 0.3 (rationals, no float error).
	runCases(t, "exact", oneQ(Number, `{"min":0.1,"step":0.1}`, ""), []answerCase{
		{`0.3`, "", `0.3`},
		{`0.35`, "step_mismatch", ""},
		{`0.05`, "too_small", ""},
	})
	for _, s := range []string{`{"min":5,"max":5}`, `{"step":0}`, `{"step":-1}`, `{"min":"1"}`, `{"decimals":11}`, `{"integer":true,"decimals":2}`, `{"pattern":"x"}`} {
		if e := formErr(oneQ(Number, s, "")); e == "" {
			t.Errorf("number settings %s accepted", s)
		}
	}
	runCases(t, "slider", oneQ(Slider, "", ""), []answerCase{
		{`50`, "", `50`},
		{`50.5`, "step_mismatch", ""},
		{`101`, "too_large", ""},
		{`-1`, "too_small", ""},
	})
	runCases(t, "rating", oneQ(Rating, "", ""), []answerCase{
		{`3`, "", `3`},
		{`5`, "", ""},
		{`0`, "out_of_range", ""},
		{`6`, "out_of_range", ""},
		{`2.5`, "not_an_integer", ""},
	})
	runCases(t, "rating 0-10", oneQ(Rating, `{"min":0,"max":10,"display":"numbers"}`, ""), []answerCase{
		{`0`, "", ""}, {`10`, "", ""}, {`11`, "out_of_range", ""},
	})
	for _, s := range []string{`{"min":2}`, `{"max":11}`, `{"max":1}`, `{"display":"bars"}`, `{"step":1}`} {
		if e := formErr(oneQ(Rating, s, "")); e == "" {
			t.Errorf("rating settings %s accepted", s)
		}
	}
}

func TestEngineAddresses(t *testing.T) {
	runCases(t, "email", oneQ(Email, "", ""), []answerCase{
		{`"amina@univ.ma"`, "", `"amina@univ.ma"`},
		{`" amina@univ.ma "`, "", `"amina@univ.ma"`},
		{`"Amina <amina@univ.ma>"`, "invalid_email", ""},
		{`"amina@univ"`, "invalid_email", ""},
		{`"amina"`, "invalid_email", ""},
		{`"` + strings.Repeat("a", 250) + `@b.ma"`, "invalid_email", ""},
		{`1`, "not_a_string", ""},
	})
	runCases(t, "url", oneQ(URL, "", ""), []answerCase{
		{`"https://example.org/a?b=c"`, "", ""},
		{`"http://x.ma"`, "", ""},
		{`"ftp://x.ma"`, "invalid_url", ""},
		{`"javascript:alert(1)"`, "invalid_url", ""},
		{`"https://"`, "invalid_url", ""},
		{`"https://a b.ma"`, "invalid_url", ""},
		{`"https://x.ma/` + strings.Repeat("a", 2048) + `"`, "invalid_url", ""},
	})
	runCases(t, "phone", oneQ(Phone, "", ""), []answerCase{
		{`"+212 6 12 34 56 78"`, "", ""},
		{`"(0522) 12-34-56"`, "", ""},
		{`"12345"`, "invalid_phone", ""},
		{`"1234567890123456"`, "invalid_phone", ""}, // 16 digits
		{`"06 12 ab 56 78"`, "invalid_phone", ""},
	})
	if e := formErr(oneQ(Email, `{"pattern":"x"}`, "")); e == "" {
		t.Error("email takes no settings")
	}
}

func TestEngineDates(t *testing.T) {
	runCases(t, "date", oneQ(Date, `{"min":"2026-01-01","max":"2026-12-31"}`, ""), []answerCase{
		{`"2026-03-15"`, "", `"2026-03-15"`},
		{`"2026-01-01"`, "", ""},
		{`"2025-12-31"`, "too_early", ""},
		{`"2027-01-01"`, "too_late", ""},
		{`"2026-02-30"`, "invalid_date", ""},
		{`"2026-3-5"`, "invalid_date", ""},
		{`"15/03/2026"`, "invalid_date", ""},
		{`20260315`, "not_a_string", ""},
	})
	runCases(t, "time", oneQ(Time, `{"min":"08:00","max":"18:00"}`, ""), []answerCase{
		{`"08:30"`, "", `"08:30"`},
		{`"8:30"`, "invalid_time", ""},
		{`"25:00"`, "invalid_time", ""},
		{`"07:59"`, "too_early", ""},
		{`"18:01"`, "too_late", ""},
	})
	// no_past and no_future read the org's wall clock (testAt, Paris).
	runCases(t, "date no_past", oneQ(Date, `{"no_past":true}`, ""), []answerCase{
		{`"2026-12-09"`, "", ""}, // today is not the past
		{`"2026-12-08"`, "in_the_past", ""},
	})
	runCases(t, "datetime no_future", oneQ(DateTime, `{"no_future":true}`, ""), []answerCase{
		{`"2026-12-09T10:00"`, "", `"2026-12-09T10:00"`},
		{`"2026-12-09T10:01"`, "in_the_future", ""},
		{`"2026-12-09 10:00"`, "invalid_datetime", ""},
	})
	for _, s := range []string{`{"no_past":true,"no_future":true}`, `{"min":"2026-02-01","max":"2026-01-01"}`, `{"min":"01/02/2026"}`} {
		if e := formErr(oneQ(Date, s, "")); e == "" {
			t.Errorf("date settings %s accepted", s)
		}
	}
	if e := formErr(oneQ(Time, `{"no_past":true}`, "")); e == "" {
		t.Error("time no_past accepted")
	}
}

const choices = `,"options":[{"value":"a","label":"A"},{"value":"b","label":"B"},{"value":"c","label":"C"},{"value":"none","label":"None","exclusive":true}]`

func TestEngineChoices(t *testing.T) {
	runCases(t, "single", oneQ(SingleChoice, "", `,"options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]`), []answerCase{
		{`"a"`, "", `"a"`},
		{`"z"`, "invalid_choice", ""},
		{`{"other":"x"}`, "invalid_choice", ""}, // no "other" offered
		{`["a"]`, "invalid_choice", ""},
		{`1`, "invalid_choice", ""},
	})
	runCases(t, "single other", oneQ(SingleChoice, `{"allow_other":true}`, `,"options":[{"value":"a","label":"A"}]`), []answerCase{
		{`{"other":"  Autre chose "}`, "", `{"other":"Autre chose"}`},
		{`{"other":""}`, "other_required", ""},
		{`{"other":"` + strings.Repeat("x", 501) + `"}`, "too_long", ""},
		{`{"other":"x","more":1}`, "invalid_choice", ""},
	})
	runCases(t, "multiple", oneQ(MultipleChoice, `{"min_count":1,"max_count":2}`, choices), []answerCase{
		{`["a"]`, "", `["a"]`},
		{`["b","a"]`, "", `["a","b"]`}, // stored in the form's order
		{`["a","b","c"]`, "too_many_choices", ""},
		{`["none"]`, "", `["none"]`},
		{`["a","none"]`, "exclusive_conflict", ""},
		{`["a","a"]`, "invalid_choice", ""},
		{`["z"]`, "invalid_choice", ""},
		{`"a"`, "invalid_choice", ""},
		{`{"values":["a"],"other":"x"}`, "invalid_choice", ""}, // no "other" offered
	})
	runCases(t, "multiple min", oneQ(MultipleChoice, `{"min_count":2,"allow_other":true}`, choices), []answerCase{
		{`["a"]`, "too_few_choices", ""},
		{`{"values":["a"],"other":"x"}`, "", `{"other":"x","values":["a"]}`}, // other counts
		{`{"values":[],"other":""}`, "other_required", ""},
	})
	for _, f := range []string{
		oneQ(SingleChoice, "", `,"options":[]`),
		oneQ(SingleChoice, "", `,"options":[{"value":"a","label":"A"},{"value":"a","label":"B"}]`),
		oneQ(SingleChoice, "", `,"options":[{"value":"a b","label":"A"}]`),
		oneQ(SingleChoice, "", `,"options":[{"value":"a","label":"A","exclusive":true}]`),
		oneQ(SingleChoice, "", `,"options":[{"value":"a","label":""}]`),
		oneQ(SingleChoice, `{"display":"grid"}`, `,"options":[{"value":"a","label":"A"}]`),
		oneQ(MultipleChoice, `{"max_count":5}`, choices),
		oneQ(ShortText, "", `,"options":[{"value":"a","label":"A"}]`),
	} {
		if e := formErr(f); e == "" {
			t.Errorf("form accepted: %s", f)
		}
	}
	// Option values default to their rank.
	cf := compile(t, oneQ(SingleChoice, "", `,"options":[{"label":"Oui"},{"label":"Non"}]`))
	if o := cf.form.Pages[0].Questions[0].Options; o[0].Value != "1" || o[1].Value != "2" {
		t.Errorf("default values: %+v", o)
	}
	runCases(t, "yes_no", oneQ(YesNo, "", ""), []answerCase{
		{`true`, "", `true`},
		{`false`, "", `false`},
		{`"yes"`, "not_a_boolean", ""},
		{`1`, "not_a_boolean", ""},
	})
}

func TestEngineGridsAndRankings(t *testing.T) {
	grid := `{"pages":[{"questions":[{"key":"q","type":"likert","label":"Q","required":true,
		"rows":[{"value":"r1","label":"R1"},{"value":"r2","label":"R2"}],
		"options":[{"value":"1","label":"1"},{"value":"2","label":"2"},{"value":"3","label":"3"}]}]}]}`
	cf := compile(t, grid)
	res := run(t, cf, `{"q":{"r1":"1","r2":"3"}}`, true)
	if codes(res) != "" || len(res.Values) != 2 || res.Values[0].Item != "r1" || res.Values[1].Choices[0] != "3" {
		t.Errorf("grid: %s %+v", codes(res), res.Values)
	}
	if got := codes(run(t, cf, `{"q":{"r1":"1"}}`, true)); got != "q:incomplete" {
		t.Errorf("incomplete grid submit: %q", got)
	}
	if got := codes(run(t, cf, `{"q":{"r1":"1"}}`, false)); got != "" {
		t.Errorf("incomplete grid draft: %q", got)
	}
	if got := codes(run(t, cf, `{"q":{"r1":"9","zz":"1"}}`, true)); got != "q/r1:invalid_choice,q/zz:invalid_choice" {
		t.Errorf("bad grid: %q", got)
	}
	if got := codes(run(t, cf, `{"q":{}}`, true)); got != "q:required" {
		t.Errorf("empty grid: %q", got)
	}
	if got := codes(run(t, cf, `{"q":["1"]}`, true)); got != "q:invalid_choice" {
		t.Errorf("grid as a list: %q", got)
	}
	if e := formErr(strings.Replace(grid, `"rows":[{"value":"r1","label":"R1"},{"value":"r2","label":"R2"}],`, "", 1)); e == "" {
		t.Error("a grid without rows accepted")
	}

	ranking := oneQ(Ranking, "", `,"options":[{"value":"a","label":"A"},{"value":"b","label":"B"},{"value":"c","label":"C"}]`)
	runCases(t, "ranking", ranking, []answerCase{
		{`["c","a","b"]`, "", `["c","a","b"]`}, // the answer's order
		{`["a","b"]`, "invalid_ranking", ""},
		{`["a","a","b"]`, "invalid_ranking", ""},
		{`["a","b","z"]`, "invalid_ranking", ""},
		{`"a"`, "invalid_ranking", ""},
	})
	if e := formErr(oneQ(Ranking, "", `,"options":[{"value":"a","label":"A"}]`)); e == "" {
		t.Error("a one-item ranking accepted")
	}
}

func TestEngineRequiredUnknownStatement(t *testing.T) {
	cf := compile(t, `{"pages":[{"questions":[
		{"key":"intro","type":"statement","label":"**Bienvenue**"},
		{"key":"name","type":"short_text","label":"Nom","required":true},
		{"key":"tags","type":"multiple_choice","label":"T","required":true,"options":[{"value":"a","label":"A"}]}]}]}`)
	for _, c := range []struct{ answers, submit, draft string }{
		{`{}`, "name:required,tags:required", ""},
		{`{"name":"   ","tags":[]}`, "name:required,tags:required", ""},
		{`{"name":null,"tags":null}`, "name:required,tags:required", ""},
		{`{"name":"A","tags":["a"],"intro":"x"}`, "intro:not_answerable", "intro:not_answerable"},
		{`{"name":"A","tags":["a"],"zzz":1}`, "zzz:unknown_question", "zzz:unknown_question"},
	} {
		if got := codes(run(t, cf, c.answers, true)); got != c.submit {
			t.Errorf("submit %s: %q, want %q", c.answers, got, c.submit)
		}
		if got := codes(run(t, cf, c.answers, false)); got != c.draft {
			t.Errorf("draft %s: %q, want %q", c.answers, got, c.draft)
		}
	}
	res := run(t, cf, `{"name":"Amina","tags":["a"]}`, true)
	if codes(res) != "" || len(res.Values) != 2 {
		t.Errorf("valid: %s %+v", codes(res), res.Values)
	}
	// Refusals come in the form's order, whatever the map's.
	cf = compile(t, `{"pages":[{"questions":[{"key":"z","type":"number","label":"Z"},{"key":"a","type":"number","label":"A"},{"key":"m","type":"number","label":"M"}]}]}`)
	if got := codes(run(t, cf, `{"m":"x","a":"x","z":"x"}`, true)); got != "z:not_a_number,a:not_a_number,m:not_a_number" {
		t.Errorf("order: %q", got)
	}
}

func TestEngineLogic(t *testing.T) {
	cf := compile(t, `{"pages":[
		{"questions":[
			{"key":"student","type":"yes_no","label":"Étudiant ?"},
			{"key":"year","type":"number","label":"Année","required":true,
			 "logic":{"action":"show","when":{"question":"student","op":"equals","value":true}}},
			{"key":"why","type":"short_text","label":"Pourquoi ?","required":true,
			 "logic":{"action":"hide","when":{"any":[{"question":"student","op":"is_empty"},{"all":[{"question":"year","op":"gte","value":3},{"question":"year","op":"lte","value":5}]}]}}}
		]},
		{"logic":{"action":"show","when":{"question":"year","op":"gt","value":1}},
		 "questions":[{"key":"master","type":"short_text","label":"Master","required":true}]}
	]}`)
	cases := []struct{ answers, want string }{
		// Not a student: year is hidden (neither required nor stored), so
		// page 2 is hidden too (an empty answer is not > 1).
		{`{"student":false,"why":"x"}`, ""},
		{`{"student":false}`, "why:required"},
		// A hidden answer is dropped, never checked: year "oops" is ignored.
		{`{"student":false,"year":"oops","why":"x"}`, ""},
		{`{"student":true}`, "year:required,why:required"},
		// year 4: why hidden (3 <= 4 <= 5), page 2 shown.
		{`{"student":true,"year":4}`, "master:required"},
		{`{"student":true,"year":4,"master":"M2"}`, ""},
		// year 1: why shown, page 2 hidden.
		{`{"student":true,"year":1,"why":"x"}`, ""},
		// Nothing given: why hidden (student is_empty), year hidden.
		{`{}`, ""},
	}
	for _, c := range cases {
		if got := codes(run(t, cf, c.answers, true)); got != c.want {
			t.Errorf("%s: %q, want %q", c.answers, got, c.want)
		}
	}
	res := run(t, cf, `{"student":false,"year":7,"why":"x","master":"M"}`, true)
	if codes(res) != "" || len(res.Values) != 2 || res.Answers["year"] != nil || res.Answers["master"] != nil {
		t.Errorf("hidden answers stored: %+v %v", res.Values, res.Answers)
	}

	// Operators on empty operands: not_equals, not_in, not_contains hold.
	ops := compile(t, `{"pages":[{"questions":[
		{"key":"c","type":"single_choice","label":"C","options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]},
		{"key":"m","type":"multiple_choice","label":"M","options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]},
		{"key":"t1","type":"short_text","label":"1","required":true,"logic":{"action":"show","when":{"question":"c","op":"not_equals","value":"a"}}},
		{"key":"t2","type":"short_text","label":"2","required":true,"logic":{"action":"show","when":{"question":"c","op":"not_in","value":["a","b"]}}},
		{"key":"t3","type":"short_text","label":"3","required":true,"logic":{"action":"show","when":{"question":"m","op":"not_contains","value":"a"}}},
		{"key":"t4","type":"short_text","label":"4","required":true,"logic":{"action":"show","when":{"question":"m","op":"contains","value":"b"}}},
		{"key":"t5","type":"short_text","label":"5","required":true,"logic":{"action":"show","when":{"question":"c","op":"in","value":["b"]}}}
	]}]}`)
	for _, c := range []struct{ answers, want string }{
		{`{}`, "t1:required,t2:required,t3:required"},
		{`{"c":"a","m":["a"]}`, ""},
		{`{"c":"b","m":["a","b"]}`, "t1:required,t4:required,t5:required"},
	} {
		if got := codes(run(t, ops, c.answers, true)); got != c.want {
			t.Errorf("ops %s: %q, want %q", c.answers, got, c.want)
		}
	}

	// Rule checks.
	q := func(rule string) string {
		return `{"pages":[{"questions":[
			{"key":"a","type":"yes_no","label":"A"},
			{"key":"n","type":"number","label":"N"},
			{"key":"b","type":"short_text","label":"B","logic":` + rule + `},
			{"key":"z","type":"short_text","label":"Z"}]}]}`
	}
	leaf := `{"question":"a","op":"equals","value":true}`
	deep := `{"action":"show","when":{"all":[{"any":[{"all":[` + leaf + `]}]}]}}`
	many := `{"action":"show","when":{"any":[` + strings.TrimSuffix(strings.Repeat(leaf+",", 21), ",") + `]}}`
	for name, rule := range map[string]string{
		"depth 4":           deep,
		"21 comparisons":    many,
		"later question":    `{"action":"show","when":{"question":"z","op":"is_empty"}}`,
		"itself":            `{"action":"show","when":{"question":"b","op":"is_empty"}}`,
		"unknown question":  `{"action":"show","when":{"question":"nope","op":"is_empty"}}`,
		"operator for type": `{"action":"show","when":{"question":"a","op":"gt","value":true}}`,
		"operand type":      `{"action":"show","when":{"question":"n","op":"gt","value":"3"}}`,
		"value on is_empty": `{"action":"show","when":{"question":"a","op":"is_empty","value":true}}`,
		"action":            `{"action":"skip","when":` + leaf + `}`,
		"mixed group":       `{"action":"show","when":{"all":[` + leaf + `],"any":[` + leaf + `]}}`,
	} {
		if e := formErr(q(rule)); !strings.Contains(e, "logic") {
			t.Errorf("rule %s accepted: %q", name, e)
		}
	}
	if e := formErr(q(`{"action":"show","when":{"all":[{"any":[` + leaf + `]}]}}`)); e != "" {
		t.Errorf("depth 3 refused: %s", e)
	}
	if e := formErr(q(`{"action":"show","when":{"any":[` + strings.TrimSuffix(strings.Repeat(leaf+",", 20), ",") + `]}}`)); e != "" {
		t.Errorf("20 comparisons refused: %s", e)
	}
	// A page's rule names questions of earlier pages only.
	if e := formErr(`{"pages":[{"logic":{"action":"show","when":{"question":"a","op":"is_empty"}},"questions":[{"key":"a","type":"yes_no","label":"A"}]}]}`); e == "" {
		t.Error("a page rule on its own question accepted")
	}
	// A choice operand must be one of the options.
	if e := formErr(`{"pages":[{"questions":[{"key":"c","type":"single_choice","label":"C","options":[{"value":"a","label":"A"}]},
		{"key":"d","type":"short_text","label":"D","logic":{"action":"show","when":{"question":"c","op":"in","value":["x"]}}}]}]}`); e == "" {
		t.Error("an unknown option in a rule accepted")
	}
}

func TestFormChecks(t *testing.T) {
	// Keys: derived from the label when empty, unique, ASCII.
	cf := compile(t, `{"pages":[{"questions":[
		{"type":"short_text","label":"Votre âge ?"},
		{"type":"short_text","label":"Votre âge ?"},
		{"type":"short_text","label":"ما اسمك؟"},
		{"type":"short_text","label":"ما عمرك؟"},
		{"key":"q_2","type":"short_text","label":"X"}]}]}`)
	var keys []string
	for _, q := range cf.questions {
		keys = append(keys, q.q.Key)
	}
	if got := strings.Join(keys, ","); got != "votre_age,votre_age_2,q,q_3,q_2" {
		t.Errorf("derived keys: %s", got)
	}
	pages := func(n int) string {
		return `{"pages":[` + strings.TrimSuffix(strings.Repeat(`{"questions":[]},`, n), ",") + `]}`
	}
	if e := formErr(pages(20)); e != "" {
		t.Errorf("20 pages refused: %s", e)
	}
	qs := func(n int) string {
		var b strings.Builder
		for i := range n {
			if i > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, `{"type":"yes_no","label":"Q%d"}`, i)
		}
		return `{"pages":[{"questions":[` + b.String() + `]}]}`
	}
	if e := formErr(qs(200)); e != "" {
		t.Errorf("200 questions refused: %s", e)
	}
	for name, f := range map[string]string{
		"no page":            `{"pages":[]}`,
		"21 pages":           pages(21),
		"201 questions":      qs(201),
		"duplicate key":      `{"pages":[{"questions":[{"key":"a","type":"yes_no","label":"A"},{"key":"a","type":"yes_no","label":"B"}]}]}`,
		"bad key":            oneQ(YesNo, "", `,"key":"1a"`),
		"type":               oneQ("signature", "", ""),
		"empty label":        `{"pages":[{"questions":[{"type":"yes_no","label":" "}]}]}`,
		"setting for type":   oneQ(YesNo, `{"min":1}`, ""),
		"statement required": oneQ(Statement, "", `,"required":true`),
		"institutional id":   oneQ(Number, "", `,"institutional_id":true`),
		"bad default":        oneQ(Number, `{"max":5}`, `,"default_value":"9"`),
		"default not number": oneQ(Number, "", `,"default_value":"x"`),
		"default on ranking": oneQ(Ranking, "", `,"default_value":"a","options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]`),
		"yes_no default":     oneQ(YesNo, "", `,"default_value":"maybe"`),
		"rows on choice":     oneQ(SingleChoice, "", `,"options":[{"value":"a","label":"A"}],"rows":[{"value":"r","label":"R"}]`),
		"101 options":        oneQ(SingleChoice, "", `,"options":[`+strings.TrimSuffix(strings.Repeat(`{"label":"x"},`, 101), ",")+`]`),
		"page title":         `{"pages":[{"title":"` + strings.Repeat("t", 201) + `","questions":[]}]}`,
		"multi-line label":   `{"pages":[{"questions":[{"type":"single_choice","label":"Q","options":[{"value":"a","label":"A\nB"}]}]}]}`,
	} {
		if e := formErr(f); e == "" {
			t.Errorf("%s accepted", name)
		}
	}
	for name, f := range map[string]string{
		"defaults": `{"pages":[{"questions":[{"type":"number","label":"N","default_value":"2.5"},{"type":"yes_no","label":"Y","default_value":"yes"},
			{"type":"single_choice","label":"C","default_value":"b","options":[{"value":"a","label":"A"},{"value":"b","label":"B"}]},
			{"type":"date","label":"D","settings":{"no_past":true},"default_value":"2020-01-01"}]}]}`,
		"institutional id": oneQ(ShortText, "", `,"institutional_id":true`),
	} {
		if e := formErr(f); e != "" {
			t.Errorf("%s refused: %s", name, e)
		}
	}
	// The 5,000 options-and-rows bound of a whole survey.
	var b strings.Builder
	for i := range 51 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"type":"single_choice","label":"Q%d","options":[%s]}`, i, strings.TrimSuffix(strings.Repeat(`{"label":"x"},`, 100), ","))
	}
	if e := formErr(`{"pages":[{"questions":[` + b.String() + `]}]}`); !strings.Contains(e, "5000") {
		t.Errorf("5,100 options: %q", e)
	}
}

// The stored form round-trips: what loadForm compiles (rules by id) is the
// form the API gave (rules by key), and its structure matches.
func TestFormRoundTrip(t *testing.T) {
	cf := compile(t, `{"pages":[{"questions":[{"key":"a","type":"yes_no","label":"A"},
		{"key":"b","type":"short_text","label":"B","logic":{"action":"show","when":{"question":"a","op":"equals","value":true}}}]}]}`)
	api := cf.api()
	if api.Pages[0].Questions[1].Logic.When.Question != "a" {
		t.Errorf("api rule: %+v", api.Pages[0].Questions[1].Logic)
	}
	// As stored: the rules name ids.
	stored := *cf.form
	stored.Pages = append([]Page(nil), cf.form.Pages...)
	stored.Pages[0].Questions = append([]Question(nil), cf.form.Pages[0].Questions...)
	stored.Pages[0].Questions[1].Logic = &Rule{Action: "show", When: cf.questions[1].rule.when}
	again, err := checkForm(&stored, false)
	if err == nil {
		err = again.checkLogic(false)
	}
	if err != nil {
		t.Fatal(err)
	}
	if structure(again) != structure(cf) {
		t.Error("structure differs after a round trip")
	}
	// A changed label keeps the structure; a changed option does not.
	again.form.Pages[0].Questions[0].Label = "A2"
	if structure(again) != structure(cf) {
		t.Error("a label changed the structure")
	}
	again.form.Pages[0].Questions[0].Required = true
	if structure(again) == structure(cf) {
		t.Error("required is not structure")
	}
}

// choiceBound (SV-T02s): one row per declared option, per grid row for a
// grid; the results' choice query is never cut.
func TestChoiceBound(t *testing.T) {
	c := compile(t, `{"pages":[{"questions":[
		{"key":"g","type":"likert","label":"G","rows":[{"value":"r1","label":"R1"},{"value":"r2","label":"R2"},{"value":"r3","label":"R3"}],
		 "options":[{"value":"1","label":"1"},{"value":"2","label":"2"}]},
		{"key":"s","type":"single_choice","label":"S","options":[{"value":"a","label":"A"},{"value":"b","label":"B"},{"value":"c","label":"C"},{"value":"d","label":"D"}]},
		{"key":"t","type":"short_text","label":"T"}]}]}`)
	if got := choiceBound(c); got != 1+3*2+4 {
		t.Errorf("choiceBound: %d", got)
	}
}
