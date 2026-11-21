package risk

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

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
)

// MaxNote is the longest snooze note, in characters.
const MaxNote = 500

// Service serves a class's risk rules, flags and snoozes, to the class's
// owner only.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns the service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock sets the service's clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's routes (the class's owner, active org).
// No student route: a student never sees the rules' output.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/risk-rules", authz.Professor, s.run(authz.Read, s.getRules))
	reg.Handle("PUT /app/classes/{id}/risk-rules", authz.Professor, s.run(authz.Update, s.putRules))
	reg.Handle("GET /app/classes/{id}/risk", authz.Professor, s.run(authz.Read, s.flags))
	reg.Handle("PUT /app/classes/{id}/members/{memberId}/risk/{rule}/snooze", authz.Professor, s.run(authz.Update, s.snooze))
	reg.Handle("DELETE /app/classes/{id}/members/{memberId}/risk/{rule}/snooze", authz.Professor, s.run(authz.Delete, s.unsnooze))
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

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// Settings are a class's risk settings as the professor sees them.
type Settings struct {
	Enabled   bool       `json:"enabled"`
	Rules     Rules      `json:"rules"`
	UpdatedAt *time.Time `json:"updated_at"`
}

// load reads the class's settings: the defaults (on, the default rules)
// without a row (plan decision 7).
func load(ctx context.Context, q *dbq.Queries, c dbq.Class) (Settings, error) {
	x, err := q.GetClassRisk(ctx, dbq.GetClassRiskParams{ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{Enabled: true, Rules: Defaults()}, nil
	} else if err != nil {
		return Settings{}, err
	}
	return Settings{Enabled: x.Enabled, Rules: StoredRules(x.Rules), UpdatedAt: &x.UpdatedAt}, nil
}

func settingsJSON(w http.ResponseWriter, st Settings) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"risk": st, "defaults": Defaults(), "kinds": Kinds})
}

