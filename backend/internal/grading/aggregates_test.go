package grading_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// The gradebook's aggregates and rules (UX11-T01s): readiness, the summary,
// a column excluded from the averages, the "average of both" rattrapage
// rule and the automatic release of fully graded manual columns.

// TestReadiness: each column's readiness, the first that applies.
func TestReadiness(t *testing.T) {
	past := bookNow.Add(-time.Hour)
	two := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"}}
	cols := []grading.BookColumn{
		quiz(10, &catA, "best", 0, time.Hour),  // closed, nobody sat it
		manual(11, &catA, 20, nil),             // nothing yet
		manual(12, &catA, 20, nil),             // one graded, one blank
		manual(13, &catA, 20, nil),             // both graded
		manual(14, &catA, 20, nil),             // one graded, one handed in
		manual(15, &catA, 20, nil),             // one graded, one excused
		manual(16, &catA, 20, &past),           // one graded, one absent (0)
		ratt(17, 13, 20),                       // one rattrapage grade
		manual(18, &catA, 20, nil),             // excused only
		quiz(19, &catA, "best", 0, -time.Hour), // still open, one scored
	}
	f := grading.Facts{
		Grades: map[grading.CellKey]float64{
			key(12, student): 10, key(13, student): 10, key(13, student2): 12, key(14, student): 9,
			key(15, student): 8, key(16, student): 15, key(17, student): 14,
		},
		Submitted: map[grading.CellKey]bool{key(14, student2): true},
		Overrides: map[grading.CellKey]grading.Override{key(15, student2): {Excused: true, Reason: "r"}, key(18, student): {Excused: true, Reason: "r"}, key(18, student2): {Excused: true, Reason: "r"}},
		Attempts:  map[grading.CellKey]grading.Attempts{key(19, student): scored(12)},
	}
	b := grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	want := map[uuid.UUID]struct {
		readiness        string
		missing, pending int
	}{
		bid(10): {grading.ReadinessCheck, 2, 0},
		bid(11): {grading.ReadinessEmpty, 0, 2},
		bid(12): {grading.ReadinessPending, 0, 1},
		bid(13): {grading.ReadinessReady, 0, 0},
		bid(14): {grading.ReadinessToGrade, 0, 1},
		bid(15): {grading.ReadinessReady, 0, 0},
		bid(16): {grading.ReadinessReady, 1, 0},
		bid(17): {grading.ReadinessReady, 0, 1},
		bid(18): {grading.ReadinessEmpty, 0, 0},
		bid(19): {grading.ReadinessPending, 0, 1},
	}
	if len(b.Columns) != len(want) {
		t.Fatalf("%d columns", len(b.Columns))
	}
	for _, c := range b.Columns {
		w := want[c.ID]
		if c.Readiness != w.readiness || c.Missing != w.missing || c.Pending != w.pending {
			t.Errorf("column %v: readiness %s, missing %d, pending %d; want %+v", c.ID[1], c.Readiness, c.Missing, c.Pending, w)
		}
	}
	// No student: empty.
	b = grading.Compute(grading.DefaultConfig(), cats(1), []grading.BookColumn{manual(11, &catA, 20, nil)}, nil, grading.Facts{}, bookNow)
	if b.Columns[0].Readiness != grading.ReadinessEmpty {
		t.Errorf("no student: %s", b.Columns[0].Readiness)
	}
}

// TestSummary: the KPIs and the filter counts.
func TestSummary(t *testing.T) {
	past := bookNow.Add(-time.Hour)
	s3 := bid(3)
	students := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"},
		{MemberID: s3, Name: "Chadi", Status: "active"}, {MemberID: bid(4), Name: "Dina", Status: "removed"}}
	cols := []grading.BookColumn{manual(10, &catA, 20, &past), manual(11, &catA, 20, nil), manual(12, &catB, 20, nil)}
	pub := bookNow.Add(-time.Minute)
	cols[0].PublishedAt = &pub
	f := grading.Facts{
		// Amina 15 then 13: 14; Bilal 8 (absent from 11 is pending: no date); Chadi absent from 10 (0), 11 handed in.
		Grades:    map[grading.CellKey]float64{key(10, student): 15, key(11, student): 13, key(10, student2): 8},
		Submitted: map[grading.CellKey]bool{key(11, s3): true},
	}
	b := grading.Compute(grading.DefaultConfig(), cats(30, 50), cols, students, f, bookNow)
	s := b.Summary
	if s.Students != 3 || s.WithFinal != 3 || s.Validated != 1 || s.WithToGrade != 1 || s.WithMissing != 1 || s.ToGrade != 1 || s.Drafts != 2 || s.Ready != 0 {
		t.Errorf("summary %+v", s)
	}
	// Finals: 14, 8 and 0: the mean 22/3, cleaned at the millionth.
	if !same(s.ClassAverage, 7.333333) {
		t.Errorf("class average %v", deref(s.ClassAverage))
	}
	if len(s.CountedCategories) != 1 || s.CountedCategories[0] != catA {
		t.Errorf("counted categories %v (B has no counted cell)", s.CountedCategories)
	}
	// An empty class: no average, never null lists.
	b = grading.Compute(grading.DefaultConfig(), cats(1), nil, nil, grading.Facts{}, bookNow)
	if b.Summary.ClassAverage != nil || b.Summary.CountedCategories == nil || b.Summary.Students != 0 {
		t.Errorf("empty summary %+v", b.Summary)
	}
}

