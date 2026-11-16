package calendar_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/calendar"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

const feedPath = "/app/me/calendar/feed"

type feedAnswer struct {
	Feed     *calendar.FeedState `json:"feed"`
	URL      string              `json:"url"`
	Replaced bool                `json:"replaced"`
}

func decodeFeed(t *testing.T, rec *httptest.ResponseRecorder) feedAnswer {
	t.Helper()
	var a feedAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return a
}

// path is the request path of a feed URL ("https://k.test/cal/x.ics").
func path(t *testing.T, url string) string {
	t.Helper()
	i := strings.Index(url, "/cal/")
	if !strings.HasPrefix(url, "https://kourassa.test/cal/") || !strings.HasSuffix(url, ".ics") || i < 0 {
		t.Fatalf("feed url %q", url)
	}
	return url[i:]
}

func (f fixture) auditCount(t *testing.T, account uuid.UUID, action string, meta string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE actor_id = $1 AND action = $2 AND ($3 = '' OR meta = $3::jsonb)`,
		account, action, meta).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestFeed (M7-T05b): a student creates, reads, regenerates and turns off
// their feed. The URL is in the create answer only; the feed holds their
// own extension and never another student's, no draft, no other person's
// name; the old URL 404s once regenerated, the new one once turned off.
func TestFeed(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	now := time.Now().UTC().Truncate(time.Minute)
	calendar.New(api).WithClock(func() time.Time { return now }).
		WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test/"}).Routes(authz.NewRegistry(mux, authn))
	f := fixture{h: mux, owner: owner, w: authztest.NewWorld(t, authn, owner), now: now}
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	day := 24 * time.Hour
	f.exec(t, `UPDATE accounts SET display_name = 'PROF-NAME-SECRET' WHERE id = $1`, prof)
	k := f.class(t, org, prof, "FEEDCLSS")
	f.exec(t, `UPDATE classes SET title = 'Bases; de, données' WHERE id = $1`, k)
	amal, am := nt.Student(t, owner, org, k, "active", "active")
	_, bm := nt.Student(t, owner, org, k, "active", "active")
	f.exec(t, `UPDATE accounts SET display_name = 'AMAL-NAME' WHERE id = $1`, amal)
	f.exec(t, `UPDATE accounts SET display_name = 'BADR-NAME' WHERE id IN (SELECT account_id FROM class_members WHERE id = $1)`, bm)
	amalC := f.session(t, amal, org)

	quiz := f.quiz(t, org, k, "Quiz « جبر »", "scheduled", now.Add(day), now.Add(2*day))
	f.exec(t, `INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 3600, $5)`, quiz, org, k, am, prof)
	other := f.quiz(t, org, k, "Autre quiz", "scheduled", now.Add(3*day), now.Add(4*day))
	f.exec(t, `INSERT INTO assessment_extensions (assessment_id, org_id, class_id, member_id, extension_s, updated_by) VALUES ($1, $2, $3, $4, 7200, $5)`, other, org, k, bm, prof)
	draft := f.quiz(t, org, k, "DRAFT-QUIZ", "draft", now.Add(day), now.Add(2*day))
	old := f.quiz(t, org, k, "OLD-QUIZ", "scheduled", now.Add(-30*day), now.Add(-20*day))
	far := f.quiz(t, org, k, "FAR-QUIZ", "scheduled", now.Add(100*day), now.Add(101*day))
	sess := f.attendance(t, org, k, nil, "planned", now.Add(5*day), now.Add(5*day+2*time.Hour))

	// No feed until asked for.
	rec := authztest.Request(f.h, "GET", feedPath, "", amalC)
	if rec.Code != http.StatusOK || decodeFeed(t, rec).Feed != nil || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status before: %d %s", rec.Code, rec.Body)
	}
	rec = authztest.Request(f.h, "POST", feedPath, "", amalC)
	created := decodeFeed(t, rec)
	if rec.Code != http.StatusOK || created.Feed == nil || !created.Feed.CreatedAt.Equal(now) || created.Replaced {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	first := path(t, created.URL)
	// The status says since when, never the URL.
	rec = authztest.Request(f.h, "GET", feedPath, "", amalC)
	if st := decodeFeed(t, rec); st.Feed == nil || !st.Feed.CreatedAt.Equal(now) || st.URL != "" || strings.Contains(rec.Body.String(), "/cal/") {
		t.Fatalf("status: %s", rec.Body)
	}

	// The feed, with no cookie.
	rec = authztest.Request(f.h, "GET", first, "", nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "text/calendar; charset=utf-8" || rec.Header().Get("Cache-Control") != "private, max-age=900" {
		t.Fatalf("feed: %d %v %s", rec.Code, rec.Header(), body)
	}
	ics := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
	for _, want := range []string{
		"BEGIN:VCALENDAR\r\n", "UID:quiz-" + quiz.String() + "@kourassa\r\n",
		// Her own extension (one hour) moves her quiz's end.
		"DTSTART:" + ics(now.Add(day)) + "\r\nDTEND:" + ics(now.Add(2*day+time.Hour)) + "\r\n",
		// Badr's extension never moves hers.
		"UID:quiz-" + other.String() + "@kourassa\r\nDTSTAMP:" + ics(now) + "\r\nDTSTART:" + ics(now.Add(3*day)) + "\r\nDTEND:" + ics(now.Add(4*day)) + "\r\n",
		"UID:session-" + sess.String() + "@kourassa\r\n",
		`Bases\; de\, données`, "جبر",
		"URL:https://kourassa.test/home/classes/" + k.String() + "\r\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("feed misses %q:\n%s", want, body)
		}
	}
	for _, never := range []string{draft.String(), "DRAFT-QUIZ", old.String(), far.String(), "PROF-NAME-SECRET", "AMAL-NAME", "BADR-NAME", ics(now.Add(4*day + 2*time.Hour))} {
		if strings.Contains(body, never) {
			t.Errorf("feed holds %q", never)
		}
	}
	if f.auditCount(t, amal, "calendar.feed_created", `{"replaced": false}`) != 1 {
		t.Error("feed_created not audited")
	}

	// Regenerate: the old URL dies at once.
	rec = authztest.Request(f.h, "POST", feedPath, "", amalC)
	again := decodeFeed(t, rec)
	if rec.Code != http.StatusOK || !again.Replaced || again.URL == created.URL {
		t.Fatalf("regenerate: %d %s", rec.Code, rec.Body)
	}
	second := path(t, again.URL)
	unknown := authztest.Request(f.h, "GET", first, "", nil)
	if unknown.Code != http.StatusNotFound {
		t.Errorf("old URL after regenerate: %d", unknown.Code)
	}
	if rec := authztest.Request(f.h, "GET", second, "", nil); rec.Code != http.StatusOK {
		t.Errorf("new URL: %d", rec.Code)
	}
	if f.auditCount(t, amal, "calendar.feed_created", `{"replaced": true}`) != 1 {
		t.Error("regenerate not audited as replaced")
	}

	// Every bad token gets the same 404.
	for _, p := range []string{"/cal/" + strings.Repeat("A", 43) + ".ics", "/cal/abc.ics", strings.TrimSuffix(second, ".ics") + ".txt", strings.TrimSuffix(second, ".ics"), "/cal/" + strings.Repeat("!", 43) + ".ics"} {
		rec := authztest.Request(f.h, "GET", p, "", nil)
		if rec.Code != http.StatusNotFound || rec.Body.String() != unknown.Body.String() || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}

	// Another account's session never reads or changes hers.
	rec = authztest.Request(f.h, "GET", feedPath, "", w.StudentAC)
	if decodeFeed(t, rec).Feed != nil {
		t.Errorf("another student sees a feed: %s", rec.Body)
	}
	if rec := authztest.Request(f.h, "DELETE", feedPath, "", w.StudentAC); rec.Code != http.StatusOK {
		t.Errorf("another's delete: %d", rec.Code)
	}
	if rec := authztest.Request(f.h, "GET", second, "", nil); rec.Code != http.StatusOK {
		t.Errorf("her feed after another's delete: %d", rec.Code)
	}

	// A disabled account's feed 404s.
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, amal)
	if rec := authztest.Request(f.h, "GET", second, "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("disabled account's feed: %d", rec.Code)
	}
	f.exec(t, `UPDATE accounts SET status = 'active' WHERE id = $1`, amal)

	// Turned off: the URL 404s, the status is null, audited once.
	rec = authztest.Request(f.h, "DELETE", feedPath, "", amalC)
	if rec.Code != http.StatusOK || decodeFeed(t, rec).Feed != nil {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(f.h, "GET", second, "", nil); rec.Code != http.StatusNotFound {
		t.Errorf("feed after turning off: %d", rec.Code)
	}
	authztest.Request(f.h, "DELETE", feedPath, "", amalC)
	if f.auditCount(t, amal, "calendar.feed_revoked", "") != 1 {
		t.Error("feed_revoked: want one entry (a second delete has nothing to revoke)")
	}
	var rows int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM calendar_feeds WHERE account_id = $1`, amal).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("rows: %d %v", rows, err)
	}
}

