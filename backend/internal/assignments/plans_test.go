package assignments_test

// The plan test of the assignment stats and reminders (UX9-T01s). The
// queries are the real ones of internal/db/queries (parameters numbered in
// order of appearance), run as the application role with the professor's
// app.* settings through db.InTx (row-level security applies), under custom
// and generic plans, on a class of 300 active students and 10 assignments
// beside 20 other classes of the org and a class of another org with as
// many. A plan explained as the table owner would prove nothing.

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

// volume fills class with n active students and ten open assignments: about
// half submitted, a tenth extended, the submitted graded (a tenth
// overridden), a feedback row each, and a reminder to every other student
// about each assignment.
func (f fixture) volume(t *testing.T, org, class, owner uuid.UUID, tag string, n int) {
	t.Helper()
	f.exec(t, fmt.Sprintf(`INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, '%s-' || g || '@plans.test', '%s ' || g FROM generate_series(1, $2::int) g`, tag, tag), org, n)
	f.exec(t, fmt.Sprintf(`INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE '%s %%'`, tag), org, class)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) SELECT gen_random_uuid(), $1, $2, 'manual', 'Devoir ' || g, 20, now() - interval '1 day' FROM generate_series(1, 10) g`, org, class)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT id, org_id, class_id, 'open' FROM assessments WHERE class_id = $2 AND org_id = $1 AND title LIKE 'Devoir %'`, org, class)
	f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev)
		SELECT gen_random_uuid(), a.org_id, a.class_id, a.id, m.id, 1 FROM assessments a JOIN class_members m ON m.class_id = a.class_id
		WHERE a.class_id = $2 AND a.org_id = $1 AND a.title LIKE 'Devoir %' AND (hashtext(a.id::text || m.id::text) & 2147483647) % 2 = 0`, org, class)
	f.exec(t, `INSERT INTO assignment_extensions (assessment_id, member_id, org_id, class_id, until, granted_by)
		SELECT a.id, m.id, a.org_id, a.class_id, now() + interval '1 day', $3 FROM assessments a JOIN class_members m ON m.class_id = a.class_id
		WHERE a.class_id = $2 AND a.org_id = $1 AND a.title LIKE 'Devoir %' AND (hashtext(m.id::text || a.id::text) & 2147483647) % 10 = 0`, org, class, owner)
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) SELECT assessment_id, member_id, org_id, class_id, 12, $3 FROM assignment_submissions WHERE class_id = $2 AND org_id = $1`, org, class, owner)
	f.exec(t, `INSERT INTO grade_overrides (assessment_id, member_id, org_id, class_id, value, reason, updated_by)
		SELECT assessment_id, member_id, org_id, class_id, 10, 'r', $3 FROM assignment_submissions WHERE class_id = $2 AND org_id = $1 AND (hashtext(id::text) & 2147483647) % 10 = 0`, org, class, owner)
	f.exec(t, `INSERT INTO assignment_feedback (assessment_id, member_id, org_id, class_id, comment, updated_by, points_before, late_penalty)
		SELECT assessment_id, member_id, org_id, class_id, 'ok', $3, 13, 1 FROM assignment_submissions WHERE class_id = $2 AND org_id = $1`, org, class, owner)
	f.exec(t, `INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at, assessment_id)
		SELECT gen_random_uuid(), a.org_id, a.class_id, m.id, $3, now() - interval '2 days', a.id FROM assessments a JOIN class_members m ON m.class_id = a.class_id
		WHERE a.class_id = $2 AND a.org_id = $1 AND a.title LIKE 'Devoir %' AND (hashtext(m.id::text) & 2147483647) % 2 = 1`, org, class, owner)
}

func (f fixture) plansClass(t *testing.T, org, owner uuid.UUID, i int) uuid.UUID {
	t.Helper()
	var sem, course uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&sem); err != nil {
		t.Fatal(err)
	}
	course, class := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'C', 'fr')`, course, owner)
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		VALUES ($1, $2, $3, $4, $5, 'P', $6, 120, 10, 20, 'manual')`, class, org, course, sem, owner, "PLNZZ"+string([]byte{"ABCDEFGHJK"[i/100%10], "ABCDEFGHJK"[i/10%10], "ABCDEFGHJK"[i%10]}))
	return class
}

