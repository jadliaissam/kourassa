package courses_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// TestMatchingOrderingBank (M10-T02a): matching and ordering questions
// through the bank's routes: the professor reads back what was written, with
// the key; premise and item ids survive an update; the stored data holds no
// key; the errors; the kind filter; access.
func TestMatchingOrderingBank(t *testing.T) {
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
	code, mr, _ := create(`{"kind":"matching","prompt_md":"Capitales.","pairs":[{"premise":"Rabat","response":"Maroc"},{"premise":"Paris","response":"France"},{"premise":"Rome","response":"Italie"}],"distractors":["Portugal"],"partial_credit":true,"tags":["Géo"]}`)
	m := mr.Question
	if code != http.StatusCreated || len(m.Pairs) != 3 || m.Pairs[0].Premise != "Rabat" || m.Pairs[0].Response != "Maroc" || strings.Join(m.Distractors, "|") != "Portugal" || !m.PartialCredit || len(m.Items) != 0 {
		t.Fatalf("matching: %d %+v", code, m)
	}
	_, or, _ := create(`{"kind":"ordering","prompt_md":"Le cycle.","items":[{"text":"Analyse"},{"text":"Code"},{"text":"Tests"}]}`)
	o := or.Question
	if len(o.Items) != 3 || o.Items[0].Text != "Analyse" || o.Items[2].Text != "Tests" || o.PartialCredit || len(o.Pairs) != 0 {
		t.Fatalf("ordering: %+v", o)
	}
	// The stored data holds no key; the key names the ids.
	var data, key string
	if err := f.owner.QueryRow(ctx, `SELECT data::text, answer_key::text FROM questions WHERE id = $1`, m.ID).Scan(&data, &key); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data, `"pairs"`) || !strings.Contains(key, m.Pairs[0].ID) {
		t.Errorf("stored matching: %s / %s", data, key)
	}
	if err := f.owner.QueryRow(ctx, `SELECT data::text, answer_key::text FROM questions WHERE id = $1`, o.ID).Scan(&data, &key); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(data, `"order"`) || !strings.Contains(key, o.Items[0].ID) {
		t.Errorf("stored ordering: %s / %s", data, key)
	}
	// An update: premise ids kept (reordered), one new, one dropped.
	rec := f.do("PUT", base+"/"+m.ID.String(), fmt.Sprintf(`{"prompt_md":"Capitales.","pairs":[{"id":%q,"premise":"Rome","response":"Italie"},{"id":%q,"premise":"Rabat","response":"Maroc"},{"premise":"Berlin","response":"Allemagne"}],"distractors":["Portugal"]}`, m.Pairs[2].ID, m.Pairs[0].ID), w.ProfA)
	got := decode[questionResp](t, rec).Question
	if rec.Code != http.StatusOK || len(got.Pairs) != 3 || got.Pairs[0].ID != m.Pairs[2].ID || got.Pairs[1].ID != m.Pairs[0].ID || got.Pairs[2].ID == "" || got.Pairs[2].Premise != "Berlin" || got.PartialCredit {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+m.ID.String(), fmt.Sprintf(`{"prompt_md":"x","pairs":[{"id":%q,"premise":"Paris","response":"France"},{"premise":"a","response":"b"}]}`, m.Pairs[1].ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_pairs" {
		t.Errorf("a dropped premise id: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("PUT", base+"/"+o.ID.String(), fmt.Sprintf(`{"prompt_md":"Le cycle.","items":[{"id":%q,"text":"Tests"},{"id":%q,"text":"Analyse"},{"text":"Livraison"}],"partial_credit":true}`, o.Items[2].ID, o.Items[0].ID), w.ProfA)
	if og := decode[questionResp](t, rec).Question; rec.Code != http.StatusOK || len(og.Items) != 3 || og.Items[0].ID != o.Items[2].ID || !og.PartialCredit {
		t.Errorf("ordering update: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/"+o.ID.String(), `{"kind":"matching","prompt_md":"x","pairs":[{"premise":"a","response":"1"},{"premise":"b","response":"2"}]}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("kind change: %d %s", rec.Code, rec.Body)
	}
	for name, tc := range map[string]struct{ body, code string }{
		"one pair":      {`{"kind":"matching","prompt_md":"x","pairs":[{"premise":"a","response":"1"}]}`, "invalid_pairs"},
		"same response": {`{"kind":"matching","prompt_md":"x","pairs":[{"premise":"a","response":"1"},{"premise":"b","response":"1"}]}`, "duplicate_pairs"},
		"distractor":    {`{"kind":"matching","prompt_md":"x","pairs":[{"premise":"a","response":"1"},{"premise":"b","response":"2"}],"distractors":["1"]}`, "invalid_distractors"},
		"a client id":   {`{"kind":"matching","prompt_md":"x","pairs":[{"id":"mine","premise":"a","response":"1"},{"premise":"b","response":"2"}]}`, "invalid_pairs"},
		"one item":      {`{"kind":"ordering","prompt_md":"x","items":[{"text":"a"}]}`, "invalid_items"},
		"same items":    {`{"kind":"ordering","prompt_md":"x","items":[{"text":"a"},{"text":"b"},{"text":"a"}]}`, "duplicate_items"},
		"item id":       {`{"kind":"ordering","prompt_md":"x","items":[{"id":"mine","text":"a"},{"text":"b"},{"text":"c"}]}`, "invalid_items"},
	} {
		if code, _, e := create(tc.body); code != http.StatusBadRequest || e != tc.code {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}
	if got := decode[bankResp](t, f.do("GET", base+"?kind=ordering", "", w.ProfA)).Questions; len(got) != 1 || got[0].ID != o.ID || got[0].Kind != "ordering" {
		t.Errorf("kind filter: %+v", got)
	}
	// Access: another professor 404, a student 403.
	qone := base + "/" + m.ID.String()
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
		if rec := f.do(req.method, req.path, `{"kind":"ordering","prompt_md":"x","items":[{"text":"a"},{"text":"b"}]}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}
