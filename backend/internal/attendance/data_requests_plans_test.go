package attendance_test

// The plan test of the staff requests' queries (DR-T01s): the professor's
// and the admin's lists and the ownership check, the real queries of
// data_requests.sql run as the application role in the caller's scope (RLS
// applies), under custom and generic plans, on tables where other orgs',
// other professors' and other students' rows outnumber the matching ones.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// explainScoped EXPLAINs sql with the literals as the application role in
// scope s, in a transaction rolled back.
func (f fixture) explainScoped(t *testing.T, s db.Scope, mode, sql string, lits []string) string {
	t.Helper()
	ctx := context.Background()
	stmt := "plan_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	rollback := fmt.Errorf("rollback")
	s.ReadOnly = true
	err := db.InTx(ctx, f.api, s, func(tx pgx.Tx) error {
		for _, x := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
			if _, err := tx.Exec(ctx, x); err != nil {
				return fmt.Errorf("%.30s: %w", x, err)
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

func TestDataRequestPlans(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	prof := w.A.Professor.ID
	class, _, members := f.class(t, 3, 0)
	target := f.accountOf(t, members[0])
	// Noise: 20000 students of org B with requests by professor B, 20000 of
	// org A with requests by another professor, all decided; and memberships
	// of many students in another professor's class.
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name)
		SELECT gen_random_uuid(), 'student', o.org, 'noise-' || o.n || '-' || g || '@x.test', 'Noise'
		FROM (VALUES ($1::uuid, 'a'), ($2::uuid, 'b')) AS o (org, n), generate_series(1, 20000) g`, w.A.Org.ID, w.B.Org.ID)
	other := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', 'other-prof@x.test', 'Other')`, other)
	f.exec(t, `INSERT INTO student_data_requests (id, org_id, student_id, requested_by, kind, reason, state, decided_by, decided_at, created_at)
		SELECT gen_random_uuid(), a.org_id, a.id, CASE WHEN a.org_id = $1 THEN $3::uuid ELSE $2::uuid END, 'export', 'noise', 'approved', $4, now(), now() - make_interval(secs => row_number() OVER ())
		FROM accounts a WHERE a.email LIKE 'noise-%'`, w.A.Org.ID, w.B.Professor.ID, other, w.Admin.ID)
	f.exec(t, `INSERT INTO student_data_requests (id, org_id, student_id, requested_by, kind, reason)
		VALUES ($1, $2, $3, $4, 'export', 'mine')`, uuid.New(), w.A.Org.ID, target, prof)
	f.exec(t, `ANALYZE student_data_requests`)
	f.exec(t, `ANALYZE accounts`)
	_ = class

	q := func(s string) string { return "'" + s + "'" }
	profScope := db.Scope{OrgID: w.A.Org.ID, AccountID: prof, Role: db.RoleProfessor}
	adminScope := db.Scope{OrgID: w.A.Org.ID, AccountID: w.Admin.ID, Role: db.RolePlatformAdmin}
	cases := []struct {
		name  string
		scope db.Scope
		lits  map[string]string
		index string
	}{
		{"ListProfessorDataRequests", profScope, map[string]string{"requested_by": q(prof.String()), "org_id": q(w.A.Org.ID.String()), "before_id": "NULL", "before_at": "NULL", "lim": "21"}, "student_data_requests_requester_idx"},
		{"ListProfessorStudentDataRequests", profScope, map[string]string{"student_id": q(target.String()), "org_id": q(w.A.Org.ID.String()), "requested_by": q(prof.String()), "before_id": "NULL", "before_at": "NULL", "lim": "21"}, "student_data_requests_student_idx|student_data_requests_requester_idx|student_data_requests_open_key"},
		{"ListOrgDataRequests", adminScope, map[string]string{"org_id": q(w.A.Org.ID.String()), "before_id": "NULL", "before_at": "NULL", "lim": "21"}, "student_data_requests_org_idx|student_data_requests_org_state_idx"},
		{"ListOrgDataRequestsByState", adminScope, map[string]string{"org_id": q(w.A.Org.ID.String()), "state": "'open'", "before_id": "NULL", "before_at": "NULL", "lim": "21"}, "student_data_requests_org_state_idx|student_data_requests_open_key"},
		{"ListStudentOpenDataRequests", adminScope, map[string]string{"student_id": q(target.String()), "org_id": q(w.A.Org.ID.String())}, "student_data_requests_open_key|student_data_requests_student_idx|student_data_requests_org_state_idx"},
		{"IsProfessorsStudent", profScope, map[string]string{"student_id": q(target.String()), "org_id": q(w.A.Org.ID.String()), "professor_id": q(prof.String())}, "class_members_account_idx|class_members_account_org_idx"},
	}
	for _, c := range cases {
		sql, names := realQuery(t, "data_requests.sql", c.name)
		lits := make([]string, len(names))
		for i, n := range names {
			v, ok := c.lits[n]
			if !ok {
				t.Fatalf("%s: no literal for %s", c.name, n)
			}
			lits[i] = v
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			p := f.explainScoped(t, c.scope, mode, sql, lits)
			used := false
			for _, ix := range strings.Split(c.index, "|") {
				used = used || strings.Contains(p, " using "+ix+" on ")
			}
			if !used {
				t.Errorf("%s (%s): on none of %s:\n%s", c.name, mode, c.index, p)
			}
			// Bounded reads whatever the index: no scan of the requests
			// returns, and no filter drops, more than a page's worth of rows.
			if n := maxRows(p, "on student_data_requests", "actual rows="); n > 25 {
				t.Errorf("%s (%s): %d request rows read:\n%s", c.name, mode, n, p)
			}
			if n := maxRows(p, "Rows Removed by", "Rows Removed by Filter: "); n > 25 {
				t.Errorf("%s (%s): %d rows filtered out:\n%s", c.name, mode, n, p)
			}
			for _, tbl := range []string{"student_data_requests", "accounts", "class_members", "project_students", "phd_records"} {
				if strings.Contains(p, "Seq Scan on "+tbl) {
					t.Errorf("%s (%s): seq scan on %s:\n%s", c.name, mode, tbl, p)
				}
			}
		}
	}
	_ = ctx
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