// TestExcludedEngine: an excluded column is shown and counts in nothing.
func TestExcludedEngine(t *testing.T) {
	two := []grading.BookStudent{{MemberID: student, Name: "Amina", Status: "active"}, {MemberID: student2, Name: "Bilal", Status: "active"}}
	cols := []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catA, 20, nil), ratt(12, 11, 20), manual(13, &catB, 20, nil)}
	cols[1].Excluded = true
	f := grading.Facts{Grades: map[grading.CellKey]float64{
		key(10, student): 14, key(11, student): 2, key(12, student): 18, key(13, student): 10,
		key(10, student2): 6, key(11, student2): 0,
	}}
	b := grading.Compute(grading.DefaultConfig(), cats(1, 1), cols, two, f, bookNow)
	if !b.Columns[1].Excluded || !b.Columns[2].Excluded || b.Columns[0].Excluded || b.Columns[1].CategoryID == nil {
		t.Fatalf("excluded flags or category: %+v", b.Columns)
	}
	amina := b.Students[0]
	if !same(amina.Averages[0], 14) || !same(amina.Final, 12) {
		t.Errorf("Amina: category %v, final %v", deref(amina.Averages[0]), deref(amina.Final))
	}
	if amina.Cells[1].Counts != nil || !cellIs(amina.Cells[1], grading.Graded, 2) {
		t.Errorf("excluded cell %+v", amina.Cells[1])
	}
	if b.Columns[1].Graded != 2 || !same(b.Columns[1].Mean, 1) {
		t.Errorf("the column's own numbers: %d, %v", b.Columns[1].Graded, deref(b.Columns[1].Mean))
	}
	// Drop-lowest: the excluded column neither competes nor is dropped.
	dc := cats(1, 1)
	dc[0].DropLowest = 1
	b = grading.Compute(grading.DefaultConfig(), dc, cols, two, f, bookNow)
	if b.Students[0].Cells[1].Dropped || b.Students[0].Cells[0].Dropped || !same(b.Students[0].Averages[0], 14) {
		t.Errorf("drop-lowest with an excluded column: %+v", b.Students[0])
	}
	// Every column of a category excluded: the category is empty.
	cols[0].Excluded = true
	b = grading.Compute(grading.DefaultConfig(), cats(1, 1), cols, two, f, bookNow)
	if b.Students[1].Final != nil || b.Students[0].Averages[0] != nil || !same(b.Students[0].Final, 10) {
		t.Errorf("all excluded: %+v", b.Students)
	}
	// The student's view: the flag, and an excluded draft holds nothing back.
	cols = []grading.BookColumn{manual(10, &catA, 20, nil), manual(11, &catA, 20, nil)}
	pub := bookNow
	cols[0].PublishedAt = &pub
	cols[1].Excluded = true
	b = grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	v, ok := grading.StudentGrades(b, student)
	if !ok || !v.FinalReady || !same(v.Final, 14) || len(v.Categories) != 1 || !v.Categories[0].Complete || len(v.Columns) != 1 || v.Columns[0].Excluded {
		t.Errorf("student view with an excluded draft: %+v", v)
	}
	cols[1].PublishedAt = &pub
	b = grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	if v, _ = grading.StudentGrades(b, student); len(v.Columns) != 2 || !v.Columns[1].Excluded || !same(v.Final, 14) {
		t.Errorf("student view with an excluded column: %+v", v)
	}
	// Its only published column excluded: the category is still listed.
	cols[0].PublishedAt = nil
	b = grading.Compute(grading.DefaultConfig(), cats(1), cols, two, f, bookNow)
	if v, _ = grading.StudentGrades(b, student); len(v.Categories) != 1 || v.FinalReady || v.Categories[0].Average != nil {
		t.Errorf("only an excluded column published: %+v", v)
	}
}

