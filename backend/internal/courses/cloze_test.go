package courses_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// TestClozeBank (M10-T03a): cloze questions through the bank's routes: the
// prompt is read back as written with a summary of the blanks; the stored
// prompt holds numbered markers and the data holds no answer; option ids
// survive an update; an omitted partial_credit is false; the errors; the
// kind filter; access.
func TestClozeBank(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Géo","language":"fr"}`, w.ProfA)).Course.ID.String()
	base := "/app/courses/" + course + "/questions"
	create := func(body string) (int, questionResp, string) {
		rec := f.do("POST", base, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			return rec.Code, questionResp{}, errCode(rec)
		}
		return rec.Code, decode[questionResp](t, rec), ""
	}
	written := "La capitale est {{Rabat|الرباط}}, une ville de {{Maroc|~Algérie|~Tunisie}}."
	code, cr, _ := create(`{"kind":"cloze","prompt_md":"` + written + `","partial_credit":true,"tags":["Géo"]}`)
	q := cr.Question
	if code != http.StatusCreated || q.PromptMD != written || !q.PartialCredit || len(q.Blanks) != 2 || q.Blanks[0].Kind != "text" ||
		strings.Join(q.Blanks[0].Accepted, "|") != "Rabat|الرباط" || q.Blanks[1].Kind != "list" || len(q.Blanks[1].Options) != 3 ||
		q.Blanks[1].Options[0].Text != "Maroc" || !q.Blanks[1].Options[0].Correct || q.Blanks[1].Options[1].Correct {
		t.Fatalf("cloze: %d %+v", code, q)
	}
	// The other kinds carry no blanks.
	_, sr, _ := create(`{"kind":"short_text","prompt_md":"x","accepted":["a"]}`)
	if sr.Question.Blanks == nil || len(sr.Question.Blanks) != 0 {
		t.Errorf("blanks of another kind: %+v", sr.Question.Blanks)
	}
	// Stored: markers in the prompt, no answer in the data.
	var prompt, data, key string
	if err := f.owner.QueryRow(ctx, `SELECT prompt_md, data::text, answer_key::text FROM questions WHERE id = $1`, q.ID).Scan(&prompt, &data, &key); err != nil {
		t.Fatal(err)
	}
	if prompt != "La capitale est {{1}}, une ville de {{2}}." || strings.Contains(data, "الرباط") || strings.Contains(data, `"accepted"`) || strings.Contains(data, `"correct"`) ||
		!strings.Contains(key, "الرباط") || !strings.Contains(key, `"correct"`) {
		t.Errorf("stored: %q / %s / %s", prompt, data, key)
	}
	// The list: the listing's excerpt shows the markers.
	if got := decode[bankResp](t, f.do("GET", base+"?kind=cloze", "", w.ProfA)).Questions; len(got) != 1 || got[0].ID != q.ID || got[0].Kind != "cloze" || strings.Contains(got[0].Excerpt, "الرباط") {
		t.Errorf("kind filter: %+v", got)
	}
	// An update: option ids kept (still in the list), a new one added; an
	// omitted partial_credit is false.
	var before string
	_ = f.owner.QueryRow(ctx, `SELECT data::text FROM questions WHERE id = $1`, q.ID).Scan(&before)
	rec := f.do("PUT", base+"/"+q.ID.String(), `{"prompt_md":"{{Maroc|~Tunisie|~Libye}} est le pays de {{Rabat}}"}`, w.ProfA)
	got := decode[questionResp](t, rec).Question
	if rec.Code != http.StatusOK || got.PromptMD != "{{Maroc|~Libye|~Tunisie}} est le pays de {{Rabat}}" && got.PromptMD != "{{Maroc|~Tunisie|~Libye}} est le pays de {{Rabat}}" || got.PartialCredit {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	var after string
	_ = f.owner.QueryRow(ctx, `SELECT data::text FROM questions WHERE id = $1`, q.ID).Scan(&after)
	idOf := func(data, text string) string {
		i := strings.Index(data, `"text": "`+text+`"`)
		if i < 0 {
			i = strings.Index(data, `"text":"`+text+`"`)
		}
		if i < 0 {
			return ""
		}
		j := strings.LastIndex(data[:i], `"id"`)
		return data[j:i]
	}
	if idOf(before, "Maroc") == "" || idOf(before, "Maroc") != idOf(after, "Maroc") || idOf(before, "Tunisie") != idOf(after, "Tunisie") || idOf(after, "Libye") == "" {
		t.Errorf("option ids not stable:\n%s\n%s", before, after)
	}
	if rec := f.do("PUT", base+"/"+q.ID.String(), `{"kind":"matching","prompt_md":"{{a}}"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("kind change: %d %s", rec.Code, rec.Body)
	}
	for name, tc := range map[string]struct{ body, code string }{
		"no blank":           {`{"kind":"cloze","prompt_md":"x [[a]]"}`, "invalid_blanks"},
		"empty blank":        {`{"kind":"cloze","prompt_md":"x {{}}"}`, "invalid_blanks"},
		"unclosed":           {`{"kind":"cloze","prompt_md":"x {{a"}`, "invalid_blanks"},
		"list, no wrong":     {`{"kind":"cloze","prompt_md":"{{a|~}}"}`, "invalid_blanks"},
		"list, two right":    {`{"kind":"cloze","prompt_md":"{{a|b|~c}}"}`, "invalid_blanks"},
		"twenty-one":         {`{"kind":"cloze","prompt_md":"` + strings.Repeat("{{a}} ", 21) + `"}`, "invalid_blanks"},
		"an answer too long": {`{"kind":"cloze","prompt_md":"{{` + strings.Repeat("x", 201) + `}}"}`, "invalid_answer"},
		"empty prompt":       {`{"kind":"cloze","prompt_md":" "}`, "invalid_prompt"},
	} {
		if code, _, e := create(tc.body); code != http.StatusBadRequest || e != tc.code {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}
	// A word bag keeps its [[…]] and leaves {{…}} as text; a cloze leaves [[…]].
	_, wb, _ := create(`{"kind":"word_bag","prompt_md":"{{x}} est [[un]] mot"}`)
	if wb.Question.PromptMD != "{{x}} est [[un]] mot" || len(wb.Question.Blanks) != 0 {
		t.Errorf("word bag: %+v", wb.Question)
	}
	// Access: another professor 404, a student 403.
	qone := base + "/" + q.ID.String()
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor reads":  {w.ProfB, "GET", qone, http.StatusNotFound},
		"another professor writes": {w.ProfB, "PUT", qone, http.StatusNotFound},
		"a student reads":          {w.StudentAC, "GET", qone, http.StatusForbidden},
		"a student writes":         {w.StudentAC, "POST", base, http.StatusForbidden},
	} {
		if rec := f.do(req.method, req.path, `{"kind":"cloze","prompt_md":"{{a}}"}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}
