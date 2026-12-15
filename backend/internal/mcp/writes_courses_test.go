package mcp_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/server"
)

// memStore is a files.Store in memory.
type memStore struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func (s *memStore) PresignPut(key string, _ int64, ct string, ttl time.Duration) files.Presigned {
	return files.Presigned{Method: "PUT", URL: "mem://" + key, Headers: map[string]string{"Content-Type": ct}, ExpiresAt: time.Now().Add(ttl)}
}
func (s *memStore) PresignGet(key string, _ time.Duration, _ string) string { return "mem://" + key }
func (s *memStore) PresignMedia(key string, _ time.Time, _ time.Duration, _ string) string {
	return "mem://" + key
}
func (s *memStore) Put(_ context.Context, key string, data []byte, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objs[key] = data
	return nil
}
func (s *memStore) Stat(_ context.Context, key string) (files.Object, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return files.Object{}, files.ErrNotFound
	}
	return files.Object{Size: int64(len(o))}, nil
}
func (s *memStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.objs[key]
	if !ok {
		return nil, files.ErrNotFound
	}
	return io.NopCloser(strings.NewReader(string(o))), nil
}
func (s *memStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objs, key)
	return nil
}

// withFiles serves course files from a store in memory.
func withFiles(store *memStore) func(*pgxpool.Pool, *server.Services) {
	return func(api *pgxpool.Pool, svc *server.Services) {
		fs := files.New(api, store, files.Limits{MaxBytes: 1 << 20, Types: config.DefaultUploadTypes})
		svc.Files = fs
		svc.Courses = svc.Courses.WithFiles(fs)
		svc.WrittenExams = svc.WrittenExams.WithFiles(fs)
	}
}

