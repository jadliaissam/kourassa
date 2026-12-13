package mcp_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
)

// awayFromMinuteEnd waits out the last seconds of a minute, so a test's
// calls fall in one minute window.
func awayFromMinuteEnd() {
	if s := time.Now().Second(); s >= 50 {
		time.Sleep(time.Duration(61-s) * time.Second)
	}
}

func refusal(t *testing.T, c *client, tool string, args map[string]any) map[string]any {
	t.Helper()
	code, text := c.fail(tool, args)
	if code != "rate_limited" || !strings.Contains(text, "retry_after_s") {
		t.Fatalf("%s: %s %s", tool, code, text)
	}
	return nil
}

// The minute limit (an override of the global one), no alert for it, the
// refusal's audit once per window, the RateLimit headers and the day's
// usage.
func TestMinuteLimitAlertsAndUsage(t *testing.T) {
	f := newFixture(t)
	prof, org := f.w.A.Professor.ID, f.w.A.Org.ID
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, calls_per_minute) VALUES ($1, 5)`, prof)
	tok := f.token(prof, org)
	c := f.modern(tok)
	awayFromMinuteEnd()
	for i := 1; i <= 5; i++ {
		rec, body := c.rpc("tools/call", map[string]any{"name": "me_get", "arguments": map[string]any{}})
		if body["result"].(map[string]any)["isError"] != false {
			t.Fatalf("call %d: %s", i, rec.Body)
		}
		if p := rec.Header().Get("RateLimit-Policy"); !strings.Contains(p, `"minute";q=5;w=60`) {
			t.Errorf("policy %q", p)
		}
		if r := rec.Header().Get("RateLimit"); !strings.Contains(r, `"minute";r=`+strconv.Itoa(5-i)) {
			t.Errorf("call %d: RateLimit %q", i, r)
		}
	}
	refusal(t, c, "classes_list", map[string]any{})
	refusal(t, c, "me_get", nil)
	// Resources and prompts count too; their refusal is a JSON-RPC error.
	if _, body := c.rpc("resources/read", map[string]any{"uri": "kourassa://classes/00000000-0000-7000-8000-000000000000"}); rpcCode(body) != -32010 {
		t.Errorf("resources/read: %v", body)
	}
	// Other methods are not counted (only the protocol ceiling applies).
	c.result("tools/list", nil)
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.rate_limited' AND meta->>'window' = 'minute' AND meta->>'via' = 'mcp'`); n != 1 {
		t.Errorf("rate_limited audits: %d", n)
	}
	// No alert on the minute window, neither at the warning nor refused.
	if n := f.scalar(`SELECT count(*) FROM mcp_alerts WHERE account_id = $1`, prof); n != 0 {
		t.Errorf("minute alerts: %d", n)
	}
	// The day's usage: one row per tool, refusals counted apart.
	for tool, want := range map[string][2]int{"me_get": {6, 1}, "classes_list": {1, 1}, "resources/read": {1, 1}} {
		calls := f.scalar(`SELECT coalesce(sum(calls), 0) FROM mcp_usage_daily WHERE account_id = $1 AND tool = $2 AND org_id = $3 AND provider_id = $4`,
			prof, tool, org, claudeProvider)
		refused := f.scalar(`SELECT coalesce(sum(refused), 0) FROM mcp_usage_daily WHERE account_id = $1 AND tool = $2`, prof, tool)
		if calls != want[0] || refused != want[1] {
			t.Errorf("%s: %d calls %d refused", tool, calls, refused)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_usage_daily WHERE day = (now() AT TIME ZONE 'Africa/Casablanca')::date`); n != 3 {
		t.Errorf("%d usage rows today", n)
	}
	// An error is counted as one.
	f.exec(`DELETE FROM mcp_usage`)
	c.fail("class_get", map[string]any{"class_id": "00000000-0000-7000-8000-000000000000"})
	if n := f.scalar(`SELECT errors FROM mcp_usage_daily WHERE tool = 'class_get'`); n != 1 {
		t.Errorf("errors: %d", n)
	}
}

// The sliding minute carries the previous minute's calls.
func TestSlidingMinute(t *testing.T) {
	f := newFixture(t)
	prof := f.w.A.Professor.ID
	f.exec(`UPDATE mcp_settings SET calls_per_minute = 10`)
	c := f.modern(f.token(prof, f.w.A.Org.ID))
	awayFromMinuteEnd()
	f.exec(`INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'minute', date_trunc('minute', now()) - interval '1 minute', 1000)`, prof)
	refusal(t, c, "me_get", nil)
	f.exec(`DELETE FROM mcp_usage`)
	c.ok("me_get", nil)
}

// The day limit (Casablanca day), a limit of 0, and the global limit when
// there is no override.
func TestDayAndZeroLimits(t *testing.T) {
	f := newFixture(t)
	prof := f.w.A.Professor.ID
	c := f.modern(f.token(prof, f.w.A.Org.ID))
	f.exec(`UPDATE mcp_settings SET calls_per_day = 5`)
	alerts := func(kind string) int {
		return f.scalar(`SELECT count(*) FROM mcp_alerts WHERE account_id = $1 AND limit_name = 'day' AND kind = $2 AND limit_value = 5`, prof, kind)
	}
	// The warning at 80% (the 4th call), once per window; the 5th call is
	// still allowed and is not "reached".
	for i := 1; i <= 5; i++ {
		c.ok("me_get", nil)
		if w, want := alerts("warning"), map[bool]int{true: 1, false: 0}[i >= 4]; w != want {
			t.Errorf("after call %d: %d warnings", i, w)
		}
		if n := alerts("reached"); n != 0 {
			t.Errorf("after call %d: %d reached", i, n)
		}
	}
	code, text := c.fail("me_get", nil)
	if code != "rate_limited" || !strings.Contains(text, `"window":"day"`) {
		t.Errorf("day: %s", text)
	}
	c.fail("me_get", nil)
	// Reached on the first refused call, once per window.
	if n := alerts("reached"); n != 1 {
		t.Errorf("day reached alerts: %d", n)
	}
	if n := alerts("warning"); n != 1 {
		t.Errorf("day warnings: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_usage WHERE account_id = $1 AND bucket = 'day'
		AND window_start = (date_trunc('day', now() AT TIME ZONE 'Africa/Casablanca') AT TIME ZONE 'Africa/Casablanca')`, prof); n != 1 {
		t.Errorf("day window: %d", n)
	}
	// An override lifts it; a 0 override refuses everything.
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, calls_per_day) VALUES ($1, 1000)`, prof)
	c.ok("me_get", nil)
	f.exec(`UPDATE mcp_limit_overrides SET calls_per_minute = 0 WHERE account_id = $1`, prof)
	if code, text := c.fail("me_get", nil); code != "rate_limited" || !strings.Contains(text, `"limit":0`) {
		t.Errorf("zero: %s", text)
	}
	// Alerts off: no alert.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`UPDATE mcp_settings SET alerts_enabled = false`)
	f.exec(`UPDATE mcp_limit_overrides SET calls_per_minute = NULL, calls_per_day = 1 WHERE account_id = $1`, prof)
	c.fail("me_get", nil)
	if n := f.scalar(`SELECT count(*) FROM mcp_alerts`); n != 0 {
		t.Errorf("%d alerts with alerts off", n)
	}
}

// The protocol ceiling: 120 requests a minute per professor, any method,
// answered 429 with Retry-After and the RateLimit headers.
func TestProtocolFlood(t *testing.T) {
	f := newFixture(t)
	prof := f.w.A.Professor.ID
	c := f.modern(f.token(prof, f.w.A.Org.ID))
	awayFromMinuteEnd()
	f.exec(`INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'protocol', date_trunc('minute', now()), $2)`, prof, mcp.ProtocolPerMinute-1)
	if rec, _ := c.rpc("ping", nil); rec.Code != http.StatusOK {
		t.Fatalf("last allowed: %d", rec.Code)
	}
	rec, body := c.rpc("ping", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || rec.Header().Get("RateLimit-Policy") == "" ||
		rec.Header().Get("RateLimit") == "" || rpcCode(body) != -32010 {
		t.Errorf("flood: %d %v %v", rec.Code, rec.Header(), body)
	}
	// Another professor is not affected.
	if rec, _ := f.modern(f.token(f.w.B.Professor.ID, f.w.B.Org.ID)).rpc("ping", nil); rec.Code != http.StatusOK {
		t.Errorf("another professor: %d", rec.Code)
	}
}

// Invoke runs a route only for an actor its access class admits: a
// professor never reaches the admin's routes through it.
func TestInvokeRefusesOtherAccessClasses(t *testing.T) {
	f := newFixture(t)
	a, err := f.as.ActorFor(context.Background(), f.w.A.Professor.ID, f.w.A.Org.ID, f.grantOf(f.token(f.w.A.Professor.ID, f.w.A.Org.ID)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.reg.Invoke(context.Background(), a, authz.Invocation{Pattern: "GET /app/admin/mcp/providers"})
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != http.StatusForbidden {
		t.Errorf("admin route: %v", err)
	}
	if _, err := f.reg.Invoke(context.Background(), a, authz.Invocation{Pattern: "POST /oauth/token"}); !errors.Is(err, authz.ErrNoRoute) {
		t.Errorf("public route: %v", err)
	}
	// A student or the admin has no MCP actor.
	if _, err := f.as.ActorFor(context.Background(), f.w.StudentA.ID, f.w.A.Org.ID, a.GrantID); err == nil {
		t.Error("a student's actor")
	}
	if _, err := f.as.ActorFor(context.Background(), f.w.A.Professor.ID, f.w.B.Org.ID, a.GrantID); err == nil {
		t.Error("an actor in another org")
	}
}
