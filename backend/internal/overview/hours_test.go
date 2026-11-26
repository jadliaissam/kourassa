package overview_test

// Tests of the overview's hours per type (H-T02s, docs/specs/class-overview.md
// "hours"), against the database:
//   TestOverviewHours      what counts, the cap, rounding, to verify, cancelled, allocation, types listed
//   TestOverviewHoursPlan  the query's index paths as the application role

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/overview"
)

// hsession adds a session of the class for the group (nil: whole class),
// opened at `at` (planned for it when planned or cancelled before opening),
// planned to last `planned`, closed `closedAfter` after opening when closed.
// extra sets more columns (SQL assignments) afterwards.
func (f *fixture) hsession(t *testing.T, class uuid.UUID, group *uuid.UUID, status string, at time.Time, planned, closedAfter time.Duration, extra string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	org, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	switch status {
	case "planned", "cancelled_planned":
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
			VALUES ($1, $2, $3, $4, 'planned', $5, $6, 10, decode(repeat('ab', 32), 'hex'), $7)`, id, org, class, group, at, at.Add(planned), prof)
	default:
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
			VALUES ($1, $2, $3, $4, 'open', $5, $6, 10, decode(repeat('ab', 32), 'hex'), $7)`, id, org, class, group, at, at.Add(planned), prof)
	}
	switch status {
	case "closed":
		f.exec(t, `UPDATE attendance_sessions SET status = 'closed', closed_at = $2 WHERE id = $1`, id, at.Add(closedAfter))
	case "cancelled", "cancelled_planned":
		f.exec(t, `UPDATE attendance_sessions SET status = 'cancelled', cancelled_at = now(), cancelled_by = $2, cancel_reason = 'grève' WHERE id = $1`, id, prof)
	}
	if extra != "" {
		f.exec(t, `UPDATE attendance_sessions SET `+extra+` WHERE id = $1`, id)
	}
	return id
}

func (f *fixture) group(t *testing.T, class uuid.UUID, kind, name string) *uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, id, f.world.A.Org.ID, class, kind, name)
	return &id
}

func hoursByType(o overview.Overview) map[string]overview.Hours {
	out := map[string]overview.Hours{}
	for _, h := range o.Hours {
		out[h.Type] = h
	}
	return out
}

