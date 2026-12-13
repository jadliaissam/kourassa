package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/mcp"
)

var chatgptProvider = uuid.MustParse("01940000-0000-7000-8000-000000000002")

func jsonOf[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	return v
}

// casaDay is the Casablanca day d days from today, at midnight.
func casaDay(d int) time.Time {
	n := time.Now().In(mcp.Casablanca)
	return time.Date(n.Year(), n.Month(), n.Day()+d, 0, 0, 0, 0, mcp.Casablanca)
}

func (f *fixture) daily(prof, org, provider uuid.UUID, day time.Time, tool string, calls, writes, errs, refused int) {
	f.t.Helper()
	f.exec(`INSERT INTO mcp_usage_daily (account_id, org_id, day, provider_id, tool, calls, writes, errors, refused)
		VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8, $9)`, prof, org, day.Format("2006-01-02"), provider, tool, calls, writes, errs, refused)
}

func (f *fixture) emails(template string) []map[string]any {
	f.t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT payload FROM jobs WHERE kind = 'send_email' AND payload->>'template' = $1 ORDER BY created_at, id`, template)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var p map[string]any
		if err := rows.Scan(&p); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func (f *fixture) admins() int {
	return f.scalar(`SELECT count(*) FROM accounts WHERE kind = 'platform_admin' AND status = 'active' AND org_id IS NULL`)
}

// Only the platform admin reaches the dashboard, the alerts and the admin's
// revoke: a professor and a student are refused.
func TestAdminUsageAccess(t *testing.T) {
	f := newFixture(t)
	prof := f.w.A.Professor.ID.String()
	g := f.grantOf(f.token(f.w.A.Professor.ID, f.w.A.Org.ID)).String()
	routes := []struct{ method, path, body string }{
		{"GET", "/app/admin/mcp/usage", ""},
		{"GET", "/app/admin/professors/" + prof + "/mcp-usage", ""},
		{"POST", "/app/admin/professors/" + prof + "/mcp-grants/" + g + "/revoke", ""},
		{"GET", "/app/admin/mcp/alerts?unread=1", ""},
		{"POST", "/app/admin/mcp/alerts/read", `{"all":true}`},
		{"GET", "/app/admin/mcp/alerts/count", ""},
	}
	for _, r := range routes {
		for who, c := range map[string]*http.Cookie{"professor": f.w.ProfA, "student": f.w.StudentAC} {
			if rec := f.do(r.method, r.path, r.body, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s: %d", r.method, r.path, who, rec.Code)
			}
		}
		if rec := f.do(r.method, r.path, r.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out: %d", r.method, r.path, rec.Code)
		}
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_grants WHERE revoked_at IS NOT NULL`); n != 0 {
		t.Errorf("a refused revoke revoked %d grants", n)
	}
	for _, r := range routes {
		if r.method == "GET" {
			if rec := f.do(r.method, r.path, "", f.w.AdminC); rec.Code != http.StatusOK {
				t.Errorf("admin %s: %d %s", r.path, rec.Code, rec.Body)
			}
		}
	}
}

