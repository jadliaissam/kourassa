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

	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

// importWorld is professor A's: course c1 (questions q1, q2, q3; q3's prompt
// shows the course file img) and course c2 (question qx); classes src and
// same of c1, other of c2, all in org A.
type importWorld struct {
	c1, c2            uuid.UUID
	q1, q2, q3, qx    uuid.UUID
	img               uuid.UUID
	src, same, other  uuid.UUID
	member            uuid.UUID // an active student of src
	semA              uuid.UUID
	category          uuid.UUID // a grade category of src
	prof, org         uuid.UUID
	courseB, semOrgB  uuid.UUID
	classB, classAInB uuid.UUID // professor B's class in org B; professor A's class in org B
}

func (f fixture) semester(t *testing.T, org uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return sem.ID
}

func (f fixture) class(t *testing.T, org, owner, course, sem uuid.UUID, title string) uuid.UUID {
	t.Helper()
	code, err := classes.NewJoinCode()
	if err != nil {
		t.Fatal(err)
	}
	cl, err := dbq.New(f.owner).CreateClass(context.Background(), dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course, SemesterID: sem, OwnerID: owner,
		Title: title, JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return cl.ID
}

func (f fixture) course(t *testing.T, owner uuid.UUID, title string) uuid.UUID {
	t.Helper()
	c, err := dbq.New(f.owner).CreateCourse(context.Background(), dbq.CreateCourseParams{ID: db.NewID(), OwnerID: owner, Title: title, Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (f fixture) question(t *testing.T, course, owner uuid.UUID, prompt string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags)
		VALUES ($1, $2, $3, 'single', $4, '{"choices":[{"id":"c-a","text":"A"},{"id":"c-b","text":"B"}]}', '{"correct":["c-b"]}', 1.5, '{algo,tri}')`,
		id, course, owner, prompt); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f fixture) importWorld(t *testing.T) importWorld {
	t.Helper()
	ctx := context.Background()
	w := importWorld{prof: f.w.A.Professor.ID, org: f.w.A.Org.ID}
	w.c1, w.c2 = f.course(t, w.prof, "Algo"), f.course(t, w.prof, "Systèmes")
	// A course file of c1, shown by q3's prompt.
	w.img = db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO files (id, owner_kind, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
		VALUES ($1, 'professor', $2, 'course_file', $3, 'fig.png', 'image/png', 10, 1, now())`, w.img, w.prof, "test/"+w.img.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO course_files (course_id, owner_id, file_id) VALUES ($1, $2, $3)`, w.c1, w.prof, w.img); err != nil {
		t.Fatal(err)
	}
	w.q1, w.q2 = f.question(t, w.c1, w.prof, "Q1"), f.question(t, w.c1, w.prof, "Q2")
	w.q3 = f.question(t, w.c1, w.prof, "Q3 ![fig](/app/files/"+w.img.String()+")")
	w.qx = f.question(t, w.c2, w.prof, "QX")
	w.semA = f.semester(t, w.org)
	w.src = f.class(t, w.org, w.prof, w.c1, w.semA, "L3 A")
	w.same = f.class(t, w.org, w.prof, w.c1, w.semA, "L3 B")
	w.other = f.class(t, w.org, w.prof, w.c2, w.semA, "M1")
	w.member = db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, w.member, w.org, w.src, f.w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	w.category = db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES ($1, $2, $3, 'Quiz', 1, 0)`, w.category, w.org, w.src); err != nil {
		t.Fatal(err)
	}
	// Professor B's class in org B, and professor A's own class in org B.
	w.semOrgB = f.semester(t, f.w.B.Org.ID)
	w.courseB = f.course(t, f.w.B.Professor.ID, "Autre")
	w.classB = f.class(t, f.w.B.Org.ID, f.w.B.Professor.ID, w.courseB, w.semOrgB, "B")
	w.classAInB = f.class(t, f.w.B.Org.ID, w.prof, w.c1, w.semOrgB, "A in B")
	return w
}

type importResp struct {
	Quizzes []quizzes.Summary `json:"quizzes"`
	Copied  quizzes.Imported  `json:"copied"`
}

func (f fixture) importQuizzes(t *testing.T, target, source uuid.UUID, ids ...uuid.UUID) (*httptest.ResponseRecorder, importResp) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"source_class_id": source, "quiz_ids": ids})
	rec := f.do("POST", "/app/classes/"+target.String()+"/quizzes/import", string(b), f.w.ProfA)
	var v importResp
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return rec, v
}

