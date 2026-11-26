package courses_test

// Bank counts and uses (UX7-T01s): the list's counts by kind and tag, the
// never-used filter, the per-question uses, access, and the scale and plan
// checks of the new queries.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

type countsResp struct {
	Questions []courses.QuestionRow `json:"questions"`
	Tags      []string              `json:"tags"`
	Counts    *courses.BankCounts   `json:"counts"`
	Next      string                `json:"next"`
}

func (f shareFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%.80s: %v", sql, err)
	}
}

// bankClass gives the professor of org A a class on course, returning its id.
func (f shareFixture) bankClass(t *testing.T, course uuid.UUID) uuid.UUID {
	t.Helper()
	org, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	year, sem, class := uuid.New(), uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, '2026', '2026-09-01', '2027-08-31')`, year, org)
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2026-09-01', '2027-01-31')`, sem, org, year)
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code) VALUES ($1, $2, $3, $4, $5, 'L3', 'BANKCNT2')`, class, org, course, sem, prof)
	return class
}

func (f shareFixture) quiz(t *testing.T, class uuid.UUID, title string, opens *time.Time) uuid.UUID {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, title, state, opens_at, closes_at)
		VALUES ($1, $2, $3, $4, CASE WHEN $5::timestamptz IS NULL THEN 'draft' ELSE 'scheduled' END, $5, $5::timestamptz + interval '1 day')`, id, f.world.A.Org.ID, class, title, opens)
	return id
}

func (f shareFixture) item(t *testing.T, quiz, class, question uuid.UUID) {
	t.Helper()
	f.exec(t, `INSERT INTO assessment_items (assessment_id, org_id, class_id, question_id, points, position)
		VALUES ($1, $2, $3, $4, 1, (SELECT count(*) FROM assessment_items WHERE assessment_id = $1))`, quiz, f.world.A.Org.ID, class, question)
}

func (f shareFixture) draw(t *testing.T, quiz, class uuid.UUID, candidates ...uuid.UUID) {
	t.Helper()
	pool := uuid.New()
	f.exec(t, `INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, pick_count, points, position) VALUES ($1, $2, $3, $4, 1, 1, 0)`, pool, quiz, f.world.A.Org.ID, class)
	for _, c := range candidates {
		f.exec(t, `INSERT INTO assessment_pool_questions (pool_id, org_id, question_id) VALUES ($1, $2, $3)`, pool, f.world.A.Org.ID, c)
	}
}

func (f shareFixture) addQuestion(t *testing.T, base, kind, tags string) uuid.UUID {
	t.Helper()
	body := fmt.Sprintf(`{"kind":%q,"prompt_md":"Q %s","value":true,"tags":[%s]}`, kind, uuid.NewString(), tags)
	if kind == "numeric" {
		body = fmt.Sprintf(`{"kind":"numeric","prompt_md":"Q %s","number":1,"tags":[%s]}`, uuid.NewString(), tags)
	}
	rec := f.do("POST", base+"/questions", body, f.world.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create question: %d %s", rec.Code, rec.Body)
	}
	return decode[questionResp](t, rec).Question.ID
}

