package ai

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func mkDraft(t *testing.T, raw string, kinds ...string) draft {
	t.Helper()
	if len(kinds) == 0 {
		kinds = GenKinds
	}
	d, ok := checkItem(json.RawMessage(raw), kinds)
	if !ok {
		t.Fatalf("invalid draft: %s", raw)
	}
	return d
}

const (
	singleOK  = `{"kind":"single","prompt":"Quelle structure est **FIFO** dans une liste ?","choices":[{"text":"La file","correct":true},{"text":"La pile","correct":false}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`
	multiAll  = `{"kind":"multiple","prompt":"Quelles structures sont linéaires dans un cours ?","choices":[{"text":"Liste","correct":true},{"text":"Pile","correct":true}],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`
	tfOK      = `{"kind":"true_false","prompt":"Une pile suit le principe LIFO.","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`
	numOK     = `{"kind":"numeric","prompt":"Combien de bits dans un octet ?","choices":[],"value":null,"number":8,"tolerance":0,"accepted":[],"source_quote":null}`
	shortOK   = `{"kind":"short_text","prompt":"Comment appelle-t-on une fonction qui s'appelle elle-même ?","choices":[],"value":null,"number":null,"tolerance":null,"accepted":["récursive"],"source_quote":null}`
	pageText  = "Une file suit le principe **FIFO** : le premier entré est le premier sorti. Une pile suit LIFO."
	otherText = "Rien à voir avec le sujet."
)

func envOf() *checkEnv {
	return &checkEnv{language: "fr", bank: map[[16]byte]bool{}, pending: map[[16]byte]bool{}}
}

func codes(cs []Check, level string) string {
	var out []string
	for _, c := range cs {
		if c.Level == level {
			out = append(out, c.Code)
		}
	}
	return strings.Join(out, ",")
}

func TestEvaluateChecks(t *testing.T) {
	// Every kind, no warning: ready, with its checks listed.
	for _, raw := range []string{singleOK, tfOK, numOK, shortOK} {
		st, cs, item := evaluate(mkDraft(t, raw), envOf())
		if st != StatusReady || codes(cs, levelWarn) != "" || item != nil || len(cs) < 4 {
			t.Errorf("%s: %s %+v", raw[:30], st, cs)
		}
	}
	st, cs, _ := evaluate(mkDraft(t, singleOK), envOf())
	if codes(cs, levelOK) != "right_answer,distractors,answers_in_choices,bank_duplicate,draft_duplicate,language" || st != StatusReady {
		t.Fatalf("single's checks: %+v", cs)
	}

	// Every choice right: no distractor, review.
	st, cs, _ = evaluate(mkDraft(t, multiAll), envOf())
	if st != StatusReview || codes(cs, levelWarn) != "distractors" || cs[1].Detail == "" {
		t.Errorf("no distractor: %s %+v", st, cs)
	}

	// A right answer that is not among the choices (a key the builder would
	// not produce, built by hand).
	d := mkDraft(t, singleOK)
	d.key = []byte(`{"correct":["zzz"]}`)
	st, cs, _ = evaluate(d, envOf())
	if st != StatusReview || codes(cs, levelWarn) != "answers_in_choices" {
		t.Errorf("answer outside the choices: %s %+v", st, cs)
	}
	d.key = []byte(`{}`)
	st, cs, _ = evaluate(d, envOf())
	if st != StatusReview || !strings.Contains(codes(cs, levelWarn), "right_answer") {
		t.Errorf("no right answer: %s %+v", st, cs)
	}

	// Duplicates: the bank's, a pending draft's (normalised: case, accents, spaces).
	env := envOf()
	env.bank[promptHash("QUELLE  structure est **FIFO** dans une liste ?")] = true
	if st, cs, _ := evaluate(mkDraft(t, singleOK), env); st != StatusDuplicate || codes(cs, levelWarn) != "bank_duplicate" {
		t.Errorf("bank duplicate: %s %+v", st, cs)
	}
	env = envOf()
	env.pending[promptHash("une pile suit le principe lifo.")] = true
	if st, cs, _ := evaluate(mkDraft(t, tfOK), env); st != StatusDuplicate || codes(cs, levelWarn) != "draft_duplicate" {
		t.Errorf("draft duplicate: %s %+v", st, cs)
	}

	// Language: a French question asked in English warns (review); Arabic text asked in French too.
	env = envOf()
	env.language = "en"
	if st, cs, _ := evaluate(mkDraft(t, singleOK), env); st != StatusReview || codes(cs, levelWarn) != "language" {
		t.Errorf("language: %s %+v", st, cs)
	}
	ar := `{"kind":"true_false","prompt":"الذاكرة المؤقتة أسرع من الذاكرة الرئيسية في الحاسوب","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`
	env.language = "ar"
	if st, _, _ := evaluate(mkDraft(t, ar), env); st != StatusReady {
		t.Errorf("arabic as arabic: %s", st)
	}
	env.language = "fr"
	if st, cs, _ := evaluate(mkDraft(t, ar), env); st != StatusReview || codes(cs, levelWarn) != "language" {
		t.Errorf("arabic as french: %s %+v", st, cs)
	}
}