// The dashboard's numbers on seeded usage: totals, daily series, providers
// and the professors table by load, paged.
func TestAdminUsageNumbers(t *testing.T) {
	f := newFixture(t)
	a, b := f.w.A, f.w.B
	f.exec(`UPDATE mcp_settings SET calls_per_day = 1000`)
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, calls_per_day) VALUES ($1, 100)`, a.Professor.ID)
	f.token(a.Professor.ID, a.Org.ID)
	f.token(b.Professor.ID, b.Org.ID)
	today, yesterday := casaDay(0), casaDay(-1)
	f.daily(a.Professor.ID, a.Org.ID, claudeProvider, today, "me_get", 10, 0, 1, 2)
	f.daily(b.Professor.ID, b.Org.ID, chatgptProvider, yesterday, "classes_list", 5, 1, 0, 0)
	f.daily(a.Professor.ID, a.Org.ID, claudeProvider, casaDay(-10), "me_get", 100, 0, 0, 0)
	dayStart := today.UTC()
	f.exec(`INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'day', $3, 50), ($2, 'day', $3, 100)`,
		a.Professor.ID, b.Professor.ID, dayStart)

	type dash struct {
		From, To, Timezone string
		Totals             struct {
			Calls, Writes, Errors, Refused                      int64
			ActiveProfessors, ConnectedProfessors, ActiveGrants int `json:"-"`
		}
		RawTotals  map[string]int64 `json:"totals"`
		Daily      []mcp.DayPoint
		Hourly     []mcp.HourPoint
		Providers  []mcp.ProviderUsage
		Professors []mcp.ProfessorLoad
		NextCursor *string `json:"next_cursor"`
	}
	d := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage", "", f.w.AdminC))
	if d.Timezone != "Africa/Casablanca" || d.To != today.Format("2006-01-02") || d.From != casaDay(-6).Format("2006-01-02") {
		t.Errorf("range %s %s %s", d.From, d.To, d.Timezone)
	}
	want := map[string]int64{"calls": 15, "writes": 1, "errors": 1, "refused": 2, "active_professors": 2, "connected_professors": 2, "active_grants": 2}
	for k, v := range want {
		if d.RawTotals[k] != v {
			t.Errorf("totals.%s = %d, want %d (%v)", k, d.RawTotals[k], v, d.RawTotals)
		}
	}
	if len(d.Daily) != 7 || d.Daily[6].Day != today.Format("2006-01-02") || d.Daily[6].Calls != 10 || d.Daily[5].Calls != 5 || d.Daily[0].Calls != 0 {
		t.Errorf("daily %+v", d.Daily)
	}
	if len(d.Providers) != 2 || d.Providers[0].ID != claudeProvider || d.Providers[0].Calls != 10 || *d.Providers[0].Name != "Claude" ||
		d.Providers[1].ID != chatgptProvider || d.Providers[1].Professors != 1 {
		t.Errorf("providers %+v", d.Providers)
	}
	if len(d.Professors) != 2 {
		t.Fatalf("professors %+v", d.Professors)
	}
	pa, pb := d.Professors[0], d.Professors[1]
	if pa.ID != a.Professor.ID || pa.CallsToday != 50 || pa.QuotaPercent == nil || *pa.QuotaPercent != 50 || !pa.Limits.Overridden ||
		pa.Limits.Effective.CallsPerDay != 100 || pa.RefusedToday != 2 || pa.CallsRange != 10 || len(pa.Orgs) != 1 || pa.Orgs[0].ID != a.Org.ID ||
		len(pa.Providers) != 1 || pa.Providers[0].Name != "Claude" {
		t.Errorf("first professor %+v", pa)
	}
	if pb.ID != b.Professor.ID || *pb.QuotaPercent != 10 || pb.Limits.Overridden || pb.Limits.Effective.CallsPerDay != 1000 || pb.CallsRange != 5 {
		t.Errorf("second professor %+v", pb)
	}
	if d.NextCursor != nil {
		t.Errorf("cursor on a full page: %v", *d.NextCursor)
	}
	// Paged: one at a time, in the same order.
	p1 := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?limit=1", "", f.w.AdminC))
	if len(p1.Professors) != 1 || p1.Professors[0].ID != a.Professor.ID || p1.NextCursor == nil {
		t.Fatalf("page 1 %+v", p1.Professors)
	}
	p2 := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?limit=1&cursor="+url.QueryEscape(*p1.NextCursor), "", f.w.AdminC))
	if len(p2.Professors) != 1 || p2.Professors[0].ID != b.Professor.ID || p2.NextCursor != nil {
		t.Errorf("page 2 %+v %v", p2.Professors, p2.NextCursor)
	}
	// A wider range takes the older day in.
	w := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?from="+casaDay(-12).Format("2006-01-02"), "", f.w.AdminC))
	if w.RawTotals["calls"] != 115 || len(w.Daily) != 13 {
		t.Errorf("wide range %v %d", w.RawTotals, len(w.Daily))
	}
	for _, bad := range []string{"from=2026-13-01", "from=" + today.Format("2006-01-02") + "&to=" + yesterday.Format("2006-01-02"),
		"from=" + casaDay(-31).Format("2006-01-02"), "limit=101", "cursor=zz"} {
		if rec := f.do("GET", "/app/admin/mcp/usage?"+bad, "", f.w.AdminC); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
	if rec := f.do("GET", "/app/admin/mcp/usage?from="+casaDay(-30).Format("2006-01-02"), "", f.w.AdminC); rec.Code != http.StatusOK {
		t.Errorf("31 days: %d", rec.Code)
	}

	// A call is counted in the hour's usage too.
	f.exec(`DELETE FROM mcp_usage`)
	c := f.modern(f.token(a.Professor.ID, a.Org.ID))
	c.ok("me_get", nil)
	if n := f.scalar(`SELECT calls FROM mcp_usage_hourly WHERE account_id = $1 AND hour = date_trunc('hour', now() AT TIME ZONE 'UTC') AT TIME ZONE 'UTC'`, a.Professor.ID); n != 1 {
		t.Errorf("hourly calls: %d", n)
	}
}

// The hourly series covers the range's Casablanca days exactly, and only
// the hourly retention.
func TestAdminHourlySeriesBoundaries(t *testing.T) {
	f := newFixture(t)
	a := f.w.A
	d := casaDay(-1)
	at := func(t time.Time, calls int) {
		f.exec(`INSERT INTO mcp_usage_hourly (account_id, org_id, provider_id, hour, calls) VALUES ($1, $2, $3, $4, $5)`,
			a.Professor.ID, a.Org.ID, claudeProvider, t.UTC(), calls)
	}
	at(d, 1)                                // the day's first hour (23:00 UTC the day before, at UTC+1)
	at(d.Add(23*time.Hour), 2)              // its last
	at(d.Add(-time.Hour), 100)              // the day before's last hour
	at(d.AddDate(0, 0, 1), 1000)            // the next day's first
	at(casaDay(-20).Add(10*time.Hour), 999) // past the retention
	type dash struct {
		HourlyFrom *time.Time `json:"hourly_from"`
		HourlyTo   *time.Time `json:"hourly_to"`
		Hourly     []mcp.HourPoint
	}
	day := d.Format("2006-01-02")
	h := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?from="+day+"&to="+day, "", f.w.AdminC))
	next := d.AddDate(0, 0, 1)
	if h.HourlyFrom == nil || !h.HourlyFrom.Equal(d) || !h.HourlyTo.Equal(next) {
		t.Fatalf("hourly window %v %v", h.HourlyFrom, h.HourlyTo)
	}
	if hours := int(next.Sub(d) / time.Hour); len(h.Hourly) != hours {
		t.Fatalf("%d points, want %d", len(h.Hourly), hours)
	}
	var sum int64
	for _, p := range h.Hourly {
		sum += p.Calls
	}
	if !h.Hourly[0].Hour.Equal(d) || h.Hourly[0].Calls != 1 || h.Hourly[len(h.Hourly)-1].Calls != 2 || sum != 3 {
		t.Errorf("points: first %+v last %+v sum %d", h.Hourly[0], h.Hourly[len(h.Hourly)-1], sum)
	}
	// Today stops at the current hour.
	today := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?from="+casaDay(0).Format("2006-01-02"), "", f.w.AdminC))
	if end := time.Now().UTC().Truncate(time.Hour).Add(time.Hour); !today.HourlyTo.Equal(end) {
		t.Errorf("today ends at %v, want %v", today.HourlyTo, end)
	}
	// A range older than the retention has no hourly series; one across it
	// starts at the retention.
	old := casaDay(-20).Format("2006-01-02")
	o := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?from="+old+"&to="+old, "", f.w.AdminC))
	if o.HourlyFrom != nil || len(o.Hourly) != 0 {
		t.Errorf("old range hourly %v %d", o.HourlyFrom, len(o.Hourly))
	}
	x := jsonOf[dash](t, f.do("GET", "/app/admin/mcp/usage?from="+old+"&to="+day, "", f.w.AdminC))
	if !x.HourlyFrom.Equal(casaDay(-(mcp.HourlyDays - 1))) {
		t.Errorf("across the retention: from %v", x.HourlyFrom)
	}
	// The sweep deletes hours after 14 days.
	f.exec(`SELECT app_prune_mcp(2000)`)
	if n := f.scalar(`SELECT count(*) FROM mcp_usage_hourly WHERE calls = 999`); n != 0 {
		t.Errorf("old hour kept")
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_usage_hourly`); n != 4 {
		t.Errorf("%d hours left", n)
	}
}

