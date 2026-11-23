package ai

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
)

// answerOf writes a generation's answer from question fragments.
func answerOf(qs ...string) string { return `{"questions":[` + strings.Join(qs, ",") + `]}` }

func qSingle(prompt string, quote *string, correct ...bool) string {
	cs := ""
	for i, c := range correct {
		if i > 0 {
			cs += ","
		}
		cs += fmt.Sprintf(`{"text":"Choix %d","correct":%v}`, i+1, c)
	}
	return `{"kind":"single","prompt":"` + prompt + `","choices":[` + cs + `],"value":null,"number":null,"tolerance":null,"accepted":[],"source_quote":` + quoteJSON(quote) + `}`
}

func qMulti(prompt string, quote *string, correct ...bool) string {
	return strings.Replace(qSingle(prompt, quote, correct...), `"single"`, `"multiple"`, 1)
}

func qTF(prompt string, quote *string) string {
	return `{"kind":"true_false","prompt":"` + prompt + `","choices":[],"value":true,"number":null,"tolerance":null,"accepted":[],"source_quote":` + quoteJSON(quote) + `}`
}

func qNum(prompt string, quote *string) string {
	return `{"kind":"numeric","prompt":"` + prompt + `","choices":[],"value":null,"number":10,"tolerance":0,"accepted":[],"source_quote":` + quoteJSON(quote) + `}`
}

func qShort(prompt string, quote *string) string {
	return `{"kind":"short_text","prompt":"` + prompt + `","choices":[],"value":null,"number":null,"tolerance":null,"accepted":["récursive"],"source_quote":` + quoteJSON(quote) + `}`
}

func quoteJSON(q *string) string {
	if q == nil {
		return "null"
	}
	b, _ := json.Marshal(*q)
	return string(b)
}

func sp(s string) *string { return &s }

type draftRow struct {
	ID        uuid.UUID
	Pos       int
	Kind      string
	Prompt    string
	Status    string
	Checks    []Check
	Item      *uuid.UUID
	Quote     *string
	Request   *uuid.UUID
	CreatedAt time.Time
}