// TestAverageOfTwo: the rattrapage rule "Moyenne des deux".
func TestAverageOfTwo(t *testing.T) {
	cfg := grading.DefaultConfig()
	cfg.RattrapageRule = grading.AverageOfTwo
	exam := 6.0
	if v := cfg.Rattrapage(&exam, 14); v != 10 {
		t.Errorf("6 and 14: %v", v)
	}
	if v := cfg.Rattrapage(nil, 14); v != 14 {
		t.Errorf("no exam value: %v", v)
	}
	zero := 0.0
	if v := cfg.Rattrapage(&zero, 15); v != 7.5 {
		t.Errorf("absent and 15: %v", v)
	}
	b := grading.Compute(cfg, cats(1), []grading.BookColumn{manual(10, &catA, 20, nil), ratt(11, 10, 20)}, one(student),
		grading.Facts{Grades: map[grading.CellKey]float64{key(10, student): 8, key(11, student): 13}}, bookNow)
	if c := b.Students[0].Cells[0]; !same(c.Counts, 10.5) || !same(b.Students[0].Final, 10.5) {
		t.Errorf("the book: counts %v, final %v", deref(c.Counts), deref(b.Students[0].Final))
	}
	if !slices.Contains(grading.RattrapageRules, grading.AverageOfTwo) {
		t.Error("average_of_two is not a rule")
	}
}

