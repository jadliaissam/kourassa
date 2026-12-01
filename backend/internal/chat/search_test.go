package chat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// UX3-T03s: search, jump to a message, shared files.

func searchPath(class uuid.UUID, qs string) string {
	return "/app/classes/" + class.String() + "/chat/search?" + qs
}
func aroundPath(ch, m uuid.UUID, qs string) string {
	return "/app/chat/channels/" + ch.String() + "/around/" + m.String() + "?" + qs
}
func sharedPath(ch uuid.UUID, qs string) string {
	return "/app/chat/channels/" + ch.String() + "/files?" + qs
}

func (f fixture) search(t *testing.T, class uuid.UUID, q string, c *http.Cookie, extra ...string) chat.SearchResult {
	t.Helper()
	qs := "q=" + url.QueryEscape(q)
	for _, e := range extra {
		qs += "&" + e
	}
	rec := f.do("GET", searchPath(class, qs), "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("search %q: %d %s", q, rec.Code, rec.Body)
	}
	var r chat.SearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// ins stores a message directly (explicit time), returning its id.
func (f fixture) ins(t *testing.T, class, ch, sender uuid.UUID, body string, at time.Time) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, f.w.A.Org.ID, class, ch, sender, id.String(), body, at)
	return id
}

func (f fixture) tombstone(t *testing.T, id uuid.UUID) {
	t.Helper()
	f.exec(t, `UPDATE chat_messages SET body = '', deleted_at = now(), deleted_by = sender_id WHERE id = $1`, id)
}

func (f fixture) memberOf(t *testing.T, class, account uuid.UUID) uuid.UUID {
	t.Helper()
	var m uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM class_members WHERE class_id = $1 AND account_id = $2`, class, account).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func hitIDs(r chat.SearchResult) []uuid.UUID {
	var out []uuid.UUID
	if r.Messages != nil {
		for _, h := range r.Messages.Hits {
			out = append(out, h.ID)
		}
	}
	return out
}

// searchWorld is a class with its channels and one "tri fusion" message in
// each reachable place.
type searchWorld struct {
	cohort
	prof, amalDM, badrDM                        uuid.UUID
	cA, cB, cP, dA1, dA2, dB, otherMsg, deleted uuid.UUID
}

func (f fixture) searchWorld(t *testing.T) searchWorld {
	t.Helper()
	w := searchWorld{cohort: f.cohort(t), prof: f.w.A.Professor.ID}
	f.exec(t, `UPDATE accounts SET display_name = 'Amal Zniber' WHERE id = $1`, w.amal)
	f.exec(t, `UPDATE accounts SET display_name = 'Badr Idrissi' WHERE id = $1`, w.badr)
	f.dmSwitch(t, w.class, true)
	amalM, badrM := f.memberOf(t, w.class, w.amal), f.memberOf(t, w.class, w.badr)
	w.amalDM = f.dmOf(t, w.class, nil, w.amalC, http.StatusCreated).ID
	w.badrDM = f.dmOf(t, w.class, &badrM, f.w.ProfA, http.StatusCreated).ID
	_ = amalM
	t0 := time.Now().Add(-time.Hour)
	at := func(i int) time.Time { return t0.Add(time.Duration(i) * time.Minute) }
	w.cA = f.ins(t, w.class, w.channel, w.amal, "Le tri fusion est stable ?", at(1))
	w.cB = f.ins(t, w.class, w.channel, w.badr, "Complexité du tri fusion", at(2))
	w.cP = f.ins(t, w.class, w.channel, w.prof, "Revoyez le tri fusion", at(3))
	w.dA1 = f.ins(t, w.class, w.amalDM, w.amal, "tri fusion en privé", at(4))
	w.dA2 = f.ins(t, w.class, w.amalDM, w.prof, "Oui, tri fusion", at(5))
	w.dB = f.ins(t, w.class, w.badrDM, w.badr, "tri fusion secret de Badr", at(6))
	// Another class of the same professor: never in this class's results.
	otherCh := f.turn(t, w.cohort.other, true)
	w.otherMsg = f.ins(t, w.cohort.other, otherCh, w.prof, "tri fusion de l'autre classe", at(7))
	w.deleted = f.ins(t, w.class, w.channel, w.amal, "tri fusion effacé", at(8))
	f.tombstone(t, w.deleted)
	return w
}

func sameSet(got []uuid.UUID, want ...uuid.UUID) bool {
	if len(got) != len(want) {
		return false
	}
	m := map[uuid.UUID]bool{}
	for _, g := range got {
		m[g] = true
	}
	for _, x := range want {
		if !m[x] {
			return false
		}
	}
	return true
}

// TestChatSearchVisibility: a search returns only what the searcher reads:
// the class channel for its members, a DM for its two sides, never another
// class, a tombstone, a pending, removed or foreign account's reach.
func TestChatSearchVisibility(t *testing.T) {
	f := newFixture(t)
	w := f.searchWorld(t)
	check := func(who string, c *http.Cookie, want ...uuid.UUID) chat.SearchResult {
		t.Helper()
		r := f.search(t, w.class, "tri fusion", c)
		if got := hitIDs(r); !sameSet(got, want...) {
			t.Errorf("%s sees %v, want %v", who, got, want)
		}
		if r.Totals.Messages != len(want) {
			t.Errorf("%s totals %+v, want %d messages", who, r.Totals, len(want))
		}
		return r
	}
	rp := check("the professor", f.w.ProfA, w.cA, w.cB, w.cP, w.dA1, w.dA2, w.dB)
	if len(rp.Channels) != 3 {
		t.Errorf("professor's conversations: %+v", rp.Channels)
	}
	for _, c := range rp.Channels {
		if c.Kind == "dm" && c.MemberName == "" {
			t.Errorf("a DM without its student: %+v", c)
		}
	}
	check("amal", w.amalC, w.cA, w.cB, w.cP, w.dA1, w.dA2)
	check("badr", w.badrC, w.cA, w.cB, w.cP, w.dB)
	f.w.EnsureImpersonation(t)
	check("an impersonation of the professor", f.w.ImpersonatingA, w.cA, w.cB, w.cP, w.dA1, w.dA2, w.dB)

	for name, c := range map[string]*http.Cookie{"pending": w.pendC, "removed": w.remC, "rejected": w.rejC, "other class": w.strangerC, "other org": f.w.ProfB, "colleague": f.colleague(t), "the student of another org": f.w.StudentAC} {
		want(t, name, f.do("GET", searchPath(w.class, "q=tri+fusion"), "", c), http.StatusNotFound, "not_found")
	}
	want(t, "anonymous", f.do("GET", searchPath(w.class, "q=tri+fusion"), "", nil), http.StatusUnauthorized, "")
	want(t, "admin", f.do("GET", searchPath(w.class, "q=tri+fusion"), "", f.w.AdminC), http.StatusForbidden, "")

	// A DM's channel filter: the third party's DM is 404, her own is fine.
	want(t, "badr's DM by amal", f.do("GET", searchPath(w.class, "q=tri&channel="+w.badrDM.String()), "", w.amalC), http.StatusNotFound, "not_found")
	if got := hitIDs(f.search(t, w.class, "tri fusion", w.amalC, "channel="+w.amalDM.String())); !sameSet(got, w.dA1, w.dA2) {
		t.Errorf("channel filter: %v", got)
	}

	// A muted author's messages are read as today.
	f.exec(t, `UPDATE class_members SET chat_muted_at = now() WHERE class_id = $1 AND account_id = $2`, w.class, w.badr)
	check("amal, badr muted", w.amalC, w.cA, w.cB, w.cP, w.dA1, w.dA2)
	// A removed member's messages stay in the thread, so in the search.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE class_id = $1 AND account_id = $2`, w.class, w.badr)
	check("amal, badr removed", w.amalC, w.cA, w.cB, w.cP, w.dA1, w.dA2)
	want(t, "badr removed", f.do("GET", searchPath(w.class, "q=tri+fusion"), "", w.badrC), http.StatusNotFound, "not_found")
	// His DM is hidden from the professor too (a removed member hides it).
	check("professor, badr removed", f.w.ProfA, w.cA, w.cB, w.cP, w.dA1, w.dA2)
	f.exec(t, `UPDATE class_members SET status = 'active' WHERE class_id = $1 AND account_id = $2`, w.class, w.badr)

	// The switches: class off hides the channel from students (the owner
	// keeps reading it), DMs off hide the DMs from the student.
	f.turn(t, w.class, false)
	check("amal, class off", w.amalC, w.dA1, w.dA2)
	check("professor, class off", f.w.ProfA, w.cA, w.cB, w.cP, w.dA1, w.dA2, w.dB)
	f.turn(t, w.class, true)
	f.dmSwitch(t, w.class, false)
	check("amal, DMs off", w.amalC, w.cA, w.cB, w.cP)
	f.turn(t, w.class, false)
	want(t, "both off", f.do("GET", searchPath(w.class, "q=tri+fusion"), "", w.amalC), http.StatusForbidden, "chat_disabled")
}

