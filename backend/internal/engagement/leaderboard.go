package engagement

// The leaderboard and the professor's badge removal (M11-T02a). Spec:
// docs/specs/engagement.md ("Badges", "Leaderboard").

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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

// TopN is the length of the leaderboard's list.
const TopN = 10

// Row is one line of the leaderboard: a rank (ties share it), a display
// name, points, and whether it is the reader's own line. Never a member id.
type Row struct {
	Rank   int    `json:"rank"`
	Name   string `json:"name"`
	Points int    `json:"points"`
	Me     bool   `json:"me"`
}

// Board is a student's leaderboard: off ({enabled: false} and nothing
// else), on and not opted in (their own points only), or opted in (their
// points and rank among the opted-in members, and the top TopN of them).
type Board struct {
	Enabled bool  `json:"enabled"`
	OptedIn *bool `json:"opted_in,omitempty"`
	Points  *int  `json:"points,omitempty"`
	Rank    *int  `json:"rank,omitempty"`
	Top     []Row `json:"top,omitempty"`
}

// Entry is an opted-in member's points for Rank.
type Entry struct {
	ID     uuid.UUID
	Name   string
	Points int
}

// Rank orders entries by points (most first), then name, then id, and
// gives each a competition rank: one more than the number of entries with
// more points, so ties share a rank and the next rank skips (1, 1, 3).
func Rank(entries []Entry) ([]Entry, []int) {
	out := slices.Clone(entries)
	slices.SortFunc(out, func(a, b Entry) int {
		if c := cmp.Compare(b.Points, a.Points); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Name, b.Name); c != 0 {
			return c
		}
		return compareID(a.ID, b.ID)
	})
	ranks := make([]int, len(out))
	for i := range out {
		if i > 0 && out[i].Points == out[i-1].Points {
			ranks[i] = ranks[i-1]
		} else {
			ranks[i] = i + 1
		}
	}
	return out, ranks
}

// authorized checks the actor as run does, for the handlers that open their
// own transactions.
func authorized(r *http.Request, act authz.Action) (auth.Actor, error) {
	a, _ := auth.ActorFrom(r.Context())
	return a, authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act)
}

// leaderboard answers GET /app/me/classes/{id}/leaderboard: {leaderboard}.
// 404 when the student is not an active member of the class.
func (s *Service) leaderboard(w http.ResponseWriter, r *http.Request) error {
	a, err := authorized(r, authz.Read)
	if err != nil {
		return err
	}
	id, err := classID(r)
	if err != nil {
		return err
	}
	b, err := s.board(r.Context(), a, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Board{"leaderboard": b})
}

// board builds the student's leaderboard. The student's own membership,
// the switches and (not opted in) their own points are read in their scope.
// The opted-in members' points need classmates' records a student's scope
// cannot read (item progress is the member's own): they are read in the
// org's scope without an account, read-only, as the sweep reads, filtered
// to the opted-in active members of active accounts; only names, points and
// ranks leave this function.
func (s *Service) board(ctx context.Context, a auth.Actor, class uuid.UUID) (Board, error) {
	var (
		me   dbq.MyLeaderboardMembershipRow
		own  Counts
		rule Rules
	)
	if err := db.InTx(ctx, s.pool, readScope(a), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		me, err = q.MyLeaderboardMembership(ctx, dbq.MyLeaderboardMembershipParams{ClassID: class, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil || !boardOn(me) || me.LeaderboardOptin {
			return err
		}
		rows, err := counts(ctx, q, class, a.ActiveOrgID, countsQuery{member: &me.MemberID}, grading.ParseConfig(me.GradingConfig).PassMark)
		if err == nil && len(rows) == 1 {
			own = rows[0].Counts
		}
		return err
	}); err != nil {
		return Board{}, err
	}
	if !boardOn(me) {
		return Board{}, nil
	}
	rule = StoredRules(me.Rules)
	no, yes := false, true
	if !me.LeaderboardOptin {
		p := Score(rule, own).Total
		return Board{Enabled: true, OptedIn: &no, Points: &p}, nil
	}
	var entries []Entry
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rows, err := counts(ctx, q, class, a.ActiveOrgID, countsQuery{optinOnly: true}, grading.ParseConfig(me.GradingConfig).PassMark)
		if err != nil {
			return err
		}
		names, err := q.LeaderboardNames(ctx, dbq.LeaderboardNamesParams{ClassID: class, OrgID: a.ActiveOrgID})
		if err != nil {
			return err
		}
		name := make(map[uuid.UUID]string, len(names))
		for _, n := range names {
			name[n.MemberID] = n.DisplayName
		}
		for _, x := range rows {
			if n, ok := name[x.ID]; ok && x.Optin {
				entries = append(entries, Entry{ID: x.ID, Name: n, Points: Score(rule, x.Counts).Total})
			}
		}
		return nil
	}); err != nil {
		return Board{}, err
	}
	sorted, ranks := Rank(entries)
	b := Board{Enabled: true, OptedIn: &yes, Top: []Row{}}
	for i, e := range sorted {
		if e.ID == me.MemberID {
			p, rk := e.Points, ranks[i]
			b.Points, b.Rank = &p, &rk
		}
		if i < TopN {
			b.Top = append(b.Top, Row{Rank: ranks[i], Name: e.Name, Points: e.Points, Me: e.ID == me.MemberID})
		}
	}
	if b.Rank == nil {
		// Not on the list any more (opted out or left meanwhile): their own
		// points only, as a student who did not opt in.
		var p int
		if err := db.InTx(ctx, s.pool, readScope(a), func(tx pgx.Tx) error {
			rows, err := counts(ctx, dbq.New(tx), class, a.ActiveOrgID, countsQuery{member: &me.MemberID}, grading.ParseConfig(me.GradingConfig).PassMark)
			if err == nil && len(rows) == 1 {
				p = Score(rule, rows[0].Counts).Total
			}
			return err
		}); err != nil {
			return Board{}, err
		}
		return Board{Enabled: true, OptedIn: &no, Points: &p}, nil
	}
	return b, nil
}

