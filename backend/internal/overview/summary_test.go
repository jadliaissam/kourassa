package overview_test

// Tests of the classes summary (UX12-T03s, docs/specs/classes.md "Classes
// summary"):
//   TestClassesSummary            figures against the gradebook, sessions in the org zone, archived and others' classes left out
//   TestClassesSummaryAccess      callers, impersonation, other org, the registry
//   TestClassesSummaryStatements  statements independent of the number of classes and their data; plans by index

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/overview"
)

func (f *fixture) summary(t *testing.T, c *http.Cookie) overview.Summary {
	t.Helper()
	rec := authztest.Request(f.h, "GET", "/app/classes/summary", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("summary: %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control %q", rec.Header().Get("Cache-Control"))
	}
	return decode[overview.Summary](t, rec)
}

func (f *fixture) cancelled(t *testing.T, class uuid.UUID, at time.Time) {
	t.Helper()
	id := f.session(t, class, "planned", at)
	f.exec(t, `UPDATE attendance_sessions SET status = 'cancelled', cancelled_at = now(), cancelled_by = $2, cancel_reason = 'grève' WHERE id = $1`, id, f.world.A.Professor.ID)
}

func byClass(s overview.Summary) map[uuid.UUID]overview.ClassSummary {
	m := map[uuid.UUID]overview.ClassSummary{}
	for _, c := range s.Classes {
		m[c.ID] = c
	}
	return m
}

