package courses_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

type draftsResp struct {
	Drafts []courses.Draft `json:"drafts"`
}

type questionOne struct {
	Question courses.Question `json:"question"`
}

// seedDraft stores a draft as a generation would (the owner pool).
func (f fixture) seedDraft(t *testing.T, owner, course uuid.UUID, pos int, kind, prompt, data, key string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO ai_question_drafts (id, owner_id, course_id, position, kind, prompt_md, data, answer_key) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, owner, course, pos, kind, prompt, data, key); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAIDrafts (M9-T04a): a course's drafts are listed with their key; an
// accept creates exactly one question tagged IA (as generated or as edited,
// the draft's kind kept, its choice ids kept), audited with ai: true; a
// discard deletes; another professor's draft, an expired one and a taken one
// are 404; a student 403, impersonation reads but never writes.
func TestAIDrafts(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	other := decode[one](t, f.do("POST", "/app/courses", `{"title":"Réseaux","language":"fr"}`, w.ProfB)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	prof := w.A.Professor.ID
	single := f.seedDraft(t, prof, course, 0, "single", "Quelle structure est FIFO ?",
		`{"choices":[{"id":"c1","text":"File"},{"id":"c2","text":"Pile"}]}`, `{"correct":["c1"]}`)
	tf := f.seedDraft(t, prof, course, 1, "true_false", "Une pile est LIFO.", `{}`, `{"value":true}`)
	numeric := f.seedDraft(t, prof, course, 2, "numeric", "log2(1024) ?", `{}`, `{"number":10,"tolerance":0.5}`)
	expired := f.seedDraft(t, prof, course, 3, "true_false", "Périmé", `{}`, `{"value":false}`)
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET expires_at = now() - interval '1 second' WHERE id = $1`, expired); err != nil {
		t.Fatal(err)
	}
	theirs := f.seedDraft(t, w.B.Professor.ID, other, 0, "true_false", "Autre", `{}`, `{"value":true}`)

	got := decode[draftsResp](t, f.do("GET", base, "", w.ProfA)).Drafts
	if len(got) != 3 {
		t.Fatalf("list: %+v", got)
	}
	var s courses.Draft
	for _, d := range got {
		if d.ID == single {
			s = d
		}
	}
	if len(s.Choices) != 2 || !s.Choices[0].Correct || s.Choices[1].Correct || s.Points != 1 || s.ExpiresAt.Sub(s.CreatedAt) < 6*24*3600e9 {
		t.Fatalf("single draft: %+v", s)
	}

	// Accept as generated.
	rec := f.do("POST", base+"/"+tf.String()+"/accept", "", w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}
	q := decode[questionOne](t, rec).Question
	if q.Kind != "true_false" || q.Value == nil || !*q.Value || strings.Join(q.Tags, "|") != "IA" || q.PromptMD != "Une pile est LIFO." {
		t.Fatalf("accepted: %+v", q)
	}
	// Taken: a second accept or a discard 404.
	if rec := f.do("POST", base+"/"+tf.String()+"/accept", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("second accept: %d", rec.Code)
	}

	// Accept as edited: the choice ids kept, the kind kept, the professor's tags after IA.
	edited := `{"prompt_md":"Quelle structure suit **FIFO** ?","choices":[{"id":"c1","text":"Une file","correct":true},{"id":"c2","text":"Une pile"},{"text":"Un arbre"}],"points":2,"tags":["Structures"]}`
	rec = f.do("POST", base+"/"+single.String()+"/accept", edited, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("accept edited: %d %s", rec.Code, rec.Body)
	}
	q = decode[questionOne](t, rec).Question
	if q.Kind != "single" || len(q.Choices) != 3 || q.Choices[0].ID != "c1" || !q.Choices[0].Correct || q.Points != 2 || strings.Join(q.Tags, "|") != "IA|Structures" {
		t.Fatalf("edited: %+v", q)
	}
	// An invalid edit or another kind is refused and the draft stays.
	if rec := f.do("POST", base+"/"+numeric.String()+"/accept", `{"prompt_md":"x"}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid edit: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/"+numeric.String()+"/accept", `{"kind":"true_false","prompt_md":"x","value":true}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_kind" {
		t.Errorf("another kind: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", base+"/"+numeric.String()+"/accept", `{"nope":1}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}

	// Access: another professor's, expired, a student, impersonation.
	for _, id := range []uuid.UUID{theirs, expired, uuid.New()} {
		if rec := f.do("POST", base+"/"+id.String()+"/accept", "", w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("accept %s: %d", id, rec.Code)
		}
		if rec := f.do("DELETE", base+"/"+id.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
			t.Errorf("discard %s: %d", id, rec.Code)
		}
	}
	if rec := f.do("GET", "/app/courses/"+other.String()+"/ai/drafts", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another's course: %d", rec.Code)
	}
	if rec := f.do("GET", base, "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", base+"/"+numeric.String()+"/accept", "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation accept: %d", rec.Code)
	}

	// Two accepts at once: one question.
	var wg sync.WaitGroup
	codes := make([]int, 4)
	for i := range codes {
		wg.Go(func() { codes[i] = f.do("POST", base+"/"+numeric.String()+"/accept", "", w.ProfA).Code })
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == http.StatusCreated {
			created++
		}
	}
	if created != 1 {
		t.Errorf("parallel accepts: %v", codes)
	}

	// Discard.
	last := f.seedDraft(t, prof, course, 4, "true_false", "À jeter", `{}`, `{"value":true}`)
	if rec := f.do("DELETE", base+"/"+last.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("discard: %d", rec.Code)
	}
	if got := decode[draftsResp](t, f.do("GET", base, "", w.ProfA)).Drafts; len(got) != 0 {
		t.Errorf("left: %+v", got)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE course_id = $1 AND 'IA' = ANY (tags)`, course).Scan(&n); err != nil || n != 3 {
		t.Errorf("bank: %d %v", n, err)
	}
	a := f.audits(t, "course.question_created")
	if len(a) != 3 || !strings.Contains(a[0], `"ai": true`) {
		t.Errorf("audits: %v", a)
	}
}

// TestAIDraftsOptions (UX7-T04s): a draft lists its extra tags and the cited
// passage (null when none); an accept as generated tags the question IA first
// and then the draft's tags; another professor's list is 404.
func TestAIDraftsOptions(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	plain := f.seedDraft(t, w.A.Professor.ID, course, 0, "true_false", "Sans options", `{}`, `{"value":true}`)
	rich := f.seedDraft(t, w.A.Professor.ID, course, 1, "true_false", "Avec options", `{}`, `{"value":false}`)
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET tags = ARRAY['Chapitre 1','tris'], source_quote = 'Une pile suit LIFO.' WHERE id = $1`, rich); err != nil {
		t.Fatal(err)
	}
	var got = map[uuid.UUID]courses.Draft{}
	for _, d := range decode[draftsResp](t, f.do("GET", base, "", w.ProfA)).Drafts {
		got[d.ID] = d
	}
	if p := got[plain]; p.SourceQuote != nil || p.Tags == nil || len(p.Tags) != 0 {
		t.Fatalf("plain: %+v", p)
	}
	if r := got[rich]; r.SourceQuote == nil || *r.SourceQuote != "Une pile suit LIFO." || strings.Join(r.Tags, "|") != "Chapitre 1|tris" {
		t.Fatalf("rich: %+v", r)
	}
	q := decode[questionOne](t, f.do("POST", base+"/"+rich.String()+"/accept", "", w.ProfA)).Question
	if strings.Join(q.Tags, "|") != "IA|Chapitre 1|tris" {
		t.Fatalf("accepted tags: %v", q.Tags)
	}
	q = decode[questionOne](t, f.do("POST", base+"/"+plain.String()+"/accept", "", w.ProfA)).Question
	if strings.Join(q.Tags, "|") != "IA" {
		t.Fatalf("plain tags: %v", q.Tags)
	}
	if rec := f.do("GET", base, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
}
