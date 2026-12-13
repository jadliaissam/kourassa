package mcp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/oauth"
)

// Limit windows as the client and the admin's alerts name them.
const (
	WindowMinute = "minute"
	WindowDay    = "day"
	WindowWrites = "writes_hour"
	// windowProtocol is the per-professor protocol ceiling.
	windowProtocol = "protocol"
)

// Refusal is why the professor's quota refused a call.
type Refusal struct {
	Window     string `json:"window"`
	Limit      int    `json:"limit"`
	RetryAfter int    `json:"retry_after_s"`
}

// errRefused rolls back the counting transaction of a refused call, so a
// refused call is not counted.
type errRefused struct{ r Refusal }

func (e errRefused) Error() string { return "mcp: refused by the " + e.r.Window + " limit" }

func secondsDur(s int) time.Duration { return time.Duration(max(s, 1)) * time.Second }

// scope is the professor's transaction scope.
func scope(p oauth.Principal) db.Scope {
	return db.Scope{OrgID: p.OrgID, AccountID: p.AccountID, Role: db.RoleProfessor}
}

// takeProtocol counts one request of any method against the professor's
// fixed protocol ceiling (ProtocolPerMinute) and reads the quota windows for
// the RateLimit header. A refusal is returned, not an error.
func (s *Service) takeProtocol(ctx context.Context, q *request) (*Refusal, error) {
	var ref *Refusal
	err := db.InTx(ctx, s.pool, scope(q.p), func(tx pgx.Tx) error {
		qq := dbq.New(tx)
		st, err := qq.McpQuotaState(ctx, q.p.AccountID)
		if err != nil {
			return err
		}
		q.quota = &st
		_, err = qq.McpTakeWindow(ctx, dbq.McpTakeWindowParams{AccountID: q.p.AccountID, Bucket: windowProtocol, Lim: ProtocolPerMinute})
		if errors.Is(err, pgx.ErrNoRows) {
			ref = &Refusal{Window: WindowMinute, Limit: ProtocolPerMinute, RetryAfter: int(st.MinuteLeftS)}
			return nil
		}
		return err
	})
	return ref, err
}

// take counts one tools/call, resources/read or prompts/get (and, for a
// write, one write) against the professor's effective limits: the sliding
// minute, the Casablanca day, the hour's writes. A limit of 0 refuses every
// call. Within limits it records the admin's alerts at the warning
// threshold (the day and the hour's writes). A refused call is not
// counted: its refusal is recorded instead (refused).
func (q *request) take(ctx context.Context, write bool) (*Refusal, error) {
	s, p, l := q.s, q.p, q.p.Limits
	var ref *Refusal
	err := db.InTx(ctx, s.pool, scope(p), func(tx pgx.Tx) error {
		qq := dbq.New(tx)
		st, err := qq.McpQuotaState(ctx, p.AccountID)
		if err != nil {
			return err
		}
		refuse := func(window string, limit int, retry int32) error {
			return errRefused{Refusal{Window: window, Limit: limit, RetryAfter: max(int(retry), 1)}}
		}
		if l.CallsPerMinute <= 0 {
			return refuse(WindowMinute, 0, st.MinuteLeftS)
		}
		m, err := qq.McpTakeMinute(ctx, dbq.McpTakeMinuteParams{AccountID: p.AccountID, Lim: int32(l.CallsPerMinute)})
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse(WindowMinute, l.CallsPerMinute, st.MinuteLeftS)
		} else if err != nil {
			return err
		}
		d, err := qq.McpTakeWindow(ctx, dbq.McpTakeWindowParams{AccountID: p.AccountID, Bucket: WindowDay, Lim: int32(l.CallsPerDay)})
		if errors.Is(err, pgx.ErrNoRows) {
			return refuse(WindowDay, l.CallsPerDay, st.DayLeftS)
		} else if err != nil {
			return err
		}
		var wr dbq.McpTakeWindowRow
		if write {
			wr, err = qq.McpTakeWindow(ctx, dbq.McpTakeWindowParams{AccountID: p.AccountID, Bucket: WindowWrites, Lim: int32(l.WritesPerHour)})
			if errors.Is(err, pgx.ErrNoRows) {
				return refuse(WindowWrites, l.WritesPerHour, st.HourLeftS)
			} else if err != nil {
				return err
			}
		}
		st.MinuteCount, st.MinuteCarried, st.DayCount = m.Count, m.Carried, d.Count
		if write {
			st.WritesCount = wr.Count
		}
		q.quota = &st
		set, err := qq.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		if !alertsOn(set, AlertWarning) {
			return nil
		}
		// The warning, once per window: the day's calls and the hour's
		// writes only (the minute passes too fast to be worth an alert).
		for _, x := range []struct {
			name        string
			used, limit int
			windowStart time.Time
			counted     bool
		}{
			{WindowDay, int(d.Count), l.CallsPerDay, st.DayStart, true},
			{WindowWrites, int(wr.Count), l.WritesPerHour, st.HourStart, write},
		} {
			if !x.counted || !warns(x.used, x.limit, int(set.AlertWarnPercent)) {
				continue
			}
			if _, err := insertAlert(ctx, tx, dbq.InsertMcpAlertParams{ID: db.NewID(), AccountID: &p.AccountID, Kind: AlertWarning,
				LimitName: x.name, LimitValue: int32(x.limit), WindowStart: x.windowStart}); err != nil {
				return err
			}
		}
		return nil
	})
	var er errRefused
	if errors.As(err, &er) {
		ref = &er.r
		if err := q.refused(ctx, ref); err != nil {
			return nil, err
		}
		return ref, nil
	}
	return ref, err
}

