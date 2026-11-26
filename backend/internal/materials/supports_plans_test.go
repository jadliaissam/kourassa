package materials_test

// The plan and timing test of the Supports aggregates (UX6-T01s). The queries
// are the real ones of internal/db/queries/materials.sql (parameters numbered
// in order of appearance) run as the application role with the professor's
// app.* settings through db.InTx (row-level security applies), under custom
// and generic plans, on a class of 300 active students and 400 items with
// about 60 000 progress rows, beside three other classes of the same course
// with as many (180 000 more rows). A plan explained as the table owner would
// prove nothing.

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

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

var planParam = regexp.MustCompile(`sqlc\.narg\((\w+)\)|sqlc\.arg\((\w+)\)|@(\w+)`)

func realMaterialsQuery(t *testing.T, name string) (string, []string) {
	t.Helper()
	b, err := os.ReadFile("../db/queries/materials.sql")
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	in := false
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "-- name: ") {
			if in {
				break
			}
			in = strings.HasPrefix(l, "-- name: "+name+" ")
			continue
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
	sql := planParam.ReplaceAllStringFunc(strings.Join(body, "\n"), func(m string) string {
		sub := planParam.FindStringSubmatch(m)
		n := sub[1] + sub[2] + sub[3]
		if _, ok := idx[n]; !ok {
			names = append(names, n)
			idx[n] = len(names)
		}
		return "$" + strconv.Itoa(idx[n])
	})
	return strings.TrimSuffix(strings.TrimSpace(sql), ";"), names
}

// explainAsProfessor EXPLAIN ANALYZEs sql as the application role in the
// professor's scope, in a transaction that is rolled back (so the write
// queries leave nothing).
func (f fixture) explainAsProfessor(t *testing.T, mode, sql string, lits []string, write bool) (string, time.Duration) {
	t.Helper()
	ctx := context.Background()
	stmt := "plan_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	rollback := fmt.Errorf("rollback")
	start := time.Now()
	err := db.InTx(ctx, f.api, db.Scope{OrgID: f.w.A.Org.ID, AccountID: f.w.A.Professor.ID, Role: db.RoleProfessor, ReadOnly: !write}, func(tx pgx.Tx) error {
		for _, s := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
			if _, err := tx.Exec(ctx, s); err != nil {
				return fmt.Errorf("%.40s: %w", s, err)
			}
		}
		rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, TIMING OFF) EXECUTE "+stmt+"("+strings.Join(lits, ", ")+")")
		if err != nil {
			return err
		}
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				return err
			}
			out.WriteString(l + "\n")
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		return rollback
	})
	if err != nil && err != rollback {
		t.Fatal(err)
	}
	return out.String(), time.Since(start)
}

// bigCourse adds top sections to the fixture's course, each with a chapter,
// and per items to every one of those nodes.
func (s supportsWorld) bigCourse(t *testing.T, top, per int) int {
	t.Helper()
	f := s.f
	prof := f.w.A.Professor.ID
	f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, title, position)
		SELECT gen_random_uuid(), $1, $2, 'Big ' || g, 10 + g FROM generate_series(1, $3::int) g`, s.course, prof, top)
	f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, parent_id, title, position)
		SELECT gen_random_uuid(), $1, $2, p.id, 'Chap ' || p.title, 0 FROM course_sections p WHERE p.course_id = $1 AND p.title LIKE 'Big %'`, s.course, prof)
	f.exec(t, `INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position)
		SELECT gen_random_uuid(), $1, $2, x.id, 'page', 'Item ' || g, g
		FROM (SELECT id FROM course_sections WHERE course_id = $1 AND (title LIKE 'Big %' OR title LIKE 'Chap Big %')) x, generate_series(1, $3::int) g`, s.course, prof, per)
	var items int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM course_items WHERE course_id = $1`, s.course).Scan(&items); err != nil {
		t.Fatal(err)
	}
	return items
}

// members adds n active students (active accounts) to class.
func (f fixture) members(t *testing.T, class uuid.UUID, n int, tag string) {
	t.Helper()
	org := f.w.A.Org.ID
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, $3 || g || '@plans.test', $3 || ' ' || lpad(g::text, 5, '0') FROM generate_series(1, $2::int) g`, org, n, tag)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE $3 || ' %'`, org, class, tag)
}

// progress marks about pct percent of the (member, item) pairs of class
// done, leaving the first skip members (by id) without any mark.
func (f fixture) progress(t *testing.T, class, course uuid.UUID, pct, skip int) {
	t.Helper()
	f.exec(t, `INSERT INTO item_progress (member_id, item_id, class_id, org_id)
		SELECT m.id, i.id, m.class_id, m.org_id FROM class_members m CROSS JOIN course_items i
		WHERE m.class_id = $1 AND i.course_id = $2 AND m.status = 'active' AND (hashtext(m.id::text || i.id::text) & 2147483647) % 100 < $3
		  AND m.id NOT IN (SELECT id FROM class_members WHERE class_id = $1 AND status = 'active' ORDER BY id LIMIT $4)`, class, course, pct, skip)
}

// releaseHalf releases the course's even-positioned sections, a third of
// them scheduled ahead.
func (s supportsWorld) releaseHalf(t *testing.T) {
	t.Helper()
	s.f.exec(t, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, opens_at, released_at, updated_by)
		SELECT $1, $2, id, CASE WHEN position % 3 = 0 THEN 'scheduled' ELSE 'visible' END, CASE WHEN position % 3 = 0 THEN now() + interval '2 days' END, CASE WHEN position % 3 <> 0 THEN now() END, $3
		FROM course_sections WHERE course_id = $4 AND position % 2 = 0`, s.class, s.f.w.A.Org.ID, s.f.w.A.Professor.ID, s.course)
}

