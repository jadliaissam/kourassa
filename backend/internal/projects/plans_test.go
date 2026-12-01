package projects_test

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
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type pa struct {
	typ, val string
	null     bool
}

var paramRe = regexp.MustCompile(`sqlc\.narg\((\w+)\)|sqlc\.arg\((\w+)\)|@(\w+)`)

func realQuery(t *testing.T, name string) (string, []string) {
	return realQueryFrom(t, "../db/queries/projects.sql", name)
}

func realQueryFrom(t *testing.T, path, name string) (string, []string) {
	t.Helper()
	b, err := os.ReadFile(path)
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
	sql := paramRe.ReplaceAllStringFunc(strings.Join(body, "\n"), func(m string) string {
		sub := paramRe.FindStringSubmatch(m)
		n := sub[1] + sub[2] + sub[3]
		if _, ok := idx[n]; !ok {
			names = append(names, n)
			idx[n] = len(names)
		}
		return "$" + strconv.Itoa(idx[n])
	})
	return strings.TrimSuffix(strings.TrimSpace(sql), ";"), names
}

func lit(p pa) string {
	if p.null {
		return "NULL::" + p.typ
	}
	return "'" + strings.ReplaceAll(p.val, "'", "''") + "'::" + p.typ
}

func u(id uuid.UUID) pa { return pa{typ: "uuid", val: id.String()} }

func (f *fixture) explain(t *testing.T, scope db.Scope, mode, name string, args map[string]pa) string {
	return f.explainFrom(t, "../db/queries/projects.sql", scope, mode, name, args)
}

func (f *fixture) explainFrom(t *testing.T, path string, scope db.Scope, mode, name string, args map[string]pa) string {
	t.Helper()
	ctx := context.Background()
	sql, names := realQueryFrom(t, path, name)
	lits := make([]string, len(names))
	for i, n := range names {
		p, ok := args[n]
		if !ok {
			t.Fatalf("%s: missing arg %s", name, n)
		}
		lits[i] = lit(p)
	}
	stmt := "proj_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	errRollback := fmt.Errorf("rollback")
	err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
		for _, sx := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
			if _, err := tx.Exec(ctx, sx); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		call := "EXPLAIN (ANALYZE, TIMING OFF) EXECUTE " + stmt
		if len(lits) > 0 {
			call += "(" + strings.Join(lits, ", ") + ")"
		}
		rows, err := tx.Query(ctx, call)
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
		return errRollback
	})
	if err != nil && err != errRollback {
		t.Fatalf("%s (%s): %v", name, mode, err)
	}
	return out.String()
}

var (
	scanRe    = regexp.MustCompile(`(?:Scan|Scan Backward) (?:using \S+ )?on (\w+)`)
	actualRe  = regexp.MustCompile(`actual rows=(\d+) loops=(\d+)`)
	removedRe = regexp.MustCompile(`Rows Removed by (?:Filter|Index Recheck): (\d+)`)
)

