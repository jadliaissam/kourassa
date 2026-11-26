package phd_test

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
	t.Helper()
	// The student export's PhD queries (M13-T06a) live in datarights.sql;
	// sqlc keeps query names unique across files.
	var b []byte
	for _, p := range []string{"../db/queries/phd.sql", "../db/queries/datarights.sql"} {
		x, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		b = append(append(b, x...), '\n')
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
	t.Helper()
	ctx := context.Background()
	sql, names := realQuery(t, name)
	lits := make([]string, len(names))
	for i, n := range names {
		p, ok := args[n]
		if !ok {
			t.Fatalf("%s: missing arg %s", name, n)
		}
		lits[i] = lit(p)
	}
	stmt := "phd_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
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
		t.Fatal(err)
	}
	return out.String()
}

func TestPhdQueryPlans(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	stID, _ := f.student(t, f.world.A.Org.ID, "Target Student", "active", "T1")
	coID, _ := f.professor(t, f.world.A.Org.ID, "Target Cosup", "active", "active")
	target := f.createPhd(t, f.world.ProfA, stID, "Target PhD")
	assertCode(t, f.do("POST", "/app/phd/"+target.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, coID), f.world.ProfA), 201, "")
	assertCode(t, f.do("POST", "/app/phd/"+target.ID.String()+"/comments", `{"body_md":"Target comment"}`, f.world.ProfA), 201, "")
	assertCode(t, f.do("POST", "/app/phd/"+target.ID.String()+"/stages", `{"title":"Target stage"}`, f.world.ProfA), 201, "")
	targetReport, targetFile := db.NewID(), db.NewID()
	if _, err := f.owner.Exec(ctx, `
		WITH r AS (
			INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md) VALUES ($1::uuid, $2::uuid, $3::uuid, '2025-2026', 'target')
		), fl AS (
			INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size)
			VALUES ($4::uuid, 'org', $2::uuid, $5::uuid, 'phd_report', 'orgs/' || $2::text || '/' || $4::text, 'r.pdf', 'application/pdf', 10)
		)
		INSERT INTO phd_yearly_report_files (report_id, file_id, org_id, phd_id, position) VALUES ($1::uuid, $4::uuid, $2::uuid, $3::uuid, 0)`,
		targetReport, f.world.A.Org.ID, target.ID, targetFile, stID); err != nil {
		t.Fatal(err)
	}
	targetDeliverable := db.NewID()
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, year, created_by_role)
		VALUES ($1, $2, $3, 'journal', 'Target paper', 2025, 'student')`,
		targetDeliverable, f.world.A.Org.ID, target.ID); err != nil {
		t.Fatal(err)
	}

	// Noise rows across orgs so Postgres prefers index scans.
	if _, err := f.owner.Exec(ctx, `
		WITH st AS (
			INSERT INTO accounts (id, kind, org_id, email, display_name, status)
			SELECT gen_random_uuid(), 'student', $1::uuid, 'noise-st-' || g || '@phd.test', 'Noise Student ' || g, 'active'
			FROM generate_series(1, 1000) g
			RETURNING id
		),
		pr AS (
			INSERT INTO phd_records (id, org_id, supervisor_id, student_id, title, enrollment_year, created_at)
			SELECT gen_random_uuid(), $1::uuid, $2::uuid, id, 'Noise PhD', 2025, now() - interval '1 day'
			FROM st
			RETURNING id
		),
		co AS (
			INSERT INTO phd_cosupervisors (phd_id, org_id, professor_id)
			SELECT id, $1::uuid, $3::uuid FROM pr
		),
		cm AS (
			INSERT INTO phd_comments (id, org_id, phd_id, author_id, body_md)
			SELECT gen_random_uuid(), $1::uuid, id, $2::uuid, 'noise' FROM pr
		),
		dl AS (
			INSERT INTO phd_deliverables (id, org_id, phd_id, kind, title, year, created_by_role)
			SELECT gen_random_uuid(), $1::uuid, id, 'conference', 'noise paper', 2024, 'supervisor' FROM pr
		),
		st2 AS (
			INSERT INTO phd_stages (id, org_id, phd_id, title, position, created_by)
			SELECT gen_random_uuid(), $1::uuid, id, 'noise stage', 0, $2::uuid FROM pr
		),
		yr AS (
			INSERT INTO phd_yearly_reports (id, org_id, phd_id, year_label, summary_md)
			SELECT gen_random_uuid(), $1::uuid, id, '2025-2026', 'noise' FROM pr
			RETURNING id, phd_id
		),
		yf AS (
			INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size)
			SELECT gen_random_uuid(), 'org', $1::uuid, $2::uuid, 'phd_report', 'noise/' || yr.id::text, 'n.pdf', 'application/pdf', 10 FROM yr
			RETURNING id, object_key
		)
		INSERT INTO phd_yearly_report_files (report_id, file_id, org_id, phd_id, position)
		SELECT yr.id, yf.id, $1::uuid, yr.phd_id, 0 FROM yr JOIN yf ON yf.object_key = 'noise/' || yr.id::text`,
		f.world.B.Org.ID, f.world.B.Professor.ID, coID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, "ANALYZE phd_records, phd_cosupervisors, phd_comments, phd_stages, phd_yearly_reports, phd_yearly_report_files, phd_deliverables, files"); err != nil {
		t.Fatal(err)
	}

	profScope := f.world.A.Scope()
	profScope.ReadOnly = true
	studScope := db.Scope{OrgID: f.world.A.Org.ID, AccountID: stID, Role: db.RoleStudent, ReadOnly: true}

	cases := []struct {
		name  string
		scope db.Scope
		args  map[string]pa
	}{
		{
			name:  "GetPhdRecordForProfessor",
			scope: profScope,
			args:  map[string]pa{"id": u(target.ID), "org_id": u(f.world.A.Org.ID), "professor_id": u(f.world.A.Professor.ID)},
		},
		{
			name:  "ListProfessorPhdRecords",
			scope: profScope,
			args: map[string]pa{
				"org_id": u(f.world.A.Org.ID), "professor_id": u(f.world.A.Professor.ID),
				"state": {typ: "text", null: true}, "before_id": {typ: "uuid", null: true},
				"before_at": {typ: "timestamptz", null: true}, "lim": {typ: "int", val: "51"},
			},
		},
		{
			name:  "ListPhdCosupervisorsBatch",
			scope: profScope,
			args:  map[string]pa{"org_id": u(f.world.A.Org.ID), "phd_ids": {typ: "uuid[]", val: "{" + target.ID.String() + "}"}},
		},
		{
			name:  "ListMyPhdRecords",
			scope: studScope,
			args: map[string]pa{
				"org_id": u(f.world.A.Org.ID), "student_id": u(stID),
				"before_id": {typ: "uuid", null: true}, "before_at": {typ: "timestamptz", null: true},
				"lim": {typ: "int", val: "51"},
			},
		},
		{
			name:  "ListPhdComments",
			scope: profScope,
			args: map[string]pa{
				"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID),
				"before_id": {typ: "uuid", null: true}, "before_at": {typ: "timestamptz", null: true},
				"lim": {typ: "int", val: "51"},
			},
		},
		{
			name:  "ListPhdStages",
			scope: profScope,
			args: map[string]pa{
				"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID),
				"lim": {typ: "int", val: "100"},
			},
		},
		{
			name:  "ListPhdStages",
			scope: studScope,
			args: map[string]pa{
				"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID),
				"lim": {typ: "int", val: "100"},
			},
		},
		{
			name:  "CountPhdStages",
			scope: profScope,
			args: map[string]pa{
				"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID),
			},
		},
		{
			name:  "PhdStageIDs",
			scope: profScope,
			args: map[string]pa{
				"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID),
			},
		},
		{
			name:  "ListPhdYearlyReports",
			scope: profScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID), "lim": {typ: "int", val: "20"}},
		},
		{
			name:  "ListPhdYearlyReports",
			scope: studScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID), "lim": {typ: "int", val: "20"}},
		},
		{
			name:  "CountPhdYearlyReports",
			scope: studScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID)},
		},
		{
			name:  "ListPhdYearlyReportFilesBatch",
			scope: profScope,
			args:  map[string]pa{"org_id": u(f.world.A.Org.ID), "report_ids": {typ: "uuid[]", val: "{" + targetReport.String() + "}"}},
		},
		{
			name:  "GetPhdYearlyReportFile",
			scope: studScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID), "file_id": u(targetFile)},
		},
		{
			name:  "PhdYearlyReportExists",
			scope: profScope,
			args:  map[string]pa{"id": u(targetReport), "phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID)},
		},
		{
			name:  "ListPhdDeliverables",
			scope: profScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID), "lim": {typ: "int", val: "100"}},
		},
		{
			name:  "ListPhdDeliverables",
			scope: studScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID), "lim": {typ: "int", val: "100"}},
		},
		{
			name:  "CountPhdDeliverables",
			scope: studScope,
			args:  map[string]pa{"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID)},
		},
		{
			name:  "PhdDeliverableExists",
			scope: profScope,
			args:  map[string]pa{"id": u(targetDeliverable), "phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID)},
		},
	}
	// Student export (M13-T06a): her records and what hangs on them, at the
	// export's row bound.
	for _, name := range []string{"ExportPhdRecords", "ExportPhdStages", "ExportPhdYearlyReports", "ExportPhdDeliverables", "ExportPhdComments"} {
		cases = append(cases, struct {
			name  string
			scope db.Scope
			args  map[string]pa
		}{name: name, scope: studScope, args: map[string]pa{"org_id": u(f.world.A.Org.ID), "account_id": u(stID), "lim": {typ: "int", val: "10001"}}})
	}
	// Timeline (M13-T05a): first page and a later page (a cursor at the
	// target comment, inside the data), for both roles.
	var cAt string
	var cID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'), id FROM phd_comments WHERE phd_id = $1`, target.ID).Scan(&cAt, &cID); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []db.Scope{profScope, studScope} {
		for _, cur := range []map[string]pa{
			{"before_at": {typ: "timestamptz", null: true}, "before_rank": {typ: "int", null: true}, "before_id": {typ: "uuid", null: true}},
			{"before_at": {typ: "timestamptz", val: cAt}, "before_rank": {typ: "int", val: "5"}, "before_id": u(cID)},
		} {
			args := map[string]pa{
				"phd_id": u(target.ID), "org_id": u(f.world.A.Org.ID), "supervisor_id": u(f.world.A.Professor.ID),
				"lim": {typ: "int", val: "51"},
			}
			for k, v := range cur {
				args[k] = v
			}
			cases = append(cases, struct {
				name  string
				scope db.Scope
				args  map[string]pa
			}{name: "ListPhdTimeline", scope: scope, args: args})
		}
	}

	for _, tc := range cases {
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			plan := f.explain(t, tc.scope, mode, tc.name, tc.args)
			for _, tbl := range []string{"phd_records", "phd_cosupervisors", "phd_comments", "phd_stages", "phd_yearly_reports", "phd_yearly_report_files", "phd_deliverables", "files"} {
				if strings.Contains(plan, "Seq Scan on "+tbl) {
					t.Errorf("%s (%s) seq scan on %s:\n%s", tc.name, mode, tbl, plan)
				}
			}
		}
	}
	_ = testdb.Tenant{}
}
