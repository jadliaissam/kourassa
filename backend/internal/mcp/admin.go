package mcp

import (
	"encoding/base64"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// The platform admin's MCP usage dashboard and alerts (MCP-T03,
// docs/specs/mcp.md "Usage dashboard and alerts"). Days are
// Africa/Casablanca days; times are RFC 3339 instants.
const (
	// MaxRangeDays bounds the dashboard's range; HourlyDays is how far back
	// the hourly series reaches (mcp_usage_hourly keeps 14 days).
	MaxRangeDays     = 31
	HourlyDays       = 14
	defaultRangeDays = 7
	maxDetailDays    = 90
	defaultPage      = 50
	maxPage          = 100
	maxAlertIDs      = 500
	dayLayout        = "2006-01-02"
)

func (s *Service) adminRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/admin/mcp/usage", authz.Platform, s.usageDashboard)
	reg.Handle("GET /app/admin/professors/{id}/mcp-usage", authz.Platform, s.professorUsage)
	reg.Handle("POST /app/admin/professors/{id}/mcp-grants/{grantId}/revoke", authz.Platform, s.adminRevokeGrant)
	reg.Handle("GET /app/admin/mcp/alerts", authz.Platform, s.listAlerts)
	reg.Handle("POST /app/admin/mcp/alerts/read", authz.Platform, s.readAlerts)
	reg.Handle("GET /app/admin/mcp/alerts/count", authz.Platform, s.countAlerts)
}

// adminTx runs fn for the platform admin, after the PlatformData check.
func (s *Service) adminTx(r *http.Request, act authz.Action, fn func(a auth.Actor, q *dbq.Queries) error) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
		return err
	}
	scope := a.Scope()
	scope.ReadOnly = !act.IsWrite()
	return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return fn(a, dbq.New(tx)) })
}

// Counts are a set of usage counters. Calls include refused and failed
// calls; writes count allowed writes only.
type Counts struct {
	Calls   int64 `json:"calls"`
	Writes  int64 `json:"writes"`
	Errors  int64 `json:"errors"`
	Refused int64 `json:"refused"`
}

// UsageTotals are the dashboard's totals over the range.
type UsageTotals struct {
	Counts
	// ActiveProfessors made at least one call in the range.
	ActiveProfessors int `json:"active_professors"`
	// ConnectedProfessors and ActiveGrants are as of now.
	ConnectedProfessors int `json:"connected_professors"`
	ActiveGrants        int `json:"active_grants"`
}

// HourPoint is one UTC hour of the load chart.
type HourPoint struct {
	Hour time.Time `json:"hour"`
	Counts
}

// DayPoint is one Casablanca day.
type DayPoint struct {
	Day string `json:"day"`
	Counts
}

// ProviderUsage is one provider's share of the range (name null: a deleted
// provider).
type ProviderUsage struct {
	ID   uuid.UUID `json:"id"`
	Name *string   `json:"name"`
	Counts
	Professors int `json:"professors"`
}

// Ref names an org or a provider.
type Ref struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ProfessorLimits are a professor's effective limits.
type ProfessorLimits struct {
	Effective oauth.Limits `json:"effective"`
	// Overridden: at least one limit comes from the professor's override.
	Overridden bool `json:"overridden"`
	// Enabled: the override does not turn MCP off for them.
	Enabled bool `json:"enabled"`
}

// ProfessorLoad is a row of the professors table.
type ProfessorLoad struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	AltName string    `json:"alt_name"`
	Email   string    `json:"email"`
	Orgs    []Ref     `json:"orgs"`
	// CallsToday are today's calls counted against the daily quota
	// (refusals are not counted); QuotaPercent is their share of the
	// effective daily quota (null when it is 0).
	CallsToday   int      `json:"calls_today"`
	QuotaPercent *float64 `json:"quota_percent"`
	RefusedToday int      `json:"refused_today"`
	WritesHour   int      `json:"writes_hour"`
	// CallsRange are the calls of the dashboard's range (refusals included).
	CallsRange int64           `json:"calls_range"`
	Limits     ProfessorLimits `json:"limits"`
	// LastCallAt is the latest use of any of their grants (to a few minutes).
	LastCallAt *time.Time `json:"last_call_at"`
	Providers  []Ref      `json:"providers"`
}