// TestExcludedColumn: the route, its checks, its audit and its access.
func TestExcludedColumn(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	cat := f.category(t, "CC", 1, 0)
	amina := f.member(t, "Amina", "active")
	q := f.quiz(t, &cat, "scheduled", "best", 0, f.now.Add(-time.Hour))
	exam := f.manual(t, &cat, 20, nil)
	f.grade(t, exam, amina, 16)
	rid := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, replaces_assessment_id) VALUES ($1, $2, $3, 'manual', 'Ratt', 20, $4)`, rid, f.org, f.class, exam)
	path := func(col uuid.UUID) string { return f.cols() + "/" + col.String() + "/excluded" }

	// The quiz nobody sat: "check", then excluded; the final is the exam's.
	v, _ := f.read(t)
	if v.Columns[0].ID != q || v.Columns[0].Readiness != grading.ReadinessCheck || !same(v.Students[0].Final, 8) {
		t.Fatalf("before: %+v, final %v", v.Columns[0], deref(v.Students[0].Final))
	}
	b := bookOf(t, f.do("PUT", path(q), `{"excluded": true}`, w.ProfA), http.StatusOK)
	if !b.Columns[0].Excluded || !same(b.Students[0].Final, 16) || !cellIs(b.Students[0].Cells[0], grading.Missing, 0) {
		t.Errorf("excluded: %+v, final %v", b.Columns[0], deref(b.Students[0].Final))
	}
	if f.audits(t, "gradebook.column_excluded") != 1 {
		t.Error("not audited")
	}
	// The same again writes nothing.
	bookOf(t, f.do("PUT", path(q), `{"excluded": true}`, w.ProfA), http.StatusOK)
	if f.audits(t, "gradebook.column_excluded") != 1 {
		t.Error("an unchanged save was audited")
	}
	for body, code := range map[string]string{`{}`: "invalid_excluded", `{"excluded": null}`: "invalid_excluded", `{"excluded": "yes"}`: ""} {
		if rec := f.do("PUT", path(q), body, w.ProfA); rec.Code != http.StatusBadRequest || (code != "" && errCode(rec) != code) {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	if rec := f.do("PUT", path(rid), `{"excluded": true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "rattrapage_column" {
		t.Errorf("a rattrapage: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path(db.NewID()), `{"excluded": true}`, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown column: %d", rec.Code)
	}
	// A manual column too, and back.
	b = bookOf(t, f.do("PUT", path(exam), `{"excluded": true}`, w.ProfA), http.StatusOK)
	if !b.Columns[1].Excluded || !b.Columns[2].Excluded || b.Students[0].Final != nil {
		t.Errorf("both excluded: %+v", b.Columns)
	}
	bookOf(t, f.do("PUT", path(exam), `{"excluded": false}`, w.ProfA), http.StatusOK)
	if f.audits(t, "gradebook.column_excluded") != 3 {
		t.Errorf("%d audits, want 3", f.audits(t, "gradebook.column_excluded"))
	}

	// Access: nobody else writes it.
	excluded := func() int {
		return f.count(t, `SELECT count(*) FROM assessments WHERE class_id = $1 AND excluded_from_average`, f.class)
	}
	before := excluded()
	ctx := context.Background()
	var colleague uuid.UUID
	if err := f.owner.QueryRow(ctx, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', 'colleague@a.test', 'Colleague') RETURNING id`, db.NewID()).Scan(&colleague); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.org, colleague)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES ($1, $2, sha256('colleague-token'::bytea), now() + interval '1 hour', $3)`, db.NewID(), colleague, f.org)
	for who, c := range map[string]struct {
		cookie *http.Cookie
		status int
	}{
		"another org's professor":      {w.ProfB, http.StatusNotFound},
		"another professor of the org": {&http.Cookie{Name: auth.CookieName, Value: "colleague-token"}, http.StatusNotFound},
		"a student":                    {w.StudentAC, http.StatusForbidden},
		"the admin":                    {w.AdminC, http.StatusForbidden},
		"an impersonation":             {w.ImpersonatingA, http.StatusForbidden},
		"nobody":                       {nil, http.StatusUnauthorized},
	} {
		if rec := f.do("PUT", path(exam), `{"excluded": true}`, c.cookie); rec.Code != c.status {
			t.Errorf("%s: %d, want %d", who, rec.Code, c.status)
		}
	}
	if excluded() != before {
		t.Fatal("a refused write was stored")
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, f.class)
	if rec := f.do("PUT", path(exam), `{"excluded": true}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
	// The export marks it.
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, f.class)
	rec := f.do("GET", f.path()+"/export?format=csv", "", w.ProfA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "[hors moyenne]") {
		t.Errorf("export: %d, marker missing", rec.Code)
	}
}

// autoAt is the column's armed check (nil: none).
func (f *bookFixture) autoAt(t *testing.T, col uuid.UUID) *time.Time {
	t.Helper()
	var at *time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT grades_auto_at FROM assessments WHERE id = $1`, col).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// TestAutoReleaseManual: a fully graded manual column of a class in auto
// mode is published by the sweeper once settled; armed by the writes,
// checked once, published once.
func TestAutoReleaseManual(t *testing.T) {
	f := newBookFixture(t)
	w := f.w
	ctx := context.Background()
	cat := f.category(t, "CC", 1, 0)
	amina, bilal := f.member(t, "Amina", "active"), f.member(t, "Bilal", "active")
	exam := f.manual(t, &cat, 20, nil)
	// Past its date: Bilal's blank is an absence counting 0.
	dated := f.manual(t, &cat, 20, ptrTime(f.now.Add(-time.Hour)))
	f.grade(t, dated, amina, 15)
	run := func() {
		t.Helper()
		if err := f.svc.PublishDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	put := func(col, m uuid.UUID, v string) {
		t.Helper()
		if rec := f.do("PUT", f.gradePath(col, m), `{"value": `+v+`}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("grade: %d %s", rec.Code, rec.Body)
		}
	}
	armedAt := func(col uuid.UUID, want time.Time) {
		t.Helper()
		if at := f.autoAt(t, col); at == nil || !at.Equal(want) {
			t.Fatalf("column armed at %v, want %v", at, want)
		}
	}
	// Manual mode: a grade arms nothing.
	put(exam, amina, "12")
	if f.autoAt(t, exam) != nil {
		t.Fatal("armed in manual mode")
	}
	rules := func(mode string) {
		t.Helper()
		if rec := f.do("PUT", "/app/classes/"+f.class.String()+"/grading", `{"pass_mark": 10, "rattrapage_rule": "best_of_two", "final_rounding": 0, "grade_release": "`+mode+`"}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("rules: %d %s", rec.Code, rec.Body)
		}
	}
	// Switching to auto arms the draft manual columns; to manual disarms them.
	rules("auto")
	armedAt(exam, f.now.Add(grading.AutoSettle))
	rules("manual")
	if f.autoAt(t, exam) != nil || f.autoAt(t, dated) != nil {
		t.Fatal("not disarmed on the switch")
	}
	rules("auto")

	// Not settled: nothing. Settled, each with a blank (Bilal pending in
	// one, absent counting 0 in the other): neither published, both cleared.
	run()
	if f.publishedAt(t, exam) != nil {
		t.Fatal("published before the settle")
	}
	f.now = f.now.Add(grading.AutoSettle + time.Minute)
	run()
	for name, col := range map[string]uuid.UUID{"a blank before its date": exam, "a blank past its date (switch to auto)": dated} {
		if f.publishedAt(t, col) != nil || f.autoAt(t, col) != nil {
			t.Errorf("%s: published %v, armed %v", name, f.publishedAt(t, col), f.autoAt(t, col))
		}
	}
	// A grade elsewhere in the past-dated column re-arms it; still a blank: not published.
	put(dated, amina, "16")
	f.now = f.now.Add(grading.AutoSettle)
	run()
	if f.publishedAt(t, dated) != nil {
		t.Fatal("a past-dated column with a blank was published")
	}

	// Bilal's grade completes the exam: published one settle later, once.
	put(exam, bilal, "9")
	run()
	if f.publishedAt(t, exam) != nil {
		t.Fatal("published while being typed")
	}
	f.now = f.now.Add(grading.AutoSettle)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.svc.PublishDue(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	run()
	if f.publishedAt(t, exam) == nil || f.autoAt(t, exam) != nil {
		t.Fatal("the complete column is not published")
	}
	if n := f.count(t, `SELECT count(*) FROM grade_publications WHERE class_id = $1 AND published_by IS NULL AND $2 = ANY(assessment_ids)`, f.class, exam); n != 1 {
		t.Errorf("%d publications of the column, want 1", n)
	}
	for name, m := range map[string]uuid.UUID{"Amina": amina, "Bilal": bilal} {
		if mails, events := f.told(t, m); mails != 1 || events != 1 {
			t.Errorf("%s: %d emails, %d events", name, mails, events)
		}
	}
	if f.audits(t, "gradebook.auto_published") != 1 {
		t.Error("not audited")
	}

	// The past-dated column: its last cell filled, published 10 minutes later.
	put(dated, bilal, "7")
	armedAt(dated, f.now.Add(grading.AutoSettle))
	run()
	if f.publishedAt(t, dated) != nil {
		t.Fatal("published before the settle")
	}
	f.now = f.now.Add(grading.AutoSettle)
	run()
	if f.publishedAt(t, dated) == nil {
		t.Fatal("the completed past-dated column is not published")
	}

	// A withdrawn column is not armed again by a grade; a rattrapage never.
	if rec := f.do("POST", f.path()+"/unpublish", `{"assessment_ids": ["`+exam.String()+`"]}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unpublish: %d %s", rec.Code, rec.Body)
	}
	put(exam, amina, "13")
	if f.autoAt(t, exam) != nil {
		t.Error("a withdrawn column was armed")
	}
	rid := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, replaces_assessment_id) VALUES ($1, $2, $3, 'manual', 'Ratt', 20, $4)`, rid, f.org, f.class, dated)
	put(rid, amina, "11")
	put(rid, bilal, "11")
	if f.autoAt(t, rid) != nil {
		t.Error("a rattrapage was armed")
	}
	// An override set arms; one removed arms too.
	other := f.manual(t, &cat, 20, nil)
	f.grade(t, other, amina, 10)
	if rec := f.do("PUT", f.overridePath(other, bilal), `{"excused": true, "reason": "certificat"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	armedAt(other, f.now.Add(grading.AutoSettle))
	f.exec(t, `UPDATE assessments SET grades_auto_at = NULL WHERE id = $1`, other)
	if rec := f.do("DELETE", f.overridePath(other, bilal), ``, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("remove override: %d %s", rec.Code, rec.Body)
	}
	armedAt(other, f.now.Add(grading.AutoSettle))
	// Back to the excusal: graded and excused is complete.
	if rec := f.do("PUT", f.overridePath(other, bilal), `{"excused": true, "reason": "certificat"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("override: %d %s", rec.Code, rec.Body)
	}
	f.now = f.now.Add(grading.AutoSettle)
	run()
	if f.publishedAt(t, other) == nil {
		t.Error("graded and excused: not published")
	}
	// A column's own save arms nothing (it fills no cell).
	last := f.manual(t, &cat, 20, nil)
	if rec := f.do("PUT", f.cols()+"/"+last.String(), `{"title": "Oral", "max_points": 20, "closes_at": "`+f.now.Add(-time.Minute).Format(time.RFC3339)+`"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("column save: %d %s", rec.Code, rec.Body)
	}
	if f.autoAt(t, last) != nil {
		t.Error("a column's save armed it")
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
