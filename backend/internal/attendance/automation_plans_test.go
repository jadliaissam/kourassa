package attendance_test

// The plan test of the automation's queries (UX5-T01s): the sweeper's
// look-up and the "to verify" filter and count, on tables where stale planned
// sessions and closed ones of other classes outnumber the matching rows.
// The filter and count are the real queries of internal/db/queries (read from
// attendance.sql, parameters numbered in order of appearance) run as the
// application role with the request's app.* settings (db.InTx: row-level
// security applies), under custom and generic plans. The look-up is a SECURITY
// DEFINER function, whose body runs as the table owner: its body is explained
// as the owner (the role it runs as), and the function itself is called as the
// application role. A plan run as the table owner for an RLS query would prove
// nothing.

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

var queryParam = regexp.MustCompile(`sqlc\.narg\((\w+)\)|sqlc\.arg\((\w+)\)|@(\w+)`)

// realAttendanceQuery returns the named query of attendance.sql with $n
// parameters and the parameter names in order.
func realAttendanceQuery(t *testing.T, name string) (string, []string) {
	t.Helper()
	return realQuery(t, "attendance.sql", name)
}

// realQuery returns the named query of a file of internal/db/queries, the
// same way.
func realQuery(t *testing.T, file, name string) (string, []string) {
	t.Helper()
	b, err := os.ReadFile("../db/queries/" + file)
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
	sql := queryParam.ReplaceAllStringFunc(strings.Join(body, "\n"), func(m string) string {
		sub := queryParam.FindStringSubmatch(m)
		n := sub[1] + sub[2] + sub[3]
		if _, ok := idx[n]; !ok {
			names = append(names, n)
			idx[n] = len(names)
		}
		return "$" + strconv.Itoa(idx[n])
	})
	return strings.TrimSuffix(strings.TrimSpace(sql), ";"), names
}