// The alerts list (unread, all, paged), marking read by id or all, and the
// unread count.
func TestAdminAlertsReadAndCount(t *testing.T) {
	f := newFixture(t)
	prof := f.w.A.Professor.ID
	ids := []uuid.UUID{db.NewID(), db.NewID(), db.NewID()}
	f.exec(`INSERT INTO mcp_alerts (id, account_id, kind, limit_name, limit_value, window_start, created_at) VALUES
		($1, $4, 'warning', 'day', 100, now(), now() - interval '2 minutes'),
		($2, $4, 'reached', 'day', 100, now(), now() - interval '1 minute'),
		($3, NULL, 'global_capacity', 'capacity_day', 5000, date_trunc('hour', now()), now())`, ids[0], ids[1], ids[2], prof)
	type list struct {
		Alerts     []mcp.Alert
		NextCursor *string `json:"next_cursor"`
	}
	count := func() int {
		return int(jsonOf[map[string]float64](t, f.do("GET", "/app/admin/mcp/alerts/count", "", f.w.AdminC))["unread"])
	}
	if n := count(); n != 3 {
		t.Errorf("count %d", n)
	}
	l := jsonOf[list](t, f.do("GET", "/app/admin/mcp/alerts?unread=1", "", f.w.AdminC))
	if len(l.Alerts) != 3 || l.Alerts[0].ID != ids[2] || l.Alerts[0].Professor != nil || l.Alerts[0].Kind != "global_capacity" ||
		l.Alerts[1].Professor == nil || l.Alerts[1].Professor.ID != prof || l.Alerts[1].Professor.Name == "" || l.Alerts[2].Limit != "day" {
		t.Errorf("alerts %+v", l.Alerts)
	}
	// Paged newest first.
	p1 := jsonOf[list](t, f.do("GET", "/app/admin/mcp/alerts?limit=2", "", f.w.AdminC))
	p2 := jsonOf[list](t, f.do("GET", "/app/admin/mcp/alerts?limit=2&cursor="+url.QueryEscape(*p1.NextCursor), "", f.w.AdminC))
	if len(p1.Alerts) != 2 || len(p2.Alerts) != 1 || p2.Alerts[0].ID != ids[0] || p2.NextCursor != nil {
		t.Errorf("pages %+v %+v", p1, p2)
	}
	// By id, then all.
	rec := f.do("POST", "/app/admin/mcp/alerts/read", `{"ids":["`+ids[1].String()+`"]}`, f.w.AdminC)
	if m := jsonOf[map[string]float64](t, rec); m["marked"] != 1 || count() != 2 {
		t.Errorf("read one: %v", m)
	}
	if l := jsonOf[list](t, f.do("GET", "/app/admin/mcp/alerts?unread=1", "", f.w.AdminC)); len(l.Alerts) != 2 {
		t.Errorf("unread after one: %d", len(l.Alerts))
	}
	all := jsonOf[list](t, f.do("GET", "/app/admin/mcp/alerts", "", f.w.AdminC))
	if len(all.Alerts) != 3 || all.Alerts[1].ReadAt == nil || all.Alerts[0].ReadAt != nil {
		t.Errorf("all %+v", all.Alerts)
	}
	if m := jsonOf[map[string]float64](t, f.do("POST", "/app/admin/mcp/alerts/read", `{"all":true}`, f.w.AdminC)); m["marked"] != 2 || count() != 0 {
		t.Errorf("read all: %v", m)
	}
	for _, bad := range []string{`{}`, `{"all":true,"ids":["` + ids[0].String() + `"]}`, `{"ids":[]}`, `{"ids":["x"]}`} {
		if rec := f.do("POST", "/app/admin/mcp/alerts/read", bad, f.w.AdminC); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", bad, rec.Code)
		}
	}
}