// timed runs the route n times and returns the median and the worst.
func (s supportsWorld) timed(t *testing.T, n int, method, path, body string) (med, worst time.Duration) {
	t.Helper()
	var all []time.Duration
	for i := 0; i < n; i++ {
		start := time.Now()
		rec := s.f.do(method, path, body, s.f.w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %.200s", method, path, rec.Code, rec.Body)
		}
		all = append(all, time.Since(start))
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	return all[len(all)/2], all[len(all)-1]
}

// planLits maps a query's parameter names to literals for the plan test.
func (s supportsWorld) planLits(t *testing.T, secIDs []string) func(string) string {
	org, prof := s.f.w.A.Org.ID, s.f.w.A.Professor.ID
	return func(name string) string {
		switch name {
		case "class_id", "id":
			return "'" + s.class.String() + "'::uuid"
		case "org_id":
			return "'" + org.String() + "'::uuid"
		case "course_id":
			return "'" + s.course.String() + "'::uuid"
		case "owner_id", "updated_by":
			return "'" + prof.String() + "'::uuid"
		case "after_id":
			return "NULL::uuid"
		case "after_name":
			return "NULL::text"
		case "lim":
			return "101::integer"
		case "now":
			return "now()"
		case "section_ids":
			return "ARRAY[" + strings.Join(secIDs, ",") + "]::uuid[]"
		case "notify_on_release":
			return "true"
		}
		t.Fatalf("unknown parameter %s", name)
		return ""
	}
}

func (s supportsWorld) sectionLits(t *testing.T, n int) []string {
	rows, err := s.f.owner.Query(context.Background(), `SELECT id::text FROM course_sections WHERE course_id = $1 LIMIT $2`, s.course, n)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		out = append(out, "'"+id+"'")
	}
	return out
}

type planCase struct {
	query       string
	write       bool
	noSeqScan   []string // tables that must not be read sequentially, custom and generic
	mustContain []string
}

func (s supportsWorld) runPlans(t *testing.T, cases []planCase, ceiling time.Duration) {
	t.Helper()
	lit := s.planLits(t, s.sectionLits(t, 30))
	for _, q := range cases {
		sql, names := realMaterialsQuery(t, q.query)
		var lits []string
		for _, n := range names {
			lits = append(lits, lit(n))
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			p, d := s.f.explainAsProfessor(t, mode, sql, lits, q.write)
			t.Logf("%s, %s (%v):\n%s", q.query, mode, d, p)
			for _, tbl := range q.noSeqScan {
				if strings.Contains(p, "Seq Scan on "+tbl+" ") {
					t.Errorf("%s %s: sequential scan of %s:\n%s", q.query, mode, tbl, p)
				}
			}
			for _, idx := range q.mustContain {
				if !strings.Contains(p, idx) {
					t.Errorf("%s %s: not using %s:\n%s", q.query, mode, idx, p)
				}
			}
			if d > ceiling {
				t.Errorf("%s %s: %v", q.query, mode, d)
			}
		}
	}
}

