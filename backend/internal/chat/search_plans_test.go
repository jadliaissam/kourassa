package chat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// The plan test runs the real queries of internal/db/queries/chat_search.sql
// (read from the file, parameters numbered in order of appearance) under
// custom and generic plans, on a table where other classes and another org
// hold most of the rows.

type pa struct {
	typ, val string
	null     bool
}

var paramRe = regexp.MustCompile(`sqlc\.narg\((\w+)\)|@(\w+)`)

// realQuery returns the SQL of the named query of chat_search.sql or chat.sql with
// $1... parameters, and their names in order.
func realQuery(t *testing.T, name string) (string, []string) {
	t.Helper()
	var body []string
	for _, file := range []string{"chat_search.sql", "chat.sql"} {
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
		n := sub[1]
		if n == "" {
			n = sub[2]
		}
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

func uuids(ids ...uuid.UUID) pa {
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = id.String()
	}
	return pa{typ: "uuid[]", val: "{" + strings.Join(s, ",") + "}"}
}

var execRe = regexp.MustCompile(`Execution Time: ([0-9.]+) ms`)

// planRun is the EXPLAIN ANALYZE of a real query: its text and its time.
type planRun struct {
	text string
	d    time.Duration
}

// explainReal runs EXPLAIN ANALYZE of the named real query with args, as the
// application does: as kourassa_app with the request's app.* settings (db.InTx
// with scope: RLS applies), under plan_cache_mode mode (force_custom_plan or
// force_generic_plan).
func (f fixture) explainReal(t *testing.T, scope db.Scope, mode, name string, args map[string]pa) planRun {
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
	err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
		for _, sx := range []string{"SET LOCAL plan_cache_mode = " + mode, "PREPARE " + stmt + " AS " + sql} {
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
		defer rows.Close()
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				return err
			}
			out.WriteString(l + "\n")
		}
		return rows.Err()
	})
	if err != nil {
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
	total, cur := 0, -1
	var loops, rows int
	flush := func() {
		if cur >= 0 {
			total += (rows + cur) * loops
		}
	}
	active := false
	for _, l := range strings.Split(plan, "\n") {
		if m := scanRe.FindStringSubmatch(l); m != nil {
			if active {
				flush()
			}
			active = m[1] == table
			cur = 0
			if am := actualRe.FindStringSubmatch(l); am != nil {
				rows, _ = strconv.Atoi(am[1])
				loops, _ = strconv.Atoi(am[2])
			}
			if !active {
				cur = -1
			}
			continue
		}
		if active {
			if m := removedRe.FindStringSubmatch(l); m != nil {
				n, _ := strconv.Atoi(m[1])
				cur += n
			}
		}
	}
	if active {
		flush()
	}
	return total
}

