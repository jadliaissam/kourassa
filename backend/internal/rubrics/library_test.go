package rubrics_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// snapshot is v attached at at, as the attach routes store it.
func snapshot(t *testing.T, v rubrics.View, at time.Time) []byte {
	t.Helper()
	raw, err := json.Marshal(rubrics.Snapshot{SourceID: v.ID, SourceRev: v.Rev, Title: v.Title, Description: v.Description, Criteria: v.Criteria,
		TotalPoints: v.TotalPoints, AttachedAt: at.UTC()})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// course makes a course of prof's.
func (f fixture) course(t *testing.T, prof uuid.UUID, title string) uuid.UUID {
	t.Helper()
	c, err := dbq.New(f.owner).CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: title, Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

// joinCode is a random valid join code.
func joinCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	id := db.NewID()
	b := make([]byte, 8)
	for i := range b {
		b[i] = alphabet[int(id[8+i])%len(alphabet)]
	}
	return string(b)
}

// class makes a class of prof's in org, on a course of prof's.
func (f fixture) class(t *testing.T, org, prof uuid.UUID, title string) uuid.UUID {
	t.Helper()
	q := dbq.New(f.owner)
	var sem uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&sem); err != nil {
		start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		s, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		sem = s.ID
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: f.course(t, prof, "Cours "+title), SemesterID: sem, OwnerID: prof,
		Title: title, JoinCode: joinCode(), DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10,
		QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return cl.ID
}

// assignment makes an assignment of the class with the snapshot (nil: none).
func (f fixture) assignment(t *testing.T, org, class uuid.UUID, title string, rubric []byte) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) VALUES ($1, $2, $3, 'manual', $4, 20)`, id, org, class, title)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, body_md, state, rubric) VALUES ($1, $2, $3, '', 'draft', $4)`, id, org, class, rubric)
	return id
}

