package grading_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// The student's grades and the professor's view of one student (M3-T17).

// TestStats: nothing under five counted grades (the acceptance's
// hidden-below-5), then the mean and median (two decimals) and the buckets,
// boundaries included.
func TestStats(t *testing.T) {
	for name, tc := range map[string]struct {
		values       []float64
		hidden       bool
		mean, median float64
		buckets      [4]int
	}{
		"no grade":           {values: nil, hidden: true},
		"four grades":        {values: []float64{12, 8, 15, 20}, hidden: true},
		"five grades":        {values: []float64{20, 5, 15, 0, 10}, mean: 10, median: 10, buckets: [4]int{1, 1, 1, 2}},
		"the boundaries":     {values: []float64{4.99, 5, 9.99, 10, 14.99, 15, 20, 0}, mean: 10, median: 10, buckets: [4]int{2, 2, 2, 2}},
		"an even count":      {values: []float64{1, 2, 3, 4, 5, 6}, mean: 3.5, median: 3.5, buckets: [4]int{4, 2, 0, 0}},
		"all the same":       {values: []float64{12, 12, 12, 12, 12}, mean: 12, median: 12, buckets: [4]int{0, 0, 5, 0}},
		"a grade over 20":    {values: []float64{20, 20, 20, 20, 21}, mean: 20.2, median: 20, buckets: [4]int{0, 0, 0, 5}},
		"thirds are rounded": {values: []float64{10, 10, 10, 10, 10, 11}, mean: 10.17, median: 10, buckets: [4]int{0, 0, 6, 0}},
	} {
		got := grading.Stats(tc.values)
		if tc.hidden {
			if got != nil {
				t.Errorf("%s: %+v, want nothing", name, got)
			}
			continue
		}
		if got == nil || got.Count != len(tc.values) || !same(&got.Mean, tc.mean) || !same(&got.Median, tc.median) || got.Distribution != tc.buckets {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// The input is left as it was.
	in := []float64{3, 1, 2, 5, 4}
	if grading.Stats(in); !slices.Equal(in, []float64{3, 1, 2, 5, 4}) {
		t.Errorf("the input was reordered: %v", in)
	}
}

// published marks columns as published.
func published(cols []grading.BookColumn, ids ...int) []grading.BookColumn {
	out := slices.Clone(cols)
	for i := range out {
		for _, n := range ids {
			if out[i].ID == bid(n) {
				out[i].PublishedAt = at(-time.Hour)
			}
		}
	}
	return out
}

// TestStudentGradesVisibility (the engine, no database): a draft column
// gives the student nothing, a category's average and the final come only
// once every column behind them is published, and an unpublished rattrapage
// leaves the exam as if it did not exist.
func TestStudentGradesVisibility(t *testing.T) {
	cfg := grading.Config{Scale: 20, PassMark: 10, RattrapageRule: "best_of_two", FinalRounding: 0.5}
	cats := []grading.BookCategory{{ID: catA, Name: "CC", Weight: 40, Position: 0}, {ID: catB, Name: "Examen", Weight: 60, Position: 1}, {ID: catC, Name: "Bonus", Weight: 0, Position: 2}}
	ratt := manual(4, nil, 20, nil)
	examID := bid(3)
	ratt.Replaces = &examID
	// 1: a quiz of CC; 2: a manual column of CC; 3: the exam; 4: its
	// rattrapage; 5: without a category; 6: in the category that weighs 0.
	cols := []grading.BookColumn{quiz(1, &catA, "best", 0, time.Hour), manual(2, &catA, 10, nil), manual(3, &catB, 20, nil), ratt, manual(5, nil, 20, nil), manual(6, &catC, 20, nil)}
	students := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"}}
	facts := grading.Facts{
		Attempts: map[grading.CellKey]grading.Attempts{key(1, student): scored(12)},
		Grades: map[grading.CellKey]float64{key(2, student): 9, key(3, student): 5, key(4, student): 18, key(5, student): 7, key(6, student): 20,
			key(3, student2): 11},
		Overrides: map[grading.CellKey]grading.Override{key(2, student): {Value: 10, Reason: "draft-reason"}},
	}
	view := func(cols []grading.BookColumn) grading.StudentGradesView {
		v, ok := grading.StudentGrades(grading.Compute(cfg, cats, cols, students, facts, bookNow), student)
		if !ok {
			t.Fatal("the student has no line")
		}
		return v
	}
	ids := func(v grading.StudentGradesView) []uuid.UUID {
		out := []uuid.UUID{}
		for _, c := range v.Columns {
			out = append(out, c.ID)
		}
		return out
	}
	avg := func(v grading.StudentGradesView, cat uuid.UUID) (complete bool, average *float64, listed bool) {
		for _, c := range v.Categories {
			if c.ID == cat {
				return c.Complete, c.Average, true
			}
		}
		return false, nil, false
	}

	for name, tc := range map[string]struct {
		published []int
		columns   []int
		// cc, exam: the category's average (null: withheld); listed or not.
		ccListed, examListed bool
		cc, exam             float64
		final                float64 // null: not ready
	}{
		"nothing published":                         {nil, nil, false, false, null, null, null},
		"one quiz of two columns":                   {[]int{1}, []int{1}, true, false, null, null, null},
		"an override on a draft":                    {[]int{1, 3}, []int{1, 3}, true, true, null, null, null},
		"the exam without its rattrapage":           {[]int{1, 2, 3}, []int{1, 2, 3}, true, true, 16, null, null},
		"the rattrapage without its exam":           {[]int{1, 2, 4}, []int{1, 2, 4}, true, true, 16, null, null},
		"all that counts":                           {[]int{1, 2, 3, 4}, []int{1, 2, 3, 4}, true, true, 16, 18, 17},
		"a draft without a category holds nothing":  {[]int{1, 2, 3, 4, 6}, []int{1, 2, 3, 4, 6}, true, true, 16, 18, 17},
		"a draft that weighs nothing holds nothing": {[]int{1, 2, 3, 4, 5}, []int{1, 2, 3, 4, 5}, true, true, 16, 18, 17},
		"everything":                                {[]int{1, 2, 3, 4, 5, 6}, []int{1, 2, 3, 4, 6, 5}, true, true, 16, 18, 17},
	} {
		v := view(published(cols, tc.published...))
		want := []uuid.UUID{}
		for _, n := range tc.columns {
			want = append(want, bid(n))
		}
		if !slices.Equal(ids(v), want) {
			t.Errorf("%s: columns %v, want %v", name, ids(v), want)
		}
		_, cc, ccListed := avg(v, catA)
		_, exam, examListed := avg(v, catB)
		if ccListed != tc.ccListed || examListed != tc.examListed || !same(cc, tc.cc) || !same(exam, tc.exam) {
			t.Errorf("%s: categories %s", name, mustJSON(v.Categories))
		}
		ready := !isNull(tc.final)
		if v.FinalReady != ready || !same(v.Final, tc.final) || (v.Passed != nil) != ready {
			t.Errorf("%s: final %v %v %v", name, v.FinalReady, deref(v.Final), v.Passed)
		}
		// Nothing of a draft: neither its override's reason nor a number of it.
		if body := mustJSON(v); strings.Contains(body, "draft-reason") || strings.Contains(body, "reason") {
			t.Errorf("%s: a reason leaves: %s", name, body)
		}
	}

	// An unpublished rattrapage: the student's view is, byte for byte, the
	// one of a class without that column.
	without := slices.DeleteFunc(slices.Clone(cols), func(c grading.BookColumn) bool { return c.ID == bid(4) })
	got, want := view(published(cols, 1, 2, 3, 5, 6)), view(published(without, 1, 2, 3, 5, 6))
	// The category's average and the final wait for the rattrapage: the only difference.
	if c, a, _ := avg(got, catB); c || a != nil || got.FinalReady {
		t.Errorf("the exam's average with a draft rattrapage: %s", mustJSON(got))
	}
	if mustJSON(got.Columns) != mustJSON(want.Columns) {
		t.Errorf("an unpublished rattrapage changes the columns:\n%s\n%s", mustJSON(got.Columns), mustJSON(want.Columns))
	}
	if exam := got.Columns[2]; exam.ID != bid(3) || exam.Cell.Counts != nil || !same(exam.Cell.Value, 5) {
		t.Errorf("the exam: %s", mustJSON(exam))
	}
	// A published rattrapage whose exam is a draft does not name it.
	alone := view(published(cols, 4))
	if len(alone.Columns) != 1 || alone.Columns[0].ReplacesID != nil || strings.Contains(mustJSON(alone), bid(3).String()) {
		t.Errorf("a rattrapage alone: %s", mustJSON(alone))
	}
	// Both published: the link, the rattrapage's grade and what the exam counts for.
	both := view(published(cols, 3, 4))
	if exam, r := both.Columns[0], both.Columns[1]; !same(exam.Cell.Counts, 18) || !same(exam.Cell.Value, 5) || r.ReplacesID == nil || *r.ReplacesID != bid(3) || !same(r.Cell.Value, 18) {
		t.Errorf("both published: %s", mustJSON(both.Columns))
	}
	// A member the book does not list has no view.
	if _, ok := grading.StudentGrades(grading.Compute(cfg, cats, cols, students, facts, bookNow), bid(99)); ok {
		t.Error("a stranger has a view")
	}
}

func isNull(v float64) bool { return v != v }

// memberOf adds a student account of the org to a class and gives the
// member, the account and its session.
func (f *bookFixture) memberOf(t *testing.T, class uuid.UUID, name, status string) (member, account uuid.UUID, c *http.Cookie) {
	t.Helper()
	member, account = db.NewID(), db.NewID()
	token := "student-" + uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`, account, f.org, strings.ToLower(strings.ReplaceAll(name, " ", "."))+"@a.test", name)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, member, f.org, class, account, status)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, sha256($3::bytea), now() + interval '1 hour', $4)`, db.NewID(), account, token, f.org)
	return member, account, &http.Cookie{Name: auth.CookieName, Value: token}
}

func (f *bookFixture) publishColumn(t *testing.T, cols ...uuid.UUID) {
	t.Helper()
	for _, c := range cols {
		f.exec(t, `UPDATE assessments SET grades_published_at = $2 WHERE id = $1`, c, f.now.Add(-time.Minute))
	}
}

func (f *bookFixture) title(t *testing.T, col uuid.UUID, title string) {
	t.Helper()
	f.exec(t, `UPDATE assessments SET title = $2 WHERE id = $1`, col, title)
}

func (f *bookFixture) rattrapage(t *testing.T, exam uuid.UUID, max float64) uuid.UUID {
	t.Helper()
	f.n++
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, replaces_assessment_id, created_at, grades_final_at) VALUES ($1, $2, $3, 'manual', 'Rattrapage', $4, $5, $6, $6)`,
		id, f.org, f.class, max, exam, f.now.Add(-100*time.Hour).Add(time.Duration(f.n)*time.Minute))
	return id
}

// otherClass is another class of the same professor.
func (f *bookFixture) otherClass(t *testing.T) uuid.UUID {
	t.Helper()
	class := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		SELECT $1, org_id, course_id, semester_id, owner_id, 'Autre', 'BCDFGHJK', default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release FROM classes WHERE id = $2`, class, f.class)
	return class
}

