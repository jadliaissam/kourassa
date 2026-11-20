package engagement

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// ChangedEvent is the stored event on the class's topic after a save that
// changed the settings (no payload): the class's screens refetch.
const ChangedEvent = "engagement.changed"

// Service serves a class's engagement settings, points, badges and
// leaderboard, and runs the badge sweep.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns the service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock sets the service's clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's routes (the class's owner, active org)
// and the student's.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/engagement", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/classes/{id}/engagement", authz.Professor, s.run(authz.Update, s.put))
	reg.Handle("GET /app/classes/{id}/engagement/points", authz.Professor, s.run(authz.Read, s.points))
	reg.Handle("GET /app/me/classes/{id}/engagement", authz.Student, s.run(authz.Read, s.mine))
	// Badges and the leaderboard (M11-T02a).
	reg.Handle("DELETE /app/classes/{id}/members/{memberId}/badges/{badge}", authz.Professor, s.run(authz.Delete, s.removeBadge))
	reg.Handle("GET /app/me/classes/{id}/leaderboard", authz.Student, s.leaderboard)
	reg.Handle("PUT /app/me/classes/{id}/engagement/leaderboard", authz.Student, s.setOptin)
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

func classID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// Settings are a class's engagement settings as the professor sees them.
type Settings struct {
	Enabled     bool       `json:"enabled"`
	Leaderboard bool       `json:"leaderboard"`
	Rules       Rules      `json:"rules"`
	UpdatedAt   *time.Time `json:"updated_at"`
}

// load reads the class's settings: the defaults (off, the preset) without a
// row.
func load(ctx context.Context, q *dbq.Queries, c dbq.Class) (Settings, error) {
	e, err := q.GetClassEngagement(ctx, dbq.GetClassEngagementParams{ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{Rules: Preset()}, nil
	} else if err != nil {
		return Settings{}, err
	}
	return Settings{Enabled: e.Enabled, Leaderboard: e.Leaderboard, Rules: StoredRules(e.Rules), UpdatedAt: &e.UpdatedAt}, nil
}

func settingsJSON(w http.ResponseWriter, st Settings) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"engagement": st, "preset": Preset(), "kinds": Kinds})
}

// get answers GET /app/classes/{id}/engagement: {engagement, preset, kinds}.
// The owner's class only (another's 404).
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	st, err := load(ctx, q, c)
	if err != nil {
		return err
	}
	return settingsJSON(w, st)
}

// boolField reads an optional boolean: absent is nil; null or anything but
// a boolean is 400 invalid_settings (null is never read as false).
func boolField(raw json.RawMessage, name string) (*bool, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var b bool
	if string(raw) == "null" || json.Unmarshal(raw, &b) != nil {
		return nil, httpx.BadRequest("invalid_settings", name+" is true or false")
	}
	return &b, nil
}

