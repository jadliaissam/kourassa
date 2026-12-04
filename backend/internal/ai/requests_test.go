package ai

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/ai/netguard"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
)

// fakeProvider serves fake over TLS on loopback and points f's service at
// it through a netguard client (insecure-local: loopback allowed). It
// returns the base URL a key should be saved with.
func fakeProvider(t *testing.T, f fixture, fake http.Handler) string {
	t.Helper()
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	tlsCfg := srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tlsCfg.RootCAs = roots
	f.svc.WithClient(netguard.New(netguard.Options{AllowInsecureLocal: true, TLSConfig: tlsCfg, Timeout: 10 * time.Second}))
	return srv.URL + "/v1"
}

const testSecret = "sk-test-PIPELINEsecret-9876"

func saveKey(t *testing.T, f fixture, c *http.Cookie, prov, baseURL string) {
	t.Helper()
	body := `{"key":"` + testSecret + `","model":"gpt-test"`
	if baseURL != "" {
		body += `,"base_url":"` + baseURL + `"`
	}
	if rec := f.do("PUT", "/app/ai/keys/"+prov, body+"}", c); rec.Code != 200 {
		t.Fatalf("save %s: %d %s", prov, rec.Code, rec.Body)
	}
}

// startTest asks for a key test and returns the request id.
func startTest(t *testing.T, f fixture, c *http.Cookie, prov string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/ai/keys/"+prov+"/test", "", c)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("test %s: %d %s", prov, rec.Code, rec.Body)
	}
	var b struct {
		ID     uuid.UUID
		Status string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Status != "queued" {
		t.Fatalf("test answer: %s", rec.Body)
	}
	return b.ID
}

