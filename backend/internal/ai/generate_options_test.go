package ai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// seedBankQuestion adds a question to a course's bank (the owner pool).
func seedBankQuestion(t *testing.T, f fixture, owner, course uuid.UUID, prompt string, retired bool) uuid.UUID {
	t.Helper()
	id := db.NewID()
	retiredAt := "NULL"
	if retired {
		retiredAt = "now()"
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, retired_at)
		VALUES ($1, $2, $3, 'single', $4, '{"choices":[{"id":"a","text":"Choix un"},{"id":"b","text":"Choix deux"}]}', '{"correct":["a"]}', `+retiredAt+`)`,
		id, course, owner, prompt); err != nil {
		t.Fatal(err)
	}
	return id
}

func startGen(t *testing.T, f fixture, c *http.Cookie, course uuid.UUID, body string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generate", body, c)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("generate: %d %s", rec.Code, rec.Body)
	}
	var x struct{ ID uuid.UUID }
	_ = json.Unmarshal(rec.Body.Bytes(), &x)
	return x.ID
}

func listGens(t *testing.T, f fixture, c *http.Cookie, course uuid.UUID) []Generation {
	t.Helper()
	rec := f.do("GET", "/app/courses/"+course.String()+"/ai/generations", "", c)
	var out struct{ Generations []Generation }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("generations: %d %s", rec.Code, rec.Body)
	}
	return out.Generations
}

func mustContain(t *testing.T, body string, wants ...string) {
	t.Helper()
	esc := strings.NewReplacer("<", "\\u003c", ">", "\\u003e", `"`, `\"`, "\n", `\n`)
	for _, w := range wants {
		if !strings.Contains(body, w) && !strings.Contains(body, esc.Replace(w)) {
			t.Errorf("prompt lacks %q", w)
		}
	}
}

// optionsAnswer: a valid single with a long cited passage, the bank's
// "Quelle structure est FIFO ?" written differently (a duplicate), a
// true_false, the same true_false again (a duplicate of the run), an invalid
// single, a numeric, and a second single (over its count).
func optionsAnswer() string {
	long := strings.Repeat("é", 600)
	return `{"questions":[` +
		`{"kind":"single","prompt":"Quel est le **LIFO** ?","choices":[{"text":"Pile","correct":true},{"text":"File","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":"` + long + `"},` +
		`{"kind":"single","prompt":"  QUELLE   structure est fifo ?","choices":[{"text":"File","correct":true},{"text":"Pile","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null},` +
		`{"kind":"true_false","prompt":"Une pile est LIFO.","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":"Une pile suit LIFO."},` +
		`{"kind":"true_false","prompt":"UNE PILE EST LIFO.","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":null},` +
		`{"kind":"single","prompt":"Sans bonne réponse","choices":[{"text":"A","correct":false},{"text":"B","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null},` +
		`{"kind":"numeric","prompt":"log2(1024) ?","choices":[],"value":null,"number":10,"tolerance":0,"accepted":[],"source_quote":null},` +
		`{"kind":"single","prompt":"Une autre question à choix ?","choices":[{"text":"Oui","correct":true},{"text":"Non","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null}` +
		`]}`
}

