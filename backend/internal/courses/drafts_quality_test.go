package courses_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

type draftsListResp struct {
	Drafts []courses.Draft `json:"drafts"`
	Counts map[string]int  `json:"counts"`
}

// seedStatus sets a seeded draft's status and checks (what a generation computes).
func (f fixture) seedStatus(t *testing.T, id uuid.UUID, status, checks string) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), `UPDATE ai_question_drafts SET status = $2, checks = $3::jsonb WHERE id = $1`, id, status, checks); err != nil {
		t.Fatal(err)
	}
}

// TestAIDraftsQuality (UX7-T05s): the list carries each draft's status, checks
// and cited page (its title, section and chapter), whether a regeneration is
// in flight, the generation id, and the live count per status whatever the
// filter; an unknown status is 400; expired drafts and other professors' are
// not counted.
func TestAIDraftsQuality(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	other := decode[one](t, f.do("POST", "/app/courses", `{"title":"Réseaux","language":"fr"}`, w.ProfB)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	prof := w.A.Professor.ID
	chapter, sub, item := db.NewID(), db.NewID(), db.NewID()
	for _, s := range []struct {
		id     uuid.UUID
		parent *uuid.UUID
		title  string
	}{{chapter, nil, "Partie un"}, {sub, &chapter, "Chapitre deux"}} {
		if _, err := f.owner.Exec(ctx, `INSERT INTO course_sections (id, course_id, owner_id, title, position, parent_id) VALUES ($1, $2, $3, $4, 0, $5)`,
			s.id, course, prof, s.title, s.parent); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, position) VALUES ($1, $2, $3, $4, 'page', 'Les files', 'x', 0)`, item, course, prof, sub); err != nil {
		t.Fatal(err)
	}
	mk := func(pos int, prompt, status string) uuid.UUID {
		id := f.seedDraft(t, prof, course, pos, "true_false", prompt, `{}`, `{"value":true}`)
		f.seedStatus(t, id, status, `[{"code":"right_answer","level":"ok"},{"code":"language","level":"warn","detail":"détail"}]`)
		return id
	}
	r1, r2 := mk(0, "Prêt un", "ready"), mk(1, "Prêt deux", "ready")
	rv, dp, os := mk(2, "À vérifier", "review"), mk(3, "Doublon", "duplicate"), mk(4, "Hors supports", "off_source")
	gone := mk(5, "Périmé", "ready")
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET expires_at = now() - interval '1 second' WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	mk2 := f.seedDraft(t, w.B.Professor.ID, other, 0, "true_false", "Autre", `{}`, `{"value":true}`)
	f.seedStatus(t, mk2, "ready", `[]`)
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET source_item_id = $2, source_quote = 'Une file' WHERE id = $1`, os, item); err != nil {
		t.Fatal(err)
	}
	// A deleted page: the id stays, the titles are null.
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET source_item_id = $2 WHERE id = $1`, dp, uuid.New()); err != nil {
		t.Fatal(err)
	}

	all := decode[draftsListResp](t, f.do("GET", base, "", w.ProfA))
	if len(all.Drafts) != 5 || all.Counts["ready"] != 2 || all.Counts["review"] != 1 || all.Counts["duplicate"] != 1 || all.Counts["off_source"] != 1 || len(all.Counts) != 4 {
		t.Fatalf("list: %d %v", len(all.Drafts), all.Counts)
	}
	for _, d := range all.Drafts {
		if len(d.Checks) != 2 || d.Checks[1].Level != "warn" || d.Checks[1].Detail != "détail" || d.Status == "" {
			t.Errorf("draft: %+v", d)
		}
		if d.ID == os {
			if d.SourceItemID == nil || *d.SourceItemID != item || d.SourceItemTitle == nil || *d.SourceItemTitle != "Les files" ||
				d.SourceSectionTitle == nil || *d.SourceSectionTitle != "Chapitre deux" || d.SourceChapterTitle == nil || *d.SourceChapterTitle != "Partie un" {
				t.Errorf("cited page: %+v", d)
			}
		} else if d.ID == dp {
			if d.SourceItemID == nil || d.SourceItemTitle != nil {
				t.Errorf("deleted page: %+v", d)
			}
		} else if d.SourceItemID != nil || d.SourceItemTitle != nil || d.Regenerating {
			t.Errorf("no page: %+v", d)
		}
	}
	// The filter narrows the list, not the counts.
	for st, want := range map[string]int{"ready": 2, "review": 1, "duplicate": 1, "off_source": 1} {
		got := decode[draftsListResp](t, f.do("GET", base+"?status="+st, "", w.ProfA))
		if len(got.Drafts) != want || got.Counts["ready"] != 2 || got.Counts["off_source"] != 1 {
			t.Errorf("%s: %d %v", st, len(got.Drafts), got.Counts)
		}
		for _, d := range got.Drafts {
			if d.Status != st {
				t.Errorf("%s: %+v", st, d)
			}
		}
	}
	if rec := f.do("GET", base+"?status=nope", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_status" {
		t.Errorf("bad status: %d %s", rec.Code, rec.Body)
	}
	empty := decode[draftsListResp](t, f.do("GET", "/app/courses/"+other.String()+"/ai/drafts?status=review", "", w.ProfB))
	if len(empty.Drafts) != 0 || empty.Counts["ready"] != 1 || empty.Counts["review"] != 0 {
		t.Errorf("other: %+v", empty)
	}

	// A regeneration in flight is flagged; a settled one is not.
	req, gen := db.NewID(), db.NewID()
	for _, id := range []uuid.UUID{req, gen} {
		if _, err := f.owner.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, course_id, kind, key_source, key_id, provider, model, status, finished_at)
			VALUES ($1, $2, $3, 'generate', 'professor', $4, 'openai', 'm', $5, CASE WHEN $5 = 'queued' THEN NULL ELSE now() END)`,
			id, prof, course, uuid.New(), map[bool]string{true: "queued", false: "done"}[id == req]); err != nil {
			t.Fatal(err)
		}
		if _, err := f.owner.Exec(ctx, `INSERT INTO ai_generations (request_id, owner_id, course_id, topic, kinds, count, language, replaces_draft_id)
			VALUES ($1, $2, $3, 't', ARRAY['true_false'], 1, 'fr', $4)`, id, prof, course, map[bool]uuid.UUID{true: rv, false: r1}[id == req]); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range decode[draftsListResp](t, f.do("GET", base, "", w.ProfA)).Drafts {
		if d.Regenerating != (d.ID == rv) {
			t.Errorf("regenerating of %s: %v", d.PromptMD, d.Regenerating)
		}
	}
	_, _ = r2, r1
}