// TestAssignmentStatsPlans (UX9-T01s): the stats, the submissions with
// their reminders, the reminder's target, the profile's reminder and the
// column's top entry use their indexes, scan no big table whole and read a
// bounded number of rows, under custom and generic plans.
func TestAssignmentStatsPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	f := newFixture(t)
	ctx := context.Background()
	orgA, profA := f.w.A.Org.ID, f.w.A.Professor.ID
	class, _ := f.class(t)
	f.volume(t, orgA, class, profA, "Cible", 300)
	for i := range 20 {
		f.volume(t, orgA, f.plansClass(t, orgA, profA, i), profA, fmt.Sprintf("Autre%d", i), 300)
	}
	// Another org.
	orgB, profB := f.w.B.Org.ID, f.w.B.Professor.ID
	y, s := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, 'B', '2025-09-01', '2026-06-30')`, y, orgB)
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2025-09-01', '2026-01-31')`, s, orgB, y)
	f.volume(t, orgB, f.plansClass(t, orgB, profB, 99), profB, "OrgB", 300)
	big := []string{"class_members", "accounts", "assignment_submissions", "assignment_extensions", "grades", "grade_overrides", "assignment_feedback", "student_reminders", "assessments"}
	for _, tbl := range append(big, "assignments") {
		f.exec(t, `ANALYZE `+tbl)
	}
	var ids []string
	rows, err := f.owner.Query(ctx, `SELECT id FROM assessments WHERE class_id = $1`, class)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		ids = append(ids, "'"+id.String()+"'")
	}
	rows.Close()
	var member uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM class_members WHERE class_id = $1 ORDER BY id LIMIT 1`, class).Scan(&member); err != nil {
		t.Fatal(err)
	}
	q := func(v uuid.UUID) string { return "'" + v.String() + "'::uuid" }
	args := map[string]string{"org_id": q(orgA), "class_id": q(class), "assessment_id": ids[0] + "::uuid", "member_id": q(member),
		"ids": "ARRAY[" + strings.Join(ids, ",") + "]::uuid[]"}
	type tc struct {
		file, name string
		index      []string
		max        map[string]int
	}
	cases := []tc{
		// The class's 3,000 (assignment, student) pairs at most: the keys by
		// the assignments' ids, then each key's rows by its member.
		{"assignments.sql", "AssignmentStatsRows", []string{"assignment_submissions_assessment_id_member_id_key", "assignment_extensions_pkey"},
			map[string]int{"assignment_submissions": 9000, "assignment_extensions": 4000, "grades": 9000, "grade_overrides": 4000, "class_members": 320}},
		{"assignments.sql", "AssignmentStudents", nil, map[string]int{"class_members": 320}},
		// The accounts' join predates UX9-T01s (a small table here: hashed whole).
		{"assignments.sql", "AssignmentSubmissions", []string{"student_reminders_assignment_idx"},
			map[string]int{"class_members": 320, "assignment_submissions": 320, "assignment_extensions": 320, "student_reminders": 320}},
		{"assignments.sql", "AssignmentReminderTarget", []string{"student_reminders_assignment_idx"},
			map[string]int{"class_members": 2, "accounts": 2, "assignment_submissions": 2, "student_reminders": 2}},
		{"assignments.sql", "AssignmentGradingQueue", nil,
			map[string]int{"class_members": 320, "assignment_feedback": 320, "grades": 320}},
		{"student_profile.sql", "StudentReminderLast", []string{"student_reminders_member_idx"}, map[string]int{"student_reminders": 20}},
		// Run when a column's points are lowered: its branches keep the
		// existing shape (each cell's member checked active); a generic plan
		// may hash the org's members (no class filter), so only its
		// per-column reads are bounded.
		{"grading.sql", "MaxColumnEntry", nil, map[string]int{"grades": 320, "grade_overrides": 320, "assignment_feedback": 320}},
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
				if (c.name == "MaxColumnEntry" && m[1] == "class_members") ||
					((c.name == "AssignmentSubmissions" || c.name == "AssignmentGradingQueue") && m[1] == "accounts") {
					continue
				}
				for _, b := range big {
					if m[1] == b {
						t.Errorf("%s %s: a sequential scan of %s:\n%s", mode, c.name, b, p)
					}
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

// TestAssignmentAnnotationPlans (UX9-T04s): the annotations' reads use
// their indexes, scan no big table whole and read a bounded number of rows,
// under custom and generic plans, beside 10 other classes of the org and a
// class of another org, every submission with a revision, a PDF and five
// annotations.
func TestAssignmentAnnotationPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	f := newFixture(t)
	ctx := context.Background()
	orgA, profA := f.w.A.Org.ID, f.w.A.Professor.ID
	class, _ := f.class(t)
	f.volume(t, orgA, class, profA, "Cible", 300)
	for i := range 10 {
		f.volume(t, orgA, f.plansClass(t, orgA, profA, i), profA, fmt.Sprintf("Autre%d", i), 300)
	}
	orgB, profB := f.w.B.Org.ID, f.w.B.Professor.ID
	y, s := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, 'B', '2025-09-01', '2026-06-30')`, y, orgB)
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2025-09-01', '2026-01-31')`, s, orgB, y)
	f.volume(t, orgB, f.plansClass(t, orgB, profB, 99), profB, "OrgB", 300)
	// Other columns of the org's classes (a real org has thousands), and the
	// target class's assignments published (the export reads those).
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) SELECT gen_random_uuid(), org_id, id, 'manual', 'Col ' || g, 20 FROM classes, generate_series(1, 400) g WHERE org_id = $1 AND id <> $2`, orgA, class)
	f.exec(t, `UPDATE assessments SET grades_published_at = now() WHERE class_id = $1`, class)
	f.exec(t, `INSERT INTO assignment_revisions (id, org_id, class_id, submission_id, rev) SELECT gen_random_uuid(), org_id, class_id, id, 1 FROM assignment_submissions`)
	f.exec(t, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size)
		SELECT gen_random_uuid(), 'org', r.org_id, m.account_id, 'assignment_submission', 'plans/' || r.id, 'r.pdf', 'application/pdf', 10
		FROM assignment_revisions r JOIN assignment_submissions x ON x.id = r.submission_id JOIN class_members m ON m.id = x.member_id`)
	f.exec(t, `INSERT INTO assignment_revision_files (revision_id, file_id, org_id, class_id, position)
		SELECT r.id, fl.id, r.org_id, r.class_id, 0 FROM assignment_revisions r JOIN files fl ON fl.object_key = 'plans/' || r.id`)
	f.exec(t, `INSERT INTO assignment_annotations (id, org_id, class_id, revision_id, file_id, page, x, y, w, h, body, author_id)
		SELECT gen_random_uuid(), rf.org_id, rf.class_id, rf.revision_id, rf.file_id, g, 0.1, 0.1, 0, 0, 'n', $1 FROM assignment_revision_files rf, generate_series(1, 5) g`, profA)
	big := []string{"class_members", "accounts", "assignment_submissions", "assignment_revisions", "assignment_revision_files", "assignment_annotations", "files", "assessments"}
	for _, tbl := range append(big, "assignments", "classes") {
		f.exec(t, `ANALYZE `+tbl)
	}
	var sid, rid, fid, aid, account uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT x.id, r.id, rf.file_id, x.assessment_id, m.account_id FROM assignment_submissions x
		JOIN assignment_revisions r ON r.submission_id = x.id JOIN assignment_revision_files rf ON rf.revision_id = r.id
		JOIN class_members m ON m.id = x.member_id WHERE x.class_id = $1 ORDER BY x.id LIMIT 1`, class).Scan(&sid, &rid, &fid, &aid, &account); err != nil {
		t.Fatal(err)
	}
	q := func(v uuid.UUID) string { return "'" + v.String() + "'::uuid" }
	args := map[string]string{"org_id": q(orgA), "class_id": q(class), "assessment_id": q(aid), "submission_id": q(sid), "revision_id": q(rid),
		"file_id": q(fid), "account_id": q(account), "rev": "1", "lim": "5001"}
	cases := []struct {
		file, name string
		index      []string
		max        map[string]int
	}{
		{"assignments.sql", "AssignmentRevisionOf", []string{"assignment_revisions_submission_id_rev_key"}, map[string]int{"assignment_revisions": 2}},
		{"assignments.sql", "AssignmentRevisionFile", nil, map[string]int{"assignment_revision_files": 2, "files": 2}},
		{"assignments.sql", "CountAssignmentAnnotations", []string{"assignment_annotations_revision_idx"}, map[string]int{"assignment_annotations": 10}},
		{"assignments.sql", "AssignmentAnnotations", []string{"assignment_annotations_revision_idx"},
			map[string]int{"assignment_annotations": 10, "assignment_revision_files": 10}},
		{"assignments.sql", "MyAnnotatedSubmission", []string{"assignment_submissions_assessment_id_member_id_key"},
			map[string]int{"class_members": 20, "assignment_submissions": 20, "assessments": 20}},
		// The student's memberships (any status: the export's existing shape,
		// class_members_account_idx is for active ones; a rare, rate-limited
		// read), each submission's revisions and their annotations.
		{"datarights.sql", "ExportAssignmentAnnotations", []string{"assignment_annotations_revision_idx"},
			map[string]int{"assignment_submissions": 40, "assignment_revisions": 40, "assignment_annotations": 200, "files": 200}},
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
				if c.name == "ExportAssignmentAnnotations" && m[1] == "class_members" {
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
