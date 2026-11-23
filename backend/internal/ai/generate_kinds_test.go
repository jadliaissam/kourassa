package ai

import (
	"encoding/json"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"net/http"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// Cloze, essay and code questions as the schema of UX7-T06s gives them.
func qCloze(prompt string) string {
	return `{"kind":"cloze","prompt":` + quoteJSON(&prompt) + `,"choices":[],"value":null,"number":null,"tolerance":null,"accepted":[],"guidance":"","max_words":null,"language":null,"source_quote":null}`
}

func qEssay(prompt, guidance string, maxWords string) string {
	return `{"kind":"essay","prompt":` + quoteJSON(&prompt) + `,"choices":[],"value":null,"number":null,"tolerance":null,"accepted":[],"guidance":` + quoteJSON(&guidance) + `,"max_words":` + maxWords + `,"language":null,"source_quote":null}`
}

func qCode(prompt, guidance, lang string) string {
	return `{"kind":"code","prompt":` + quoteJSON(&prompt) + `,"choices":[],"value":null,"number":null,"tolerance":null,"accepted":[],"guidance":` + quoteJSON(&guidance) + `,"max_words":null,"language":` + lang + `,"source_quote":null}`
}

// TestCheckItemNewKinds: each new kind goes through internal/questions as the
// bank's create does (the cloze's prompt stored with numbered markers, the
// essay's limit and the code's language checked), and what it refuses is
// invalid.
func TestCheckItemNewKinds(t *testing.T) {
	all := []string{questions.Cloze, questions.Essay, questions.Code}
	ok := func(raw string, kinds []string) draft {
		t.Helper()
		d, valid := checkItem(json.RawMessage(raw), kinds)
		if !valid {
			t.Fatalf("refused: %s", raw)
		}
		return d
	}
	bad := func(raw string, kinds []string) {
		t.Helper()
		if _, valid := checkItem(json.RawMessage(raw), kinds); valid {
			t.Errorf("kept: %s", raw)
		}
	}

	c := ok(qCloze("Une {{pile|~file|~liste}} est {{LIFO|dernier entré}}."), all)
	var d questions.Data
	var k questions.Key
	_ = json.Unmarshal(c.data, &d)
	_ = json.Unmarshal(c.key, &k)
	if c.prompt != "Une {{1}} est {{2}}." || len(d.Cloze) != 2 || d.Cloze[0].Kind != questions.ClozeList || len(d.Cloze[0].Options) != 3 || d.Cloze[1].Kind != questions.ClozeText ||
		len(k.Cloze) != 2 || k.Cloze[0].Correct == "" || len(k.Cloze[1].Accepted) != 2 {
		t.Errorf("cloze: %q %s %s", c.prompt, c.data, c.key)
	}
	// What the bank builds from the same input is the same (option ids aside).
	stored, bd, bk, err := questions.BuildCloze("Une {{pile|~file|~liste}} est {{LIFO|dernier entré}}.", false, nil, func() string { return "x" })
	if err != nil || stored != c.prompt || len(bd.Cloze) != len(d.Cloze) || len(bk.Cloze) != len(k.Cloze) {
		t.Errorf("bank cloze: %q %v", stored, err)
	}
	bad(qCloze("Aucun trou ici."), all)
	bad(qCloze("Un trou {{mal fermé."), all)
	bad(qCloze("Liste sans bonne réponse {{~a|~b}}."), all)
	bad(qCloze("Deux bonnes {{a|b}} et {{x|~y|z}}."), all)
	bad(qCloze("{{a}}"), []string{questions.Essay})
	blanks := strings.Repeat("{{a}} ", 21)
	bad(qCloze(blanks), all)
	ok(qCloze(strings.Repeat("{{a}} ", 20)), all)

	e := ok(qEssay("Comparez une pile et une file.", "LIFO, FIFO", "300"), all)
	_ = json.Unmarshal(e.data, &d)
	_ = json.Unmarshal(e.key, &k)
	if d.MaxWords != 300 || k.Guidance != "LIFO, FIFO" || e.prompt != "Comparez une pile et une file." {
		t.Errorf("essay: %s %s", e.data, e.key)
	}
	// A limit over the bank's is brought back to it; none, zero or negative: no limit.
	for raw, want := range map[string]int{"5000": 1500, "null": 0, "0": 0, "-4": 0} {
		var dd questions.Data
		x := ok(qEssay("Essai ?", "g", raw), all)
		_ = json.Unmarshal(x.data, &dd)
		if dd.MaxWords != want {
			t.Errorf("max_words %s: %d want %d", raw, dd.MaxWords, want)
		}
	}
	// An essay without notes is kept (a warning check, not a refusal).
	if x := ok(qEssay("Essai ?", "", "null"), all); string(x.key) != `{}` {
		t.Errorf("essay without notes: %s", x.key)
	}
	bad(qEssay("Essai ?", strings.Repeat("x", questions.MaxGuidance+1), "null"), all)
	bad(qEssay("   ", "g", "null"), all)

	co := ok(qCode("Inversez une liste.", "Une pile.", `"python"`), all)
	_ = json.Unmarshal(co.data, &d)
	_ = json.Unmarshal(co.key, &k)
	if d.Language != "python" || k.Guidance != "Une pile." {
		t.Errorf("code: %s %s", co.data, co.key)
	}
	bad(qCode("Code ?", "g", `"cobol"`), all)
	bad(qCode("Code ?", "g", `null`), all)
	bad(qCode("Code ?", "g", `"python"`), []string{questions.Essay, questions.Cloze})
}

func TestGenerateSchemaAndSystemNewKinds(t *testing.T) {
	// The older kinds: the schema and the instructions as before.
	old := string(generateSchema([]string{"single", "numeric"}, false))
	for _, no := range []string{"guidance", "max_words", "language"} {
		if strings.Contains(old, no) {
			t.Errorf("old schema holds %s", no)
		}
	}
	cl := string(generateSchema([]string{"cloze"}, false))
	if strings.Contains(cl, "guidance") || !strings.Contains(cl, `"enum":["cloze"]`) {
		t.Errorf("cloze schema: %s", cl)
	}
	es := string(generateSchema([]string{"essay"}, true))
	if !strings.Contains(es, `"guidance"`) || !strings.Contains(es, `"max_words"`) || strings.Contains(es, `"language"`) || !strings.Contains(es, `"source_quote"`) {
		t.Errorf("essay schema: %s", es)
	}
	co := string(generateSchema([]string{"code", "single"}, false))
	if !strings.Contains(co, `"language"`) || !strings.Contains(co, `"python"`) || strings.Contains(co, `"max_words"`) {
		t.Errorf("code schema: %s", co)
	}
	for _, s := range []string{old, cl, es, co} {
		if !json.Valid([]byte(s)) {
			t.Errorf("invalid JSON: %s", s)
		}
	}
}

// TestGenerateClozeEssayCode: a generation asking the three new kinds keeps
// the valid ones as drafts with the bank's data, drops and counts the invalid
// ones, gives each a status and checks, and a regeneration of a draft of each
// kind replaces it.
func TestGenerateClozeEssayCode(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, _, _ := seedCourse(t, f, w.A)
	fake.SetDefault(aifake.Reply{TokensIn: 10, TokensOut: 10, Content: answerOf(
		qCloze("Une {{pile|~file|~liste}} suit le principe {{LIFO|dernier entré, premier sorti}}."),
		qCloze("Un texte sans aucun trou."),
		qSingle("Un single non demandé ?", nil, true, false),
		qCloze("Une {{file}} suit FIFO."),
		qEssay("Comparez une pile et une file : donnez deux usages de chacune.", "Citer LIFO et FIFO.", "300"),
		qEssay("Décrivez la récursivité en quelques phrases complètes.", "", "null"),
		qEssay("Un essai de trop pour le compte demandé ?", "g", "null"),
		qCode("Code dans un langage inconnu ?", "g", `"cobol"`),
		qCode("Écrivez une fonction qui inverse une liste avec une pile.", "Empiler puis dépiler.", `"python"`),
	)})
	body := `{"provider":"openai","topic":"Piles","counts":{"cloze":2,"essay":2,"code":1},"language":"fr"}`
	gid := startGen(t, f, w.ProfA, course, body)
	runJobs(t, f)

	// The instructions carry each new kind's rule; the schema its fields.
	last, _ := fake.Last()
	mustContain(t, string(last.Body), "exactly 5 questions in French: 2 cloze, 2 essay, 1 code", "Allowed kinds: cloze, essay, code", "{{right option|~wrong option", "- essay:", "- code:",
		`"guidance"`, `"max_words"`, `"language"`, `"enum":["cloze","essay","code"]`)

	g := listGens(t, f, w.ProfA, course)[0]
	// Kept: 2 cloze, 2 essay, 1 code; dropped: the cloze with no blank, the
	// cobol one, the single not asked for; the third essay is over the count
	// (ignored, not dropped).
	if g.ID != gid || g.Status != "done" || g.Drafts != 5 || g.DroppedInvalid != 3 || g.Dropped != 3 || g.Counts == nil || (*g.Counts)["cloze"] != 2 || (*g.Counts)["code"] != 1 || strings.Join(g.Kinds, ",") != "cloze,essay,code" {
		t.Fatalf("generation: %+v", g)
	}
	rows := draftRows(t, f, course)
	if len(rows) != 5 {
		t.Fatalf("%d drafts", len(rows))
	}
	var kinds []string
	for _, r := range rows {
		kinds = append(kinds, r.Kind)
	}
	if strings.Join(kinds, ",") != "cloze,cloze,essay,essay,code" {
		t.Errorf("kinds: %v", kinds)
	}
	cloze := byPrompt(rows, "Une {{1}} suit le principe {{2}}.")
	if cloze.Status != "ready" || codes(cloze.Checks, levelWarn) != "" || codes(cloze.Checks, levelOK) != "right_answer,blank_numbers,bank_duplicate,draft_duplicate,language" {
		t.Errorf("cloze: %+v", cloze)
	}
	essay := byPrompt(rows, "Comparez")
	noNotes := byPrompt(rows, "Décrivez")
	code := byPrompt(rows, "Écrivez")
	if essay.Status != "ready" || !strings.Contains(codes(essay.Checks, levelOK), "guidance") {
		t.Errorf("essay: %+v", essay)
	}
	// Without notes the essay needs the professor's review, whatever else holds.
	if noNotes.Status != "review" || !strings.Contains(codes(noNotes.Checks, levelWarn), "guidance") {
		t.Errorf("essay without notes: %+v", noNotes)
	}
	if code.Status != "ready" || !strings.Contains(codes(code.Checks, levelOK), "guidance") {
		t.Errorf("code: %+v", code)
	}
	// The stored data and key are the bank's.
	var data, key string
	if err := f.owner.QueryRow(ctx, `SELECT data::text, answer_key::text FROM ai_question_drafts WHERE id = $1`, essay.ID).Scan(&data, &key); err != nil || !strings.Contains(data, `"max_words": 300`) || !strings.Contains(key, `"guidance": "Citer LIFO et FIFO."`) {
		t.Errorf("essay stored: %s %s %v", data, key, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT data::text, answer_key::text FROM ai_question_drafts WHERE id = $1`, code.ID).Scan(&data, &key); err != nil || !strings.Contains(data, `"language": "python"`) || strings.Contains(data, "max_words") {
		t.Errorf("code stored: %s %s %v", data, key, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT data::text, answer_key::text FROM ai_question_drafts WHERE id = $1`, cloze.ID).Scan(&data, &key); err != nil || !strings.Contains(data, `"cloze"`) || !strings.Contains(key, `"accepted"`) {
		t.Errorf("cloze stored: %s %s %v", data, key, err)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE course_id = $1`, course).Scan(&n); err != nil || n != 0 {
		t.Fatalf("bank: %d %v", n, err)
	}

	// Regenerate one draft of each kind: a request for one question of its kind.
	for _, tc := range []struct{ id, ans, prefix, kind string }{
		{cloze.ID.String(), qCloze("Une {{liste|~tableau}} est une structure {{linéaire}}."), "Une {{1}} est une structure", "cloze"},
		{essay.ID.String(), qEssay("Quand préférer une file à une pile ?", "Parler d'ordre d'arrivée.", "200"), "Quand préférer", "essay"},
		{code.ID.String(), qCode("Écrivez une fonction de tri à bulles.", "Deux boucles imbriquées.", `"c"`), "Écrivez une fonction de tri", "code"},
	} {
		fake.SetDefault(aifake.Reply{TokensIn: 5, TokensOut: 5, Content: answerOf(tc.ans)})
		var did = rows[0].ID
		for _, r := range rows {
			if r.ID.String() == tc.id {
				did = r.ID
			}
		}
		code, rid, ec := regen(f, w.ProfA, course, did, "")
		if code != http.StatusAccepted {
			t.Fatalf("regenerate %s: %d %s", tc.kind, code, ec)
		}
		runJobs(t, f)
		last, _ := fake.Last()
		mustContain(t, string(last.Body), "exactly 1 questions", "Allowed kinds: "+tc.kind, `"enum":["`+tc.kind+`"]`)
		after := draftRows(t, f, course)
		if len(after) != 5 || byPrompt(after, tc.prefix).Kind != tc.kind || byPrompt(after, tc.prefix).ID == did {
			t.Errorf("regenerated %s: %+v", tc.kind, after)
		}
		if g := listGens(t, f, w.ProfA, course)[0]; g.ID != rid || g.Drafts != 1 || strings.Join(g.Kinds, ",") != tc.kind {
			t.Errorf("regeneration %s: %+v", tc.kind, g)
		}
		rows = after
	}
}

// Old request shapes are unchanged: the five kinds, kinds and count.
func TestGenerateNewKindsRefusals(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	saveKey(t, f, w.ProfA, "openai", "")
	course, _, _ := seedCourse(t, f, w.A)
	base := "/app/courses/" + course.String() + "/ai/generate"
	for body, code := range map[string]string{
		`{"provider":"openai","topic":"x","counts":{"word_bag":1},"language":"fr"}`:                 "invalid_counts",
		`{"provider":"openai","topic":"x","counts":{"cloze":11},"language":"fr"}`:                   "invalid_counts",
		`{"provider":"openai","topic":"x","kinds":["matching"],"count":1,"language":"fr"}`:          "invalid_kinds",
		`{"provider":"openai","topic":"x","kinds":["ordering","essay"],"count":1,"language":"fr"}`:  "invalid_kinds",
		`{"provider":"openai","topic":"x","kinds":["cloze"],"counts":{"cloze":1},"language":"fr"}`:  "invalid_counts",
		`{"provider":"openai","topic":"x","counts":{"cloze":5,"essay":5,"code":5},"language":"fr"}`: "invalid_counts",
	} {
		if rec := f.do("POST", base, body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// kinds and count with the new kinds are accepted (the old form).
	for _, body := range []string{
		`{"provider":"openai","topic":"x","kinds":["cloze","essay","code"],"count":3,"language":"en"}`,
		`{"provider":"openai","topic":"x","counts":{"code":2},"language":"ar"}`,
	} {
		if rec := f.do("POST", base, body, w.ProfA); rec.Code != http.StatusAccepted {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
}

// A code question's guidance holds solution code: it stays out of the language
// check, so a French or Arabic code draft whose notes are unfenced English-looking
// code stays ready; an essay's notes are prose and are read.
func TestCodeGuidanceOutOfLanguageCheck(t *testing.T) {
	const solution = "def last(the_list): if the list is not empty and it has the items return the last of the items from the list that is given to the function"
	frCode := qCode("Écrivez une fonction qui renvoie le dernier élément d'une liste non vide.", solution, `"python"`)
	arCode := qCode("اكتب دالة تعيد آخر عنصر من قائمة غير فارغة ثم اشرح كيف تعمل هذه الدالة بالتفصيل.", solution, `"python"`)
	for lang, raw := range map[string]string{"fr": frCode, "ar": arCode} {
		env := envOf()
		env.language = lang
		st, cs, _ := evaluate(mkDraft(t, raw), env)
		if st != StatusReady || codes(cs, levelWarn) != "" {
			t.Errorf("%s code: %s %+v", lang, st, cs)
		}
	}
	// The same notes on an essay are prose: read, and a mismatch warns.
	env := envOf()
	st, cs, _ := evaluate(mkDraft(t, qEssay("Décrivez le rôle d'une pile dans un programme et donnez un exemple.", solution, "null")), env)
	if st != StatusReview || codes(cs, levelWarn) != "language" {
		t.Errorf("essay notes: %s %+v", st, cs)
	}
}

// A typed blank whose only answer is its own position goes to review.
func TestClozeBlankNumbers(t *testing.T) {
	for prompt, want := range map[string]string{
		"Une pile suit le principe {{1}}.":                 StatusReview,
		"La {{pile}} puis le {{2}} dans le cours.":         StatusReview,
		"Le {{2}} vient de la {{pile}} dans le cours.":     StatusReady,
		"Le {{1|un}} est le premier de la liste ici.":      StatusReady,
		"Une {{1|~2|~3}} liste ici, choisie avec soin ok.": StatusReady,
	} {
		st, cs, _ := evaluate(mkDraft(t, qCloze(prompt)), envOf())
		if st != want {
			t.Errorf("%q: %s %+v", prompt, st, cs)
		}
		if want == StatusReview && codes(cs, levelWarn) != "blank_numbers" {
			t.Errorf("%q: %+v", prompt, cs)
		}
	}
}

// A cloze generated has partial credit on (the bank form's default); a cloze
// style example is shown to the model with its blanks written out.
func TestClozeDefaultsAndExample(t *testing.T) {
	d, ok := checkItem(json.RawMessage(qCloze("Une {{pile}} et une {{file}}.")), []string{"cloze"})
	if !ok || !strings.Contains(string(d.data), `"partial_credit":true`) {
		t.Fatalf("partial credit: %v %s", ok, d.data)
	}
	ex := dbq.GenerationExamplesRow{Kind: "cloze", PromptMd: d.prompt, Data: d.data, AnswerKey: d.key}
	user := generateUser(dbq.AiGeneration{Topic: "T"}, nil, []dbq.GenerationExamplesRow{ex}, nil, "abcdef0123456789")
	if !strings.Contains(user, "Une {{pile}} et une {{file}}.") || strings.Contains(user, "{{1}}") {
		t.Errorf("example: %q", user)
	}
}

// The "leave empty" line names only fields the schema has.
func TestLeaveEmptyFields(t *testing.T) {
	sys := func(kinds ...string) string {
		return generateSystem(dbq.AiGeneration{Count: 1, Language: "fr", Level: "mixed", Kinds: kinds}, "f", false, false)
	}
	if s := sys("single", "cloze"); !strings.Contains(s, `"value", "number" and "tolerance" null.`) || strings.Contains(s, "max_words\" and") || strings.Contains(s, `"guidance" an empty`) {
		t.Errorf("cloze: %s", s)
	}
	if s := sys("essay"); !strings.Contains(s, `"value", "number", "tolerance" and "max_words" null, "guidance" an empty string.`) {
		t.Errorf("essay: %s", s)
	}
	if s := sys("code"); !strings.Contains(s, `"value", "number", "tolerance" and "language" null, "guidance" an empty string.`) {
		t.Errorf("code: %s", s)
	}
	if s := sys("essay", "code"); !strings.Contains(s, `"tolerance", "max_words" and "language" null, "guidance" an empty string.`) {
		t.Errorf("both: %s", s)
	}
}