// TestAIDraftsAcceptReady (UX7-T05s): the ready drafts become questions as the
// single accept makes them (IA first, the draft's tags, audited ai: true), the
// other statuses stay, 50 at most, another professor's untouched, parallel
// calls make one question per draft, and a full bank fails the rest.
func TestAIDraftsAcceptReady(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	other := decode[one](t, f.do("POST", "/app/courses", `{"title":"Réseaux","language":"fr"}`, w.ProfB)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	prof := w.A.Professor.ID
	seed := func(c, owner uuid.UUID, n int, status string) []uuid.UUID {
		var ids []uuid.UUID
		for i := 0; i < n; i++ {
			id := f.seedDraft(t, owner, c, i%10, "true_false", status+" "+uuid.NewString(), `{}`, `{"value":true}`)
			f.seedStatus(t, id, status, `[]`)
			ids = append(ids, id)
		}
		return ids
	}
	// Access first: another's course 404, student 403, impersonation 403.
	if rec := f.do("POST", "/app/courses/"+other.String()+"/ai/drafts/accept-ready", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another's course: %d", rec.Code)
	}
	if rec := f.do("POST", base+"/accept-ready", "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", base+"/accept-ready", "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
	// Nothing ready: 0.
	type res struct {
		Accepted int         `json:"accepted"`
		Failed   []uuid.UUID `json:"failed"`
	}
	if r := decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA)); r.Accepted != 0 || len(r.Failed) != 0 || r.Failed == nil {
		t.Fatalf("empty: %+v", r)
	}

	ready := seed(course, prof, 3, "ready")
	keep := append(append(seed(course, prof, 1, "review"), seed(course, prof, 1, "duplicate")...), seed(course, prof, 1, "off_source")...)
	theirs := seed(other, w.B.Professor.ID, 2, "ready")
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET tags = ARRAY['Chapitre 1'] WHERE id = $1`, ready[0]); err != nil {
		t.Fatal(err)
	}
	expired := seed(course, prof, 1, "ready")[0]
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET expires_at = now() - interval '1 second' WHERE id = $1`, expired); err != nil {
		t.Fatal(err)
	}
	r := decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA))
	if r.Accepted != 3 || len(r.Failed) != 0 {
		t.Fatalf("accept-ready: %+v", r)
	}
	var n, tagged int
	if err := f.owner.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE tags = ARRAY['IA', 'Chapitre 1']) FROM questions WHERE course_id = $1`, course).Scan(&n, &tagged); err != nil || n != 3 || tagged != 1 {
		t.Errorf("bank: %d %d %v", n, tagged, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE course_id = $1 AND NOT ('IA' = ANY (tags))`, course).Scan(&n); err != nil || n != 0 {
		t.Errorf("untagged: %d", n)
	}
	left := decode[draftsListResp](t, f.do("GET", base, "", w.ProfA))
	if len(left.Drafts) != len(keep) || left.Counts["ready"] != 0 || left.Counts["review"] != 1 {
		t.Errorf("left: %d %v", len(left.Drafts), left.Counts)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts WHERE owner_id = $1 AND id = ANY ($2)`, w.B.Professor.ID, theirs).Scan(&n); err != nil || n != 2 {
		t.Errorf("another's drafts: %d", n)
	}
	if a := f.audits(t, "course.question_created"); len(a) != 3 || !strings.Contains(a[0], `"ai": true`) {
		t.Errorf("audits: %v", a)
	}
	// Again: nothing.
	if r := decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA)); r.Accepted != 0 {
		t.Errorf("again: %+v", r)
	}

	// Parallel calls: one question per draft, whoever takes it.
	seed(course, prof, 8, "ready")
	var wg sync.WaitGroup
	var mu sync.Mutex
	total, failed := 0, 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := f.do("POST", base+"/accept-ready", "", w.ProfA)
			var x res
			if rec.Code != http.StatusOK || !decodeInto(rec.Body.Bytes(), &x) {
				t.Errorf("parallel: %d %s", rec.Code, rec.Body)
				return
			}
			mu.Lock()
			total += x.Accepted
			failed += len(x.Failed)
			mu.Unlock()
		}()
	}
	wg.Wait()
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE course_id = $1`, course).Scan(&n); err != nil || n != 11 || total != 8 || failed != 0 {
		t.Errorf("parallel: %d questions, %d accepted, %d failed (%v)", n, total, failed, err)
	}

	// At most 50 a call; a full bank: the drafts that cannot be accepted are
	// reported and stay, the others are taken.
	seed(course, prof, 52, "ready")
	if r := decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA)); r.Accepted != 50 {
		t.Errorf("cap: %+v", r)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key)
		SELECT gen_random_uuid(), $1, $2, 'true_false', 'q' || g, '{}', '{"value":true}' FROM generate_series(1, $3::int) g`,
		course, prof, courses.MaxQuestions-(11+50)-1); err != nil {
		t.Fatal(err)
	}
	r = decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA))
	if r.Accepted != 1 || len(r.Failed) != 1 {
		t.Fatalf("full bank: %+v", r)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts WHERE id = $1`, r.Failed[0]).Scan(&n); err != nil || n != 1 {
		t.Errorf("a failed draft stays: %d", n)
	}
}