// UsageDashboard is GET /app/admin/mcp/usage.
type UsageDashboard struct {
	From     string      `json:"from"`
	To       string      `json:"to"`
	TimeZone string      `json:"timezone"`
	Totals   UsageTotals `json:"totals"`
	// Hourly covers [HourlyFrom, HourlyTo): the range within the hourly
	// retention, up to the current hour, every hour present (zeros
	// included); empty when the range is older.
	HourlyFrom *time.Time      `json:"hourly_from"`
	HourlyTo   *time.Time      `json:"hourly_to"`
	Hourly     []HourPoint     `json:"hourly"`
	Daily      []DayPoint      `json:"daily"`
	Providers  []ProviderUsage `json:"providers"`
	Professors []ProfessorLoad `json:"professors"`
	NextCursor *string         `json:"next_cursor"`
}

// today is the current Casablanca day (midnight, in Casablanca).
func (s *Service) today() time.Time {
	n := s.now().In(Casablanca)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, Casablanca)
}

func parseDay(v string) (time.Time, bool) {
	d, err := time.ParseInLocation(dayLayout, v, Casablanca)
	return d, err == nil
}

// usageRange reads from and to (YYYY-MM-DD, Casablanca days, inclusive):
// default the last 7 days, at most 31.
func (s *Service) usageRange(r *http.Request) (time.Time, time.Time, error) {
	bad := httpx.BadRequest("bad_range", "from and to are days (YYYY-MM-DD), from not after to, 31 days at most")
	to := s.today()
	if v := r.URL.Query().Get("to"); v != "" {
		d, ok := parseDay(v)
		if !ok {
			return time.Time{}, time.Time{}, bad
		}
		to = d
	}
	from := to.AddDate(0, 0, -(defaultRangeDays - 1))
	if v := r.URL.Query().Get("from"); v != "" {
		d, ok := parseDay(v)
		if !ok {
			return time.Time{}, time.Time{}, bad
		}
		from = d
	}
	if from.After(to) || from.AddDate(0, 0, MaxRangeDays-1).Before(to) {
		return time.Time{}, time.Time{}, bad
	}
	return from, to, nil
}

func pageLimit(r *http.Request) (int32, error) {
	v := r.URL.Query().Get("limit")
	if v == "" {
		return defaultPage, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > maxPage {
		return 0, httpx.BadRequest("bad_limit", "limit is between 1 and 100")
	}
	return int32(n), nil
}

func encodeCursor(parts ...string) *string {
	c := base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "|")))
	return &c
}

func decodeCursor(v string, n int) ([]string, error) {
	b, err := base64.RawURLEncoding.DecodeString(v)
	parts := strings.Split(string(b), "|")
	if err != nil || len(parts) != n {
		return nil, httpx.BadRequest("bad_cursor", "unknown cursor")
	}
	return parts, nil
}

func countsOf(calls, writes, errs, refused int64) Counts {
	return Counts{Calls: calls, Writes: writes, Errors: errs, Refused: refused}
}

// dailySeries reads the days [from, to] (account nil: every professor),
// every day present.
func dailySeries(r *http.Request, q *dbq.Queries, from, to time.Time, account *uuid.UUID) ([]DayPoint, error) {
	rows, err := q.McpUsageDailySeries(r.Context(), dbq.McpUsageDailySeriesParams{FromDay: from, ToDay: to, AccountID: account})
	if err != nil {
		return nil, err
	}
	byDay := map[string]Counts{}
	for _, d := range rows {
		byDay[d.Day.Format(dayLayout)] = countsOf(d.Calls, d.Writes, d.Errors, d.Refused)
	}
	out := []DayPoint{}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		k := d.Format(dayLayout)
		out = append(out, DayPoint{Day: k, Counts: byDay[k]})
	}
	return out, nil
}