// runJobs runs every queued AI request job through the handler, deleting
// each (as the worker would on success).
func runJobs(t *testing.T, f fixture) {
	t.Helper()
	rows, err := f.owner.Query(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING id, payload`, KindRequest)
	if err != nil {
		t.Fatal(err)
	}
	var js []jobs.Job
	for rows.Next() {
		var j jobs.Job
		if err := rows.Scan(&j.ID, &j.Payload); err != nil {
			t.Fatal(err)
		}
		j.Kind, j.Attempt = KindRequest, 1
		js = append(js, j)
	}
	rows.Close()
	for _, j := range js {
		if err := f.svc.RequestHandler()(ctx, j); err != nil {
			t.Fatalf("job %s: %v", j.ID, err)
		}
	}
}

func getReq(t *testing.T, f fixture, c *http.Cookie, id uuid.UUID) RequestView {
	t.Helper()
	rec := f.do("GET", "/app/ai/requests/"+id.String(), "", c)
	if rec.Code != 200 {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
	var v RequestView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func doneEvents(t *testing.T, f fixture, owner uuid.UUID) []string {
	t.Helper()
	rows, err := f.owner.Query(ctx, `SELECT payload->>'id' FROM events WHERE topic = $1 AND type = $2 ORDER BY seq`, "user:"+owner.String(), EventRequestDone)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func TestKeyTestSucceeds(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New(aifake.Reply{Content: `{"ok":true}`, TokensIn: 21, TokensOut: 4})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))

	id := startTest(t, f, w.ProfA, "openai")
	if v := getReq(t, f, w.ProfA, id); v.Status != "queued" || v.Kind != KindKeyTest || v.Model != "gpt-test" {
		t.Fatalf("queued: %+v", v)
	}
	// The job carries ids only.
	var payload string
	if err := f.owner.QueryRow(ctx, `SELECT payload::text FROM jobs WHERE kind = $1`, KindRequest).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, testSecret) || strings.Contains(payload, "9876") || !strings.Contains(payload, id.String()) {
		t.Fatalf("payload: %s", payload)
	}
	runJobs(t, f)

	v := getReq(t, f, w.ProfA, id)
	if v.Status != "done" || v.ErrorCode != nil || v.TokensIn != 21 || v.TokensOut != 4 || v.FinishedAt == nil {
		t.Fatalf("done: %+v", v)
	}
	last, _ := fake.Last()
	if last.Authorization != "Bearer "+testSecret || !strings.Contains(string(last.Body), `"gpt-test"`) {
		t.Fatalf("sent: %q %s", last.Authorization, last.Body)
	}
	if ev := doneEvents(t, f, w.A.Professor.ID); len(ev) != 1 || ev[0] != id.String() {
		t.Fatalf("events: %v", ev)
	}
	// Nothing of the key in the request row.
	var row string
	if err := f.owner.QueryRow(ctx, `SELECT row_to_json(r)::text FROM ai_requests r WHERE id = $1`, id).Scan(&row); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row, testSecret) || strings.Contains(row, "9876") {
		t.Fatalf("row: %s", row)
	}
	// A job run again (at least once) leaves the settled request alone.
	pl, _ := json.Marshal(requestPayload{RequestID: id, OwnerID: w.A.Professor.ID})
	if err := f.svc.RequestHandler()(ctx, jobs.Job{Kind: KindRequest, Payload: pl}); err != nil {
		t.Fatal(err)
	}
	if n := len(fake.Requests()); n != 1 {
		t.Fatalf("calls after a repeat: %d", n)
	}
}

func TestKeyTestFailures(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	base := fakeProvider(t, f, fake)
	saveKey(t, f, w.ProfA, "openai", base)

	for _, c := range []struct {
		name        string
		replies     []aifake.Reply
		code, pcode string
		in          int32
	}{
		{"rejected", []aifake.Reply{{Status: 401, ErrorCode: "invalid_api_key"}}, "ai_key_rejected", "invalid_api_key", 0},
		{"busy", []aifake.Reply{{Status: 429, ErrorType: "rate_limit_exceeded"}}, "ai_provider_busy", "rate_limit_exceeded", 0},
		{"server", []aifake.Reply{{Status: 503}}, "ai_provider_error", "", 0},
		{"echoed key", []aifake.Reply{{Status: 401, ErrorCode: testSecret}}, "ai_key_rejected", "", 0},
		{"bad output twice", []aifake.Reply{{Content: "not json", TokensIn: 5}, {Content: `{"nope":1}`, TokensIn: 6}}, "ai_bad_output", "", 11},
		{"too large", []aifake.Reply{{BodyBytes: 2 << 20}}, "ai_bad_output", "", 0},
		{"redirect", []aifake.Reply{{RedirectTo: "https://example.com/"}}, "ai_provider_error", "", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			fake.Push(c.replies...)
			id := startTest(t, f, w.ProfA, "openai")
			runJobs(t, f)
			v := getReq(t, f, w.ProfA, id)
			pc := ""
			if v.ProviderCode != nil {
				pc = *v.ProviderCode
			}
			if v.Status != "failed" || v.ErrorCode == nil || *v.ErrorCode != c.code || pc != c.pcode || v.TokensIn != c.in {
				t.Fatalf("%+v (code %v)", v, v.ErrorCode)
			}
			rec := f.do("GET", "/app/ai/requests/"+id.String(), "", w.ProfA)
			if strings.Contains(rec.Body.String(), testSecret) || strings.Contains(rec.Body.String(), "must not reach") {
				t.Fatalf("leak: %s", rec.Body)
			}
		})
	}
}

// M9-T03: an Anthropic and a Gemini key are tested through their own
// adapters (their fixed hosts replaced by the fake), the key in their own
// header, and a refusal is reported in each provider's terms.
func TestKeyTestAnthropicAndGemini(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	origin := strings.TrimSuffix(fakeProvider(t, f, fake), "/v1")
	f.svc.WithProviderURLs(origin, origin)

	for _, c := range []struct {
		prov, shape, header string
		reject              aifake.Reply
		pcode               string
	}{
		{"anthropic", aifake.ShapeAnthropic, "x-api-key", aifake.Reply{Status: 401, ErrorType: "authentication_error"}, "authentication_error"},
		{"gemini", aifake.ShapeGemini, "x-goog-api-key", aifake.Reply{Status: 400, ErrorCode: "API_KEY_INVALID", ErrorType: "INVALID_ARGUMENT"}, "API_KEY_INVALID"},
	} {
		t.Run(c.prov, func(t *testing.T) {
			saveKey(t, f, w.ProfA, c.prov, "")
			fake.Push(aifake.Reply{Content: `{"ok":true}`, TokensIn: 9, TokensOut: 2})
			id := startTest(t, f, w.ProfA, c.prov)
			runJobs(t, f)
			if v := getReq(t, f, w.ProfA, id); v.Status != "done" || v.ErrorCode != nil || v.Provider != c.prov || v.TokensIn != 9 || v.TokensOut != 2 {
				t.Fatalf("done: %+v", v)
			}
			last, _ := fake.Last()
			if last.Shape != c.shape || last.Header.Get(c.header) != testSecret || last.Authorization != "" || last.RawQuery != "" {
				t.Fatalf("sent: shape %q, key in %s %v", last.Shape, c.header, last.Header.Get(c.header) == testSecret)
			}

			fake.Push(c.reject)
			id = startTest(t, f, w.ProfA, c.prov)
			runJobs(t, f)
			v := getReq(t, f, w.ProfA, id)
			if v.Status != "failed" || v.ErrorCode == nil || *v.ErrorCode != "ai_key_rejected" || v.ProviderCode == nil || *v.ProviderCode != c.pcode {
				t.Fatalf("rejected: %+v", v)
			}
			rec := f.do("GET", "/app/ai/requests/"+id.String(), "", w.ProfA)
			if strings.Contains(rec.Body.String(), testSecret) || strings.Contains(rec.Body.String(), "must not reach") {
				t.Fatalf("leak: %s", rec.Body)
			}
		})
	}
}

func TestKeyTestRefusedAddresses(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fakeProvider(t, f, aifake.New()) // the guarded client, insecure-local
	for _, base := range []string{"https://169.254.169.254/v1", "https://10.1.2.3/v1", "https://192.168.0.10:8443/v1"} {
		saveKey(t, f, w.ProfA, "openai", base)
		id := startTest(t, f, w.ProfA, "openai")
		runJobs(t, f)
		if v := getReq(t, f, w.ProfA, id); v.Status != "failed" || *v.ErrorCode != "ai_address_refused" {
			t.Fatalf("%s: %+v", base, v)
		}
	}
}

func TestRequestAccess(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	base := fakeProvider(t, f, aifake.New(aifake.Reply{Content: `{"ok":true}`}))

	// No key yet: 404.
	if rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ProfA); rec.Code != 404 {
		t.Fatalf("no key: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/ai/keys/mistral/test", "", w.ProfA); rec.Code != 404 {
		t.Fatalf("unknown provider: %d", rec.Code)
	}
	saveKey(t, f, w.ProfA, "openai", base)
	id := startTest(t, f, w.ProfA, "openai")

	// Another professor, an unknown id, a malformed id: 404. A student: 403.
	for _, c := range []struct {
		path string
		who  *http.Cookie
		code int
	}{
		{"/app/ai/requests/" + id.String(), w.ProfB, 404},
		{"/app/ai/requests/" + uuid.NewString(), w.ProfA, 404},
		{"/app/ai/requests/nope", w.ProfA, 404},
		{"/app/ai/requests/" + id.String(), w.StudentAC, 403},
	} {
		if rec := f.do("GET", c.path, "", c.who); rec.Code != c.code {
			t.Fatalf("GET %s: %d %s", c.path, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ProfB); rec.Code != 404 {
		t.Fatalf("B without a key: %d", rec.Code)
	}
	if rec := f.do("POST", "/app/ai/keys/openai/test", "", w.StudentAC); rec.Code != 403 {
		t.Fatalf("student: %d", rec.Code)
	}
	// Impersonation: no request started, none read.
	w.EnsureImpersonation(t)
	if rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ImpersonatingA); rec.Code != 403 || errCode(rec) != "read_only_impersonation" {
		t.Fatalf("impersonating POST: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", "/app/ai/requests/"+id.String(), "", w.ImpersonatingA); rec.Code != 404 {
		t.Fatalf("impersonating GET: %d", rec.Code)
	}

	// Three open requests at most.
	startTest(t, f, w.ProfA, "openai")
	startTest(t, f, w.ProfA, "openai")
	if rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ProfA); rec.Code != 429 || errCode(rec) != "ai_busy" {
		t.Fatalf("fourth: %d %s", rec.Code, rec.Body)
	}
	var open int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_requests WHERE owner_id = $1`, w.A.Professor.ID).Scan(&open); err != nil || open != 3 {
		t.Fatalf("rows: %d %v", open, err)
	}
	// Without a keyring: 503 (after authorization).
	off := newFixture(t, nil)
	if rec := off.do("POST", "/app/ai/keys/openai/test", "", off.w.ProfA); rec.Code != 503 {
		t.Fatalf("off POST: %d", rec.Code)
	}
	if rec := off.do("GET", "/app/ai/requests/"+id.String(), "", off.w.ProfA); rec.Code != 503 {
		t.Fatalf("off GET: %d", rec.Code)
	}
}