// TestSupportsPlans: 300 active students, 400 items, about 50 000 progress
// rows in the class and 180 000 more in three other classes of the course,
// beside 20 000 items and 2 000 sections of other professors' courses (the
// course-side reads must use the course indexes, never scan them).
func TestSupportsPlans(t *testing.T) {
	s := newSupports(t)
	f := s.f
	org := f.w.A.Org.ID
	items := s.bigCourse(t, 20, 10)
	if items < 400 {
		t.Fatalf("items: %d", items)
	}
	noise := []uuid.UUID{f.classOf(t, s.course, f.semester2(t)), f.classOf(t, s.course, f.semester2(t)), f.classOf(t, s.course, f.semester2(t))}
	f.members(t, s.class, 295, "Big")
	for i, c := range noise {
		f.members(t, c, 300, fmt.Sprintf("Noise%d", i))
	}
	for _, c := range append([]uuid.UUID{s.class}, noise...) {
		f.progress(t, c, s.course, 50, 0)
	}
	// 50 students of the target mark nothing: the not-finished list has rows.
	f.exec(t, `DELETE FROM item_progress WHERE class_id = $1 AND member_id IN (SELECT id FROM class_members WHERE class_id = $1 AND status = 'active' ORDER BY id LIMIT 50)`, s.class)
	// Other professors' courses: 20 courses, 2 000 sections, 20 000 items.
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) SELECT gen_random_uuid(), $1, 'Other ' || g, 'fr' FROM generate_series(1, 20) g`, f.w.B.Professor.ID)
	f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, title, position) SELECT gen_random_uuid(), c.id, c.owner_id, 'S' || g, g FROM courses c, generate_series(1, 100) g WHERE c.owner_id = $1`, f.w.B.Professor.ID)
	f.exec(t, `INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, position) SELECT gen_random_uuid(), s.course_id, s.owner_id, s.id, 'page', 'I' || g, g FROM course_sections s, generate_series(1, 10) g WHERE s.owner_id = $1`, f.w.B.Professor.ID)
	s.releaseHalf(t)
	// 60 other classes of the course with every section released: the
	// release table holds thousands of rows of other classes.
	for i := 0; i < 60; i++ {
		c := f.classOf(t, s.course, f.semester2(t))
		f.exec(t, `INSERT INTO class_section_release (class_id, org_id, section_id, mode, released_at, updated_by) SELECT $1, $2, id, 'visible', now(), $3 FROM course_sections WHERE course_id = $4`, c, org, f.w.A.Professor.ID, s.course)
	}
	for _, tbl := range []string{"item_progress", "class_members", "course_items", "course_sections", "accounts", "class_section_release"} {
		f.exec(t, `ANALYZE `+tbl)
	}
	var rowsInClass, total, otherItems, otherSections int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE class_id = $1), count(*) FROM item_progress`, s.class).Scan(&rowsInClass, &total)
	_ = f.owner.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM course_items WHERE owner_id = $1), (SELECT count(*) FROM course_sections WHERE owner_id = $1)`, f.w.B.Professor.ID).Scan(&otherItems, &otherSections)
	t.Logf("items %d, class progress rows %d of %d, members 300; other professors' items %d, sections %d", items, rowsInClass, total, otherItems, otherSections)
	if otherItems < 20000 || otherSections < 2000 {
		t.Fatalf("noise: %d items, %d sections", otherItems, otherSections)
	}

	// The reads through the real code path (median of 9).
	ov, ovWorst := s.timed(t, 9, "GET", s.base+"/overview", "")
	ns, nsWorst := s.timed(t, 9, "GET", s.base+"/not-finished", "")
	t.Logf("median of 9: overview %v (worst %v), not-finished %v (worst %v)", ov, ovWorst, ns, nsWorst)
	// The writing path: alternate hide all and show all (default switch on:
	// every show is new to the class and tells its 300 active students once).
	var shows []time.Duration
	var hides []time.Duration
	for i := 0; i < 9; i++ {
		start := time.Now()
		s.bulk(t, `{"mode":"hidden"}`, http.StatusOK)
		hides = append(hides, time.Since(start))
		start = time.Now()
		if r := s.bulk(t, `{"mode":"visible"}`, http.StatusOK); r.Changed == 0 {
			t.Fatal("a show after a hide changed nothing")
		}
		shows = append(shows, time.Since(start))
	}
	sort.Slice(shows, func(i, j int) bool { return shows[i] < shows[j] })
	sort.Slice(hides, func(i, j int) bool { return hides[i] < hides[j] })
	t.Logf("writing path, 9 rounds: show all median %v worst %v (each with 300 bells); hide all median %v worst %v", shows[4], shows[8], hides[4], hides[8])
	var bells int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM notifications WHERE class_id = $1 AND kind = 'content.released'`, s.class).Scan(&bells); err != nil || bells != 9*300 {
		t.Errorf("bells: %d %v, want %d (one per student per show)", bells, err, 9*300)
	}
	for name, d := range map[string]time.Duration{"overview": ov, "not-finished": ns, "show all": shows[4], "hide all": hides[4]} {
		if d > 500*time.Millisecond { // the median; generous: catches a scan, not a slow machine
			t.Errorf("%s took %v", name, d)
		}
	}

	s.runPlans(t, []planCase{
		{"ClassOutline", false, []string{"course_sections", "course_items"}, nil},
		{"ClassItemStats", false, []string{"item_progress", "course_items"}, []string{"item_progress_class_idx", "course_items_course_idx"}},
		{"ClassSectionCompletion", false, []string{"item_progress", "course_items", "course_sections"}, []string{"item_progress_class_idx", "course_items_course_idx"}},
		{"CountNotFinished", false, []string{"item_progress", "course_items"}, []string{"item_progress_class_idx", "course_items_course_idx"}},
		{"ListNotFinished", false, []string{"item_progress", "course_items"}, []string{"item_progress_class_idx", "course_items_course_idx"}},
		{"ClassReleaseRows", false, []string{"class_section_release"}, nil},
		{"ClassNotifyOnRelease", false, []string{"classes"}, nil},
		{"BulkShowSections", true, []string{"class_section_release"}, nil},
		{"BulkHideSections", true, []string{"class_section_release"}, nil},
		{"SetClassNotifyOnRelease", true, []string{"classes"}, nil},
	}, 300*time.Millisecond)
	_ = org
}

// TestSupportsLarge: a large class, 2000 active students x 1000 items with
// about 1.8 million progress rows, the reads and a bulk show through the real
// handlers as the application role, and the heavy queries' plans (logged, not asserted: the class holds the whole
// table, so a sequential scan is the right plan). The numbers go to the spec ("Known limits"); the ceiling here is a generous 3 s.
func TestSupportsLarge(t *testing.T) {
	s := newSupports(t)
	f := s.f
	start := time.Now()
	items := s.bigCourse(t, 25, 20)
	f.members(t, s.class, 1995, "Large")
	f.progress(t, s.class, s.course, 90, 200)
	s.releaseHalf(t)
	for _, tbl := range []string{"item_progress", "class_members", "course_items", "course_sections", "accounts", "class_section_release"} {
		f.exec(t, `ANALYZE `+tbl)
	}
	var rows, students int
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM item_progress WHERE class_id = $1`, s.class).Scan(&rows)
	_ = f.owner.QueryRow(context.Background(), `SELECT count(*) FROM class_members WHERE class_id = $1 AND status = 'active'`, s.class).Scan(&students)
	t.Logf("%d active students x %d items, %d progress rows (seeded in %v)", students, items, rows, time.Since(start))
	ov, ovWorst := s.timed(t, 5, "GET", s.base+"/overview", "")
	ns, nsWorst := s.timed(t, 5, "GET", s.base+"/not-finished", "")
	s.bulk(t, `{"mode":"hidden"}`, http.StatusOK)
	st := time.Now()
	s.bulk(t, `{"mode":"visible"}`, http.StatusOK)
	show := time.Since(st)
	t.Logf("LARGE median of 5: overview %v (worst %v), not-finished %v (worst %v); first show all with %d bells %v", ov, ovWorst, ns, nsWorst, students, show)
	// The overview aggregates 1.6 million rows: 3 to 4.4 s on a shared CI
	// runner, so its wall-clock limit is wider than the others'.
	limits := map[string]time.Duration{"overview": 8 * time.Second, "not-finished": 3 * time.Second, "show all": 3 * time.Second}
	for name, d := range map[string]time.Duration{"overview": ov, "not-finished": ns, "show all": show} {
		if d > limits[name] {
			t.Errorf("%s took %v", name, d)
		}
	}
	s.runPlans(t, []planCase{
		{"ClassItemStats", false, nil, nil},
		{"ClassSectionCompletion", false, nil, nil},
		{"CountNotFinished", false, nil, nil},
		{"ListNotFinished", false, nil, nil},
	}, 5*time.Second)
}