// question makes an essay question of the course with the snapshot.
func (f fixture) question(t *testing.T, course, prof uuid.UUID, prompt string, rubric []byte, retired bool) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, data, answer_key, rubric, retired_at)
		VALUES ($1, $2, $3, 'essay', $4, '{}', '{}', $5, CASE WHEN $6::boolean THEN now() END)`, id, course, prof, prompt, rubric, retired)
	return id
}

func usesOf(t *testing.T, rec *httptest.ResponseRecorder) (rubrics.View, []rubrics.Use) {
	t.Helper()
	var b struct {
		Rubric rubrics.View  `json:"rubric"`
		Uses   []rubrics.Use `json:"uses"`
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b.Rubric, b.Uses
}

func summaryOf(t *testing.T, list []rubrics.Summary, id uuid.UUID) rubrics.Summary {
	t.Helper()
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("%s not in the list", id)
	return rubrics.Summary{}
}

// TestRubricUses: the list's counts and latest uses per rubric (the
// owner's classes of the active org, the owner's questions; nobody else's),
// a rubric's read with every use, its source and graded; the list's
// statements do not grow with the library; the index serves the look-up.
func TestRubricUses(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	r1 := one(t, f.do("POST", "/app/rubrics", body("R1", nil, []float64{0, 2}), w.ProfA))
	r2 := one(t, f.do("POST", "/app/rubrics", body("R2", nil, []float64{0, 4}), w.ProfA))
	r3 := one(t, f.do("POST", "/app/rubrics", body("R3", nil, []float64{1}), w.ProfA))

	gi1, gi2 := f.class(t, org, prof, "GI1"), f.class(t, org, prof, "GI2")
	now := time.Now()
	var asg []uuid.UUID
	for i, cl := range []uuid.UUID{gi1, gi1, gi2, gi2} {
		asg = append(asg, f.assignment(t, org, cl, fmt.Sprintf("Devoir %d", i+1), snapshot(t, r1, now.Add(time.Duration(i)*time.Minute))))
	}
	f.assignment(t, org, gi1, "Sans grille", nil)
	course := f.course(t, prof, "Algo")
	qa := f.question(t, course, prof, "## Définissez\n\nla récursivité.", snapshot(t, r2, now), false)
	qr := f.question(t, course, prof, "Retirée", snapshot(t, r2, now.Add(-time.Hour)), true)

	// Not A's uses: B's class and question naming A's rubric (B's org,
	// B's bank), and a class of B's in A's org.
	other := f.class(t, w.B.Org.ID, w.B.Professor.ID, "B1")
	f.assignment(t, w.B.Org.ID, other, "Devoir de B", snapshot(t, r1, now))
	f.question(t, f.course(t, w.B.Professor.ID, "Cours B"), w.B.Professor.ID, "Question de B", snapshot(t, r1, now), false)
	bInA := f.class(t, org, w.B.Professor.ID, "B dans A")
	f.assignment(t, org, bInA, "Devoir de B dans A", snapshot(t, r1, now))

	counted, queries := testdb.Counting(t, f.api)
	mux := http.NewServeMux()
	rubrics.New(counted).Routes(authz.NewRegistry(mux, auth.New(config.Default(), f.api)))
	listCounted := func() []rubrics.Summary {
		rec := authztest.Request(mux, "GET", "/app/rubrics", "", w.ProfA)
		var b struct {
			Rubrics []rubrics.Summary `json:"rubrics"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}
		return b.Rubrics
	}
	before := queries.Count()
	got := listCounted()
	statements := queries.Count() - before

	s1 := summaryOf(t, got, r1.ID)
	if s1.Uses.Assignments != 4 || s1.Uses.Questions != 0 || len(s1.Uses.Recent) != 3 || s1.LevelCount != 2 || s1.CriteriaCount != 1 {
		t.Errorf("R1: %+v", s1)
	}
	for i, u := range s1.Uses.Recent { // the latest attached first
		want := asg[3-i]
		if u.Kind != rubrics.UseAssignment || u.ID != want {
			t.Errorf("R1 recent %d: %+v, want %s", i, u, want)
		}
	}
	if u := s1.Uses.Recent[0]; u.Title != "Devoir 4" || u.ContextID != gi2 || u.ContextTitle != "GI2" {
		t.Errorf("R1 latest: %+v", u)
	}
	s2 := summaryOf(t, got, r2.ID)
	if s2.Uses.Assignments != 0 || s2.Uses.Questions != 2 || len(s2.Uses.Recent) != 2 || s2.Uses.Recent[0].ID != qa ||
		s2.Uses.Recent[0].Title != "Définissez" || s2.Uses.Recent[0].ContextID != course || s2.Uses.Recent[0].ContextTitle != "Algo" {
		t.Errorf("R2: %+v", s2)
	}
	if s3 := summaryOf(t, got, r3.ID); s3.Uses.Assignments != 0 || s3.Uses.Questions != 0 || s3.Uses.Recent == nil || len(s3.Uses.Recent) != 0 {
		t.Errorf("R3: %+v", s3)
	}
	if raw := f.do("GET", "/app/rubrics", "", w.ProfA).Body.String(); strings.Contains(raw, "Devoir de B") || strings.Contains(raw, "Question de B") {
		t.Errorf("another professor's uses leaked: %s", raw)
	}

	// More rubrics and uses: the same statements.
	for i := 0; i < 5; i++ {
		r := one(t, f.do("POST", "/app/rubrics", body(fmt.Sprintf("X%d", i), nil, []float64{1}), w.ProfA))
		f.assignment(t, org, gi2, fmt.Sprintf("X%d", i), snapshot(t, r, now))
		f.question(t, course, prof, fmt.Sprintf("Q%d", i), snapshot(t, r, now), false)
	}
	before = queries.Count()
	if got := listCounted(); len(got) != 8 {
		t.Fatalf("list: %d", len(got))
	}
	if n := queries.Count() - before; n != statements {
		t.Errorf("the list's statements grew with the library: %d then %d", statements, n)
	}

	// A rubric's read: every use, the source and graded.
	member := db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, gi1, w.StudentA.ID)
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 12, $5)`, asg[0], member, org, gi1, prof)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, gi2)
	_, uses := usesOf(t, f.do("GET", "/app/rubrics/"+r1.ID.String(), "", w.ProfA))
	if len(uses) != 4 {
		t.Fatalf("R1 uses: %+v", uses)
	}
	for _, u := range uses {
		wantGraded, wantArchived := u.ID == asg[0], u.ContextID == gi2
		if u.Source != rubrics.SourceSame || u.Graded != wantGraded || u.Archived != wantArchived || u.AttachedAt.IsZero() {
			t.Errorf("R1 use: %+v", u)
		}
	}
	f.do("PUT", "/app/rubrics/"+r1.ID.String(), body("R1 bis", rev(1), []float64{0, 3}), w.ProfA)
	_, uses = usesOf(t, f.do("GET", "/app/rubrics/"+r1.ID.String(), "", w.ProfA))
	for _, u := range uses {
		if u.Source != rubrics.SourceChanged {
			t.Errorf("R1 edited: %+v", u)
		}
	}
	_, uses = usesOf(t, f.do("GET", "/app/rubrics/"+r2.ID.String(), "", w.ProfA))
	if len(uses) != 2 || uses[0].ID != qa || uses[0].Retired || uses[0].Graded || uses[1].ID != qr || !uses[1].Retired || uses[0].Kind != rubrics.UseQuestion {
		t.Errorf("R2 uses: %+v", uses)
	}
	if _, uses := usesOf(t, f.do("GET", "/app/rubrics/"+r3.ID.String(), "", w.ProfA)); uses == nil || len(uses) != 0 {
		t.Errorf("R3 uses: %+v", uses)
	}
	w.EnsureImpersonation(t)
	if _, uses := usesOf(t, f.do("GET", "/app/rubrics/"+r2.ID.String(), "", w.ImpersonatingA)); len(uses) != 2 {
		t.Errorf("impersonation uses: %+v", uses)
	}

	// The look-ups use the partial indexes (sequential scans off, as on a
	// large table).
	for _, c := range []struct{ name, sql string }{
		{"assignments_rubric_source_idx", `EXPLAIN SELECT 1 FROM rubrics r JOIN assignments s ON s.org_id = $1 AND s.rubric IS NOT NULL AND (s.rubric->>'source_id') = r.id::text WHERE r.owner_id = $2 AND $3::uuid IS NOT NULL`},
		{"questions_rubric_source_idx", `EXPLAIN SELECT 1 FROM rubrics r JOIN questions q ON q.owner_id = $2 AND q.rubric IS NOT NULL AND (q.rubric->>'source_id') = r.id::text WHERE r.owner_id = $2 AND $1::uuid IS NOT NULL AND $3::uuid IS NOT NULL`},
		// One rubric's read: both columns of the index.
		{"assignments_rubric_source_idx", `EXPLAIN SELECT 1 FROM rubrics r JOIN assignments s ON s.org_id = $1 AND s.rubric IS NOT NULL AND (s.rubric->>'source_id') = r.id::text WHERE r.id = $3 AND r.owner_id = $2`},
		{"questions_rubric_source_idx", `EXPLAIN SELECT 1 FROM rubrics r JOIN questions q ON q.owner_id = $2 AND q.rubric IS NOT NULL AND (q.rubric->>'source_id') = r.id::text WHERE r.id = $3 AND r.owner_id = $2 AND $1::uuid IS NOT NULL`},
	} {
		name, sql := c.name, c.sql
		tx, err := f.owner.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, sql, org, prof, r1.ID)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, l)
		}
		_ = tx.Rollback(ctx)
		if !strings.Contains(strings.Join(plan, "\n"), name) {
			t.Errorf("%s not used:\n%s", name, strings.Join(plan, "\n"))
		}
		t.Logf("plan (%s):\n%s", name, strings.Join(plan, "\n"))
	}
}

// TestRubricImportCourse: a rubric copied from a question of a course of
// the professor's or shared with them at copy or edit; read 403; unshared,
// another org's, revoked 404; the copy is the importer's with new ids.
func TestRubricImportCourse(t *testing.T) {
	f := newFixture(t)
	w := f.w
	a, b := w.A.Professor.ID, w.B.Professor.ID
	now := time.Now()
	rb := one(t, f.do("POST", "/app/rubrics", `{"title":"Grille B","description":"De B","criteria":[{"title":"Fond","description":"d","levels":[{"title":"Bas","description":"","points":0},{"title":"Haut","description":"x","points":2.5}]}]}`, w.ProfB))
	rb2 := one(t, f.do("POST", "/app/rubrics", body("Autre de B", nil, []float64{0, 1}), w.ProfB))
	cb := f.course(t, b, "Cours de B")
	qb := f.question(t, cb, b, "Q1", snapshot(t, rb, now), false)
	f.question(t, cb, b, "Q1 bis", snapshot(t, rb, now.Add(-time.Minute)), false) // the same content: one offer
	qb2 := f.question(t, cb, b, "Q2", snapshot(t, rb2, now.Add(time.Minute)), false)
	retired := f.question(t, cb, b, "Q3", snapshot(t, rb2, now), true)
	bare := f.question(t, cb, b, "Q4", nil, false)
	elsewhere := f.question(t, f.course(t, b, "Autre cours de B"), b, "Q5", snapshot(t, rb, now), false)

	list := "/app/rubrics/import/course/" + cb.String()
	post := func(course, question uuid.UUID) string {
		return fmt.Sprintf(`{"course_id":%q,"question_id":%q}`, course, question)
	}
	libraryA := func() int { return f.count(t, `SELECT count(*) FROM rubrics WHERE owner_id = $1`, a) }

	// Not shared (B is another org's professor): 404, nothing written.
	for _, rec := range []*httptest.ResponseRecorder{f.do("GET", list, "", w.ProfA), f.do("POST", "/app/rubrics/import/course", post(cb, qb), w.ProfA)} {
		if rec.Code != http.StatusNotFound || errCode(rec) != "not_found" || strings.Contains(rec.Body.String(), "Grille B") {
			t.Errorf("unshared: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := f.do("GET", "/app/rubrics/import/course/not-a-uuid", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}
	share := func(role string) {
		f.exec(t, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, $4, $2)
			ON CONFLICT (course_id, professor_id) DO UPDATE SET role = excluded.role`, cb, b, a, role)
	}
	share("read")
	for _, rec := range []*httptest.ResponseRecorder{f.do("GET", list, "", w.ProfA), f.do("POST", "/app/rubrics/import/course", post(cb, qb), w.ProfA)} {
		if rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeForbidden {
			t.Errorf("read share: %d %s", rec.Code, rec.Body)
		}
	}
	if libraryA() != 0 {
		t.Fatal("written on a refusal")
	}

	for _, role := range []string{"copy", "edit"} {
		share(role)
		rec := f.do("GET", list, "", w.ProfA)
		var offers struct {
			Rubrics []rubrics.CourseRubric `json:"rubrics"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &offers) != nil || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s list: %d %s", role, rec.Code, rec.Body)
		}
		if len(offers.Rubrics) != 2 || offers.Rubrics[0].QuestionID != qb2 || offers.Rubrics[1].QuestionID != qb || offers.Rubrics[1].Title != "Grille B" ||
			offers.Rubrics[1].TotalPoints != 2.5 || len(offers.Rubrics[1].Criteria) != 1 {
			t.Errorf("%s offers: %+v", role, offers.Rubrics)
		}
		rec = f.do("POST", "/app/rubrics/import/course", post(cb, qb), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s import: %d %s", role, rec.Code, rec.Body)
		}
		got := one(t, rec)
		c := got.Criteria[0]
		if got.Title != "Grille B" || got.Description != "De B" || got.Rev != 1 || got.TotalPoints != 2.5 || c.Title != "Fond" || c.Description != "d" ||
			len(c.Levels) != 2 || c.Levels[1].Title != "Haut" || c.Levels[1].Description != "x" || c.Levels[1].Points != 2.5 {
			t.Errorf("%s copy: %+v", role, got)
		}
		if c.ID == rb.Criteria[0].ID || c.Levels[0].ID == rb.Criteria[0].Levels[0].ID || c.Levels[1].ID == rb.Criteria[0].Levels[1].ID {
			t.Errorf("%s copy kept the ids", role)
		}
		if f.count(t, `SELECT count(*) FROM rubrics WHERE id = $1 AND owner_id = $2`, got.ID, a) != 1 {
			t.Errorf("%s copy not A's", role)
		}
		if rec := f.do("GET", "/app/rubrics/"+got.ID.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("B reads A's copy: %d", rec.Code)
		}
	}
	if got := f.audits(t, "rubric.created"); len(got) != 4 || !strings.Contains(got[3], `"import": "course"`) || !strings.Contains(got[3], qb.String()) ||
		!strings.Contains(got[3], cb.String()) || strings.Contains(got[3], "Grille") {
		t.Errorf("audit: %v", got)
	}
	// B's library and question unchanged.
	if f.count(t, `SELECT count(*) FROM rubrics WHERE owner_id = $1`, b) != 2 {
		t.Error("B's library changed")
	}

	// The question must be the course's, live and with a rubric.
	for name, qid := range map[string]uuid.UUID{"retired": retired, "no rubric": bare, "another course": elsewhere, "unknown": db.NewID()} {
		if rec := f.do("POST", "/app/rubrics/import/course", post(cb, qid), w.ProfA); rec.Code != http.StatusNotFound || errCode(rec) != "rubric_not_found" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for _, bad := range []string{`{}`, fmt.Sprintf(`{"course_id":%q}`, cb), `{"course_id":"x","question_id":"y"}`, post(cb, qb) + "x", `{"course_id":null,"question_id":null,"other":1}`} {
		if rec := f.do("POST", "/app/rubrics/import/course", bad, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("body %s: %d", bad, rec.Code)
		}
	}

	// The professor's own course.
	ra := one(t, f.do("POST", "/app/rubrics", body("Mienne", nil, []float64{0, 1}), w.ProfA))
	ca := f.course(t, a, "Mon cours")
	qa := f.question(t, ca, a, "QA", snapshot(t, ra, now), false)
	if rec := f.do("POST", "/app/rubrics/import/course", post(ca, qa), w.ProfA); rec.Code != http.StatusCreated || one(t, rec).Title != "Mienne" {
		t.Errorf("own course: %d %s", rec.Code, rec.Body)
	}

	// Another professor (B) has no share on A's course.
	if rec := f.do("GET", "/app/rubrics/import/course/"+ca.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("B on A's course: %d", rec.Code)
	}

	// The share suspended (the owner deactivated) then revoked: 404.
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, b)
	if rec := f.do("GET", list, "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("owner disabled: %d", rec.Code)
	}
	f.exec(t, `UPDATE accounts SET status = 'active' WHERE id = $1`, b)
	f.exec(t, `DELETE FROM course_collaborators WHERE course_id = $1 AND professor_id = $2`, cb, a)
	n := libraryA()
	for _, rec := range []*httptest.ResponseRecorder{f.do("GET", list, "", w.ProfA), f.do("POST", "/app/rubrics/import/course", post(cb, qb), w.ProfA)} {
		if rec.Code != http.StatusNotFound {
			t.Errorf("revoked: %d %s", rec.Code, rec.Body)
		}
	}
	if libraryA() != n {
		t.Error("written after the share ended")
	}

	// Impersonation reads the offers and cannot import; student and admin 403.
	w.EnsureImpersonation(t)
	if rec := f.do("GET", "/app/rubrics/import/course/"+ca.String(), "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation list: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/rubrics/import/course", post(ca, qa), w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation import: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []*http.Cookie{w.AdminC, w.StudentAC} {
		if rec := f.do("GET", "/app/rubrics/import/course/"+ca.String(), "", c); rec.Code != http.StatusForbidden {
			t.Errorf("list: %d", rec.Code)
		}
		if rec := f.do("POST", "/app/rubrics/import/course", post(ca, qa), c); rec.Code != http.StatusForbidden {
			t.Errorf("import: %d", rec.Code)
		}
	}
}

func csvBody(title, data string) string {
	raw, _ := json.Marshal(map[string]string{"title": title, "csv": data})
	return string(raw)
}

type rowErr struct {
	Line int    `json:"line"`
	Code string `json:"code"`
}

func rowErrs(t *testing.T, rec *httptest.ResponseRecorder) []rowErr {
	t.Helper()
	var b struct {
		Errors []rowErr `json:"errors"`
	}
	if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_csv" || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
		t.Fatalf("want invalid_csv: %d %s", rec.Code, rec.Body)
	}
	return b.Errors
}

// TestRubricImportCSV: the accepted shapes (header or not, comma,
// semicolon with decimal commas, tab, BOM, CRLF, quoting); each row error
// with its line; the bounds; nothing stored on a refusal.
func TestRubricImportCSV(t *testing.T) {
	f := newFixture(t)
	w := f.w
	imp := func(title, data string) *httptest.ResponseRecorder {
		return f.do("POST", "/app/rubrics/import/csv", csvBody(title, data), w.ProfA)
	}

	// Comma, header, quoting (a comma, a doubled quote, a newline), two
	// criteria in order of first appearance, rows interleaved.
	rec := imp("Grille CSV", "critère,niveau,points,description\n"+
		"Fond,Insuffisant,0,\"Rien, ou presque\"\n"+
		"Forme,Bas,0\n"+
		"Fond,Bien,4,\"Il dit \"\"oui\"\"\nsur deux lignes\"\n"+
		"\n"+
		"Forme,Haut,1.5,\n")
	if rec.Code != http.StatusCreated {
		t.Fatalf("comma: %d %s", rec.Code, rec.Body)
	}
	got := one(t, rec)
	if got.Title != "Grille CSV" || len(got.Criteria) != 2 || got.Criteria[0].Title != "Fond" || got.Criteria[1].Title != "Forme" ||
		len(got.Criteria[0].Levels) != 2 || got.Criteria[0].Levels[0].Description != "Rien, ou presque" ||
		got.Criteria[0].Levels[1].Description != "Il dit \"oui\"\nsur deux lignes" || got.Criteria[1].Levels[1].Points != 1.5 || got.TotalPoints != 5.5 {
		t.Errorf("comma: %+v", got)
	}

	// BOM, CRLF, semicolons and decimal commas, no header.
	rec = imp("Excel", "\uFEFFFond;Bas;0;\r\nFond;Haut;2,5;\"a;b\"\r\nForme;Seul;1\r\n")
	if rec.Code != http.StatusCreated {
		t.Fatalf("semicolon: %d %s", rec.Code, rec.Body)
	}
	if got := one(t, rec); len(got.Criteria) != 2 || got.Criteria[0].Title != "Fond" || got.Criteria[0].Levels[1].Points != 2.5 ||
		got.Criteria[0].Levels[1].Description != "a;b" || got.TotalPoints != 3.5 {
		t.Errorf("semicolon: %+v", got)
	}
	// Tabs, Arabic, a dash bullet allowed.
	rec = imp("سلم", "المعيار\tالمستوى\tالنقاط\tالوصف\nالمضمون\tجيد\t3\t- نقطة أولى\n")
	if rec.Code != http.StatusCreated || one(t, rec).Criteria[0].Levels[0].Description != "- نقطة أولى" {
		t.Errorf("tab: %d %s", rec.Code, rec.Body)
	}
	stored := f.count(t, `SELECT count(*) FROM rubrics`)
	if got := f.audits(t, "rubric.created"); len(got) != 3 || !strings.Contains(got[0], `"import": "csv"`) {
		t.Errorf("audit: %v", got)
	}

	// Each row error, with its line (a quoted newline counts).
	long := strings.Repeat("é", 101)
	errs := rowErrs(t, imp("R", "critère,niveau,points,description\n"+
		"A,N,1,\"deux\nlignes\"\n"+ // lines 2-3: fine
		"A,N\n"+ // 4
		"=SUM(A1),N,1\n"+ // 5
		",N,1\n"+ // 6
		"A,"+long+",1\n"+ // 7
		"A,N,abc\n"+ // 8
		"A,N,-1\n"+ // 9
		"A,N,1e3\n"+ // 10
		"A,N,1001\n"+ // 11
		"A,N,1.234\n"+ // 12
		"A,N,1,"+strings.Repeat("x", 1001)+"\n"+ // 13
		"A,N,1,,extra\n"+ // 14
		"A,@cmd,1\n"+ // 15
		"A,N,1,+1\n"+ // 16
		"A,-x,1\n"+ // 17
		"A,N,0x10\n"+ // 18
		"A,N,NaN\n"+ // 19
		"A,N\u202E,1\n"+ // 20: a bidi override
		"\"\n=1+1\",N,1\n"+ // 21-22: a leading newline hides nothing
		"A,\u00a0=2,1\n")) // 23: nor does a no-break space
	want := []rowErr{{4, "csv_columns"}, {5, "csv_formula"}, {6, "invalid_criterion_title"}, {7, "invalid_level_title"}, {8, "invalid_points"},
		{9, "invalid_points"}, {10, "invalid_points"}, {11, "invalid_points"}, {12, "invalid_points"}, {13, "invalid_level_description"},
		{14, "csv_columns"}, {15, "csv_formula"}, {16, "csv_formula"}, {17, "csv_formula"}, {18, "invalid_points"}, {19, "invalid_points"},
		{20, "invalid_level_title"}, {21, "csv_formula"}, {23, "csv_formula"}}
	if fmt.Sprint(errs) != fmt.Sprint(want) {
		t.Errorf("row errors:\n got %v\nwant %v", errs, want)
	}

	// 21 criteria, 11 levels.
	var b strings.Builder
	for i := 0; i < 21; i++ {
		fmt.Fprintf(&b, "C%d,N,1\n", i)
	}
	if errs := rowErrs(t, imp("R", b.String())); len(errs) != 1 || errs[0] != (rowErr{21, "invalid_criteria"}) {
		t.Errorf("21 criteria: %v", errs)
	}
	b.Reset()
	for i := 0; i < 11; i++ {
		fmt.Fprintf(&b, "C,N%d,%d\n", i, i)
	}
	if errs := rowErrs(t, imp("R", b.String())); len(errs) != 1 || errs[0] != (rowErr{11, "invalid_levels"}) {
		t.Errorf("11 levels: %v", errs)
	}
	// The largest rubric is taken: 20 × 10 rows.
	b.Reset()
	for i := 0; i < rubrics.MaxCriteria; i++ {
		for j := 0; j < rubrics.MaxLevels; j++ {
			fmt.Fprintf(&b, "C%d,N%d,%d\n", i, j, j)
		}
	}
	if rec := imp("Grande", b.String()); rec.Code != http.StatusCreated {
		t.Errorf("200 rows: %d %s", rec.Code, rec.Body)
	}
	stored++
	b.WriteString("C0,N,1\n")
	if errs := rowErrs(t, imp("R", b.String())); len(errs) != 1 || errs[0].Code != "csv_too_many_rows" || errs[0].Line != 201 {
		t.Errorf("201 rows: %v", errs)
	}
	// Malformed, empty, too large, a bad title, at most 20 errors listed.
	if errs := rowErrs(t, imp("R", "A,N,1\nA,b\"c\",1\n")); len(errs) != 1 || errs[0] != (rowErr{2, "csv_malformed"}) {
		t.Errorf("malformed: %v", errs)
	}
	for _, empty := range []string{"", "critère,niveau,points\n", "\n\n,,\n"} {
		if errs := rowErrs(t, imp("R", empty)); len(errs) != 1 || errs[0].Code != "csv_empty" {
			t.Errorf("empty %q: %v", empty, errs)
		}
	}
	if errs := rowErrs(t, imp("R", strings.Repeat("A,N,x\n", 30))); len(errs) != 20 {
		t.Errorf("errors listed: %d", len(errs))
	}
	big := strings.Repeat("A,N,1,"+strings.Repeat("x", 1000)+"\n", 300)
	if rec := imp("R", big); rec.Code != http.StatusBadRequest || errCode(rec) != "csv_too_large" {
		t.Errorf("too large: %d %s", rec.Code, rec.Body)
	}
	for _, title := range []string{"", "a\nb", strings.Repeat("t", 201)} {
		if rec := imp(title, "A,N,1\n"); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_title" {
			t.Errorf("title %q: %d %s", title, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", "/app/rubrics/import/csv", `{"title":"R","csv":"A,N,1","rev":1}`, w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}
	if n := f.count(t, `SELECT count(*) FROM rubrics`); n != stored {
		t.Errorf("refusals stored rubrics: %d, want %d", n, stored)
	}

	// The cap holds.
	f.exec(t, `INSERT INTO rubrics (id, owner_id, title, criteria) SELECT gen_random_uuid(), $1, 'x', '[{"id":"00000000-0000-0000-0000-000000000001","title":"C","description":"","levels":[]}]'
		FROM generate_series(1, $2::int)`, w.A.Professor.ID, rubrics.MaxRubrics-stored)
	if rec := imp("R", "A,N,1\n"); rec.Code != http.StatusConflict || errCode(rec) != "too_many_rubrics" {
		t.Errorf("cap: %d %s", rec.Code, rec.Body)
	}

	// Impersonation, the admin and a student cannot.
	w.EnsureImpersonation(t)
	if rec := f.do("POST", "/app/rubrics/import/csv", csvBody("R", "A,N,1"), w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []*http.Cookie{w.AdminC, w.StudentAC} {
		if rec := f.do("POST", "/app/rubrics/import/csv", csvBody("R", "A,N,1"), c); rec.Code != http.StatusForbidden {
			t.Errorf("import: %d", rec.Code)
		}
	}
}

// TestRubricTemplates: three per language, valid rubrics worth 20, never
// stored until copied; a copy is the professor's with new ids.
func TestRubricTemplates(t *testing.T) {
	f := newFixture(t)
	w := f.w
	read := func(q string, c *http.Cookie) []rubrics.Template {
		t.Helper()
		rec := f.do("GET", "/app/rubrics/templates"+q, "", c)
		var b struct {
			Templates []rubrics.Template `json:"templates"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
			t.Fatalf("templates%s: %d %s", q, rec.Code, rec.Body)
		}
		return b.Templates
	}
	if all := read("", w.ProfA); len(all) != 6 {
		t.Errorf("all: %d", len(all))
	}
	for _, lang := range rubrics.Languages {
		ts := read("?language="+lang, w.ProfA)
		keys := []string{}
		for _, tp := range ts {
			keys = append(keys, tp.Key)
			if tp.Language != lang || tp.TotalPoints != 20 {
				t.Errorf("%s %s: %+v", lang, tp.Key, tp)
			}
			// Each passes the editor's validation as it is.
			raw, _ := json.Marshal(map[string]any{"title": tp.Title, "description": tp.Description, "criteria": tp.Criteria})
			if rec := f.do("POST", "/app/rubrics", string(raw), w.ProfB); rec.Code != http.StatusCreated {
				t.Errorf("%s %s invalid: %d %s", lang, tp.Key, rec.Code, rec.Body)
			}
		}
		if strings.Join(keys, ",") != "report,presentation,project" {
			t.Errorf("%s keys: %v", lang, keys)
		}
	}
	if rec := f.do("GET", "/app/rubrics/templates?language=en", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_language" {
		t.Errorf("en: %d", rec.Code)
	}
	if n := f.count(t, `SELECT count(*) FROM rubrics WHERE owner_id = $1`, w.A.Professor.ID); n != 0 {
		t.Errorf("templates stored: %d", n)
	}

	seen := map[uuid.UUID]bool{}
	for _, tp := range rubrics.Templates("") {
		rec := f.do("POST", "/app/rubrics/from-template", fmt.Sprintf(`{"key":%q,"language":%q}`, tp.Key, tp.Language), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s/%s: %d %s", tp.Language, tp.Key, rec.Code, rec.Body)
		}
		got := one(t, rec)
		if got.Title != tp.Title || got.Description != tp.Description || got.Rev != 1 || got.TotalPoints != 20 || len(got.Criteria) != len(tp.Criteria) {
			t.Errorf("%s/%s copy: %+v", tp.Language, tp.Key, got)
		}
		for _, c := range got.Criteria {
			for _, id := range append([]uuid.UUID{c.ID}, func() (ids []uuid.UUID) {
				for _, l := range c.Levels {
					ids = append(ids, l.ID)
				}
				return
			}()...) {
				if id == uuid.Nil || seen[id] {
					t.Errorf("%s/%s: id %s reused", tp.Language, tp.Key, id)
				}
				seen[id] = true
			}
		}
		if rec := f.do("GET", "/app/rubrics/"+got.ID.String(), "", w.ProfB); rec.Code != http.StatusNotFound {
			t.Errorf("B reads A's copy: %d", rec.Code)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM rubrics WHERE owner_id = $1`, w.A.Professor.ID); n != 6 {
		t.Errorf("copies: %d", n)
	}
	if got := f.audits(t, "rubric.created"); !strings.Contains(got[len(got)-1], `"template": "project"`) || !strings.Contains(got[len(got)-1], `"language": "ar"`) {
		t.Errorf("audit: %v", got[len(got)-1])
	}
	for _, bad := range []string{`{"key":"report","language":"en"}`, `{"key":"x","language":"fr"}`, `{}`} {
		if rec := f.do("POST", "/app/rubrics/from-template", bad, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_template" {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}

	w.EnsureImpersonation(t)
	if got := read("", w.ImpersonatingA); len(got) != 6 {
		t.Errorf("impersonation reads: %d", len(got))
	}
	if rec := f.do("POST", "/app/rubrics/from-template", `{"key":"report","language":"fr"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation copy: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []*http.Cookie{w.AdminC, w.StudentAC} {
		if rec := f.do("GET", "/app/rubrics/templates", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("templates: %d", rec.Code)
		}
		if rec := f.do("POST", "/app/rubrics/from-template", `{"key":"report","language":"fr"}`, c); rec.Code != http.StatusForbidden {
			t.Errorf("copy: %d", rec.Code)
		}
	}
}
