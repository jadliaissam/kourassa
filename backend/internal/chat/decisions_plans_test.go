package chat_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

// bulkReports reports every every-th message of channel as reporter, the
// authors taking the reports in turn (a quarter go to heavy), 70% handled with a decision.
func (f fixture) bulkReports(t *testing.T, ch, reporter, handler, heavy uuid.UUID, authors []uuid.UUID, every int) {
	t.Helper()
	f.exec(t, `INSERT INTO chat_reports (id, org_id, class_id, message_id, reporter_id, author_id, kind, reason, created_at, handled_at, handled_by, decision, warned, mute_until)
		SELECT m.id, m.org_id, m.class_id, m.id, $2::uuid, CASE WHEN (m.rn / $4::int) % 4 = 0 THEN $5::uuid ELSE ($6::uuid[])[1 + (m.rn / $4::int) % cardinality($6::uuid[])] END, (ARRAY['spam','cheating','other'])[1 + m.rn % 3], 'note',
		       m.created_at, CASE WHEN m.rn % 10 < 7 THEN m.created_at + interval '1 hour' END, CASE WHEN m.rn % 10 < 7 THEN $3::uuid END,
		       CASE WHEN m.rn % 10 < 7 THEN (ARRAY['dismiss','delete','mute','warn'])[1 + m.rn % 4] END, m.rn % 10 < 7 AND m.rn % 4 = 3, NULL
		FROM (SELECT x.id, x.org_id, x.class_id, x.sender_id, x.created_at, row_number() OVER (ORDER BY x.id)::int AS rn FROM chat_messages x WHERE x.channel_id = $1) m
		WHERE m.rn % $4::int = 0`, ch, reporter, handler, every, heavy, authors)
}

