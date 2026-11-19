package ai

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/ai/aifake"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// insertReq writes a settled request row directly (owner pool), as if made
// at created.
func insertReq(t *testing.T, f fixture, owner uuid.UUID, keyOrg, class *uuid.UUID, prov string, created time.Time, in, out int) {
	t.Helper()
	src := sourceProfessor
	if keyOrg != nil {
		src = sourceOrg
	}
	_, err := f.owner.Exec(ctx, `INSERT INTO ai_requests (id, owner_id, key_org_id, class_id, kind, key_source, key_id, provider, model, status, tokens_in, tokens_out, created_at, finished_at)
		VALUES ($1, $2, $3, $4, 'key_test', $5, $6, $7, 'm', 'done', $8, $9, $10, $10)`,
		db.NewID(), owner, keyOrg, class, src, uuid.New(), prov, in, out, created)
	if err != nil {
		t.Fatal(err)
	}
}

// thisMonth is a time earlier this month (Africa/Casablanca) but over a
// minute ago when the month allows it; lastMonth is in the month before.
func thisMonth() time.Time {
	start, _ := monthOf(time.Now(), platformZone)
	t := time.Now().Add(-2 * time.Minute)
	if t.Before(start) {
		return start
	}
	return t
}

func lastMonth() time.Time {
	start, _ := monthOf(time.Now(), platformZone)
	return start.Add(-time.Hour)
}

func TestMonthlyCap(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	f.svc.WithLimits(Limits{MonthlyRequests: 3, PerMinute: 100})
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	prof := w.A.Professor.ID
	insertReq(t, f, prof, nil, nil, "openai", thisMonth(), 1, 1)
	insertReq(t, f, prof, nil, nil, "openai", thisMonth(), 1, 1)
	insertReq(t, f, prof, nil, nil, "openai", lastMonth(), 1, 1) // another month
	insertReq(t, f, w.B.Professor.ID, nil, nil, "openai", thisMonth(), 1, 1)

	startTest(t, f, w.ProfA, "openai") // the 3rd this month
	rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ProfA)
	if rec.Code != http.StatusTooManyRequests || errCode(rec) != CodeCapReached {
		t.Fatalf("4th: %d %s", rec.Code, rec.Body)
	}
	// Failed and settled requests count too: the cap holds after the jobs run.
	runJobs(t, f)
	if rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ProfA); errCode(rec) != CodeCapReached {
		t.Fatalf("after run: %d %s", rec.Code, rec.Body)
	}
}