func intp(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

// plain drops the pointers, to compare lines without an allocation.
func plain(h overview.Hours) overview.Hours {
	h.AllocatedMinutes, h.RemainingMinutes, h.OverMinutes = nil, nil, nil
	return h
}

func TestOverviewHours(t *testing.T) {
	f := newFixture(t)
	class, _ := f.class(t)
	h2 := 2 * time.Hour

	// A class with nothing: one cours line, zeros, no allocation.
	if o := f.ok(t, class); len(o.Hours) != 1 || (o.Hours[0] != overview.Hours{Type: "cours"}) {
		t.Errorf("empty class hours: %+v", o.Hours)
	}
	if rec := f.get(class, f.world.ProfA); !strings.Contains(rec.Body.String(),
		`"hours":[{"type":"cours","allocated_minutes":null,"done_minutes":0,"remaining_minutes":null,"over_minutes":null,"sessions":0,"to_verify":0,"to_verify_minutes":0,"cancelled":0}]`) {
		t.Errorf("raw hours: %s", rec.Body.String())
	}

	coursGroup := f.group(t, class, "cours", "Amphi")
	td1, td2 := f.group(t, class, "td", "TD1"), f.group(t, class, "td", "TD2")
	// cours: closed by the sweeper 10 s past its end (capped: 7200 s), closed
	// early (5430 s), the cours group's hour (3600 s), one whose close is
	// before its opening (0 s, never negative), a live lab's session (3600 s):
	// 19830 s = 330.5 min, rounded half up to 331; 5 sessions.
	f.hsession(t, class, nil, "closed", f.ago(200), h2, h2+10*time.Second, "")
	f.hsession(t, class, nil, "closed", f.ago(150), h2, 90*time.Minute+30*time.Second, "")
	f.hsession(t, class, coursGroup, "closed", f.ago(120), time.Hour, time.Hour, "")
	f.hsession(t, class, nil, "closed", f.ago(100), time.Hour, -time.Minute, "")
	live := f.hsession(t, class, nil, "closed", f.ago(60), time.Hour, time.Hour, "")
	// td: two 90-minute sessions, one of them to verify and confirmed (counts);
	// one to verify and not confirmed (120 min, capped), apart.
	f.hsession(t, class, td1, "closed", f.ago(90), h2, 90*time.Minute, "")
	f.hsession(t, class, td2, "closed", f.ago(80), h2, 90*time.Minute, "to_verify_at = now(), verified_at = now()")
	f.hsession(t, class, td2, "closed", f.ago(70), h2, h2+15*time.Second, "to_verify_at = now()")
	// Cancelled: one whole-class while planned, one of TD1 while open; never done.
	f.hsession(t, class, nil, "cancelled_planned", f.now.Add(time.Hour), h2, 0, "")
	f.hsession(t, class, td1, "cancelled", f.ago(1), h2, 0, "")
	// Not done: an open session, a planned one. A live lab adds nothing to its
	// session; an offline lab never counts.
	f.hsession(t, class, td2, "open", f.ago(0.5), h2, 0, "")
	f.hsession(t, class, nil, "planned", f.now.Add(48*time.Hour), h2, 0, "")
	a := f.world.A.Org.ID
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state, session_id) VALUES ($1, $2, $3, 'live', 'TP live', 'draft', $4)`, db.NewID(), a, class, live)
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', 'TP hors séance', 'open')`, db.NewID(), a, class)
	// Another class's session counts nowhere here.
	other, _ := f.class(t)
	f.hsession(t, other, nil, "closed", f.ago(40), h2, h2, "")

	// No allocation: time done only; tp (no group, allocation or session) omitted.
	o := f.ok(t, class)
	want := []overview.Hours{
		{Type: "cours", DoneMinutes: 331, Sessions: 5, Cancelled: 1},
		{Type: "td", DoneMinutes: 180, Sessions: 2, ToVerify: 1, ToVerifyMinutes: 120, Cancelled: 1},
	}
	if len(o.Hours) != len(want) {
		t.Fatalf("hours: %+v", o.Hours)
	}
	for i, w := range want {
		if o.Hours[i] != w {
			t.Errorf("line %d: %+v, want %+v", i, o.Hours[i], w)
		}
	}

	// Allocated: cours over, td remaining, tp 0 (listed: it has an allocation).
	f.exec(t, `UPDATE classes SET allocated_cours_minutes = 300, allocated_td_minutes = 600, allocated_tp_minutes = 0 WHERE id = $1`, class)
	o = f.ok(t, class)
	got := hoursByType(o)
	if len(o.Hours) != 3 || o.Hours[2].Type != "tp" {
		t.Fatalf("hours: %+v", o.Hours)
	}
	for _, c := range []struct {
		typ                     string
		alloc, done, left, over any
	}{{"cours", 300, 331, 0, 31}, {"td", 600, 180, 420, 0}, {"tp", 0, 0, 0, 0}} {
		g := got[c.typ]
		if intp(g.AllocatedMinutes) != c.alloc || g.DoneMinutes != c.done || intp(g.RemainingMinutes) != c.left || intp(g.OverMinutes) != c.over {
			t.Errorf("%s: allocated %v done %d remaining %v over %v", c.typ, intp(g.AllocatedMinutes), g.DoneMinutes, intp(g.RemainingMinutes), intp(g.OverMinutes))
		}
	}
	if plain(got["td"]) != want[1] {
		t.Errorf("td with an allocation: %+v", got["td"])
	}

	// Confirming the session to verify moves it into done.
	f.exec(t, `UPDATE attendance_sessions SET verified_at = now() WHERE class_id = $1 AND to_verify_at IS NOT NULL AND verified_at IS NULL`, class)
	if g := hoursByType(f.ok(t, class))["td"]; g.DoneMinutes != 300 || g.Sessions != 3 || g.ToVerify != 0 || g.ToVerifyMinutes != 0 || intp(g.RemainingMinutes) != 300 {
		t.Errorf("td after confirmation: %+v", g)
	}

	// Without an allocation, a tp group lists tp; an archived class is read too.
	f.exec(t, `UPDATE classes SET allocated_tp_minutes = NULL, archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	f.group(t, class, "tp", "TP1")
	if o := f.ok(t, class); o.ReadOnly != "class_archived" || len(o.Hours) != 3 || (o.Hours[2] != overview.Hours{Type: "tp"}) {
		t.Errorf("archived, tp group: %q %+v", o.ReadOnly, o.Hours)
	}
	// The impersonated read is the owner's answer.
	if imp := decode[overview.Overview](t, f.get(class, f.world.ImpersonatingA)); len(imp.Hours) != 3 || imp.Hours[0].DoneMinutes != 331 {
		t.Errorf("impersonated: %+v", imp.Hours)
	}
	// Another org's professor reads nothing.
	if rec := f.get(class, f.world.ProfB); rec.Code != 404 || strings.Contains(rec.Body.String(), "done_minutes") {
		t.Errorf("another org: %d %s", rec.Code, rec.Body.String())
	}
}

// The hours query reaches the class's sessions and groups by an index, as the
// application role (RLS on), under custom and generic plans, on tables where
// another class's rows outnumber the class's.
func TestOverviewHoursPlan(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	org, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	target, _ := f.class(t)
	noise, _ := f.class(t)
	ins := `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		SELECT gen_random_uuid(), $1, $2, 'closed', now() - make_interval(mins => g * 90), now() - make_interval(mins => g * 90) + interval '60 minutes', 10,
		       decode(repeat('ab', 32), 'hex'), $3, now() - make_interval(mins => g * 90) + interval '60 minutes'
		FROM generate_series(1, %d) g`
	f.exec(t, fmt.Sprintf(ins, 20000), org, noise, prof)
	f.exec(t, fmt.Sprintf(ins, 40), org, target, prof)
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) SELECT gen_random_uuid(), $1, $2, 'td', 'TD' || g FROM generate_series(1, 2000) g`, org, noise)
	f.exec(t, `ANALYZE attendance_sessions`)
	f.exec(t, `ANALYZE class_groups`)

	b, err := os.ReadFile("../db/queries/overview.sql")
	if err != nil {
		t.Fatal(err)
	}
	const head = "-- name: OverviewHours :many"
	src := strings.ReplaceAll(string(b), "\r\n", "\n")
	i := strings.Index(src, head)
	if i < 0 {
		t.Fatal("no OverviewHours")
	}
	src = src[i+len(head):]
	if j := strings.Index(src, "-- name: "); j >= 0 {
		src = src[:j]
	}
	sql := strings.TrimSuffix(strings.TrimSpace(strings.NewReplacer("@class_id", "$1", "@org_id", "$2").Replace(src)), ";")
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		var plan strings.Builder
		stop := fmt.Errorf("rollback")
		err := db.InTx(ctx, f.api, db.Scope{OrgID: org, ReadOnly: true}, func(tx pgx.Tx) error {
			stmt := "hours_" + strings.ReplaceAll(uuid.NewString(), "-", "")
			for _, s := range []string{"SET LOCAL plan_cache_mode = " + mode, "SET LOCAL enable_seqscan = off", "PREPARE " + stmt + " AS " + sql} {
				if _, err := tx.Exec(ctx, s); err != nil {
					return fmt.Errorf("%.30s: %w", s, err)
				}
			}
			rows, err := tx.Query(ctx, fmt.Sprintf("EXPLAIN (ANALYZE, TIMING OFF) EXECUTE %s('%s'::uuid, '%s'::uuid)", stmt, target, org))
			if err != nil {
				return err
			}
			for rows.Next() {
				var l string
				if err := rows.Scan(&l); err != nil {
					return err
				}
				plan.WriteString(l + "\n")
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			return stop
		})
		if err != nil && err != stop {
			t.Fatal(err)
		}
		p := plan.String()
		// No sequential scan, and no node reads the other class's rows (its
		// 20000 sessions or 2000 groups): every path is by the class or the row.
		if strings.Contains(p, "Seq Scan on attendance_sessions") || strings.Contains(p, "Seq Scan on class_groups") ||
			strings.Contains(p, "actual rows=2000 ") || strings.Contains(p, "actual rows=20000 ") {
			t.Errorf("%s: a scan beyond the class:\n%s", mode, p)
		}
		t.Logf("%s:\n%s", mode, p)
	}
}