func TestClassesSummary(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	// Wednesday 18 Nov 2026, 10:00 UTC = 11:00 in Paris: the week runs from
	// Monday 16 Nov 00:00 Paris (15 Nov 23:00 UTC) to 22 Nov 23:00 UTC.
	f.now = time.Date(2026, 11, 18, 10, 0, 0, 0, time.UTC)
	f.exec(t, `UPDATE orgs SET timezone = 'Europe/Paris' WHERE id = $1`, a)
	utc := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, time.UTC) }

	// An empty professor: zeros, empty lists.
	empty := f.summary(t, f.world.ProfA)
	if (empty.KPIs != overview.SummaryKPIs{}) || len(empty.Classes) != 0 || len(empty.Semesters) != 0 {
		t.Errorf("empty: %+v", empty)
	}
	if !empty.Week.StartsAt.Equal(utc(15, 23, 0)) || !empty.Week.EndsAt.Equal(utc(22, 23, 0)) || !empty.ServerTime.Equal(f.now) {
		t.Errorf("week %+v server_time %v", empty.Week, empty.ServerTime)
	}

	// Class 1: the overview's grading data set, members of every status, sessions.
	c1, _ := f.class(t)
	ms := make([]uuid.UUID, 6)
	for i := range ms {
		ms[i] = f.member(t, c1, fmt.Sprintf("Etudiant %d", i), "active")
	}
	removed := f.member(t, c1, "Retiré", "removed")
	f.member(t, c1, "Demande 1", "pending")
	f.member(t, c1, "Demande 2", "pending")
	f.member(t, c1, "Refusé", "rejected")
	future := f.now.Add(10 * 24 * time.Hour)
	d1 := f.assignment(t, c1, "Devoir 1", future, "open")
	for _, m := range []uuid.UUID{ms[0], ms[1], ms[2], removed} {
		f.submit(t, c1, d1, m)
	}
	f.grade(t, c1, d1, ms[1], 14)
	f.excuse(t, c1, d1, ms[2])
	d2 := f.assignment(t, c1, "Devoir 2", future, "open")
	for _, i := range []int{0, 1, 2, 3} {
		f.submit(t, c1, d2, ms[i])
	}
	q1 := f.quiz(t, c1, "Quiz 1", "closed", 100)
	q2 := f.quiz(t, c1, "Quiz 2", "closed", 30)
	q3 := f.quiz(t, c1, "Quiz 3", "scheduled", 0)
	q4 := f.quiz(t, c1, "Quiz 4", "draft", 0)
	f.attempt(t, c1, q2, ms[0], 1, "scored", 12, 20)
	f.attempt(t, c1, q2, ms[1], 1, "grading", 0, 20) // a scored retry: not to grade
	f.attempt(t, c1, q2, ms[1], 2, "scored", 12, 20)
	f.attempt(t, c1, q2, ms[2], 1, "grading", 0, 20)
	f.attempt(t, c1, q2, ms[2], 2, "grading", 0, 20) // two attempts, one cell
	f.attempt(t, c1, q2, ms[4], 1, "in_progress", 0, 20)
	f.attempt(t, c1, q2, removed, 1, "grading", 0, 20)
	f.attempt(t, c1, q1, ms[5], 1, "grading", 0, 20)
	f.attempt(t, c1, q3, ms[0], 1, "grading", 0, 20)
	f.attempt(t, c1, q3, ms[1], 1, "grading", 0, 20)
	f.excuse(t, c1, q3, ms[1])                       // overridden: not to grade
	f.attempt(t, c1, q4, ms[3], 1, "grading", 0, 20) // a draft quiz is no column
	want1, _ := f.bookToGrade(t, c1)
	// Sessions: last week's (Sunday 23:30 Paris), Monday's, Tuesday's planned and never opened,
	// today's two (00:30 Paris and 08:30 UTC), a cancelled one today, Friday's planned, next Monday's.
	f.session(t, c1, "closed", utc(15, 22, 30))
	f.session(t, c1, "closed", utc(16, 8, 0))
	f.session(t, c1, "planned", utc(17, 8, 0))
	f.session(t, c1, "closed", utc(17, 23, 30))
	today := f.session(t, c1, "closed", utc(18, 7, 30))
	f.cancelled(t, c1, utc(18, 9, 0))
	friday := f.session(t, c1, "planned", utc(20, 7, 30))
	f.session(t, c1, "planned", utc(23, 9, 0))
	slot := db.NewID()
	f.exec(t, `INSERT INTO timetable_slots (id, org_id, class_id, weekday, starts_local, minutes, room, active_from) VALUES ($1, $2, $3, 3, '08:30', 120, 'RC3', '2025-09-01')`, slot, a, c1)
	f.exec(t, `UPDATE attendance_sessions SET slot_id = $1, occurs_on = '2026-11-18' WHERE id = $2`, slot, today)

	// Class 2: shares a student with class 1 (counted once), its only session
	// is today in Paris (Wednesday 00:30) but Tuesday in UTC; one open session
	// started today is both today's and the next.
	c2, _ := f.class(t)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, db.NewID(), a, c2, f.accountOf(t, ms[0]))
	f.member(t, c2, "Seul en classe 2", "active")
	f.session(t, c2, "closed", utc(17, 23, 30))

	c3, _ := f.class(t)
	open := f.session(t, c3, "open", utc(18, 9, 30))
	f.session(t, c3, "planned", utc(18, 14, 0))

	// Archived class: none of its figures count.
	arch, _ := f.class(t)
	am := f.member(t, arch, "Archivé", "active")
	ad := f.assignment(t, arch, "Devoir archivé", future, "open")
	f.submit(t, arch, ad, am)
	f.session(t, arch, "planned", utc(19, 8, 0))
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, arch)

	// Another professor's class in the same org and a class of another org.
	other, _ := f.classOf(t, a, f.world.B.Professor.ID)
	om := f.member(t, other, "Autre prof", "active")
	f.submit(t, other, f.assignment(t, other, "Devoir autre", future, "open"), om)
	f.session(t, other, "planned", utc(19, 8, 0))
	bSem := db.NewID()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, 'Y', '2025-09-01', '2026-08-31')`, bSem, f.world.B.Org.ID)
	semB := db.NewID()
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'SB', '2025-09-01', '2026-01-31')`, semB, f.world.B.Org.ID, bSem)
	crsB := f.course(t, f.world.B.Professor.ID, "Cours B")
	classB := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code) VALUES ($1, $2, $3, $4, $5, 'Classe B', $6)`,
		classB, f.world.B.Org.ID, crsB.id, semB, f.world.B.Professor.ID, f.code8())

	s := f.summary(t, f.world.ProfA)
	got := byClass(s)
	if len(s.Classes) != 3 || s.Classes[0].ID != c3 || s.Classes[2].ID != c1 {
		t.Fatalf("classes (newest first, active only): %+v", s.Classes)
	}
	g1, g2, g3 := got[c1], got[c2], got[c3]
	if g1.Students != 6 || g1.PendingRequests != 2 || g1.ToGrade != want1 {
		t.Errorf("class 1: %+v, gradebook to grade %d", g1, want1)
	}
	if g2.Students != 2 || g2.PendingRequests != 0 || g2.ToGrade != 0 {
		t.Errorf("class 2: %+v", g2)
	}
	if tv := g1.Today; tv == nil || tv.ID != today || tv.Status != "closed" || tv.Room == nil || *tv.Room != "RC3" || !tv.StartsAt.Equal(utc(18, 7, 30)) {
		t.Errorf("class 1 today: %+v", tv)
	}
	if nx := g1.Next; nx == nil || nx.ID != friday || nx.Status != "planned" || nx.Room != nil || !nx.StartsAt.Equal(utc(20, 7, 30)) || !nx.EndsAt.Equal(utc(20, 9, 30)) {
		t.Errorf("class 1 next: %+v", nx)
	}
	if g2.Today == nil || !g2.Today.StartsAt.Equal(utc(17, 23, 30)) || g2.Next != nil {
		t.Errorf("class 2 (today in the org zone): %+v %+v", g2.Today, g2.Next)
	}
	if g3.Today == nil || g3.Today.ID != open || g3.Next == nil || g3.Next.ID != open || g3.Today.Status != "open" {
		t.Errorf("class 3 (open): %+v %+v", g3.Today, g3.Next)
	}
	// Week: class 1 Monday, Tuesday, Wednesday 00:30 and 08:30, Friday (5; the cancelled and
	// out-of-week ones excluded), remaining: Friday; class 2: 1, none remaining; class 3: 2, both remaining.
	k := s.KPIs
	wantKPIs := overview.SummaryKPIs{ActiveClasses: 3, ArchivedClasses: 1, Students: 7, ToGrade: want1, SessionsWeek: 5 + 1 + 2, SessionsRemaining: 1 + 0 + 2}
	if k != wantKPIs {
		t.Errorf("kpis %+v, want %+v", k, wantKPIs)
	}
	if len(s.Semesters) != 1 || s.Semesters[0].Label != "S1" || s.Semesters[0].YearLabel != "2025-2026" || s.Semesters[0].Active != 3 || s.Semesters[0].Archived != 1 || s.Semesters[0].StartsOn != "2025-09-01" {
		t.Errorf("semesters %+v", s.Semesters)
	}

	// The by-hand count agrees with the gradebook: Devoir 1: ms0; Devoir 2: ms0-3; Quiz 1: ms5; Quiz 2: ms2; Quiz 3: ms0.
	if want1 != 1+4+1+1+1 {
		t.Errorf("gradebook to grade %d, want 8 by hand", want1)
	}
	// A grade, then an override, take a copy out at once.
	f.grade(t, c1, d2, ms[3], 10)
	f.excuse(t, c1, q1, ms[5])
	if n := byClass(f.summary(t, f.world.ProfA))[c1].ToGrade; n != want1-2 {
		t.Errorf("after a grade and an override: %d, want %d", n, want1-2)
	}
	if n, _ := f.bookToGrade(t, c1); n != want1-2 {
		t.Errorf("the gradebook says %d", n)
	}

	// Professor B (another org active) sees only their own: none of A's.
	sb := f.summary(t, f.world.ProfB)
	if sb.KPIs.ActiveClasses != 1 || len(sb.Classes) != 1 || sb.Classes[0].ID != classB || sb.KPIs.ToGrade != 0 || sb.KPIs.Students != 0 {
		t.Errorf("professor B: %+v", sb)
	}
	// Privacy: counts only, no name.
	body := authztest.Request(f.h, "GET", "/app/classes/summary", "", f.world.ProfA).Body.String()
	for _, leak := range []string{"Etudiant", "Devoir", "Quiz", "L3 Algo", "Autre prof"} {
		if strings.Contains(body, leak) {
			t.Errorf("the summary holds %q", leak)
		}
	}
	var raw map[string]json.RawMessage
	_ = json.Unmarshal([]byte(body), &raw)
	for _, key := range []string{"server_time", "week", "kpis", "semesters", "classes"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("missing key %s", key)
		}
	}
}

func TestClassesSummaryAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _ := f.class(t)
	f.member(t, class, "Etudiant", "active")
	for _, tc := range []struct {
		name string
		c    *http.Cookie
		want int
	}{
		{"anonymous", nil, 401},
		{"owner", w.ProfA, 200},
		{"owner impersonated by the admin", w.ImpersonatingA, 200},
		{"a professor of another org", w.ProfB, 200},
		{"a student", w.StudentAC, 403},
		{"the platform admin", w.AdminC, 403},
	} {
		if rec := authztest.Request(f.h, "GET", "/app/classes/summary", "", tc.c); rec.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
	if s := f.summary(t, w.ProfB); len(s.Classes) != 0 || s.KPIs.ActiveClasses != 0 {
		t.Errorf("another org's professor: %+v", s)
	}
	if s := f.summary(t, w.ImpersonatingA); len(s.Classes) != 1 || s.Classes[0].Students != 1 {
		t.Errorf("impersonated: %+v", s)
	}
	if rec := authztest.Request(f.h, "POST", "/app/classes/summary", "{}", w.ProfA); rec.Code != 405 && rec.Code != 404 {
		t.Errorf("POST: %d", rec.Code)
	}
	// The class's own overview is still served at its path.
	if rec := f.get(class, w.ProfA); rec.Code != 200 {
		t.Errorf("overview: %d", rec.Code)
	}
}

// sqlTrace keeps the statements a pool sends, with their arguments.
type sqlTrace struct {
	sqls [][2]any
}

func (s *sqlTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.sqls = append(s.sqls, [2]any{d.SQL, d.Args})
	return ctx
}
func (s *sqlTrace) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestClassesSummaryStatements(t *testing.T) {
	f := newFixture(t)
	a, prof := f.world.A.Org.ID, f.world.A.Professor.ID
	class, _ := f.class(t)
	m := f.member(t, class, "Amina", "active")
	f.session(t, class, "planned", f.now.Add(time.Hour))
	f.submit(t, class, f.assignment(t, class, "Devoir", f.now.Add(24*time.Hour), "open"), m)

	statements := func() int64 {
		before := f.counter.Count()
		if rec := authztest.Request(f.h, "GET", "/app/classes/summary", "", f.world.ProfA); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return f.counter.Count() - before
	}
	few := statements()

	// 40 classes of 300 members each (12 000 memberships), 10 assignments with
	// a submission from each member, 30 sessions per class; another
	// professor's 40 such classes in the same org.
	for _, x := range []struct {
		owner  uuid.UUID
		prefix string
	}{{prof, "BGAA"}, {f.world.B.Professor.ID, "BGBB"}} {
		crs := db.NewID()
		f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'Gros cours', 'fr')`, crs, x.owner)
		f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code)
			SELECT gen_random_uuid(), $1, $2, $3, $4, 'Grande ' || g, $5 || translate(lpad(g::text, 4, '0'), '01', 'XY') FROM generate_series(1, 40) g`,
			a, crs, f.sem, x.owner, x.prefix)
		f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name)
			SELECT gen_random_uuid(), 'student', $1, $2 || g || '@big.test', 'Big ' || g FROM generate_series(1, 300) g`, a, x.prefix)
		f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status)
			SELECT gen_random_uuid(), $1, c.id, acc.id, 'active' FROM classes c, accounts acc
			WHERE c.course_id = $2 AND acc.email LIKE $3 || '%@big.test'`, a, crs, x.prefix)
		f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at)
			SELECT gen_random_uuid(), $1, c.id, 'manual', 'Devoir ' || g, 20, now() + interval '30 days' FROM classes c, generate_series(1, 10) g WHERE c.course_id = $2`, a, crs)
		f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state)
			SELECT a.id, a.org_id, a.class_id, 'open' FROM assessments a JOIN classes c ON c.id = a.class_id WHERE c.course_id = $1`, crs)
		f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev)
			SELECT gen_random_uuid(), $1, a.class_id, a.id, m.id, 1 FROM classes c JOIN assessments a ON a.class_id = c.id JOIN class_members m ON m.class_id = c.id
			WHERE c.course_id = $2`, a, crs)
		f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, planned_for, ends_at, late_after_minutes, secret, created_by)
			SELECT gen_random_uuid(), $1, c.id, 'planned', now() + make_interval(hours => g * 24), now() + make_interval(hours => g * 24 + 2), 10, decode(repeat('ab', 32), 'hex'), $3
			FROM classes c, generate_series(1, 30) g WHERE c.course_id = $2`, a, crs, x.owner)
	}
	f.exec(t, `ANALYZE`)

	many := statements()
	if many != few {
		t.Errorf("statements: %d with one class, %d with 41", few, many)
	}
	var times []time.Duration
	var s overview.Summary
	for range 7 {
		start := time.Now()
		s = f.summary(t, f.world.ProfA)
		times = append(times, time.Since(start))
	}
	slices.Sort(times)
	if s.Truncated {
		t.Errorf("41 classes reported truncated")
	}
	// Over the cap: 200 classes listed, truncated.
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code)
		SELECT gen_random_uuid(), $1, c.course_id, c.semester_id, c.owner_id, 'Encore ' || g, 'CPCP' || translate(lpad(g::text, 4, '0'), '01', 'XY')
		FROM classes c, generate_series(1, 170) g WHERE c.id = $2`, a, class)
	if big := f.summary(t, f.world.ProfA); !big.Truncated || len(big.Classes) != overview.SummaryMaxClasses || big.KPIs.ActiveClasses != 211 {
		t.Errorf("over the cap: truncated %v, %d classes, %d active", big.Truncated, len(big.Classes), big.KPIs.ActiveClasses)
	}
	if len(s.Classes) != 41 || s.KPIs.Students != 301 || s.KPIs.ToGrade != 40*300*10+1 {
		t.Fatalf("figures: classes %d students %d to grade %d", len(s.Classes), s.KPIs.Students, s.KPIs.ToGrade)
	}
	t.Logf("GET /app/classes/summary, 41 classes, 12 001 members, 120 001 submissions, 1 201 sessions (and as much for another professor), %d statements: median %v, min %v, max %v",
		many, times[len(times)/2], times[0], times[len(times)-1])
	if times[len(times)/2] > 2*time.Second {
		t.Errorf("median %v over 2 s", times[len(times)/2])
	}

	// The plans: every per-class read goes through the class's own keys, with
	// sequential scans disabled (a table-wide read would still show as a Seq Scan).
	tr := &sqlTrace{}
	cfg := f.api.Config()
	cfg.ConnConfig.Tracer = tr
	traced, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer traced.Close()
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, f.authn)
	overview.New(traced).WithClock(func() time.Time { return f.now }).Routes(reg)
	if rec := authztest.Request(mux, "GET", "/app/classes/summary", "", f.world.ProfA); rec.Code != 200 {
		t.Fatalf("%d", rec.Code)
	}
	explained := 0
	for _, x := range tr.sqls {
		sql := x[0].(string)
		if !strings.Contains(sql, "-- name: ClassesSummary") {
			continue
		}
		args, _ := x[1].([]any)
		tx, err := f.owner.Begin(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(context.Background(), `SET LOCAL enable_seqscan = off`); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(context.Background(), "EXPLAIN (ANALYZE, BUFFERS) "+sql, args...)
		if err != nil {
			t.Fatalf("explain: %v\n%s", err, sql)
		}
		var plan []string
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, line)
		}
		rows.Close()
		_ = tx.Rollback(context.Background())
		text := strings.Join(plan, "\n")
		for _, table := range []string{"class_members", "assignment_submissions", "attempts", "attendance_sessions", "assessments", "grades", "grade_overrides", "classes"} {
			if strings.Contains(text, "Seq Scan on "+table+" ") {
				t.Errorf("a table-wide read of %s:\n%s", table, text)
			}
		}
		t.Logf("plan (%s): %s", firstLine(sql), plan[len(plan)-1])
		explained++
	}
	if explained != 4 {
		t.Errorf("explained %d statements, want 4", explained)
	}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}