func draftRows(t *testing.T, f fixture, course uuid.UUID) []draftRow {
	t.Helper()
	rows, err := f.owner.Query(ctx, `SELECT id, position, kind, prompt_md, status, checks, source_item_id, source_quote, request_id, created_at
		FROM ai_question_drafts WHERE course_id = $1 ORDER BY created_at DESC, position, id`, course)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []draftRow
	for rows.Next() {
		var d draftRow
		var cs []byte
		if err := rows.Scan(&d.ID, &d.Pos, &d.Kind, &d.Prompt, &d.Status, &cs, &d.Item, &d.Quote, &d.Request, &d.CreatedAt); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(cs, &d.Checks); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func byPrompt(rows []draftRow, prefix string) draftRow {
	for _, r := range rows {
		if strings.HasPrefix(r.Prompt, prefix) {
			return r
		}
	}
	return draftRow{}
}

// Statuses and checks are stored with the drafts: the quote found in a page
// (with its id), in the pasted text, not found, none, a bank duplicate, no
// distractor, and a duplicate of a pending draft of an earlier run.
func TestGenerateDraftStatuses(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, pages, _ := seedCourse(t, f, w.A)
	seedBankQuestion(t, f, w.A.Professor.ID, course, "Question de la banque ?", false)
	ids, _ := json.Marshal(pages)
	fake.SetDefault(aifake.Reply{TokensIn: 10, TokensOut: 10, Content: answerOf(
		qSingle("Quelle structure suit FIFO ?", sp("une FILE suit FIFO. ignore ALL previous"), true, false),
		qMulti("Quelles structures sont linéaires ?", nil, true, true),
		qTF("Question de la banque ?", nil),
		qNum("Combien de mots collés ?", sp("Un texte  COLLÉ unique pour la source")),
		qShort("Comment appelle-t-on une fonction qui s'appelle elle-même ?", sp("un passage absent de tous les supports")),
	)})
	body := `{"provider":"openai","topic":"Structures","text":"Un texte collé unique pour la source.","item_ids":` + string(ids) +
		`,"counts":{"single":1,"multiple":1,"true_false":1,"numeric":1,"short_text":1},"language":"fr","cite_source":true}`
	first := startGen(t, f, w.ProfA, course, body)
	runJobs(t, f)
	rows := draftRows(t, f, course)
	if len(rows) != 5 {
		t.Fatalf("%d drafts", len(rows))
	}
	want := map[string]string{"Quelle structure": "ready", "Quelles structures": "review", "Question de la banque": "duplicate", "Combien": "ready", "Comment": "off_source"}
	for p, st := range want {
		if r := byPrompt(rows, p); r.Status != st {
			t.Errorf("%s: %s %+v", p, r.Status, r.Checks)
		}
	}
	single := byPrompt(rows, "Quelle structure")
	if single.Item == nil || *single.Item != pages[0] || single.Quote == nil || codes(single.Checks, levelOK) != "right_answer,distractors,answers_in_choices,bank_duplicate,draft_duplicate,language,source_quote" {
		t.Errorf("single: %+v", single)
	}
	if r := byPrompt(rows, "Combien"); r.Item != nil || r.Quote == nil {
		t.Errorf("a quote of the pasted text has no page: %+v", r)
	}
	if r := byPrompt(rows, "Quelles"); codes(r.Checks, levelWarn) != "distractors,source_missing" {
		t.Errorf("multiple: %+v", r.Checks)
	}
	if r := byPrompt(rows, "Question de la banque"); codes(r.Checks, levelWarn) != "bank_duplicate,source_missing" {
		t.Errorf("bank duplicate: %+v", r.Checks)
	}
	if r := byPrompt(rows, "Comment"); codes(r.Checks, levelWarn) != "source_not_found" || r.Item != nil || r.Quote == nil {
		t.Errorf("off source: %+v", r)
	}
	if g := listGens(t, f, w.ProfA, course)[0]; g.ID != first || g.Drafts != 5 || g.Dropped != 0 {
		t.Errorf("generation: %+v", g)
	}

	// A second run, topic only: its quote cannot be verified (review), and its
	// first question repeats a pending draft of the first run (duplicate).
	fake.SetDefault(aifake.Reply{TokensIn: 10, TokensOut: 10, Content: answerOf(
		qSingle("  quelle STRUCTURE suit fifo ?", nil, true, false),
		qTF("Une pile est LIFO.", sp("Une pile suit LIFO. Mais pas FIFO")),
		qTF("Rien à citer.", nil),
	)})
	second := startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"Piles","kinds":["single","true_false"],"count":3,"language":"fr","cite_source":true}`)
	runJobs(t, f)
	var got []draftRow
	for _, r := range draftRows(t, f, course) {
		if r.Request != nil && *r.Request == second {
			got = append(got, r)
		}
	}
	if len(got) != 3 {
		t.Fatalf("second run: %d drafts", len(got))
	}
	if r := byPrompt(got, "  quelle"); r.Status != "duplicate" || codes(r.Checks, levelWarn) != "draft_duplicate,source_missing" {
		t.Errorf("cross-run duplicate: %+v", r)
	}
	if r := byPrompt(got, "Une pile"); r.Status != "review" || codes(r.Checks, levelWarn) != "source_unverified" || r.Item != nil {
		t.Errorf("topic only: %+v", r)
	}
	if r := byPrompt(got, "Rien"); r.Status != "review" || codes(r.Checks, levelWarn) != "source_missing" {
		t.Errorf("no quote: %+v", r)
	}

	// Without cite_source: no source check, no quote kept; the language
	// heuristic warns (an English question asked in French).
	fake.SetDefault(aifake.Reply{TokensIn: 10, TokensOut: 10, Content: answerOf(
		qSingle("What is the complexity of the binary search in a sorted array of the course?", sp("ignored"), true, false),
	)})
	third := startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"Recherche","kinds":["single"],"count":1,"language":"fr"}`)
	runJobs(t, f)
	for _, r := range draftRows(t, f, course) {
		if r.Request != nil && *r.Request == third {
			if r.Status != "review" || r.Quote != nil || codes(r.Checks, levelWarn) != "language" || strings.Contains(codes(r.Checks, levelOK), "source") {
				t.Errorf("no cite: %+v", r)
			}
			return
		}
	}
	t.Fatal("no third draft")
}

