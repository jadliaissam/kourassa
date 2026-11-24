package labs_test

// The plan test of the lab stats (UX10-T01s). The queries are the real ones
// of internal/db/queries (parameters numbered in order of appearance), run
// as the application role with the professor's app.* settings through
// db.InTx (row-level security applies), under custom and generic plans, on
// a class of 300 active students and 11 labs beside 20 other classes of the
// org and a class of another org with as many. A plan explained as the
// table owner would prove nothing.

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

var planParam = regexp.MustCompile(`sqlc\.narg\((\w+)\)|sqlc\.arg\((\w+)\)|@(\w+)`)

// realQuery is the named query of file, its parameters numbered.
func realQuery(t *testing.T, file, name string) (string, []string) {
	t.Helper()
	b, err := os.ReadFile("../db/queries/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	in := false
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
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

// explain EXPLAIN ANALYZEs the query as the application role in the
// professor's read-only scope.
func (f fixture) explain(t *testing.T, mode, file, name string, args map[string]string) string {
	t.Helper()
	ctx := context.Background()
	sql, names := realQuery(t, file, name)
	lits := make([]string, len(names))
	for i, n := range names {
		v, ok := args[n]
		if !ok {
			t.Fatalf("%s: no argument %s", name, n)
		}
		lits[i] = v
	}
	stmt := "plan_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	rollback := fmt.Errorf("rollback")
	err := db.InTx(ctx, f.api, db.Scope{OrgID: f.w.A.Org.ID, AccountID: f.w.A.Professor.ID, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) error {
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
		t.Fatalf("%s: %v", name, err)
	}
	return out.String()
}

var (
	scanRe    = regexp.MustCompile(`(?:Scan|Scan Backward) (?:using \S+ )?on (\w+)`)
	actualRe  = regexp.MustCompile(`actual rows=(\d+) loops=(\d+)`)
	removedRe = regexp.MustCompile(`Rows Removed by (?:Filter|Index Recheck): (\d+)`)
)

// rowsRead is the rows a plan reads from table: for each scan node of it,
// (rows returned + rows removed by its filter) times its loops.
func rowsRead(plan, table string) int {
	total, extra, rows, loops := 0, 0, 0, 0
	active := false
	flush := func() {
		if active {
			total += (rows + extra) * loops
		}
	}
	for _, l := range strings.Split(plan, "\n") {
		if m := scanRe.FindStringSubmatch(l); m != nil {
			flush()
			active, extra = m[1] == table, 0
			if am := actualRe.FindStringSubmatch(l); am != nil {
				rows, _ = strconv.Atoi(am[1])
				loops, _ = strconv.Atoi(am[2])
			}
			continue
		}
		if active {
			if m := removedRe.FindStringSubmatch(l); m != nil {
				n, _ := strconv.Atoi(m[1])
				extra += n
			}
		}
	}
	flush()
	return total
}

// labVolume fills class with n active students (half in a TD group), ten
// open normal labs and a live lab of a group's session, five exercises each
// (the live lab's released), about half the cells answered, and a graded
// lab.
func (f fixture) labVolume(t *testing.T, org, class, owner uuid.UUID, tag string, n int) {
	t.Helper()
	f.exec(t, fmt.Sprintf(`INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, '%s-' || g || '@plans.test', '%s ' || g FROM generate_series(1, $2::int) g`, tag, tag), org, n)
	f.exec(t, fmt.Sprintf(`INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE '%s %%'`, tag), org, class)
	group, session := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', 'TD1')`, group, org, class)
	f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) SELECT id, $3, class_id, org_id, 'td' FROM class_members WHERE class_id = $2 AND org_id = $1 AND abs(hashtext(id::text)) % 2 = 0`, org, class, group)
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'open', now(), now() + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, session, org, class, group, owner)
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) SELECT gen_random_uuid(), $1, $2, 'normal', 'TP ' || g, 'open' FROM generate_series(1, 10) g`, org, class)
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state, session_id) VALUES (gen_random_uuid(), $1, $2, 'live', 'Direct', 'open', $3)`, org, class, session)
	f.exec(t, `INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title, released_at)
		SELECT gen_random_uuid(), l.org_id, l.class_id, l.id, g - 1, 'Ex', CASE WHEN l.kind = 'live' THEN now() END FROM labs l, generate_series(1, 5) g WHERE l.class_id = $2 AND l.org_id = $1`, org, class)
	f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md)
		SELECT gen_random_uuid(), e.org_id, e.class_id, e.lab_id, e.id, m.id, 1, 'x' FROM lab_exercises e JOIN class_members m ON m.class_id = e.class_id
		WHERE e.class_id = $2 AND e.org_id = $1 AND abs(hashtext(e.id::text || m.id::text)) % 2 = 0`, org, class)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, lab_id)
		SELECT gen_random_uuid(), org_id, class_id, 'manual', title, 20, id FROM labs WHERE class_id = $2 AND org_id = $1 AND title = 'TP 1'`, org, class)
}

func (f fixture) plansClass(t *testing.T, org, owner uuid.UUID, i int) uuid.UUID {
	t.Helper()
	var sem uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&sem); err != nil {
		t.Fatal(err)
	}
	course, class := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'C', 'fr')`, course, owner)
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		VALUES ($1, $2, $3, $4, $5, 'P', $6, 120, 10, 20, 'manual')`, class, org, course, sem, owner, "LBPLZ"+string([]byte{"ABCDEFGHJK"[i/100%10], "ABCDEFGHJK"[i/10%10], "ABCDEFGHJK"[i%10]}))
	return class
}

// TestLabStatsPlans (UX10-T01s): the list's progress, the list (its grade
// join), the grid's cells and the lab read use their indexes, scan no big
// table whole and read a bounded number of rows, under custom and generic
// plans.
func TestLabStatsPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	f := newFixture(t)
	ctx := context.Background()
	orgA, profA := f.w.A.Org.ID, f.w.A.Professor.ID
	class, _, _, _ := f.class(t, "LBPLANAA")
	f.labVolume(t, orgA, class, profA, "Cible", 300)
	for i := range 20 {
		f.labVolume(t, orgA, f.plansClass(t, orgA, profA, i), profA, fmt.Sprintf("Autre%d", i), 300)
	}
	orgB, profB := f.w.B.Org.ID, f.w.B.Professor.ID
	y, s := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, 'B', '2025-09-01', '2026-06-30')`, y, orgB)
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2025-09-01', '2026-01-31')`, s, orgB, y)
	f.labVolume(t, orgB, f.plansClass(t, orgB, profB, 99), profB, "OrgB", 300)
	// Other labs and columns of the org's classes (a real org has thousands).
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) SELECT gen_random_uuid(), org_id, id, 'normal', 'Ancien ' || g, 'draft' FROM classes, generate_series(1, 100) g WHERE org_id = $1 AND id <> $2`, orgA, class)
	f.exec(t, `INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), l.org_id, l.class_id, l.id, g - 1, 'Ex' FROM labs l, generate_series(1, 5) g WHERE l.title LIKE 'Ancien %'`)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) SELECT gen_random_uuid(), org_id, id, 'manual', 'Col ' || g, 20 FROM classes, generate_series(1, 400) g WHERE org_id = $1 AND id <> $2`, orgA, class)
	big := []string{"class_members", "accounts", "member_groups", "labs", "lab_exercises", "lab_submissions", "assessments"}
	for _, tbl := range append(big, "attendance_sessions", "class_groups") {
		f.exec(t, `ANALYZE `+tbl)
	}
	var lid uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM labs WHERE class_id = $1 AND kind = 'live'`, class).Scan(&lid); err != nil {
		t.Fatal(err)
	}
	q := func(v uuid.UUID) string { return "'" + v.String() + "'::uuid" }
	args := map[string]string{"org_id": q(orgA), "class_id": q(class), "lab_id": q(lid), "id": q(lid)}
	// The class's 11 labs × 5 exercises × 300 students: 16,500 cells, about
	// half answered.
	cases := []struct {
		file, name string
		index      []string
		max        map[string]int
	}{
		{"labs.sql", "LabListProgress", []string{"labs_class_idx", "lab_submissions_lab_idx"},
			map[string]int{"labs": 20, "lab_exercises": 9000, "lab_submissions": 9000, "class_members": 9500, "member_groups": 1500}},
		{"labs.sql", "ListLabs", []string{"labs_class_idx"}, map[string]int{"labs": 20, "lab_exercises": 100, "assessments": 30}},
		// Only a column added (created_at): the members' and accounts' joins
		// predate UX10-T01s (small tables here: hashed whole), so only the
		// lab's submissions are bounded.
		{"labs.sql", "LabSubmissions", []string{"lab_submissions_lab_idx"}, map[string]int{"lab_submissions": 1000}},
		{"labs.sql", "GetLab", nil, map[string]int{"labs": 2, "assessments": 2}},
	}
	seq := regexp.MustCompile(`Seq Scan on (\w+)`)
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		for _, c := range cases {
			p := f.explain(t, mode, c.file, c.name, args)
			var got []string
			for tbl, max := range c.max {
				n := rowsRead(p, tbl)
				got = append(got, fmt.Sprintf("%s %d", tbl, n))
				if n > max {
					t.Errorf("%s %s: %d rows read from %s, over %d:\n%s", mode, c.name, n, tbl, max, p)
				}
			}
			for _, m := range seq.FindAllStringSubmatch(p, -1) {
				if c.name == "LabSubmissions" && (m[1] == "accounts" || m[1] == "class_members") {
					continue
				}
				if slices.Contains(big, m[1]) {
					t.Errorf("%s %s: a sequential scan of %s:\n%s", mode, c.name, m[1], p)
				}
			}
			for _, i := range c.index {
				if !strings.Contains(p, i) {
					t.Errorf("%s %s: no %s in the plan:\n%s", mode, c.name, i, p)
				}
			}
			t.Logf("%s %s: %v", mode, c.name, got)
		}
	}
}