func TestKeyGoneMeanwhile(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	id := startTest(t, f, w.ProfA, "openai")
	if rec := f.do("DELETE", "/app/ai/keys/openai", "", w.ProfA); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	runJobs(t, f)
	if v := getReq(t, f, w.ProfA, id); v.Status != "failed" || *v.ErrorCode != CodeNoKey {
		t.Fatalf("%+v", v)
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("the provider was called")
	}
	// A key the keyring cannot open (sealed under a version it lacks).
	saveKey(t, f, w.ProfA, "openai", "")
	id = startTest(t, f, w.ProfA, "openai")
	if _, err := f.owner.Exec(ctx, `UPDATE professor_ai_keys SET key_version = 9 WHERE owner_id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	runJobs(t, f)
	if v := getReq(t, f, w.ProfA, id); v.Status != "failed" || *v.ErrorCode != CodeKeyUnreadable {
		t.Fatalf("%+v", v)
	}
}

func TestFailStale(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	stuck := startTest(t, f, w.ProfA, "openai")
	waiting := startTest(t, f, w.ProfA, "openai")
	fresh := startTest(t, f, w.ProfA, "openai")
	if _, err := f.owner.Exec(ctx, `UPDATE ai_requests SET status = 'running', started_at = now() - interval '6 minutes' WHERE id = $1`, stuck); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE ai_requests SET created_at = now() - interval '11 minutes' WHERE id = $1`, waiting); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.FailStale(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uuid.UUID]string{stuck: "failed", waiting: "failed", fresh: "queued"} {
		v := getReq(t, f, w.ProfA, id)
		if v.Status != want || (want == "failed" && *v.ErrorCode != CodeTimeout) {
			t.Fatalf("%s: %+v", id, v)
		}
	}
	if ev := doneEvents(t, f, w.A.Professor.ID); len(ev) != 2 {
		t.Fatalf("events: %v", ev)
	}
	// Their jobs, run late, call nothing and change nothing.
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`})
	runJobs(t, f)
	if n := len(fake.Requests()); n != 1 {
		t.Fatalf("provider calls: %d (only the fresh one)", n)
	}
	if v := getReq(t, f, w.ProfA, stuck); v.Status != "failed" || *v.ErrorCode != CodeTimeout {
		t.Fatalf("stuck after its job: %+v", v)
	}
	if v := getReq(t, f, w.ProfA, fresh); v.Status != "done" {
		t.Fatalf("fresh: %+v", v)
	}
}

func TestSettleAfterSweeperKeepsTimeout(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, aifake.New()))
	id := startTest(t, f, w.ProfA, "openai")
	if _, err := f.owner.Exec(ctx, `UPDATE ai_requests SET status = 'failed', error_code = 'ai_timeout', finished_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	req := dbq.AiRequest{ID: id, OwnerID: w.A.Professor.ID}
	if err := db.InTx(ctx, f.svc.pool, db.Scope{AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		return settle(ctx, tx, req, outcome{status: "done", model: "gpt-test"}, nil)
	}); err != nil {
		t.Fatal(err)
	}
	if v := getReq(t, f, w.ProfA, id); v.Status != "failed" || *v.ErrorCode != CodeTimeout {
		t.Fatalf("%+v", v)
	}
	if ev := doneEvents(t, f, w.A.Professor.ID); len(ev) != 0 {
		t.Fatalf("events: %v", ev)
	}
}