func TestPerMinuteLimit(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	f.svc.WithLimits(Limits{MonthlyRequests: 100, PerMinute: 2})
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`})
	saveKey(t, f, w.ProfA, "openai", fakeProvider(t, f, fake))
	prof := w.A.Professor.ID
	insertReq(t, f, prof, nil, nil, "openai", time.Now().Add(-30*time.Second), 1, 1)
	insertReq(t, f, prof, nil, nil, "openai", time.Now().Add(-2*time.Minute), 1, 1) // outside the minute

	startTest(t, f, w.ProfA, "openai")
	rec := f.do("POST", "/app/ai/keys/openai/test", "", w.ProfA)
	if rec.Code != http.StatusTooManyRequests || errCode(rec) != CodeRateLimited {
		t.Fatalf("3rd in a minute: %d %s", rec.Code, rec.Body)
	}
}

func TestOrgBudget(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	fake := aifake.New()
	fake.SetDefault(aifake.Reply{Content: `{"ok":true}`, TokensIn: 3, TokensOut: 1})
	base := fakeProvider(t, f, fake)
	org := w.A.Org.ID
	prof := w.A.Professor.ID
	class := seedClass(t, f.owner, w.A, "Budget")
	admin := "/app/admin/orgs/" + org.String() + "/ai"
	if rec := f.do("PUT", admin+"/keys/openai", `{"key":"sk-org-KEY-0000aaaa","model":"gpt-org","base_url":"`+base+`"}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("org key: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", admin+"/classes/"+class.ID.String(), `{"org_key_enabled":true}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("switch: %d %s", rec.Code, rec.Body)
	}
	scope := db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor}
	create := func() error {
		return db.InTx(ctx, f.svc.pool, scope, func(tx pgx.Tx) error {
			k, err := resolveKey(ctx, dbq.New(tx), prof, org, &class.ID, "openai")
			if err != nil {
				return err
			}
			_, err = f.svc.createRequest(ctx, tx, prof, newRequest{kind: KindKeyTest, provider: "openai", key: k})
			return err
		})
	}
	// No budget (0): the org key serves nothing.
	if err := create(); errCodeOf(err) != CodeBudgetReached {
		t.Fatalf("budget 0: %v", err)
	}
	setBudget := func(n string) {
		t.Helper()
		if rec := f.do("PUT", admin+"/budget", `{"monthly_tokens":`+n+`}`, w.AdminC); rec.Code != 200 {
			t.Fatalf("budget %s: %d %s", n, rec.Code, rec.Body)
		}
	}
	setBudget("100")
	// Last month's tokens and the professor's own-key tokens do not count.
	insertReq(t, f, prof, &org, &class.ID, "openai", lastMonth(), 500, 500)
	insertReq(t, f, prof, nil, nil, "openai", thisMonth(), 500, 500)
	if err := create(); err != nil {
		t.Fatalf("under budget: %v", err)
	}
	// Another professor used the org's key up this month (every
	// professor's tokens count).
	insertReq(t, f, w.B.Professor.ID, &org, nil, "openai", thisMonth(), 60, 40)
	if err := create(); errCodeOf(err) != CodeBudgetReached {
		t.Fatalf("used up: %v", err)
	}
	setBudget("1000")
	if err := create(); err != nil {
		t.Fatalf("raised: %v", err)
	}

	// The definer refuses a caller outside the org's scope (fails closed).
	err := db.InTx(ctx, f.svc.pool, db.Scope{OrgID: w.B.Org.ID, AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).OrgAITokensSince(ctx, dbq.OrgAITokensSinceParams{OrgID: org, Since: lastMonth()})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "not in the org's scope") {
		t.Fatalf("other org's scope: %v", err)
	}

	// Validation and audit (the number only).
	for _, b := range []string{`{}`, `{"monthly_tokens":-1}`, `{"monthly_tokens":1000000000001}`, `{"monthly_tokens":1.5}`} {
		if rec := f.do("PUT", admin+"/budget", b, w.AdminC); rec.Code != 400 {
			t.Fatalf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	if a := auditText(t, f); !strings.Contains(a, `ai.budget_changed {"monthly_tokens": 1000}`) {
		t.Fatalf("audit: %s", a)
	}
	// A professor cannot set it.
	if rec := f.do("PUT", admin+"/budget", `{"monthly_tokens":5}`, w.ProfA); rec.Code != http.StatusForbidden {
		t.Fatalf("professor: %d", rec.Code)
	}
}

func TestUsage(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	org := w.A.Org.ID
	prof := w.A.Professor.ID
	class := seedClass(t, f.owner, w.A, "Usage")
	// The professor's own OpenAI key with both prices; Anthropic with one.
	if rec := f.do("PUT", "/app/ai/keys/openai", `{"key":"sk-own-1234abcd","model":"gpt-x","price_in_per_mtok":2.5,"price_out_per_mtok":10}`, w.ProfA); rec.Code != 200 {
		t.Fatalf("key: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/ai/keys/anthropic", `{"key":"sk-ant-1234abcd","model":"claude-x","price_in_per_mtok":3}`, w.ProfA); rec.Code != 200 {
		t.Fatalf("key: %d %s", rec.Code, rec.Body)
	}
	insertReq(t, f, prof, nil, nil, "openai", thisMonth(), 1_000_000, 100_000)
	insertReq(t, f, prof, nil, nil, "openai", thisMonth(), 1_000_000, 100_000)
	insertReq(t, f, prof, nil, nil, "anthropic", thisMonth(), 10, 5)
	insertReq(t, f, prof, &org, &class.ID, "openai", thisMonth(), 70, 30)
	insertReq(t, f, prof, nil, nil, "openai", lastMonth(), 7, 7)
	insertReq(t, f, w.B.Professor.ID, nil, nil, "openai", thisMonth(), 9, 9)

	rec := f.do("GET", "/app/ai/usage", "", w.ProfA)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("usage: %d %s", rec.Code, rec.Body)
	}
	var u OwnUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil {
		t.Fatal(err)
	}
	if u.Requests != 4 || u.TokensIn != 2_000_080 || u.TokensOut != 200_035 || len(u.Rows) != 3 || u.MonthlyRequests != 300 || u.PerMinute != 10 {
		t.Fatalf("usage: %+v", u)
	}
	byKey := map[string]UsageRow{}
	for _, r := range u.Rows {
		byKey[r.Provider+"/"+r.KeySource] = r
	}
	// 2M in at 2.5 + 200k out at 10 = 5 + 2 = 7 USD.
	if r := byKey["openai/professor"]; r.Requests != 2 || r.EstimateUSD == nil || *r.EstimateUSD != 7 {
		t.Fatalf("openai own: %+v", r)
	}
	if r := byKey["openai/org"]; r.Requests != 1 || r.TokensIn != 70 || r.EstimateUSD != nil {
		t.Fatalf("openai org: %+v", r)
	}
	if r := byKey["anthropic/professor"]; r.EstimateUSD != nil {
		t.Fatalf("one price, no estimate: %+v", r)
	}
	// Last month; bad and future months.
	prev := lastMonth().In(platformZone).Format("2006-01")
	rec = f.do("GET", "/app/ai/usage?month="+prev, "", w.ProfA)
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || u.Requests != 1 || u.TokensIn != 7 || u.Month != prev {
		t.Fatalf("last month: %s", rec.Body)
	}
	next := time.Now().In(platformZone).AddDate(0, 1, 0).Format("2006-01")
	for _, m := range []string{"2026-13", "2025-12", "x", "2026-1", next} {
		if rec := f.do("GET", "/app/ai/usage?month="+m, "", w.ProfA); rec.Code != 400 || errCode(rec) != "invalid_month" {
			t.Fatalf("month %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	// Another professor sees only theirs; a student is refused.
	rec = f.do("GET", "/app/ai/usage", "", w.ProfB)
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || u.Requests != 1 {
		t.Fatalf("prof B: %s", rec.Body)
	}
	if rec := f.do("GET", "/app/ai/usage", "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Fatalf("student: %d", rec.Code)
	}

	// The admin's org usage: the org key's rows only, by professor.
	if rec := f.do("PUT", "/app/admin/orgs/"+org.String()+"/ai/keys/openai", `{"key":"sk-org-KEY-0000aaaa","model":"gpt-org","price_in_per_mtok":1,"price_out_per_mtok":1}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("org key: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/admin/orgs/"+org.String()+"/ai/budget", `{"monthly_tokens":5000}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("budget: %d", rec.Code)
	}
	rec = f.do("GET", "/app/admin/orgs/"+org.String()+"/ai/usage", "", w.AdminC)
	var ou OrgUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &ou); err != nil || rec.Code != 200 {
		t.Fatalf("org usage: %d %s", rec.Code, rec.Body)
	}
	if ou.MonthlyTokens != 5000 || ou.Requests != 1 || len(ou.Rows) != 1 || ou.Rows[0].ProfessorID != prof || ou.Rows[0].ProfessorName == "" ||
		ou.Rows[0].EstimateUSD == nil || *ou.Rows[0].EstimateUSD != 0.0001 {
		t.Fatalf("org usage: %+v", ou)
	}
	// Org B shows none of org A's.
	rec = f.do("GET", "/app/admin/orgs/"+w.B.Org.ID.String()+"/ai/usage", "", w.AdminC)
	if err := json.Unmarshal(rec.Body.Bytes(), &ou); err != nil || ou.Requests != 0 || ou.MonthlyTokens != 0 {
		t.Fatalf("org B: %s", rec.Body)
	}
	if rec := f.do("GET", "/app/admin/orgs/"+org.String()+"/ai/usage", "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Fatalf("professor on admin usage: %d", rec.Code)
	}
}

func TestKeyPrices(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	if rec := f.do("PUT", "/app/ai/keys/openai", `{"key":"sk-own-1234abcd","model":"gpt-x","price_in_per_mtok":0.07505,"price_out_per_mtok":0}`, w.ProfA); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	k := keysOf(t, f.do("GET", "/app/ai/keys", "", w.ProfA))[0]
	if k.PriceInPerMtok == nil || *k.PriceInPerMtok != 0.0751 || k.PriceOutPerMtok == nil || *k.PriceOutPerMtok != 0 {
		t.Fatalf("prices: %+v", k)
	}
	// Left out on a later save (like the key): kept.
	if rec := f.do("PUT", "/app/ai/keys/openai", `{"model":"gpt-y"}`, w.ProfA); rec.Code != 200 {
		t.Fatalf("resave: %d %s", rec.Code, rec.Body)
	}
	if k := keysOf(t, f.do("GET", "/app/ai/keys", "", w.ProfA))[0]; k.PriceInPerMtok == nil || *k.PriceInPerMtok != 0.0751 || k.PriceOutPerMtok == nil {
		t.Fatalf("kept: %+v", k)
	}
	// null clears one, the other kept.
	if rec := f.do("PUT", "/app/ai/keys/openai", `{"model":"gpt-y","price_in_per_mtok":null}`, w.ProfA); rec.Code != 200 {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body)
	}
	if k := keysOf(t, f.do("GET", "/app/ai/keys", "", w.ProfA))[0]; k.PriceInPerMtok != nil || k.PriceOutPerMtok == nil || *k.PriceOutPerMtok != 0 {
		t.Fatalf("cleared: %+v", k)
	}
	for _, b := range []string{`"price_in_per_mtok":-1`, `"price_out_per_mtok":100001`, `"price_in_per_mtok":"1"`} {
		if rec := f.do("PUT", "/app/ai/keys/openai", `{"model":"gpt-x",`+b+`}`, w.ProfA); rec.Code != 400 {
			t.Fatalf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}
	if rec := f.do("PUT", "/app/admin/orgs/"+w.A.Org.ID.String()+"/ai/keys/gemini", `{"key":"AIza-org-12345678","model":"gemini-x","price_in_per_mtok":0.1,"price_out_per_mtok":0.4}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("org: %d %s", rec.Code, rec.Body)
	}
	k = keysOf(t, f.do("GET", "/app/admin/orgs/"+w.A.Org.ID.String()+"/ai/keys", "", w.AdminC))[0]
	if k.PriceInPerMtok == nil || *k.PriceInPerMtok != 0.1 || *k.PriceOutPerMtok != 0.4 {
		t.Fatalf("org prices: %+v", k)
	}
}

// The budget's month is the org's zone, not the platform's: in an org on
// UTC+14 a request made just after its month began counts, one just before
// does not (Casablanca's month begins 14 hours later).
func TestOrgBudgetMonthInOrgZone(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	org := w.A.Org.ID
	prof := w.A.Professor.ID
	zone := mustZone("Pacific/Kiritimati")
	start, _ := monthOf(time.Now(), zone)
	if time.Since(start) < 5*time.Minute {
		t.Skip("the org's month has just begun")
	}
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET timezone = 'Pacific/Kiritimati' WHERE id = $1`, org); err != nil {
		t.Fatal(err)
	}
	class := seedClass(t, f.owner, w.A, "Zone")
	admin := "/app/admin/orgs/" + org.String() + "/ai"
	if rec := f.do("PUT", admin+"/keys/openai", `{"key":"sk-org-KEY-0000aaaa","model":"gpt-org"}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("org key: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", admin+"/classes/"+class.ID.String(), `{"org_key_enabled":true}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("switch: %d", rec.Code)
	}
	if rec := f.do("PUT", admin+"/budget", `{"monthly_tokens":100}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("budget: %d", rec.Code)
	}
	insertReq(t, f, prof, &org, &class.ID, "openai", start.Add(-time.Minute), 500, 500) // the org's last month
	scope := db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor}
	create := func() error {
		return db.InTx(ctx, f.svc.pool, scope, func(tx pgx.Tx) error {
			k, err := resolveKey(ctx, dbq.New(tx), prof, org, &class.ID, "openai")
			if err != nil {
				return err
			}
			_, err = f.svc.createRequest(ctx, tx, prof, newRequest{kind: KindKeyTest, provider: "openai", key: k})
			return err
		})
	}
	if err := create(); err != nil {
		t.Fatalf("before the org's month: %v", err)
	}
	insertReq(t, f, prof, &org, &class.ID, "openai", start.Add(time.Minute), 60, 40) // the org's month
	if err := create(); errCodeOf(err) != CodeBudgetReached {
		t.Fatalf("in the org's month: %v", err)
	}
	// The admin's page counts the same month.
	rec := f.do("GET", admin+"/usage", "", w.AdminC)
	var ou OrgUsage
	if err := json.Unmarshal(rec.Body.Bytes(), &ou); err != nil || ou.TokensIn != 60 || ou.Month != start.Format("2006-01") {
		t.Fatalf("org usage: %s", rec.Body)
	}
}