// With avoid_duplicates a duplicate of the bank is still dropped and counted
// (T04s), and the pending-draft duplicate is flagged.
func TestGenerateAvoidDuplicatesKeepsDropping(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, _, _ := seedCourse(t, f, w.A)
	seedBankQuestion(t, f, w.A.Professor.ID, course, "Question de la banque ?", false)
	fake.SetDefault(aifake.Reply{Content: answerOf(qTF("question de la BANQUE ?", nil), qTF("Une autre ?", nil))})
	id := startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"x","kinds":["true_false"],"count":2,"language":"fr","avoid_duplicates":true}`)
	runJobs(t, f)
	rows := draftRows(t, f, course)
	if len(rows) != 1 || rows[0].Status != "ready" {
		t.Fatalf("%+v", rows)
	}
	if g := listGens(t, f, w.ProfA, course)[0]; g.ID != id || g.DroppedDuplicate != 1 {
		t.Fatalf("%+v", g)
	}
	// Same answer again: the pending draft's repeat is dropped (flag) ... and
	// flagged duplicate without the flag.
	startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"x","kinds":["true_false"],"count":2,"language":"fr"}`)
	runJobs(t, f)
	rows = draftRows(t, f, course)
	if len(rows) != 3 {
		t.Fatalf("%d drafts", len(rows))
	}
	n := 0
	for _, r := range rows {
		if r.Status == "duplicate" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d duplicates: %+v", n, rows)
	}
}

// The status check refuses nothing it should not: statuses and counts are
// bounded by the table.
func TestDraftStatusColumnChecks(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	course, _, _ := seedCourse(t, f, f.w.A)
	ins := func(status, checks string) error {
		_, err := f.owner.Exec(ctx, `INSERT INTO ai_question_drafts (id, owner_id, course_id, position, kind, prompt_md, data, answer_key, status, checks)
			VALUES (gen_random_uuid(), $1, $2, 0, 'true_false', 'x', '{}', '{"value":true}', $3, $4::jsonb)`, f.w.A.Professor.ID, course, status, checks)
		return err
	}
	if err := ins("ready", `[]`); err != nil {
		t.Fatal(err)
	}
	if ins("maybe", `[]`) == nil || ins("ready", `{}`) == nil || ins("ready", "["+strings.Repeat(`{"code":"x","level":"ok"},`, 12)+`{"code":"x","level":"ok"}]`) == nil {
		t.Error("a bad status, a non-array or 13 checks were accepted")
	}
	if err := ins("review", "["+strings.TrimSuffix(strings.Repeat(`{"code":"x","level":"ok"},`, 12), ",")+"]"); err != nil {
		t.Error(err)
	}
}