// TestResolveKeyAndOrgKey checks decision 3 and the worker's org-key path:
// the professor's own key first; the org's key only for the professor's
// class in that org with the admin's switch on, checked again at run time.
func TestResolveKeyAndOrgKey(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`, TokensIn: 3, TokensOut: 1})
	base := fakeProvider(t, f, fake)
	org := w.A.Org.ID
	prof := w.A.Professor.ID
	classA := seedClass(t, f.owner, w.A, "IA classe")
	classB := seedClass(t, f.owner, w.B, "Other org")
	if rec := f.do("PUT", "/app/admin/orgs/"+org.String()+"/ai/keys/openai", `{"key":"sk-org-KEY-0000aaaa","model":"gpt-org","base_url":"`+base+`"}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("org key: %d %s", rec.Code, rec.Body)
	}
	// The org key serves only with a budget (M9-T06a).
	if rec := f.do("PUT", "/app/admin/orgs/"+org.String()+"/ai/budget", `{"monthly_tokens":100000}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("budget: %d %s", rec.Code, rec.Body)
	}
	scope := db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor}
	resolve := func(class *uuid.UUID) (keyRef, error) {
		var k keyRef
		err := db.InTx(ctx, f.svc.pool, scope, func(tx pgx.Tx) (err error) {
			k, err = resolveKey(ctx, dbq.New(tx), prof, org, class, "openai")
			return err
		})
		return k, err
	}
	isNoKey := func(err error) bool { return errCodeOf(err) == CodeNoKey }

	// Switch off: no key, with or without a class.
	if _, err := resolve(&classA.ID); !isNoKey(err) {
		t.Fatalf("switch off: %v", err)
	}
	if _, err := resolve(nil); !isNoKey(err) {
		t.Fatalf("no class: %v", err)
	}
	setSwitch := func(on bool) {
		body := `{"org_key_enabled":false}`
		if on {
			body = `{"org_key_enabled":true}`
		}
		if rec := f.do("PUT", "/app/admin/orgs/"+org.String()+"/ai/classes/"+classA.ID.String(), body, w.AdminC); rec.Code != 200 {
			t.Fatalf("switch: %d %s", rec.Code, rec.Body)
		}
	}
	setSwitch(true)
	k, err := resolve(&classA.ID)
	if err != nil || k.source != sourceOrg || k.model != "gpt-org" || *k.classID != classA.ID {
		t.Fatalf("org key: %+v %v", k, err)
	}
	// Another org's class never serves (RLS and the org check).
	if _, err := resolve(&classB.ID); !isNoKey(err) {
		t.Fatalf("other org's class: %v", err)
	}

	// The worker's org path: runs with the org key; with the switch turned
	// off meanwhile, fails with ai_no_key.
	create := func() uuid.UUID {
		var id uuid.UUID
		if err := db.InTx(ctx, f.svc.pool, scope, func(tx pgx.Tx) error {
			k, err := resolveKey(ctx, dbq.New(tx), prof, org, &classA.ID, "openai")
			if err != nil {
				return err
			}
			r, err := f.svc.createRequest(ctx, tx, prof, newRequest{kind: KindKeyTest, provider: "openai", key: k})
			id = r.ID
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := create()
	runJobs(t, f)
	if v := getReq(t, f, w.ProfA, id); v.Status != "done" || v.Model != "gpt-org" || v.TokensIn != 3 {
		t.Fatalf("org run: %+v", v)
	}
	if last, _ := fake.Last(); last.Authorization != "Bearer sk-org-KEY-0000aaaa" {
		t.Fatalf("org key not sent: %q", last.Authorization)
	}
	id = create()
	setSwitch(false)
	runJobs(t, f)
	if v := getReq(t, f, w.ProfA, id); v.Status != "failed" || *v.ErrorCode != CodeNoKey {
		t.Fatalf("switched off meanwhile: %+v", v)
	}

	// The professor's own key wins over the org's.
	setSwitch(true)
	saveKey(t, f, w.ProfA, "openai", base)
	if k, err := resolve(&classA.ID); err != nil || k.source != sourceProfessor {
		t.Fatalf("own key first: %+v %v", k, err)
	}
}

func errCodeOf(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	return ""
}

// TestJobContextEnds: a job whose context ends during the provider call
// (shutdown, lease) returns the context's error and leaves the request
// running; its next run settles it, the first start kept for the sweeper.
func TestJobContextEnds(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`})
	jobCtx, cancel := context.WithCancel(ctx)
	var hang atomic.Bool
	hang.Store(true)
	release := make(chan struct{})
	h := http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if hang.Load() {
			cancel()
			select {
			case <-r.Context().Done():
			case <-release:
			}
			return
		}
		fake.ServeHTTP(rw, r)
	})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, h))
	t.Cleanup(func() { close(release) }) // before the server's Close (cleanups run last first)
	id := startTest(t, f, w.ProfA, "openai")
	var payload []byte
	if err := f.owner.QueryRow(ctx, `DELETE FROM jobs WHERE kind = $1 RETURNING payload`, KindRequest).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	job := jobs.Job{Kind: KindRequest, Payload: payload, Attempt: 1}
	if err := f.svc.RequestHandler()(jobCtx, job); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run: %v", err)
	}
	var started time.Time
	if err := f.owner.QueryRow(ctx, `SELECT started_at FROM ai_requests WHERE id = $1 AND status = 'running'`, id).Scan(&started); err != nil {
		t.Fatalf("still running: %v", err)
	}
	hang.Store(false)
	if err := f.svc.RequestHandler()(ctx, job); err != nil {
		t.Fatal(err)
	}
	var again time.Time
	if err := f.owner.QueryRow(ctx, `SELECT started_at FROM ai_requests WHERE id = $1 AND status = 'done'`, id).Scan(&again); err != nil || !again.Equal(started) {
		t.Fatalf("rerun: %v %v %v", again, started, err)
	}
}