// TestAIDraftsDiscardAll (UX7-T05s): every live draft of the course, or of one
// generation, is discarded; another course's and other professors' stay;
// audited with the count; a malformed generation is 400.
func TestAIDraftsDiscardAll(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	second := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo 2","language":"fr"}`, w.ProfA)).Course.ID
	other := decode[one](t, f.do("POST", "/app/courses", `{"title":"Réseaux","language":"fr"}`, w.ProfB)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	prof := w.A.Professor.ID
	reqs := []uuid.UUID{db.NewID(), db.NewID()}
	for _, id := range reqs {
		if _, err := f.owner.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, course_id, kind, key_source, key_id, provider, model) VALUES ($1, $2, $3, 'generate', 'professor', $4, 'openai', 'm')`, id, prof, course, uuid.New()); err != nil {
			t.Fatal(err)
		}
	}
	var mine []uuid.UUID
	for i := 0; i < 5; i++ {
		id := f.seedDraft(t, prof, course, i, "true_false", "Q"+uuid.NewString(), `{}`, `{"value":true}`)
		if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET request_id = $2 WHERE id = $1`, id, reqs[i%2]); err != nil {
			t.Fatal(err)
		}
		mine = append(mine, id)
	}
	f.seedDraft(t, prof, second, 0, "true_false", "Autre cours", `{}`, `{"value":true}`)
	f.seedDraft(t, w.B.Professor.ID, other, 0, "true_false", "Autre prof", `{}`, `{"value":true}`)
	expired := f.seedDraft(t, prof, course, 6, "true_false", "Périmé", `{}`, `{"value":true}`)
	if _, err := f.owner.Exec(ctx, `UPDATE ai_question_drafts SET expires_at = now() - interval '1 second' WHERE id = $1`, expired); err != nil {
		t.Fatal(err)
	}
	type res struct {
		Discarded int `json:"discarded"`
	}
	if rec := f.do("DELETE", "/app/courses/"+other.String()+"/ai/drafts", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another's course: %d", rec.Code)
	}
	if rec := f.do("DELETE", base, "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	if rec := f.do("DELETE", base+"?generation=nope", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_generation" {
		t.Errorf("bad generation: %d %s", rec.Code, rec.Body)
	}
	// One generation (3 of the 5: indexes 0, 2, 4).
	if r := decode[res](t, f.do("DELETE", base+"?generation="+reqs[0].String(), "", w.ProfA)); r.Discarded != 3 {
		t.Errorf("one generation: %+v", r)
	}
	if r := decode[res](t, f.do("DELETE", base+"?generation="+uuid.NewString(), "", w.ProfA)); r.Discarded != 0 {
		t.Errorf("unknown generation: %+v", r)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("DELETE", base, "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d", rec.Code)
	}
	// Four in parallel discard the rest once.
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := f.do("DELETE", base, "", w.ProfA)
			var x res
			if rec.Code != http.StatusOK || !decodeInto(rec.Body.Bytes(), &x) {
				t.Errorf("discard: %d %s", rec.Code, rec.Body)
				return
			}
			mu.Lock()
			total += x.Discarded
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 2 {
		t.Errorf("parallel discards: %d", total)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts WHERE id = ANY ($1)`, mine).Scan(&n); err != nil || n != 0 {
		t.Errorf("mine left: %d", n)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts`).Scan(&n); err != nil || n != 3 {
		t.Errorf("others and expired left: %d, want 3", n)
	}
	a := f.audits(t, "course.ai_drafts_discarded")
	if len(a) != 2 || !strings.Contains(a[0], `"count": 3`) || !strings.Contains(a[0], `"ai": true`) {
		t.Errorf("audits: %v", a)
	}
}