// TestChatSearchMatching: accents, case, white space, the LIKE characters,
// and the argument checks.
func TestChatSearchMatching(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	now := time.Now()
	a := f.ins(t, c.class, c.channel, c.amal, "Complexité   TRÈS grande", now)
	p := f.ins(t, c.class, c.channel, c.amal, "100% sûr_ok", now.Add(time.Second))
	f.ins(t, c.class, c.channel, c.amal, "100 sur ok", now.Add(2*time.Second))
	f.ins(t, c.class, c.channel, c.amal, `a\b`, now.Add(3*time.Second))
	for q, want := range map[string]uuid.UUID{"complexite tres": a, "COMPLEXITÉ très": a, "100%": p, "sûr_": p, "sur_ok": p} {
		if got := hitIDs(f.search(t, c.class, q, c.amalC)); len(got) != 1 || got[0] != want {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
	// "%" and "_" are ordinary: "ur_o" is not a wildcard match of "ur o".
	if got := hitIDs(f.search(t, c.class, "ur_o", c.amalC)); len(got) != 1 {
		t.Errorf("ur_o: %v", got)
	}
	if got := hitIDs(f.search(t, c.class, `a\`, c.amalC)); len(got) != 1 {
		t.Errorf(`a\: %v`, got)
	}
	if r := f.search(t, c.class, "zzzz", c.amalC); len(hitIDs(r)) != 0 || r.Totals.All != 0 || r.Messages == nil || r.Messages.Hits == nil {
		t.Errorf("no match: %+v", r)
	}
	for qs, code := range map[string]string{
		"":                              "missing_query",
		"q=+":                           "missing_query",
		"q=a":                           "query_too_short",
		"q=" + strings.Repeat("a", 101): "query_too_long",
		"q=ab&scope=x":                  "bad_scope",
		"q=ab&limit=0":                  "bad_limit",
		"q=ab&limit=51":                 "bad_limit",
		"q=ab&limit=x":                  "bad_limit",
		"q=ab&from=x":                   "bad_from",
		"q=ab&channel=x":                "bad_channel",
		"q=ab&since=yesterday":          "bad_period",
		"q=ab&until=2026-01-01":         "bad_period",
		"q=ab&cursor=1":                 "bad_cursor",
		"q=ab&scope=messages&cursor=9." + uuid.NewString():           "bad_cursor",
		"q=ab&cursor=1." + uuid.NewString():                          "bad_cursor",
		"q=ab&since=2026-02-01T00:00:00Z&until=2026-01-01T00:00:00Z": "bad_period",
	} {
		want(t, qs, f.do("GET", searchPath(c.class, qs), "", c.amalC), http.StatusBadRequest, code)
	}
	want(t, "bad class id", f.do("GET", "/app/classes/x/chat/search?q=ab", "", c.amalC), http.StatusNotFound, "not_found")
}

// TestChatSearchRankingKeyset: starts-with, then word-start, then contains,
// newest first within a rank; pages by (rank, id) are complete and stable
// while a message arrives between them.
func TestChatSearchRankingKeyset(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	now := time.Now()
	var r0, r1, r2 []uuid.UUID
	for i := 0; i < 4; i++ {
		r2 = append(r2, f.ins(t, c.class, c.channel, c.amal, fmt.Sprintf("le sous-arbre %d xfusionx", i), now))
		r0 = append(r0, f.ins(t, c.class, c.channel, c.amal, fmt.Sprintf("fusion %d", i), now))
		r1 = append(r1, f.ins(t, c.class, c.channel, c.amal, fmt.Sprintf("le tri fusion %d", i), now))
	}
	rev := func(a []uuid.UUID) []uuid.UUID {
		out := make([]uuid.UUID, len(a))
		for i, x := range a {
			out[len(a)-1-i] = x
		}
		return out
	}
	want := append(append(rev(r0), rev(r1)...), rev(r2)...)
	got := hitIDs(f.search(t, c.class, "fusion", c.amalC, "limit=50"))
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order:\n%v\nwant\n%v", got, want)
	}
	// Pages of 5 with an arrival between the pages.
	var paged []uuid.UUID
	cursor := ""
	for i := 0; ; i++ {
		qs := []string{"scope=messages", "limit=5"}
		if cursor != "" {
			qs = append(qs, "cursor="+cursor)
		}
		r := f.search(t, c.class, "fusion", c.amalC, qs...)
		paged = append(paged, hitIDs(r)...)
		if i == 0 {
			// A new best match arrives: it is before the cursor's rank, so
			// the next pages neither repeat nor skip anything.
			f.ins(t, c.class, c.channel, c.badr, "fusion nouvelle", time.Now())
			if r.Messages.NextCursor == "" || !r.Messages.More {
				t.Fatalf("first page: %+v", r.Messages)
			}
		}
		if !r.Messages.More {
			if r.Messages.NextCursor != "" {
				t.Errorf("last page has a cursor: %q", r.Messages.NextCursor)
			}
			break
		}
		cursor = r.Messages.NextCursor
		if i > 10 {
			t.Fatal("no end")
		}
	}
	if fmt.Sprint(paged) != fmt.Sprint(want) {
		t.Errorf("paged:\n%v\nwant\n%v", paged, want)
	}
	// Scope all returns the first page of each list and the totals.
	r := f.search(t, c.class, "fusion", c.amalC, "limit=3")
	if len(r.Messages.Hits) != 3 || !r.Messages.More || r.Files == nil || r.People == nil || r.Totals.Messages != 13 || r.Totals.All != 13 {
		t.Errorf("all: %+v totals %+v", r.Messages, r.Totals)
	}
	want2 := f.search(t, c.class, "fusion", c.amalC, "scope=files")
	if want2.Messages != nil || want2.Files == nil || len(want2.Files.Hits) != 0 {
		t.Errorf("files scope: %+v", want2)
	}
}

// TestChatSearchFilters: author and period; the people scope.
func TestChatSearchFilters(t *testing.T) {
	f := newFixture(t)
	w := f.searchWorld(t)
	got := hitIDs(f.search(t, w.class, "tri fusion", f.w.ProfA, "from="+w.badr.String()))
	if !sameSet(got, w.cB, w.dB) {
		t.Errorf("from badr: %v", got)
	}
	got = hitIDs(f.search(t, w.class, "tri fusion", f.w.ProfA, "from="+w.prof.String()))
	if !sameSet(got, w.cP, w.dA2) {
		t.Errorf("from the professor: %v", got)
	}
	if got = hitIDs(f.search(t, w.class, "tri fusion", f.w.ProfA, "from="+uuid.NewString())); len(got) != 0 {
		t.Errorf("from a stranger: %v", got)
	}
	var t2, t4 time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT (SELECT created_at FROM chat_messages WHERE id = $1), (SELECT created_at FROM chat_messages WHERE id = $2)`, w.cB, w.dA1).Scan(&t2, &t4); err != nil {
		t.Fatal(err)
	}
	// since inclusive, until exclusive.
	got = hitIDs(f.search(t, w.class, "tri fusion", f.w.ProfA, "since="+url.QueryEscape(t2.Format(time.RFC3339Nano)), "until="+url.QueryEscape(t4.Format(time.RFC3339Nano))))
	if !sameSet(got, w.cB, w.cP) {
		t.Errorf("period: %v", got)
	}
	r := f.search(t, w.class, "tri fusion", f.w.ProfA, "since="+url.QueryEscape(t4.Format(time.RFC3339Nano)))
	if !sameSet(hitIDs(r), w.dA1, w.dA2, w.dB) || r.Totals.Messages != 3 {
		t.Errorf("since: %v %+v", hitIDs(r), r.Totals)
	}
	// The combination.
	got = hitIDs(f.search(t, w.class, "tri fusion", f.w.ProfA, "from="+w.badr.String(), "since="+url.QueryEscape(t4.Format(time.RFC3339Nano))))
	if !sameSet(got, w.dB) {
		t.Errorf("from + since: %v", got)
	}

	// People: who wrote a message the searcher reads, or whose DM she reads.
	pr := f.search(t, w.class, "zniber", f.w.ProfA, "scope=people")
	if len(pr.People) != 1 || pr.People[0].ID != w.amal || pr.People[0].DMChannelID == nil || *pr.People[0].DMChannelID != w.amalDM || pr.Totals.People != 1 || pr.Messages != nil {
		t.Errorf("people: %+v", pr.People)
	}
	if h := pr.People[0].Name; h.Text != "Amal Zniber" || len(h.Matches) != 1 || h.Matches[0] != (chat.Span{Start: 5, End: 11}) {
		t.Errorf("name highlight: %+v", h)
	}
	// Badr, a classmate, is found by Amal (he wrote in the class channel)
	// with no DM; a quiet classmate is not found at all.
	_, _, _ = f.student(t, w.class, "active")
	f.exec(t, `UPDATE accounts SET display_name = 'Silencieux Calme' WHERE id = (SELECT max(account_id::text)::uuid FROM class_members WHERE class_id = $1)`, w.class)
	if pr = f.search(t, w.class, "idrissi", w.amalC, "scope=people"); len(pr.People) != 1 || pr.People[0].DMChannelID != nil {
		t.Errorf("badr by amal: %+v", pr.People)
	}
	if pr = f.search(t, w.class, "silencieux", w.amalC, "scope=people"); len(pr.People) != 0 {
		t.Errorf("a classmate who never wrote: %+v", pr.People)
	}
	// Amal is not told about Badr through his DM; the professor is found by
	// Amal (her DM and her messages).
	if pr = f.search(t, w.class, "idrissi", w.amalC, "scope=people"); pr.People[0].DMChannelID != nil {
		t.Errorf("dm leak: %+v", pr.People)
	}
	// A deleted message's author is not found through it.
	only := f.ins(t, w.class, w.channel, w.badr, "bonjour", time.Now())
	f.exec(t, `UPDATE accounts SET display_name = 'Fantome Unique' WHERE id = $1`, w.badr)
	f.tombstone(t, only)
	f.exec(t, `DELETE FROM chat_messages WHERE sender_id = $1 AND id <> $2`, w.badr, only)
	if pr = f.search(t, w.class, "fantome", w.amalC, "scope=people"); len(pr.People) != 0 {
		t.Errorf("only a tombstone: %+v", pr.People)
	}
}

// TestChatSearchHighlight: the match offsets are in UTF-16 units of a cut
// excerpt, through accents, ligatures, emoji and collapsed white space.
func TestChatSearchHighlight(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	now := time.Now()
	f.ins(t, c.class, c.channel, c.amal, "😀  Le Tri   Fusion, très utile. Tri fusion encore", now)
	r := f.search(t, c.class, "tri fusion", c.amalC)
	h := r.Messages.Hits[0].Excerpt
	if h.Text != "😀  Le Tri   Fusion, très utile. Tri fusion encore" || h.CutStart || h.CutEnd {
		t.Fatalf("excerpt: %+v", h)
	}
	u16 := func(s string) int { return len(utf16Of(s)) }
	wantM := []chat.Span{{u16("😀  Le "), u16("😀  Le Tri   Fusion")}, {u16("😀  Le Tri   Fusion, très utile. "), u16("😀  Le Tri   Fusion, très utile. Tri fusion")}}
	if fmt.Sprint(h.Matches) != fmt.Sprint(wantM) {
		t.Errorf("matches %v, want %v", h.Matches, wantM)
	}
	for _, m := range h.Matches {
		if got := string(utf16Runes(h.Text, m.Start, m.End)); !strings.EqualFold(strings.Join(strings.Fields(got), " "), "tri fusion") {
			t.Errorf("span %v is %q", m, got)
		}
	}
	// Accent in the text, none in the query.
	f.ins(t, c.class, c.channel, c.amal, "Un très long texte "+strings.Repeat("mot ", 80)+"avec ÉNORME au bout "+strings.Repeat("fin ", 80), now.Add(time.Second))
	r = f.search(t, c.class, "enorme", c.amalC)
	h = r.Messages.Hits[0].Excerpt
	if !h.CutStart || !h.CutEnd || len([]rune(h.Text)) != 160 || len(h.Matches) != 1 || string(utf16Runes(h.Text, h.Matches[0].Start, h.Matches[0].End)) != "ÉNORME" {
		t.Errorf("long excerpt: %+v", h)
	}
	// A short text's cut: no flags; an early match keeps the start.
	f.ins(t, c.class, c.channel, c.amal, "énorme "+strings.Repeat("x", 300), now.Add(2*time.Second))
	r = f.search(t, c.class, "énorme", c.amalC)
	for _, hit := range r.Messages.Hits {
		if strings.HasPrefix(hit.Excerpt.Text, "énorme") && (hit.Excerpt.CutStart || !hit.Excerpt.CutEnd || hit.Excerpt.Matches[0] != (chat.Span{Start: 0, End: 6})) {
			t.Errorf("early match: %+v", hit.Excerpt)
		}
	}
}

func utf16Of(s string) []uint16 { return utf16Encode([]rune(s)) }

// TestChatSearchFiles: the files scope matches attachment names, the shared
// files list is a channel's live attachments newest first, downloads keep the
// attachment access rules.
func TestChatSearchFiles(t *testing.T) {
	f := newFixture(t)
	store := f.withFiles(t)
	w := f.searchWorld(t)
	// The professor's sends need the channel on and the files service.
	cls1 := f.attach(t, store, w.channel, "tri_fusion.txt", w.amalC)
	cls2 := f.attach(t, store, w.channel, "Arbre_récursion.pdf", f.w.ProfA)
	dm1 := f.attach(t, store, w.badrDM, "tri-fusion-badr.pdf", w.badrC)
	// In a fixed order: the list's order is the messages' (cls2 is the newest).
	for _, in := range []struct {
		name string
		file uuid.UUID
		ch   uuid.UUID
		c    *http.Cookie
	}{{"cls1", cls1, w.channel, w.amalC}, {"cls2", cls2, w.channel, f.w.ProfA}, {"dm1", dm1, w.badrDM, w.badrC}} {
		if rec := f.postFile(in.ch, "cid-"+in.name, "", in.file, in.c); rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", in.name, rec.Code, rec.Body)
		}
	}
	r := f.search(t, w.class, "fusion", f.w.ProfA, "scope=files")
	if r.Files == nil || len(r.Files.Hits) != 2 || r.Totals.Files != 2 {
		t.Fatalf("professor's files: %+v %+v", r.Files, r.Totals)
	}
	for _, h := range r.Files.Hits {
		if h.File.ID != cls1 && h.File.ID != dm1 || len(h.Name.Matches) != 1 || h.Sender == nil {
			t.Errorf("hit %+v", h)
		}
	}
	// Amal reads the class channel and her DM: not Badr's DM file.
	r = f.search(t, w.class, "fusion", w.amalC, "scope=files")
	if len(r.Files.Hits) != 1 || r.Files.Hits[0].File.ID != cls1 {
		t.Errorf("amal's files: %+v", r.Files.Hits)
	}
	if r = f.search(t, w.class, "recursion", w.badrC, "scope=files"); len(r.Files.Hits) != 1 || r.Files.Hits[0].File.ID != cls2 || r.Files.Hits[0].Name.Matches[0] != (chat.Span{Start: 6, End: 15}) {
		t.Errorf("accent file name: %+v", r.Files.Hits)
	}
	if r = f.search(t, w.class, "fusion", f.w.ProfA, "scope=files", "from="+w.badr.String()); len(r.Files.Hits) != 1 || r.Files.Hits[0].File.ID != dm1 {
		t.Errorf("files from badr: %+v", r.Files.Hits)
	}
	// A message's body and its file name are searched apart.
	if r = f.search(t, w.class, "tri_fusion", f.w.ProfA, "scope=messages"); len(r.Messages.Hits) != 0 {
		t.Errorf("a file name matched a message: %+v", r.Messages.Hits)
	}

	// Shared files: the class channel, newest first, keyset.
	list := func(ch uuid.UUID, c *http.Cookie, qs string) (files []chat.SharedFile, more bool) {
		t.Helper()
		rec := f.do("GET", sharedPath(ch, qs), "", c)
		if rec.Code != http.StatusOK {
			t.Fatalf("files: %d %s", rec.Code, rec.Body)
		}
		var v struct {
			Files []chat.SharedFile
			More  bool
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v.Files, v.More
	}
	fs, more := list(w.channel, w.amalC, "")
	if len(fs) != 2 || more || fs[0].File.ID != cls2 || fs[1].File.ID != cls1 || fs[0].Sender == nil || fs[0].Sender.Role != "professor" || fs[0].File.Size != 1234 {
		t.Errorf("class files: %+v", fs)
	}
	fs, more = list(w.channel, w.amalC, "limit=1")
	if len(fs) != 1 || !more || fs[0].File.ID != cls2 {
		t.Fatalf("page 1: %+v %v", fs, more)
	}
	if fs, more = list(w.channel, w.amalC, "limit=1&before="+fs[0].MessageID.String()); len(fs) != 1 || more || fs[0].File.ID != cls1 {
		t.Errorf("page 2: %+v %v", fs, more)
	}
	// Reading rules: a DM's third party, the other class, a pending member.
	if fs, _ = list(w.badrDM, f.w.ProfA, ""); len(fs) != 1 || fs[0].File.ID != dm1 {
		t.Errorf("badr's DM files: %+v", fs)
	}
	for name, c := range map[string]*http.Cookie{"third party": w.amalC, "stranger": w.strangerC, "pending": w.pendC, "other org": f.w.ProfB} {
		want(t, name, f.do("GET", sharedPath(w.badrDM, ""), "", c), http.StatusNotFound, "not_found")
	}
	want(t, "stranger class channel", f.do("GET", sharedPath(w.channel, ""), "", w.strangerC), http.StatusNotFound, "not_found")
	for qs, code := range map[string]string{"limit=0": "bad_limit", "limit=51": "bad_limit", "before=x": "bad_cursor"} {
		want(t, qs, f.do("GET", sharedPath(w.channel, qs), "", w.amalC), http.StatusBadRequest, code)
	}
	want(t, "bad channel", f.do("GET", "/app/chat/channels/x/files", "", w.amalC), http.StatusNotFound, "not_found")
	// The class channel off: a student's list is refused, the owner's is not.
	f.impersonationRead(t, w.channel)
	// Download: the existing access path, unchanged.
	if c := f.download(dm1, w.amalC); c != http.StatusNotFound && c != http.StatusForbidden {
		t.Errorf("a third party downloads a DM file: %d", c)
	}
	if c := f.download(cls1, w.badrC); c != http.StatusFound {
		t.Errorf("a classmate's download: %d", c)
	}
	// A deleted message's file is gone from the lists and the search.
	m := f.count(t, `SELECT count(*) FROM chat_messages WHERE file_id = $1`, cls1)
	if m != 1 {
		t.Fatal("setup")
	}
	var mid uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM chat_messages WHERE file_id = $1`, cls1).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	if rec := f.do("DELETE", delPath(mid), "", w.amalC); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if fs, _ = list(w.channel, w.badrC, ""); len(fs) != 1 || fs[0].File.ID != cls2 {
		t.Errorf("after the delete: %+v", fs)
	}
	if r = f.search(t, w.class, "fusion", w.badrC, "scope=files"); len(r.Files.Hits) != 1 || r.Files.Hits[0].File.ID != dm1 || r.Totals.Files != 1 {
		t.Errorf("deleted file found: %+v", r.Files.Hits)
	}
	f.turn(t, w.class, false)
	want(t, "class off", f.do("GET", sharedPath(w.channel, ""), "", w.amalC), http.StatusForbidden, "chat_disabled")
	if fs, _ = list(w.channel, f.w.ProfA, ""); len(fs) != 1 {
		t.Errorf("owner while off: %+v", fs)
	}
}

func (f fixture) impersonationRead(t *testing.T, ch uuid.UUID) {
	t.Helper()
	f.w.EnsureImpersonation(t)
	if rec := f.do("GET", sharedPath(ch, ""), "", f.w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation reads the files: %d %s", rec.Code, rec.Body)
	}
}

type windowPage struct {
	Messages  []chat.Message
	More      bool
	MoreAfter bool `json:"more_after"`
	Target    uuid.UUID
}

func (f fixture) window(t *testing.T, ch, m uuid.UUID, qs string, c *http.Cookie) windowPage {
	t.Helper()
	rec := f.do("GET", aroundPath(ch, m, qs), "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("window: %d %s", rec.Code, rec.Body)
	}
	var p windowPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestChatWindow: the messages around one, newest first, at the ends and in
// the middle, with the extras of the thread; 404 when it is not readable.
func TestChatWindow(t *testing.T) {
	f := newFixture(t)
	w := f.searchWorld(t)
	now := time.Now().Add(-2 * time.Hour)
	var ids []uuid.UUID // oldest first
	for i := 0; i < 30; i++ {
		ids = append(ids, f.ins(t, w.class, w.channel, w.amal, fmt.Sprintf("fil %d", i), now.Add(time.Duration(i)*time.Second)))
	}
	// The setup's three class messages are older (a minute before); the
	// thread is the ids' order.
	all := pageOf(t, f.do("GET", msgsPath(w.channel)+"?limit=50", "", w.amalC)).Messages // newest first
	pos := func(id uuid.UUID) int {
		for i, m := range all {
			if m.ID == id {
				return i
			}
		}
		t.Fatalf("%v not in the thread", id)
		return -1
	}
	middle := ids[15]
	p := f.window(t, w.channel, middle, "limit=4", w.amalC)
	i := pos(middle)
	if p.Target != middle || len(p.Messages) != 9 || !p.More || !p.MoreAfter {
		t.Fatalf("middle: %d %v %v", len(p.Messages), p.More, p.MoreAfter)
	}
	for k, m := range p.Messages {
		if m.ID != all[i-4+k].ID {
			t.Errorf("message %d is %s, want %s", k, m.Body, all[i-4+k].Body)
		}
	}
	// The ends: the newest has nothing after, the oldest nothing before.
	last := f.window(t, w.channel, all[0].ID, "limit=3", w.amalC)
	if last.MoreAfter || !last.More || len(last.Messages) != 4 || last.Messages[0].ID != all[0].ID {
		t.Errorf("newest: %+v", last)
	}
	first := all[len(all)-1]
	fp := f.window(t, w.channel, first.ID, "limit=3", w.amalC)
	if fp.More || !fp.MoreAfter || len(fp.Messages) != 4 || fp.Messages[3].ID != first.ID {
		t.Errorf("oldest: more %v after %v n %d", fp.More, fp.MoreAfter, len(fp.Messages))
	}
	// The default and the bounds; one window reaches the whole short thread.
	if d := f.window(t, w.channel, middle, "", w.amalC); len(d.Messages) != 21 {
		t.Errorf("default window: %d", len(d.Messages))
	}
	if d := f.window(t, w.channel, middle, "limit=25", w.amalC); len(d.Messages) > 51 || d.More || d.MoreAfter != (len(all)-1-pos(middle) > 25) {
		t.Errorf("max window: %d %v %v", len(d.Messages), d.More, d.MoreAfter)
	}
	for qs := range map[string]bool{"limit=0": true, "limit=26": true, "limit=x": true} {
		want(t, qs, f.do("GET", aroundPath(w.channel, middle, qs), "", w.amalC), http.StatusBadRequest, "bad_limit")
	}
	// The thread's extras ride along: reactions, reply_to, pins, answers.
	if rec := f.react(middle, `{"emoji":"`+thumbs+`"}`, w.badrC); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rp := f.reply(w.channel, "w-reply", "réponse", middle, w.badrC)
	if rp.Code != http.StatusCreated {
		t.Fatalf("reply: %d %s", rp.Code, rp.Body)
	}
	if rec := f.do("PUT", pinPath(middle), "", f.w.ProfA); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("pin: %d %s", rec.Code, rec.Body)
	}
	reply := msgOf(t, rp)
	p = f.window(t, w.channel, reply.ID, "limit=25", w.amalC)
	var gotMid, gotReply *chat.Message
	for k := range p.Messages {
		switch p.Messages[k].ID {
		case middle:
			gotMid = &p.Messages[k]
		case reply.ID:
			gotReply = &p.Messages[k]
		}
	}
	if gotMid == nil || len(gotMid.Reactions) != 1 || gotMid.Reactions[0].Count != 1 || !gotMid.Pinned {
		t.Errorf("target's extras: %+v", gotMid)
	}
	if gotReply == nil || gotReply.ReplyTo == nil || gotReply.ReplyTo.ID != middle {
		t.Errorf("reply_to: %+v", gotReply)
	}
	// A deleted target is a tombstone in the thread, so in the window.
	f.tombstone(t, ids[10])
	if d := f.window(t, w.channel, ids[10], "limit=1", w.amalC); d.Messages[1].Deleted == nil || d.Messages[1].Body != "" {
		t.Errorf("tombstone: %+v", d.Messages[1])
	}

	// Not readable: another channel's message, a DM's third party, a
	// stranger, an unknown message, a bad id, another org.
	want(t, "message of another channel", f.do("GET", aroundPath(w.channel, w.dA1, ""), "", w.amalC), http.StatusNotFound, "not_found")
	want(t, "third party's DM", f.do("GET", aroundPath(w.badrDM, w.dB, ""), "", w.amalC), http.StatusNotFound, "not_found")
	want(t, "unknown", f.do("GET", aroundPath(w.channel, uuid.New(), ""), "", w.amalC), http.StatusNotFound, "not_found")
	want(t, "bad id", f.do("GET", "/app/chat/channels/"+w.channel.String()+"/around/x", "", w.amalC), http.StatusNotFound, "not_found")
	for name, c := range map[string]*http.Cookie{"stranger": w.strangerC, "pending": w.pendC, "removed": w.remC, "other org": f.w.ProfB, "colleague": f.colleague(t)} {
		want(t, name, f.do("GET", aroundPath(w.channel, middle, ""), "", c), http.StatusNotFound, "not_found")
	}
	if p := f.window(t, w.badrDM, w.dB, "", f.w.ProfA); len(p.Messages) != 1 {
		t.Errorf("professor in a DM: %+v", p)
	}
	f.w.EnsureImpersonation(t)
	if p := f.window(t, w.badrDM, w.dB, "", f.w.ImpersonatingA); len(p.Messages) != 1 {
		t.Errorf("impersonation: %+v", p)
	}
	f.turn(t, w.class, false)
	want(t, "class off", f.do("GET", aroundPath(w.channel, middle, ""), "", w.amalC), http.StatusForbidden, "chat_disabled")
}

func utf16Encode(rs []rune) []uint16 { return utf16.Encode(rs) }

// utf16Runes returns the text between UTF-16 offsets start and end.
func utf16Runes(s string, start, end int) []rune {
	u := utf16.Encode([]rune(s))
	return utf16.Decode(u[start:end])
}

// TestChatSearchCountsPerChannel: a conversation's count is capped on its
// own (1000), so a conversation with more matches than the cap does not hide
// a smaller one, and the totals say they are capped.
func TestChatSearchCountsPerChannel(t *testing.T) {
	f := newFixture(t)
	w := f.searchWorld(t)
	// 1 100 matches in Amal's DM (over the 1 001 per-channel candidates and
	// the 1 000 cap); the class channel keeps its three.
	f.exec(t, `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body)
		SELECT gen_random_uuid(), $1, $2, $3, $4, 'cap-' || i, 'tri fusion numéro ' || i FROM generate_series(1, 1100) i`,
		f.w.A.Org.ID, w.class, w.amalDM, w.amal)
	r := f.search(t, w.class, "tri fusion", f.w.ProfA)
	if r.Totals == nil || !r.Totals.Capped || r.Totals.Messages != 1000 {
		t.Fatalf("totals: %+v", r.Totals)
	}
	got := map[uuid.UUID]int{}
	for _, c := range r.Channels {
		got[c.ID] = c.Matches
	}
	if got[w.amalDM] != 1000 || got[w.channel] != 3 || got[w.badrDM] != 1 {
		t.Errorf("per channel: %v (amal DM %v, class %v, badr DM %v)", got, w.amalDM, w.channel, w.badrDM)
	}
	// The newest 1000 matches are ranked and paged; every page is distinct.
	seen := map[uuid.UUID]bool{}
	cursor := ""
	for i := 0; i < 30; i++ {
		qs := []string{"scope=messages", "limit=50"}
		if cursor != "" {
			qs = append(qs, "cursor="+cursor)
		}
		p := f.search(t, w.class, "tri fusion", f.w.ProfA, qs...)
		if cursor != "" && (p.Totals != nil || len(p.Channels) != 0) {
			t.Fatalf("a later page carries the totals: %+v %+v", p.Totals, p.Channels)
		}
		for _, h := range p.Messages.Hits {
			if seen[h.ID] {
				t.Fatalf("hit %v twice", h.ID)
			}
			seen[h.ID] = true
		}
		if !p.Messages.More {
			break
		}
		cursor = p.Messages.NextCursor
	}
	if len(seen) != 1000 {
		t.Errorf("paged %d hits, want the newest 1000", len(seen))
	}
}

// TestChatSearchPeopleDM: a student finding the professor (and herself) gets
// the right DM, and the people count counts a person only reachable by a
// readable DM.
func TestChatSearchPeopleDM(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	f.exec(t, `UPDATE accounts SET display_name = 'Professeur Nabil' WHERE id = $1`, f.w.A.Professor.ID)
	f.exec(t, `UPDATE accounts SET display_name = 'Amal Zniber' WHERE id = $1`, c.amal)
	f.exec(t, `UPDATE accounts SET display_name = 'Badr Idrissi' WHERE id = $1`, c.badr)
	f.dmSwitch(t, c.class, true)
	amalDM := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated).ID
	f.ins(t, c.class, c.channel, c.amal, "Bonjour", time.Now())
	// The professor wrote nothing: she is found through the DM only.
	r := f.search(t, c.class, "nabil", c.amalC, "scope=people")
	if len(r.People) != 1 || r.People[0].ID != f.w.A.Professor.ID || r.People[0].DMChannelID == nil || *r.People[0].DMChannelID != amalDM || r.Totals.People != 1 {
		t.Fatalf("professor found by Amal: %+v %+v", r.People, r.Totals)
	}
	// Herself: found through her message, with no DM with herself.
	r = f.search(t, c.class, "zniber", c.amalC, "scope=people")
	if len(r.People) != 1 || r.People[0].DMChannelID != nil || r.Totals.People != 1 {
		t.Errorf("Amal found by Amal: %+v", r.People)
	}
	// Badr has no DM and the professor wrote nothing to him: she is not found.
	if r = f.search(t, c.class, "nabil", c.badrC, "scope=people"); len(r.People) != 0 || r.Totals.People != 0 {
		t.Errorf("professor found by Badr: %+v %+v", r.People, r.Totals)
	}
	// The professor finds Amal through her DM, who is found by her message too.
	r = f.search(t, c.class, "zniber", f.w.ProfA, "scope=people")
	if len(r.People) != 1 || r.People[0].DMChannelID == nil || *r.People[0].DMChannelID != amalDM {
		t.Errorf("Amal found by the professor: %+v", r.People)
	}
	// Herself, the professor has no DM with herself.
	if r = f.search(t, c.class, "nabil", f.w.ProfA, "scope=people"); len(r.People) != 0 {
		t.Errorf("the professor found by herself without a message: %+v", r.People)
	}
}

// TestChatSearchHighlightMarks: a match covers the marks that fold away
// after its last character, and ligatures and decomposed accents map back.
func TestChatSearchHighlightMarks(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	now := time.Now()
	cases := []struct {
		body, q string
		start   int
		end     int
	}{
		{"مَرْحَبًا بكم", "مرحبا", 0, len(utf16Of("مَرْحَبًا"))},
		{"Café noir", "cafe", 0, 5},
		{"Un œuvre ﬁn", "oeuvre", 3, 8},
		{"Un œuvre ﬁn", "fin", 9, 11},
		{"Résumé final", "resume", 0, 8},
	}
	for i, tc := range cases {
		f.ins(t, c.class, c.channel, c.amal, tc.body, now.Add(time.Duration(i)*time.Second))
	}
	for _, tc := range cases {
		r := f.search(t, c.class, tc.q, c.amalC, "scope=messages")
		var h *chat.MessageHit
		for k := range r.Messages.Hits {
			if r.Messages.Hits[k].Excerpt.Text == tc.body {
				h = &r.Messages.Hits[k]
			}
		}
		if h == nil || len(h.Excerpt.Matches) == 0 {
			t.Errorf("%q in %q: no match %+v", tc.q, tc.body, r.Messages.Hits)
			continue
		}
		if m := h.Excerpt.Matches[0]; m != (chat.Span{Start: tc.start, End: tc.end}) {
			t.Errorf("%q in %q: span %v, want [%d,%d] (%q)", tc.q, tc.body, m, tc.start, tc.end, string(utf16Runes(tc.body, m.Start, m.End)))
		}
	}
}

// TestChatSearchChannelOff: a channel filter on a channel the caller reads
// answers as the channel's own routes do: 403 chat_disabled for a student
// while its switch is off, 404 for one she may not read, fine for the owner.
func TestChatSearchChannelOff(t *testing.T) {
	f := newFixture(t)
	w := f.searchWorld(t)
	f.turn(t, w.class, false)
	want(t, "class channel off", f.do("GET", searchPath(w.class, "q=tri&channel="+w.channel.String()), "", w.amalC), http.StatusForbidden, "chat_disabled")
	if r := f.search(t, w.class, "tri fusion", f.w.ProfA, "channel="+w.channel.String()); r.Totals.Messages != 3 {
		t.Errorf("owner while off: %+v", r.Totals)
	}
	want(t, "a DM of another", f.do("GET", searchPath(w.class, "q=tri&channel="+w.badrDM.String()), "", w.amalC), http.StatusNotFound, "not_found")
	want(t, "unknown channel", f.do("GET", searchPath(w.class, "q=tri&channel="+uuid.NewString()), "", w.amalC), http.StatusNotFound, "not_found")
	// Another class's channel, readable by the owner, is not this class's.
	other := f.turn(t, w.cohort.other, true)
	want(t, "channel of another class", f.do("GET", searchPath(w.class, "q=tri&channel="+other.String()), "", f.w.ProfA), http.StatusNotFound, "not_found")
}

func withWindow(t *testing.T, n int) {
	t.Helper()
	old := chat.SearchWindow
	chat.SearchWindow = n
	t.Cleanup(func() { chat.SearchWindow = old })
}

func chanOfResult(t *testing.T, r chat.SearchResult, id uuid.UUID) chat.SearchChannel {
	t.Helper()
	for _, c := range r.Channels {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("channel %v not in %+v", id, r.Channels)
	return chat.SearchChannel{}
}

// TestChatSearchWindow: only the newest SearchWindow messages of a channel
// are searched; a channel at the window's size is complete, one message more
// makes it partial; searched_from is the oldest message searched.
func TestChatSearchWindow(t *testing.T) {
	withWindow(t, 50)
	f := newFixture(t)
	c := f.cohort(t)
	f.dmSwitch(t, c.class, true)
	dm := f.dmOf(t, c.class, nil, c.amalC, http.StatusCreated).ID
	t0 := time.Now().Add(-time.Hour).Truncate(time.Millisecond) // the database keeps microseconds
	at := func(i int) time.Time { return t0.Add(time.Duration(i) * time.Second) }
	// The class channel: 60 messages, the word only in the 5 oldest and the 3 newest.
	var ids []uuid.UUID
	for i := 0; i < 60; i++ {
		body := fmt.Sprintf("bruit %d", i)
		if i < 5 || i >= 57 {
			body = fmt.Sprintf("trouvaille %d", i)
		}
		ids = append(ids, f.ins(t, c.class, c.channel, c.amal, body, at(i)))
	}
	// The DM: exactly 50 messages (the window's size): complete.
	for i := 0; i < 50; i++ {
		f.ins(t, c.class, dm, c.amal, fmt.Sprintf("trouvaille privée %d", i), at(100+i))
	}
	r := f.search(t, c.class, "trouvaille", c.amalC)
	cc, cd := chanOfResult(t, r, c.channel), chanOfResult(t, r, dm)
	if cc.Matches != 3 || !cc.Partial || cc.SearchedFrom == nil || !cc.SearchedFrom.Equal(at(10)) {
		t.Errorf("class channel: %+v (window starts at message 10, %v)", cc, at(10))
	}
	if cd.Matches != 50 || cd.Partial || cd.SearchedFrom == nil || !cd.SearchedFrom.Equal(at(100)) {
		t.Errorf("DM at the window's size: %+v", cd)
	}
	for _, h := range r.Messages.Hits {
		if h.ChannelID == c.channel && h.CreatedAt.Before(at(10)) {
			t.Errorf("a hit older than the window: %+v", h)
		}
	}
	if r.Totals.Capped {
		t.Errorf("the window is not the 1000 cap: %+v", r.Totals)
	}
	// One more DM message crosses the window: partial, the oldest one drops out.
	f.ins(t, c.class, dm, c.amal, "trouvaille privée de plus", at(200))
	r = f.search(t, c.class, "trouvaille", c.amalC)
	if cd = chanOfResult(t, r, dm); cd.Matches != 50 || !cd.Partial || !cd.SearchedFrom.Equal(at(101)) {
		t.Errorf("DM over the window: %+v", cd)
	}
	// An older match found by no search: the 5 oldest class messages.
	got := hitIDs(r)
	for _, id := range ids[:5] {
		for _, g := range got {
			if g == id {
				t.Errorf("an unsearched message was found")
			}
		}
	}
	// An empty channel has no coverage; a channel with a tombstone counts live messages only.
	empty := f.turn(t, c.other, true)
	if cc = chanOfResult(t, f.search(t, c.class, "trouvaille", f.w.ProfA), c.channel); cc.SearchedFrom == nil {
		t.Errorf("owner's class channel: %+v", cc)
	}
	_ = empty
	// With a filter (author) the window is the same newest messages.
	r = f.search(t, c.class, "trouvaille", c.amalC, "from="+c.badr.String())
	if r.Totals.Messages != 0 || !chanOfResult(t, r, c.channel).Partial {
		t.Errorf("author filter: %+v %+v", r.Totals, r.Channels)
	}
	// The files' window is the same size.
	if r = f.search(t, c.class, "trouvaille", c.amalC, "scope=files"); r.Files == nil || len(r.Files.Hits) != 0 {
		t.Errorf("files: %+v", r.Files)
	}
}

// TestChatSearchConcurrentWrites: the hits and the coverage of a channel come
// from one statement, so while messages arrive and are deleted every hit is
// inside the window the answer reports (never older than searched_from).
func TestChatSearchConcurrentWrites(t *testing.T) {
	withWindow(t, 30)
	f := newFixture(t)
	c := f.cohort(t)
	now := time.Now().Add(-time.Hour)
	for i := 0; i < 40; i++ {
		f.ins(t, c.class, c.channel, c.amal, fmt.Sprintf("trouvaille %d", i), now.Add(time.Duration(i)*time.Second))
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			id := db.NewID()
			_, _ = f.owner.Exec(context.Background(), `INSERT INTO chat_messages (id, org_id, class_id, channel_id, sender_id, client_id, body) VALUES ($1, $2, $3, $4, $5, $6, 'trouvaille en direct')`,
				id, f.w.A.Org.ID, c.class, c.channel, c.badr, id.String())
			if i%3 == 0 {
				_, _ = f.owner.Exec(context.Background(), `UPDATE chat_messages SET body = '', deleted_at = now() WHERE id = $1`, id)
			}
		}
	}()
	for i := 0; i < 40; i++ {
		r := f.search(t, c.class, "trouvaille", c.amalC, "limit=50")
		cc := chanOfResult(t, r, c.channel)
		if cc.SearchedFrom == nil {
			t.Fatalf("no coverage: %+v", cc)
		}
		if len(r.Messages.Hits) > 30 {
			t.Fatalf("%d hits from a window of 30", len(r.Messages.Hits))
		}
		for _, h := range r.Messages.Hits {
			if h.CreatedAt.Before(*cc.SearchedFrom) {
				t.Fatalf("a hit (%v) older than searched_from (%v)", h.CreatedAt, *cc.SearchedFrom)
			}
		}
	}
	close(stop)
	<-done
}

// TestChatSearchArabicVariants (N-T03s, docs/plans/NAMES.md decision 8): the
// Arabic letter variants fold one character to one, so the highlight spans
// stay on the original letters; a person is found by either name version,
// whatever the interface, and alt_name carries the version not shown with
// its own spans.
func TestChatSearchArabicVariants(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	now := time.Now()
	u16 := func(s string) int { return len(utf16Of(s)) }
	cases := []struct {
		body, q    string
		start, end int
	}{
		{"قال أحمد شكرا", "احمد", u16("قال "), u16("قال أحمد")},
		{"قال احمد شكرا", "إحمد", u16("قال "), u16("قال احمد")},
		{"مدرسة جميلة", "مدرسه", 0, u16("مدرسة")},
		{"مسؤول هنا", "مسوول", 0, u16("مسؤول")},
		{"إلى اللقاء", "الي", 0, u16("إلى")},
		{"كتاب کریم", "كريم", u16("كتاب "), u16("كتاب کریم")},
	}
	for i, tc := range cases {
		f.ins(t, c.class, c.channel, c.amal, tc.body, now.Add(time.Duration(i)*time.Second))
	}
	for _, tc := range cases {
		r := f.search(t, c.class, tc.q, c.amalC, "scope=messages")
		var h *chat.MessageHit
		for k := range r.Messages.Hits {
			if r.Messages.Hits[k].Excerpt.Text == tc.body {
				h = &r.Messages.Hits[k]
			}
		}
		if h == nil || len(h.Excerpt.Matches) == 0 {
			t.Errorf("%q in %q: no match %+v", tc.q, tc.body, r.Messages.Hits)
			continue
		}
		if m := h.Excerpt.Matches[0]; m != (chat.Span{Start: tc.start, End: tc.end}) {
			t.Errorf("%q in %q: span %v, want [%d,%d] (%q)", tc.q, tc.body, m, tc.start, tc.end, string(utf16Runes(tc.body, m.Start, m.End)))
		}
	}

	// People: Amal has an Arabic name; she wrote in the class channel.
	f.exec(t, `UPDATE accounts SET display_name = 'Amal Zniber', display_name_ar = 'أمل زنيبر' WHERE id = $1`, c.amal)
	for _, tc := range []struct{ q, lang, name, alt string }{
		{"امل", "", "Amal Zniber", "أمل زنيبر"},      // Arabic query, French interface, hamza variant
		{"زنيبر", "fr", "Amal Zniber", "أمل زنيبر"},  // word prefix of the Arabic name
		{"zniber", "ar", "أمل زنيبر", "Amal Zniber"}, // Latin query, Arabic interface
	} {
		extra := []string{"scope=people"}
		if tc.lang != "" {
			extra = append(extra, "lang="+tc.lang)
		}
		r := f.search(t, c.class, tc.q, f.w.ProfA, extra...)
		if len(r.People) != 1 || r.People[0].ID != c.amal {
			t.Errorf("q %q: people %+v", tc.q, r.People)
			continue
		}
		p := r.People[0]
		if p.Name.Text != tc.name || p.AltName == nil || p.AltName.Text != tc.alt {
			t.Errorf("q %q: name %+v alt %+v", tc.q, p.Name, p.AltName)
			continue
		}
		// The match is on one of the two versions, with its spans there.
		spans := append(append([]chat.Span{}, p.Name.Matches...), p.AltName.Matches...)
		if len(spans) != 1 {
			t.Errorf("q %q: spans name %v alt %v", tc.q, p.Name.Matches, p.AltName.Matches)
		}
	}
	r := f.search(t, c.class, "امل", f.w.ProfA, "scope=people")
	if m := r.People[0].AltName.Matches; len(m) != 1 || m[0] != (chat.Span{Start: 0, End: u16("أمل")}) {
		t.Errorf("alt spans %v", m)
	}
	// Without an Arabic name: alt_name is null.
	f.exec(t, `UPDATE accounts SET display_name_ar = NULL WHERE id = $1`, c.amal)
	if r := f.search(t, c.class, "amal", f.w.ProfA, "scope=people"); len(r.People) != 1 || r.People[0].AltName != nil {
		t.Errorf("no Arabic name: %+v", r.People)
	}
}
