package courses_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/questions"
)

// seedBuilt stores a draft of kind as a generation does: the prompt, data and
// key internal/questions builds from the same input as the bank's create.
func (f fixture) seedBuilt(t *testing.T, owner, course uuid.UUID, kind, prompt string, in questions.Input) uuid.UUID {
	t.Helper()
	newID := func() string { return uuid.NewString() }
	var d questions.Data
	var k questions.Key
	var err error
	if kind == questions.Cloze {
		prompt, d, k, err = questions.BuildCloze(prompt, true, nil, newID)
	} else {
		d, k, err = questions.Build(kind, in, nil, newID)
	}
	if err != nil {
		t.Fatal(err)
	}
	db, _ := json.Marshal(d)
	kb, _ := json.Marshal(k)
	return f.seedDraft(t, owner, course, 0, kind, prompt, string(db), string(kb))
}

// TestAIDraftsClozeEssayCode (UX7-T06s): a cloze, an essay and a code draft
// are listed as the bank shows such a question (a cloze's prompt as written,
// its blanks; max_words, language, guidance), an accept as generated makes the
// question the bank's own create makes from the same input, an edit keeps a
// list option's id, and the ready ones go through accept-ready.
func TestAIDraftsClozeEssayCode(t *testing.T) {
	f := newFixture(t)
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	prof := w.A.Professor.ID
	maxWords := 300

	clozeText := "Une {{pile|~file|~liste}} suit le principe {{LIFO|dernier entré, premier sorti}}."
	cases := []struct {
		kind, prompt, body string
		in                 questions.Input
	}{
		{questions.Cloze, clozeText, `{"kind":"cloze","prompt_md":` + jsonStr(clozeText) + `,"partial_credit":true}`, questions.Input{}},
		{questions.Essay, "Comparez une pile et une file.", `{"kind":"essay","prompt_md":"Comparez une pile et une file.","max_words":300,"guidance":"LIFO et FIFO"}`,
			questions.Input{MaxWords: &maxWords, Guidance: "LIFO et FIFO"}},
		{questions.Code, "Inversez une liste.", `{"kind":"code","prompt_md":"Inversez une liste.","language":"python","guidance":"Une pile."}`,
			questions.Input{Language: "python", Guidance: "Une pile."}},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			// What the bank makes from the same input.
			rec := f.do("POST", "/app/courses/"+course.String()+"/questions", c.body, w.ProfA)
			if rec.Code != http.StatusCreated {
				t.Fatalf("bank create: %d %s", rec.Code, rec.Body)
			}
			want := decode[questionOne](t, rec).Question
			id := f.seedBuilt(t, prof, course, c.kind, c.prompt, c.in)
			var listed courses.Draft
			for _, d := range decode[draftsResp](t, f.do("GET", base, "", w.ProfA)).Drafts {
				if d.ID == id {
					listed = d
				}
			}
			if listed.Kind != c.kind || listed.PromptMD != want.PromptMD || listed.MaxWords != want.MaxWords || listed.Language != want.Language ||
				listed.Guidance != want.Guidance || listed.PartialCredit != want.PartialCredit || len(listed.Blanks) != len(want.Blanks) || listed.Blanks == nil {
				t.Fatalf("listed: %+v want %+v", listed, want)
			}
			rec = f.do("POST", base+"/"+id.String()+"/accept", "", w.ProfA)
			if rec.Code != http.StatusCreated {
				t.Fatalf("accept: %d %s", rec.Code, rec.Body)
			}
			got := decode[questionOne](t, rec).Question
			if got.Kind != want.Kind || got.PromptMD != want.PromptMD || got.MaxWords != want.MaxWords || got.Language != want.Language ||
				got.Guidance != want.Guidance || got.PartialCredit != want.PartialCredit || got.Points != want.Points ||
				strings.Join(got.Tags, "|") != "IA" || len(got.Blanks) != len(want.Blanks) {
				t.Fatalf("accepted: %+v want %+v", got, want)
			}
			for i, b := range got.Blanks {
				if b.Kind != want.Blanks[i].Kind || len(b.Options) != len(want.Blanks[i].Options) || strings.Join(b.Accepted, "|") != strings.Join(want.Blanks[i].Accepted, "|") {
					t.Errorf("blank %d: %+v want %+v", i, b, want.Blanks[i])
				}
			}
			// The stored columns match too (ids of list options aside).
			if c.kind != questions.Cloze {
				var a, b string
				if err := f.owner.QueryRow(context.Background(), `SELECT data::text || answer_key::text FROM questions WHERE id = $1`, got.ID).Scan(&a); err != nil {
					t.Fatal(err)
				}
				if err := f.owner.QueryRow(context.Background(), `SELECT data::text || answer_key::text FROM questions WHERE id = $1`, want.ID).Scan(&b); err != nil {
					t.Fatal(err)
				}
				if a != b {
					t.Errorf("stored: %s want %s", a, b)
				}
			}
		})
	}

	// Edit-accept of a cloze: the list's option ids are kept (by text), the kind stays.
	id := f.seedBuilt(t, prof, course, questions.Cloze, clozeText, questions.Input{})
	var d courses.Draft
	for _, x := range decode[draftsResp](t, f.do("GET", base, "", w.ProfA)).Drafts {
		if x.ID == id {
			d = x
		}
	}
	var before []string
	for _, o := range d.Blanks[0].Options {
		before = append(before, o.Text)
	}
	if d.Blanks[0].Kind != "list" || d.Blanks[1].Kind != "text" || len(before) != 3 || d.PromptMD != clozeText {
		t.Fatalf("cloze draft: %+v", d)
	}
	edited := `{"prompt_md":"Une {{pile|~file|~liste}} suit LIFO ({{oui|~non}}).","tags":["Piles"],"points":2}`
	rec := f.do("POST", base+"/"+id.String()+"/accept", edited, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("edit accept: %d %s", rec.Code, rec.Body)
	}
	q := decode[questionOne](t, rec).Question
	if q.Kind != "cloze" || len(q.Blanks) != 2 || q.Points != 2 || strings.Join(q.Tags, "|") != "IA|Piles" || q.PromptMD != "Une {{pile|~file|~liste}} suit LIFO ({{oui|~non}})." {
		t.Fatalf("edited cloze: %+v", q)
	}
	if !q.PartialCredit {
		t.Errorf("an edit without partial_credit keeps the draft's: %+v", q)
	}
	// With the field, the edit's value wins.
	id = f.seedBuilt(t, prof, course, questions.Cloze, clozeText, questions.Input{})
	rec = f.do("POST", base+"/"+id.String()+"/accept", `{"prompt_md":"Une {{pile}}.","partial_credit":false}`, w.ProfA)
	if q := decode[questionOne](t, rec).Question; rec.Code != http.StatusCreated || q.PartialCredit {
		t.Errorf("explicit partial_credit false: %d %+v", rec.Code, q)
	}
	// An invalid edit (no blank) is refused and the draft stays; another kind too.
	id = f.seedBuilt(t, prof, course, questions.Cloze, clozeText, questions.Input{})
	if rec := f.do("POST", base+"/"+id.String()+"/accept", `{"prompt_md":"Aucun trou."}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("no blank: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/"+id.String()+"/accept", `{"kind":"essay","prompt_md":"x"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("another kind: %d %s", rec.Code, rec.Body)
	}
	// Edit-accept of an essay and a code draft.
	es := f.seedBuilt(t, prof, course, questions.Essay, "Essai ?", questions.Input{Guidance: "g"})
	rec = f.do("POST", base+"/"+es.String()+"/accept", `{"prompt_md":"Essai modifié ?","max_words":100,"guidance":"autre"}`, w.ProfA)
	if q := decode[questionOne](t, rec).Question; rec.Code != http.StatusCreated || q.MaxWords != 100 || q.Guidance != "autre" {
		t.Errorf("edited essay: %d %+v", rec.Code, q)
	}
	co := f.seedBuilt(t, prof, course, questions.Code, "Code ?", questions.Input{Language: "go", Guidance: "g"})
	if rec := f.do("POST", base+"/"+co.String()+"/accept", `{"prompt_md":"Code ?","language":"cobol"}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("bad language: %d", rec.Code)
	}

	// Accept-ready takes the ready ones of the new kinds, as the others.
	f.seedStatus(t, co, "ready", `[]`)
	r2 := f.seedBuilt(t, prof, course, questions.Essay, "Prêt ?", questions.Input{Guidance: "g"})
	f.seedStatus(t, r2, "ready", `[]`)
	r3 := f.seedBuilt(t, prof, course, questions.Cloze, "Un {{trou}}.", questions.Input{})
	f.seedStatus(t, r3, "ready", `[]`)
	rv := f.seedBuilt(t, prof, course, questions.Essay, "À revoir ?", questions.Input{})
	f.seedStatus(t, rv, "review", `[{"code":"guidance","level":"warn","detail":"no grading notes"}]`)
	res := decode[struct {
		Accepted int `json:"accepted"`
	}](t, f.do("POST", base+"/accept-ready", "", w.ProfA))
	if res.Accepted != 3 {
		t.Errorf("accept-ready: %+v", res)
	}
	var kinds string
	if err := f.owner.QueryRow(context.Background(), `SELECT string_agg(kind, ',' ORDER BY kind) FROM ai_question_drafts WHERE course_id = $1`, course).Scan(&kinds); err != nil || kinds != "cloze,essay" {
		t.Errorf("left: %q %v", kinds, err)
	}
}

func jsonStr(s string) string { b, _ := json.Marshal(s); return string(b) }