// TestOpenBoundUnderConcurrency: parallel key tests never pass the bound.
func TestOpenBoundUnderConcurrency(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, aifake.New()))
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Go(func() { codes[i] = f.do("POST", "/app/ai/keys/openai/test", "", w.ProfA).Code })
	}
	wg.Wait()
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM ai_requests WHERE owner_id = $1`, w.A.Professor.ID).Scan(&n); err != nil || n != maxOpenRequests {
		t.Fatalf("rows %d (codes %v) %v", n, codes, err)
	}
}

// ---- the admin's org-key test (AI-T01) ----

// startOrgTest asks for an org-key test as c and returns the request id.
func startOrgTest(t *testing.T, f fixture, c *http.Cookie, org uuid.UUID, prov string) uuid.UUID {
	t.Helper()
	rec := f.do("POST", "/app/admin/orgs/"+org.String()+"/ai/keys/"+prov+"/test", "", c)
	if rec.Code != http.StatusAccepted || strings.Contains(rec.Body.String(), testSecret) {
		t.Fatalf("org test %s: %d %s", prov, rec.Code, rec.Body)
	}
	var b struct {
		ID     uuid.UUID
		Status string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Status != "queued" {
		t.Fatalf("org test answer: %s", rec.Body)
	}
	return b.ID
}

func saveOrgKey(t *testing.T, f fixture, org uuid.UUID, prov, baseURL string) {
	t.Helper()
	body := `{"key":"` + testSecret + `","model":"gpt-org"`
	if baseURL != "" {
		body += `,"base_url":"` + baseURL + `"`
	}
	if rec := f.do("PUT", "/app/admin/orgs/"+org.String()+"/ai/keys/"+prov, body+"}", f.w.AdminC); rec.Code != 200 {
		t.Fatalf("save org %s: %d %s", prov, rec.Code, rec.Body)
	}
}

func getAdminReq(t *testing.T, f fixture, c *http.Cookie, id uuid.UUID) RequestView {
	t.Helper()
	rec := f.do("GET", "/app/admin/ai/requests/"+id.String(), "", c)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), testSecret) || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("admin get: %d %s", rec.Code, rec.Body)
	}
	var v RequestView
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// otherAdmin is a second platform admin with a session.
func otherAdmin(t *testing.T, f fixture) *http.Cookie {
	t.Helper()
	acc, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RolePlatformAdmin, Email: "admin2@world.test", DisplayName: "Admin 2"})
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.as.StartSession(ctx, acc, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

func TestOrgKeyTest(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New(aifake.Reply{Content: `{"ok":true}`, TokensIn: 12, TokensOut: 3})
	base := fakeProvider(t, f, fake)
	orgA := w.A.Org.ID

	// No org key for the provider, an unknown provider, an unknown org: 404.
	for _, path := range []string{
		"/app/admin/orgs/" + orgA.String() + "/ai/keys/openai/test",
		"/app/admin/orgs/" + orgA.String() + "/ai/keys/mistral/test",
		"/app/admin/orgs/" + uuid.NewString() + "/ai/keys/openai/test",
		"/app/admin/orgs/nope/ai/keys/openai/test",
	} {
		if rec := f.do("POST", path, "", w.AdminC); rec.Code != 404 {
			t.Fatalf("POST %s: %d %s", path, rec.Code, rec.Body)
		}
	}
	saveOrgKey(t, f, orgA, "openai", base)

	// No budget set (0): the test still runs; it is the admin's request.
	id := startOrgTest(t, f, w.AdminC, orgA, "openai")
	if v := getAdminReq(t, f, w.AdminC, id); v.Status != "queued" || v.Kind != KindKeyTest || v.Model != "gpt-org" || v.Provider != "openai" {
		t.Fatalf("queued: %+v", v)
	}
	var payload, source string
	var owner uuid.UUID
	var keyOrg *uuid.UUID
	var class *uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT payload::text FROM jobs WHERE kind = $1`, KindRequest).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, testSecret) || !strings.Contains(payload, id.String()) || !strings.Contains(payload, orgA.String()) {
		t.Fatalf("payload: %s", payload)
	}
	if err := f.owner.QueryRow(ctx, `SELECT owner_id, key_source, key_org_id, class_id FROM ai_requests WHERE id = $1`, id).Scan(&owner, &source, &keyOrg, &class); err != nil {
		t.Fatal(err)
	}
	if owner != w.Admin.ID || source != "org" || keyOrg == nil || *keyOrg != orgA || class != nil {
		t.Fatalf("row: %v %s %v %v", owner, source, keyOrg, class)
	}
	runJobs(t, f)
	v := getAdminReq(t, f, w.AdminC, id)
	if v.Status != "done" || v.ErrorCode != nil || v.TokensIn != 12 || v.TokensOut != 3 || v.FinishedAt == nil {
		t.Fatalf("done: %+v", v)
	}
	last, _ := fake.Last()
	if last.Authorization != "Bearer "+testSecret || !strings.Contains(string(last.Body), `"gpt-org"`) {
		t.Fatalf("sent: %q %s", last.Authorization, last.Body)
	}
	if ev := doneEvents(t, f, w.Admin.ID); len(ev) != 1 || ev[0] != id.String() {
		t.Fatalf("events: %v", ev)
	}
	var row string
	if err := f.owner.QueryRow(ctx, `SELECT row_to_json(r)::text FROM ai_requests r WHERE id = $1`, id).Scan(&row); err != nil || strings.Contains(row, testSecret) {
		t.Fatalf("row: %s %v", row, err)
	}
	if strings.Contains(auditText(t, f), testSecret) {
		t.Fatal("key in the audit")
	}

	// A rejected key: failed with the provider's code.
	fake.Push(aifake.Reply{Status: 401, ErrorCode: "invalid_api_key"})
	rid := startOrgTest(t, f, w.AdminC, orgA, "openai")
	runJobs(t, f)
	if v := getAdminReq(t, f, w.AdminC, rid); v.Status != "failed" || v.ErrorCode == nil || *v.ErrorCode != "ai_key_rejected" ||
		v.ProviderCode == nil || *v.ProviderCode != "invalid_api_key" {
		t.Fatalf("rejected: %+v", v)
	}

	// Ownership: another admin, a professor (their route), an unknown or
	// malformed id: 404. The admin reads no professor's request.
	admin2 := otherAdmin(t, f)
	for _, c := range []struct {
		path string
		who  *http.Cookie
	}{
		{"/app/admin/ai/requests/" + id.String(), admin2},
		{"/app/ai/requests/" + id.String(), w.ProfA},
		{"/app/admin/ai/requests/" + uuid.NewString(), w.AdminC},
		{"/app/admin/ai/requests/nope", w.AdminC},
	} {
		if rec := f.do("GET", c.path, "", c.who); rec.Code != 404 || strings.Contains(rec.Body.String(), "gpt-org") {
			t.Fatalf("GET %s: %d %s", c.path, rec.Code, rec.Body)
		}
	}
	saveKey(t, f, w.ProfA, "openai", base)
	pid := startTest(t, f, w.ProfA, "openai")
	if rec := f.do("GET", "/app/admin/ai/requests/"+pid.String(), "", w.AdminC); rec.Code != 404 {
		t.Fatalf("admin reads a professor's request: %d", rec.Code)
	}
	// Org A's key is not org B's: B has none, 404.
	if rec := f.do("POST", "/app/admin/orgs/"+w.B.Org.ID.String()+"/ai/keys/openai/test", "", w.AdminC); rec.Code != 404 {
		t.Fatalf("B without a key: %d", rec.Code)
	}

	// Students, professors and an impersonating admin: 403 on both routes.
	for _, c := range []*http.Cookie{w.StudentAC, w.ProfA, w.ImpersonatingA} {
		if rec := f.do("POST", "/app/admin/orgs/"+orgA.String()+"/ai/keys/openai/test", "", c); rec.Code != 403 {
			t.Fatalf("POST as non-admin: %d %s", rec.Code, rec.Body)
		}
		if rec := f.do("GET", "/app/admin/ai/requests/"+id.String(), "", c); rec.Code != 403 {
			t.Fatalf("GET as non-admin: %d %s", rec.Code, rec.Body)
		}
	}

	// The admin's own bounds: three open at most; a professor's count is
	// not touched by the admin's tests.
	startOrgTest(t, f, w.AdminC, orgA, "openai")
	startOrgTest(t, f, w.AdminC, orgA, "openai")
	startOrgTest(t, f, w.AdminC, orgA, "openai")
	if rec := f.do("POST", "/app/admin/orgs/"+orgA.String()+"/ai/keys/openai/test", "", w.AdminC); rec.Code != 429 || errCode(rec) != "ai_busy" {
		t.Fatalf("fourth: %d %s", rec.Code, rec.Body)
	}
	startTest(t, f, w.ProfA, "openai")

	// AI off: 503 after authorization.
	off := newFixture(t, nil)
	if rec := off.do("POST", "/app/admin/orgs/"+off.w.A.Org.ID.String()+"/ai/keys/openai/test", "", off.w.AdminC); rec.Code != 503 || errCode(rec) != "ai_unavailable" {
		t.Fatalf("off POST: %d %s", rec.Code, rec.Body)
	}
	if rec := off.do("GET", "/app/admin/ai/requests/"+id.String(), "", off.w.AdminC); rec.Code != 503 {
		t.Fatalf("off GET: %d", rec.Code)
	}
	if rec := off.do("POST", "/app/admin/orgs/"+off.w.A.Org.ID.String()+"/ai/keys/openai/test", "", off.w.StudentAC); rec.Code != 403 {
		t.Fatalf("off student: %d", rec.Code)
	}
}