// newQuiz builds a quiz in class through the API: its items (question,
// points), then settings when given.
func (f fixture) newQuiz(t *testing.T, class uuid.UUID, title string, items [][2]any, settings string) uuid.UUID {
	t.Helper()
	root := "/app/classes/" + class.String() + "/quizzes"
	rec := f.do("POST", root, fmt.Sprintf(`{"title":%q}`, title), f.w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %s: %d %s", title, rec.Code, rec.Body)
	}
	id := quiz(t, rec).ID
	var parts []string
	for _, it := range items {
		parts = append(parts, fmt.Sprintf(`{"question_id":%q,"points":%v}`, it[0], it[1]))
	}
	if rec := f.do("PUT", root+"/"+id.String()+"/items", `{"items":[`+strings.Join(parts, ",")+`]}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("items %s: %d %s", title, rec.Code, rec.Body)
	}
	if settings != "" {
		if rec := f.do("PUT", root+"/"+id.String(), settings, f.w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("settings %s: %d %s", title, rec.Code, rec.Body)
		}
	}
	return id
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// itemsOf is a quiz's items in order: question and points.
func (f fixture) itemsOf(t *testing.T, quiz uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT question_id::text || ' ' || points::text FROM assessment_items WHERE assessment_id = $1 ORDER BY position`, quiz)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func item(q uuid.UUID, points string) string { return q.String() + " " + points }

// copyOf is the question of course copied from q (none: uuid.Nil).
func (f fixture) copyOf(t *testing.T, course, q uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	_ = f.owner.QueryRow(context.Background(), `SELECT id FROM questions WHERE course_id = $1 AND copied_from = $2`, course, q).Scan(&id)
	return id
}

// TestQuizImport: quizzes imported from another class are new drafts with
// the source's rules and items, no window, category, extensions or
// attempts; another course's questions are copied once into the target's
// bank (copied_from, prompt images shared), never twice; a copy brought back
// reuses its original; retired questions are left out.
func TestQuizImport(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.importWorld(t)
	// Quiz A: published, with a category, rules and an extension. Quiz B: a draft sharing q3.
	settingsA := fmt.Sprintf(`{"title":"Quiz A","category_id":%q,"opens_at":"2026-04-07T10:00","closes_at":"2026-04-07T12:00","time_limit_minutes":20,"max_attempts":3,
		"scoring_policy":"last","navigation":"sequential","shuffle_questions":false,"shuffle_choices":true,"score_rounding":0.5}`, w.category)
	qa := f.newQuiz(t, w.src, "Quiz A", [][2]any{{w.q3, 2}, {w.q1, 1.25}}, settingsA)
	srcRoot := "/app/classes/" + w.src.String() + "/quizzes/"
	if rec := f.do("PUT", srcRoot+qa.String()+"/extensions/"+w.member.String(), `{"minutes":10}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("extension: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", srcRoot+qa.String()+"/publish", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("publish: %d %s", rec.Code, rec.Body)
	}
	// Its review (M5-T06): the key, with the rubric's detail.
	if rec := f.do("PUT", srcRoot+qa.String()+"/review", `{"review_mode":"key","show_rubric":true}`, f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("review: %d %s", rec.Code, rec.Body)
	}
	qb := f.newQuiz(t, w.src, "Quiz B", [][2]any{{w.q2, 1}, {w.q3, 4}}, "")
	bank := func(course uuid.UUID) int {
		return f.count(t, `SELECT count(*) FROM questions WHERE course_id = $1`, course)
	}
	refs := func() int { return f.count(t, `SELECT ref_count FROM files WHERE id = $1`, w.img) }

	// The same course: the same questions, nothing added to the bank.
	before := bank(w.c1)
	rec, out := f.importQuizzes(t, w.same, w.src, qa)
	if rec.Code != http.StatusCreated || len(out.Quizzes) != 1 || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 2}) {
		t.Fatalf("same course: %d %s", rec.Code, rec.Body)
	}
	if got := f.itemsOf(t, out.Quizzes[0].ID); strings.Join(got, ",") != item(w.q3, "2.00")+","+item(w.q1, "1.25") || bank(w.c1) != before {
		t.Errorf("same course items %v, bank %d -> %d", got, before, bank(w.c1))
	}

	// Another course: copies in the target's bank, the rules kept, dates cleared.
	rec, out = f.importQuizzes(t, w.other, w.src, qb, qa)
	if rec.Code != http.StatusCreated || len(out.Quizzes) != 2 || out.Copied != (quizzes.Imported{Quizzes: 2, QuestionsCopied: 3}) {
		t.Fatalf("other course: %d %s", rec.Code, rec.Body)
	}
	// Listed newest first as in the source: B (created last) first.
	if out.Quizzes[0].Title != "Quiz B" || out.Quizzes[1].Title != "Quiz A" {
		t.Errorf("order: %+v", out.Quizzes)
	}
	newA := out.Quizzes[1]
	if newA.State != quizzes.Draft || newA.OpensAt != nil || newA.ClosesAt != nil || newA.CategoryID != nil || newA.MaxPoints != 3.25 || newA.Questions != 2 ||
		newA.MaxAttempts != 3 || newA.TimeLimit == nil || *newA.TimeLimit != 20 {
		t.Errorf("imported quiz A: %+v", newA)
	}
	full := quiz(t, f.do("GET", "/app/classes/"+w.other.String()+"/quizzes/"+newA.ID.String(), "", f.w.ProfA))
	if full.ScoringPolicy != "last" || full.Navigation != "sequential" || full.ShuffleQuestions || !full.ShuffleChoices || full.ScoreRounding != 0.5 ||
		full.PublishedAt != nil || len(full.Extensions) != 0 || full.ReviewMode != "key" || !full.ShowRubric {
		t.Errorf("imported quiz A rules: %+v", full)
	}
	c1, c3, c2 := f.copyOf(t, w.c2, w.q1), f.copyOf(t, w.c2, w.q3), f.copyOf(t, w.c2, w.q2)
	if c1 == uuid.Nil || c2 == uuid.Nil || c3 == uuid.Nil {
		t.Fatalf("copies: %v %v %v", c1, c2, c3)
	}
	if got := f.itemsOf(t, newA.ID); strings.Join(got, ",") != item(c3, "2.00")+","+item(c1, "1.25") {
		t.Errorf("imported A items: %v", got)
	}
	if got := f.itemsOf(t, out.Quizzes[0].ID); strings.Join(got, ",") != item(c2, "1.00")+","+item(c3, "4.00") {
		t.Errorf("imported B items: %v", got)
	}
	// The copy is the question: kind, prompt, choices and key with their ids, points, tags.
	var same bool
	if err := f.owner.QueryRow(ctx, `SELECT s.kind = c.kind AND s.prompt_md = c.prompt_md AND s.data = c.data AND s.answer_key = c.answer_key
		AND s.default_points = c.default_points AND s.tags = c.tags AND c.owner_id = s.owner_id
		FROM questions s, questions c WHERE s.id = $1 AND c.id = $2`, w.q3, c3).Scan(&same); err != nil || !same {
		t.Errorf("the copy differs from its source: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM assessments a WHERE a.class_id = $1 AND (a.state <> 'draft' OR a.window_announced <> 'none'
		OR EXISTS (SELECT 1 FROM attempts t WHERE t.assessment_id = a.id) OR EXISTS (SELECT 1 FROM assessment_extensions e WHERE e.assessment_id = a.id))`, w.other); n != 0 {
		t.Errorf("imported quizzes with a state, attempts or extensions: %d", n)
	}
	// The image is shared with the target course: one link, one more reference.
	if n := f.count(t, `SELECT count(*) FROM course_files WHERE course_id = $1 AND file_id = $2`, w.c2, w.img); n != 1 || refs() != 2 {
		t.Errorf("image link %d, ref_count %d", n, refs())
	}

	// Again (and a quiz sharing q3 with A): nothing more in the bank or the files.
	before = bank(w.c2)
	rec, out = f.importQuizzes(t, w.other, w.src, qa, qb)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 2, QuestionsReused: 3}) || bank(w.c2) != before || refs() != 2 {
		t.Fatalf("re-import: %d %s, bank %d -> %d, refs %d", rec.Code, rec.Body, before, bank(w.c2), refs())
	}
	if n := f.count(t, `SELECT count(*) FROM (SELECT copied_from FROM questions WHERE course_id = $1 AND copied_from IS NOT NULL GROUP BY copied_from HAVING count(*) > 1) d`, w.c2); n != 0 {
		t.Errorf("duplicate copies: %d", n)
	}

	// A copy brought back home reuses its original; another question is copied.
	qc := f.newQuiz(t, w.other, "Quiz C", [][2]any{{c1, 1}, {w.qx, 2}}, "")
	before = bank(w.c1)
	rec, out = f.importQuizzes(t, w.same, w.other, qc)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsCopied: 1, QuestionsReused: 1}) || bank(w.c1) != before+1 {
		t.Fatalf("brought back: %d %s", rec.Code, rec.Body)
	}
	if got := f.itemsOf(t, out.Quizzes[0].ID); strings.Join(got, ",") != item(w.q1, "1.00")+","+item(f.copyOf(t, w.c1, w.qx), "2.00") {
		t.Errorf("brought back items: %v", got)
	}

	// Retired questions join no other quiz: left out, counted, nothing restored.
	if _, err := f.owner.Exec(ctx, `UPDATE questions SET retired_at = now() WHERE id = ANY($1)`, []uuid.UUID{w.q2, c3}); err != nil {
		t.Fatal(err)
	}
	rec, out = f.importQuizzes(t, w.same, w.src, qb)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 1, ItemsLeftOut: 1}) || out.Quizzes[0].Questions != 1 || out.Quizzes[0].MaxPoints != 4 {
		t.Errorf("retired in the source: %d %s", rec.Code, rec.Body)
	}
	before = bank(w.c2)
	rec, out = f.importQuizzes(t, w.other, w.src, qa)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 1, ItemsLeftOut: 1}) || bank(w.c2) != before {
		t.Errorf("its copy retired in the target: %d %s", rec.Code, rec.Body)
	}
	if got := f.itemsOf(t, out.Quizzes[0].ID); strings.Join(got, ",") != item(c1, "1.25") {
		t.Errorf("retired copy left out: %v", got)
	}
	if n := f.count(t, `SELECT count(*) FROM questions WHERE id = ANY($1) AND retired_at IS NULL`, []uuid.UUID{w.q2, c3}); n != 0 {
		t.Errorf("a retired question restored")
	}

	// An archived source is fine.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, w.src); err != nil {
		t.Fatal(err)
	}
	if rec, _ := f.importQuizzes(t, w.same, w.src, qa); rec.Code != http.StatusCreated {
		t.Errorf("from an archived class: %d %s", rec.Code, rec.Body)
	}

	// The audit: IDs and numbers only, on the target class's org.
	var meta string
	if err := f.owner.QueryRow(ctx, `SELECT meta::text FROM audit_log WHERE action = 'quiz.imported' AND org_id = $1 AND target_id = $2 ORDER BY at, id LIMIT 1`, w.org, w.same).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(meta), &m)
	if m["source_class"] != w.src.String() || m["quizzes"] != 1.0 || m["questions_reused"] != 2.0 || m["questions_copied"] != 0.0 || m["left_out"] != 0.0 || len(m) != 5 {
		t.Errorf("audit: %s", meta)
	}

	// The bank shows where a copy came from, in its list and its page.
	var list struct {
		Questions []struct {
			ID         uuid.UUID `json:"id"`
			CopiedFrom *struct {
				CourseID    uuid.UUID `json:"course_id"`
				CourseTitle string    `json:"course_title"`
			} `json:"copied_from"`
		} `json:"questions"`
	}
	rec = f.do("GET", "/app/courses/"+w.c2.String()+"/questions", "", f.w.ProfA)
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	from := map[uuid.UUID]string{}
	for _, x := range list.Questions {
		if x.CopiedFrom != nil {
			from[x.ID] = x.CopiedFrom.CourseTitle + " " + x.CopiedFrom.CourseID.String()
		}
	}
	if len(from) != 2 || from[c1] != "Algo "+w.c1.String() || from[c2] != from[c1] { // c3 is retired: not in the active list
		t.Errorf("bank list copied_from: %v (%s)", from, rec.Body)
	}
	rec = f.do("GET", "/app/courses/"+w.c2.String()+"/questions/"+c1.String(), "", f.w.ProfA)
	if !strings.Contains(rec.Body.String(), `"copied_from":{"course_id":"`+w.c1.String()+`","course_title":"Algo"}`) {
		t.Errorf("bank page copied_from: %s", rec.Body)
	}
	if rec := f.do("GET", "/app/courses/"+w.c2.String()+"/questions/"+w.qx.String(), "", f.w.ProfA); !strings.Contains(rec.Body.String(), `"copied_from":null`) {
		t.Errorf("an original's copied_from: %s", rec.Body)
	}
}