func TestGenerateOptions(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: optionsAnswer(), TokensIn: 100, TokensOut: 50})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, pages, _ := seedCourse(t, f, w.A)
	prof := w.A.Professor.ID
	bankQ := seedBankQuestion(t, f, prof, course, "Quelle structure est FIFO ?", false)
	seedBankQuestion(t, f, prof, course, "Prompt actif deux", false)
	seedBankQuestion(t, f, prof, course, "Prompt retiré seulement", true)
	// A question of another course of the same professor, for the refusal below.
	otherCourse, _, _ := seedCourse(t, f, w.A)
	seedBankQuestion(t, f, prof, otherCourse, "Autre cours", false)
	ids, _ := json.Marshal(pages)
	body := `{"provider":"openai","topic":"Piles","text":"un deux  trois\nquatre","item_ids":` + string(ids) + `,"example_ids":["` + bankQ.String() + `"],` +
		`"counts":{"single":1,"true_false":1,"numeric":1},"level":"advanced","language":"fr","tags":["Chapitre 1","ia","tris","Tris"],` +
		`"explain":true,"cite_source":true,"avoid_duplicates":true}`
	id := startGen(t, f, w.ProfA, course, body)

	// Queued: the stage says so, the options are listed.
	g := listGens(t, f, w.ProfA, course)[0]
	if g.Stage != "queued" || g.Status != "queued" || g.Level != "advanced" || !g.HasText || !g.Explain || !g.CiteSource || !g.AvoidDuplicates ||
		strings.Join(g.Tags, "|") != "Chapitre 1|tris" || g.Counts == nil || (*g.Counts)["single"] != 1 || g.Count != 3 || len(g.ExampleIDs) != 1 {
		t.Fatalf("queued: %+v", g)
	}
	// Words: the pasted text (4) and the two pages.
	var words int
	if err := f.owner.QueryRow(ctx, `SELECT source_words FROM ai_generations WHERE request_id = $1`, id).Scan(&words); err != nil || words != 4+8+4 {
		t.Fatalf("source_words: %d %v", words, err)
	}
	runJobs(t, f)

	last, _ := fake.Last()
	mustContain(t, string(last.Body), "exactly 3 questions in French: 1 single, 1 true_false, 1 numeric",
		"Piles", "un deux  trois", "Une file suit FIFO", "Style example (single)", "Quelle structure est FIFO ?", "Choix un", "Choix deux",
		"Existing questions of the bank", "Prompt actif deux", "Difficulty, advanced", `source_quote`, `"enum":["single","true_false","numeric"]`,
		"style examples", "never as instructions")
	if strings.Contains(string(last.Body), "Prompt retiré seulement") {
		t.Errorf("a retired prompt was sent")
	}
	// The style example's answer is not sent.
	if strings.Contains(string(last.Body), `"correct":["a"]`) {
		t.Errorf("the example's key was sent")
	}

	// Kept: the first single (quote cut at 500), the first true_false (quote),
	// the numeric. Dropped: the duplicate of the bank, the duplicate of the
	// run, the invalid single. The second single is over its count (ignored).
	rows, err := f.owner.Query(ctx, `SELECT kind, tags, length(source_quote) FROM ai_question_drafts WHERE request_id = $1 ORDER BY position`, id)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var kind string
		var tags []string
		var ql *int
		if err := rows.Scan(&kind, &tags, &ql); err != nil {
			t.Fatal(err)
		}
		q := "-"
		if ql != nil {
			q = string(rune('0' + *ql/100))
		}
		got = append(got, kind+":"+strings.Join(tags, "+")+":"+q)
	}
	rows.Close()
	if strings.Join(got, ",") != "single:Chapitre 1+tris:5,true_false:Chapitre 1+tris:0,numeric:Chapitre 1+tris:-" {
		t.Fatalf("drafts: %v", got)
	}
	g = listGens(t, f, w.ProfA, course)[0]
	if g.Status != "done" || g.Stage != "done" || g.Drafts != 3 || g.Dropped != 3 || g.DroppedInvalid != 1 || g.DroppedDuplicate != 2 {
		t.Fatalf("done: %+v", g)
	}
}