func TestEvaluateSourceQuote(t *testing.T) {
	page, other := uuid.New(), uuid.New()
	env := envOf()
	env.cite = true
	env.materials = []material{newMaterial(nil, "Texte collé : la récursivité est un appel de soi."), newMaterial(&other, otherText), newMaterial(&page, pageText)}
	withQuote := func(q string) draft {
		d := mkDraft(t, tfOK)
		d.quote = &q
		return d
	}
	// Found, accents, case, spaces, Markdown marks and typographic quotes folded: ok, with the page.
	for _, q := range []string{"Une file suit le principe FIFO", "UNE  FILE  SUIT le principe fifo : le premier entré", "le premier entré est le premier sorti.", "Une file suit le principe FIFO : le premier entré"} {
		st, cs, item := evaluate(withQuote(q), env)
		if st != StatusReady || item == nil || *item != page || codes(cs, levelOK) != "right_answer,bank_duplicate,draft_duplicate,language,source_quote" {
			t.Errorf("found %q: %s %+v %v", q, st, cs, item)
		}
	}
	// In the pasted text: found, no page.
	if st, _, item := evaluate(withQuote("la récursivité est un appel de SOI"), env); st != StatusReady || item != nil {
		t.Errorf("text source: %s %v", st, item)
	}
	if st, _, _ := evaluate(withQuote("la recursivite est un appel de soi"), env); st != StatusReady {
		t.Errorf("accents: %s", st)
	}
	// Too short to prove anything: unverified (review), found or not.
	for _, q := range []string{"file", "la", "de", "Une pile suit LIFO.", "pile suit"} {
		st, cs, item := evaluate(withQuote(q), env)
		if st != StatusReview || item != nil || codes(cs, levelWarn) != "source_unverified" || strings.Contains(codes(cs, levelOK), "source_quote") {
			t.Errorf("short %q: %s %+v %v", q, st, cs, item)
		}
	}
	// Five real words are enough.
	if st, _, item := evaluate(withQuote("Une pile suit LIFO. Une"), env); st != StatusOffSource || item != nil {
		// not in the page: five words count, so it is checked (and missing)
		t.Errorf("five words: %s", st)
	}
	if st, _, item := evaluate(withQuote("le premier entré est le premier"), env); st != StatusReady || item == nil {
		t.Errorf("five-word quote: %s", st)
	}
	// Invisible characters are dropped on both sides.
	hy := env
	hy.materials = append([]material{newMaterial(nil, "La struc\u00adture de don\u00adnées « file » suit le principe\u200b FIFO ici.")}, env.materials...)
	if st, _, _ := evaluate(withQuote("La structure de données « file » suit le principe FIFO"), hy); st != StatusReady {
		t.Errorf("soft hyphen: %s", st)
	}
	arPage := "\u200fالذاكرة المؤقتة\u061c أسرع من الذاكرة\u200e الرئيسية في الحاسوب الحديث\ufeff"
	arEnv := envOf()
	arEnv.cite = true
	arEnv.language = "ar"
	arEnv.materials = []material{newMaterial(&page, arPage)}
	arQ := "الذاكرة المؤقتة أسرع من الذاكرة الرئيسية في الحاسوب"
	arD := mkDraft(t, `{"kind":"true_false","prompt":"الذاكرة المؤقتة أسرع من الذاكرة الرئيسية في الحاسوب","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":null}`)
	arD.quote = &arQ
	if st, _, item := evaluate(arD, arEnv); st != StatusReady || item == nil {
		t.Errorf("arabic marks: %s", st)
	}
	// Not found: off_source.
	st, cs, item := evaluate(withQuote("Un arbre binaire a deux enfants."), env)
	if st != StatusOffSource || item != nil || codes(cs, levelWarn) != "source_not_found" {
		t.Errorf("missing quote: %s %+v", st, cs)
	}
	// Asked, none came back: review.
	st, cs, _ = evaluate(mkDraft(t, tfOK), env)
	if st != StatusReview || codes(cs, levelWarn) != "source_missing" {
		t.Errorf("no quote: %s %+v", st, cs)
	}
	// Only a topic: a quote cannot be verified, review.
	topic := envOf()
	topic.cite = true
	st, cs, _ = evaluate(withQuote("Une file suit FIFO."), topic)
	if st != StatusReview || codes(cs, levelWarn) != "source_unverified" {
		t.Errorf("topic only: %s %+v", st, cs)
	}
	// Not asked: no source check at all, and no quote kept by the caller.
	noCite := envOf()
	noCite.materials = env.materials
	if st, cs, _ := evaluate(withQuote("Rien"), noCite); st != StatusReady || strings.Contains(codes(cs, levelOK)+codes(cs, levelWarn), "source") {
		t.Errorf("not asked: %s %+v", st, cs)
	}

	// Precedence: duplicate over off_source over review.
	env.bank[promptHash("Une pile suit le principe LIFO.")] = true
	if st, cs, _ := evaluate(withQuote("Un arbre binaire a deux enfants."), env); st != StatusDuplicate || codes(cs, levelWarn) != "bank_duplicate,source_not_found" {
		t.Errorf("duplicate over off_source: %s %+v", st, cs)
	}
	delete(env.bank, promptHash("Une pile suit le principe LIFO."))
	env.language = "en"
	lang := mkDraft(t, singleOK)
	lq := "Un arbre binaire a deux enfants."
	lang.quote = &lq
	if st, cs, _ := evaluate(lang, env); st != StatusOffSource || codes(cs, levelWarn) != "language,source_not_found" {
		t.Errorf("off_source over review: %s %+v", st, cs)
	}
}

