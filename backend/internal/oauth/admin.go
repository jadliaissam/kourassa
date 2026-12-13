package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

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

// Provider is an accepted AI provider in the admin console.
type Provider struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	LogoURL *string   `json:"logo_url"`
	Enabled bool      `json:"enabled"`
	Matches []Match   `json:"matches"`
	// Professors with an active grant through it.
	Professors int       `json:"professors"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Match is one host a provider is recognised by.
type Match struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

type providerIn struct {
	Name    string  `json:"name"`
	LogoURL *string `json:"logo_url"`
	Enabled bool    `json:"enabled"`
	Matches []Match `json:"matches"`
}

// validHost reports a lower-case host name or IP literal (no port, scheme
// or wildcard).
func validHost(h string) bool {
	if a, err := netip.ParseAddr(h); err == nil {
		return a.Zone() == ""
	}
	if len(h) == 0 || len(h) > 253 || strings.HasSuffix(h, ".") {
		return false
	}
	for label := range strings.SplitSeq(h, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func (in *providerIn) check() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 80 {
		return httpx.BadRequest("bad_name", "the name is required (80 characters at most)")
	}
	if in.LogoURL != nil {
		v := strings.TrimSpace(*in.LogoURL)
		switch {
		case v == "":
			in.LogoURL = nil
		case len(v) > 2048 || !strings.HasPrefix(v, "https://"):
			return httpx.BadRequest("bad_logo_url", "the logo must be an https URL")
		default:
			in.LogoURL = &v
		}
	}
	if len(in.Matches) == 0 || len(in.Matches) > 20 {
		return httpx.BadRequest("bad_matches", "between 1 and 20 hosts are required")
	}
	seen := map[Match]bool{}
	for i, m := range in.Matches {
		m.Value = strings.ToLower(strings.TrimSpace(m.Value))
		if (m.Kind != MatchCIMDHost && m.Kind != MatchRedirectHost) || !validHost(m.Value) {
			return httpx.BadRequest("bad_matches", "each host is a kind (cimd_host or redirect_host) and a host name")
		}
		if seen[m] {
			return httpx.BadRequest("bad_matches", "a host is listed twice")
		}
		seen[m] = true
		in.Matches[i] = m
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "23503"
}

func (s *Service) providers(ctx context.Context, q *dbq.Queries) ([]Provider, error) {
	rows, err := q.ListMcpProviders(ctx)
	if err != nil {
		return nil, err
	}
	ms, err := q.ListMcpProviderMatches(ctx)
	if err != nil {
		return nil, err
	}
	byProvider := map[uuid.UUID][]Match{}
	for _, m := range ms {
		byProvider[m.ProviderID] = append(byProvider[m.ProviderID], Match{Kind: m.MatchKind, Value: m.MatchValue})
	}
	out := make([]Provider, 0, len(rows))
	for _, p := range rows {
		matches := byProvider[p.ID]
		if matches == nil {
			matches = []Match{}
		}
		out = append(out, Provider{ID: p.ID, Name: p.Name, LogoURL: p.LogoUrl, Enabled: p.Enabled, Matches: matches,
			Professors: int(p.Professors), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt})
	}
	return out, nil
}

func (s *Service) provider(ctx context.Context, q *dbq.Queries, id uuid.UUID) (Provider, error) {
	all, err := s.providers(ctx, q)
	if err != nil {
		return Provider{}, err
	}
	for _, p := range all {
		if p.ID == id {
			return p, nil
		}
	}
	return Provider{}, httpx.NotFound("not_found")
}

// listProviders answers GET /app/admin/mcp/providers.
func (s *Service) listProviders(w http.ResponseWriter, r *http.Request) error {
	var out []Provider
	err := s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) (err error) {
		out, err = s.providers(r.Context(), q)
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Provider{"providers": out})
}

func setMatches(ctx context.Context, q *dbq.Queries, id uuid.UUID, ms []Match) error {
	if err := q.DeleteMcpProviderMatches(ctx, id); err != nil {
		return err
	}
	for _, m := range ms {
		if err := q.AddMcpProviderMatch(ctx, dbq.AddMcpProviderMatchParams{ProviderID: id, MatchKind: m.Kind, MatchValue: m.Value}); err != nil {
			return err
		}
	}
	return nil
}

func matchTaken(err error) error {
	if isUniqueViolation(err) {
		return httpx.Conflict("match_taken", "a host already belongs to another provider")
	}
	return err
}

// createProvider answers POST /app/admin/mcp/providers {name, logo_url,
// enabled, matches}.
func (s *Service) createProvider(w http.ResponseWriter, r *http.Request) error {
	var in providerIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	var out Provider
	err := s.adminTx(r, authz.Create, func(a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		p, err := q.CreateMcpProvider(ctx, dbq.CreateMcpProviderParams{ID: db.NewID(), Name: in.Name, LogoUrl: in.LogoURL,
			Enabled: in.Enabled, CreatedBy: &a.AccountID})
		if err != nil {
			return err
		}
		if err := setMatches(ctx, q, p.ID, in.Matches); err != nil {
			return err
		}
		if err := writeAudit(ctx, q, &a.AccountID, "mcp.provider_changed", "mcp_provider", &p.ID,
			map[string]any{"op": "created", "enabled": in.Enabled}); err != nil {
			return err
		}
		out, err = s.provider(ctx, q, p.ID)
		return err
	})
	if err != nil {
		return matchTaken(err)
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Provider{"provider": out})
}

// updateProvider answers PUT /app/admin/mcp/providers/{id} (the whole
// provider). Turning it off revokes its grants at once.
func (s *Service) updateProvider(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	var in providerIn
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	var out Provider
	err = s.adminTx(r, authz.Update, func(a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		before, err := q.GetMcpProviderForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if _, err := q.UpdateMcpProvider(ctx, dbq.UpdateMcpProviderParams{ID: id, Name: in.Name, LogoUrl: in.LogoURL, Enabled: in.Enabled}); err != nil {
			return err
		}
		if err := setMatches(ctx, q, id, in.Matches); err != nil {
			return err
		}
		revoked := 0
		if before.Enabled && !in.Enabled {
			if revoked, err = auth.RevokeMCPGrants(ctx, q, auth.MCPGrantFilter{ProviderID: &id}, auth.MCPRevokedProviderOff, &a.AccountID); err != nil {
				return err
			}
		}
		if err := writeAudit(ctx, q, &a.AccountID, "mcp.provider_changed", "mcp_provider", &id,
			map[string]any{"op": "updated", "enabled_before": before.Enabled, "enabled": in.Enabled, "grants_revoked": revoked}); err != nil {
			return err
		}
		out, err = s.provider(ctx, q, id)
		return err
	})
	if err != nil {
		return matchTaken(err)
	}
	return httpx.JSON(w, http.StatusOK, map[string]Provider{"provider": out})
}

// CodeProviderHasGrants: a provider some grant (active or revoked) names
// cannot be deleted; the admin turns it off instead (409).
const CodeProviderHasGrants = "provider_has_grants"

// deleteProvider answers DELETE /app/admin/mcp/providers/{id}: a provider
// no grant has ever named goes, with its hosts and pending requests. One
// with grant history is kept for that history (mcp_grants.provider_id ON
// DELETE RESTRICT): 409 provider_has_grants, turn it off instead. Revoked
// grants leave after 13 months (sweeper), then it can be deleted.
func (s *Service) deleteProvider(w http.ResponseWriter, r *http.Request) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	inUse := httpx.Conflict(CodeProviderHasGrants, "AI clients connected through this provider: turn it off instead")
	err = s.adminTx(r, authz.Delete, func(a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		if _, err := q.GetMcpProviderForUpdate(ctx, id); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if used, err := q.McpProviderHasGrants(ctx, id); err != nil {
			return err
		} else if used {
			return inUse
		}
		if _, err := q.DeleteMcpProvider(ctx, id); err != nil {
			return err
		}
		return writeAudit(ctx, q, &a.AccountID, "mcp.provider_changed", "mcp_provider", &id, map[string]any{"op": "deleted"})
	})
	if isForeignKeyViolation(err) { // a grant made meanwhile
		return inUse
	}
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Settings is GET/PUT /app/admin/mcp/settings: the global switch, the
// default limits and the alert settings.
type Settings struct {
	Enabled              *bool `json:"enabled"`
	CallsPerMinute       *int  `json:"calls_per_minute"`
	CallsPerDay          *int  `json:"calls_per_day"`
	WritesPerHour        *int  `json:"writes_per_hour"`
	AlertsEnabled        *bool `json:"alerts_enabled"`
	AlertWarnPercent     *int  `json:"alert_warn_percent"`
	AlertEmail           *bool `json:"alert_email"`
	GlobalCapacityPerDay *int  `json:"global_capacity_per_day"`
	// One switch per alert kind (MCP-T03): the console warning, the weekly
	// "refused on 3 of 7 days" email and the capacity email (alert_email is
	// the reached email). Optional on PUT: omitted keeps the current value.
	AlertWarning       *bool `json:"alert_warning"`
	AlertRepeatedEmail *bool `json:"alert_repeated_email"`
	AlertCapacityEmail *bool `json:"alert_capacity_email"`
	// Read only: the capacity the global alert uses, the admin's figure or
	// else the sum of the connected professors' effective daily quotas.
	EffectiveCapacityPerDay *int `json:"effective_capacity_per_day,omitempty"`
	// Read only.
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

const maxLimit = 1_000_000

func settingsOf(st dbq.McpSetting) Settings {
	i := func(v int32) *int { x := int(v); return &x }
	out := Settings{Enabled: &st.Enabled, CallsPerMinute: i(st.CallsPerMinute), CallsPerDay: i(st.CallsPerDay),
		WritesPerHour: i(st.WritesPerHour), AlertsEnabled: &st.AlertsEnabled, AlertWarnPercent: i(st.AlertWarnPercent),
		AlertEmail: &st.AlertEmail, AlertWarning: &st.AlertWarning, AlertRepeatedEmail: &st.AlertRepeatedEmail,
		AlertCapacityEmail: &st.AlertCapacityEmail, UpdatedAt: &st.UpdatedAt}
	if st.GlobalCapacityPerDay != nil {
		out.GlobalCapacityPerDay = i(*st.GlobalCapacityPerDay)
	}
	return out
}

// getSettings answers GET /app/admin/mcp/settings.
func (s *Service) getSettings(w http.ResponseWriter, r *http.Request) error {
	var out Settings
	err := s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) error {
		st, err := q.GetMcpSettings(r.Context())
		if err != nil {
			return err
		}
		out = settingsOf(st)
		return withCapacity(r.Context(), q, &out)
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Settings{"settings": out})
}

func inRange(v *int, lo, hi int) bool { return v != nil && *v >= lo && *v <= hi }

// putSettings answers PUT /app/admin/mcp/settings (every field but the
// three alert switches, which keep their value when omitted;
// global_capacity_per_day may be null). Turning the switch off revokes
// nothing: every token is refused at use until it is on again. Audited
// mcp.kill_switch, mcp.limits_changed and mcp.alert_settings_changed, each
// with the old and new values, when they change.
func (s *Service) putSettings(w http.ResponseWriter, r *http.Request) error {
	in := Settings{}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.UpdatedAt, in.EffectiveCapacityPerDay = nil, nil
	if in.Enabled == nil || in.AlertsEnabled == nil || in.AlertEmail == nil ||
		!inRange(in.CallsPerMinute, 0, maxLimit) || !inRange(in.CallsPerDay, 0, maxLimit) || !inRange(in.WritesPerHour, 0, maxLimit) ||
		!inRange(in.AlertWarnPercent, 1, 100) || (in.GlobalCapacityPerDay != nil && !inRange(in.GlobalCapacityPerDay, 1, 100_000_000)) {
		return httpx.BadRequest("bad_settings", "every setting is required, limits between 0 and 1000000, the warning between 1 and 100%")
	}
	var out Settings
	err := s.adminTx(r, authz.Update, func(a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		before, err := q.GetMcpSettings(ctx)
		if err != nil {
			return err
		}
		keep := func(v *bool, cur bool) bool {
			if v == nil {
				return cur
			}
			return *v
		}
		var capacity *int32
		if in.GlobalCapacityPerDay != nil {
			c := int32(*in.GlobalCapacityPerDay)
			capacity = &c
		}
		after, err := q.UpdateMcpSettings(ctx, dbq.UpdateMcpSettingsParams{
			Enabled: *in.Enabled, CallsPerMinute: int32(*in.CallsPerMinute), CallsPerDay: int32(*in.CallsPerDay),
			WritesPerHour: int32(*in.WritesPerHour), AlertsEnabled: *in.AlertsEnabled, AlertWarnPercent: int32(*in.AlertWarnPercent),
			AlertEmail: *in.AlertEmail, GlobalCapacityPerDay: capacity, UpdatedBy: &a.AccountID,
			AlertWarning: keep(in.AlertWarning, before.AlertWarning), AlertRepeatedEmail: keep(in.AlertRepeatedEmail, before.AlertRepeatedEmail),
			AlertCapacityEmail: keep(in.AlertCapacityEmail, before.AlertCapacityEmail),
		})
		if err != nil {
			return err
		}
		if before.Enabled != after.Enabled {
			if err := writeAudit(ctx, q, &a.AccountID, "mcp.kill_switch", "", nil,
				map[string]any{"old": before.Enabled, "new": after.Enabled}); err != nil {
				return err
			}
		}
		oldL, newL := EffectiveLimits(before, nil), EffectiveLimits(after, nil)
		if oldL != newL {
			if err := writeAudit(ctx, q, &a.AccountID, "mcp.limits_changed", "", nil,
				map[string]any{"scope": "global", "old": oldL, "new": newL}); err != nil {
				return err
			}
		}
		oldA, newA := alertSettings(before), alertSettings(after)
		if !alertsEqual(oldA, newA) {
			if err := writeAudit(ctx, q, &a.AccountID, "mcp.alert_settings_changed", "", nil,
				map[string]any{"old": oldA, "new": newA}); err != nil {
				return err
			}
		}
		out = settingsOf(after)
		return withCapacity(ctx, q, &out)
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Settings{"settings": out})
}

func alertSettings(st dbq.McpSetting) map[string]any {
	return map[string]any{"enabled": st.AlertsEnabled, "warn_percent": st.AlertWarnPercent, "email": st.AlertEmail,
		"capacity_per_day": st.GlobalCapacityPerDay, "warning": st.AlertWarning, "repeated_email": st.AlertRepeatedEmail,
		"capacity_email": st.AlertCapacityEmail}
}

// withCapacity fills the read-only effective capacity.
func withCapacity(ctx context.Context, q *dbq.Queries, out *Settings) error {
	c, err := q.McpCapacity(ctx)
	if err != nil {
		return err
	}
	n := int(c)
	out.EffectiveCapacityPerDay = &n
	return nil
}

func alertsEqual(a, b map[string]any) bool {
	for k, v := range a {
		bv := b[k]
		if pa, ok := v.(*int32); ok {
			pb, _ := bv.(*int32)
			if (pa == nil) != (pb == nil) || (pa != nil && *pa != *pb) {
				return false
			}
			continue
		}
		if v != bv {
			return false
		}
	}
	return true
}

// LimitsView is GET /app/admin/professors/{id}/mcp-limits: the override
// (null fields inherit), the global defaults and the effective limits.
type LimitsView struct {
	Override  Override `json:"override"`
	Global    Limits   `json:"global"`
	Effective Limits   `json:"effective"`
	// Enabled is whether the professor's agents may connect (override, else on).
	Enabled bool `json:"enabled"`
}

// Override is the per-professor override; null means inherit.
type Override struct {
	Enabled        *bool      `json:"enabled"`
	CallsPerMinute *int       `json:"calls_per_minute"`
	CallsPerDay    *int       `json:"calls_per_day"`
	WritesPerHour  *int       `json:"writes_per_hour"`
	Note           *string    `json:"note"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
}