// The reached alert emails every platform admin, at most once per
// professor and day; the email switch turns it off; the warning switch
// turns the console warning off.
func TestReachedEmailOncePerDay(t *testing.T) {
	f := newFixture(t)
	prof := f.w.A.Professor.ID
	c := f.modern(f.token(prof, f.w.A.Org.ID))
	admins := f.admins()
	if admins == 0 {
		t.Fatal("no admin")
	}
	f.exec(`UPDATE mcp_settings SET calls_per_day = 2`)
	c.ok("me_get", nil)
	c.ok("me_get", nil)
	c.fail("me_get", nil)
	c.fail("me_get", nil)
	mails := f.emails(mcp.TemplateReached)
	if len(mails) != admins {
		t.Fatalf("%d emails for %d admins", len(mails), admins)
	}
	data := mails[0]["data"].(map[string]any)
	if mails[0]["to"] != f.w.Admin.Email || data["limit"] != "day" || data["value"] != "2" || data["org"] == "" ||
		data["professor"] != f.w.A.Professor.DisplayName || data["url"] != testBase+"/admin/professors/"+prof.String() {
		t.Errorf("email %v", mails[0])
	}
	// A new reached alert the same day (here: the old one deleted) sends no
	// second email.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`DELETE FROM mcp_usage WHERE bucket = 'limited_day'`)
	c.fail("me_get", nil)
	if n := f.scalar(`SELECT count(*) FROM mcp_alerts WHERE kind = 'reached'`); n != 1 {
		t.Errorf("reached alerts: %d", n)
	}
	if n := len(f.emails(mcp.TemplateReached)); n != admins {
		t.Errorf("a second email the same day: %d", n)
	}
	// The next day (here: the day's mail mark deleted) it emails again,
	// unless the switch is off.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`DELETE FROM mcp_usage WHERE bucket IN ('limited_day', 'alert_mail')`)
	f.exec(`UPDATE mcp_settings SET alert_email = false`)
	c.fail("me_get", nil)
	if n := len(f.emails(mcp.TemplateReached)); n != admins {
		t.Errorf("email with the switch off: %d", n)
	}
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`DELETE FROM mcp_usage WHERE bucket IN ('limited_day', 'alert_mail')`)
	f.exec(`UPDATE mcp_settings SET alert_email = true`)
	c.fail("me_get", nil)
	if n := len(f.emails(mcp.TemplateReached)); n != 2*admins {
		t.Errorf("email the next day: %d", n)
	}
	// The warning switch: no console warning, the reached alert stays.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`DELETE FROM mcp_usage`)
	f.exec(`UPDATE mcp_settings SET calls_per_day = 5, alert_warning = false`)
	for range 5 {
		c.ok("me_get", nil)
	}
	c.fail("me_get", nil)
	if w, r := f.scalar(`SELECT count(*) FROM mcp_alerts WHERE kind = 'warning'`), f.scalar(`SELECT count(*) FROM mcp_alerts WHERE kind = 'reached'`); w != 0 || r != 1 {
		t.Errorf("warning switch off: %d warnings, %d reached", w, r)
	}
}