// usageDashboard answers GET /app/admin/mcp/usage?from=&to=&limit=&cursor=:
// the range's totals, hourly and daily series, the split by provider, and a
// page of the professors table (by load; the next page with next_cursor).
func (s *Service) usageDashboard(w http.ResponseWriter, r *http.Request) error {
	from, to, err := s.usageRange(r)
	if err != nil {
		return err
	}
	lim, err := pageLimit(r)
	if err != nil {
		return err
	}
	var after dbq.McpUsageProfessorsParams
	if c := r.URL.Query().Get("cursor"); c != "" {
		parts, err := decodeCursor(c, 3)
		if err != nil {
			return err
		}
		load, e1 := strconv.ParseInt(parts[0], 10, 64)
		calls, e2 := strconv.ParseInt(parts[1], 10, 32)
		id, e3 := uuid.Parse(parts[2])
		if e1 != nil || e2 != nil || e3 != nil {
			return httpx.BadRequest("bad_cursor", "unknown cursor")
		}
		c32 := int32(calls)
		after = dbq.McpUsageProfessorsParams{AfterLoad: &load, AfterCalls: &c32, AfterID: &id}
	}
	out := UsageDashboard{From: from.Format(dayLayout), To: to.Format(dayLayout), TimeZone: Casablanca.String(),
		Hourly: []HourPoint{}, Providers: []ProviderUsage{}, Professors: []ProfessorLoad{}}
	err = s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		t, err := q.McpUsageTotals(ctx, dbq.McpUsageTotalsParams{FromDay: from, ToDay: to})
		if err != nil {
			return err
		}
		c, err := q.McpConnectedCounts(ctx)
		if err != nil {
			return err
		}
		out.Totals = UsageTotals{Counts: countsOf(t.Calls, t.Writes, t.Errors, t.Refused), ActiveProfessors: int(t.ActiveProfessors),
			ConnectedProfessors: int(c.Professors), ActiveGrants: int(c.Grants)}

		// Hourly: from the later of the range's start and the retention's
		// (the start of the day 13 days before today), to the earlier of the
		// range's end and the end of the current hour.
		hFrom, hTo := from.UTC(), to.AddDate(0, 0, 1).UTC()
		if keep := s.today().AddDate(0, 0, -(HourlyDays - 1)).UTC(); keep.After(hFrom) {
			hFrom = keep
		}
		if end := s.now().UTC().Truncate(time.Hour).Add(time.Hour); end.Before(hTo) {
			hTo = end
		}
		if hFrom.Before(hTo) {
			out.HourlyFrom, out.HourlyTo = &hFrom, &hTo
			rows, err := q.McpUsageHourlySeries(ctx, dbq.McpUsageHourlySeriesParams{FromAt: hFrom, ToAt: hTo})
			if err != nil {
				return err
			}
			byHour := map[int64]Counts{}
			for _, h := range rows {
				byHour[h.Hour.Unix()] = countsOf(h.Calls, h.Writes, h.Errors, h.Refused)
			}
			for h := hFrom; h.Before(hTo); h = h.Add(time.Hour) {
				out.Hourly = append(out.Hourly, HourPoint{Hour: h, Counts: byHour[h.Unix()]})
			}
		}
		if out.Daily, err = dailySeries(r, q, from, to, nil); err != nil {
			return err
		}
		prov, err := q.McpUsageByProvider(ctx, dbq.McpUsageByProviderParams{FromDay: from, ToDay: to})
		if err != nil {
			return err
		}
		for _, p := range prov {
			out.Providers = append(out.Providers, ProviderUsage{ID: p.ProviderID, Name: p.ProviderName,
				Counts: countsOf(p.Calls, p.Writes, p.Errors, p.Refused), Professors: int(p.Professors)})
		}
		return s.professorsPage(r, q, from, to, lim, after, &out)
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// professorsPage fills the professors table's page and its next cursor.
func (s *Service) professorsPage(r *http.Request, q *dbq.Queries, from, to time.Time, lim int32, after dbq.McpUsageProfessorsParams, out *UsageDashboard) error {
	ctx := r.Context()
	after.FromDay, after.ToDay, after.Lim = from, to, lim+1
	rows, err := q.McpUsageProfessors(ctx, after)
	if err != nil {
		return err
	}
	if len(rows) > int(lim) {
		rows = rows[:lim]
		last := rows[len(rows)-1]
		out.NextCursor = encodeCursor(strconv.FormatInt(last.LoadBp, 10), strconv.Itoa(int(last.CallsToday)), last.ID.String())
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, p := range rows {
		ids[i] = p.ID
	}
	st, err := q.GetMcpSettings(ctx)
	if err != nil {
		return err
	}
	ovs, err := q.ListMcpLimitOverrides(ctx, ids)
	if err != nil {
		return err
	}
	byOv := map[uuid.UUID]*dbq.McpLimitOverride{}
	for i := range ovs {
		byOv[ovs[i].AccountID] = &ovs[i]
	}
	orgs, err := q.McpProfessorsOrgs(ctx, dbq.McpProfessorsOrgsParams{Ids: ids, FromDay: from, ToDay: to})
	if err != nil {
		return err
	}
	byOrg := map[uuid.UUID][]Ref{}
	for _, o := range orgs {
		byOrg[o.AccountID] = append(byOrg[o.AccountID], Ref{ID: o.OrgID, Name: o.OrgName})
	}
	provs, err := q.McpProfessorsProviders(ctx, ids)
	if err != nil {
		return err
	}
	byProv := map[uuid.UUID][]Ref{}
	for _, p := range provs {
		byProv[p.AccountID] = append(byProv[p.AccountID], Ref{ID: p.ProviderID, Name: p.ProviderName})
	}
	for _, p := range rows {
		lv := oauth.LimitsViewOf(st, byOv[p.ID])
		row := ProfessorLoad{ID: p.ID, Name: p.Name, AltName: p.AltName, Email: p.Email, Orgs: nonNil(byOrg[p.ID]),
			CallsToday: int(p.CallsToday), RefusedToday: int(p.RefusedToday), WritesHour: int(p.WritesHour), CallsRange: p.CallsRange,
			Limits: limitsOf(lv), LastCallAt: p.LastCallAt, Providers: nonNil(byProv[p.ID])}
		row.QuotaPercent = quotaPercent(int(p.CallsToday), lv.Effective.CallsPerDay)
		out.Professors = append(out.Professors, row)
	}
	return nil
}

func nonNil(v []Ref) []Ref {
	if v == nil {
		return []Ref{}
	}
	return v
}

func limitsOf(v oauth.LimitsView) ProfessorLimits {
	o := v.Override
	return ProfessorLimits{Effective: v.Effective, Enabled: v.Enabled,
		Overridden: o.CallsPerMinute != nil || o.CallsPerDay != nil || o.WritesPerHour != nil}
}

// quotaPercent is used as a share of limit, to one decimal (nil: no quota).
func quotaPercent(used, limit int) *float64 {
	if limit <= 0 {
		return nil
	}
	p := math.Round(float64(used)*1000/float64(limit)) / 10
	return &p
}

// ToolUsage is one tool's (or method's) share of a professor's usage.
type ToolUsage struct {
	Tool string `json:"tool"`
	Counts
}

// AdminGrant is one of a professor's grants, revoked ones included.
type AdminGrant struct {
	oauth.Grant
	RevokedAt     *time.Time `json:"revoked_at"`
	RevokedReason *string    `json:"revoked_reason"`
}

// ProfessorUsage is GET /app/admin/professors/{id}/mcp-usage.
type ProfessorUsage struct {
	Professor struct {
		ID      uuid.UUID `json:"id"`
		Name    string    `json:"name"`
		AltName string    `json:"alt_name"`
		Email   string    `json:"email"`
	} `json:"professor"`
	Days         int              `json:"days"`
	From         string           `json:"from"`
	To           string           `json:"to"`
	TimeZone     string           `json:"timezone"`
	Totals       Counts           `json:"totals"`
	Daily        []DayPoint       `json:"daily"`
	Tools        []ToolUsage      `json:"tools"`
	CallsToday   int              `json:"calls_today"`
	QuotaPercent *float64         `json:"quota_percent"`
	RefusedToday int              `json:"refused_today"`
	WritesHour   int              `json:"writes_hour"`
	Grants       []AdminGrant     `json:"grants"`
	Limits       oauth.LimitsView `json:"limits"`
	Overridden   bool             `json:"overridden"`
}

// professorUsage answers GET /app/admin/professors/{id}/mcp-usage?days=30
// (1 to 90): the professor's daily series and tools over the last days
// (today included), today's counters, every grant (revoked ones last) and
// the limits. Any account but a professor is 404.
func (s *Service) professorUsage(w http.ResponseWriter, r *http.Request) error {
	days := 30
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxDetailDays {
			return httpx.BadRequest("bad_days", "days is between 1 and 90")
		}
		days = n
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	to := s.today()
	from := to.AddDate(0, 0, -(days - 1))
	out := ProfessorUsage{Days: days, From: from.Format(dayLayout), To: to.Format(dayLayout), TimeZone: Casablanca.String(),
		Tools: []ToolUsage{}, Grants: []AdminGrant{}}
	err = s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		a, err := q.McpAdminProfessor(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		out.Professor.ID, out.Professor.Email, out.Professor.Name, out.Professor.AltName = a.ID, a.Email, a.Name, a.AltName
		if out.Daily, err = dailySeries(r, q, from, to, &id); err != nil {
			return err
		}
		for _, d := range out.Daily {
			out.Totals.Calls += d.Calls
			out.Totals.Writes += d.Writes
			out.Totals.Errors += d.Errors
			out.Totals.Refused += d.Refused
		}
		tools, err := q.McpProfessorTools(ctx, dbq.McpProfessorToolsParams{AccountID: id, FromDay: from, ToDay: to})
		if err != nil {
			return err
		}
		for _, t := range tools {
			out.Tools = append(out.Tools, ToolUsage{Tool: t.Tool, Counts: countsOf(t.Calls, t.Writes, t.Errors, t.Refused)})
		}
		td, err := q.McpProfessorToday(ctx, id)
		if err != nil {
			return err
		}
		out.CallsToday, out.RefusedToday, out.WritesHour = int(td.CallsToday), int(td.RefusedToday), int(td.WritesHour)
		grants, err := q.McpProfessorGrants(ctx, id)
		if err != nil {
			return err
		}
		for _, g := range grants {
			out.Grants = append(out.Grants, AdminGrant{Grant: oauth.Grant{ID: g.ID,
				Provider: oauth.ConsentProvider{ID: g.ProviderID, Name: g.ProviderName, LogoURL: g.ProviderLogoUrl},
				Client:   oauth.GrantClient{Name: g.ClientName, Kind: g.ClientKind, Verified: g.ClientVerified},
				Org:      oauth.ConsentOrg{ID: g.OrgID, Name: g.OrgName},
				Scopes:   g.Scopes, CreatedAt: g.CreatedAt, LastUsedAt: g.LastUsedAt,
			}, RevokedAt: g.RevokedAt, RevokedReason: g.RevokedReason})
		}
		st, err := q.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		var ov *dbq.McpLimitOverride
		if o, err := q.GetMcpLimitOverride(ctx, id); err == nil {
			ov = &o
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		out.Limits = oauth.LimitsViewOf(st, ov)
		out.Overridden = limitsOf(out.Limits).Overridden
		out.QuotaPercent = quotaPercent(out.CallsToday, out.Limits.Effective.CallsPerDay)
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// adminRevokeGrant answers POST
// /app/admin/professors/{id}/mcp-grants/{grantId}/revoke: the admin
// revokes one of the professor's active grants (its tokens and codes end),
// audited mcp.grant_revoked with reason admin. Another professor's grant,
// a revoked one or an unknown professor is 404.
func (s *Service) adminRevokeGrant(w http.ResponseWriter, r *http.Request) error {
	id, err1 := uuid.Parse(r.PathValue("id"))
	gid, err2 := uuid.Parse(r.PathValue("grantId"))
	if err1 != nil || err2 != nil {
		return httpx.NotFound("not_found")
	}
	err := s.adminTx(r, authz.Update, func(a auth.Actor, q *dbq.Queries) error {
		if _, err := q.GetProfessor(r.Context(), id); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		n, err := auth.RevokeMCPGrants(r.Context(), q, auth.MCPGrantFilter{GrantID: &gid, AccountID: &id}, auth.MCPRevokedByAdmin, &a.AccountID)
		if err == nil && n == 0 {
			return httpx.NotFound("not_found")
		}
		return err
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Alert is one of the console's alerts. Professor is null for a global
// alert (kind global_capacity).
type Alert struct {
	ID          uuid.UUID  `json:"id"`
	Kind        string     `json:"kind"`
	Limit       string     `json:"limit"`
	LimitValue  int        `json:"limit_value"`
	WindowStart time.Time  `json:"window_start"`
	CreatedAt   time.Time  `json:"created_at"`
	ReadAt      *time.Time `json:"read_at"`
	Professor   *struct {
		ID      uuid.UUID `json:"id"`
		Name    string    `json:"name"`
		AltName string    `json:"alt_name"`
	} `json:"professor"`
}

// listAlerts answers GET /app/admin/mcp/alerts?unread=1&limit=&cursor=:
// newest first, unread only with unread=1 (or true).
func (s *Service) listAlerts(w http.ResponseWriter, r *http.Request) error {
	lim, err := pageLimit(r)
	if err != nil {
		return err
	}
	u := r.URL.Query().Get("unread")
	p := dbq.ListMcpAlertsParams{Unread: u == "1" || u == "true", Lim: lim + 1}
	if c := r.URL.Query().Get("cursor"); c != "" {
		parts, err := decodeCursor(c, 2)
		if err != nil {
			return err
		}
		at, e1 := time.Parse(time.RFC3339Nano, parts[0])
		id, e2 := uuid.Parse(parts[1])
		if e1 != nil || e2 != nil {
			return httpx.BadRequest("bad_cursor", "unknown cursor")
		}
		p.AfterAt, p.AfterID = &at, &id
	}
	out := struct {
		Alerts     []Alert `json:"alerts"`
		NextCursor *string `json:"next_cursor"`
	}{Alerts: []Alert{}}
	err = s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) error {
		rows, err := q.ListMcpAlerts(r.Context(), p)
		if err != nil {
			return err
		}
		if len(rows) > int(lim) {
			rows = rows[:lim]
			last := rows[len(rows)-1]
			out.NextCursor = encodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
		}
		for _, x := range rows {
			a := Alert{ID: x.ID, Kind: x.Kind, Limit: x.LimitName, LimitValue: int(x.LimitValue), WindowStart: x.WindowStart,
				CreatedAt: x.CreatedAt, ReadAt: x.ReadAt}
			if x.AccountID != nil {
				a.Professor = &struct {
					ID      uuid.UUID `json:"id"`
					Name    string    `json:"name"`
					AltName string    `json:"alt_name"`
				}{ID: *x.AccountID, Name: x.ProfessorName, AltName: x.ProfessorAltName}
			}
			out.Alerts = append(out.Alerts, a)
		}
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// readAlerts answers POST /app/admin/mcp/alerts/read {ids} or {all: true}:
// marks them read (already read ones are left as they are) and answers
// {marked}.
func (s *Service) readAlerts(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		IDs []uuid.UUID `json:"ids"`
		All bool        `json:"all"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.All == (len(in.IDs) > 0) || len(in.IDs) > maxAlertIDs {
		return httpx.BadRequest("bad_alerts", "send ids (1 to 500) or all: true")
	}
	var n int64
	err := s.adminTx(r, authz.Update, func(_ auth.Actor, q *dbq.Queries) (err error) {
		if in.All {
			n, err = q.MarkAllMcpAlertsRead(r.Context())
		} else {
			n, err = q.MarkMcpAlertsRead(r.Context(), in.IDs)
		}
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"marked": n})
}

// countAlerts answers GET /app/admin/mcp/alerts/count: {unread}, for the
// admin sidebar's badge.
func (s *Service) countAlerts(w http.ResponseWriter, r *http.Request) error {
	var n int32
	err := s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) (err error) {
		n, err = q.CountUnreadMcpAlerts(r.Context())
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]int32{"unread": n})
}