// explainAsApp prepares sql with the literals and EXPLAINs it as the
// application role in the org's scope, in a transaction rolled back.
func (f fixture) explainAsApp(t *testing.T, org uuid.UUID, mode, sql string, lits []string) string {
	t.Helper()
	ctx := context.Background()
	stmt := "plan_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	rollback := fmt.Errorf("rollback")
	err := db.InTx(ctx, f.api, db.Scope{OrgID: org, ReadOnly: true}, func(tx pgx.Tx) error {
		for _, s := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
			if _, err := tx.Exec(ctx, s); err != nil {
				return fmt.Errorf("%.30s: %w", s, err)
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

func TestAutoOpenAndToVerifyPlans(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.world
	target, _, _ := f.class(t, 1, 0)
	noise, _, _ := f.class(t, 1, 0)
	f.autoOpen(t, target, true)
	f.autoOpen(t, noise, true)
	now := time.Now().UTC().Truncate(time.Second)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	secret := make([]byte, 32)
	// Stale planned sessions (long over) and future ones, in the noise class.
	exec(`INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
		SELECT gen_random_uuid(), $1, $2, 'planned', $3::timestamptz - make_interval(mins => g * 90), $3::timestamptz - make_interval(mins => g * 90) + interval '60 minutes', 10, $4, $5
		FROM generate_series(1, 30000) g`, w.A.Org.ID, noise, now, secret, w.A.Professor.ID)
	exec(`INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
		SELECT gen_random_uuid(), $1, $2, 'planned', $3::timestamptz + make_interval(mins => g * 90), $3::timestamptz + make_interval(mins => g * 90) + interval '60 minutes', 10, $4, $5
		FROM generate_series(1, 3000) g`, w.A.Org.ID, noise, now, secret, w.A.Professor.ID)
	// Closed sessions: 20000 in the noise class, 400 in the target, 6 flagged there.
	closed := `INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at, to_verify_at)
		SELECT gen_random_uuid(), $1, $2, 'closed', NULL, $3::timestamptz - make_interval(mins => g * 200), $3::timestamptz - make_interval(mins => g * 200) + interval '60 minutes', 10, $4, $5,
		       $3::timestamptz - make_interval(mins => g * 200) + interval '60 minutes', CASE WHEN g %% $6 = 0 THEN now() END
		FROM generate_series(1, %d) g`
	exec(fmt.Sprintf(closed, 20000), w.A.Org.ID, noise, now, secret, w.A.Professor.ID, 2)
	exec(fmt.Sprintf(closed, 400), w.A.Org.ID, target, now, secret, w.A.Professor.ID, 70)
	// The one session that is due now.
	due := f.plan(t, target, nil, now.Add(-5*time.Minute), 60)
	exec(`ANALYZE attendance_sessions`)

	// The look-up: the function as the application role returns the due session
	// (the noise class has its own, so filter to the target).
	var ids []uuid.UUID
	if err := db.InTx(ctx, f.api, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM app_auto_open_attendance_sessions($1, 1000)`, now)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, id := range ids {
		found = found || id == due
	}
	// The noise class's future sessions start after now; its stale ones ended.
	if len(ids) != 1 || !found {
		t.Errorf("the look-up returned %d sessions, want only the due one: %v", len(ids), ids)
	}
	// Its body as the owner (the definer's role).
	mig, err := os.ReadFile("../db/migrations/00129_attendance_automation.sql")
	if err != nil {
		t.Fatal(err)
	}
	body := string(mig)
	body = body[strings.Index(body, "AS $$\n")+len("AS $$\n"):]
	body = strings.TrimSpace(body[:strings.Index(body, "\n$$;")])
	body = strings.NewReplacer("p_now", "$1::timestamptz", "p_limit", "$2::integer").Replace(body)
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		var plan strings.Builder
		stmt := "body_" + strings.ReplaceAll(uuid.NewString(), "-", "")
		conn, err := f.owner.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"SET plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + body} {
			if _, err := conn.Exec(ctx, s); err != nil {
				t.Fatalf("%.40s: %v", s, err)
			}
		}
		rows, err := conn.Query(ctx, "EXPLAIN (ANALYZE, TIMING OFF) EXECUTE "+stmt+"('"+now.Format(time.RFC3339)+"'::timestamptz, 1000)")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(l + "\n")
		}
		rows.Close()
		conn.Release()
		p := plan.String()
		t.Logf("auto-open look-up, %s:\n%s", mode, p)
		if !strings.Contains(p, "attendance_sessions_auto_open_idx") || strings.Contains(p, "Seq Scan on attendance_sessions") {
			t.Errorf("%s: the look-up does not use the partial index:\n%s", mode, p)
		}
	}

	// The filter and its count, as the application role.
	lit := func(typ, v string) string { return "'" + v + "'::" + typ }
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		for _, name := range []string{"ListPastToVerifySessions", "CountPastToVerifySessions"} {
			sql, names := realAttendanceQuery(t, name)
			var lits []string
			for _, n := range names {
				switch n {
				case "org_id":
					lits = append(lits, lit("uuid", w.A.Org.ID.String()))
				case "class_id":
					lits = append(lits, lit("uuid", target.String()))
				case "group_id":
					lits = append(lits, "NULL::uuid")
				case "before_at":
					lits = append(lits, "NULL::timestamptz")
				case "before_id":
					lits = append(lits, "NULL::uuid")
				case "lim":
					lits = append(lits, "51::integer")
				default:
					t.Fatalf("%s: unknown parameter %s", name, n)
				}
			}
			p := f.explainAsApp(t, w.A.Org.ID, mode, sql, lits)
			t.Logf("%s, %s:\n%s", name, mode, p)
			if !strings.Contains(p, "attendance_sessions_to_verify_idx") || strings.Contains(p, "Seq Scan on attendance_sessions") {
				t.Errorf("%s %s: not the partial index:\n%s", name, mode, p)
			}
		}
	}
}
