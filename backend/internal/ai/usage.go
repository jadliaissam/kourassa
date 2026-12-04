package ai

// Caps and usage (M9-T06a, M9 decision 9, docs/specs/ai.md "Caps and
// usage"). Every request is checked when it is created, under the
// owner's advisory lock (createRequest), so parallel calls cannot pass
// a bound together:
//   - at most Limits.PerMinute requests in the last minute (429 ai_rate_limited);
//   - at most Limits.MonthlyRequests in the calendar month, Africa/Casablanca
//     (429 ai_cap_reached), every kind and key counted;
//   - an org key: the org's tokens this month (the org's zone) below the
//     admin's budget (429 ai_budget_reached; no budget = 0 = nothing served).
// Tokens are known only once a request settles, so requests in flight may
// pass the budget by their own tokens (3 open per professor, so up to 3 x
// the org's active professors).
//
// Usage: the professor's month by provider and key source (an estimate for
// their own keys when both prices are set); the admin's month of the org's
// key by professor and provider, with the budget.

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"strconv"
	"time"
	_ "time/tzdata" // the zones, whatever the image ships

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Limits are the per-professor request bounds (AI_MONTHLY_REQUESTS,
// AI_RATE_PER_MINUTE).
type Limits struct {
	MonthlyRequests int
	PerMinute       int
}

// DefaultLimits are the plan's defaults (M9 decision 9).
var DefaultLimits = Limits{MonthlyRequests: 300, PerMinute: 10}

// WithLimits sets the request bounds (a zero field keeps the default) and
// returns s.
func (s *Service) WithLimits(l Limits) *Service {
	if l.MonthlyRequests > 0 {
		s.limits.MonthlyRequests = l.MonthlyRequests
	}
	if l.PerMinute > 0 {
		s.limits.PerMinute = l.PerMinute
	}
	return s
}

const (
	CodeRateLimited   = "ai_rate_limited"
	CodeCapReached    = "ai_cap_reached"
	CodeBudgetReached = "ai_budget_reached"

	// maxBudget bounds an org's monthly token budget (the column's check).
	maxBudget = 1_000_000_000_000
	// maxPrice bounds a price per million tokens (USD; the column's check).
	maxPrice = 100_000
)

// platformZone is the professor's month (own-key rows have no org; every
// org uses this zone by default).
var platformZone = mustZone("Africa/Casablanca")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// monthOf returns the month [start, end) holding t in loc.
func monthOf(t time.Time, loc *time.Location) (time.Time, time.Time) {
	t = t.In(loc)
	start := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
	return start, start.AddDate(0, 1, 0)
}

// orgZone is the org's zone (an unknown name falls back to the platform's).
func orgZone(ctx context.Context, q *dbq.Queries, org uuid.UUID) (*time.Location, error) {
	tz, err := q.GetOrgTimezone(ctx, org)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return platformZone, nil
	}
	return loc, nil
}

func tooMany(code, msg string) error {
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: code, Message: msg}
}

// checkCaps refuses a request past a bound. It runs in createRequest's
// transaction, after the owner's advisory lock. Windows use the
// database's clock (the transaction's now(), which is also the new row's
// created_at), never the server's. withBudget false skips the org's token budget
// (the admin's org-key test).
func (s *Service) checkCaps(ctx context.Context, q *dbq.Queries, owner uuid.UUID, k keyRef, withBudget bool) error {
	now, err := q.TxNow(ctx)
	if err != nil {
		return err
	}
	recent, err := q.CountAIRequestsSince(ctx, dbq.CountAIRequestsSinceParams{OwnerID: owner, Since: now.Add(-time.Minute)})
	if err != nil {
		return err
	}
	if int(recent) >= s.limits.PerMinute {
		return tooMany(CodeRateLimited, "too many AI requests this minute, wait a moment")
	}
	from, _ := monthOf(now, platformZone)
	month, err := q.CountAIRequestsSince(ctx, dbq.CountAIRequestsSinceParams{OwnerID: owner, Since: from})
	if err != nil {
		return err
	}
	if int(month) >= s.limits.MonthlyRequests {
		return tooMany(CodeCapReached, "the monthly AI request limit is reached")
	}
	if k.source != sourceOrg || !withBudget {
		return nil
	}
	if k.orgID == nil {
		return tooMany(CodeBudgetReached, "the organization's AI budget is used up")
	}
	budget, err := q.GetOrgAIBudget(ctx, *k.orgID)
	if err != nil {
		return err
	}
	if budget <= 0 {
		return tooMany(CodeBudgetReached, "the organization's AI budget is used up")
	}
	loc, err := orgZone(ctx, q, *k.orgID)
	if err != nil {
		return err
	}
	ofrom, _ := monthOf(now, loc)
	used, err := q.OrgAITokensSince(ctx, dbq.OrgAITokensSinceParams{OrgID: *k.orgID, Since: ofrom})
	if err != nil {
		return err
	}
	if used >= budget {
		return tooMany(CodeBudgetReached, "the organization's AI budget is used up")
	}
	return nil
}