func decodeInto(b []byte, v any) bool { return json.Unmarshal(b, v) == nil }

// TestAIDraftsAcceptReadyEdges (UX7-T05s review): a ready draft being
// regenerated is left in place (not accepted, not failed); a business refusal
// is listed in failed while another error is a 500; a course deleted mid-loop
// is a 404 and stops the loop.
func TestAIDraftsAcceptReadyEdges(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String() + "/ai/drafts"
	prof := w.A.Professor.ID
	mk := func(pos int, prompt string) uuid.UUID {
		id := f.seedDraft(t, prof, course, pos, "true_false", prompt, `{}`, `{"value":true}`)
		f.seedStatus(t, id, "ready", `[]`)
		return id
	}
	type res struct {
		Accepted int         `json:"accepted"`
		Failed   []uuid.UUID `json:"failed"`
	}
	busy, plain := mk(0, "En régénération"), mk(1, "Normal")
	req := db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, course_id, kind, key_source, key_id, provider, model) VALUES ($1, $2, $3, 'generate', 'professor', $4, 'openai', 'm')`, req, prof, course, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO ai_generations (request_id, owner_id, course_id, topic, kinds, count, language, replaces_draft_id) VALUES ($1, $2, $3, 't', ARRAY['true_false'], 1, 'fr', $4)`, req, prof, course, busy); err != nil {
		t.Fatal(err)
	}
	if r := decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA)); r.Accepted != 1 || len(r.Failed) != 0 {
		t.Fatalf("with a regeneration in flight: %+v", r)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts WHERE id = $1`, busy).Scan(&n); err != nil || n != 1 {
		t.Errorf("the regenerating draft stays: %d", n)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_question_drafts WHERE id = $1`, plain).Scan(&n); err != nil || n != 0 {
		t.Errorf("the other draft is accepted: %d", n)
	}
	// Settled, it is acceptable again.
	if _, err := f.owner.Exec(ctx, `UPDATE ai_requests SET status = 'failed', error_code = 'ai_timeout', finished_at = now() WHERE id = $1`, req); err != nil {
		t.Fatal(err)
	}
	if r := decode[res](t, f.do("POST", base+"/accept-ready", "", w.ProfA)); r.Accepted != 1 {
		t.Fatalf("settled: %+v", r)
	}

	// The course goes during the loop (a trigger deletes it once the first
	// question exists): the next draft's transaction finds no course: 404.
	for i := 0; i < 2; i++ {
		mk(2+i, "Piège "+uuid.NewString())
	}
	if _, err := f.owner.Exec(ctx, `
		CREATE FUNCTION tmp_drop_course() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$
		BEGIN DELETE FROM questions WHERE course_id = NEW.course_id; DELETE FROM courses WHERE id = NEW.course_id; RETURN NULL; END $$;
		CREATE TRIGGER tmp_drop_course AFTER INSERT ON questions FOR EACH ROW EXECUTE FUNCTION tmp_drop_course()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = f.owner.Exec(context.Background(), `DROP TRIGGER IF EXISTS tmp_drop_course ON questions; DROP FUNCTION IF EXISTS tmp_drop_course()`)
	})
	if rec := f.do("POST", base+"/accept-ready", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("course gone mid-loop: %d %s", rec.Code, rec.Body)
	}
}