// The worker opens an org key with no class only for a key test whose
// owner is still an active platform admin, and only in the key's org.
func TestOrgKeyTestRecheckedAtRun(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`})
	base := fakeProvider(t, f, fake)
	orgA := w.A.Org.ID
	saveOrgKey(t, f, orgA, "openai", base)

	failedWith := func(id uuid.UUID, code string) {
		t.Helper()
		if v := getAdminReq(t, f, w.AdminC, id); v.Status != "failed" || v.ErrorCode == nil || *v.ErrorCode != code {
			t.Fatalf("want %s: %+v", code, v)
		}
	}
	// The key deleted meanwhile: ai_no_key.
	id := startOrgTest(t, f, w.AdminC, orgA, "openai")
	if rec := f.do("DELETE", "/app/admin/orgs/"+orgA.String()+"/ai/keys/openai", "", w.AdminC); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	runJobs(t, f)
	failedWith(id, CodeNoKey)

	// The admin disabled meanwhile: ai_no_key, no call.
	saveOrgKey(t, f, orgA, "openai", base)
	id = startOrgTest(t, f, w.AdminC, orgA, "openai")
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	runJobs(t, f)
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE id = $1`, w.Admin.ID); err != nil {
		t.Fatal(err)
	}
	failedWith(id, CodeNoKey)

	// A payload naming another org: ai_no_key.
	id = startOrgTest(t, f, w.AdminC, orgA, "openai")
	if _, err := f.owner.Exec(ctx, `UPDATE jobs SET payload = jsonb_set(payload, '{org_id}', to_jsonb($1::text)) WHERE kind = $2`, w.B.Org.ID.String(), KindRequest); err != nil {
		t.Fatal(err)
	}
	runJobs(t, f)
	failedWith(id, CodeNoKey)

	// A classless org-key row of another kind, or owned by a professor,
	// never opens the key.
	k, err := dbq.New(f.owner).GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: orgA, Provider: "openai"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		owner uuid.UUID
		kind  string
	}{{w.Admin.ID, KindGenerate}, {w.A.Professor.ID, KindKeyTest}} {
		rid := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, key_org_id, kind, key_source, key_id, provider, model)
			VALUES ($1, $2, $3, $4, 'org', $5, 'openai', 'gpt-org')`, rid, c.owner, orgA, c.kind, k.ID); err != nil {
			t.Fatal(err)
		}
		pl, _ := json.Marshal(requestPayload{RequestID: rid, OwnerID: c.owner, OrgID: &orgA})
		if err := f.svc.RequestHandler()(ctx, jobs.Job{Kind: KindRequest, Payload: pl}); err != nil {
			t.Fatal(err)
		}
		var code *string
		if err := f.owner.QueryRow(ctx, `SELECT error_code FROM ai_requests WHERE id = $1`, rid).Scan(&code); err != nil || code == nil || *code != CodeNoKey {
			t.Fatalf("%v %s: %v %v", c.owner, c.kind, code, err)
		}
	}
	if n := len(fake.Requests()); n != 0 {
		t.Fatalf("provider called %d times", n)
	}
}

// The org's budget used up refuses a professor's org-key request but not
// the admin's test, whose tokens count in the org's usage under the
// admin's name.
func TestOrgKeyTestBudgetAndUsage(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`, TokensIn: 7, TokensOut: 2})
	base := fakeProvider(t, f, fake)
	org, prof := w.A.Org.ID, w.A.Professor.ID
	admin := "/app/admin/orgs/" + org.String() + "/ai"
	saveOrgKey(t, f, org, "openai", base)
	class := seedClass(t, f.owner, w.A, "Budget")
	if rec := f.do("PUT", admin+"/classes/"+class.ID.String(), `{"org_key_enabled":true}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", admin+"/budget", `{"monthly_tokens":100}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("budget: %d %s", rec.Code, rec.Body)
	}
	insertReq(t, f, prof, &org, &class.ID, "openai", thisMonth(), 60, 40)

	// A professor's org-key request: refused.
	err := db.InTx(ctx, f.svc.pool, db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		k, err := resolveKey(ctx, dbq.New(tx), prof, org, &class.ID, "openai")
		if err != nil {
			return err
		}
		_, err = f.svc.createRequest(ctx, tx, prof, newRequest{kind: KindKeyTest, provider: "openai", key: k})
		return err
	})
	if errCodeOf(err) != CodeBudgetReached {
		t.Fatalf("professor past the budget: %v", err)
	}
	// The admin's test: accepted and run.
	id := startOrgTest(t, f, w.AdminC, org, "openai")
	runJobs(t, f)
	if v := getAdminReq(t, f, w.AdminC, id); v.Status != "done" || v.TokensIn != 7 || v.TokensOut != 2 {
		t.Fatalf("admin test: %+v", v)
	}

	rec := f.do("GET", admin+"/usage", "", w.AdminC)
	if rec.Code != 200 {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body)
	}
	var u struct {
		Rows      []OrgUsageRow
		TokensIn  int64 `json:"tokens_in"`
		TokensOut int64 `json:"tokens_out"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, r := range u.Rows {
		if r.ProfessorID == w.Admin.ID {
			found = true
			if r.ProfessorName != w.Admin.DisplayName || r.Requests != 1 || r.TokensIn != 7 || r.TokensOut != 2 {
				t.Fatalf("admin row: %+v", r)
			}
		}
	}
	if !found || u.TokensIn != 67 || u.TokensOut != 42 {
		t.Fatalf("usage: %s", rec.Body)
	}
}