// TestFeedProfessor: a professor's feed spans every org they are an active
// member of, each item linking to its own org's page; a disabled
// membership's org and a colleague's class never appear. Impersonation
// reads the status and is refused every write; the admin has no feed.
func TestFeedProfessor(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	now := time.Now().UTC().Truncate(time.Minute)
	calendar.New(api).WithClock(func() time.Time { return now }).
		WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test"}).Routes(authz.NewRegistry(mux, authn))
	f := fixture{h: mux, owner: owner, w: authztest.NewWorld(t, authn, owner), now: now}
	w := f.w
	day := 24 * time.Hour
	prof := w.A.Professor.ID
	// Prof A also teaches in B's org.
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.B.Org.ID, prof)
	ka := f.class(t, w.A.Org.ID, prof, "FEEDPAAA")
	kb := f.class(t, w.B.Org.ID, prof, "FEEDPBBB")
	kc := f.class(t, w.B.Org.ID, w.B.Professor.ID, "FEEDPCCC")
	qa := f.quiz(t, w.A.Org.ID, ka, "Quiz A", "scheduled", now.Add(day), now.Add(2*day))
	la := f.lab(t, w.A.Org.ID, ka, "TP A", "open", at(now.Add(-day)), at(now.Add(3*day)))
	qb := f.quiz(t, w.B.Org.ID, kb, "Quiz B", "scheduled", now.Add(day), now.Add(2*day))
	qc := f.quiz(t, w.B.Org.ID, kc, "COLLEAGUE", "scheduled", now.Add(day), now.Add(2*day))

	rec := authztest.Request(f.h, "POST", feedPath, "", w.ProfA)
	a := decodeFeed(t, rec)
	if rec.Code != http.StatusOK {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if f.auditCount(t, prof, "calendar.feed_created", "") != 1 {
		t.Error("not audited")
	}
	feed := path(t, a.URL)
	body := authztest.Request(f.h, "GET", feed, "", nil).Body.String()
	for _, want := range []string{
		"URL:https://kourassa.test/workspace/" + w.A.Org.ID.String() + "/classes/" + ka.String() + "/quizzes/" + qa.String(),
		"URL:https://kourassa.test/workspace/" + w.A.Org.ID.String() + "/classes/" + ka.String() + "/labs/" + la.String(),
		"URL:https://kourassa.test/workspace/" + w.B.Org.ID.String() + "/classes/" + kb.String() + "/quizzes/" + qb.String(),
	} {
		if !strings.Contains(strings.ReplaceAll(body, "\r\n ", ""), want) {
			t.Errorf("missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, qc.String()) || strings.Contains(body, "COLLEAGUE") {
		t.Error("a colleague's class is in the feed")
	}
	if n := strings.Count(body, "BEGIN:VEVENT"); n != 3 {
		t.Errorf("%d events, want 3", n)
	}
	// B's membership disabled: B's items leave the feed.
	f.exec(t, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, w.B.Org.ID, prof)
	if body := authztest.Request(f.h, "GET", feed, "", nil).Body.String(); strings.Contains(body, qb.String()) || !strings.Contains(body, qa.String()) {
		t.Errorf("after B's membership is disabled:\n%s", body)
	}

	// Impersonation: reads the status, every write refused.
	w.EnsureImpersonation(t)
	if rec := authztest.Request(f.h, "GET", feedPath, "", w.ImpersonatingA); rec.Code != http.StatusOK || decodeFeed(t, rec).Feed == nil {
		t.Errorf("impersonation status: %d %s", rec.Code, rec.Body)
	}
	for _, m := range []string{"POST", "DELETE"} {
		if rec := authztest.Request(f.h, m, feedPath, "", w.ImpersonatingA); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "read_only_impersonation") {
			t.Errorf("impersonation %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	if rec := authztest.Request(f.h, "GET", feed, "", nil); rec.Code != http.StatusOK {
		t.Errorf("feed after the refused writes: %d", rec.Code)
	}
	// The platform admin has no feed.
	if rec := authztest.Request(f.h, "POST", feedPath, "", w.AdminC); rec.Code != http.StatusForbidden {
		t.Errorf("admin: %d", rec.Code)
	}
	// Signed out: 401.
	if rec := authztest.Request(f.h, "GET", feedPath, "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", rec.Code)
	}
}

// TestFeedRateLimit: 60 reads of one URL per hour, then 429 with
// Retry-After; another feed's URL is not affected.
func TestFeedRateLimit(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	calendar.New(api).WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test"}).Routes(authz.NewRegistry(mux, authn))
	w := authztest.NewWorld(t, authn, owner)
	mine := path(t, decodeFeed(t, authztest.Request(mux, "POST", feedPath, "", w.ProfA)).URL)
	theirs := path(t, decodeFeed(t, authztest.Request(mux, "POST", feedPath, "", w.ProfB)).URL)
	for i := 0; i < calendar.DefaultFeedPerHour; i++ {
		if rec := authztest.Request(mux, "GET", mine, "", nil); rec.Code != http.StatusOK {
			t.Fatalf("read %d: %d", i+1, rec.Code)
		}
	}
	rec := authztest.Request(mux, "GET", mine, "", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("read 61: %d %v", rec.Code, rec.Header())
	}
	if rec := authztest.Request(mux, "GET", theirs, "", nil); rec.Code != http.StatusOK {
		t.Errorf("another feed: %d", rec.Code)
	}
}

// TestFeedIPLimit (review): past the per-IP limit /cal/ answers 429 before
// any token lookup (the service's pool is closed by then, so a lookup would
// be a 500); another client IP is not affected.
func TestFeedIPLimit(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	w := authztest.NewWorld(t, authn, owner)
	// A pool of its own, closed once the limit is reached.
	pool, err := pgxpool.NewWithConfig(context.Background(), api.Config())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	calendar.New(pool).WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test", PerIPHour: 3, TrustProxyHeaders: true}).Routes(authz.NewRegistry(mux, authn))
	feed := path(t, decodeFeed(t, authztest.Request(mux, "POST", feedPath, "", w.ProfA)).URL) // not a /cal/ read
	unknown := "/cal/" + strings.Repeat("A", 43) + ".ics"
	ip := func(a string) []string { return []string{"X-Real-IP", a} }
	if rec := authztest.Request(mux, "GET", feed, "", nil, ip("198.51.100.7")...); rec.Code != http.StatusOK {
		t.Fatalf("read 1: %d", rec.Code)
	}
	for i := 2; i <= 3; i++ {
		if rec := authztest.Request(mux, "GET", unknown, "", nil, ip("198.51.100.7")...); rec.Code != http.StatusNotFound {
			t.Fatalf("read %d: %d", i, rec.Code)
		}
	}
	pool.Close()
	for _, p := range []string{feed, unknown, "/cal/abc.ics"} {
		rec := authztest.Request(mux, "GET", p, "", nil, ip("198.51.100.7")...)
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%s past the IP limit: %d %s", p, rec.Code, rec.Body)
		}
	}
	// Another client: its own budget (a malformed token needs no lookup).
	if rec := authztest.Request(mux, "GET", "/cal/abc.ics", "", nil, ip("198.51.100.8")...); rec.Code != http.StatusNotFound {
		t.Errorf("another IP: %d", rec.Code)
	}
}

// TestFeedPendingDeletion (review): a student who asked for deletion
// (pending_deletion, before the purge) gets the same 404 as an unknown token.
func TestFeedPendingDeletion(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	calendar.New(api).WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test"}).Routes(authz.NewRegistry(mux, authn))
	w := authztest.NewWorld(t, authn, owner)
	feed := path(t, decodeFeed(t, authztest.Request(mux, "POST", feedPath, "", w.StudentAC)).URL)
	if rec := authztest.Request(mux, "GET", feed, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("before: %d", rec.Code)
	}
	unknown := authztest.Request(mux, "GET", "/cal/"+strings.Repeat("A", 43)+".ics", "", nil)
	if _, err := owner.Exec(context.Background(), `UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() WHERE id = $1`, w.StudentA.ID); err != nil {
		t.Fatal(err)
	}
	rec := authztest.Request(mux, "GET", feed, "", nil)
	if rec.Code != http.StatusNotFound || rec.Body.String() != unknown.Body.String() {
		t.Errorf("pending deletion: %d %s", rec.Code, rec.Body)
	}
}