// TestQuizImportChain: copied_from names the origin, so a question going
// through three courses (A to B, B to C) is never copied twice into one: A
// to C reuses C's copy, and C to A the origin itself.
func TestQuizImportChain(t *testing.T) {
	f := newFixture(t)
	w := f.importWorld(t)
	c3 := f.course(t, w.prof, "Réseaux")
	third := f.class(t, w.org, w.prof, c3, w.semA, "M2")
	bank := func() int { return f.count(t, `SELECT count(*) FROM questions`) }
	qa := f.newQuiz(t, w.src, "A", [][2]any{{w.q1, 1}}, "")
	// A to B.
	if rec, out := f.importQuizzes(t, w.other, w.src, qa); rec.Code != http.StatusCreated || out.Copied.QuestionsCopied != 1 {
		t.Fatalf("A to B: %d %s", rec.Code, rec.Body)
	}
	b1 := f.copyOf(t, w.c2, w.q1)
	// B to C: the copy's copy names the origin, not B's copy.
	qb := f.newQuiz(t, w.other, "B", [][2]any{{b1, 2}}, "")
	if rec, out := f.importQuizzes(t, third, w.other, qb); rec.Code != http.StatusCreated || out.Copied.QuestionsCopied != 1 {
		t.Fatalf("B to C: %d %s", rec.Code, rec.Body)
	}
	c1 := f.copyOf(t, c3, w.q1)
	if c1 == uuid.Nil || f.copyOf(t, c3, b1) != uuid.Nil {
		t.Fatalf("C's copy does not name the origin")
	}
	before := bank()
	// A to C: C already has the origin's copy.
	rec, out := f.importQuizzes(t, third, w.src, qa)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 1}) {
		t.Errorf("A to C: %d %s", rec.Code, rec.Body)
	} else if got := f.itemsOf(t, out.Quizzes[0].ID); strings.Join(got, ",") != item(c1, "1.00") {
		t.Errorf("A to C items: %v", got)
	}
	// C to A: the origin is at home.
	qc := f.newQuiz(t, third, "C", [][2]any{{c1, 3}}, "")
	rec, out = f.importQuizzes(t, w.same, third, qc)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 1}) {
		t.Errorf("C to A: %d %s", rec.Code, rec.Body)
	} else if got := f.itemsOf(t, out.Quizzes[0].ID); strings.Join(got, ",") != item(w.q1, "3.00") {
		t.Errorf("C to A items: %v", got)
	}
	// C to B: B's copy of the origin.
	rec, out = f.importQuizzes(t, w.other, third, qc)
	if rec.Code != http.StatusCreated || out.Copied != (quizzes.Imported{Quizzes: 1, QuestionsReused: 1}) {
		t.Errorf("C to B: %d %s", rec.Code, rec.Body)
	}
	if n := bank(); n != before {
		t.Errorf("the chain added questions: %d -> %d", before, n)
	}
}