// bulk inserts n messages into a channel, oldest first with time-ordered ids
// (like the application's), a rare word on every 5000th.
func (f fixture) bulk(t *testing.T, org, class, ch uuid.UUID, senders [2]uuid.UUID, n int) {
	t.Helper()
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at)
		SELECT (lpad(to_hex(ms), 12, '0') || '7' || lpad(to_hex(i % 4096), 3, '0') || '8' || lpad(to_hex((random() * 1e15)::bigint), 15, '0'))::uuid,
		       $1, $2, $3::uuid, CASE WHEN i % 2 = 0 THEN $4::uuid ELSE $5::uuid END, 'v-' || $3::uuid::text || '-' || i,
		       'message numéro ' || i || ' du cours sur ' || (ARRAY['les arbres','les graphes','le tri','la récursivité','les piles','les files'])[1 + i % 6]
		       || CASE WHEN i % 5000 = 0 THEN ' avec fusionrare' ELSE '' END,
		       to_timestamp(ms / 1000.0)
		FROM (SELECT i, (extract(epoch from now()) * 1000)::bigint - (($6::int - i) * 1000) AS ms FROM generate_series(1, $6::int) i) g`,
		org, class, ch, senders[0], senders[1], n)
}

// TestChatSearchPlans: with the class under test holding 100 000 messages and
// other classes and another org holding 300 000 more, every real query of the
// search, run as the application role under RLS with custom and generic
// plans, uses its index, never scans a big table and reads a bounded number
// of rows. Wall-clock ceilings are generous (they catch a plan that scans,
// not a slow machine); the rows read are the real bound.
func TestChatSearchPlans(t *testing.T) {
	if testing.Short() {
		t.Skip("volume")
	}
	f := newFixture(t)
	ctx := context.Background()
	big := f.cohort(t)
	orgA, orgB := f.w.A.Org.ID, f.w.B.Org.ID
	small := f.class(t, "Petite")
	smallAmal, _, smallC := f.student(t, small, "active")
	smallCh := f.turn(t, small, true)
	// Other volume: another class of org A and a class of org B, 150 000 each.
	otherA := big.other
	otherACh := f.turn(t, otherA, true)
	profB := f.w.B.Professor.ID
	classB := f.classIn(t, orgB, profB, "B")
	var chB uuid.UUID
	if rec := f.do("PUT", "/app/classes/"+classB.String()+"/chat-settings", `{"class_enabled":true}`, f.w.ProfB); rec.Code != 200 {
		t.Fatalf("org B chat: %d %s", rec.Code, rec.Body)
	}
	if err := f.owner.QueryRow(ctx, `SELECT id FROM chat_channels WHERE class_id = $1`, classB).Scan(&chB); err != nil {
		t.Fatal(err)
	}
	f.bulk(t, orgA, otherA, otherACh, [2]uuid.UUID{big.amal, big.badr}, 150000)
	f.bulk(t, orgB, classB, chB, [2]uuid.UUID{profB, profB}, 150000)
	f.bulk(t, orgA, big.class, big.channel, [2]uuid.UUID{big.amal, big.badr}, 100000)
	f.bulk(t, orgA, small, smallCh, [2]uuid.UUID{smallAmal, smallAmal}, 1800)
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) SELECT gen_random_uuid(), $1, $2, $3, $4, 'p-' || i, 'prof ' || i FROM generate_series(1, 20) i`,
		orgA, big.class, big.channel, f.w.A.Professor.ID)
	f.exec(t, `INSERT INTO files (id, owner_kind, org_id, owner_id, purpose, object_key, name, mime, size, uploaded_at, ref_count)
		SELECT gen_random_uuid(), 'org', $1, $2, 'chat_attachment', 'plan/' || i, 'document_' || i || CASE WHEN i % 500 = 0 THEN '_fusionrare' ELSE '' END || '.pdf', 'application/pdf', 100, now(), 1
		FROM generate_series(1, 2000) i`, orgA, big.amal)
	f.exec(t, `WITH fs AS (SELECT id, row_number() OVER () AS n FROM files WHERE object_key LIKE 'plan/%'),
	           ms AS (SELECT id, row_number() OVER () AS n FROM chat_messages WHERE channel_id = $1 AND client_id LIKE 'v-%' AND body NOT LIKE '%fusionrare%' LIMIT 2000)
	           UPDATE chat_messages m SET file_id = fs.id FROM fs JOIN ms ON ms.n = fs.n WHERE m.id = ms.id`, big.channel)
	for _, tbl := range []string{"chat_messages", "files", "class_members", "accounts", "chat_channels"} {
		f.exec(t, `ANALYZE `+tbl)
	}

	pattern := func(w string) pa { return pa{typ: "text", val: "%" + w + "%"} }
	win := pa{typ: "int", val: strconv.Itoa(chat.SearchWindow)}
	winPlus := pa{typ: "int", val: strconv.Itoa(chat.SearchWindow + 1)}
	org := pa{typ: "uuid", val: orgA.String()}
	null := func(typ string) pa { return pa{typ: typ, null: true} }
	base := func(word string, ch ...uuid.UUID) map[string]pa {
		return map[string]pa{"channels": uuids(ch...), "q": {typ: "text", val: word}, "org_id": org, "pattern": pattern(word), "win": win, "win_plus_one": winPlus,
			"from_id": null("uuid"), "since": null("timestamptz"), "until": null("timestamptz")}
	}
	prof := db.Scope{OrgID: orgA, AccountID: f.w.A.Professor.ID, Role: db.RoleProfessor, ReadOnly: true}
	student := db.Scope{OrgID: orgA, AccountID: big.amal, Role: db.RoleStudent, ReadOnly: true}
	const ceiling = time.Second
	// check asserts the indexes, no scan of the big tables, at most maxRows rows
	// read from chat_messages and the generous ceiling.
	check := func(what string, p planRun, maxRows int, idx ...string) {
		t.Helper()
		got := rowsRead(p.text, "chat_messages")
		t.Logf("%s: %v, %d rows of chat_messages", what, p.d, got)
		for _, i := range idx {
			if !strings.Contains(p.text, i) {
				t.Errorf("%s: no %s in the plan:\n%s", what, i, p.text)
			}
		}
		for _, tbl := range []string{"chat_messages", "files"} {
			if strings.Contains(p.text, "Seq Scan on "+tbl) {
				t.Errorf("%s: a scan of %s:\n%s", what, tbl, p.text)
			}
		}
		if got > maxRows {
			t.Errorf("%s: %d rows read, over %d:\n%s", what, got, maxRows, p.text)
		}
		if p.d > ceiling {
			t.Errorf("%s: %v, over the %v ceiling", what, p.d, ceiling)
		}
	}
	w := chat.SearchWindow
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		for who, sc := range map[string]db.Scope{"professor": prof, "student": student} {
			p := f.explainReal(t, sc, mode, "ChatSearchMessageWindow", base("cours", big.channel))
			check(mode+" "+who+" window, common word", p, w+50, "chat_messages_channel_idx")
			p = f.explainReal(t, sc, mode, "ChatSearchMessageWindow", base("cours", big.channel, smallCh))
			check(mode+" "+who+" window, two channels", p, 2*w+100, "chat_messages_channel_idx")
		}
		args := base("cours", big.channel)
		args["from_id"] = pa{typ: "uuid", val: big.amal.String()}
		args["since"] = pa{typ: "timestamptz", val: time.Now().Add(-48 * time.Hour).Format(time.RFC3339)}
		check(mode+" window, filtered", f.explainReal(t, prof, mode, "ChatSearchMessageWindow", args), w+50, "chat_messages_channel_idx")
		check(mode+" window, rare word", f.explainReal(t, prof, mode, "ChatSearchMessageWindow", base("fusionrare", big.channel)), w+50, "chat_messages_channel_idx")
		check(mode+" window, small class", f.explainReal(t, prof, mode, "ChatSearchMessageWindow", base("cours", smallCh)), 1800+50, "chat_messages_channel_idx")
		// The files of the big class (2 000 attachments), common and rare.
		check(mode+" files, common", f.explainReal(t, prof, mode, "ChatSearchFileCandidates", base("document", big.channel)), w+50, "chat_messages_channel_file_idx")
		check(mode+" files, rare", f.explainReal(t, prof, mode, "ChatSearchFileCandidates", base("fusionrare", big.channel)), w+50, "chat_messages_channel_file_idx")
		// The shared files list: the keyset index, no sort, a page of rows.
		p := f.explainReal(t, prof, mode, "ChatChannelFiles", map[string]pa{"channel_id": {typ: "uuid", val: big.channel.String()}, "org_id": org,
			"before": null("uuid"), "lim": {typ: "int", val: "51"}})
		check(mode+" shared files", p, 60, "chat_messages_channel_file_idx")
		if strings.Contains(p.text, "Sort") {
			t.Errorf("%s shared files sorts:\n%s", mode, p.text)
		}
		// The people: the class's few members, one index probe per channel.
		people := map[string]pa{"channels": uuids(big.channel), "q": {typ: "text", val: "amal"}, "org_id": org, "class_id": {typ: "uuid", val: big.class.String()},
			"pattern": pattern("amal"), "dm_people": uuids(), "lim": {typ: "int", val: "20"}}
		check(mode+" people", f.explainReal(t, prof, mode, "ChatSearchPeople", people), 50, "chat_messages_sender_channel_idx")
		delete(people, "q")
		delete(people, "lim")
		check(mode+" people count", f.explainReal(t, prof, mode, "ChatSearchPeopleCount", people), 50, "chat_messages_sender_channel_idx")
	}

	// End to end through the service, with generous ceilings and the answers.
	best := func(path string, c *http.Cookie) (chat.SearchResult, time.Duration) {
		var r chat.SearchResult
		min := time.Hour
		for i := 0; i < 3; i++ {
			t0 := time.Now()
			rec := f.do("GET", path, "", c)
			if d := time.Since(t0); d < min {
				min = d
			}
			if rec.Code != 200 {
				t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
			}
			r = decodeSearch(t, rec.Body.Bytes())
		}
		return r, min
	}
	chanOf := func(r chat.SearchResult, id uuid.UUID) chat.SearchChannel {
		for _, c := range r.Channels {
			if c.ID == id {
				return c
			}
		}
		t.Fatalf("channel %v not in %+v", id, r.Channels)
		return chat.SearchChannel{}
	}
	r, d := best(searchPath(big.class, "q=cours&limit=50"), big.amalC)
	t.Logf("end to end, common word, big class: %v", d)
	if d > ceiling || r.Totals.Messages != 1000 || !r.Totals.Capped || len(r.Messages.Hits) != 50 || !r.Messages.More {
		t.Errorf("common word, big class: %v %+v %d", d, r.Totals, len(r.Messages.Hits))
	}
	if c := chanOf(r, big.channel); !c.Partial || c.SearchedFrom == nil || c.Matches != 1000 {
		t.Errorf("big channel coverage: %+v", c)
	}
	r, d = best(searchPath(big.class, "q=fusionrare"), big.amalC)
	t.Logf("end to end, rare word, big class: %v", d)
	// 100 000 messages, every 5 000th has the word: one lies in the newest 2 000.
	if d > ceiling || r.Totals.Messages != 1 || r.Totals.Capped || !chanOf(r, big.channel).Partial {
		t.Errorf("rare word, big class: %v %+v", d, r.Totals)
	}
	r, d = best(searchPath(small, "q=cours&limit=50"), smallC)
	t.Logf("end to end, common word, small class: %v", d)
	if d > ceiling || r.Totals.Messages != 1000 || len(r.Messages.Hits) != 50 || chanOf(r, smallCh).Partial {
		t.Errorf("common word, small class: %v %+v", d, r.Totals)
	}
	r, d = best(searchPath(small, "q=fusionrare"), smallC)
	t.Logf("end to end, rare word, small class: %v", d)
	if d > ceiling || r.Totals.Messages != 0 {
		t.Errorf("rare word, small class: %v %+v", d, r.Totals)
	}
}

func decodeSearch(t *testing.T, b []byte) chat.SearchResult {
	t.Helper()
	var r chat.SearchResult
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}