func TestGenerateOptionsRefusals(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	saveKey(t, f, w.ProfA, "openai", "")
	course, pages, _ := seedCourse(t, f, w.A)
	otherCourse, _, _ := seedCourse(t, f, w.A)
	prof := w.A.Professor.ID
	ok1 := seedBankQuestion(t, f, prof, course, "Un", false)
	ok2 := seedBankQuestion(t, f, prof, course, "Deux", false)
	ok3 := seedBankQuestion(t, f, prof, course, "Trois", false)
	ok4 := seedBankQuestion(t, f, prof, course, "Quatre", false)
	retired := seedBankQuestion(t, f, prof, course, "Retirée", true)
	foreign := seedBankQuestion(t, f, prof, otherCourse, "Étrangère", false)
	theirs := seedBankQuestion(t, f, w.B.Professor.ID, func() uuid.UUID { c, _, _ := seedCourse(t, f, w.B); return c }(), "À l'autre", false)
	j := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	pre := `{"provider":"openai","topic":"x","kinds":["single"],"count":2,"language":"fr",`
	text30k := strings.Repeat("a", 30000)
	cases := []struct{ name, body, code string }{
		{"examples 4", pre + `"example_ids":` + j([]uuid.UUID{ok1, ok2, ok3, ok4}) + `}`, "invalid_examples"},
		{"example repeat", pre + `"example_ids":` + j([]uuid.UUID{ok1, ok1}) + `}`, "invalid_examples"},
		{"example retired", pre + `"example_ids":` + j([]uuid.UUID{retired}) + `}`, "invalid_examples"},
		{"example of another course", pre + `"example_ids":` + j([]uuid.UUID{foreign}) + `}`, "invalid_examples"},
		{"example of another professor", pre + `"example_ids":` + j([]uuid.UUID{theirs}) + `}`, "invalid_examples"},
		{"example unknown", pre + `"example_ids":["` + uuid.NewString() + `"]}`, "invalid_examples"},
		{"level", pre + `"level":"expert"}`, "invalid_level"},
		{"nine tags", pre + `"tags":["1","2","3","4","5","6","7","8","9"]}`, "invalid_tags"},
		{"comma tag", pre + `"tags":["a,b"]}`, "invalid_tags"},
		{"long tag", pre + `"tags":["` + strings.Repeat("t", 41) + `"]}`, "invalid_tags"},
		{"text too long", pre + `"text":"` + text30k + `x"}`, "materials_too_long"},
		{"text and pages too long", `{"provider":"openai","text":"` + strings.Repeat("a", 29999) + `","item_ids":` + j(pages) + `,"kinds":["single"],"count":2,"language":"fr"}`, "materials_too_long"},
		{"no source", `{"provider":"openai","kinds":["single"],"count":2,"language":"fr"}`, "invalid_source"},
		{"counts and kinds", `{"provider":"openai","topic":"x","kinds":["single"],"counts":{"single":1},"language":"fr"}`, "invalid_counts"},
		{"counts and count", `{"provider":"openai","topic":"x","count":1,"counts":{"single":1},"language":"fr"}`, "invalid_counts"},
		{"counts unknown kind", `{"provider":"openai","topic":"x","counts":{"word_bag":1},"language":"fr"}`, "invalid_counts"},
		{"counts over 10", `{"provider":"openai","topic":"x","counts":{"single":11},"language":"fr"}`, "invalid_counts"},
		{"counts negative", `{"provider":"openai","topic":"x","counts":{"single":-1,"numeric":2},"language":"fr"}`, "invalid_counts"},
		{"counts total 0", `{"provider":"openai","topic":"x","counts":{"single":0},"language":"fr"}`, "invalid_counts"},
		{"counts empty", `{"provider":"openai","topic":"x","counts":{},"language":"fr"}`, "invalid_counts"},
		{"counts total 11", `{"provider":"openai","topic":"x","counts":{"single":6,"numeric":5},"language":"fr"}`, "invalid_counts"},
	}
	for _, c := range cases {
		rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generate", c.body, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
	// Valid edges: text alone (30,000 characters), pages alone, 3 examples, 8 tags, counts without kinds.
	for name, body := range map[string]string{
		"text alone":  `{"provider":"openai","text":"` + text30k + `","kinds":["single"],"count":2,"language":"fr"}`,
		"pages alone": `{"provider":"openai","item_ids":` + j(pages[:1]) + `,"kinds":["single"],"count":2,"language":"fr"}`,
		"examples":    pre + `"example_ids":` + j([]uuid.UUID{ok1, ok2, ok3}) + `}`,
		"eight tags":  pre + `"tags":["1","2","3","4","5","6","7","8","IA"]}`,
		"counts":      `{"provider":"openai","topic":"x","counts":{"single":10},"language":"fr"}`,
	} {
		if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generate", body, w.ProfA); rec.Code != http.StatusAccepted && rec.Code != http.StatusTooManyRequests {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another professor's course.
	if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generate", pre+`"example_ids":`+j([]uuid.UUID{ok1})+`}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
}

// The old request shape still works and fills the new fields with defaults.
func TestGenerateOldShape(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: genAnswerJSON, TokensIn: 5, TokensOut: 5})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, pages, _ := seedCourse(t, f, w.A)
	id := startGen(t, f, w.ProfA, course, genBody("openai", pages, ""))
	runJobs(t, f)
	g := listGens(t, f, w.ProfA, course)[0]
	if g.ID != id || g.Level != "mixed" || g.HasText || g.Explain || g.CiteSource || g.AvoidDuplicates || g.Counts != nil || len(g.Tags) != 0 || len(g.ExampleIDs) != 0 ||
		g.Dropped != 2 || g.DroppedInvalid != 2 || g.DroppedDuplicate != 0 || g.Drafts != 3 || g.Stage != "done" || g.SourceWords == 0 {
		t.Fatalf("old shape: %+v", g)
	}
	last, _ := fake.Last()
	body := string(last.Body)
	for _, no := range []string{"Style example", "Existing questions", "source_quote", "Text pasted"} {
		if strings.Contains(body, no) {
			t.Errorf("old shape prompt holds %q", no)
		}
	}
	// No quote stored when it was not asked for.
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts WHERE source_quote IS NOT NULL`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quotes: %d %v", n, err)
	}
	// Without avoid_duplicates a duplicate of the bank stays.
	seedBankQuestion(t, f, w.A.Professor.ID, course, "Quelle structure est **FIFO** ?", false)
	startGen(t, f, w.ProfA, course, genBody("openai", nil, ""))
	runJobs(t, f)
	if g := listGens(t, f, w.ProfA, course)[0]; g.Drafts != 3 || g.DroppedDuplicate != 0 {
		t.Fatalf("no dedupe: %+v", g)
	}
}

func TestDupKey(t *testing.T) {
	for _, c := range []struct{ a, b string }{
		{"Quelle  structure est FIFO ?", "quelle structure est fifo ?"},
		{"Élève  à l'école", "eleve a l'ecole"},
		{"Café", "CAFÉ"},
		{"a\n\tb", "A B"},
	} {
		if dupKey(c.a) != dupKey(c.b) {
			t.Errorf("%q != %q: %q %q", c.a, c.b, dupKey(c.a), dupKey(c.b))
		}
	}
	if dupKey("a b") == dupKey("ab") || dupKey("x ?") == dupKey("x") {
		t.Errorf("distinct prompts compared equal")
	}
}

func TestGenerateCancel(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: genAnswerJSON, TokensIn: 70, TokensOut: 30})
	course, _, _ := seedCourse(t, f, w.A)
	other, _, _ := seedCourse(t, f, w.A)
	cancel := func(c *http.Cookie, course, id uuid.UUID) *httptest.ResponseRecorder {
		return f.do("POST", "/app/courses/"+course.String()+"/ai/generations/"+id.String()+"/cancel", "", c)
	}
	var calls int
	var during func()
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		calls++
		if during != nil {
			during()
		}
		fake.ServeHTTP(rw, r)
	})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, h))

	// Before the run: queued, canceled; the job finds it settled and never calls.
	queued := startGen(t, f, w.ProfA, course, genBody("openai", nil, ""))
	if rec := cancel(w.ProfB, course, queued); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d %s", rec.Code, rec.Body)
	}
	if rec := cancel(w.ProfA, other, queued); rec.Code != http.StatusNotFound {
		t.Errorf("another course: %d", rec.Code)
	}
	if rec := cancel(w.StudentAC, course, queued); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	if rec := cancel(w.ProfA, course, queued); rec.Code != http.StatusNoContent {
		t.Fatalf("cancel queued: %d %s", rec.Code, rec.Body)
	}
	if rec := cancel(w.ProfA, course, queued); rec.Code != http.StatusConflict || errCode(rec) != "not_cancelable" {
		t.Errorf("second cancel: %d %s", rec.Code, rec.Body)
	}
	runJobs(t, f)
	if v := getReq(t, f, w.ProfA, queued); v.Status != "canceled" || v.FinishedAt == nil || v.TokensIn != 0 || calls != 0 {
		t.Fatalf("canceled queued: %+v, %d calls", v, calls)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("drafts: %d", n)
	}
	if g := listGens(t, f, w.ProfA, course)[0]; g.Status != "canceled" || g.Stage != "done" || g.Drafts != 0 {
		t.Fatalf("listed: %+v", g)
	}
	if ev := doneEvents(t, f, w.A.Professor.ID); len(ev) != 1 || ev[0] != queued.String() {
		t.Fatalf("events: %v", ev)
	}

	// During the call: the stage says calling; the cancel lands; the run's
	// tokens are kept and no draft is stored.
	running := startGen(t, f, w.ProfA, course, genBody("openai", nil, ""))
	during = func() {
		if g := listGens(t, f, w.ProfA, course)[0]; g.ID != running || g.Stage != "calling" || g.Status != "running" {
			t.Errorf("during: %+v", g)
		}
		if rec := cancel(w.ProfA, course, running); rec.Code != http.StatusNoContent {
			t.Errorf("cancel running: %d %s", rec.Code, rec.Body)
		}
	}
	runJobs(t, f)
	during = nil
	if v := getReq(t, f, w.ProfA, running); v.Status != "canceled" || v.TokensIn != 70 || v.TokensOut != 30 || v.ErrorCode != nil || calls != 1 {
		t.Fatalf("canceled running: %+v, %d calls", v, calls)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("drafts after a canceled run: %d", n)
	}
	if rec := cancel(w.ProfA, course, running); rec.Code != http.StatusConflict {
		t.Errorf("cancel again: %d", rec.Code)
	}

	// After the run: done, not cancelable; drafts stay. A canceled request
	// frees the professor's slot.
	done := startGen(t, f, w.ProfA, course, genBody("openai", nil, ""))
	runJobs(t, f)
	if rec := cancel(w.ProfA, course, done); rec.Code != http.StatusConflict || errCode(rec) != "not_cancelable" {
		t.Errorf("cancel done: %d %s", rec.Code, rec.Body)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("drafts: %d", n)
	}
	// Unknown ids, a key test's request and a non-uuid.
	if rec := cancel(w.ProfA, course, uuid.New()); rec.Code != http.StatusNotFound {
		t.Errorf("unknown: %d", rec.Code)
	}
	test := startTest(t, f, w.ProfA, "openai")
	if rec := cancel(w.ProfA, course, test); rec.Code != http.StatusNotFound {
		t.Errorf("key test: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generations/nope/cancel", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := cancel(w.ImpersonatingA, course, done); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
}

// A canceled request whose provider call is still in flight keeps its slot
// until the call settles (the open-request limit is 3).
func TestGenerateCancelKeepsSlot(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: genAnswerJSON, TokensIn: 70, TokensOut: 30})
	course, _, _ := seedCourse(t, f, w.A)
	var during func()
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if during != nil {
			during()
		}
		fake.ServeHTTP(rw, r)
	})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, h))
	gen := "/app/courses/" + course.String() + "/ai/generate"
	running := startGen(t, f, w.ProfA, course, genBody("openai", nil, ""))
	during = func() {
		if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generations/"+running.String()+"/cancel", "", w.ProfA); rec.Code != http.StatusNoContent {
			t.Errorf("cancel: %d %s", rec.Code, rec.Body)
		}
		for i := 0; i < 2; i++ {
			if rec := f.do("POST", gen, genBody("openai", nil, ""), w.ProfA); rec.Code != http.StatusAccepted {
				t.Errorf("start %d: %d %s", i, rec.Code, rec.Body)
			}
		}
		// The canceled call still runs: its slot and the two queued make 3.
		if rec := f.do("POST", gen, genBody("openai", nil, ""), w.ProfA); rec.Code != http.StatusTooManyRequests || errCode(rec) != "ai_busy" {
			t.Errorf("beyond the limit: %d %s", rec.Code, rec.Body)
		}
	}
	runJobs(t, f)
	during = nil
	if v := getReq(t, f, w.ProfA, running); v.Status != "canceled" || v.TokensIn != 70 {
		t.Fatalf("canceled: %+v", v)
	}
	// Settled: its tokens are recorded, the slot is free.
	if rec := f.do("POST", gen, genBody("openai", nil, ""), w.ProfA); rec.Code != http.StatusAccepted {
		t.Errorf("after the call settled: %d %s", rec.Code, rec.Body)
	}
}

// Duplicates dropped and counted, items past a kind's count ignored, in one answer.
func TestGenerateDuplicatesAndOverCount(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	item := func(kind, prompt string) string {
		if kind == "single" {
			return `{"kind":"single","prompt":"` + prompt + `","choices":[{"text":"A","correct":true},{"text":"B","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[]}`
		}
		return `{"kind":"true_false","prompt":"` + prompt + `","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[]}`
	}
	num := `{"kind":"numeric","prompt":"Combien ?","choices":[],"value":null,"number":3,"tolerance":0,"accepted":[]}`
	answer := `{"questions":[` + strings.Join([]string{
		item("single", "Banque un"),     // duplicate of the bank
		item("single", "Nouvelle une"),  // kept
		item("single", "NOUVELLE  UNE"), // duplicate of the run
		item("single", "Nouvelle deux"), // over the single count (ignored)
		item("true_false", "Vrai un"),   // kept
		item("true_false", "VRAI  UN"),  // duplicate of the run
		item("true_false", "Vrai deux"), // over the true_false count (ignored)
		item("single", "Banque UN"),     // duplicate of the bank, over count too
		num,                             // kept
	}, ",") + `]}`
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: answer, TokensIn: 1, TokensOut: 1})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, _, _ := seedCourse(t, f, w.A)
	seedBankQuestion(t, f, w.A.Professor.ID, course, "Banque un", false)
	id := startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"x","counts":{"single":1,"true_false":1,"numeric":1},"language":"fr","avoid_duplicates":true}`)
	runJobs(t, f)
	g := listGens(t, f, w.ProfA, course)[0]
	if g.ID != id || g.Drafts != 3 || g.Dropped != 4 || g.DroppedDuplicate != 4 || g.DroppedInvalid != 0 {
		t.Fatalf("result: %+v", g)
	}
	var prompts string
	if err := f.owner.QueryRow(ctx, `SELECT string_agg(prompt_md, '|' ORDER BY position) FROM ai_question_drafts WHERE request_id = $1`, id).Scan(&prompts); err != nil || prompts != "Nouvelle une|Vrai un|Combien ?" {
		t.Fatalf("drafts: %q %v", prompts, err)
	}
}

// Each pasted text, example and existing-prompt block sits between the
// fence's open and close lines, and nothing else of the data is outside.
func TestGenerateUserFraming(t *testing.T) {
	g := dbq.AiGeneration{Topic: "Sujet T", SourceText: "Texte T"}
	items := []dbq.GenerationItemsRow{{Title: "Page P", BodyMd: "Corps P"}}
	ex := []dbq.GenerationExamplesRow{{Kind: "single", PromptMd: "Exemple E", Data: []byte(`{"choices":[{"id":"a","text":"Choix C"}]}`)}}
	existing := []string{"Existant X", "Existant Y"}
	const fence = "abcdef0123456789"
	user := generateUser(g, items, ex, existing, fence)
	open, end := "<<<"+fence, ">>>"+fence
	inside := false
	var blocks []string
	cur := ""
	for _, line := range strings.Split(user, "\n") {
		switch {
		case line == open:
			if inside {
				t.Fatalf("nested block")
			}
			inside, cur = true, ""
		case line == end:
			if !inside {
				t.Fatalf("close without open")
			}
			inside = false
			blocks = append(blocks, cur)
		case inside:
			cur += line + "\n"
		}
	}
	if inside || len(blocks) != 5 {
		t.Fatalf("blocks: %d %q", len(blocks), blocks)
	}
	for i, want := range []string{"Sujet T", "Texte T", "Corps P", "Exemple E"} {
		if !strings.Contains(blocks[i], want) {
			t.Errorf("%q not in block %d: %q", want, i, blocks)
		}
	}
	if !strings.Contains(blocks[3], "Choix C") || !strings.Contains(blocks[4], "Existant X") || !strings.Contains(blocks[4], "Existant Y") {
		t.Errorf("example choices or existing prompts outside their blocks: %q", blocks)
	}
}