func TestLanguageIgnoresCode(t *testing.T) {
	text := "Que fait la boucle suivante dans ce programme ? `for x in items: if x is not None and x in seen` et ensuite\n```\nif a is not b and c in d and e is not f\n```"
	if !languageFits("fr", text) {
		t.Error("code counted as English")
	}
	if languageFits("fr", "What does the following loop do in the program for each of the items in this list?") {
		t.Error("English prose accepted as French")
	}
}

func TestChecksBounds(t *testing.T) {
	d := mkDraft(t, singleOK)
	env := envOf()
	env.cite = true
	q := strings.Repeat("x", 400)
	d.quote = &q
	env.materials = []material{newMaterial(nil, "autre chose")}
	_, cs, _ := evaluate(d, env)
	if len(cs) > maxChecks {
		t.Fatalf("%d checks", len(cs))
	}
	for _, c := range cs {
		if len(c.Detail) > maxDetail {
			t.Errorf("detail too long: %d", len(c.Detail))
		}
	}
}

func TestLanguageFits(t *testing.T) {
	cases := []struct {
		lang, text string
		want       bool
	}{
		{"fr", "Quelle est la complexité de la recherche dichotomique dans un tableau trié ?", true},
		{"en", "What is the complexity of the binary search in a sorted array of the course?", true},
		{"fr", "What is the complexity of the binary search in a sorted array of the course?", false},
		{"en", "Quelle est la complexité de la recherche dichotomique dans un tableau trié ?", false},
		{"fr", "FIFO", true},
		{"fr", "O(n log n) quicksort mergesort heapsort", true},
		{"ar", "ما هي تعقيد البحث الثنائي في مصفوفة مرتبة", true},
		{"ar", "Quelle est la complexité de la recherche dichotomique", false},
		{"fr", "ما هي تعقيد البحث الثنائي في مصفوفة مرتبة", false},
	}
	for _, c := range cases {
		if got := languageFits(c.lang, c.text); got != c.want {
			t.Errorf("%s %q: %v", c.lang, c.text, got)
		}
	}
}