func overrideOf(o *dbq.McpLimitOverride) Override {
	if o == nil {
		return Override{}
	}
	i := func(v *int32) *int {
		if v == nil {
			return nil
		}
		x := int(*v)
		return &x
	}
	return Override{Enabled: o.Enabled, CallsPerMinute: i(o.CallsPerMinute), CallsPerDay: i(o.CallsPerDay),
		WritesPerHour: i(o.WritesPerHour), Note: o.Note, UpdatedAt: &o.UpdatedAt}
}

// LimitsViewOf is the limits view of a professor's override (nil: none).
func LimitsViewOf(st dbq.McpSetting, o *dbq.McpLimitOverride) LimitsView { return limitsView(st, o) }

func limitsView(st dbq.McpSetting, o *dbq.McpLimitOverride) LimitsView {
	v := LimitsView{Override: overrideOf(o), Global: EffectiveLimits(st, nil), Effective: EffectiveLimits(st, o), Enabled: true}
	if o != nil && o.Enabled != nil {
		v.Enabled = *o.Enabled
	}
	return v
}

// professorLimits loads the professor named by the path (404 for any other
// account) with their override (nil: none) and the settings.
func professorLimits(r *http.Request, q *dbq.Queries) (uuid.UUID, dbq.McpSetting, *dbq.McpLimitOverride, error) {
	ctx := r.Context()
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return id, dbq.McpSetting{}, nil, httpx.NotFound("not_found")
	}
	if _, err := q.GetProfessor(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return id, dbq.McpSetting{}, nil, httpx.NotFound("not_found")
	} else if err != nil {
		return id, dbq.McpSetting{}, nil, err
	}
	st, err := q.GetMcpSettings(ctx)
	if err != nil {
		return id, st, nil, err
	}
	o, err := q.GetMcpLimitOverride(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return id, st, nil, nil
	}
	return id, st, &o, err
}