// ---- prices ------------------------------------------------------------

// optPrice is a price field of a key PUT: left out (set false) keeps the
// stored price, null clears it, a number sets it.
type optPrice struct {
	set bool
	v   *float64
}

func (o *optPrice) UnmarshalJSON(b []byte) error {
	o.set = true
	return json.Unmarshal(b, &o.v)
}

// keepPrices keeps the stored prices the PUT left out.
func (p *parsedKey) keepPrices(in, out pgtype.Numeric) {
	if p.keepIn {
		p.priceIn = in
	}
	if p.keepOut {
		p.priceOut = out
	}
}

// parsePrice reads an optional price per million tokens: null or absent
// clears it; 0..100000 USD, rounded to 4 decimals.
func parsePrice(v *float64, field string) (pgtype.Numeric, error) {
	if v == nil {
		return pgtype.Numeric{}, nil
	}
	if math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || *v > maxPrice {
		return pgtype.Numeric{}, httpx.BadRequest("invalid_"+field, field+" is a number from 0 to 100000")
	}
	return pgtype.Numeric{Int: big.NewInt(int64(math.Round(*v * 10000))), Exp: -4, Valid: true}, nil
}

// priceOf is a stored price (nil: not set).
func priceOf(n pgtype.Numeric) *float64 {
	if !n.Valid {
		return nil
	}
	f, err := n.Float64Value()
	if err != nil || !f.Valid {
		return nil
	}
	return &f.Float64
}

// estimate is the cost of tokens at both prices (nil unless both are set),
// rounded to 4 decimals.
func estimate(in, out int64, pin, pout *float64) *float64 {
	if pin == nil || pout == nil {
		return nil
	}
	v := math.Round((float64(in)**pin+float64(out)**pout)/1e6*10000) / 10000
	return &v
}

// ---- the month in a query --------------------------------------------------

// parseMonth reads ?month=YYYY-MM (default: now's month in loc). Months
// before 2026 or after now's are refused.
func parseMonth(r *http.Request, now time.Time, loc *time.Location) (time.Time, time.Time, error) {
	cur, _ := monthOf(now, loc)
	m := r.URL.Query().Get("month")
	if m == "" {
		return cur, cur.AddDate(0, 1, 0), nil
	}
	bad := httpx.BadRequest("invalid_month", "month is YYYY-MM, from 2026-01 to this month")
	if len(m) != 7 || m[4] != '-' {
		return time.Time{}, time.Time{}, bad
	}
	y, err1 := strconv.Atoi(m[:4])
	mo, err2 := strconv.Atoi(m[5:])
	if err1 != nil || err2 != nil || mo < 1 || mo > 12 || y < 2026 {
		return time.Time{}, time.Time{}, bad
	}
	start := time.Date(y, time.Month(mo), 1, 0, 0, 0, 0, loc)
	if start.After(cur) {
		return time.Time{}, time.Time{}, bad
	}
	return start, start.AddDate(0, 1, 0), nil
}

// ---- the professor's usage -------------------------------------------------

// UsageRow is one provider and key source in a month.
type UsageRow struct {
	Provider  string `json:"provider"`
	KeySource string `json:"key_source"`
	Requests  int32  `json:"requests"`
	TokensIn  int64  `json:"tokens_in"`
	TokensOut int64  `json:"tokens_out"`
	// EstimateUSD: own keys only, when both prices are set on the key now.
	EstimateUSD *float64 `json:"estimate_usd"`
}

// OwnUsage is GET /app/ai/usage.
type OwnUsage struct {
	Month           string     `json:"month"`
	Rows            []UsageRow `json:"rows"`
	Requests        int32      `json:"requests"`
	TokensIn        int64      `json:"tokens_in"`
	TokensOut       int64      `json:"tokens_out"`
	MonthlyRequests int        `json:"monthly_requests_limit"`
	PerMinute       int        `json:"per_minute_limit"`
}

