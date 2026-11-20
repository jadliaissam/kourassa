package quizzes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

// moreQuestions adds n true/false questions to the class's course.
func (f fixture) moreQuestions(t *testing.T, class uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	var course uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT course_id FROM classes WHERE id = $1`, class).Scan(&course); err != nil {
		t.Fatal(err)
	}
	var out []uuid.UUID
	for i := 0; i < n; i++ {
		id := db.NewID()
		if _, err := f.owner.Exec(context.Background(), `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key) VALUES ($1, $2, $3, 'true_false', $4, '{"value":true}')`,
			id, course, f.w.A.Professor.ID, fmt.Sprintf("P%d", i)); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
}

func pool(title string, pick int, points float64, ids ...uuid.UUID) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = fmt.Sprintf("%q", id)
	}
	return fmt.Sprintf(`{"pool":{"title":%q,"pick_count":%d,"points":%v,"question_ids":[%s]}}`, title, pick, points, strings.Join(quoted, ","))
}

func fixed(id uuid.UUID, points float64) string {
	return fmt.Sprintf(`{"question_id":%q,"points":%v}`, id, points)
}

// TestQuizPools (M10-T01a): the layout holds hand-picked questions and
// draws; the totals count what an attempt holds; the checks, the locks, the
// publish rule, the access rules and the org RLS.
func TestQuizPools(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, _, qs := f.setup(t)
	cands := f.moreQuestions(t, class, 12)
	root := "/app/classes/" + class.String() + "/quizzes"
	z := quiz(t, f.do("POST", root, `{"title":"Examen"}`, w.ProfA))
	one := root + "/" + z.ID.String()
	put := func(entries ...string) *httptest.ResponseRecorder {
		return f.do("PUT", one+"/items", `{"items":[`+strings.Join(entries, ",")+`]}`, w.ProfA)
	}

	// The layout in order: a question, a 5-of-12 draw at 1.5 points, a question.
	rec := put(fixed(qs[0], 2), pool("Tirage A", 5, 1.5, cands...), fixed(qs[1], 1))
	z = quiz(t, rec)
	if rec.Code != http.StatusOK || len(z.Items) != 2 || len(z.Pools) != 1 || z.Pools[0].Title != "Tirage A" || z.Pools[0].PickCount != 5 ||
		z.Pools[0].Points != 1.5 || z.Pools[0].Position != 1 || len(z.Pools[0].Questions) != 12 || z.Items[1].QuestionID != qs[1] ||
		z.Questions != 7 || z.MaxPoints != 10.5 {
		t.Fatalf("layout: %d %s", rec.Code, rec.Body)
	}
	if z.Pools[0].Questions[0].QuestionID != cands[0] || z.Pools[0].Questions[11].QuestionID != cands[11] || z.Pools[0].Questions[0].Excerpt != "P0" {
		t.Errorf("candidates not in the order picked: %+v", z.Pools[0].Questions[:2])
	}
	if strings.Contains(rec.Body.String(), `"answer`) || strings.Contains(rec.Body.String(), `"value"`) {
		t.Errorf("the builder shows a key: %s", rec.Body)
	}
	// The list counts what an attempt holds.
	var list struct{ Quizzes []quizzes.Summary }
	decode(t, f.do("GET", root, "", w.ProfA), &list)
	if len(list.Quizzes) != 1 || list.Quizzes[0].Questions != 7 || list.Quizzes[0].MaxPoints != 10.5 {
		t.Errorf("list: %+v", list.Quizzes)
	}
	// A body of questions only still works, and drops the draws.
	if z = quiz(t, put(fixed(qs[0], 1))); len(z.Pools) != 0 || z.MaxPoints != 1 || z.Questions != 1 {
		t.Errorf("questions only: %+v", z)
	}
	var n int
	_ = f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM assessment_pools) + (SELECT count(*) FROM assessment_pool_questions)`).Scan(&n)
	if n != 0 {
		t.Errorf("%d draw rows left after a layout without draws", n)
	}
	z = quiz(t, put(pool("", 3, 2, cands[:6]...), pool("B", 1, 1, cands[6:8]...), fixed(qs[2], 1)))
	if len(z.Pools) != 2 || z.Pools[0].Position != 0 || z.Pools[1].Position != 1 || z.Items[0].QuestionID != qs[2] || z.MaxPoints != 8 || z.Questions != 5 {
		t.Fatalf("two draws: %+v", z)
	}

	// Removing an item closes the gap in the layout, draws included.
	put(fixed(qs[0], 1), pool("T", 2, 1, cands[:3]...), fixed(qs[1], 1))
	z = quiz(t, f.do("DELETE", one+"/items/"+qs[0].String(), "", w.ProfA))
	if len(z.Items) != 1 || len(z.Pools) != 1 || z.Pools[0].Position != 0 || z.Questions != 3 || z.MaxPoints != 3 {
		t.Errorf("after removing an item: %+v", z)
	}
	var itemPos int
	_ = f.owner.QueryRow(ctx, `SELECT position FROM assessment_items WHERE question_id = $1`, qs[1]).Scan(&itemPos)
	if itemPos != 1 {
		t.Errorf("the item after the draw is at %d, want 1", itemPos)
	}
	z = quiz(t, put(pool("", 3, 2, cands[:6]...), pool("B", 1, 1, cands[6:8]...), fixed(qs[2], 1)))

	// Checks.
	over := make([]uuid.UUID, 201)
	for i := range over {
		over[i] = uuid.New()
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = pool("", 1, 1, uuid.New())
	}
	hundredOne := make([]uuid.UUID, 101)
	for i := range hundredOne {
		hundredOne[i] = uuid.New()
	}
	for name, tc := range map[string]struct {
		rec  *httptest.ResponseRecorder
		code string
	}{
		"a question in two draws":             {put(pool("", 1, 1, cands[0], cands[1]), pool("", 1, 1, cands[1], cands[2])), "invalid_items"},
		"a question in the items and a draw":  {put(fixed(cands[0], 1), pool("", 1, 1, cands[0], cands[1])), "invalid_items"},
		"an entry both a question and a draw": {put(fmt.Sprintf(`{"question_id":%q,"points":1,"pool":{"pick_count":1,"points":1,"question_ids":[%q]}}`, qs[0], cands[0])), "invalid_items"},
		"a question twice in a draw":          {put(pool("", 1, 1, cands[0], cands[0])), "invalid_items"},
		"another course's question":           {put(pool("", 1, 1, cands[0], qs[3])), "invalid_items"},
		"an unknown candidate":                {put(pool("", 1, 1, cands[0], uuid.New())), "invalid_items"},
		"more drawn than candidates":          {put(pool("", 3, 1, cands[0], cands[1])), "invalid_pool"},
		"drawing none":                        {put(pool("", 0, 1, cands[0], cands[1])), "invalid_pool"},
		"no candidates":                       {put(pool("", 1, 1)), "invalid_pool"},
		"201 candidates":                      {put(pool("", 1, 1, over...)), "invalid_pool"},
		"a long title":                        {put(pool(strings.Repeat("x", 61), 1, 1, cands[0])), "invalid_pool"},
		"a two-line title":                    {put(pool("a\nb", 1, 1, cands[0])), "invalid_pool"},
		"zero points":                         {put(pool("", 1, 0, cands[0])), "invalid_points"},
		"fine points":                         {put(pool("", 1, 0.125, cands[0])), "invalid_points"},
		"21 draws":                            {put(many...), "too_many_items"},
		"over 100 drawn":                      {put(pool("", 101, 1, hundredOne...)), "too_many_items"},
	} {
		if tc.rec.Code != http.StatusBadRequest || errCode(tc.rec) != tc.code {
			t.Errorf("%s: %d %s", name, tc.rec.Code, tc.rec.Body)
		}
	}
	// A refusal changes nothing (the whole save is one transaction).
	if z = quiz(t, f.do("GET", one, "", w.ProfA)); len(z.Pools) != 2 || z.MaxPoints != 8 {
		t.Errorf("a refused save changed the layout: %+v", z)
	}
	// Items and draws together up to 100 drawn.
	if rec := put(fixed(qs[0], 1), pool("", 99, 1, hundredOne[:99]...)); errCode(rec) != "invalid_items" {
		t.Errorf("99 + 1 with unknown candidates: %d %s", rec.Code, rec.Body)
	}
	if rec := put(fixed(qs[0], 1), pool("", 100, 1, hundredOne[:100]...)); errCode(rec) != "too_many_items" {
		t.Errorf("100 + 1: %d %s", rec.Code, rec.Body)
	}

	// A quiz of a draw only: published, draws locked once open.
	f.do("PUT", one, body("Examen", "null", "2026-04-06T10:00", "2026-04-06T12:00", "20", 1), w.ProfA)
	if z = quiz(t, put(pool("Seul", 4, 2.5, cands[:8]...))); z.Questions != 4 || z.MaxPoints != 10 {
		t.Fatalf("a draw only: %+v", z)
	}
	// A draw cannot be short at publish (the database holds fewer candidates).
	var pid uuid.UUID
	_ = f.owner.QueryRow(ctx, `SELECT id FROM assessment_pools`).Scan(&pid)
	if _, err := f.owner.Exec(ctx, `DELETE FROM assessment_pool_questions WHERE pool_id = $1 AND question_id = ANY($2)`, pid, cands[:6]); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "pool_too_small" {
		t.Errorf("publish a short draw: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO assessment_pool_questions (pool_id, org_id, question_id, position) SELECT $1, $2, x, 10 FROM unnest($3::uuid[]) x`,
		pid, w.A.Org.ID, cands[:6]); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("POST", one+"/publish", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	// Scheduled: kept at least one entry (a draw counts); the draw still edits.
	if rec := put(); rec.Code != http.StatusConflict || errCode(rec) != "no_questions" {
		t.Errorf("emptying a scheduled quiz: %d %s", rec.Code, rec.Body)
	}
	if rec := put(pool("Seul", 2, 1, cands[:3]...)); rec.Code != http.StatusOK {
		t.Errorf("a scheduled quiz's draw edit: %d %s", rec.Code, rec.Body)
	}
	*f.now = time.Date(2026, 4, 6, 10, 0, 0, 0, time.UTC) // inside the window
	if z = quiz(t, f.do("GET", one, "", w.ProfA)); z.State != quizzes.Open {
		t.Fatalf("not open: %+v", z)
	}
	if rec := put(pool("Seul", 1, 1, cands[:3]...)); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("draws of an open quiz: %d %s", rec.Code, rec.Body)
	}

	// The audit: counts only.
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'quiz.items_set' AND target_id = $1 ORDER BY at DESC LIMIT 1`, z.ID).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"pools": 1`) || !strings.Contains(meta, `"drawn": 2`) || !strings.Contains(meta, `"count": 0`) {
		t.Errorf("audit meta %q: %v", meta, err)
	}

	// Access: the same rules as the items.
	for name, req := range map[string]struct {
		c            *http.Cookie
		method, path string
		code         int
	}{
		"another professor reads":     {w.ProfB, "GET", one, http.StatusNotFound},
		"another professor saves":     {w.ProfB, "PUT", one + "/items", http.StatusNotFound},
		"a student":                   {w.StudentAC, "PUT", one + "/items", http.StatusForbidden},
		"the admin":                   {w.AdminC, "PUT", one + "/items", http.StatusForbidden},
		"an impersonation saves":      {w.ImpersonatingA, "PUT", one + "/items", http.StatusForbidden},
		"an impersonation reads":      {w.ImpersonatingA, "GET", one, http.StatusOK},
		"a student reads the builder": {w.StudentAC, "GET", one, http.StatusForbidden},
	} {
		if rec := f.do(req.method, req.path, `{"items":[]}`, req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Another professor's quiz never shows its draws to a read of theirs.
	if rec := f.do("GET", one, "", w.ProfB); strings.Contains(rec.Body.String(), "Seul") {
		t.Errorf("draw leaked: %s", rec.Body)
	}
	// Org RLS: another org sees none of the rows, the owner's org sees them.
	for _, table := range []string{"assessment_pools", "assessment_pool_questions"} {
		seen, own := -1, -1
		if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, OrgID: w.B.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&seen)
		}); err != nil || seen != 0 {
			t.Errorf("org B sees %d rows of %s (%v)", seen, table, err)
		}
		if err := db.InTx(ctx, f.api, db.Scope{AccountID: w.A.Professor.ID, OrgID: w.A.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&own)
		}); err != nil || own == 0 {
			t.Errorf("org A sees %d rows of %s (%v)", own, table, err)
		}
		// Nor can org B write one for org A.
		err := db.InTx(ctx, f.api, db.Scope{AccountID: w.B.Professor.ID, OrgID: w.B.Org.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
			if table == "assessment_pools" {
				_, err := tx.Exec(ctx, `INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, pick_count, points, position) VALUES ($1, $2, $3, $4, 1, 1, 0)`,
					uuid.New(), z.ID, w.A.Org.ID, class)
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO assessment_pool_questions (pool_id, org_id, question_id) VALUES ($1, $2, $3)`, pid, w.A.Org.ID, cands[0])
			return err
		})
		if err == nil {
			t.Errorf("org B wrote a row of %s for org A", table)
		}
	}
}

// courseOf is a class's course.
func (f fixture) courseOf(t *testing.T, class uuid.UUID) uuid.UUID {
	t.Helper()
	var c uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT course_id FROM classes WHERE id = $1`, class).Scan(&c); err != nil {
		t.Fatal(err)
	}
	return c
}

// layoutOf is a quiz's layout from the database: "i:<question>" and
// "p:<title>:<n candidates>" in position order.
func (f fixture) layoutOf(t *testing.T, quizID uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `
		SELECT position, 'i:' || question_id::text FROM assessment_items WHERE assessment_id = $1
		UNION ALL
		SELECT p.position, 'p:' || p.title || ':' || (SELECT count(*) FROM assessment_pool_questions c WHERE c.pool_id = p.id) FROM assessment_pools p WHERE p.assessment_id = $1
		ORDER BY 1`, quizID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for pos := 0; rows.Next(); pos++ {
		var p int
		var s string
		if err := rows.Scan(&p, &s); err != nil {
			t.Fatal(err)
		}
		if p != pos {
			t.Errorf("positions are not closed up: %d at %d", p, pos)
		}
		out = append(out, s)
	}
	return out
}

// TestPoolsImport (M10-T01b): an import copies draws with their candidates
// mapped by origin as items are, in the layout's order; a second import and
// a chain copy no question twice; a retired candidate is left out and a
// draw left short is copied as a draft and refused at publish.
func TestPoolsImport(t *testing.T) {
	f := newFixture(t)
	w := f.importWorld(t)
	extra := f.moreQuestions(t, w.src, 2)
	root := "/app/classes/" + w.src.String() + "/quizzes"
	src := quiz(t, f.do("POST", root, `{"title":"Tirage"}`, f.w.ProfA)).ID
	layout := `{"items":[` + pool("A", 2, 1.5, w.q2, w.q3, extra[0]) + `,` + fixed(w.q1, 1) + `,` + pool("B", 1, 2, extra[1]) + `]}`
	if rec := f.do("PUT", root+"/"+src.String()+"/items", layout, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("layout: %d %s", rec.Code, rec.Body)
	}
	// The same course: the same questions, the layout kept, nothing copied.
	rec, out := f.importQuizzes(t, w.same, w.src, src)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 5, Pools: 2}) {
		t.Fatalf("same course: %d %s", rec.Code, rec.Body)
	}
	if got := out.Quizzes[0]; got.MaxPoints != 6 || got.Questions != 4 {
		t.Errorf("imported totals: %+v", got)
	}
	if got := strings.Join(f.layoutOf(t, out.Quizzes[0].ID), ","); got != "p:A:3,i:"+w.q1.String()+",p:B:1" {
		t.Errorf("same course layout: %s", got)
	}
	// Another course: the candidates are copied once, by origin.
	bank := func(course uuid.UUID) int {
		return f.count(t, `SELECT count(*) FROM questions WHERE course_id = $1`, course)
	}
	before := bank(w.c2)
	rec, out = f.importQuizzes(t, w.other, w.src, src)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsCopied: 5, Pools: 2}) || bank(w.c2) != before+5 {
		t.Fatalf("other course: %d %s", rec.Code, rec.Body)
	}
	newQuiz := out.Quizzes[0].ID
	if got := strings.Join(f.layoutOf(t, newQuiz), ","); got != "p:A:3,i:"+f.copyOf(t, w.c2, w.q1).String()+",p:B:1" {
		t.Errorf("other course layout: %s", got)
	}
	if n := f.count(t, `SELECT count(*) FROM assessment_pool_questions c JOIN assessment_pools p ON p.id = c.pool_id JOIN questions q ON q.id = c.question_id
		WHERE p.assessment_id = $1 AND q.course_id = $2 AND q.copied_from IS NOT NULL`, newQuiz, w.c2); n != 4 {
		t.Errorf("candidates that are copies in the target course: %d", n)
	}
	// A second import copies nothing.
	rec, out = f.importQuizzes(t, w.other, w.src, src)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 5, Pools: 2}) || bank(w.c2) != before+5 {
		t.Fatalf("second import: %d %s, bank %d", rec.Code, rec.Body, bank(w.c2))
	}
	// A chain: the copy's copy names the origin and nothing is copied twice.
	c3 := f.course(t, w.prof, "Réseaux")
	third := f.class(t, w.org, w.prof, c3, w.semA, "M2")
	rec, out = f.importQuizzes(t, third, w.other, newQuiz)
	if rec.Code != http.StatusCreated || out.Copied.QuestionsCopied != 5 {
		t.Fatalf("B to C: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM questions c WHERE c.course_id = $1 AND NOT EXISTS (SELECT 1 FROM questions o WHERE o.id = c.copied_from AND o.course_id = $2)`, c3, w.c1); n != 0 {
		t.Errorf("%d copies in C do not name an origin of course A", n)
	}
	before = bank(w.c1)
	if rec, out = f.importQuizzes(t, w.same, third, out.Quizzes[0].ID); rec.Code != http.StatusCreated || out.Copied.QuestionsCopied != 0 || bank(w.c1) != before {
		t.Errorf("C to A: %d %s", rec.Code, rec.Body)
	}

	// A retired candidate is left out; a draw left short is a draft that
	// refuses its publish; a draw with no candidate left is still copied.
	if _, err := f.owner.Exec(context.Background(), `UPDATE questions SET retired_at = now() WHERE id = ANY($1)`, []uuid.UUID{w.q2, w.q3, extra[1]}); err != nil {
		t.Fatal(err)
	}
	rec, out = f.importQuizzes(t, w.same, w.src, src)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 2, ItemsLeftOut: 3, Pools: 2, PoolsShort: 2}) {
		t.Fatalf("retired: %d %s", rec.Code, rec.Body)
	}
	short := out.Quizzes[0].ID
	if got := strings.Join(f.layoutOf(t, short), ","); got != "p:A:1,i:"+w.q1.String()+",p:B:0" {
		t.Errorf("short layout: %s", got)
	}
	if rec := f.do("POST", "/app/classes/"+w.same.String()+"/quizzes/"+short.String()+"/publish", "", f.w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "pool_too_small" {
		t.Errorf("publish a short copy: %d %s", rec.Code, rec.Body)
	}
	// The audit counts the draws and the short ones.
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'quiz.imported' ORDER BY at DESC, id DESC LIMIT 1`).Scan(&meta); err != nil ||
		!strings.Contains(meta, `"pools_short": 2`) && !strings.Contains(meta, `"pools_short":2`) {
		t.Errorf("audit meta %s: %v", meta, err)
	}
}

// TestPoolsUsesAndRemoval (M10-T01b): the uses list finds a question that is
// only a candidate; taking a candidate out of a draw works until the draw
// would hold fewer than it picks (409 pool_too_small); deleting a candidate
// from the bank is refused (409 question_in_use) while a draw holds it, and
// goes through once it is out; retiring keeps it in the draw.
func TestPoolsUsesAndRemoval(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, qs := f.setup(t)
	cands := f.moreQuestions(t, class, 4)
	course := f.courseOf(t, class)
	root := "/app/classes/" + class.String() + "/quizzes"
	one := root + "/" + quiz(t, f.do("POST", root, `{"title":"Tirage"}`, w.ProfA)).ID.String()
	if rec := f.do("PUT", one+"/items", `{"items":[`+fixed(qs[0], 1)+`,`+pool("", 2, 1, cands...)+`]}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("layout: %d %s", rec.Code, rec.Body)
	}
	bankPath := "/app/courses/" + course.String() + "/questions/"
	uses := func(q uuid.UUID) int {
		var v struct {
			Uses []struct {
				QuizID uuid.UUID `json:"quiz_id"`
			}
		}
		rec := f.do("GET", bankPath+q.String()+"/uses", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("uses: %d %s", rec.Code, rec.Body)
		}
		decode(t, rec, &v)
		return len(v.Uses)
	}
	if uses(cands[0]) != 1 || uses(qs[0]) != 1 || uses(qs[1]) != 0 {
		t.Errorf("uses: candidate %d, item %d, unused %d", uses(cands[0]), uses(qs[0]), uses(qs[1]))
	}
	// The bank's delete is refused while the draw holds it; retiring is allowed and keeps it.
	if rec := f.do("DELETE", bankPath+cands[0].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "question_in_use" {
		t.Errorf("delete a candidate: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", bankPath+cands[3].String()+"/retire", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("retire a candidate: %d %s", rec.Code, rec.Body)
	}
	if uses(cands[3]) != 1 || f.count(t, `SELECT count(*) FROM assessment_pool_questions WHERE question_id = $1`, cands[3]) != 1 {
		t.Error("a retired candidate left its draw")
	}
	// Taking a candidate out changes the quiz: its updated_at moves.
	if _, err := f.owner.Exec(context.Background(), `UPDATE assessments SET updated_at = '2000-01-01' WHERE class_id = $1`, class); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if n := f.count(t, `SELECT count(*) FROM assessments WHERE class_id = $1 AND updated_at > '2001-01-01'`, class); n != 1 {
			t.Errorf("removing a candidate did not touch updated_at")
		}
	}()
	// Taking candidates out: 4 -> 3 -> 2, then the draw (picks 2) is held.
	for _, c := range cands[:2] {
		rec := f.do("DELETE", one+"/items/"+c.String(), "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("take out %s: %d %s", c, rec.Code, rec.Body)
		}
	}
	if rec := f.do("DELETE", one+"/items/"+cands[2].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "pool_too_small" {
		t.Errorf("take a draw below its pick count: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM assessment_pool_questions`); n != 2 {
		t.Errorf("%d candidates left, want 2", n)
	}
	got := quiz(t, f.do("GET", one, "", w.ProfA))
	if got.MaxPoints != 3 || got.Questions != 3 {
		t.Errorf("totals after removals: %+v", got)
	}
	if uses(cands[0]) != 0 {
		t.Error("a removed candidate is still listed in use")
	}
	if rec := f.do("DELETE", bankPath+cands[0].String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("delete a removed candidate: %d %s", rec.Code, rec.Body)
	}
	// An unknown question is still 404; another professor's quiz 404; an open quiz is locked.
	if rec := f.do("DELETE", one+"/items/"+db.NewID().String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown question: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", one+"/items/"+cands[2].String(), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d %s", rec.Code, rec.Body)
	}
	// Once open, the draws are locked: even a spare candidate stays.
	if _, err := f.owner.Exec(context.Background(), `UPDATE assessments SET state = 'open', opens_at = '2000-01-01', closes_at = '2100-01-01' WHERE class_id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("DELETE", one+"/items/"+cands[2].String(), "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "quiz_locked" {
		t.Errorf("take out of a published quiz: %d %s", rec.Code, rec.Body)
	}
}

// TestPoolsImportEdges (M10-T01b): a candidate whose origin another candidate
// already stands for is left out and counted; a retired question joins no
// new draw but stays in one that has it; an item left out between two draws
// leaves one closed-up sequence for items and draws.
func TestPoolsImportEdges(t *testing.T) {
	f := newFixture(t)
	w := f.importWorld(t)
	ctx := context.Background()
	root := "/app/classes/" + w.src.String() + "/quizzes"
	newQuiz := func(title, layout string) (uuid.UUID, *httptest.ResponseRecorder) {
		id := quiz(t, f.do("POST", root, fmt.Sprintf(`{"title":%q}`, title), f.w.ProfA)).ID
		return id, f.do("PUT", root+"/"+id.String()+"/items", `{"items":[`+layout+`]}`, f.w.ProfA)
	}
	// (a) Two candidates of one origin (two copies of q1 in the source course).
	dup := f.moreQuestions(t, w.src, 2)
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET copied_from = $1 WHERE id = ANY($2)`, w.q1, dup); err != nil {
		t.Fatal(err)
	}
	a, rec := newQuiz("Doublons", pool("D", 1, 1, w.q2, dup[0], dup[1]))
	if rec.Code != http.StatusOK {
		t.Fatalf("layout a: %d %s", rec.Code, rec.Body)
	}
	rec, out := f.importQuizzes(t, w.other, w.src, a)
	if rec.Code != http.StatusCreated || out.Copied.ItemsLeftOut != 1 || out.Copied.Pools != 1 || out.Copied.PoolsShort != 0 {
		t.Fatalf("same origin: %d %s", rec.Code, rec.Body)
	}
	if got := strings.Join(f.layoutOf(t, out.Quizzes[0].ID), ","); got != "p:D:2" {
		t.Errorf("same origin layout: %s", got)
	}
	// (b) A retired question joins no new draw; one already there is kept by a re-save.
	r := f.moreQuestions(t, w.src, 3)
	layout := pool("R", 1, 1, r[0], r[1], r[2])
	b, rec := newQuiz("Retirée", layout)
	if rec.Code != http.StatusOK {
		t.Fatalf("layout b: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET retired_at = now() WHERE id = $1`, r[2]); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("PUT", root+"/"+b.String()+"/items", `{"items":[`+layout+`]}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("re-save with a retired candidate: %d %s", rec.Code, rec.Body)
	}
	if got := f.count(t, `SELECT count(*) FROM assessment_pool_questions c JOIN assessment_pools p ON p.id = c.pool_id WHERE p.assessment_id = $1`, b); got != 3 {
		t.Errorf("a re-save lost candidates: %d", got)
	}
	if _, rec := newQuiz("Nouvelle", pool("N", 1, 1, r[0], r[2])); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_items" {
		t.Errorf("retired question in a new draw: %d %s", rec.Code, rec.Body)
	}
	// (c) draw, item (retired: left out), draw, item: one sequence.
	e := f.moreQuestions(t, w.src, 4)
	c, rec := newQuiz("Mélange", pool("A", 1, 1, e[0], e[1])+","+fixed(w.q3, 1)+","+pool("B", 1, 1, e[2], e[3])+","+fixed(w.q1, 1))
	if rec.Code != http.StatusOK {
		t.Fatalf("layout c: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET retired_at = now() WHERE id = $1`, w.q3); err != nil {
		t.Fatal(err)
	}
	for _, target := range []uuid.UUID{w.same, w.other} {
		rec, out = f.importQuizzes(t, target, w.src, c)
		if rec.Code != http.StatusCreated || out.Copied.ItemsLeftOut != 1 || out.Copied.Pools != 2 {
			t.Fatalf("mixed import: %d %s", rec.Code, rec.Body)
		}
		got := f.layoutOf(t, out.Quizzes[0].ID) // also checks the positions are 0, 1, 2
		if len(got) != 3 || got[0] != "p:A:2" || got[1] != "p:B:2" || !strings.HasPrefix(got[2], "i:") {
			t.Errorf("mixed layout: %v", got)
		}
	}
}