// The course-building tools: a course, its sections and chapters in order,
// items of every kind (a file sent in the call or by a signed upload),
// moves, the batch outline (at once up to 20 rows, confirmed above, all or
// nothing), and the deletions, always confirmed.
func TestCourseBuilderTools(t *testing.T) {
	store := &memStore{objs: map[string][]byte{}}
	f := newFixture(t, withFiles(store))
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	c := f.elicit(f.rw(prof, org))

	// Course.
	cr := c.ok("course_create", map[string]any{"title": "Réseaux", "language": "fr", "syllabus_md": "# Plan"})
	cid := cr["course_id"].(string)
	if f.scalar(`SELECT count(*) FROM courses WHERE id = $1 AND owner_id = $2 AND title = 'Réseaux' AND syllabus_md = '# Plan'`, cid, prof) != 1 {
		t.Fatalf("course_create: %v", cr)
	}
	c.ok("course_update", map[string]any{"course_id": cid, "description": "Couches OSI"})
	if f.scalar(`SELECT count(*) FROM courses WHERE id = $1 AND title = 'Réseaux' AND description = 'Couches OSI' AND language = 'fr'`, cid) != 1 {
		t.Errorf("course_update did not keep the other fields")
	}
	if code, _ := c.fail("course_update", map[string]any{"course_id": cid}); code != "invalid_argument" {
		t.Errorf("course_update with nothing: %s", code)
	}

	// Sections in order, a chapter, a position.
	sec := func(title string, extra map[string]any) string {
		args := map[string]any{"course_id": cid, "title": title}
		for k, v := range extra {
			args[k] = v
		}
		return c.ok("section_create", args)["section_id"].(string)
	}
	s1, s2 := sec("Physique", nil), sec("Liaison", nil)
	s0 := sec("Introduction", map[string]any{"position": 0})
	ch := sec("Câbles", map[string]any{"parent_id": s1})
	order := func() string {
		var s string
		_ = f.owner.QueryRow(context.Background(), `SELECT string_agg(title, ',' ORDER BY position) FROM course_sections WHERE course_id = $1 AND parent_id IS NULL`, cid).Scan(&s)
		return s
	}
	if o := order(); o != "Introduction,Physique,Liaison" {
		t.Errorf("section order: %s", o)
	}
	if f.scalar(`SELECT count(*) FROM course_sections WHERE id = $1 AND parent_id = $2`, ch, s1) != 1 {
		t.Errorf("chapter not under its section")
	}
	c.ok("section_update", map[string]any{"course_id": cid, "section_id": s2, "title": "Liaison de données"})
	c.ok("sections_reorder", map[string]any{"course_id": cid, "section_ids": []any{s1, s2, s0}})
	if o := order(); o != "Physique,Liaison de données,Introduction" {
		t.Errorf("sections_reorder: %s", o)
	}

	// Items: a page, a link at position 0, a file in the call, a signed
	// upload; file arguments on a page are refused.
	item := func(args map[string]any) map[string]any {
		return c.ok("item_create", with(with(args, "course_id", cid), "section_id", s1))
	}
	page := item(map[string]any{"kind": "page", "title": "Cours 1", "body_md": "Bits"})
	link := item(map[string]any{"kind": "link", "title": "RFC", "url": "https://example.test/rfc", "position": 0})
	if page["status"] != "created" || page["item_id"] == nil || link["item_id"] == nil {
		t.Fatalf("item_create: %v %v", page, link)
	}
	var first string
	_ = f.owner.QueryRow(context.Background(), `SELECT title FROM course_items WHERE section_id = $1 ORDER BY position LIMIT 1`, s1).Scan(&first)
	if first != "RFC" {
		t.Errorf("item position: %s first", first)
	}
	file := item(map[string]any{"kind": "file", "title": "Notes", "file_name": "notes.txt", "content_text": "Couche 1"})
	if file["file_id"] == nil || f.scalar(`SELECT count(*) FROM course_items WHERE id = $1 AND file_id = $2`, file["item_id"], file["file_id"]) != 1 {
		t.Errorf("file item: %v", file)
	}
	up := item(map[string]any{"kind": "file", "title": "Gros", "file_name": "gros.pdf", "file_size": 1000})
	if up["status"] != "upload_required" || up["upload"] == nil || up["item_id"] != nil {
		t.Errorf("signed upload: %v", up)
	}
	if code, _ := c.fail("item_create", map[string]any{"course_id": cid, "section_id": s1, "kind": "page", "title": "X", "content_text": "y", "file_name": "y.txt"}); code != "invalid_argument" {
		t.Errorf("page with a file: %s", code)
	}
	if code, _ := c.fail("item_create", map[string]any{"course_id": cid, "section_id": s1, "kind": "file", "title": "X"}); code != "invalid_argument" {
		t.Errorf("file without content: %s", code)
	}

	// Move into the chapter (hidden: no confirmation).
	c.ok("item_move", map[string]any{"course_id": cid, "item_id": page["item_id"], "section_id": ch})
	if f.scalar(`SELECT count(*) FROM course_items WHERE id = $1 AND section_id = $2 AND position = 0`, page["item_id"], ch) != 1 {
		t.Errorf("item_move")
	}

	// Outline: 20 rows run at once; 21 are confirmed first; a fault writes
	// nothing.
	outline := func(n int) []any {
		items := []any{}
		for i := range n - 1 {
			items = append(items, map[string]any{"kind": "page", "title": fmt.Sprintf("P%d", i), "body_md": "x"})
		}
		return []any{map[string]any{"title": fmt.Sprintf("Lot %d", n), "items": items}}
	}
	sections := func() int { return f.scalar(`SELECT count(*) FROM course_sections WHERE course_id = $1`, cid) }
	before := sections()
	o := c.ok("course_outline_apply", map[string]any{"course_id": cid, "sections": outline(20)})
	if counts := o["counts"].(map[string]any); counts["sections"] != float64(1) || counts["items"] != float64(19) || sections() != before+1 {
		t.Errorf("outline 20: %v", o)
	}
	big := map[string]any{"course_id": cid, "sections": outline(21)}
	res, state := ask(t, c, "course_outline_apply", big)
	if msg := mustJSON(t, res); !strings.Contains(msg, "Créer dans le cours « Réseaux » 1 section et 20 éléments") || sections() != before+1 {
		t.Errorf("outline 21 preview: %s", msg)
	}
	if r := confirm(t, c, "course_outline_apply", big, state, "accept"); r["isError"] != false || sections() != before+2 {
		t.Errorf("outline 21 confirmed: %v", textOf(r))
	}
	bad := map[string]any{"course_id": cid, "sections": []any{
		map[string]any{"title": "A", "chapters": []any{map[string]any{"title": "A1"}}},
		map[string]any{"title": "B", "items": []any{map[string]any{"kind": "link", "title": "L", "url": "pas une adresse"}}}}}
	if e := errorOf(c.call("course_outline_apply", bad)); e["api_code"] != "invalid_outline" || sections() != before+2 {
		t.Errorf("invalid outline: %v", e)
	}

	// Deletions: always confirmed, the preview says it is final.
	del := map[string]any{"course_id": cid, "item_id": link["item_id"]}
	res, state = ask(t, c, "item_delete", del)
	if msg := mustJSON(t, res); !strings.Contains(msg, "Supprimer définitivement l'élément « RFC » de « Physique »") {
		t.Errorf("item_delete preview: %s", msg)
	}
	confirm(t, c, "item_delete", del, state, "accept")
	if f.scalar(`SELECT count(*) FROM course_items WHERE id = $1`, link["item_id"]) != 0 {
		t.Errorf("item_delete")
	}
	sd := map[string]any{"course_id": cid, "section_id": s1}
	res, state = ask(t, c, "section_delete", sd)
	if msg := mustJSON(t, res); !strings.Contains(msg, "avec 1 chapitre") || !strings.Contains(msg, "définitive") {
		t.Errorf("section_delete preview: %s", msg)
	}
	confirm(t, c, "section_delete", sd, state, "decline")
	if f.scalar(`SELECT count(*) FROM course_sections WHERE id = $1`, s1) != 1 {
		t.Errorf("section_delete declined but deleted")
	}
	confirmed(t, c, "section_delete", sd)
	if f.scalar(`SELECT count(*) FROM course_sections WHERE id IN ($1, $2)`, s1, ch) != 0 {
		t.Errorf("section_delete")
	}
}