// The weekly job: from Monday 08:00 Casablanca, once a week, professors
// refused on 3 distinct days of the previous week.
func TestRepeatedAlertsJob(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b := f.w.A, f.w.B
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, mcp.Casablanca)
	day := func(d int) time.Time { return monday.AddDate(0, 0, d) }
	for _, d := range []int{-7, -5, -1} {
		f.daily(a.Professor.ID, a.Org.ID, claudeProvider, day(d), "me_get", 10, 0, 0, 1)
	}
	f.daily(a.Professor.ID, a.Org.ID, claudeProvider, day(-5), "classes_list", 10, 0, 0, 3) // same day, another tool
	f.daily(b.Professor.ID, b.Org.ID, claudeProvider, day(-6), "me_get", 10, 0, 0, 1)
	f.daily(b.Professor.ID, b.Org.ID, claudeProvider, day(-4), "me_get", 10, 0, 0, 1)
	f.daily(b.Professor.ID, b.Org.ID, claudeProvider, day(-3), "me_get", 10, 0, 0, 0) // no refusal
	f.daily(b.Professor.ID, b.Org.ID, claudeProvider, day(0), "me_get", 10, 0, 0, 5)  // this week
	f.daily(b.Professor.ID, b.Org.ID, claudeProvider, day(-8), "me_get", 10, 0, 0, 5) // the week before
	run := func(at time.Time) int {
		n, err := mcp.RepeatedAlerts(ctx, f.api, testBase, at)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := run(monday.Add(8*time.Hour - time.Minute)); n != 0 {
		t.Errorf("before Monday 08:00: %d", n)
	}
	if n := run(monday.Add(8 * time.Hour)); n != 1 {
		t.Fatalf("Monday 08:00: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_alerts WHERE account_id = $1 AND kind = 'repeated' AND limit_name = 'day' AND window_start = $2`, a.Professor.ID, monday); n != 1 {
		t.Errorf("A's alert: %d", n)
	}
	mails := f.emails(mcp.TemplateRepeated)
	if len(mails) != f.admins() {
		t.Fatalf("%d emails", len(mails))
	}
	data := mails[0]["data"].(map[string]any)
	if data["days"] != "3" || data["week"] != "30/11/2026" || data["professor"] != a.Professor.DisplayName ||
		data["url"] != testBase+"/admin/professors/"+a.Professor.ID.String() {
		t.Errorf("email %v", data)
	}
	if n := run(monday.Add(9 * time.Hour)); n != 0 {
		t.Errorf("again the same week: %d", n)
	}
	if n := run(day(2).Add(12 * time.Hour)); n != 0 {
		t.Errorf("Wednesday: %d", n)
	}
	// The email switch: the console alert without the email.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`DELETE FROM jobs`)
	f.exec(`UPDATE mcp_settings SET alert_repeated_email = false`)
	if n := run(day(1)); n != 1 || len(f.emails(mcp.TemplateRepeated)) != 0 {
		t.Errorf("email off: %d alerts, %d emails", n, len(f.emails(mcp.TemplateRepeated)))
	}
	// Alerts off: nothing.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`UPDATE mcp_settings SET alerts_enabled = false`)
	if n := run(day(1)); n != 0 {
		t.Errorf("alerts off: %d", n)
	}
}

// The capacity job: today's counted calls at the warning percent of the
// capacity (the admin's figure, else the connected professors' quotas), at
// most once an hour.
func TestCapacityJob(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.w.A
	f.exec(`UPDATE mcp_settings SET calls_per_day = 100`)
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, calls_per_day) VALUES ($1, 400)`, f.w.B.Professor.ID) // not connected: not counted
	f.token(a.Professor.ID, a.Org.ID)
	type st struct {
		Settings struct {
			Capacity *int `json:"effective_capacity_per_day"`
		}
	}
	if s := jsonOf[st](t, f.do("GET", "/app/admin/mcp/settings", "", f.w.AdminC)); s.Settings.Capacity == nil || *s.Settings.Capacity != 100 {
		t.Errorf("capacity %v", s.Settings.Capacity)
	}
	now := time.Now()
	run := func(at time.Time) bool {
		ok, err := mcp.CapacityAlerts(ctx, f.api, testBase, at)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	f.daily(a.Professor.ID, a.Org.ID, claudeProvider, casaDay(0), "me_get", 84, 0, 0, 5) // 79 counted
	if run(now) {
		t.Error("alert at 79%")
	}
	f.exec(`UPDATE mcp_usage_daily SET calls = 85`) // 80
	if !run(now) {
		t.Fatal("no alert at 80%")
	}
	if run(now) {
		t.Error("twice in the hour")
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_alerts WHERE account_id IS NULL AND kind = 'global_capacity' AND limit_name = 'capacity_day' AND limit_value = 100`); n != 1 {
		t.Errorf("global alerts: %d", n)
	}
	mails := f.emails(mcp.TemplateCapacity)
	if len(mails) != f.admins() {
		t.Fatalf("%d emails", len(mails))
	}
	if d := mails[0]["data"].(map[string]any); d["used"] != "80" || d["capacity"] != "100" || d["percent"] != "80" || d["url"] != testBase+"/admin/mcp" {
		t.Errorf("email %v", d)
	}
	// Another hour of the same day alerts again.
	other := now.Add(time.Hour)
	if other.In(mcp.Casablanca).Day() != now.In(mcp.Casablanca).Day() {
		other = now.Add(-time.Hour)
	}
	if !run(other) {
		t.Error("no alert the next hour")
	}
	// The admin's figure replaces the computed one.
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`UPDATE mcp_settings SET global_capacity_per_day = 1000`)
	if run(now) {
		t.Error("alert at 8% of the admin's capacity")
	}
	// The email switch, then the alerts' switch.
	f.exec(`DELETE FROM jobs`)
	f.exec(`UPDATE mcp_settings SET global_capacity_per_day = NULL, alert_capacity_email = false`)
	if !run(now) || len(f.emails(mcp.TemplateCapacity)) != 0 {
		t.Error("email switch off")
	}
	f.exec(`DELETE FROM mcp_alerts`)
	f.exec(`UPDATE mcp_settings SET alerts_enabled = false`)
	if run(now) {
		t.Error("alerts off")
	}
	// Nobody connected and no figure: no capacity, no alert.
	f.exec(`UPDATE mcp_settings SET alerts_enabled = true`)
	f.exec(`UPDATE mcp_grants SET revoked_at = now(), revoked_reason = 'admin'`)
	if run(now) {
		t.Error("alert with no capacity")
	}
}