// put answers PUT /app/classes/{id}/engagement {enabled?, leaderboard?,
// rules?}: {engagement, preset, kinds}. Each is optional (an absent one is
// kept; a class without a row starts from off and the preset), one is
// required (400 invalid_settings); rules replace the whole set (ParseRules,
// 400 invalid_rules). The owner's class only (another's 404), refused on a
// read-only class (409 class_read_only) and under impersonation (403,
// authz). A save that changes nothing writes nothing; a change is audited
// engagement.updated with the changed values only, and sends
// engagement.changed on the class's topic.
func (s *Service) put(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	var in struct {
		Enabled     json.RawMessage `json:"enabled"`
		Leaderboard json.RawMessage `json:"leaderboard"`
		Rules       json.RawMessage `json:"rules"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	enabled, err := boolField(in.Enabled, "enabled")
	if err != nil {
		return err
	}
	board, err := boolField(in.Leaderboard, "leaderboard")
	if err != nil {
		return err
	}
	var rules Rules
	if len(in.Rules) > 0 {
		if rules, err = ParseRules(in.Rules); err != nil {
			return err
		}
	}
	if enabled == nil && board == nil && rules == nil {
		return httpx.BadRequest("invalid_settings", "enabled, leaderboard or rules is required")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	st, err := load(ctx, q, c)
	if err != nil {
		return err
	}
	changes := map[string]any{}
	if enabled != nil && *enabled != st.Enabled {
		st.Enabled = *enabled
		changes["enabled"] = st.Enabled
	}
	if board != nil && *board != st.Leaderboard {
		st.Leaderboard = *board
		changes["leaderboard"] = st.Leaderboard
	}
	if rules != nil && !maps.Equal(rules, st.Rules) {
		diff := map[string]int{}
		for _, k := range Kinds {
			if rules[k] != st.Rules[k] {
				diff[k] = rules[k]
			}
		}
		st.Rules = rules
		changes["rules"] = diff
	}
	if len(changes) == 0 {
		return settingsJSON(w, st)
	}
	raw, err := json.Marshal(st.Rules)
	if err != nil {
		return err
	}
	e, err := q.SaveClassEngagement(ctx, dbq.SaveClassEngagementParams{Enabled: st.Enabled, Leaderboard: st.Leaderboard, Rules: raw,
		UpdatedBy: a.AccountID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	st.UpdatedAt = &e.UpdatedAt
	if err := audit.Org(ctx, q, a, c.OrgID, "engagement.updated", "class", c.ID, changes); err != nil {
		return err
	}
	// Last in the transaction (realtime.Emit).
	if _, err := realtime.Emit(ctx, tx, classes.ClassTopic(c.ID), ChangedEvent, nil); err != nil {
		return err
	}
	return settingsJSON(w, st)
}

// memberCounts is one member's counts and leaderboard opt-in.
type memberCounts struct {
	ID     uuid.UUID
	Optin  bool
	Counts Counts
}

// countsQuery selects the members EngagementCounts reads: the class's active
// members, or one of them (member), or the leaderboard's (optinOnly).
type countsQuery struct {
	member    *uuid.UUID
	optinOnly bool
}

// counts runs the one statement (EngagementCounts) for the class, or for
// the members cq selects, in member id order.
func counts(ctx context.Context, q *dbq.Queries, classID, orgID uuid.UUID, cq countsQuery, passMark float64) ([]memberCounts, error) {
	var optin *bool
	if cq.optinOnly {
		optin = &cq.optinOnly
	}
	rows, err := q.EngagementCounts(ctx, dbq.EngagementCountsParams{ClassID: classID, OrgID: orgID, MemberID: cq.member, OptinOnly: optin, PassMark: passMark})
	if err != nil {
		return nil, err
	}
	out := make([]memberCounts, 0, len(rows))
	for _, x := range rows {
		out = append(out, memberCounts{ID: x.MemberID, Optin: x.LeaderboardOptin, Counts: Counts{
			AttendancePresent: int(x.AttendancePresent), AttendanceLate: int(x.AttendanceLate),
			QuizSubmitted: int(x.QuizSubmitted), QuizPass: int(x.QuizPass),
			LabOnTime: int(x.LabOnTime), AssignmentOnTime: int(x.AssignmentOnTime), MaterialDone: int(x.MaterialDone),
			ParticipationPlus: int(x.ParticipationPlus), ParticipationMinus: int(x.ParticipationMinus),
		}})
	}
	return out, nil
}

// LoadCounts is every active member's counts in the class (the class's pass
// mark from its grading config); the professor's route and the tests.
func LoadCounts(ctx context.Context, q *dbq.Queries, c dbq.Class) (map[uuid.UUID]Counts, error) {
	rows, err := counts(ctx, q, c.ID, c.OrgID, countsQuery{}, grading.ParseConfig(c.GradingConfig).PassMark)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Counts, len(rows))
	for _, x := range rows {
		out[x.ID] = x.Counts
	}
	return out, nil
}

// MemberPoints is one member's points, badges and leaderboard opt-in (the
// professor's view).
type MemberPoints struct {
	MemberID uuid.UUID `json:"member_id"`
	Points
	Badges           []Badge `json:"badges"`
	LeaderboardOptin bool    `json:"leaderboard_optin"`
}

// Badge is an earned badge: its catalogue key and when it was awarded.
type Badge struct {
	Badge    string    `json:"badge"`
	EarnedAt time.Time `json:"earned_at"`
}

// points answers GET /app/classes/{id}/engagement/points: {enabled, rules,
// members}, every active member's total and lines (by member id), whether
// the class has points on or off (the professor previews the rules). The
// owner's class only (another's 404).
func (s *Service) points(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	st, err := load(ctx, q, c)
	if err != nil {
		return err
	}
	rows, err := counts(ctx, q, c.ID, c.OrgID, countsQuery{}, grading.ParseConfig(c.GradingConfig).PassMark)
	if err != nil {
		return err
	}
	held, err := q.ClassBadges(ctx, dbq.ClassBadgesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	badges := map[uuid.UUID][]Badge{}
	for _, b := range held {
		badges[b.MemberID] = append(badges[b.MemberID], Badge{Badge: b.Badge, EarnedAt: b.EarnedAt})
	}
	out := make([]MemberPoints, 0, len(rows))
	for _, m := range rows {
		bs := badges[m.ID]
		if bs == nil {
			bs = []Badge{}
		}
		out = append(out, MemberPoints{MemberID: m.ID, Points: Score(st.Rules, m.Counts), Badges: bs, LeaderboardOptin: m.Optin})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"enabled": st.Enabled, "leaderboard": st.Leaderboard, "rules": st.Rules, "badge_kinds": Badges, "members": out})
}

// Mine is a student's own points in a class: off, or on with the total and
// the lines of the events the professor gives points for (an event worth 0
// is left out, so a −1 mark never shows under the default rules).
type Mine struct {
	Enabled bool `json:"enabled"`
	Total   *int `json:"total,omitempty"`
	// A pointer, so that points on with every rule at 0 sends `[]` and points off sends nothing.
	Breakdown *[]Line `json:"breakdown,omitempty"`
	// The student's own badges, earliest first (M11-T02a); absent when off.
	Badges *[]Badge `json:"badges,omitempty"`
}

// mine answers GET /app/me/classes/{id}/engagement: {engagement}, the
// student's own points (never another member's). 404 when the student is
// not an active member of the class; {enabled: false} and nothing else when
// the class has points off.
func (s *Service) mine(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	me, err := q.MyEngagementMembership(ctx, dbq.MyEngagementMembershipParams{ClassID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	out := Mine{}
	if me.Enabled != nil && *me.Enabled {
		rows, err := counts(ctx, q, id, a.ActiveOrgID, countsQuery{member: &me.MemberID}, grading.ParseConfig(me.GradingConfig).PassMark)
		if err != nil {
			return err
		}
		var c Counts
		if len(rows) == 1 {
			c = rows[0].Counts
		}
		p := Score(StoredRules(me.Rules), c)
		lines := []Line{}
		for _, l := range p.Breakdown {
			if l.Each > 0 {
				lines = append(lines, l)
			}
		}
		held, err := q.MemberBadges(ctx, dbq.MemberBadgesParams{MemberID: me.MemberID, ClassID: id, OrgID: a.ActiveOrgID})
		if err != nil {
			return err
		}
		badges := make([]Badge, 0, len(held))
		for _, b := range held {
			badges = append(badges, Badge{Badge: b.Badge, EarnedAt: b.EarnedAt})
		}
		out.Enabled, out.Total, out.Breakdown, out.Badges = true, &p.Total, &lines, &badges
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Mine{"engagement": out})
}