func rowsRead(plan, table string) int {
	total, extra := 0, 0
	var loops, rows int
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

func TestProjectPlans(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()

	// Seed noise in org A (another professor) and org B, plus target professor's projects & students.
	colleague := db.NewID()
	if _, err := f.owner.Exec(ctx, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', 'col@plans.test', 'Colleague')`, colleague); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, colleague); err != nil {
		t.Fatal(err)
	}
	// 500 students in org A and 500 in org B.
	for _, org := range []uuid.UUID{w.A.Org.ID, w.B.Org.ID} {
		if _, err := f.owner.Exec(ctx, `
			INSERT INTO accounts (id, kind, org_id, email, display_name, status)
			SELECT gen_random_uuid(), 'student', $1::uuid, $1::uuid::text || '-' || g || '@noise.test', 'Noise Student ' || lpad(g::text, 4, '0'), 'active'
			FROM generate_series(1, 500) g`, org); err != nil {
			t.Fatal(err)
		}
	}
	// 250 projects for colleague in org A, 250 in org B, 160 for ProfA.
	for _, p := range []struct {
		org, sup uuid.UUID
		n        int
	}{
		{w.A.Org.ID, colleague, 250},
		{w.B.Org.ID, w.B.Professor.ID, 250},
		{w.A.Org.ID, w.A.Professor.ID, 160},
	} {
		if _, err := f.owner.Exec(ctx, `
			INSERT INTO projects (id, org_id, supervisor_id, title, kind, state, created_at)
			SELECT gen_random_uuid(), $1, $2, 'Project ' || g, 'pfe', 'active', now() - make_interval(mins => g)
			FROM generate_series(1, $3::int) g`, p.org, p.sup, p.n); err != nil {
			t.Fatal(err)
		}
	}
	var targetProj uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM projects WHERE org_id = $1 AND supervisor_id = $2 ORDER BY created_at DESC LIMIT 1`,
		w.A.Org.ID, w.A.Professor.ID).Scan(&targetProj); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`,
		targetProj, w.A.Org.ID, w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	// Noise milestones across colleague projects, org B projects, and 20 milestones on targetProj.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_milestones (id, org_id, project_id, title, position, created_by)
		SELECT gen_random_uuid(), p.org_id, p.id, 'Noise M ' || g, g - 1, p.supervisor_id
		FROM projects p, generate_series(1, 5) g
		WHERE p.id <> $1`, targetProj); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_milestones (id, org_id, project_id, title, position, created_by)
		SELECT gen_random_uuid(), $1, $2, 'Target M ' || g, g - 1, $3
		FROM generate_series(1, 20) g`, w.A.Org.ID, targetProj, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// Noise meetings across colleague/org B projects and 20 meetings on targetProj.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, created_by)
		SELECT gen_random_uuid(), p.org_id, p.id, 'Noise Meeting ' || g, now() - make_interval(days => g), p.supervisor_id
		FROM projects p, generate_series(1, 5) g
		WHERE p.id <> $1`, targetProj); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_meetings (id, org_id, project_id, title, scheduled_at, created_by)
		SELECT gen_random_uuid(), $1, $2, 'Target Meeting ' || g, now() - make_interval(days => g), $3
		FROM generate_series(1, 20) g`, w.A.Org.ID, targetProj, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// Noise reports across other projects and 10 reports with files on targetProj.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by)
		SELECT gen_random_uuid(), p.org_id, p.id, g, 'Noise R ' || g, p.supervisor_id
		FROM projects p, generate_series(1, 3) g
		WHERE p.id <> $1`, targetProj); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_reports (id, org_id, project_id, rev, note_md, submitted_by)
		SELECT gen_random_uuid(), $1, $2, g, 'Target R ' || g, $3
		FROM generate_series(1, 10) g`, w.A.Org.ID, targetProj, w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	var targetReportID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM project_reports WHERE project_id = $1 ORDER BY rev DESC LIMIT 1`, targetProj).Scan(&targetReportID); err != nil {
		t.Fatal(err)
	}
	targetFileID := db.NewID()
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at)
		VALUES ($1, 'org', $2, $3, 'project_report', $4, 'report.pdf', 'application/pdf', 1024, now())`,
		targetFileID, w.A.Org.ID, w.StudentA.ID, "orgs/"+w.A.Org.ID.String()+"/"+targetFileID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_report_files (report_id, file_id, org_id, project_id, position)
		VALUES ($1, $2, $3, $4, 0)`, targetReportID, targetFileID, w.A.Org.ID, targetProj); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md)
		SELECT gen_random_uuid(), $1, $2, $3, $4, 'commented', 'Feedback ' || g
		FROM generate_series(1, 5) g`, w.A.Org.ID, targetProj, targetReportID, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	// PX-T05s: one verdict on every noise report, so the feedback table is not tiny.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO project_report_feedback (id, org_id, project_id, report_id, author_id, status, comment_md)
		SELECT gen_random_uuid(), r.org_id, r.project_id, r.id, p.supervisor_id, 'approved', ''
		FROM project_reports r JOIN projects p ON p.id = r.project_id
		WHERE r.project_id <> $1`, targetProj); err != nil {
		t.Fatal(err)
	}
	// Project chat (PX-T01s, the export): every project's channel, 5 noise
	// messages in each (the supervisor and 4 of the org's noise students, so
	// senders are many as in real use), and 20 by StudentA in targetProj's.
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO chat_channels (id, org_id, project_id, kind)
		SELECT gen_random_uuid(), p.org_id, p.id, 'project' FROM projects p
		ON CONFLICT (project_id) WHERE kind = 'project' DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO chat_messages (id, org_id, channel_id, sender_id, client_id, body)
		SELECT app_uuid_v7(), ch.org_id, ch.id,
		       CASE WHEN g = 1 THEN p.supervisor_id ELSE (
		         SELECT a.id FROM accounts a WHERE a.org_id = ch.org_id AND a.email LIKE '%@noise.test'
		         ORDER BY a.id OFFSET abs(hashtext(ch.id::text || g)) % 500 LIMIT 1) END,
		       ch.id::text || '-' || g, 'Noise chat ' || g
		FROM chat_channels ch JOIN projects p ON p.id = ch.project_id, generate_series(1, 5) g
		WHERE ch.kind = 'project'`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO chat_messages (id, org_id, channel_id, sender_id, client_id, body)
		SELECT app_uuid_v7(), ch.org_id, ch.id, $2, 'mine-' || g, 'Mine ' || g
		FROM chat_channels ch, generate_series(1, 20) g
		WHERE ch.project_id = $1 AND ch.kind = 'project'`, targetProj, w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `ANALYZE projects, project_students, project_milestones, project_meetings, project_reports, project_report_files, project_report_feedback, files, accounts, chat_channels, chat_messages, chat_reads`); err != nil {
		t.Fatal(err)
	}

	// PX-T05s: a page of ProfA's projects (the newest 50, targetProj among them).
	var pageIDs []string
	idRows, err := f.owner.Query(ctx, `SELECT id::text FROM projects WHERE org_id = $1 AND supervisor_id = $2 ORDER BY created_at DESC, id DESC LIMIT 50`,
		w.A.Org.ID, w.A.Professor.ID)
	if err != nil {
		t.Fatal(err)
	}
	for idRows.Next() {
		var id string
		if err := idRows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		pageIDs = append(pageIDs, id)
	}
	idRows.Close()
	pageArr := pa{typ: "uuid[]", val: "{" + strings.Join(pageIDs, ",") + "}"}

	profScope := testdb.Tenant{Org: w.A.Org, Professor: w.A.Professor}.Scope()
	profScope.ReadOnly = true
	studScope := db.Scope{OrgID: w.A.Org.ID, AccountID: w.StudentA.ID, Role: db.RoleStudent, ReadOnly: true}
	studWriteScope := db.Scope{OrgID: w.A.Org.ID, AccountID: w.StudentA.ID, Role: db.RoleStudent}

	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		pList := f.explain(t, profScope, mode, "ListProjects", map[string]pa{
			"org_id":        u(w.A.Org.ID),
			"supervisor_id": u(w.A.Professor.ID),
			"state":         {typ: "text", null: true},
			"kind":          {typ: "text", null: true},
			"pattern":       {typ: "text", null: true},
			"before_id":     {typ: "uuid", null: true},
			"before_at":     {typ: "timestamptz", null: true},
			"lim":           {typ: "integer", val: "51"},
		})
		if n := rowsRead(pList, "projects"); n > 55 {
			t.Errorf("ListProjects (%s) scanned %d projects rows, expected <= 55:\n%s", mode, n, pList)
		}
		pListFiltered := f.explain(t, profScope, mode, "ListProjects", map[string]pa{
			"org_id":        u(w.A.Org.ID),
			"supervisor_id": u(w.A.Professor.ID),
			"state":         {typ: "text", val: "active"},
			"kind":          {typ: "text", val: "pfe"},
			"pattern":       {typ: "text", null: true},
			"before_id":     u(targetProj),
			"before_at":     {typ: "timestamptz", val: "2026-01-01T00:00:00Z"},
			"lim":           {typ: "integer", val: "51"},
		})
		if n := rowsRead(pListFiltered, "projects"); n > 160 {
			t.Errorf("ListProjects filtered (%s) scanned %d projects rows:\n%s", mode, n, pListFiltered)
		}

		// PX-T05s search: a pattern matching nothing reads ProfA's projects
		// only, each one's links by key.
		pSearch := f.explain(t, profScope, mode, "ListProjects", map[string]pa{
			"org_id":        u(w.A.Org.ID),
			"supervisor_id": u(w.A.Professor.ID),
			"state":         {typ: "text", null: true},
			"kind":          {typ: "text", null: true},
			"pattern":       {typ: "text", val: "%zzz%"},
			"before_id":     {typ: "uuid", null: true},
			"before_at":     {typ: "timestamptz", null: true},
			"lim":           {typ: "integer", val: "51"},
		})
		for table, max := range map[string]int{"projects": 170, "project_students": 170} {
			if n := rowsRead(pSearch, table); n > max {
				t.Errorf("ListProjects search (%s) scanned %d %s rows, expected <= %d:\n%s", mode, n, table, max, pSearch)
			}
		}

		// PX-T05s attention: one page of 50 projects, on the per-project indexes.
		for _, sc := range []struct {
			name    string
			scope   db.Scope
			account uuid.UUID
		}{{"professor", profScope, w.A.Professor.ID}, {"student", studScope, w.StudentA.ID}} {
			pAttn := f.explain(t, sc.scope, mode, "ListProjectAttentionBatch", map[string]pa{
				"org_id":      u(w.A.Org.ID),
				"now":         {typ: "timestamptz", val: "2026-11-26T12:00:00Z"},
				"account_id":  u(sc.account),
				"project_ids": pageArr,
			})
			for table, max := range map[string]int{
				"projects": 0, "project_milestones": 1000, "project_meetings": 1000, "project_reports": 300,
				"project_report_feedback": 150, "chat_channels": 60, "chat_reads": 60, "chat_messages": 400,
			} {
				if n := rowsRead(pAttn, table); n > max {
					t.Errorf("ListProjectAttentionBatch %s (%s) scanned %d %s rows, expected <= %d:\n%s", sc.name, mode, n, table, max, pAttn)
				}
			}
		}

		pGet := f.explain(t, profScope, mode, "GetProject", map[string]pa{
			"id":            u(targetProj),
			"org_id":        u(w.A.Org.ID),
			"supervisor_id": u(w.A.Professor.ID),
		})
		if n := rowsRead(pGet, "projects"); n > 1 {
			t.Errorf("GetProject (%s) scanned %d projects rows:\n%s", mode, n, pGet)
		}

		pBatch := f.explain(t, profScope, mode, "ListProjectStudentsBatch", map[string]pa{
			"org_id":      u(w.A.Org.ID),
			"project_ids": {typ: "uuid[]", val: "{" + targetProj.String() + "}"},
		})
		if n := rowsRead(pBatch, "project_students"); n > 5 {
			t.Errorf("ListProjectStudentsBatch (%s) scanned %d rows:\n%s", mode, n, pBatch)
		}

		pSearchEmpty := f.explain(t, profScope, mode, "SearchOrgActiveStudents", map[string]pa{
			"org_id":  u(w.A.Org.ID),
			"pattern": {typ: "text", null: true},
			"lim":     {typ: "integer", val: "20"},
		})
		if n := rowsRead(pSearchEmpty, "accounts"); n > 25 {
			t.Errorf("SearchOrgActiveStudents empty (%s) scanned %d accounts rows:\n%s", mode, n, pSearchEmpty)
		}
		// The Arabic order on its own index (00158).
		pSearchEmptyAr := f.explain(t, profScope, mode, "SearchOrgActiveStudentsAr", map[string]pa{
			"org_id":  u(w.A.Org.ID),
			"pattern": {typ: "text", null: true},
			"lim":     {typ: "integer", val: "20"},
		})
		if n := rowsRead(pSearchEmptyAr, "accounts"); n > 25 {
			t.Errorf("SearchOrgActiveStudentsAr empty (%s) scanned %d accounts rows:\n%s", mode, n, pSearchEmptyAr)
		}

		pSearchMatch := f.explain(t, profScope, mode, "SearchOrgActiveStudents", map[string]pa{
			"org_id":  u(w.A.Org.ID),
			"pattern": {typ: "text", val: "%noise student%"},
			"lim":     {typ: "integer", val: "20"},
		})
		if n := rowsRead(pSearchMatch, "accounts"); n > 550 {
			t.Errorf("SearchOrgActiveStudents match (%s) scanned %d accounts rows:\n%s", mode, n, pSearchMatch)
		}

		pMyList := f.explain(t, studScope, mode, "ListMyProjects", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"before_id":  {typ: "uuid", null: true},
			"before_at":  {typ: "timestamptz", null: true},
			"lim":        {typ: "integer", val: "51"},
		})
		if n := rowsRead(pMyList, "project_students"); n > 5 {
			t.Errorf("ListMyProjects (%s) scanned %d project_students rows:\n%s", mode, n, pMyList)
		}
		pMyListCursor := f.explain(t, studScope, mode, "ListMyProjects", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"before_id":  u(targetProj),
			"before_at":  {typ: "timestamptz", val: "2026-01-01T00:00:00Z"},
			"lim":        {typ: "integer", val: "51"},
		})
		if n := rowsRead(pMyListCursor, "project_students"); n > 5 {
			t.Errorf("ListMyProjects cursor (%s) scanned %d project_students rows:\n%s", mode, n, pMyListCursor)
		}

		pMyGet := f.explain(t, studScope, mode, "GetMyProject", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
		})
		if n := rowsRead(pMyGet, "project_students"); n > 1 {
			t.Errorf("GetMyProject (%s) scanned %d project_students rows:\n%s", mode, n, pMyGet)
		}

		pMilestones := f.explain(t, profScope, mode, "ListProjectMilestones", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
			"lim":        {typ: "integer", val: "100"},
		})
		if n := rowsRead(pMilestones, "project_milestones"); n > 25 {
			t.Errorf("ListProjectMilestones (%s) scanned %d project_milestones rows:\n%s", mode, n, pMilestones)
		}

		pMilestoneCount := f.explain(t, profScope, mode, "CountProjectMilestones", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
		})
		if n := rowsRead(pMilestoneCount, "project_milestones"); n > 25 {
			t.Errorf("CountProjectMilestones (%s) scanned %d project_milestones rows:\n%s", mode, n, pMilestoneCount)
		}

		pActiveStuds := f.explain(t, profScope, mode, "ListActiveProjectStudentIDs", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
		})
		if n := rowsRead(pActiveStuds, "project_students"); n > 5 {
			t.Errorf("ListActiveProjectStudentIDs (%s) scanned %d project_students rows:\n%s", mode, n, pActiveStuds)
		}

		pMyForUpdate := f.explain(t, studWriteScope, mode, "GetMyProjectForUpdate", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
		})
		if n := rowsRead(pMyForUpdate, "project_students"); n > 1 {
			t.Errorf("GetMyProjectForUpdate (%s) scanned %d project_students rows:\n%s", mode, n, pMyForUpdate)
		}

		pMeetings := f.explain(t, profScope, mode, "ListProjectMeetings", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
			"lim":        {typ: "integer", val: "200"},
		})
		if n := rowsRead(pMeetings, "project_meetings"); n > 25 {
			t.Errorf("ListProjectMeetings (%s) scanned %d project_meetings rows:\n%s", mode, n, pMeetings)
		}

		pMeetingCount := f.explain(t, profScope, mode, "CountProjectMeetings", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
		})
		if n := rowsRead(pMeetingCount, "project_meetings"); n > 25 {
			t.Errorf("CountProjectMeetings (%s) scanned %d project_meetings rows:\n%s", mode, n, pMeetingCount)
		}

		pReports := f.explain(t, profScope, mode, "ListProjectReports", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
			"lim":        {typ: "integer", val: "50"},
		})
		if n := rowsRead(pReports, "project_reports"); n > 15 {
			t.Errorf("ListProjectReports (%s) scanned %d project_reports rows:\n%s", mode, n, pReports)
		}

		pReportFiles := f.explain(t, profScope, mode, "ListProjectReportFilesBatch", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"report_ids": {typ: "uuid[]", val: "{" + targetReportID.String() + "}"},
		})
		if n := rowsRead(pReportFiles, "project_report_files"); n > 5 {
			t.Errorf("ListProjectReportFilesBatch (%s) scanned %d project_report_files rows:\n%s", mode, n, pReportFiles)
		}

		pReportFileGet := f.explain(t, profScope, mode, "GetProjectReportFile", map[string]pa{
			"project_id": u(targetProj),
			"org_id":     u(w.A.Org.ID),
			"file_id":    u(targetFileID),
		})
		if n := rowsRead(pReportFileGet, "project_report_files"); n > 1 {
			t.Errorf("GetProjectReportFile (%s) scanned %d project_report_files rows:\n%s", mode, n, pReportFileGet)
		}

		pReportFeedback := f.explain(t, profScope, mode, "ListProjectReportFeedbackBatch", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"report_ids": {typ: "uuid[]", val: "{" + targetReportID.String() + "}"},
		})
		if n := rowsRead(pReportFeedback, "project_report_feedback"); n > 10 {
			t.Errorf("ListProjectReportFeedbackBatch (%s) scanned %d project_report_feedback rows:\n%s", mode, n, pReportFeedback)
		}

		pChatChannel := f.explain(t, profScope, mode, "GetProjectChatChannel", map[string]pa{
			"account_id": u(w.A.Professor.ID),
			"org_id":     u(w.A.Org.ID),
			"project_id": u(targetProj),
		})
		if n := rowsRead(pChatChannel, "chat_channels"); n > 1 {
			t.Errorf("GetProjectChatChannel (%s) scanned %d chat_channels rows:\n%s", mode, n, pChatChannel)
		}

		pExpProjects := f.explainFrom(t, "../db/queries/datarights.sql", studScope, mode, "ExportProjects", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"lim":        {typ: "integer", val: "10001"},
		})
		if n := rowsRead(pExpProjects, "project_students"); n > 25 {
			t.Errorf("ExportProjects (%s) scanned %d project_students rows:\n%s", mode, n, pExpProjects)
		}

		pExpMeetings := f.explainFrom(t, "../db/queries/datarights.sql", studScope, mode, "ExportProjectMeetings", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"lim":        {typ: "integer", val: "10001"},
		})
		if n := rowsRead(pExpMeetings, "project_students"); n > 25 {
			t.Errorf("ExportProjectMeetings (%s) scanned %d project_students rows:\n%s", mode, n, pExpMeetings)
		}

		pExpReports := f.explainFrom(t, "../db/queries/datarights.sql", studScope, mode, "ExportProjectReports", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"lim":        {typ: "integer", val: "10001"},
		})
		if n := rowsRead(pExpReports, "project_students"); n > 25 {
			t.Errorf("ExportProjectReports (%s) scanned %d project_students rows:\n%s", mode, n, pExpReports)
		}

		// PX-T01s: her milestones through her links, her chat messages
		// through chat_messages_author_idx (class or project channel).
		pExpMilestones := f.explainFrom(t, "../db/queries/datarights.sql", studScope, mode, "ExportProjectMilestones", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"lim":        {typ: "integer", val: "10001"},
		})
		if n := rowsRead(pExpMilestones, "project_students"); n > 25 {
			t.Errorf("ExportProjectMilestones (%s) scanned %d project_students rows:\n%s", mode, n, pExpMilestones)
		}
		if n := rowsRead(pExpMilestones, "project_milestones"); n > 25 {
			t.Errorf("ExportProjectMilestones (%s) scanned %d project_milestones rows:\n%s", mode, n, pExpMilestones)
		}

		pExpChat := f.explainFrom(t, "../db/queries/datarights.sql", studScope, mode, "ExportChatMessages", map[string]pa{
			"org_id":     u(w.A.Org.ID),
			"account_id": u(w.StudentA.ID),
			"lim":        {typ: "integer", val: "10001"},
		})
		for table, max := range map[string]int{"chat_messages": 25, "chat_channels": 25, "projects": 25, "classes": 0} {
			if n := rowsRead(pExpChat, table); n > max {
				t.Errorf("ExportChatMessages (%s) scanned %d %s rows:\n%s", mode, n, table, pExpChat)
			}
		}
	}
}