// TestQuizImportRefusals: each refusal writes nothing.
func TestQuizImportRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.importWorld(t)
	qa := f.newQuiz(t, w.src, "Quiz A", [][2]any{{w.q1, 1}, {w.q3, 1}}, "")
	qSame := f.newQuiz(t, w.same, "Autre", [][2]any{{w.q2, 1}}, "")
	written := func() int {
		return f.count(t, `SELECT (SELECT count(*) FROM assessments) + (SELECT count(*) FROM questions) + (SELECT count(*) FROM course_files)
			+ (SELECT count(*) FROM audit_log WHERE action = 'quiz.imported')`)
	}
	start := written()
	path := func(c uuid.UUID) string { return "/app/classes/" + c.String() + "/quizzes/import" }
	body := func(src uuid.UUID, ids ...uuid.UUID) string {
		b, _ := json.Marshal(map[string]any{"source_class_id": src, "quiz_ids": ids})
		return string(b)
	}
	many := make([]uuid.UUID, 51)
	for i := range many {
		many[i] = uuid.New()
	}
	for name, tc := range map[string]struct {
		target uuid.UUID
		body   string
		who    string
		status int
		code   string
	}{
		"another professor's source":  {w.other, body(w.classB, qa), "A", http.StatusNotFound, "not_found"},
		"another professor's target":  {w.classB, body(w.src, qa), "A", http.StatusNotFound, "not_found"},
		"a source in another org":     {w.other, body(w.classAInB, qa), "A", http.StatusNotFound, "not_found"},
		"a target in another org":     {w.classAInB, body(w.src, qa), "A", http.StatusNotFound, "not_found"},
		"the same class":              {w.src, body(w.src, qa), "A", http.StatusBadRequest, "invalid_source"},
		"no quiz":                     {w.other, body(w.src), "A", http.StatusBadRequest, "invalid_items"},
		"too many quizzes":            {w.other, body(w.src, many...), "A", http.StatusBadRequest, "invalid_items"},
		"a quiz twice":                {w.other, body(w.src, qa, qa), "A", http.StatusBadRequest, "invalid_items"},
		"another class's quiz":        {w.other, body(w.src, qa, qSame), "A", http.StatusBadRequest, "invalid_items"},
		"an unknown quiz":             {w.other, body(w.src, uuid.New()), "A", http.StatusBadRequest, "invalid_items"},
		"a student":                   {w.other, body(w.src, qa), "student", http.StatusForbidden, ""},
		"the admin":                   {w.other, body(w.src, qa), "admin", http.StatusForbidden, ""},
		"an impersonation":            {w.other, body(w.src, qa), "impersonation", http.StatusForbidden, ""},
		"another professor's request": {w.other, body(w.src, qa), "B", http.StatusNotFound, "not_found"},
	} {
		c := map[string]*http.Cookie{"A": f.w.ProfA, "B": f.w.ProfB, "student": f.w.StudentAC, "admin": f.w.AdminC, "impersonation": f.w.ImpersonatingA}[tc.who]
		rec := f.do("POST", path(tc.target), tc.body, c)
		if rec.Code != tc.status || (tc.code != "" && errCode(rec) != tc.code) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := written(); n != start {
		t.Errorf("refusals wrote rows: %d -> %d", start, n)
	}

	// An archived target is read-only.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = now() WHERE id = $1`, w.other); err != nil {
		t.Fatal(err)
	}
	if rec, _ := f.importQuizzes(t, w.other, w.src, qa); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived target: %d %s", rec.Code, rec.Body)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET archived_at = NULL WHERE id = $1`, w.other); err != nil {
		t.Fatal(err)
	}

	// The target's quiz cap.
	if _, err := f.owner.Exec(ctx, `INSERT INTO assessments (id, org_id, class_id, kind, title)
		SELECT gen_random_uuid(), $1, $2, 'quiz', 'q' || g FROM generate_series(1, $3::integer) g`, w.org, w.other, quizzes.MaxQuizzes); err != nil {
		t.Fatal(err)
	}
	start = written()
	if rec, _ := f.importQuizzes(t, w.other, w.src, qa); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("quiz cap: %d %s", rec.Code, rec.Body)
	}
	if n := written(); n != start {
		t.Errorf("a capped import wrote rows: %d -> %d", start, n)
	}
	if _, err := f.owner.Exec(ctx, `DELETE FROM assessments WHERE class_id = $1`, w.other); err != nil {
		t.Fatal(err)
	}

	// The bank's cap: two copies past 2,000 active questions.
	if _, err := f.owner.Exec(ctx, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key)
		SELECT gen_random_uuid(), $1, $2, 'true_false', 'P' || g, '{"value":true}' FROM generate_series(1, 1999) g`, w.c2, w.prof); err != nil {
		t.Fatal(err)
	}
	start = written()
	if rec, _ := f.importQuizzes(t, w.other, w.src, qa); rec.Code != http.StatusConflict || errCode(rec) != "too_many" {
		t.Errorf("bank cap: %d %s", rec.Code, rec.Body)
	}
	if n := written(); n != start {
		t.Errorf("a capped import wrote rows: %d -> %d", start, n)
	}
}
