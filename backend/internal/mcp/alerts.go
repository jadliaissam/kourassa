package mcp

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"
	_ "time/tzdata" // the zones, whatever the image ships

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

// The admin's alert emails (docs/specs/mcp.md "Usage dashboard and
// alerts"): reached (from the refused call, at most one per professor and
// Casablanca day), the weekly suggestion and the global capacity (sweeper
// tasks). Each goes to every active platform admin, in their locale, in the
// transaction that records the alert: no alert row, no email.
const (
	TemplateReached  = "mcp_limit_reached"
	TemplateRepeated = "mcp_repeated_refusals"
	TemplateCapacity = "mcp_capacity"

	// RepeatedEvery and CapacityEvery are the sweeper intervals of the two
	// jobs; the alert's throttle key makes the first one weekly (from Monday
	// 08:00 Casablanca) and the second at most hourly.
	RepeatedEvery = 15 * time.Minute
	CapacityEvery = 10 * time.Minute

	// bucketAlertMail in mcp_usage throttles the reached email to one per
	// professor and Casablanca day, whatever the window.
	bucketAlertMail = "alert_mail"
	repeatedBatch   = 200
)

// Casablanca is the zone of the quota days and of the dashboard.
var Casablanca = mustZone("Africa/Casablanca")

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// professorURL is the admin's page of a professor (its MCP card).
func professorURL(base string, id uuid.UUID) string { return base + "/admin/professors/" + id.String() }

// adminMail queues one email per active platform admin; data(locale) gives
// the template's data in that admin's language.
func adminMail(ctx context.Context, tx pgx.Tx, template string, data func(locale string) map[string]string) error {
	admins, err := dbq.New(tx).PlatformAdminRecipients(ctx)
	if err != nil {
		return err
	}
	if len(admins) == 0 {
		slog.WarnContext(ctx, "mcp: no active platform admin to email", "template", template)
	}
	for _, ad := range admins {
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: template, To: ad.Email, Locale: ad.Locale, Data: data(ad.Locale)}); err != nil {
			return err
		}
	}
	return nil
}

// mailReached queues the reached email of a professor's refused call, at
// most once per professor and Casablanca day (dayStart). It runs in the
// professor's transaction (refused), right after a new "reached" alert.
func (q *request) mailReached(ctx context.Context, tx pgx.Tx, ref *Refusal, dayStart time.Time) error {
	p, qq := q.p, dbq.New(tx)
	_, err := qq.McpMarkLimited(ctx, dbq.McpMarkLimitedParams{AccountID: p.AccountID, Bucket: bucketAlertMail, WindowStart: dayStart})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // already emailed today
	} else if err != nil {
		return err
	}
	who, err := qq.McpProfessorName(ctx, p.AccountID)
	if err != nil {
		return err
	}
	org, err := qq.GetOrg(ctx, p.OrgID)
	if err != nil {
		return err
	}
	at := q.s.now().In(Casablanca).Format("15:04")
	return adminMail(ctx, tx, TemplateReached, func(locale string) map[string]string {
		return map[string]string{"professor": mailer.Name(who.DisplayName, who.DisplayNameAr, locale), "org": org.Name,
			"limit": ref.Window, "value": strconv.Itoa(ref.Limit), "time": at, "url": professorURL(q.s.base, p.AccountID)}
	})
}

// RepeatedAlerts is the weekly sweeper task: from Monday 08:00 Casablanca,
// one "repeated" alert per professor refused on at least 3 days of the
// previous week (app_mcp_alert_repeated), with its email when the admin's
// switch is on. It returns how many alerts it recorded.
func RepeatedAlerts(ctx context.Context, pool *pgxpool.Pool, base string, now time.Time) (int, error) {
	total := 0
	for range 50 {
		var n int
		err := db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			rows, err := q.McpAlertRepeated(ctx, dbq.McpAlertRepeatedParams{Now: now, Lim: repeatedBatch})
			if err != nil || len(rows) == 0 {
				return err
			}
			n = len(rows)
			set, err := q.GetMcpSettings(ctx)
			if err != nil || !set.AlertRepeatedEmail {
				return err
			}
			for _, r := range rows {
				ar := &r.DisplayNameAr
				if r.DisplayNameAr == "" {
					ar = nil
				}
				if err := adminMail(ctx, tx, TemplateRepeated, func(locale string) map[string]string {
					return map[string]string{"professor": mailer.Name(r.DisplayName, ar, locale), "days": strconv.Itoa(int(r.RefusedDays)),
						"week": r.WeekStart.Format("02/01/2006"), "url": professorURL(base, r.AccountID)}
				}); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < repeatedBatch {
			break
		}
	}
	if total > 0 {
		slog.InfoContext(ctx, "mcp: repeated refusal alerts", "count", total)
	}
	return total, nil
}

// CapacityAlerts is the capacity sweeper task: when today's counted calls
// reach the warning percent of the capacity (app_mcp_capacity: the admin's
// figure, else the sum of the connected professors' effective daily
// quotas, from 5 connected professors), one global alert per Casablanca day, with its email when the admin's
// switch is on. It reports whether it recorded an alert.
func CapacityAlerts(ctx context.Context, pool *pgxpool.Pool, base string, now time.Time) (bool, error) {
	fresh := false
	err := db.InTx(ctx, pool, db.Scope{}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rows, err := q.McpAlertCapacity(ctx, now)
		if err != nil || len(rows) == 0 {
			return err
		}
		fresh = true
		set, err := q.GetMcpSettings(ctx)
		if err != nil || !set.AlertCapacityEmail {
			return err
		}
		r := rows[0]
		pct := int64(r.Used) * 100 / int64(max(r.Capacity, 1))
		at := now.In(Casablanca).Format("15:04")
		return adminMail(ctx, tx, TemplateCapacity, func(string) map[string]string {
			return map[string]string{"used": strconv.Itoa(int(r.Used)), "capacity": strconv.Itoa(int(r.Capacity)),
				"percent": strconv.FormatInt(pct, 10), "time": at, "url": base + "/admin/mcp"}
		})
	})
	return fresh, err
}

// alertsOn reports whether a professor's call records the alert kind:
// the master switch, and for warnings their own switch.
func alertsOn(set dbq.McpSetting, kind string) bool {
	if !set.AlertsEnabled {
		return false
	}
	return kind != AlertWarning || set.AlertWarning
}
