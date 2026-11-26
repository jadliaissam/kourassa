package students_test

// The plan test runs the real queries of the students list (read from
// internal/db/queries, parameters numbered in order of appearance) as the
// application role with the request's app.* settings (db.InTx with the
// professor's scope: row-level security applies), under custom and generic
// plans, on tables where other classes and another org hold most of the rows.
// Running as the table owner would prove nothing.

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

type pa struct {
	typ, val string
	null     bool
}

var paramRe = regexp.MustCompile(`sqlc\.narg\((\w+)\)|sqlc\.arg\((\w+)\)|@(\w+)`)

func realQuery(t *testing.T, name string) (string, []string) {
	t.Helper()
	var body []string
	for _, file := range []string{"students_roster.sql", "participation.sql", "roster.sql", "student_profile.sql"} {
		b, err := os.ReadFile("../db/queries/" + file)
		if err != nil {
			t.Fatal(err)
		}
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
		if len(body) > 0 {
			break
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

func uuidArr(ids ...uuid.UUID) pa {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	return pa{typ: "uuid[]", val: "{" + strings.Join(s, ",") + "}"}
}

func u(id uuid.UUID) pa { return pa{typ: "uuid", val: id.String()} }

var execRe = regexp.MustCompile(`Execution Time: ([0-9.]+) ms`)

type planRun struct {
	text string
	d    time.Duration
}

// explain runs EXPLAIN ANALYZE of the named real query as the application
// role, in a transaction rolled back (the writes leave nothing).
func (f *fixture) explain(t *testing.T, scope db.Scope, mode, name string, args map[string]pa) planRun {
	t.Helper()
	ctx := context.Background()
	sql, names := realQuery(t, name)
	lits := make([]string, len(names))
	for i, n := range names {
		p, ok := args[n]
		if !ok {
			t.Fatalf("%s: no argument %s", name, n)
		}
		lits[i] = lit(p)
	}
	stmt := "real_q_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	var out strings.Builder
	errRollback := fmt.Errorf("rollback")
	err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
		setting := "SET LOCAL plan_cache_mode = " + strings.TrimSuffix(mode, "+noseq")
		if strings.HasSuffix(mode, "+noseq") {
			setting = "SET LOCAL enable_seqscan = off; " + setting
		}
		for _, sx := range []string{setting, "PREPARE " + stmt + " AS " + sql} {
			if _, err := tx.Exec(ctx, sx); err != nil {
				return fmt.Errorf("%s: %s: %w", name, sx[:20], err)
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
		t.Fatalf("%s: %v", name, err)
	}
	var d time.Duration
	if m := execRe.FindStringSubmatch(out.String()); m != nil {
		ms, _ := strconv.ParseFloat(m[1], 64)
		d = time.Duration(ms * float64(time.Millisecond))
	}
	return planRun{out.String(), d}
}

var (
	scanRe    = regexp.MustCompile(`(?:Scan|Scan Backward) (?:using \S+ )?on (\w+)`)
	actualRe  = regexp.MustCompile(`actual rows=(\d+) loops=(\d+)`)
	removedRe = regexp.MustCompile(`Rows Removed by (?:Filter|Index Recheck): (\d+)`)
)

// rowsRead is the rows a plan reads from table: for each scan node of it,
// (rows returned + rows removed by its filter) times its loops.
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

// noise fills a class with n active members, sessions closed sessions and a
// record of each member in each, marks, memberships, and roster entries.
func (f *fixture) noise(t *testing.T, org, class, owner uuid.UUID, tag string, n, sessions int) {
	t.Helper()
	f.exec(t, fmt.Sprintf(`INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, '%s-' || g || '@noise.test', '%s ' || g FROM generate_series(1, $2::int) g`, tag, tag), org, n)
	f.exec(t, fmt.Sprintf(`INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE '%s %%'`, tag), org, class)
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		SELECT gen_random_uuid(), $1, $2, 'closed', now() - make_interval(hours => 48 * g), now() - make_interval(hours => 48 * g - 2), 10, decode(repeat('ab', 32), 'hex'), $3, now() - make_interval(hours => 48 * g - 2)
		FROM generate_series(1, $4::int) g`, org, class, owner, sessions)
	f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source)
		SELECT s.id, m.id, m.class_id, m.org_id, (ARRAY['present','present','present','late','absent','excused'])[1 + ((hashtext(s.id::text || m.id::text) & 2147483647) % 6)], 'manual'
		FROM attendance_sessions s JOIN class_members m ON m.class_id = s.class_id WHERE s.class_id = $2 AND m.status = 'active' AND $1::uuid IS NOT NULL`, org, class)
	f.exec(t, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by)
		SELECT gen_random_uuid(), $1, $2, m.id, 1, $3 FROM class_members m, generate_series(1, 3) WHERE m.class_id = $2`, org, class, owner)
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) SELECT gen_random_uuid(), $1, $2, 'td', 'G' || g FROM generate_series(1, 8) g`, org, class)
	f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind)
		SELECT m.id, (SELECT id FROM class_groups WHERE class_id = $2 ORDER BY name LIMIT 1 OFFSET ((hashtext(m.id::text) & 2147483647) % 8)), $2, $1, 'td' FROM class_members m WHERE m.class_id = $2`, org, class)
	f.exec(t, `INSERT INTO roster_entries (id, org_id, class_id, institutional_id, name, claimed_by)
		SELECT gen_random_uuid(), $1, $2, 'I' || row_number() OVER (), 'Entry', CASE WHEN random() < 0.8 THEN id END FROM class_members WHERE class_id = $2`, org, class)
	// Invitations (UX4-T03s): a twentieth of them in the last day, the rest older.
	f.exec(t, `INSERT INTO roster_invites (entry_id, org_id, class_id, import_id, sent_by, created_at)
		SELECT id, org_id, class_id, gen_random_uuid(), $3, CASE WHEN random() < 0.05 THEN now() - interval '1 hour' ELSE now() - interval '3 days' END
		FROM roster_entries WHERE class_id = $2 AND org_id = $1`, org, class, owner)
}

// noiseProfile adds what the student profile reads to a class that has its
// members: ten normal labs and five assignments with submissions of half the
// members, five closed quizzes with an attempt of half, the class channel with
// five messages per member, and a reminder per member (a twentieth of them in
// the last day).
func (f *fixture) noiseProfile(t *testing.T, org, class, owner uuid.UUID) {
	t.Helper()
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) SELECT gen_random_uuid(), $1, $2, 'normal', 'Lab ' || g, 'open' FROM generate_series(1, 10) g`, org, class)
	f.exec(t, `INSERT INTO lab_exercises (id, org_id, class_id, lab_id, position, title) SELECT gen_random_uuid(), org_id, class_id, id, 0, 'Ex' FROM labs WHERE class_id = $2 AND org_id = $1`, org, class)
	f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev)
		SELECT gen_random_uuid(), e.org_id, e.class_id, e.lab_id, e.id, m.id, 1 FROM lab_exercises e JOIN class_members m ON m.class_id = e.class_id WHERE e.class_id = $2 AND e.org_id = $1 AND random() < 0.5`, org, class)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) SELECT gen_random_uuid(), $1, $2, 'manual', 'Devoir ' || g, 20 FROM generate_series(1, 5) g`, org, class)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) SELECT id, org_id, class_id, 'open' FROM assessments WHERE class_id = $2 AND org_id = $1 AND title LIKE 'Devoir %'`, org, class)
	f.exec(t, `INSERT INTO assignment_submissions (id, org_id, class_id, assessment_id, member_id, rev)
		SELECT gen_random_uuid(), a.org_id, a.class_id, a.id, m.id, 1 FROM assessments a JOIN class_members m ON m.class_id = a.class_id WHERE a.class_id = $2 AND a.org_id = $1 AND a.title LIKE 'Devoir %' AND random() < 0.5`, org, class)
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at) SELECT gen_random_uuid(), $1, $2, 'quiz', 'Quiz ' || g, 'closed', now() - interval '10 days', now() - interval '9 days' FROM generate_series(1, 5) g`, org, class)
	f.exec(t, `INSERT INTO attempts (id, org_id, class_id, assessment_id, member_id, attempt_no, started_at, deadline_at, state, submitted_at, score)
		SELECT gen_random_uuid(), a.org_id, a.class_id, a.id, m.id, 1, now() - interval '10 days', now() - interval '9 days', 'submitted', now() - interval '10 days', 5
		FROM assessments a JOIN class_members m ON m.class_id = a.class_id WHERE a.class_id = $2 AND a.org_id = $1 AND a.kind = 'quiz' AND random() < 0.5`, org, class)
	f.exec(t, `INSERT INTO chat_channels (id, org_id, class_id, kind) VALUES (gen_random_uuid(), $1, $2, 'class')`, org, class)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at)
		SELECT gen_random_uuid(), m.org_id, m.class_id, ch.id, m.account_id, gen_random_uuid()::text, 'salut', now() - make_interval(hours => g)
		FROM class_members m JOIN chat_channels ch ON ch.class_id = m.class_id AND ch.kind = 'class', generate_series(1, 5) g WHERE m.class_id = $2 AND m.org_id = $1`, org, class)
	f.exec(t, `INSERT INTO student_reminders (id, org_id, class_id, member_id, sent_by, sent_at)
		SELECT gen_random_uuid(), org_id, class_id, id, $3, CASE WHEN random() < 0.05 THEN now() - interval '1 hour' ELSE now() - interval '3 days' END FROM class_members WHERE class_id = $2 AND org_id = $1`, org, class, owner)
}

// TestStudentsPlans: the class under test holds 300 members and 8 100 attendance
// records; thirty other classes of the org and a class of another org hold fifty
// times more. Every real query of the list and of the bulk actions, as the
// application role under RLS with custom and generic plans, uses its index,
// scans no big table and reads a bounded number of rows.
func TestStudentsPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	f := newFixture(t)
	orgA, orgB := f.world.A.Org.ID, f.world.B.Org.ID
	profA, profB := f.world.A.Professor.ID, f.world.B.Professor.ID
	class := f.class(t)
	f.noise(t, orgA, class, profA, "Cible", 300, 27)
	f.noiseProfile(t, orgA, class, profA)
	for i := range 30 {
		other := f.class(t)
		f.noise(t, orgA, other, profA, fmt.Sprintf("Autre%d", i), 300, 27)
		if i < 10 {
			f.noiseProfile(t, orgA, other, profA)
		}
	}
	// Another org.
	y, s := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO academic_years (id, org_id, label, starts_on, ends_on) VALUES ($1, $2, 'B', '2025-09-01', '2026-06-30')`, y, orgB)
	f.exec(t, `INSERT INTO semesters (id, org_id, year_id, label, starts_on, ends_on) VALUES ($1, $2, $3, 'S1', '2025-09-01', '2026-01-31')`, s, orgB, y)
	f.sem = s
	classB := f.classOf(t, orgB, profB)
	f.noise(t, orgB, classB, profB, "OrgB", 300, 27)
	f.noiseProfile(t, orgB, classB, profB)
	for _, tbl := range []string{"class_members", "accounts", "attendance_sessions", "attendance_records", "participation_marks", "class_groups", "member_groups", "roster_entries", "roster_invites", "labs", "lab_exercises", "lab_submissions", "assessments", "assignments", "assignment_submissions", "attempts", "chat_channels", "chat_messages", "student_reminders"} {
		f.exec(t, `ANALYZE `+tbl)
	}
	// A vacuumed table: the visibility map lets the index-only read skip the heap.
	f.exec(t, `VACUUM attendance_records`)
	var members []uuid.UUID
	rows, err := f.owner.Query(context.Background(), `SELECT id FROM class_members WHERE class_id = $1 ORDER BY id LIMIT 200`, class)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		members = append(members, id)
	}
	rows.Close()
	t.Logf("class records: %d", f.count(t, `SELECT count(*) FROM attendance_records WHERE class_id = $1`, class))

	// The student profile's member, her account and the class channel.
	var account, channel uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT account_id FROM class_members WHERE id = $1`, members[0]).Scan(&account); err != nil {
		t.Fatal(err)
	}
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM chat_channels WHERE class_id = $1 AND kind = 'class'`, class).Scan(&channel); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `VACUUM chat_messages`)
	scope := db.Scope{OrgID: orgA, AccountID: profA, Role: db.RoleProfessor}
	ro := scope
	ro.ReadOnly = true
	org, cl := u(orgA), u(class)
	null := func(typ string) pa { return pa{typ: typ, null: true} }
	// class_groups holds a few groups per class (8 here, 256 rows in all): the
	// planner reads a table of two pages whole in a generic plan, so it is
	// checked with sequential scans off, below.
	big := []string{"class_members", "attendance_records", "attendance_sessions", "participation_marks", "member_groups", "roster_entries", "accounts", "lab_submissions", "assignment_submissions", "attempts", "chat_messages", "student_reminders"}
	type tc struct {
		name    string
		sc      db.Scope
		args    map[string]pa
		index   []string
		max     map[string]int // rows read per table
		comment string
	}
	cases := []tc{
		{"StudentsRosterMembers", ro, map[string]pa{"now": {typ: "timestamptz", val: time.Now().Format(time.RFC3339)}, "org_id": org, "class_id": cl},
			[]string{"class_members_class_id_account_id_key"}, map[string]int{"class_members": 320, "accounts": 320}, "the class's members by their (class, account) key"},
		{"StudentsRosterGroups", ro, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"member_groups_group_idx"}, map[string]int{"member_groups": 320}, "the class's groups, then their memberships by group"},
		{"StudentsRosterAttendance", ro, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"attendance_records_class_idx"}, map[string]int{"attendance_sessions": 60, "attendance_records": 8200}, "the class's closed sessions, their records by an index-only scan"},
		{"StudentsRosterClaims", ro, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"roster_entries_class_idx"}, map[string]int{"roster_entries": 320}, "the class's official-list entries (migration 00126)"},
		{"StudentsPendingCount", ro, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"class_members_pending_idx"}, map[string]int{"class_members": 10}, "the pending requests' partial index"},
		{"ParticipationTotals", ro, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"participation_marks_class_idx"}, map[string]int{"participation_marks": 950}, "the class's marks"},
		{"StudentsBulkTargets", scope, map[string]pa{"org_id": org, "class_id": cl, "ids": uuidArr(members...)},
			[]string{"class_members_pkey|class_members_id_class_id_org_id_key"}, map[string]int{"class_members": 210}, "the selection by primary key"},
		{"SetChatMuteMany", scope, map[string]pa{"keep_at": {typ: "boolean", val: "false"}, "muted_at": null("timestamptz"), "muted_until": null("timestamptz"), "org_id": org, "class_id": cl, "ids": uuidArr(members...)},
			[]string{"class_members_pkey|class_members_id_class_id_org_id_key"}, map[string]int{"class_members": 210}, "the selection by primary key"},
		{"StudentsRemoveMembers", scope, map[string]pa{"org_id": org, "class_id": cl, "ids": uuidArr(members...)},
			[]string{"class_members_pkey|class_members_id_class_id_org_id_key"}, map[string]int{"class_members": 210}, "the selection by primary key"},
		{"StudentsDeleteMemberGroups", scope, map[string]pa{"org_id": org, "class_id": cl, "ids": uuidArr(members...)},
			[]string{"member_groups_pkey"}, map[string]int{"member_groups": 210}, "the selection by the (member, kind) key"},
		{"StudentsReleaseRosterClaims", scope, map[string]pa{"org_id": org, "class_id": cl, "ids": uuidArr(members...)},
			[]string{"roster_entries_claim_uniq|roster_entries_class_idx"}, map[string]int{"roster_entries": 320}, "the class's entries (or the claims' partial index)"},
		// The import v2 (UX4-T03s): the class's entries with their claiming member, and the removal of the absent ones.
		{"ListRosterKeys", scope, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"roster_entries_class_idx", "class_members_class_id_account_id_key|class_members_pkey"}, map[string]int{"roster_entries": 320, "class_members": 320}, "the class's entries and members by their class index"},
		{"ListUnclaimedMembers", scope, map[string]pa{"org_id": org, "class_id": cl},
			[]string{"class_members_class_id_account_id_key|class_members_pkey"}, map[string]int{"class_members": 320, "accounts": 320}, "the class's members by their class index, accounts by key"},
		{"CountRosterInvitesSince", scope, map[string]pa{"org_id": org, "sent_by": u(profA), "since": {typ: "timestamptz", val: time.Now().Add(-24 * time.Hour).Format(time.RFC3339)}},
			[]string{"roster_invites_sender_idx"}, map[string]int{"roster_invites": 700}, "the professor's last day through (sent_by, created_at)"},
		// The student profile (UX4-T05s).
		{"StudentProfileMember", ro, map[string]pa{"now": {typ: "timestamptz", val: time.Now().Format(time.RFC3339)}, "member_id": u(members[0]), "class_id": cl, "org_id": org},
			[]string{"class_members_pkey|class_members_id_class_id_org_id_key"}, map[string]int{"class_members": 3, "accounts": 3, "roster_entries": 320}, "the member by primary key"},
		{"StudentProfileProgress", ro, map[string]pa{"class_id": cl, "org_id": org, "member_id": u(members[0])},
			[]string{"attempts_assessment_id_member_id_attempt_no_key"},
			map[string]int{"lab_submissions": 300, "assignment_submissions": 60, "attempts": 100}, "the member's records by key (the class's works: checked with sequential scans off, below)"},
		{"StudentProfileActivity", ro, map[string]pa{"member_id": u(members[0]), "account_id": u(account), "class_id": cl, "org_id": org, "owner_id": u(profA), "only_active": {typ: "boolean", val: "false"}, "lim": {typ: "integer", val: "12"}},
			[]string{"attendance_records_member_idx|attendance_records_pkey", "chat_messages_author_idx"}, map[string]int{"attendance_records": 90, "chat_messages": 60, "lab_submissions": 300, "attempts": 100, "assignment_submissions": 60}, "the member's records by their keys, the newest of each branch"},
		{"StudentProfileActivity", ro, map[string]pa{"member_id": u(members[0]), "account_id": u(account), "class_id": cl, "org_id": org, "owner_id": u(profA), "only_active": {typ: "boolean", val: "true"}, "lim": {typ: "integer", val: "1"}},
			[]string{"attendance_records_member_idx|attendance_records_pkey", "chat_messages_author_idx"}, map[string]int{"attendance_records": 90, "chat_messages": 60, "lab_submissions": 300, "attempts": 100, "assignment_submissions": 60}, "the last activity"},
		{"StudentProfileClassChannel", ro, map[string]pa{"class_id": cl, "org_id": org},
			nil, map[string]int{"chat_channels": 20}, "the class channel (a small table here: checked with sequential scans off, below)"},
		{"StudentProfileLastMessage", ro, map[string]pa{"account_id": u(account), "channel_id": u(channel), "org_id": org},
			[]string{"chat_messages_author_idx|chat_messages_sender_channel_idx"}, map[string]int{"chat_messages": 60}, "the student's messages in the channel"},
		{"StudentReminderLast", ro, map[string]pa{"member_id": u(members[0]), "class_id": cl, "org_id": org},
			[]string{"student_reminders_member_idx"}, map[string]int{"student_reminders": 3}, "the student's last reminder"},
		{"StudentReminderCountSince", ro, map[string]pa{"sent_by": u(profA), "org_id": org, "since": {typ: "timestamptz", val: time.Now().Add(-24 * time.Hour).Format(time.RFC3339)}},
			[]string{"student_reminders_sender_idx"}, map[string]int{"student_reminders": 700}, "the professor's last day through (sent_by, sent_at)"},
		{"RemoveRosterEntries", scope, map[string]pa{"org_id": org, "class_id": cl, "import_id": null("uuid"), "ids": uuidArr(members...)},
			[]string{"roster_entries_pkey|roster_entries_class_idx"}, map[string]int{"roster_entries": 320}, "the selection by primary key (or the class index)"},
	}
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		for _, c := range cases {
			p := f.explain(t, c.sc, mode, c.name, c.args)
			var got []string
			for tbl, max := range c.max {
				n := rowsRead(p.text, tbl)
				got = append(got, fmt.Sprintf("%s %d", tbl, n))
				if n > max {
					t.Errorf("%s %s: %d rows read from %s, over %d:\n%s", mode, c.name, n, tbl, max, p.text)
				}
			}
			t.Logf("%s %s: %v, %v (%s)", mode, c.name, p.d, got, c.comment)
			for _, i := range c.index {
				found := false
				for _, alt := range strings.Split(i, "|") {
					found = found || strings.Contains(p.text, alt)
				}
				if !found {
					t.Errorf("%s %s: no %s in the plan:\n%s", mode, c.name, i, p.text)
				}
			}
			if c.name == "StudentsRosterAttendance" {
				// Index only, with few heap fetches on the vacuumed table.
				if !strings.Contains(p.text, "Index Only Scan using attendance_records_class_idx") {
					t.Errorf("%s %s: not an index-only scan:\n%s", mode, c.name, p.text)
				}
				m := regexp.MustCompile(`Heap Fetches: (\d+)`).FindStringSubmatch(p.text)
				if m == nil {
					t.Errorf("%s %s: no heap fetches in the plan:\n%s", mode, c.name, p.text)
				} else {
					t.Logf("%s %s: heap fetches %s", mode, c.name, m[1])
					if n, _ := strconv.Atoi(m[1]); n > 400 {
						t.Errorf("%s %s: %d heap fetches:\n%s", mode, c.name, n, p.text)
					}
				}
			}
			for _, tbl := range big {
				if strings.Contains(p.text, "Seq Scan on "+tbl) {
					t.Errorf("%s %s: a scan of %s:\n%s", mode, c.name, tbl, p.text)
				}
			}
			if p.d > time.Second {
				t.Errorf("%s %s: %v over the ceiling", mode, c.name, p.d)
			}
		}
	}
	// The class's groups through their unique (class, kind, name) index.
	p := f.explain(t, ro, "force_generic_plan+noseq", "StudentsRosterGroups", map[string]pa{"org_id": org, "class_id": cl})
	if n := rowsRead(p.text, "class_groups"); n > 20 || !strings.Contains(p.text, "class_groups_class_id_kind_name_key") {
		t.Errorf("class groups with sequential scans off: %d rows:\n%s", n, p.text)
	}
	// The class's labs and assessments are small tables here (a hundred rows):
	// with sequential scans off the progress counts and the activity start from
	// the class's indexes and read only the class's own rows.
	for _, name := range []string{"StudentProfileProgress", "StudentProfileActivity", "StudentProfileClassChannel"} {
		args := map[string]pa{"class_id": cl, "org_id": org, "owner_id": u(profA), "channel_id": u(channel), "member_id": u(members[0]), "account_id": u(account), "only_active": {typ: "boolean", val: "false"}, "lim": {typ: "integer", val: "12"}}
		p := f.explain(t, ro, "force_generic_plan+noseq", name, args)
		want := map[string]string{"assessments": "assessments_class_idx", "labs": "labs_class_idx"}
		if name == "StudentProfileClassChannel" {
			want = map[string]string{"chat_channels": "chat_channels_class_key"}
		}
		for tbl, idx := range want {
			if n := rowsRead(p.text, tbl); n > 40 || !strings.Contains(p.text, idx) {
				t.Errorf("%s with sequential scans off: %d rows read from %s, no %s:\n%s", name, n, tbl, idx, p.text)
			}
		}
	}
	// End to end through the service.
	best := time.Hour
	for range 3 {
		t0 := time.Now()
		if l := f.list(t, class, "?limit=50&sort=attendance"); l.Total != 300 {
			t.Fatalf("total %d", l.Total)
		}
		if d := time.Since(t0); d < best {
			best = d
		}
	}
	t.Logf("end to end at 300 members: %v", best)
	if best > 2*time.Second {
		t.Errorf("end to end %v", best)
	}
}