// getLimits answers GET /app/admin/professors/{id}/mcp-limits.
func (s *Service) getLimits(w http.ResponseWriter, r *http.Request) error {
	var out LimitsView
	err := s.adminTx(r, authz.Read, func(_ auth.Actor, q *dbq.Queries) error {
		_, st, o, err := professorLimits(r, q)
		out = limitsView(st, o)
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]LimitsView{"limits": out})
}

// putLimits answers PUT /app/admin/professors/{id}/mcp-limits {enabled,
// calls_per_minute, calls_per_day, writes_per_hour, note}: null inherits.
// Audited mcp.limits_changed with the old and new overrides.
func (s *Service) putLimits(w http.ResponseWriter, r *http.Request) error {
	var in Override
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.UpdatedAt = nil
	for _, v := range []*int{in.CallsPerMinute, in.CallsPerDay, in.WritesPerHour} {
		if v != nil && !inRange(v, 0, maxLimit) {
			return httpx.BadRequest("bad_limits", "each limit is empty or between 0 and 1000000")
		}
	}
	if in.Note != nil {
		n := strings.TrimSpace(*in.Note)
		if len([]rune(n)) > 500 {
			return httpx.BadRequest("bad_note", "the note is 500 characters at most")
		}
		in.Note = &n
		if n == "" {
			in.Note = nil
		}
	}
	i32 := func(v *int) *int32 {
		if v == nil {
			return nil
		}
		x := int32(*v)
		return &x
	}
	var out LimitsView
	err := s.adminTx(r, authz.Update, func(a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		id, st, before, err := professorLimits(r, q)
		if err != nil {
			return err
		}
		o, err := q.UpsertMcpLimitOverride(ctx, dbq.UpsertMcpLimitOverrideParams{AccountID: id, Enabled: in.Enabled,
			CallsPerMinute: i32(in.CallsPerMinute), CallsPerDay: i32(in.CallsPerDay), WritesPerHour: i32(in.WritesPerHour),
			Note: in.Note, UpdatedBy: &a.AccountID})
		if err != nil {
			return err
		}
		if err := writeAudit(ctx, q, &a.AccountID, "mcp.limits_changed", "account", &id,
			map[string]any{"scope": "professor", "old": auditOverride(before), "new": auditOverride(&o)}); err != nil {
			return err
		}
		out = limitsView(st, &o)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]LimitsView{"limits": out})
}

// auditOverride is an override's values for the audit meta (numbers and
// flags; the note, typed by the admin, is left out).
func auditOverride(o *dbq.McpLimitOverride) map[string]any {
	if o == nil {
		return nil
	}
	return map[string]any{"enabled": o.Enabled, "calls_per_minute": o.CallsPerMinute, "calls_per_day": o.CallsPerDay,
		"writes_per_hour": o.WritesPerHour}
}

// deleteLimits answers DELETE /app/admin/professors/{id}/mcp-limits: the
// professor inherits every global value again.
func (s *Service) deleteLimits(w http.ResponseWriter, r *http.Request) error {
	var out LimitsView
	err := s.adminTx(r, authz.Update, func(a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		id, st, before, err := professorLimits(r, q)
		if err != nil {
			return err
		}
		if before != nil {
			if _, err := q.DeleteMcpLimitOverride(ctx, id); err != nil {
				return err
			}
			if err := writeAudit(ctx, q, &a.AccountID, "mcp.limits_changed", "account", &id,
				map[string]any{"scope": "professor", "old": auditOverride(before), "new": nil}); err != nil {
				return err
			}
		}
		out = limitsView(st, nil)
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]LimitsView{"limits": out})
}