// The professor's usage card: daily series, tools, grants (revoked ones
// included) and limits; the admin revokes a grant.
func TestAdminProfessorUsageAndRevoke(t *testing.T) {
	f := newFixture(t)
	a := f.w.A
	prof := a.Professor.ID
	f.exec(`UPDATE mcp_settings SET calls_per_day = 1000`)
	f.exec(`INSERT INTO mcp_limit_overrides (account_id, calls_per_minute) VALUES ($1, 7)`, prof)
	tok := f.token(prof, a.Org.ID)
	grant := f.grantOf(tok)
	other := f.grantOf(f.token(f.w.B.Professor.ID, f.w.B.Org.ID))
	f.daily(prof, a.Org.ID, claudeProvider, casaDay(0), "me_get", 4, 0, 1, 0)
	f.daily(prof, a.Org.ID, claudeProvider, casaDay(-3), "classes_list", 9, 0, 0, 2)
	f.daily(prof, a.Org.ID, claudeProvider, casaDay(-3), "me_get", 1, 0, 0, 0)
	f.daily(prof, a.Org.ID, claudeProvider, casaDay(-40), "me_get", 50, 0, 0, 0)
	f.daily(f.w.B.Professor.ID, f.w.B.Org.ID, claudeProvider, casaDay(0), "me_get", 70, 0, 0, 0)
	f.exec(`INSERT INTO mcp_usage (account_id, bucket, window_start, count) VALUES ($1, 'day', $2, 250)`, prof, casaDay(0).UTC())
	path := "/app/admin/professors/" + prof.String()
	u := jsonOf[mcp.ProfessorUsage](t, f.do("GET", path+"/mcp-usage", "", f.w.AdminC))
	if u.Professor.ID != prof || u.Days != 30 || len(u.Daily) != 30 || u.Daily[29].Calls != 4 || u.Daily[26].Calls != 10 ||
		u.Totals.Calls != 14 || u.Totals.Refused != 2 || u.Totals.Errors != 1 {
		t.Errorf("usage %+v", u)
	}
	if len(u.Tools) != 2 || u.Tools[0].Tool != "classes_list" || u.Tools[0].Calls != 9 || u.Tools[1].Calls != 5 {
		t.Errorf("tools %+v", u.Tools)
	}
	if u.CallsToday != 250 || u.QuotaPercent == nil || *u.QuotaPercent != 25 || !u.Overridden || u.Limits.Effective.CallsPerMinute != 7 ||
		u.Limits.Global.CallsPerMinute != 100000 {
		t.Errorf("today and limits %+v", u)
	}
	if len(u.Grants) != 1 || u.Grants[0].ID != grant || u.Grants[0].Provider.Name != "Claude" || u.Grants[0].Org.ID != a.Org.ID || u.Grants[0].RevokedAt != nil {
		t.Errorf("grants %+v", u.Grants)
	}
	if w := jsonOf[mcp.ProfessorUsage](t, f.do("GET", path+"/mcp-usage?days=60", "", f.w.AdminC)); w.Totals.Calls != 64 || len(w.Daily) != 60 {
		t.Errorf("60 days: %d %d", w.Totals.Calls, len(w.Daily))
	}
	for _, bad := range []string{"0", "91", "x"} {
		if rec := f.do("GET", path+"/mcp-usage?days="+bad, "", f.w.AdminC); rec.Code != http.StatusBadRequest {
			t.Errorf("days=%s: %d", bad, rec.Code)
		}
	}
	for _, id := range []string{f.w.StudentA.ID.String(), f.w.Admin.ID.String(), uuid.NewString(), "x"} {
		if rec := f.do("GET", "/app/admin/professors/"+id+"/mcp-usage", "", f.w.AdminC); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d", id, rec.Code)
		}
	}

	// Revoke: another professor's grant through this professor is 404.
	revoke := func(g uuid.UUID) int {
		return f.do("POST", path+"/mcp-grants/"+g.String()+"/revoke", "", f.w.AdminC).Code
	}
	if code := revoke(other); code != http.StatusNotFound {
		t.Errorf("another professor's grant: %d", code)
	}
	if code := revoke(grant); code != http.StatusNoContent {
		t.Fatalf("revoke: %d", code)
	}
	if code := revoke(grant); code != http.StatusNotFound {
		t.Errorf("revoked twice: %d", code)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_grants WHERE id = $1 AND revoked_reason = 'admin' AND revoked_by = $2`, grant, f.w.Admin.ID); n != 1 {
		t.Errorf("grant not revoked by the admin")
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.grant_revoked' AND target_id = $1 AND actor_id = $2 AND meta->>'reason' = 'admin'`, grant, f.w.Admin.ID); n != 1 {
		t.Errorf("audit rows: %d", n)
	}
	if n := f.scalar(`SELECT count(*) FROM mcp_grants WHERE id = $1 AND revoked_at IS NULL`, other); n != 1 {
		t.Error("the other grant was revoked")
	}
	if rec, _ := f.modern(tok).rpc("tools/list", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("token after revoke: %d", rec.Code)
	}
	u = jsonOf[mcp.ProfessorUsage](t, f.do("GET", path+"/mcp-usage", "", f.w.AdminC))
	if len(u.Grants) != 1 || u.Grants[0].RevokedAt == nil || u.Grants[0].RevokedReason == nil || *u.Grants[0].RevokedReason != "admin" {
		t.Errorf("revoked grant %+v", u.Grants)
	}
	if !strings.Contains(f.do("GET", "/app/admin/mcp/usage", "", f.w.AdminC).Body.String(), `"active_grants":1`) {
		t.Error("the dashboard still counts the revoked grant")
	}
}