// readScope is the actor's scope, read-only.
func readScope(a auth.Actor) db.Scope {
	sc := a.Scope()
	sc.ReadOnly = true
	return sc
}

// boardOn reports whether the class shows a leaderboard: engagement on and
// the leaderboard switch on.
func boardOn(me dbq.MyLeaderboardMembershipRow) bool {
	return me.Enabled != nil && *me.Enabled && me.Leaderboard != nil && *me.Leaderboard
}

// setOptin answers PUT /app/me/classes/{id}/engagement/leaderboard {optin}:
// {leaderboard}, the student's board after the change. 404 when not an
// active member; optin missing, null or not a boolean 400 invalid_optin.
// Joining (true) needs engagement and the leaderboard on (409
// leaderboard_off) and a class accepting changes (409 class_read_only);
// leaving (false) is always accepted. The same value again writes nothing;
// a change is audited engagement.leaderboard_optin. Refused under
// impersonation (403, authz).
func (s *Service) setOptin(w http.ResponseWriter, r *http.Request) error {
	a, err := authorized(r, authz.Update)
	if err != nil {
		return err
	}
	id, err := classID(r)
	if err != nil {
		return err
	}
	var in struct {
		Optin json.RawMessage `json:"optin"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var optin bool
	if len(in.Optin) == 0 || string(in.Optin) == "null" || json.Unmarshal(in.Optin, &optin) != nil {
		return httpx.BadRequest("invalid_optin", "optin is true or false")
	}
	ctx := r.Context()
	if err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		me, err := q.MyLeaderboardMembership(ctx, dbq.MyLeaderboardMembershipParams{ClassID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if optin {
			if !boardOn(me) {
				return httpx.Conflict("leaderboard_off", "this class has no leaderboard")
			}
			if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: me.ClassArchivedAt}, dbq.Org{ArchivedAt: me.OrgArchivedAt}, me.OwnerStatus); reason != "" {
				return classes.ErrReadOnly(reason)
			}
		}
		if me.LeaderboardOptin == optin {
			return nil
		}
		n, err := q.SetLeaderboardOptin(ctx, dbq.SetLeaderboardOptinParams{Optin: optin, MemberID: me.MemberID, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		if n != 1 {
			return httpx.NotFound("not_found")
		}
		return audit.Org(ctx, q, a, a.ActiveOrgID, "engagement.leaderboard_optin", "class", id, map[string]any{"member": me.MemberID, "optin": optin})
	}); err != nil {
		return err
	}
	b, err := s.board(ctx, a, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Board{"leaderboard": b})
}

// removeBadge answers DELETE /app/classes/{id}/members/{memberId}/badges/{badge}:
// 204. The class's owner, on a class accepting changes (409
// class_read_only), not under impersonation (403, authz). An unknown badge,
// another class's member or a badge the member does not hold: 404. Audited
// badge.removed; the student is told by badge.removed on their user topic
// (no bell). The next sweep awards it again if its condition still holds.
func (s *Service) removeBadge(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	member, err := uuid.Parse(r.PathValue("memberId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	badge := r.PathValue("badge")
	if !IsBadge(badge) {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	d, err := q.DeleteMemberBadge(ctx, dbq.DeleteMemberBadgeParams{MemberID: member, ClassID: c.ID, OrgID: c.OrgID, Badge: badge})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "badge.removed", "class", c.ID, map[string]any{"member": member, "badge": badge,
		"earned_at": d.EarnedAt.UTC().Format("2006-01-02T15:04:05Z07:00")}); err != nil {
		return err
	}
	// Last in the transaction (realtime.Emit).
	if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(d.AccountID), RemovedEvent, BadgeNotice{ClassID: c.ID, Badge: badge}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