// Alert kinds (mcp_alerts.kind).
const (
	AlertWarning  = "warning"
	AlertReached  = "reached"
	AlertRepeated = "repeated"
	AlertCapacity = "global_capacity"
)

// insertAlert records an alert unless the window already has it (the
// throttle key), in a savepoint so a duplicate leaves tx usable. It reports
// whether the alert is new.
func insertAlert(ctx context.Context, tx pgx.Tx, a dbq.InsertMcpAlertParams) (bool, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return false, err
	}
	if err := dbq.New(sp).InsertMcpAlert(ctx, a); err != nil {
		_ = sp.Rollback(ctx)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" { // unique_violation
			return false, nil
		}
		return false, err
	}
	return true, sp.Commit(ctx)
}

// warns reports whether used calls reach warn percent of a limit without
// passing it: the warning's threshold (a count at the limit is still
// allowed; the limit is "reached" on the first refused call).
func warns(used, limit, warn int) bool {
	return limit > 0 && used >= int(math.Ceil(float64(limit)*float64(warn)/100))
}

// refused records a refusal: the window's "reached" alert (when alerts are
// on) with the admins' email, and, once per window, an mcp.rate_limited
// audit row.
func (q *request) refused(ctx context.Context, ref *Refusal) error {
	p := q.p
	return db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) error {
		qq := dbq.New(tx)
		st, err := qq.McpQuotaState(ctx, p.AccountID)
		if err != nil {
			return err
		}
		q.quota = &st
		start := map[string]time.Time{WindowMinute: st.MinuteStart, WindowDay: st.DayStart, WindowWrites: st.HourStart}[ref.Window]
		set, err := qq.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		// The day's and the hour's writes' first refusal is an alert (the
		// minute's is not).
		// A new reached alert emails the platform admins (their switch),
		// once per professor and day.
		if alertsOn(set, AlertReached) && ref.Limit > 0 && ref.Window != WindowMinute {
			fresh, err := insertAlert(ctx, tx, dbq.InsertMcpAlertParams{ID: db.NewID(), AccountID: &p.AccountID, Kind: AlertReached,
				LimitName: ref.Window, LimitValue: int32(ref.Limit), WindowStart: start})
			if err != nil {
				return err
			}
			if fresh && set.AlertEmail {
				if err := q.mailReached(ctx, tx, ref, st.DayStart); err != nil {
					return err
				}
			}
		}
		bucket := map[string]string{WindowMinute: "limited_minute", WindowDay: "limited_day", WindowWrites: "limited_writes"}[ref.Window]
		_, err = qq.McpMarkLimited(ctx, dbq.McpMarkLimitedParams{AccountID: p.AccountID, Bucket: bucket, WindowStart: start})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // already audited in this window
		} else if err != nil {
			return err
		}
		a := auth.Actor{AccountID: p.AccountID, Kind: db.RoleProfessor, ActiveOrgID: p.OrgID, Via: auth.ViaMCP, GrantID: p.GrantID}
		return audit.Org(ctx, qq, a, p.OrgID, "mcp.rate_limited", "mcp_grant", p.GrantID,
			map[string]any{"window": ref.Window, "limit": ref.Limit, "client": p.ClientID})
	})
}

// usage adds one call to the day's usage of the tool (or method) and to
// the hour's usage (the admin's load chart).
func (q *request) usage(ctx context.Context, tool string, write, failed, refused bool) error {
	one := func(b bool) int32 {
		if b {
			return 1
		}
		return 0
	}
	p := q.p
	return db.InTx(ctx, q.s.pool, scope(p), func(tx pgx.Tx) error {
		qq := dbq.New(tx)
		w, f, r := one(write && !refused), one(failed), one(refused)
		if err := qq.AddMcpUsageDaily(ctx, dbq.AddMcpUsageDailyParams{AccountID: p.AccountID, OrgID: p.OrgID, ProviderID: p.ProviderID,
			Tool: tool, Calls: 1, Writes: w, Errors: f, Refused: r}); err != nil {
			return err
		}
		return qq.AddMcpUsageHourly(ctx, dbq.AddMcpUsageHourlyParams{AccountID: p.AccountID, OrgID: p.OrgID, ProviderID: p.ProviderID,
			Calls: 1, Writes: w, Errors: f, Refused: r})
	})
}

// setRateHeaders writes the RateLimit-Policy of the professor's limits and,
// with a known state, the RateLimit of the minute window (remaining calls,
// seconds to its end).
func (s *Service) setRateHeaders(w http.ResponseWriter, p oauth.Principal, st *dbq.McpQuotaStateRow) {
	l := p.Limits
	w.Header().Set("RateLimit-Policy", fmt.Sprintf(`"minute";q=%d;w=60, "day";q=%d;w=86400`, l.CallsPerMinute, l.CallsPerDay))
	if st == nil {
		return
	}
	left := max(l.CallsPerMinute-int(st.MinuteCount+st.MinuteCarried), 0)
	if dayLeft := max(l.CallsPerDay-int(st.DayCount), 0); dayLeft < left {
		w.Header().Set("RateLimit", `"day";r=`+strconv.Itoa(dayLeft)+`;t=`+strconv.Itoa(int(max(st.DayLeftS, 0))))
		return
	}
	w.Header().Set("RateLimit", `"minute";r=`+strconv.Itoa(left)+`;t=`+strconv.Itoa(int(max(st.MinuteLeftS, 0))))
}