// getRules answers GET /app/classes/{id}/risk-rules: {risk, defaults,
// kinds}. The owner's class only (another's 404).
func (s *Service) getRules(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathID(r, "id")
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

// ruleOf is one rule of a set, for the audit's diff.
func ruleOf(r Rules, k string) any {
	switch k {
	case RuleAbsences:
		return r.Absences
	case RuleDeadlines:
		return r.Deadlines
	case RuleGrades:
		return r.Grades
	}
	return r.Silence
}

// putRules answers PUT /app/classes/{id}/risk-rules {enabled?, rules?}:
// {risk, defaults, kinds}. Each is optional (an absent one is kept), one is
// required (400 invalid_settings); rules replace the whole set (ParseRules,
// 400 invalid_rules). The owner's class only, refused on a read-only class
// (409 class_read_only) and under impersonation (403, authz). A save that
// changes nothing writes nothing; a change is audited risk.rules_updated
// with the changed values only. No realtime event: the class's topic
// reaches its students.
func (s *Service) putRules(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Enabled json.RawMessage `json:"enabled"`
		Rules   json.RawMessage `json:"rules"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var enabled *bool
	if len(in.Enabled) > 0 {
		var b bool
		if string(in.Enabled) == "null" || json.Unmarshal(in.Enabled, &b) != nil {
			return httpx.BadRequest("invalid_settings", "enabled is true or false")
		}
		enabled = &b
	}
	var rules *Rules
	if len(in.Rules) > 0 {
		x, err := ParseRules(in.Rules)
		if err != nil {
			return err
		}
		rules = &x
	}
	if enabled == nil && rules == nil {
		return httpx.BadRequest("invalid_settings", "enabled or rules is required")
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
	if rules != nil && *rules != st.Rules {
		diff := map[string]any{}
		for _, k := range Kinds {
			if ruleOf(*rules, k) != ruleOf(st.Rules, k) {
				diff[k] = ruleOf(*rules, k)
			}
		}
		st.Rules = *rules
		changes["rules"] = diff
	}
	if len(changes) == 0 {
		return settingsJSON(w, st)
	}
	raw, err := json.Marshal(st.Rules)
	if err != nil {
		return err
	}
	x, err := q.SaveClassRisk(ctx, dbq.SaveClassRiskParams{Enabled: st.Enabled, Rules: raw, UpdatedBy: a.AccountID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	st.UpdatedAt = &x.UpdatedAt
	if err := audit.Org(ctx, q, a, c.OrgID, "risk.rules_updated", "class", c.ID, changes); err != nil {
		return err
	}
	return settingsJSON(w, st)
}

// LoadFacts reads the rows the rules read for the class at now, in a fixed
// number of queries (the gradebook's, then seven), in the caller's scope (the
// class's owner).
func LoadFacts(ctx context.Context, q *dbq.Queries, c dbq.Class, now time.Time) (Facts, error) {
	book, err := grading.LoadBook(ctx, q, c, now)
	if err != nil {
		return Facts{}, err
	}
	return LoadFactsWithBook(ctx, q, c, now, book)
}

// LoadSettings reads the class's risk settings: the defaults (on, the
// default rules) without a row.
func LoadSettings(ctx context.Context, q *dbq.Queries, c dbq.Class) (Settings, error) {
	return load(ctx, q, c)
}

// LoadFactsWithBook is LoadFacts for a caller that has loaded the gradebook
// already (the students list reads its averages from the same book): the
// seven queries without a second set of the gradebook's.
func LoadFactsWithBook(ctx context.Context, q *dbq.Queries, c dbq.Class, now time.Time, book grading.Book) (Facts, error) {
	cid, oid := c.ID, c.OrgID
	members, err := q.RiskMembers(ctx, dbq.RiskMembersParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return Facts{}, err
	}
	att, err := q.RiskAttendance(ctx, dbq.RiskAttendanceParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return Facts{}, err
	}
	works, err := q.RiskWorks(ctx, dbq.RiskWorksParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return Facts{}, err
	}
	exts, err := q.RiskExtensions(ctx, dbq.RiskExtensionsParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return Facts{}, err
	}
	saves, err := q.RiskSaves(ctx, dbq.RiskSavesParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return Facts{}, err
	}
	activity, err := q.RiskActivity(ctx, dbq.RiskActivityParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return Facts{}, err
	}
	snoozes, err := q.ClassRiskSnoozes(ctx, dbq.ClassRiskSnoozesParams{ClassID: cid, OrgID: oid, Now: now})
	if err != nil {
		return Facts{}, err
	}
	f := Facts{
		Attendance:   map[uuid.UUID][]Attendance{},
		Saved:        map[uuid.UUID]map[uuid.UUID]bool{},
		Until:        map[uuid.UUID]map[uuid.UUID]time.Time{},
		Grades:       Series(book),
		PassMark:     grading.ParseConfig(c.GradingConfig).PassMark,
		LastActivity: make(map[uuid.UUID]time.Time, len(activity)),
	}
	for _, m := range members {
		f.Members = append(f.Members, Member{ID: m.ID, Joined: m.JoinedAt, Active: true})
	}
	for _, x := range att {
		f.Attendance[x.MemberID] = append(f.Attendance[x.MemberID], Attendance{SessionID: x.SessionID, At: x.At, Status: x.Status})
	}
	for _, x := range works {
		f.Works = append(f.Works, Work{ID: x.WorkID, Lab: x.Lab, Title: x.Title, Due: x.Due})
	}
	for _, x := range exts {
		if f.Until[x.MemberID] == nil {
			f.Until[x.MemberID] = map[uuid.UUID]time.Time{}
		}
		f.Until[x.MemberID][x.WorkID] = x.Until
	}
	for _, x := range saves {
		if f.Saved[x.MemberID] == nil {
			f.Saved[x.MemberID] = map[uuid.UUID]bool{}
		}
		f.Saved[x.MemberID][x.WorkID] = true
	}
	for _, x := range activity {
		f.LastActivity[x.MemberID] = x.LastAt
	}
	for _, x := range snoozes {
		f.Snoozes = append(f.Snoozes, Snooze{MemberID: x.MemberID, Rule: x.Rule, Until: x.Until, Note: x.Note})
	}
	return f, nil
}

// flags answers GET /app/classes/{id}/risk: {enabled, rules, server_time,
// members}. Off: members []. On: the members with a visible flag or a live
// snooze, by member id. The owner's class only (another's 404).
func (s *Service) flags(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := pathID(r, "id")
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
	now := s.now()
	members := []MemberFlags{}
	if st.Enabled {
		f, err := LoadFacts(ctx, q, c, now)
		if err != nil {
			return err
		}
		members = Evaluate(st.Rules, f, now)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"enabled": st.Enabled, "rules": st.Rules, "server_time": now.UTC(), "members": members})
}

// snoozeTarget reads the path of a snooze route: the class (locked as the
// owner's: another's 404, read-only 409), the member and the rule (unknown
// or malformed: 404).
func snoozeTarget(r *http.Request, q *dbq.Queries, a auth.Actor) (dbq.Class, uuid.UUID, string, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, uuid.Nil, "", err
	}
	member, err := pathID(r, "memberId")
	if err != nil {
		return dbq.Class{}, uuid.Nil, "", err
	}
	rule := r.PathValue("rule")
	if !IsRule(rule) {
		return dbq.Class{}, uuid.Nil, "", httpx.NotFound("not_found")
	}
	c, err := classes.Locked(r.Context(), q, a, id)
	return c, member, rule, err
}

// snooze answers PUT /app/classes/{id}/members/{memberId}/risk/{rule}/snooze
// {note?}: {snooze}, until now + SnoozeFor, replacing a previous snooze of
// that member and rule. A note is trimmed, 1–MaxNote characters (empty:
// none; else 400 invalid_note). A member who is not an active member of the
// class: 404. Audited risk.snoozed without the note's text.
func (s *Service) snooze(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Note json.RawMessage `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var note *string
	if len(in.Note) > 0 && string(in.Note) != "null" {
		var v string
		if json.Unmarshal(in.Note, &v) != nil {
			return httpx.BadRequest("invalid_note", "note is a text of at most 500 characters")
		}
		v = strings.TrimSpace(v)
		if utf8.RuneCountInString(v) > MaxNote {
			return httpx.BadRequest("invalid_note", "note is a text of at most 500 characters")
		}
		if v != "" {
			note = &v
		}
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, member, rule, err := snoozeTarget(r, q, a)
	if err != nil {
		return err
	}
	until := s.now().Add(SnoozeFor).UTC().Truncate(time.Microsecond)
	x, err := q.SaveRiskSnooze(ctx, dbq.SaveRiskSnoozeParams{Rule: rule, Until: until, Note: note, SnoozedBy: a.AccountID,
		MemberID: member, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "risk.snoozed", "class", c.ID, map[string]any{"member": member, "rule": rule,
		"until": x.Until.UTC().Format(time.RFC3339), "note": note != nil}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Snooze{"snooze": {Rule: x.Rule, Until: x.Until, Note: x.Note}})
}

// unsnooze answers DELETE …/members/{memberId}/risk/{rule}/snooze: 204; a
// snooze not held or expired 404. Audited risk.unsnoozed.
func (s *Service) unsnooze(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, member, rule, err := snoozeTarget(r, q, a)
	if err != nil {
		return err
	}
	n, err := q.DeleteRiskSnooze(ctx, dbq.DeleteRiskSnoozeParams{MemberID: member, ClassID: c.ID, OrgID: c.OrgID, Rule: rule, Now: s.now()})
	if err != nil {
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "risk.unsnoozed", "class", c.ID, map[string]any{"member": member, "rule": rule}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