// The alert switches in the settings: omitted on PUT they keep their value.
func TestAlertSwitchesInSettings(t *testing.T) {
	f := newFixture(t)
	type st struct {
		Settings map[string]any `json:"settings"`
	}
	s := jsonOf[st](t, f.do("GET", "/app/admin/mcp/settings", "", f.w.AdminC)).Settings
	for _, k := range []string{"alert_warning", "alert_repeated_email", "alert_capacity_email", "alert_email"} {
		if s[k] != true {
			t.Errorf("%s defaults to %v", k, s[k])
		}
	}
	base := `"enabled":true,"calls_per_minute":60,"calls_per_day":2000,"writes_per_hour":120,"alerts_enabled":true,"alert_warn_percent":80,"alert_email":true,"global_capacity_per_day":null`
	s = jsonOf[st](t, f.do("PUT", "/app/admin/mcp/settings", `{`+base+`,"alert_warning":false,"alert_capacity_email":false}`, f.w.AdminC)).Settings
	if s["alert_warning"] != false || s["alert_capacity_email"] != false || s["alert_repeated_email"] != true {
		t.Errorf("after PUT %v", s)
	}
	s = jsonOf[st](t, f.do("PUT", "/app/admin/mcp/settings", `{`+base+`}`, f.w.AdminC)).Settings
	if s["alert_warning"] != false || s["alert_capacity_email"] != false {
		t.Errorf("omitted switches changed: %v", s)
	}
	if n := f.scalar(`SELECT count(*) FROM audit_log WHERE action = 'mcp.alert_settings_changed' AND meta->'new'->>'warning' = 'false'`); n != 1 {
		t.Errorf("alert settings audits: %d", n)
	}
}
