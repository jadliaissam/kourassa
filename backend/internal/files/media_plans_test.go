package files_test

// The plan test of the reads that carry media (MD-T01s): the student's
// classes (MyClasses and the course media definer, MemberClassMedia, and the
// definer's own query) and the professor's class list (ListClasses with the
// course's media), the real queries run as the application role in the
// caller's scope (RLS applies), under custom and generic plans, on tables
// where another org's classes, courses and members outnumber the caller's.

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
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

// explain EXPLAIN ANALYZEs sql with lits on q (a pool) in scope s (nil: as
// the owner, no scope), in a transaction rolled back.
func explain(t *testing.T, run func(context.Context, func(pgx.Tx) error) error, mode, sql string, lits []string) string {
	t.Helper()
	ctx := context.Background()
	stmt := "plan_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	rollback := fmt.Errorf("rollback")
	err := run(ctx, func(tx pgx.Tx) error {
		for _, x := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
			if _, err := tx.Exec(ctx, x); err != nil {
				return fmt.Errorf("%.40s: %w", x, err)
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
	return out.String()
}

func TestMediaPlans(t *testing.T) {
	m := newMedia(t)
	w := m.w
	ctx := context.Background()
	orgA, orgB := w.A.Org.ID, w.B.Org.ID
	course := m.newCourse(t, w.ProfA, "Algèbre")
	class, _ := m.newClass(t, w.ProfA, course)
	m.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES (gen_random_uuid(), $1, $2, $3, 'pending')`, orgA, class, w.StudentA.ID)

	// Noise in org B: 2000 courses and classes of B's professor, 20000
	// students all in one of them.
	q := dbq.New(m.owner)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: orgB, Label: "2025-2026", StartsOn: m.semStart(), EndsOn: m.semStart().AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: orgB, YearID: y.ID, Label: "S1", StartsOn: m.semStart(), EndsOn: m.semStart().AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	m.exec(t, `INSERT INTO courses (id, owner_id, title, language) SELECT gen_random_uuid(), $1, 'Noise ' || g, 'fr' FROM generate_series(1, 2000) g`, w.B.Professor.ID)
	m.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code)
		SELECT gen_random_uuid(), $1, c.id, $2, $3, 'Noise', translate(upper(substr(md5(c.id::text), 1, 8)), '01', 'GH')
		FROM courses c WHERE c.owner_id = $3`, orgB, sem.ID, w.B.Professor.ID)
	m.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name)
		SELECT gen_random_uuid(), 'student', $1, 'noise-' || g || '@x.test', 'Noise' FROM generate_series(1, 20000) g`, orgB)
	m.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status)
		SELECT gen_random_uuid(), $1, (SELECT id FROM classes WHERE org_id = $1 ORDER BY id LIMIT 1), a.id, 'active'
		FROM accounts a WHERE a.email LIKE 'noise-%@x.test'`, orgB)
	for _, tbl := range []string{"courses", "classes", "accounts", "class_members"} {
		m.exec(t, "ANALYZE "+tbl)
	}

	lit := func(id uuid.UUID) string { return "'" + id.String() + "'" }
	student := db.Scope{OrgID: orgA, AccountID: w.StudentA.ID, Role: db.RoleStudent, ReadOnly: true}
	prof := db.Scope{OrgID: orgA, AccountID: w.A.Professor.ID, Role: db.RoleProfessor, ReadOnly: true}
	in := func(s db.Scope) func(context.Context, func(pgx.Tx) error) error {
		return func(ctx context.Context, fn func(pgx.Tx) error) error { return db.InTx(ctx, m.api, s, fn) }
	}
	asOwner := func(ctx context.Context, fn func(pgx.Tx) error) error {
		return pgx.BeginFunc(ctx, m.owner, fn)
	}
	type plan struct {
		name string
		run  func(context.Context, func(pgx.Tx) error) error
		sql  string
		lits []string
	}
	var plans []plan
	add := func(file, name string, run func(context.Context, func(pgx.Tx) error) error, args map[string]string) {
		sql, names := realQuery(t, file, name)
		lits := make([]string, len(names))
		for i, n := range names {
			v, ok := args[n]
			if !ok {
				t.Fatalf("%s: no literal for %s", name, n)
			}
			lits[i] = v
		}
		plans = append(plans, plan{name, run, sql, lits})
	}
	add("join.sql", "MyClasses", in(student), map[string]string{"org_id": lit(orgA), "account_id": lit(w.StudentA.ID), "class_id": "NULL", "now": "now()"})
	add("join.sql", "MemberClassMedia", in(student), map[string]string{"org_id": lit(orgA), "account_id": lit(w.StudentA.ID)})
	add("classes.sql", "ListClasses", in(prof), map[string]string{"org_id": lit(orgA), "owner_id": lit(w.A.Professor.ID), "before_id": "NULL", "before_at": "NULL", "lim": "51"})
	// The definer's own query (its plan is hidden behind a Function Scan).
	plans = append(plans, plan{"app_member_class_media body", asOwner, `SELECT c.id, co.owner_id, co.logo_file_id, co.banner_file_id
		FROM class_members m JOIN classes c ON c.id = m.class_id AND c.org_id = m.org_id JOIN courses co ON co.id = c.course_id
		WHERE m.org_id = $1 AND m.account_id = $2 AND m.status IN ('pending', 'active')
		  AND (co.logo_file_id IS NOT NULL OR co.banner_file_id IS NOT NULL)`, []string{lit(orgA), lit(w.StudentA.ID)}})
	for _, p := range plans {
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			out := explain(t, p.run, mode, p.sql, p.lits)
			for _, tbl := range []string{"class_members", "classes", "courses", "accounts"} {
				if strings.Contains(out, "Seq Scan on "+tbl+" ") {
					t.Errorf("%s (%s): seq scan on %s:\n%s", p.name, mode, tbl, out)
				}
			}
			if n := maxRows(out, "Rows Removed by", "Rows Removed by Filter: "); n > 60 {
				t.Errorf("%s (%s): %d rows filtered out:\n%s", p.name, mode, n, out)
			}
		}
	}
}

// maxRows is the largest number after marker on the plan's lines holding
// match (0 when none).
func maxRows(plan, match, marker string) int {
	most := 0
	for _, l := range strings.Split(plan, "\n") {
		if !strings.Contains(l, match) {
			continue
		}
		i := strings.Index(l, marker)
		if i < 0 {
			continue
		}
		n := 0
		for _, ch := range l[i+len(marker):] {
			if ch < '0' || ch > '9' {
				break
			}
			n = n*10 + int(ch-'0')
		}
		if n > most {
			most = n
		}
	}
	return most
}