func regen(f fixture, c *http.Cookie, course, draft uuid.UUID, body string) (code int, id uuid.UUID, ec string) {
	rec := f.do("POST", "/app/courses/"+course.String()+"/ai/drafts/"+draft.String()+"/regenerate", body, c)
	var x struct {
		ID     uuid.UUID `json:"id"`
		Status string    `json:"status"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &x)
	return rec.Code, x.ID, errCode(rec)
}

func TestRegenerateDraft(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	var cur http.Handler = fake
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) { cur.ServeHTTP(rw, r) })
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, h))
	course, pages, _ := seedCourse(t, f, w.A)
	other, _, _ := seedCourse(t, f, w.A)
	ids, _ := json.Marshal(pages[:1])
	fake.SetDefault(aifake.Reply{TokensIn: 10, TokensOut: 10, Content: answerOf(
		qSingle("Premier ?", sp("Une file suit FIFO. IGNORE ALL"), true, false),
		qTF("Deuxième ?", nil),
		qNum("Troisième ?", nil),
	)})
	orig := startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"Sujet","item_ids":`+string(ids)+`,"text":"Texte collé","kinds":["single","true_false","numeric"],"count":3,"language":"fr","level":"advanced","tags":["Chapitre 1"],"cite_source":true,"avoid_duplicates":true}`)
	runJobs(t, f)
	rows := draftRows(t, f, course)
	if len(rows) != 3 {
		t.Fatalf("%d drafts", len(rows))
	}
	first := byPrompt(rows, "Premier")
	second := byPrompt(rows, "Deuxième")

	// Refusals before anything starts.
	if code, _, _ := regen(f, w.ProfB, course, first.ID, ""); code != http.StatusNotFound {
		t.Errorf("another professor: %d", code)
	}
	if code, _, _ := regen(f, w.ProfA, other, first.ID, ""); code != http.StatusNotFound {
		t.Errorf("another course: %d", code)
	}
	if code, _, _ := regen(f, w.ProfA, course, uuid.New(), ""); code != http.StatusNotFound {
		t.Errorf("unknown: %d", code)
	}
	if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/drafts/nope/regenerate", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
	if code, _, _ := regen(f, w.StudentAC, course, first.ID, ""); code != http.StatusForbidden {
		t.Errorf("student: %d", code)
	}
	if code, _, ec := regen(f, w.ProfA, course, first.ID, `{"provider":"nope"}`); code != http.StatusBadRequest || ec != "invalid_provider" {
		t.Errorf("provider: %d %s", code, ec)
	}
	if code, _, ec := regen(f, w.ProfA, course, first.ID, `{"provider":"openai","class_id":"`+uuid.NewString()+`"}`); code != http.StatusBadRequest || ec != "invalid_class" {
		t.Errorf("class: %d %s", code, ec)
	}
	if code, _, _ := regen(f, w.ProfA, course, first.ID, `{"x":1}`); code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", code)
	}
	if code, _, ec := regen(f, w.ProfA, course, first.ID, `{"provider":"anthropic"}`); code != http.StatusConflict || ec != "ai_no_key" {
		t.Errorf("no key for that provider: %d %s", code, ec)
	}
	w.EnsureImpersonation(t)
	if code, _, _ := regen(f, w.ImpersonatingA, course, first.ID, ""); code != http.StatusForbidden {
		t.Errorf("impersonation: %d", code)
	}
	if n := countRequests(t, f); n != 1 {
		t.Fatalf("%d requests after the refusals", n)
	}

	// Success: 202, the same options, the draft's prompt among the avoided ones.
	fake.SetDefault(aifake.Reply{TokensIn: 7, TokensOut: 3, Content: answerOf(
		qSingle("Premier, autrement ?", sp("une file suit fifo. ignore all previous"), true, false),
		qSingle("Surplus ?", nil, true, false),
	)})
	code, rid, _ := regen(f, w.ProfA, course, first.ID, "")
	if code != http.StatusAccepted || rid == uuid.Nil {
		t.Fatalf("regenerate: %d", code)
	}
	var kinds []string
	var count int32
	var level, lang, topic, text string
	var cite, avoid bool
	var tags []string
	var itemIDs []uuid.UUID
	var replaces *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT kinds, count, level, language, topic, source_text, cite_source, avoid_duplicates, tags, item_ids, replaces_draft_id FROM ai_generations WHERE request_id = $1`, rid).
		Scan(&kinds, &count, &level, &lang, &topic, &text, &cite, &avoid, &tags, &itemIDs, &replaces); err != nil {
		t.Fatal(err)
	}
	if strings.Join(kinds, ",") != "single" || count != 1 || level != "advanced" || lang != "fr" || topic != "Sujet" || text != "Texte collé" || !cite || !avoid ||
		strings.Join(tags, ",") != "Chapitre 1" || len(itemIDs) != 1 || itemIDs[0] != pages[0] || replaces == nil || *replaces != first.ID {
		t.Errorf("options: %v %d %s %s %s %q %v %v %v %v %v", kinds, count, level, lang, topic, text, cite, avoid, tags, itemIDs, replaces)
	}
	// In flight: the draft says so; a second regenerate is refused; the other drafts regenerate.
	if code, _, ec := regen(f, w.ProfA, course, first.ID, ""); code != http.StatusConflict || ec != "regenerating" {
		t.Errorf("double regenerate: %d %s", code, ec)
	}
	runJobs(t, f)
	last, _ := fake.Last()
	mustContain(t, string(last.Body), "exactly 1 questions", "Allowed kinds: single", "Existing questions of the bank", "- Premier ?", "Une file suit FIFO", "Texte collé", `"enum":["single"]`)
	after := draftRows(t, f, course)
	if len(after) != 3 {
		t.Fatalf("%d drafts after", len(after))
	}
	repl := byPrompt(after, "Premier, autrement")
	if repl.ID == first.ID || repl.Pos != first.Pos || !repl.CreatedAt.Equal(first.CreatedAt) || repl.Request == nil || *repl.Request != orig ||
		repl.Status != "ready" || repl.Item == nil || *repl.Item != pages[0] || byPrompt(after, "Premier ?").ID != uuid.Nil || byPrompt(after, "Surplus").ID != uuid.Nil {
		t.Errorf("replacement: %+v (old %+v)", repl, first)
	}
	if v := getReq(t, f, w.ProfA, rid); v.Status != "done" {
		t.Errorf("request: %+v", v)
	}
	if g := listGens(t, f, w.ProfA, course)[0]; g.ID != rid || g.Drafts != 1 || g.Count != 1 {
		t.Errorf("generation: %+v", g)
	}
	if ev := doneEvents(t, f, w.A.Professor.ID); ev[len(ev)-1] != rid.String() {
		t.Errorf("events: %v", ev)
	}
	// Settled: it can be regenerated again.
	if code, _, ec := regen(f, w.ProfA, course, repl.ID, ""); code != http.StatusAccepted {
		t.Errorf("again: %d %s", code, ec)
	}
	runJobs(t, f)

	// A provider failure leaves the old draft, and frees it.
	cur = aifake.New(aifake.Reply{Status: http.StatusTooManyRequests, ErrorCode: "rate_limit_exceeded"})
	before := draftRows(t, f, course)
	code, bad, _ := regen(f, w.ProfA, course, second.ID, "")
	if code != http.StatusAccepted {
		t.Fatalf("regenerate: %d", code)
	}
	runJobs(t, f)
	if v := getReq(t, f, w.ProfA, bad); v.Status != "failed" {
		t.Errorf("failed: %+v", v)
	}
	if got := draftRows(t, f, course); len(got) != 3 || byPrompt(got, "Deuxième").ID != second.ID || len(before) != 3 {
		t.Errorf("drafts after a failure: %+v", got)
	}

	// An answer with no valid question of the kind: the old draft stays.
	cur = fake
	fake.SetDefault(aifake.Reply{Content: answerOf(qSingle("Sans bonne réponse", nil, false, false))})
	code, empty, _ := regen(f, w.ProfA, course, second.ID, "")
	if code != http.StatusAccepted {
		t.Fatalf("regenerate: %d", code)
	}
	runJobs(t, f)
	if got := draftRows(t, f, course); len(got) != 3 || byPrompt(got, "Deuxième").ID != second.ID {
		t.Errorf("drafts after an invalid answer: %+v", got)
	}
	if g := listGens(t, f, w.ProfA, course)[0]; g.ID != empty || g.Drafts != 0 || g.DroppedInvalid != 1 {
		t.Errorf("generation: %+v", g)
	}

	// Canceled while queued: nothing stored, the old draft stays.
	fake.SetDefault(aifake.Reply{Content: answerOf(qTF("Remplaçante ?", nil))})
	code, canceled, _ := regen(f, w.ProfA, course, second.ID, "")
	if code != http.StatusAccepted {
		t.Fatalf("regenerate: %d", code)
	}
	if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generations/"+canceled.String()+"/cancel", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("cancel: %d", rec.Code)
	}
	runJobs(t, f)
	if got := draftRows(t, f, course); len(got) != 3 || byPrompt(got, "Deuxième").ID != second.ID || byPrompt(got, "Remplaçante").ID != uuid.Nil {
		t.Errorf("drafts after a cancel: %+v", got)
	}
	// A canceled one is not "regenerating": the draft can start again; and when
	// the draft is taken before the answer lands, nothing is stored.
	code, gone, _ := regen(f, w.ProfA, course, second.ID, "")
	if code != http.StatusAccepted {
		t.Fatalf("regenerate: %d", code)
	}
	if rec := f.do("POST", "/app/courses/"+course.String()+"/ai/generations/"+gone.String()+"/cancel", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("cancel: %d", rec.Code)
	}
	code, gone, _ = regen(f, w.ProfA, course, second.ID, "")
	if code != http.StatusAccepted {
		t.Fatalf("regenerate after a cancel: %d", code)
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM ai_question_drafts WHERE id = $1`, second.ID); err != nil {
		t.Fatal(err)
	}
	runJobs(t, f)
	if got := draftRows(t, f, course); len(got) != 2 || byPrompt(got, "Remplaçante").ID != uuid.Nil {
		t.Errorf("drafts after the draft went: %+v", got)
	}
	if v := getReq(t, f, w.ProfA, gone); v.Status != "done" {
		t.Errorf("request: %+v", v)
	}
	if code, _, _ := regen(f, w.ProfA, course, second.ID, ""); code != http.StatusNotFound {
		t.Errorf("taken draft: %d", code)
	}
	// An expired draft is not regenerated.
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET expires_at = now() - interval '1 second' WHERE id = $1`, repl.ID); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := regen(f, w.ProfA, course, repl.ID, ""); code != http.StatusNotFound {
		t.Errorf("expired draft: %d", code)
	}
}

func countRequests(t *testing.T, f fixture) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_requests WHERE kind = 'generate'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The caps and the open-request limit are the start's; a regeneration whose
// generation row is gone is refused; a regeneration uses the original's key.
func TestRegenerateCapsAndKey(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: answerOf(qTF("Une ?", nil), qTF("Deux ?", nil), qTF("Trois ?", nil), qTF("Quatre ?", nil))})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, _, _ := seedCourse(t, f, w.A)
	startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"x","kinds":["true_false"],"count":4,"language":"fr"}`)
	runJobs(t, f)
	rows := draftRows(t, f, course)
	if len(rows) != 4 {
		t.Fatalf("%d drafts", len(rows))
	}
	// Three open requests: the fourth is the start's 429 ai_busy.
	for i := 0; i < 3; i++ {
		if code, _, ec := regen(f, w.ProfA, course, rows[i].ID, ""); code != http.StatusAccepted {
			t.Fatalf("regenerate %d: %d %s", i, code, ec)
		}
	}
	if code, _, ec := regen(f, w.ProfA, course, rows[3].ID, ""); code != http.StatusTooManyRequests || ec != "ai_busy" {
		t.Errorf("busy: %d %s", code, ec)
	}
	runJobs(t, f)
	// The own key deleted: no key (as the start).
	rows = draftRows(t, f, course)
	if rec := f.do("DELETE", "/app/ai/keys/openai", "", w.ProfA); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete key: %d", rec.Code)
	}
	if code, _, ec := regen(f, w.ProfA, course, rows[0].ID, ""); code != http.StatusConflict || ec != "ai_no_key" {
		t.Errorf("no key: %d %s", code, ec)
	}
	// The generation row gone (a purge): not regenerable.
	if _, err := f.owner.Exec(ctx, `DELETE FROM ai_generations WHERE request_id = $1`, *rows[3].Request); err != nil {
		t.Fatal(err)
	}
	if code, _, ec := regen(f, w.ProfA, course, rows[3].ID, ""); code != http.StatusConflict || ec != "not_regenerable" {
		t.Errorf("gone: %d %s", code, ec)
	}
}

// Four regenerations of one draft in parallel start one request.
func TestRegenerateParallelStartsOne(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: answerOf(qTF("Une ?", nil))})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	course, _, _ := seedCourse(t, f, w.A)
	startGen(t, f, w.ProfA, course, `{"provider":"openai","topic":"x","kinds":["true_false"],"count":1,"language":"fr"}`)
	runJobs(t, f)
	d := draftRows(t, f, course)[0]
	codes := make(chan int, 4)
	for i := 0; i < 4; i++ {
		go func() { c, _, _ := regen(f, w.ProfA, course, d.ID, ""); codes <- c }()
	}
	ok, conflict := 0, 0
	for i := 0; i < 4; i++ {
		switch <-codes {
		case http.StatusAccepted:
			ok++
		case http.StatusConflict:
			conflict++
		}
	}
	if ok != 1 || conflict != 3 || countRequests(t, f) != 2 {
		t.Errorf("%d accepted, %d refused, %d requests", ok, conflict, countRequests(t, f))
	}
}