// TestBankCounts: counts by kind and by tag (any case, once), untagged and
// never-used counts, the unused and untagged filters, the uses (items and
// draw candidates, a quiz counted once, drafts included) with the latest date,
// retired questions in their own status, counts only on the first page, and
// the old fields unchanged.
func TestBankCounts(t *testing.T) {
	f := newShareFixture(t)
	w := f.world
	rec := f.do("POST", "/app/courses", `{"title":"Banque","language":"fr"}`, w.ProfA)
	course := decode[one](t, rec).Course.ID
	base := "/app/courses/" + course.String()
	class := f.bankClass(t, course)

	q1 := f.addQuestion(t, base, "true_false", `"Tri","Tas"`)
	q2 := f.addQuestion(t, base, "true_false", `"tri"`)
	q3 := f.addQuestion(t, base, "numeric", `"Tas"`)
	q4 := f.addQuestion(t, base, "numeric", ``)
	q5 := f.addQuestion(t, base, "true_false", `"Tri"`)
	_ = q4

	// Before any quiz: everything is never used.
	r := decode[countsResp](t, f.do("GET", base+"/questions", "", w.ProfA))
	c := r.Counts
	if c == nil || c.Total != 5 || c.Active != 5 || c.Retired != 0 || c.Kinds["true_false"] != 3 || c.Kinds["numeric"] != 2 || len(c.Kinds) != 2 || c.Untagged != 1 || c.NeverUsed != 5 {
		t.Fatalf("counts: %+v", c)
	}
	if len(c.Tags) != 2 || c.Tags[0] != (courses.TagCount{Tag: "Tas", Count: 2}) || c.Tags[1].Count != 3 || strings.ToLower(c.Tags[1].Tag) != "tri" {
		t.Errorf("tag counts (case folded): %+v", c.Tags)
	}
	if len(r.Tags) != 2 {
		t.Errorf("tags kept: %v", r.Tags)
	}
	for _, x := range r.Questions {
		if x.Uses.Quizzes != 0 || x.Uses.LastUsedAt != nil {
			t.Errorf("unused question with uses: %+v", x.Uses)
		}
	}

	opens := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	later := opens.AddDate(0, 0, 30)
	draft := f.quiz(t, class, "Brouillon", nil)
	quizA := f.quiz(t, class, "Quiz A", &opens)
	quizB := f.quiz(t, class, "Quiz B", &later)
	f.item(t, draft, class, q3) // a draft counts, dated by its creation
	f.item(t, quizA, class, q1)
	f.draw(t, quizB, class, q1, q2) // q1 also as a candidate of B
	f.item(t, quizA, class, q3)
	f.draw(t, quizA, class, q3) // the same quiz twice: one use

	r = decode[countsResp](t, f.do("GET", base+"/questions", "", w.ProfA))
	byID := map[uuid.UUID]courses.QuestionRow{}
	for _, x := range r.Questions {
		byID[x.ID] = x
	}
	if u := byID[q1].Uses; u.Quizzes != 2 || u.LastUsedAt == nil || !u.LastUsedAt.Equal(later) {
		t.Errorf("q1 uses: %+v", u)
	}
	if u := byID[q2].Uses; u.Quizzes != 1 || !u.LastUsedAt.Equal(later) {
		t.Errorf("q2 uses: %+v", u)
	}
	if u := byID[q3].Uses; u.Quizzes != 2 || u.LastUsedAt == nil || time.Since(*u.LastUsedAt) > time.Minute || time.Since(*u.LastUsedAt) < 0 {
		t.Errorf("q3 uses: %+v", u)
	}
	if u := byID[q5].Uses; u.Quizzes != 0 || u.LastUsedAt != nil {
		t.Errorf("q5 uses: %+v", u)
	}
	if r.Counts.NeverUsed != 2 {
		t.Errorf("never used: %d", r.Counts.NeverUsed)
	}
	// Filters: never used; never used and a kind; untagged; a tag.
	ids := func(path string) []uuid.UUID {
		rr := decode[countsResp](t, f.do("GET", base+"/questions"+path, "", w.ProfA))
		var out []uuid.UUID
		for _, x := range rr.Questions {
			out = append(out, x.ID)
		}
		return out
	}
	if got := ids("?unused=1"); len(got) != 2 {
		t.Errorf("unused: %v", got)
	}
	if got := ids("?unused=1&kind=numeric"); len(got) != 1 || got[0] != q4 {
		t.Errorf("unused numeric: %v", got)
	}
	if got := ids("?untagged=1"); len(got) != 1 || got[0] != q4 {
		t.Errorf("untagged: %v", got)
	}
	if got := ids("?unused=1&tag=TRI"); len(got) != 1 || got[0] != q5 {
		t.Errorf("unused tri: %v", got)
	}
	if got := ids("?unused=1&untagged=1&tag=tri"); len(got) != 0 {
		t.Errorf("untagged with a tag: %v", got)
	}
	// The counts ignore the list's filters.
	if rr := decode[countsResp](t, f.do("GET", base+"/questions?kind=numeric&unused=1", "", w.ProfA)); rr.Counts.Total != 5 || rr.Counts.NeverUsed != 2 {
		t.Errorf("counts under filters: %+v", rr.Counts)
	}
	// A page after a cursor has no counts nor tags; the first page of two has.
	p1 := decode[countsResp](t, f.do("GET", base+"/questions?limit=2", "", w.ProfA))
	if p1.Next == "" || p1.Counts == nil {
		t.Fatalf("page 1: %+v", p1)
	}
	p2 := decode[countsResp](t, f.do("GET", base+"/questions?limit=2&cursor="+p1.Next, "", w.ProfA))
	if p2.Counts != nil || len(p2.Tags) != 0 || len(p2.Questions) != 2 || p2.Questions[0].Uses.Quizzes != byID[p2.Questions[0].ID].Uses.Quizzes {
		t.Errorf("page 2: %+v", p2)
	}
	// Retired questions count apart.
	if rec := f.do("POST", base+"/questions/"+q5.String()+"/retire", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	r = decode[countsResp](t, f.do("GET", base+"/questions", "", w.ProfA))
	if c := r.Counts; c.Total != 4 || c.Active != 4 || c.Retired != 1 || c.NeverUsed != 1 || c.Tags[1].Count != 2 {
		t.Errorf("after a retire: %+v", c)
	}
	r = decode[countsResp](t, f.do("GET", base+"/questions?retired=1", "", w.ProfA))
	if c := r.Counts; c.Total != 1 || c.Kinds["true_false"] != 1 || c.NeverUsed != 1 || len(r.Questions) != 1 {
		t.Errorf("retired view: %+v", c)
	}
	// An empty bank.
	empty := decode[one](t, f.do("POST", "/app/courses", `{"title":"Vide","language":"fr"}`, w.ProfA)).Course.ID
	r = decode[countsResp](t, f.do("GET", "/app/courses/"+empty.String()+"/questions", "", w.ProfA))
	if c := r.Counts; c == nil || c.Total != 0 || len(c.Kinds) != 0 || c.Tags == nil || len(r.Questions) != 0 {
		t.Errorf("empty bank: %+v", c)
	}
}

// TestBankCountsAccess: the counts and uses follow the bank's access: the
// owner and any collaborator read them (uses as counts and a date, never a
// title), another professor gets 404 and the owner's uses are not leaked by a
// course of theirs, a student and the admin 403.
func TestBankCountsAccess(t *testing.T) {
	f := newShareFixture(t)
	w := f.world
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Banque","language":"fr"}`, w.ProfA)).Course.ID
	base := "/app/courses/" + course.String()
	class := f.bankClass(t, course)
	q := f.addQuestion(t, base, "true_false", `"Tri"`)
	quiz := f.quiz(t, class, "SECRET-TITLE", nil)
	f.item(t, quiz, class, q)

	read, rc := f.professor(t, "lecteur@world-a.test", w.A.Org.ID)
	_, stranger := f.professor(t, "voisin@world-a.test", w.A.Org.ID)
	if rec := f.do("PUT", base+"/collaborators/"+read.ID.String(), `{"role":"read"}`, w.ProfA); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	rec := f.do("GET", base+"/questions?unused=0", "", rc)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "SECRET-TITLE") {
		t.Fatalf("read collaborator: %d %s", rec.Code, rec.Body)
	}
	r := decode[countsResp](t, rec)
	if len(r.Questions) != 1 || r.Questions[0].Uses.Quizzes != 1 || r.Counts.NeverUsed != 0 || r.Counts.Total != 1 {
		t.Errorf("read collaborator's view: %+v", r)
	}
	if got := decode[countsResp](t, f.do("GET", base+"/questions?unused=1", "", rc)); len(got.Questions) != 0 {
		t.Errorf("unused for a collaborator: %+v", got.Questions)
	}
	for name, c := range map[string]*http.Cookie{"a stranger": stranger, "another org": w.ProfB} {
		if rec := f.do("GET", base+"/questions?unused=1", "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if rec := f.do("GET", base+"/questions", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	// The definer answers for the caller's own course only: asked about the
	// owner's course as a stranger, or by a collaborator after the unshare.
	asStats := func(account uuid.UUID) int {
		var n int
		err := db.InTx(context.Background(), f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: account, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT count(*) FROM app_question_use_stats($1)`, course).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	stranger2, _ := f.professor(t, "autre@world-a.test", w.A.Org.ID)
	if n := asStats(w.A.Professor.ID); n != 1 {
		t.Errorf("owner stats: %d", n)
	}
	if n := asStats(read.ID); n != 1 {
		t.Errorf("collaborator stats: %d", n)
	}
	if n := asStats(stranger2.ID); n != 0 {
		t.Errorf("stranger stats: %d", n)
	}
	if rec := f.do("DELETE", base+"/collaborators/"+read.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body)
	}
	if n := asStats(read.ID); n != 0 {
		t.Errorf("unshared stats: %d", n)
	}
}

var bankParam = regexp.MustCompile(`sqlc\.narg\((\w+)\)|sqlc\.arg\((\w+)\)|@(\w+)`)

// realBankQuery reads a query of questions.sql with its parameters numbered
// in order of appearance, as sqlc does.
func realBankQuery(t *testing.T, name string) (string, []string) {
	t.Helper()
	b, err := os.ReadFile("../db/queries/questions.sql")
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	in := false
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "-- name: ") {
			in = strings.HasPrefix(l, "-- name: "+name+" ")
			continue
		}
		if in && strings.TrimSpace(l) == "" {
			break
		}
		if in && !strings.HasPrefix(strings.TrimSpace(l), "--") {
			body = append(body, l)
		}
	}
	if len(body) == 0 {
		t.Fatalf("no query %s", name)
	}
	var names []string
	idx := map[string]int{}
	sql := bankParam.ReplaceAllStringFunc(strings.Join(body, "\n"), func(m string) string {
		sub := bankParam.FindStringSubmatch(m)
		n := sub[1] + sub[2] + sub[3]
		if _, ok := idx[n]; !ok {
			names = append(names, n)
			idx[n] = len(names)
		}
		return "$" + strconv.Itoa(idx[n])
	})
	return strings.TrimSuffix(strings.TrimSpace(sql), ";"), names
}

// TestBankCountsLarge: a bank of 2,000 active questions (and 150 retired)
// with 60 tags and about 12,000 uses over 300 quizzes and draws, beside
// fourteen other courses of 2,000 questions used as much, answers the
// list in a bounded time, and the new queries' plans (as the application
// role, custom and generic) never scan the quiz tables sequentially.
func TestBankCountsLarge(t *testing.T) {
	if testing.Short() {
		t.Skip("scale test")
	}
	f := newShareFixture(t)
	w := f.world
	ctx := context.Background()
	org, prof := w.A.Org.ID, w.A.Professor.ID
	course := decode[one](t, f.do("POST", "/app/courses", `{"title":"Grande","language":"fr"}`, w.ProfA)).Course.ID
	class := f.bankClass(t, course)
	var noise [][2]uuid.UUID // the other courses of the professor, with their class
	for i := 0; i < 14; i++ {
		oc := decode[one](t, f.do("POST", "/app/courses", fmt.Sprintf(`{"title":"Autre %d","language":"fr"}`, i), w.ProfA)).Course.ID
		cl := uuid.New()
		f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code) SELECT $1, org_id, $2, semester_id, owner_id, 'L2', $4 FROM classes WHERE id = $3`, cl, oc, class, "BANKCN"+"ABCDEFGHJKLMNPQRS"[i:i+1]+"X")
		noise = append(noise, [2]uuid.UUID{oc, cl})
	}

	seed := func(course uuid.UUID, class uuid.UUID, n, retired int) {
		f.exec(t, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, default_points, tags, retired_at)
			SELECT gen_random_uuid(), $1, $2, (ARRAY['single','multiple','true_false','numeric','short_text','essay'])[1 + g % 6], 'Question ' || g, '{}', '{"value": true}', 1,
			       CASE WHEN g % 7 = 0 THEN '{}' ELSE ARRAY['Tag' || (g % 60), 'tag' || (g % 13), 'Autre' || (g % 5)] END,
			       CASE WHEN g > $3 THEN now() END
			FROM generate_series(1, $3::int + $4::int) g`, course, prof, n, retired)
		f.exec(t, `INSERT INTO assessments (id, org_id, class_id, title, state, opens_at, closes_at)
			SELECT gen_random_uuid(), $1, $2, 'Quiz ' || g, 'scheduled', now() + g * interval '1 hour', now() + g * interval '1 hour' + interval '1 day' FROM generate_series(1, 300) g`, org, class)
		f.exec(t, `INSERT INTO assessment_items (assessment_id, org_id, class_id, question_id, points, position)
			SELECT a.id, $1, $2, q.id, 1, row_number() OVER (PARTITION BY a.id ORDER BY q.id)
			FROM assessments a JOIN questions q ON q.course_id = $3 AND (hashtext(a.id::text || q.id::text) & 2147483647) % 100 < 2 AND q.retired_at IS NULL AND (hashtext(q.id::text) & 2147483647) % 4 <> 0
			WHERE a.class_id = $2`, org, class, course)
		f.exec(t, `INSERT INTO assessment_pools (id, assessment_id, org_id, class_id, title, pick_count, points, position)
			SELECT gen_random_uuid(), id, $1, $2, '', 1, 1, 99 FROM assessments WHERE class_id = $2 AND (hashtext(id::text) & 2147483647) % 3 = 0`, org, class)
		f.exec(t, `INSERT INTO assessment_pool_questions (pool_id, org_id, question_id)
			SELECT p.id, $1, q.id FROM assessment_pools p JOIN questions q ON q.course_id = $2 AND (hashtext(p.id::text || q.id::text) & 2147483647) % 100 < 1 AND (hashtext(q.id::text) & 2147483647) % 4 <> 0
			WHERE p.class_id = $3 ON CONFLICT DO NOTHING`, org, course, class)
	}
	seed(course, class, 2000, 150)
	for _, n := range noise {
		seed(n[0], n[1], 2000, 0)
	}
	f.exec(t, `ANALYZE questions`)
	f.exec(t, `ANALYZE assessments`)
	f.exec(t, `ANALYZE assessment_items`)
	f.exec(t, `ANALYZE assessment_pool_questions`)
	var items, cands int
	_ = f.owner.QueryRow(ctx, `SELECT (SELECT count(*) FROM assessment_items), (SELECT count(*) FROM assessment_pool_questions)`).Scan(&items, &cands)
	t.Logf("seeded: %d items, %d draw candidates", items, cands)

	base := "/app/courses/" + course.String() + "/questions"
	timed := func(label, path string) {
		var all []time.Duration
		for i := 0; i < 7; i++ {
			start := time.Now()
			rec := f.do("GET", path, "", w.ProfA)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %.200s", label, rec.Code, rec.Body)
			}
			all = append(all, time.Since(start))
		}
		sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
		t.Logf("%-28s median %v, worst %v", label, all[len(all)/2], all[len(all)-1])
		if all[len(all)/2] > 500*time.Millisecond {
			t.Errorf("%s: median %v", label, all[len(all)/2])
		}
	}
	timed("first page (counts, uses)", base+"?limit=50")
	timed("unused filter", base+"?unused=1")
	timed("tag filter", base+"?tag=tag3")
	timed("next page", base+"?limit=50&cursor="+decode[countsResp](t, f.do("GET", base+"?limit=50", "", w.ProfA)).Next)
	timed("retired view", base+"?retired=1")

	r := decode[countsResp](t, f.do("GET", base+"?limit=50", "", w.ProfA))
	if r.Counts.Total != 2000 || r.Counts.Retired != 150 || len(r.Questions) != 50 || len(r.Counts.Tags) != 60+5 || r.Counts.NeverUsed < 0 {
		t.Fatalf("counts: total %d retired %d questions %d tags %d", r.Counts.Total, r.Counts.Retired, len(r.Questions), len(r.Counts.Tags))
	}
	// The counts agree with a direct count.
	var unused, untagged int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FILTER (WHERE NOT EXISTS (SELECT 1 FROM assessment_items i WHERE i.question_id = q.id) AND NOT EXISTS (SELECT 1 FROM assessment_pool_questions p WHERE p.question_id = q.id)),
		count(*) FILTER (WHERE cardinality(tags) = 0) FROM questions q WHERE course_id = $1 AND retired_at IS NULL`, course).Scan(&unused, &untagged); err != nil {
		t.Fatal(err)
	}
	if r.Counts.NeverUsed != unused || r.Counts.Untagged != untagged {
		t.Errorf("never used %d (want %d), untagged %d (want %d)", r.Counts.NeverUsed, unused, r.Counts.Untagged, untagged)
	}
	// Page through the whole unused list and compare it with the direct count.
	seen := map[uuid.UUID]bool{}
	for cursor := ""; ; {
		path := base + "?unused=1&limit=50"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		pg := decode[countsResp](t, f.do("GET", path, "", w.ProfA))
		for _, x := range pg.Questions {
			if seen[x.ID] || x.Uses.Quizzes != 0 {
				t.Fatalf("unused list: repeated or used question %v (%d uses)", x.ID, x.Uses.Quizzes)
			}
			seen[x.ID] = true
		}
		if pg.Next == "" {
			break
		}
		cursor = pg.Next
	}
	if len(seen) != unused {
		t.Errorf("unused list: %d questions over all pages (want %d)", len(seen), unused)
	}
	t.Logf("unused %d, untagged %d, tags %d", unused, untagged, len(r.Counts.Tags))

	// Plans, as the application role.
	lit := func(name string) string {
		switch name {
		case "course_id":
			return "'" + course.String() + "'::uuid"
		case "owner_id":
			return "'" + prof.String() + "'::uuid"
		case "retired", "untagged":
			return "false"
		case "unused":
			return "true"
		case "tag", "kind", "before_id":
			return "NULL::" + map[string]string{"tag": "text", "kind": "text", "before_id": "uuid"}[name]
		case "lim":
			return "51::integer"
		}
		t.Fatalf("unknown parameter %s", name)
		return ""
	}
	// The definer's own body (its inner plan is hidden from EXPLAIN of a call),
	// read from the migration, with p_course as the one parameter.
	mig, err := os.ReadFile("../db/migrations/00132_question_use_stats.sql")
	if err != nil {
		t.Fatal(err)
	}
	body := string(mig)
	body = body[strings.Index(body, "AS $$")+len("AS $$") : strings.Index(body, "$$;")]
	body = strings.ReplaceAll(body, "p_course", "$1")
	for _, name := range []string{"ListQuestions", "QuestionUseStats", "QuestionKindCounts", "QuestionTagCounts", "FunctionBody"} {
		sql, names := realBankQuery(t, map[bool]string{true: "QuestionUseStats", false: name}[name == "FunctionBody"])
		if name == "FunctionBody" {
			sql, names = strings.TrimSpace(body), []string{"course_id"}
			sql = strings.Replace(sql, "$1", "$1::uuid", 1)
		}
		var lits []string
		for _, n := range names {
			lits = append(lits, lit(n))
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			stmt := "plan_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			var out strings.Builder
			rollback := fmt.Errorf("rollback")
			start := time.Now()
			run := func(tx pgx.Tx) error {
				if name == "FunctionBody" {
					// The definer runs as the function's owner (lookup policies,
					// no app-role RLS predicates) with the caller's account setting.
					if _, err := tx.Exec(ctx, "SELECT set_config('app.account_id', $1, true)", prof.String()); err != nil {
						return err
					}
				}
				for _, s := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
					if _, err := tx.Exec(ctx, s); err != nil {
						return fmt.Errorf("%.60s: %w", s, err)
					}
				}
				rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, TIMING OFF) EXECUTE "+stmt+"("+strings.Join(lits, ", ")+")")
				if err != nil {
					return err
				}
				defer rows.Close()
				for rows.Next() {
					var l string
					if err := rows.Scan(&l); err != nil {
						return err
					}
					out.WriteString(l + "\n")
				}
				return rollback
			}
			var err error
			if name == "FunctionBody" {
				tx, berr := f.owner.Begin(ctx)
				if berr != nil {
					t.Fatal(berr)
				}
				err = run(tx)
				_ = tx.Rollback(ctx)
			} else {
				err = db.InTx(ctx, f.api, db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor, ReadOnly: true}, run)
			}
			if err != nil && err != rollback {
				t.Fatalf("%s %s: %v", name, mode, err)
			}
			plan := out.String()
			if os.Getenv("PLAN_VERBOSE") != "" {
				t.Logf("%s %s (%v):\n%s", name, mode, time.Since(start), plan)
			}
			for _, tbl := range []string{"assessment_items", "assessment_pool_questions"} {
				if regexp.MustCompile(`Seq Scan on ` + tbl + `\b`).MatchString(plan) {
					t.Errorf("%s %s: sequential scan of %s\n%s", name, mode, tbl, plan)
				}
			}
			exec := regexp.MustCompile(`Execution Time: ([\d.]+) ms`).FindStringSubmatch(plan)
			if len(exec) == 2 {
				t.Logf("%-18s %-19s execution %s ms", name, mode, exec[1])
			}
		}
	}
}