func (f *bookFixture) gradesPath() string { return "/app/me/classes/" + f.class.String() + "/grades" }

// myGrades reads a student's grades and tells how many statements it took.
func (f *bookFixture) myGrades(t *testing.T, c *http.Cookie) (grading.StudentGradesView, string, int64) {
	t.Helper()
	before := f.queries.Count()
	rec := f.do("GET", f.gradesPath(), "", c)
	took := f.queries.Count() - before
	if rec.Code != http.StatusOK {
		t.Fatalf("grades: %d %s", rec.Code, rec.Body)
	}
	var v grading.StudentGradesView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v, rec.Body.String(), took
}

func columnOf(v grading.StudentGradesView, id uuid.UUID) *grading.StudentColumn {
	for i := range v.Columns {
		if v.Columns[i].ID == id {
			return &v.Columns[i]
		}
	}
	return nil
}

var uuidLike = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// strings collects every key and every string of a decoded JSON value.
func jsonStrings(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, y := range x {
			*out = append(*out, k)
			jsonStrings(y, out)
		}
	case []any:
		for _, y := range x {
			jsonStrings(y, out)
		}
	case string:
		*out = append(*out, x)
	}
}

// TestMyGrades: the student's route against the database: drafts invisible,
// averages and the final only once everything behind them is published,
// the class's numbers hidden under five grades and exact from five, no one
// else's identity, access, and the same statements whatever the class.
func TestMyGrades(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	f.exec(t, `UPDATE classes SET grading_config = '{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.5}' WHERE id = $1`, f.class)
	// The world's student is the one who reads.
	me := db.NewID()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, me, f.org, f.class, w.StudentA.ID)

	// Nothing yet.
	empty, _, baseline := f.myGrades(t, w.StudentAC)
	if len(empty.Columns) != 0 || len(empty.Categories) != 0 || empty.FinalReady || empty.Final != nil || empty.Rules.PassMark != 10 || !empty.ServerTime.Equal(f.now) {
		t.Fatalf("empty: %+v", empty)
	}

	cc, exam := f.category(t, "CC", 40, 0), f.category(t, "Examen", 60, 1)
	past := f.now.Add(-time.Hour)
	q1 := f.quiz(t, &cc, "scheduled", "best", 0, past)
	m2 := f.manual(t, &cc, 10, nil)
	m1 := f.manual(t, &exam, 20, &past)
	ratt := f.rattrapage(t, m1, 20)
	f.title(t, q1, "Quiz un")
	f.title(t, m2, "Oral brouillon")
	f.title(t, m1, "Examen final")
	f.title(t, ratt, "Session de rattrapage")

	type other struct{ member, account uuid.UUID }
	others := map[string]other{}
	var cookies = map[string]*http.Cookie{}
	for _, name := range []string{"Bilal Caché", "Chadia Secrète", "Driss Discret", "Emna Masquée"} {
		m, a, c := f.memberOf(t, f.class, name, "active")
		others[name], cookies[name] = other{m, a}, c
	}
	bilal, chadia, driss, emna := others["Bilal Caché"].member, others["Chadia Secrète"].member, others["Driss Discret"].member, others["Emna Masquée"].member
	removed, _, removedC := f.memberOf(t, f.class, "Farid Parti", "removed")
	pending, _, pendingC := f.memberOf(t, f.class, "Ghita Attente", "pending")

	// Me: the quiz 12 by myself, 14 by the professor; the oral (a draft) 9/10
	// overridden; the exam 5; the rattrapage 18.
	fourteen, ten := 14.0, 10.0
	f.attempt(t, q1, me, 1, "scored", 6, 10)
	f.override(t, q1, me, &fourteen, "quiz-reason-secret")
	f.grade(t, m2, me, 9)
	f.override(t, m2, me, &ten, "draft-reason-secret")
	f.grade(t, m1, me, 5)
	f.grade(t, ratt, me, 18)
	// The exam for the others: 10, 15, 20; Emna excused; members who are not active do not count.
	f.grade(t, m1, bilal, 10)
	f.grade(t, m1, chadia, 15)
	f.grade(t, m1, driss, 20)
	f.override(t, m1, emna, nil, "certificat")
	f.grade(t, m1, removed, 20)
	f.grade(t, m1, pending, 20)
	f.attempt(t, q1, bilal, 1, "scored", 10, 10)

	// All drafts: nothing, whatever is in them.
	v, body, took := f.myGrades(t, w.StudentAC)
	if len(v.Columns) != 0 || len(v.Categories) != 0 || v.FinalReady || v.Final != nil || v.Passed != nil {
		t.Errorf("drafts: %s", body)
	}
	if took != baseline {
		t.Errorf("statements: %d with data, %d empty", took, baseline)
	}
	for _, s := range []string{"Quiz un", "Oral brouillon", "Examen final", "Session de", "secret", q1.String(), m1.String(), m2.String(), ratt.String(), cc.String(), exam.String()} {
		if strings.Contains(body, s) {
			t.Errorf("drafts: the answer carries %q: %s", s, body)
		}
	}

	// The quiz and the exam published; the oral and the rattrapage stay drafts.
	f.publishColumn(t, q1, m1)
	v, body, took = f.myGrades(t, w.StudentAC)
	if took != baseline {
		t.Errorf("statements: %d once published, %d empty", took, baseline)
	}
	if len(v.Columns) != 2 || v.Columns[0].ID != q1 || v.Columns[1].ID != m1 {
		t.Fatalf("columns: %s", body)
	}
	// The quiz: the professor's grade, my own result next to it, never the reason.
	if c := v.Columns[0]; c.Kind != "quiz" || c.Title != "Quiz un" || c.CategoryID == nil || *c.CategoryID != cc || c.Cell.Status != "graded" || !same(c.Cell.Value, 14) ||
		!c.Cell.Overridden || !same(c.Cell.Raw, 12) || c.Cell.Points != nil || !c.PublishedAt.Equal(f.now.Add(-time.Minute)) {
		t.Errorf("the quiz: %s", mustJSON(c))
	}
	// The exam: my own grade in its points, nothing of the rattrapage; four
	// counted grades (5, 10, 15, 20; Emna excused): no numbers.
	if c := v.Columns[1]; c.Kind != "manual" || c.MaxPoints != 20 || !same(c.Cell.Value, 5) || !same(c.Cell.Points, 5) || c.Cell.Counts != nil || c.Cell.Overridden || c.ReplacesID != nil || c.Stats != nil {
		t.Errorf("the exam: %s", mustJSON(c))
	}
	// Hidden is null: neither zeros nor a count.
	if !strings.Contains(body, `"stats":null`) || strings.Contains(body, `"count":4`) || strings.Contains(body, `"count":0`) {
		t.Errorf("under five grades: %s", body)
	}
	// Both categories are listed, neither average is ready (a draft in each), no final.
	if len(v.Categories) != 2 || v.Categories[0].ID != cc || v.Categories[1].ID != exam || v.Categories[0].Complete || v.Categories[1].Complete ||
		v.Categories[0].Average != nil || v.Categories[1].Average != nil || v.FinalReady || v.Final != nil || v.Passed != nil {
		t.Errorf("averages with drafts: %s", body)
	}
	for _, s := range []string{"Oral brouillon", "Session de", "secret", "reason", m2.String(), ratt.String()} {
		if strings.Contains(body, s) {
			t.Errorf("the answer carries %q of a draft: %s", s, body)
		}
	}

	// Emna no longer excused: missing, a 0. Four graded cells: still no
	// numbers (M3-T23: a missing cell never counts toward the five).
	f.exec(t, `DELETE FROM grade_overrides WHERE assessment_id = $1 AND member_id = $2`, m1, emna)
	v, _, _ = f.myGrades(t, w.StudentAC)
	if st := columnOf(v, m1).Stats; st != nil {
		t.Errorf("four graded, one missing: %s", mustJSON(st))
	}
	// The quiz is over: Chadia, Driss and Emna are missing, Bilal 20, me 14:
	// two graded, no numbers.
	if s := columnOf(v, q1).Stats; s != nil {
		t.Errorf("the quiz's numbers with two graded: %s", mustJSON(s))
	}
	// Emna's exam graded (0): five graded cells, the numbers, exact: 0, 5,
	// 10, 15, 20.
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, 0, $5)`, m1, emna, f.org, f.class, w.A.Professor.ID)
	v, body, _ = f.myGrades(t, w.StudentAC)
	st := columnOf(v, m1).Stats
	if st == nil || st.Count != 5 || st.Mean != 10 || st.Median != 10 || st.Distribution != [4]int{1, 1, 1, 2} {
		t.Errorf("five grades: %s", mustJSON(st))
	}
	// The numbers are numbers: the stats' keys, nothing else.
	var raw struct {
		Columns []struct {
			Stats map[string]any `json:"stats"`
		} `json:"columns"`
	}
	_ = json.Unmarshal([]byte(body), &raw)
	shown := 0
	for _, c := range raw.Columns {
		if c.Stats == nil {
			continue // under five graded cells
		}
		shown++
		keys := []string{}
		for k := range c.Stats {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"count", "distribution", "mean", "median"}) {
			t.Errorf("stats keys: %v", keys)
		}
	}
	if shown == 0 {
		t.Error("no column with numbers: the keys check proves nothing")
	}

	// No one else's identity (the acceptance): not a name, an email, a
	// member id or an account id anywhere in the answer, keys included; the
	// only ids are the published columns' and the categories'.
	identity := func(body string) {
		t.Helper()
		var doc any
		if err := json.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatal(err)
		}
		var all []string
		jsonStrings(doc, &all)
		forbidden := []string{removed.String(), pending.String(), "Farid", "Ghita", "farid", "ghita", "@a.test", w.A.Professor.ID.String()}
		for name, o := range others {
			first, last, _ := strings.Cut(name, " ")
			forbidden = append(forbidden, o.member.String(), o.account.String(), name, first, last, strings.ToLower(first))
		}
		for _, s := range all {
			for _, bad := range forbidden {
				if strings.Contains(s, bad) {
					t.Errorf("the answer carries %q in %q", bad, s)
				}
			}
			if s == "member_id" || s == "account_id" || s == "email" || s == "students" || s == "min" || s == "max" {
				t.Errorf("the answer has a %q field", s)
			}
		}
		allowed := []string{q1.String(), m1.String(), m2.String(), ratt.String(), cc.String(), exam.String()}
		for _, id := range uuidLike.FindAllString(body, -1) {
			if !slices.Contains(allowed, id) {
				t.Errorf("the answer carries the id %s", id)
			}
		}
	}
	identity(body)

	// The rattrapage published: the link, its grade, what the exam counts
	// for, and the exam category's average (18, the better of the two). The
	// oral is still a draft: no CC average, no final.
	f.publishColumn(t, ratt)
	v, body, _ = f.myGrades(t, w.StudentAC)
	if len(v.Columns) != 3 || v.Columns[2].ID != ratt || v.Columns[2].ReplacesID == nil || *v.Columns[2].ReplacesID != m1 || !same(v.Columns[2].Cell.Value, 18) ||
		!same(columnOf(v, m1).Cell.Counts, 18) || !same(columnOf(v, m1).Cell.Value, 5) || v.Columns[2].Stats != nil {
		t.Errorf("with the rattrapage: %s", body)
	}
	if !v.Categories[1].Complete || !same(v.Categories[1].Average, 18) || v.Categories[0].Complete || v.Categories[0].Average != nil || v.FinalReady || v.Final != nil {
		t.Errorf("averages with the rattrapage: %s", body)
	}

	// Everything published: CC (14 + 20) / 2 = 17; the final 0.4 × 17 + 0.6 × 18 = 17.6, 17.5 at the half.
	f.publishColumn(t, m2)
	v, body, took = f.myGrades(t, w.StudentAC)
	if c := columnOf(v, m2); c == nil || !same(c.Cell.Value, 20) || !same(c.Cell.Points, 10) || !c.Cell.Overridden || c.Cell.Raw != nil || c.MaxPoints != 10 {
		t.Errorf("the oral: %s", body)
	}
	if !same(v.Categories[0].Average, 17) || !v.FinalReady || !same(v.Final, 17.5) || v.Passed == nil || !*v.Passed {
		t.Errorf("the final: %s", body)
	}
	if strings.Contains(body, "secret") || strings.Contains(body, "reason") {
		t.Errorf("a reason leaves: %s", body)
	}
	if took != baseline {
		t.Errorf("statements: %d with everything, %d empty", took, baseline)
	}
	identity(body)

	// Each student reads their own line: Bilal's quiz is his.
	bv, bbody, _ := f.myGrades(t, cookies["Bilal Caché"])
	if c := columnOf(bv, q1); c == nil || !same(c.Cell.Value, 20) || c.Cell.Overridden {
		t.Errorf("Bilal's quiz: %s", bbody)
	}
	if strings.Contains(bbody, "Student A") || strings.Contains(bbody, me.String()) || strings.Contains(bbody, w.StudentA.ID.String()) {
		t.Errorf("Bilal reads someone else: %s", bbody)
	}
	// Emna: graded 0 at the exam, pending at the oral (no date).
	ev, ebody, _ := f.myGrades(t, cookies["Emna Masquée"])
	if c, o := columnOf(ev, m1), columnOf(ev, m2); c.Cell.Status != "graded" || !same(c.Cell.Value, 0) || o.Cell.Status != "pending" || o.Cell.Value != nil {
		t.Errorf("Emna: %s", ebody)
	}
	// An excusal is told, its reason is not.
	f.override(t, m1, emna, nil, "certificat")
	if ev, ebody, _ = f.myGrades(t, cookies["Emna Masquée"]); columnOf(ev, m1).Cell.Status != "excused" || columnOf(ev, m1).Cell.Value != nil || strings.Contains(ebody, "certificat") {
		t.Errorf("Emna excused: %s", ebody)
	}

	// A withdrawn publication takes the column and what it fed away again.
	f.exec(t, `UPDATE assessments SET grades_published_at = NULL WHERE id = $1`, m1)
	v, body, _ = f.myGrades(t, w.StudentAC)
	if columnOf(v, m1) != nil || v.FinalReady || v.Final != nil || strings.Contains(body, "Examen final") || strings.Contains(body, m1.String()) {
		t.Errorf("after a withdrawal: %s", body)
	}
	if c := columnOf(v, ratt); c == nil || c.ReplacesID != nil {
		t.Errorf("the rattrapage of a withdrawn exam: %s", body)
	}

	// The same statements for a larger class.
	f.exec(t, `WITH s AS (SELECT gen_random_uuid() AS acc, gen_random_uuid() AS mem, g FROM generate_series(1, 60) g),
		a AS (INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT acc, 'student', $1, 'more-' || g || '@b.test', 'Zed ' || g FROM s),
		m AS (INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT mem, $1, $2, acc, 'active' FROM s)
		INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) SELECT $3, mem, $1, $2, 10, $4 FROM s`, f.org, f.class, m2, w.A.Professor.ID)
	if v, _, took = f.myGrades(t, w.StudentAC); took != baseline || columnOf(v, m2).Stats == nil || columnOf(v, m2).Stats.Count != 61 {
		t.Errorf("the larger class: %d statements (%d empty), %s", took, baseline, mustJSON(columnOf(v, m2)))
	}
	if got := f.do("GET", f.gradesPath(), "", w.StudentAC).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: %q", got)
	}

	// Access: an active member of the class only.
	otherClass := f.otherClass(t)
	_, _, elsewhere := f.memberOf(t, otherClass, "Hind Ailleurs", "active")
	foreign := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, 'foreign@b.test', 'Ilyas Autre')`, foreign, w.B.Org.ID)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, sha256('foreign-token'::bytea), now() + interval '1 hour', $3)`, db.NewID(), foreign, w.B.Org.ID)
	for name, req := range map[string]struct {
		c    *http.Cookie
		path string
		code int
	}{
		"a student of another class": {elsewhere, f.gradesPath(), http.StatusNotFound},
		"a student of another org":   {&http.Cookie{Name: auth.CookieName, Value: "foreign-token"}, f.gradesPath(), http.StatusNotFound},
		"a removed member":           {removedC, f.gradesPath(), http.StatusNotFound},
		"a pending member":           {pendingC, f.gradesPath(), http.StatusNotFound},
		"the professor":              {w.ProfA, f.gradesPath(), http.StatusForbidden},
		"another professor":          {w.ProfB, f.gradesPath(), http.StatusForbidden},
		"the admin":                  {w.AdminC, f.gradesPath(), http.StatusForbidden},
		"an impersonation":           {w.ImpersonatingA, f.gradesPath(), http.StatusForbidden},
		"signed out":                 {nil, f.gradesPath(), http.StatusUnauthorized},
		"another class of mine":      {w.StudentAC, "/app/me/classes/" + otherClass.String() + "/grades", http.StatusNotFound},
		"an unknown class":           {w.StudentAC, "/app/me/classes/" + uuid.NewString() + "/grades", http.StatusNotFound},
		"not an id":                  {w.StudentAC, "/app/me/classes/x/grades", http.StatusNotFound},
	} {
		if rec := f.do("GET", req.path, "", req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		} else if strings.Contains(rec.Body.String(), "Quiz un") {
			t.Errorf("%s reads a grade: %s", name, rec.Body)
		}
	}
}

// TestMemberGrades: the professor's page for one student: the gradebook's
// line as the owner sees it (drafts included), the attempts with their
// times, scores and device log, and the owner only.
func TestMemberGrades(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	f.exec(t, `UPDATE classes SET grading_config = '{"scale":20,"pass_mark":10,"rattrapage_rule":"best_of_two","final_rounding":0.5}' WHERE id = $1`, f.class)
	cc, exam := f.category(t, "CC", 40, 0), f.category(t, "Examen", 60, 1)
	past := f.now.Add(-time.Hour)
	q1 := f.quiz(t, &cc, "scheduled", "best", 0, past)
	q2 := f.quiz(t, &cc, "scheduled", "last", 0, f.now.Add(time.Hour))
	m1 := f.manual(t, &exam, 40, &past)
	f.title(t, q1, "Quiz un")
	f.title(t, q2, "Quiz deux")
	f.publishColumn(t, q1)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	gone := f.member(t, "Chadia", "removed")
	path := func(m uuid.UUID) string {
		return "/app/classes/" + f.class.String() + "/members/" + m.String() + "/grades"
	}
	read := func(m uuid.UUID) (grading.MemberGradesView, string, int64) {
		t.Helper()
		before := f.queries.Count()
		rec := f.do("GET", path(m), "", w.ProfA)
		took := f.queries.Count() - before
		if rec.Code != http.StatusOK {
			t.Fatalf("member grades: %d %s", rec.Code, rec.Body)
		}
		var v grading.MemberGradesView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v, rec.Body.String(), took
	}

	// Without anything: the columns with pending or missing cells, no attempt.
	v, body, baseline := read(amina)
	if !v.Listed || len(v.Columns) != 3 || len(v.Quizzes) != 0 || len(v.Categories) != 2 || v.Rules.PassMark != 10 || !v.ServerTime.Equal(f.now) {
		t.Fatalf("empty: %s", body)
	}

	f.attempt(t, q1, amina, 1, "scored", 6, 10)
	f.attempt(t, q1, amina, 2, "scored", 8, 10)
	f.attempt(t, q2, amina, 1, "in_progress", 0, 8)
	f.attempt(t, q1, bilal, 1, "scored", 10, 10)
	f.attempt(t, q1, gone, 1, "scored", 3, 10)
	f.grade(t, m1, amina, 30)
	eighteen := 18.0
	f.override(t, q1, amina, &eighteen, "erreur de barème")
	t0 := f.now.Add(-30 * time.Hour)
	log := func(entries ...string) string {
		parts := []string{}
		for i, fp := range entries {
			parts = append(parts, `{"at":"`+t0.Add(time.Duration(i)*time.Minute).Format(time.RFC3339)+`","fp":"`+fp+`"}`)
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	setLog := func(quiz, member uuid.UUID, no int, entries ...string) {
		f.exec(t, `UPDATE attempts SET device_log = $4::jsonb WHERE assessment_id = $1 AND member_id = $2 AND attempt_no = $3`, quiz, member, no, log(entries...))
	}
	setLog(q1, amina, 1, "fp-phone-aaaa", "fp-laptop-bbbb", "fp-phone-aaaa")
	setLog(q1, amina, 2, "fp-laptop-bbbb")
	setLog(q2, amina, 1, "fp-tablet-cccc")
	setLog(q1, bilal, 1, "fp-bilal-dddd", "fp-bilal-eeee")

	v, body, took := read(amina)
	if took != baseline {
		t.Errorf("statements: %d with data, %d empty", took, baseline)
	}
	// The line as the gradebook has it: the draft columns too, the override with its reason.
	if len(v.Columns) != 3 || v.Columns[0].ID != q1 || v.Columns[1].ID != q2 || v.Columns[2].ID != m1 || v.Columns[0].PublishedAt == nil || v.Columns[1].PublishedAt != nil || v.Columns[2].PublishedAt != nil {
		t.Fatalf("columns: %s", body)
	}
	if c := v.Columns[0].Cell; !cellIs(c, "graded", 18) || !c.Overridden || !same(c.Raw, 16) || c.Reason != "erreur de barème" {
		t.Errorf("the quiz: %s", mustJSON(c))
	}
	if c := v.Columns[2]; !cellIs(c.Cell, "graded", 15) || !same(c.Cell.Points, 30) || c.MaxPoints != 40 || c.Kind != "manual" || c.CategoryID == nil || *c.CategoryID != exam {
		t.Errorf("the exam: %s", mustJSON(c))
	}
	if !cellIs(v.Columns[1].Cell, "pending", null) {
		t.Errorf("the open quiz: %s", mustJSON(v.Columns[1]))
	}
	// CC 18; the final 0.4 × 18 + 0.6 × 15 = 16.2, 16 at the half: the gradebook's own.
	book, _ := f.read(t)
	row := book.Students[0]
	if !same(v.Categories[0].Average, 18) || !same(v.Categories[1].Average, 15) || !same(v.Final, 16.2) || !same(v.FinalRounded, 16) || v.Passed == nil || !*v.Passed ||
		!same(v.Final, *row.Final) || mustJSON(v.Columns[0].Cell) != mustJSON(row.Cells[0]) {
		t.Errorf("the line: %s", body)
	}
	// The attempts by quiz: number, state, times, the score in points over the attempt's total.
	if len(v.Quizzes) != 2 || v.Quizzes[0].QuizID != q1 || v.Quizzes[0].Title != "Quiz un" || len(v.Quizzes[0].Attempts) != 2 || v.Quizzes[1].QuizID != q2 || len(v.Quizzes[1].Attempts) != 1 {
		t.Fatalf("quizzes: %s", body)
	}
	a1, a2, running := v.Quizzes[0].Attempts[0], v.Quizzes[0].Attempts[1], v.Quizzes[1].Attempts[0]
	if a1.AttemptNo != 1 || a1.State != "scored" || !same(a1.Score, 6) || a1.Total != 10 || !a1.StartedAt.Equal(t0) || a1.SubmittedAt == nil || !a1.SubmittedAt.Equal(t0.Add(time.Minute)) ||
		a2.AttemptNo != 2 || !same(a2.Score, 8) {
		t.Errorf("the scored attempts: %s", mustJSON(v.Quizzes[0]))
	}
	if running.State != "in_progress" || running.Score != nil || running.SubmittedAt != nil || running.Total != 8 {
		t.Errorf("the attempt in progress: %s", mustJSON(running))
	}
	// The device log: each entry's time and its device by number (the first
	// seen is 1), a switch when an attempt saw more than one; never the hash.
	devices := func(a grading.MemberAttempt) []int {
		out := []int{}
		for _, d := range a.Devices {
			out = append(out, d.Device)
		}
		return out
	}
	if !slices.Equal(devices(a1), []int{1, 2, 1}) || !a1.DeviceSwitch || !a1.Devices[1].At.Equal(t0.Add(time.Minute)) ||
		!slices.Equal(devices(a2), []int{2}) || a2.DeviceSwitch || !slices.Equal(devices(running), []int{3}) || running.DeviceSwitch {
		t.Errorf("the device log: %s", mustJSON(v.Quizzes))
	}
	for _, s := range []string{"fp-", `"fp"`, "secret-key", "snapshot", "Bilal", bilal.String()} {
		if strings.Contains(body, s) {
			t.Errorf("the answer carries %q: %s", s, body)
		}
	}
	// Bilal's own page: his attempt, his switch.
	if bv, bbody, _ := read(bilal); len(bv.Quizzes) != 1 || !slices.Equal(devices(bv.Quizzes[0].Attempts[0]), []int{1, 2}) || !bv.Quizzes[0].Attempts[0].DeviceSwitch || !cellIs(bv.Columns[0].Cell, "graded", 20) {
		t.Errorf("Bilal: %s", bbody)
	}
	// A removed member: not in the gradebook, the attempts stay.
	if gv, gbody, _ := read(gone); gv.Listed || len(gv.Columns) != 0 || len(gv.Categories) != 0 || gv.Final != nil || len(gv.Quizzes) != 1 || !same(gv.Quizzes[0].Attempts[0].Score, 3) {
		t.Errorf("a removed member: %s", gbody)
	}
	// A log that is not one shows nothing and breaks nothing.
	f.exec(t, `UPDATE attempts SET device_log = '[{"at": 3}, {"x": 1}]' WHERE assessment_id = $1 AND member_id = $2`, q1, gone)
	if gv, gbody, _ := read(gone); len(gv.Quizzes[0].Attempts[0].Devices) != 0 || gv.Quizzes[0].Attempts[0].DeviceSwitch {
		t.Errorf("a broken log: %s", gbody)
	}

	// The same statements for a larger class.
	f.exec(t, `WITH s AS (SELECT gen_random_uuid() AS acc, gen_random_uuid() AS mem, g FROM generate_series(1, 40) g),
		a AS (INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT acc, 'student', $1, 'more-' || g || '@a.test', 'Zed ' || g FROM s)
		INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT mem, $1, $2, acc, 'active' FROM s`, f.org, f.class)
	if _, _, took = read(amina); took != baseline {
		t.Errorf("statements: %d for the larger class, %d empty", took, baseline)
	}
	if got := f.do("GET", path(amina), "", w.ProfA).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control: %q", got)
	}

	// Access: the class's owner only.
	otherClass := f.otherClass(t)
	stranger, _, _ := f.memberOf(t, otherClass, "Hind Ailleurs", "active")
	colleague := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', 'colleague@a.test', 'Colleague')`, colleague)
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.org, colleague)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, sha256('colleague-token'::bytea), now() + interval '1 hour', $3)`, db.NewID(), colleague, f.org)
	_, _, classmate := f.memberOf(t, f.class, "Driss Camarade", "active")
	for name, req := range map[string]struct {
		c    *http.Cookie
		path string
		code int
	}{
		"another professor":            {w.ProfB, path(amina), http.StatusNotFound},
		"a colleague of the same org":  {&http.Cookie{Name: auth.CookieName, Value: "colleague-token"}, path(amina), http.StatusNotFound},
		"a student":                    {w.StudentAC, path(amina), http.StatusForbidden},
		"a classmate":                  {classmate, path(amina), http.StatusForbidden},
		"the admin":                    {w.AdminC, path(amina), http.StatusForbidden},
		"signed out":                   {nil, path(amina), http.StatusUnauthorized},
		"an impersonation":             {w.ImpersonatingA, path(amina), http.StatusOK},
		"a member of another class":    {w.ProfA, path(stranger), http.StatusNotFound},
		"an unknown member":            {w.ProfA, path(uuid.New()), http.StatusNotFound},
		"not an id":                    {w.ProfA, "/app/classes/" + f.class.String() + "/members/x/grades", http.StatusNotFound},
		"the member in another class":  {w.ProfA, "/app/classes/" + otherClass.String() + "/members/" + amina.String() + "/grades", http.StatusNotFound},
		"an unknown class, the member": {w.ProfA, "/app/classes/" + uuid.NewString() + "/members/" + amina.String() + "/grades", http.StatusNotFound},
	} {
		if rec := f.do("GET", req.path, "", req.c); rec.Code != req.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
}

// TestStatsGradedThreshold (M3-T23, Round 104): a published column's class
// numbers appear only once five cells are graded; missing cells (a 0) count
// in them then, but never toward the five: one graded student and four
// absent ones would otherwise learn that the others scored 0.
func TestStatsGradedThreshold(t *testing.T) {
	cfg := grading.Config{Scale: 20, PassMark: 10, RattrapageRule: "best_of_two"}
	past := bookNow.Add(-time.Hour)
	col := manual(1, nil, 20, &past) // over: an empty cell is missing
	col.PublishedAt = at(-time.Hour)
	run := func(graded []float64, missing int) *grading.ColumnStats {
		t.Helper()
		var students []grading.BookStudent
		facts := grading.Facts{Grades: map[grading.CellKey]float64{}}
		for i := range len(graded) + missing {
			id := bid(100 + i)
			students = append(students, grading.BookStudent{MemberID: id, Name: fmt.Sprintf("S%02d", i), Status: "active"})
			if i < len(graded) {
				facts.Grades[key(1, id)] = graded[i]
			}
		}
		v, ok := grading.StudentGrades(grading.Compute(cfg, nil, []grading.BookColumn{col}, students, facts, bookNow), students[0].MemberID)
		if !ok || len(v.Columns) != 1 {
			t.Fatalf("no column: %+v", v)
		}
		return v.Columns[0].Stats
	}
	if s := run([]float64{14}, 4); s != nil {
		t.Errorf("one graded, four missing: %+v", s)
	}
	if s := run([]float64{8, 12, 14, 16}, 3); s != nil {
		t.Errorf("four graded, three missing: %+v", s)
	}
	// Five graded and one missing: the numbers, over the six cells.
	if s := run([]float64{8, 12, 14, 16, 20}, 1); s == nil || s.Count != 6 || !same(&s.Mean, 11.67) || s.Median != 13 || s.Distribution != [4]int{1, 1, 2, 2} {
		t.Errorf("five graded, one missing: %+v", s)
	}
}

// A dropped cell is shown to the student as "non comptée" only once the
// category is complete (every column published): before, it would tell
// where the cell stands among grades not yet shown (M10-T05).
func TestStudentGradesDropped(t *testing.T) {
	cs := []grading.BookCategory{{ID: catA, Name: "CC", Weight: 1, DropLowest: 1}}
	cols := []grading.BookColumn{manual(1, &catA, 20, nil), manual(2, &catA, 20, nil), manual(3, &catA, 20, nil)}
	for i := range cols {
		p := bookNow
		cols[i].PublishedAt = &p
	}
	cols[2].PublishedAt = nil
	facts := grading.Facts{Grades: map[grading.CellKey]float64{key(1, student): 4, key(2, student): 14, key(3, student): 9}}
	view := func() grading.StudentGradesView {
		v, _ := grading.StudentGrades(grading.Compute(grading.DefaultConfig(), cs, cols, one(student), facts, bookNow), student)
		return v
	}
	for _, c := range view().Columns {
		if c.Cell.Dropped {
			t.Fatalf("a column shown as dropped before the category is complete: %+v", c)
		}
	}
	p := bookNow
	cols[2].PublishedAt = &p
	v := view()
	got := map[uuid.UUID]bool{}
	for _, c := range v.Columns {
		got[c.ID] = c.Cell.Dropped
	}
	if !got[bid(1)] || got[bid(2)] || got[bid(3)] || v.Categories[0].Average == nil || *v.Categories[0].Average != 11.5 {
		t.Errorf("dropped %v, categories %+v", got, v.Categories[0])
	}
}