// ownUsage answers GET /app/ai/usage?month=YYYY-MM: the professor's
// requests and tokens in the month (Africa/Casablanca) by provider and key
// source, and the limits.
func (s *Service) ownUsage(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	ctx := r.Context()
	from, to, err := parseMonth(r, time.Now(), platformZone)
	if err != nil {
		return err
	}
	rows, err := q.OwnAIUsage(ctx, dbq.OwnAIUsageParams{OwnerID: a.AccountID, FromAt: from, ToAt: to})
	if err != nil {
		return err
	}
	keys, err := q.ListProfessorAIKeys(ctx, a.AccountID)
	if err != nil {
		return err
	}
	prices := map[string]dbq.ProfessorAiKey{}
	for _, k := range keys {
		prices[k.Provider] = k
	}
	out := OwnUsage{Month: from.Format("2006-01"), Rows: make([]UsageRow, 0, len(rows)),
		MonthlyRequests: s.limits.MonthlyRequests, PerMinute: s.limits.PerMinute}
	for _, x := range rows {
		u := UsageRow{Provider: x.Provider, KeySource: x.KeySource, Requests: x.Requests, TokensIn: x.TokensIn, TokensOut: x.TokensOut}
		if k, ok := prices[x.Provider]; ok && x.KeySource == sourceProfessor {
			u.EstimateUSD = estimate(x.TokensIn, x.TokensOut, priceOf(k.PriceInPerMtok), priceOf(k.PriceOutPerMtok))
		}
		out.Rows = append(out.Rows, u)
		out.Requests += x.Requests
		out.TokensIn += x.TokensIn
		out.TokensOut += x.TokensOut
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// ---- the admin's org usage and budget --------------------------------------

// OrgUsageRow is one professor and provider on the org's key in a month.
type OrgUsageRow struct {
	ProfessorID   uuid.UUID `json:"professor_id"`
	ProfessorName string    `json:"professor_name"`
	Provider      string    `json:"provider"`
	Requests      int32     `json:"requests"`
	TokensIn      int64     `json:"tokens_in"`
	TokensOut     int64     `json:"tokens_out"`
	// EstimateUSD: when both prices are set on the org's key now.
	EstimateUSD *float64 `json:"estimate_usd"`
}

// OrgUsage is GET /app/admin/orgs/{orgId}/ai/usage.
type OrgUsage struct {
	Month         string        `json:"month"`
	Rows          []OrgUsageRow `json:"rows"`
	Requests      int32         `json:"requests"`
	TokensIn      int64         `json:"tokens_in"`
	TokensOut     int64         `json:"tokens_out"`
	MonthlyTokens int64         `json:"monthly_tokens"`
}

// orgUsage answers the org key's usage in a month (the org's zone) by
// professor and provider, and the org's budget.
func (s *Service) orgUsage(w http.ResponseWriter, x adminReq) error {
	ctx := x.r.Context()
	loc, err := orgZone(ctx, x.q, x.org)
	if err != nil {
		return err
	}
	from, to, err := parseMonth(x.r, time.Now(), loc)
	if err != nil {
		return err
	}
	rows, err := x.q.OrgAIUsage(ctx, dbq.OrgAIUsageParams{OrgID: x.org, FromAt: from, ToAt: to})
	if err != nil {
		return err
	}
	keys, err := x.q.ListOrgAIKeys(ctx, x.org)
	if err != nil {
		return err
	}
	prices := map[string]dbq.OrgAiKey{}
	for _, k := range keys {
		prices[k.Provider] = k
	}
	budget, err := x.q.GetOrgAIBudget(ctx, x.org)
	if err != nil {
		return err
	}
	out := OrgUsage{Month: from.Format("2006-01"), Rows: make([]OrgUsageRow, 0, len(rows)), MonthlyTokens: budget}
	for _, u := range rows {
		v := OrgUsageRow{ProfessorID: u.OwnerID, ProfessorName: u.DisplayName, Provider: u.Provider, Requests: u.Requests, TokensIn: u.TokensIn, TokensOut: u.TokensOut}
		if k, ok := prices[u.Provider]; ok {
			v.EstimateUSD = estimate(u.TokensIn, u.TokensOut, priceOf(k.PriceInPerMtok), priceOf(k.PriceOutPerMtok))
		}
		out.Rows = append(out.Rows, v)
		out.Requests += u.Requests
		out.TokensIn += u.TokensIn
		out.TokensOut += u.TokensOut
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// setBudget answers PUT …/ai/budget {monthly_tokens}: the org key's monthly
// token budget (0: the org key serves nothing). Audited when it changes.
func (s *Service) setBudget(w http.ResponseWriter, x adminReq) error {
	ctx := x.r.Context()
	var in struct {
		MonthlyTokens *int64 `json:"monthly_tokens"`
	}
	if err := httpx.DecodeJSONLimit(w, x.r, &in, maxBody); err != nil {
		return err
	}
	if in.MonthlyTokens == nil || *in.MonthlyTokens < 0 || *in.MonthlyTokens > maxBudget {
		return httpx.BadRequest("invalid_monthly_tokens", "monthly_tokens is a whole number from 0 to 1000000000000")
	}
	cur, err := x.q.GetOrgAIBudget(ctx, x.org)
	if err != nil {
		return err
	}
	if cur != *in.MonthlyTokens {
		by := x.actor.AccountID
		if _, err := x.q.UpsertOrgAIBudget(ctx, dbq.UpsertOrgAIBudgetParams{OrgID: x.org, MonthlyTokens: *in.MonthlyTokens, UpdatedBy: &by}); err != nil {
			return err
		}
		if err := audit.Org(ctx, x.q, x.actor, x.org, "ai.budget_changed", "org", x.org, map[string]any{"monthly_tokens": *in.MonthlyTokens}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"monthly_tokens": *in.MonthlyTokens})
}