// TestChatModerationPlans (UX3-T04s): every real query of the moderation
// reads, run as kourassa_app under RLS with the request's app.* settings
// (custom and generic plans), on a class with 100 000 messages and 6 666
// reports, beside other classes and another org holding 4 times as many,
// uses its index, never scans the big tables and reads a bounded number of
// rows. The ceilings in wall-clock are generous; the rows read are the bound.
func TestChatModerationPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	f := newFixture(t)
	ctx := context.Background()
	big := f.cohort(t)
	orgA, orgB := f.w.A.Org.ID, f.w.B.Org.ID
	profA, profB := f.w.A.Professor.ID, f.w.B.Professor.ID
	otherCh := f.turn(t, big.other, true)
	classB := f.classIn(t, orgB, profB, "B")
	if rec := f.do("PUT", "/app/classes/"+classB.String()+"/chat-settings", `{"class_enabled":true}`, f.w.ProfB); rec.Code != 200 {
		t.Fatalf("org B chat: %d %s", rec.Code, rec.Body)
	}
	var chB uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM chat_channels WHERE class_id = $1`, classB).Scan(&chB); err != nil {
		t.Fatal(err)
	}
	f.bulk(t, orgA, big.other, otherCh, [2]uuid.UUID{big.amal, big.badr}, 100000)
	f.bulk(t, orgB, classB, chB, [2]uuid.UUID{profB, profB}, 100000)
	f.bulk(t, orgA, big.class, big.channel, [2]uuid.UUID{big.amal, big.badr}, 100000)
	// 6 666 reports in the class (every 15th message), 25 000 in each other class.
	// 200 other authors of the class, one heavy author (a quarter of the reports).
	authors := make([]uuid.UUID, 200)
	for i := range authors {
		authors[i], _ = nt.Student(t, f.owner, orgA, big.class, "active", "active")
	}
	f.bulkReports(t, big.channel, big.amal, profA, big.badr, authors, 15)
	f.bulkReports(t, otherCh, big.badr, profA, big.amal, authors[:50], 4)
	f.bulkReports(t, chB, profB, profB, profB, []uuid.UUID{profB}, 4)
	for _, tbl := range []string{"chat_messages", "chat_reports", "class_members", "accounts", "chat_channels", "classes", "semesters", "orgs"} {
		f.exec(t, `VACUUM (ANALYZE) `+tbl)
	}
	var mid uuid.UUID
	var midAt time.Time
	if err := f.owner.QueryRow(ctx, `SELECT id FROM chat_reports WHERE class_id = $1 ORDER BY id OFFSET 3000 LIMIT 1`, big.class).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	var midDecided uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id, handled_at FROM chat_reports WHERE class_id = $1 AND handled_at IS NOT NULL ORDER BY handled_at DESC, id DESC OFFSET 2000 LIMIT 1`, big.class).Scan(&midDecided, &midAt); err != nil {
		t.Fatal(err)
	}
	var one uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM chat_reports WHERE class_id = $1 AND author_id = $2 AND handled_at IS NOT NULL ORDER BY id DESC LIMIT 1`, big.class, big.badr).Scan(&one); err != nil {
		t.Fatal(err)
	}

	org := pa{typ: "uuid", val: orgA.String()}
	id := func(u uuid.UUID) pa { return pa{typ: "uuid", val: u.String()} }
	prof := db.Scope{OrgID: orgA, AccountID: profA, Role: db.RoleProfessor, ReadOnly: true}
	profWrite := db.Scope{OrgID: orgA, AccountID: profA, Role: db.RoleProfessor}
	const ceiling = time.Second
	// check asserts the indexes, no scan of the big tables, at most maxRows
	// rows read from each table of limits and the generous ceiling.
	check := func(what string, p planRun, limits map[string]int, idx ...string) {
		t.Helper()
		t.Logf("%s: %v, reports %d, messages %d", what, p.d, rowsRead(p.text, "chat_reports"), rowsRead(p.text, "chat_messages"))
		for _, i := range idx {
			if absent, ok := strings.CutPrefix(i, "!"); ok {
				if strings.Contains(p.text, absent) {
					t.Errorf("%s: %s in the plan:\n%s", what, absent, p.text)
				}
			} else if !strings.Contains(p.text, i) {
				t.Errorf("%s: no %s in the plan:\n%s", what, i, p.text)
			}
		}
		for _, tbl := range []string{"chat_messages", "chat_reports"} {
			if strings.Contains(p.text, "Seq Scan on "+tbl) {
				t.Errorf("%s: a scan of %s:\n%s", what, tbl, p.text)
			}
		}
		for tbl, max := range limits {
			if got := rowsRead(p.text, tbl); got > max {
				t.Errorf("%s: %d rows read from %s, over %d:\n%s", what, got, tbl, max, p.text)
			}
		}
		if p.d > ceiling {
			t.Errorf("%s: %v, over the %v ceiling", what, p.d, ceiling)
		}
	}
	since := pa{typ: "timestamptz", val: time.Now().Add(-365 * 24 * time.Hour).Format(time.RFC3339)}
	until := pa{typ: "timestamptz", val: time.Now().Add(24 * time.Hour).Format(time.RFC3339)}
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		// The counts: index-only ranges of the class's own reports.
		check(mode+" counts", f.explainReal(t, prof, mode, "ChatReportCounts", map[string]pa{"class_id": id(big.class), "org_id": org}),
			map[string]int{"chat_reports": 7000}, "chat_reports_open_idx", "chat_reports_handled_idx", "Index Only Scan")
		// The list, first and deep pages, open and handled: the partial
		// indexes in index order, a page of rows.
		for _, q := range []struct{ name, idx string }{{"ListOpenChatReports", "chat_reports_open_idx"}, {"ListHandledChatReports", "chat_reports_handled_idx"}} {
			for page, before := range map[string]string{"first": "ffffffff-ffff-ffff-ffff-ffffffffffff", "deep": mid.String()} {
				check(mode+" "+q.name+" "+page, f.explainReal(t, prof, mode, q.name, map[string]pa{"class_id": id(big.class), "org_id": org,
					"before": {typ: "uuid", val: before}, "lim": {typ: "int", val: "51"}}),
					map[string]int{"chat_reports": 60, "chat_messages": 60}, q.idx, "!Sort Key")
			}
		}
		// One report for the review: primary keys.
		check(mode+" review", f.explainReal(t, prof, mode, "ChatReportReview", map[string]pa{"id": id(one), "class_id": id(big.class), "org_id": org}),
			map[string]int{"chat_reports": 5, "chat_messages": 5}, "chat_reports_pkey")
		check(mode+" for decision", f.explainReal(t, profWrite, mode, "ChatReportForDecision", map[string]pa{"id": id(one), "class_id": id(big.class), "org_id": org}),
			map[string]int{"chat_reports": 5, "chat_messages": 5}, "chat_reports_pkey")
		// The author's history: the author index, a bounded page.
		check(mode+" history", f.explainReal(t, prof, mode, "ChatAuthorHistory", map[string]pa{"author_id": id(big.badr), "class_id": id(big.class), "org_id": org,
			"except_id": id(one), "lim": {typ: "int", val: "20"}}), map[string]int{"chat_reports": 40}, "chat_reports_author_idx")
		// The semester window: primary keys.
		check(mode+" semester", f.explainReal(t, prof, mode, "ChatSemesterWindow", map[string]pa{"id": id(big.class), "org_id": org}), nil)
		// The stats: the author's 50 000 messages capped at 10 000 counted index-only,
		// and her latest 1 000 reports through the author index (a custom plan
		// may read all of the author's reports in the class, 1 666 here, then
		// keep the newest 1 000).
		check(mode+" stats", f.explainReal(t, prof, mode, "ChatAuthorStats", map[string]pa{"author_id": id(big.badr), "channel_id": id(big.channel),
			"class_id": id(big.class), "org_id": org, "since": since, "until": until}),
			map[string]int{"chat_messages": 10100, "chat_reports": 2000}, "chat_messages_author_idx", "chat_reports_author_idx", "Index Only Scan")
		// The recent decisions: the decided index, a page, no sort.
		check(mode+" recent", f.explainReal(t, prof, mode, "ChatRecentDecisions", map[string]pa{"class_id": id(big.class), "org_id": org,
			"lim": {typ: "int", val: "51"}}),
			map[string]int{"chat_reports": 120}, "chat_reports_decided_idx", "!Sort Key")
		check(mode+" recent, deep page", f.explainReal(t, prof, mode, "ChatRecentDecisionsBefore", map[string]pa{"class_id": id(big.class), "org_id": org,
			"before_at": {typ: "timestamptz", val: midAt.Format(time.RFC3339Nano)}, "before_id": id(midDecided), "lim": {typ: "int", val: "51"}}),
			map[string]int{"chat_reports": 120}, "chat_reports_decided_idx", "!Sort Key")
		// The same mute check in the write target (locks the channel) and the
		// class read: the class member by its unique index, the unread counts
		// bounded (100 rows of the channel's index each).
		now := pa{typ: "timestamptz", val: time.Now().Format(time.RFC3339Nano)}
		for who, sc := range map[string]db.Scope{"student": {OrgID: orgA, AccountID: big.amal, Role: db.RoleStudent}, "professor": profWrite} {
			check(mode+" write target "+who, f.explainReal(t, sc, mode, "ChatWriteTarget", map[string]pa{"id": id(big.channel), "org_id": org,
				"account_id": id(sc.AccountID), "now": now}), map[string]int{"chat_messages": 5, "chat_reports": 0})
		}
		for who, acct := range map[string]uuid.UUID{"student": big.amal, "professor": profA} {
			sc := db.Scope{OrgID: orgA, AccountID: acct, Role: db.RoleStudent, ReadOnly: true}
			if acct == profA {
				sc = prof
			}
			check(mode+" class read "+who, f.explainReal(t, sc, mode, "ChatClass", map[string]pa{"id": id(big.class), "org_id": org,
				"account_id": id(acct), "now": now}), map[string]int{"chat_messages": 450, "chat_reports": 0}, "chat_messages_channel_idx")
		}
		// The mute's check rides the channel access query: the class member by
		// its unique index, nothing from the big tables.
		check(mode+" channel access (mute)", f.explainReal(t, prof, mode, "ChatChannel", map[string]pa{"id": id(big.channel), "org_id": org,
			"account_id": id(big.amal), "now": {typ: "timestamptz", val: time.Now().Format(time.RFC3339Nano)}}),
			map[string]int{"chat_messages": 0, "chat_reports": 0})
	}

	// End to end through the service, generous ceilings.
	best := func(path string) time.Duration {
		min := time.Hour
		for i := 0; i < 3; i++ {
			t0 := time.Now()
			rec := f.do("GET", path, "", f.w.ProfA)
			if d := time.Since(t0); d < min {
				min = d
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
			}
		}
		return min
	}
	for name, path := range map[string]string{
		"reports (with counts)": reportsPath(big.class),
		"review":                reviewPath(big.class, one),
		"recent decisions":      decisionsPath(big.class),
	} {
		d := best(path)
		t.Logf("end to end, %s: %v", name, d)
		if d > ceiling {
			t.Errorf("%s: %v, over the %v ceiling", name, d, ceiling)
		}
	}
}