// An item added to or moved into a section a class released is confirmed;
// a collaborator with the edit role, who cannot see the releases, is told
// it may be; a read collaborator and a stranger are refused.
func TestCourseBuilderReleasedAndRights(t *testing.T) {
	f := newFixture(t, withFiles(&memStore{objs: map[string][]byte{}}))
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Info")
	c := f.elicit(f.rw(prof, org))
	cid, sid := w.course.String(), w.section.String()
	hidden := c.ok("section_create", map[string]any{"course_id": cid, "title": "Brouillon"})["section_id"].(string)
	if rec := f.do("PUT", "/app/classes/"+w.class.String()+"/materials/"+sid, `{"mode":"visible"}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("release: %d %s", rec.Code, rec.Body)
	}
	add := map[string]any{"course_id": cid, "section_id": sid, "kind": "page", "title": "Nouveau", "body_md": "x"}
	items := func() int { return f.scalar(`SELECT count(*) FROM course_items WHERE section_id = $1`, sid) }
	res, _ := ask(t, c, "item_create", add)
	if msg := mustJSON(t, res); !strings.Contains(msg, "Ajouter l'élément « Nouveau » dans « Chapitre 1 ». Cette section est publiée dans 1 classe") || items() != 1 {
		t.Errorf("item_create preview: %s", msg)
	}
	confirmed(t, c, "item_create", add)
	if items() != 2 {
		t.Errorf("item_create confirmed")
	}
	// The legacy protocol: a token, then the same call with it.
	lc := f.legacy(f.rw(prof, org))
	tok, pv := legacyToken(t, lc, "item_create", with(add, "title", "Ancien"))
	if !strings.Contains(pv, "publiée dans 1 classe") {
		t.Errorf("legacy preview: %s", pv)
	}
	lc.ok("item_create", with(with(add, "title", "Ancien"), "confirmation_token", tok))
	// Into a hidden section: at once. Moving it out to the released one:
	// confirmed.
	draft := c.ok("item_create", with(add, "section_id", hidden))
	mv := map[string]any{"course_id": cid, "item_id": draft["item_id"], "section_id": sid}
	res, _ = ask(t, c, "item_move", mv)
	if msg := mustJSON(t, res); !strings.Contains(msg, "Déplacer l'élément « Nouveau » de « Brouillon » vers « Chapitre 1 ». « Chapitre 1 » est publiée dans 1 classe") {
		t.Errorf("item_move preview: %s", msg)
	}
	// Out of the released section: students lose it, so confirmed too;
	// within it, at once.
	out := map[string]any{"course_id": cid, "item_id": w.item.String(), "section_id": hidden}
	res, _ = ask(t, c, "item_move", out)
	if msg := mustJSON(t, res); !strings.Contains(msg, "Sa section est publiée dans 1 classe : leurs étudiants ne l'y verront plus.") ||
		f.scalar(`SELECT count(*) FROM course_items WHERE id = $1 AND section_id = $2`, w.item, w.section) != 1 {
		t.Errorf("item_move out preview: %s", msg)
	}
	c.ok("item_move", map[string]any{"course_id": cid, "item_id": w.item.String(), "section_id": sid, "position": 0})

	// Collaborators.
	base := "/app/courses/" + cid + "/collaborators/" + f.w.B.Professor.ID.String()
	if rec := f.do("PUT", base, `{"role":"edit"}`, f.w.ProfA); rec.Code/100 != 2 {
		t.Fatalf("share: %d %s", rec.Code, rec.Body)
	}
	cb := f.elicit(f.rw(f.w.B.Professor.ID, f.w.B.Org.ID))
	res, _ = ask(t, cb, "item_create", add)
	if msg := mustJSON(t, res); !strings.Contains(msg, "peut-être déjà publiée") {
		t.Errorf("collaborator preview: %s", msg)
	}
	cb.ok("section_create", map[string]any{"course_id": cid, "title": "Du collègue"})
	// For a collaborator every section may be released: confirmed; a file
	// item is the owner's.
	fa := map[string]any{"course_id": cid, "section_id": hidden, "kind": "file", "title": "F", "file_name": "a.txt", "content_text": "a"}
	_, state := ask(t, cb, "item_create", fa)
	if r := confirm(t, cb, "item_create", fa, state, "accept"); codeOf(r) != "forbidden" {
		t.Errorf("a collaborator stored a course file: %s", textOf(r))
	}
	if rec := f.do("PUT", base, `{"role":"read"}`, f.w.ProfA); rec.Code/100 != 2 {
		t.Fatalf("share read: %d %s", rec.Code, rec.Body)
	}
	if code, _ := cb.fail("section_create", map[string]any{"course_id": cid, "title": "Non"}); code != "forbidden" {
		t.Errorf("read collaborator: %s", code)
	}
	stranger, _ := f.professor(org, "Inconnu")
	cs := f.elicit(f.rw(stranger.ID, org))
	if code, _ := cs.fail("section_create", map[string]any{"course_id": cid, "title": "Non"}); code != "not_found" {
		t.Errorf("stranger: %s", code)
	}
	if f.scalar(`SELECT count(*) FROM course_sections WHERE course_id = $1 AND title = 'Non'`, cid) != 0 {
		t.Errorf("refused section written")
	}
}

// The question bank and quiz tools: questions_update merges and is
// confirmed once students opened a quiz using the question; quiz_update is
// confirmed past draft; quiz_questions_add takes the bank's points;
// questions_delete and assignment_delete are confirmed and report what was
// refused.
func TestQuestionAndQuizTools(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	w := f.seed(org, prof, f.w.ProfA, "L3 Info")
	c := f.elicit(f.rw(prof, org))
	class, cid := w.class.String(), w.course.String()

	// A second quiz holds two bank questions.
	q2 := c.ok("quiz_create", map[string]any{"class_id": class, "title": "Quiz 2"})["quiz"].(map[string]any)["id"].(string)
	added := c.ok("questions_add", map[string]any{"class_id": class, "quiz_id": q2, "questions": []any{
		map[string]any{"kind": "true_false", "prompt_md": "Vrai ?", "value": true},
		map[string]any{"kind": "single", "prompt_md": "2 + 2 ?", "choices": []any{
			map[string]any{"text": "4", "correct": true}, map[string]any{"text": "5", "correct": false}}}}})
	ids := added["question_ids"].([]any)
	qa, qb := ids[0].(string), ids[1].(string)

	// questions_update: a draft quiz uses it, so at once; only the field
	// given changes.
	c.ok("questions_update", map[string]any{"course_id": cid, "question_id": qa, "points": 3})
	c.ok("questions_update", map[string]any{"course_id": cid, "question_id": qa, "prompt_md": "Vraiment vrai ?"})
	if f.scalar(`SELECT count(*) FROM questions WHERE id = $1 AND prompt_md = 'Vraiment vrai ?' AND default_points = 3 AND kind = 'true_false'
		AND answer_key = '{"value": true}'`, qa) != 1 {
		t.Errorf("questions_update did not merge")
	}

	// A choice question keeps its choices (and their ids) when only its
	// prompt changes.
	key := func() string {
		var s string
		_ = f.owner.QueryRow(context.Background(), `SELECT data::text || answer_key::text FROM questions WHERE id = $1`, qb).Scan(&s)
		return s
	}
	before := key()
	c.ok("questions_update", map[string]any{"course_id": cid, "question_id": qb, "prompt_md": "Combien font 2 + 2 ?"})
	if key() != before || f.scalar(`SELECT count(*) FROM questions WHERE id = $1 AND prompt_md = 'Combien font 2 + 2 ?'`, qb) != 1 {
		t.Errorf("questions_update changed the choices: %s then %s", before, key())
	}

	// quiz_questions_add: the bank's points by default.
	c.ok("quiz_questions_add", map[string]any{"class_id": class, "quiz_id": w.quiz.String(), "questions": []any{
		map[string]any{"question_id": qa}, map[string]any{"question_id": qb, "points": 2}}})
	if f.scalar(`SELECT count(*) FROM assessment_items WHERE assessment_id = $1`, w.quiz) != 2 ||
		f.scalar(`SELECT count(*) FROM assessment_items WHERE assessment_id = $1 AND question_id = $2 AND points = 3`, w.quiz, qa) != 1 {
		t.Errorf("quiz_questions_add")
	}

	// quiz_update: draft at once, then confirmed once it is opened.
	c.ok("quiz_update", map[string]any{"class_id": class, "quiz_id": q2, "title": "Quiz deux"})
	if f.scalar(`SELECT count(*) FROM assessments WHERE id = $1 AND title = 'Quiz deux'`, q2) != 1 {
		t.Errorf("quiz_update draft")
	}
	f.exec(`UPDATE assessments SET state = 'open', opens_at = now() - interval '1 hour', closes_at = now() + interval '1 day' WHERE id = $1`, q2)
	res, _ := ask(t, c, "quiz_update", map[string]any{"class_id": class, "quiz_id": q2, "max_attempts": 2})
	if msg := mustJSON(t, res); !strings.Contains(msg, "Modifier les réglages du quiz « Quiz deux » (ouvert)") {
		t.Errorf("quiz_update preview: %s", msg)
	}

	// questions_update on a question of an opened quiz: confirmed.
	qu := map[string]any{"course_id": cid, "question_id": qa, "points": 4}
	res, _ = ask(t, c, "questions_update", qu)
	if msg := mustJSON(t, res); !strings.Contains(msg, "utilisée par 1 quiz déjà ouvert") {
		t.Errorf("questions_update preview: %s", msg)
	}
	confirmed(t, c, "questions_update", qu)
	if f.scalar(`SELECT count(*) FROM questions WHERE id = $1 AND default_points = 4`, qa) != 1 {
		t.Errorf("questions_update confirmed")
	}

	// questions_delete: the used one refused, the free one deleted.
	free := idOf(t, f.do("POST", "/app/courses/"+cid+"/questions", `{"kind":"true_false","prompt_md":"Libre","value":true}`, f.w.ProfA), "question").String()
	qd := map[string]any{"course_id": cid, "question_ids": []any{free, qa}}
	res, _ = ask(t, c, "questions_delete", qd)
	if msg := mustJSON(t, res); !strings.Contains(msg, "définitivement") {
		t.Errorf("questions_delete preview: %s", msg)
	}
	out := confirmed(t, c, "questions_delete", qd)
	errs := out["errors"].([]any)
	if d := out["deleted"].([]any); len(d) != 1 || d[0] != free || len(errs) != 1 || errs[0].(map[string]any)["code"] != "question_in_use" {
		t.Errorf("questions_delete: %v", out)
	}

	// assignment_delete: one with submissions refused, a new one deleted.
	ad := map[string]any{"class_id": class, "assignment_id": w.assignment.String()}
	_, state := ask(t, c, "assignment_delete", ad)
	if r := confirm(t, c, "assignment_delete", ad, state, "accept"); codeOf(r) == "" {
		t.Errorf("assignment with submissions deleted")
	}
	aid := idOf(t, f.do("POST", "/app/classes/"+class+"/assignments", `{"title":"À jeter","max_points":20,"category_id":null,"opens_at":"","closes_at":"2030-04-10T18:00","body_md":"x"}`, f.w.ProfA), "assignment")
	res, _ = ask(t, c, "assignment_delete", map[string]any{"class_id": class, "assignment_id": aid.String()})
	if msg := mustJSON(t, res); !strings.Contains(msg, "Supprimer définitivement le devoir « À jeter »") {
		t.Errorf("assignment_delete preview: %s", msg)
	}
	confirmed(t, c, "assignment_delete", map[string]any{"class_id": class, "assignment_id": aid.String()})
	if f.scalar(`SELECT count(*) FROM assessments WHERE id = $1`, aid) != 0 {
		t.Errorf("assignment_delete")
	}
}
