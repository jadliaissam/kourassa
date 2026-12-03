package overview

// The professor's classes summary (UX12-T03s, docs/specs/classes.md
// "Classes summary"): the Classes list's KPIs and each active class's card
// figures, for all of the owner's classes in the active org in one read of a
// fixed number of statements (no per-class query). The copies to grade follow
// the gradebook's cells (as the class overview's counts.to_grade).

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// SummaryMaxClasses bounds the active classes that get card figures (the
// newest first); the KPIs' class and student counts cover every class.
const SummaryMaxClasses = 200

// Summary is the answer of GET /app/classes/summary.
type Summary struct {
	ServerTime time.Time `json:"server_time"`
	// Week is the current week in the org's zone, Monday 00:00 to the next.
	Week      SummaryWeek       `json:"week"`
	KPIs      SummaryKPIs       `json:"kpis"`
	Semesters []SummarySemester `json:"semesters"`
	// Classes: the active classes' figures, newest first (archived classes
	// have none: the list shows them read-only).
	Classes []ClassSummary `json:"classes"`
	// Truncated: more active classes than Classes holds (over
	// SummaryMaxClasses); the KPIs' sums cover the listed ones only.
	Truncated bool `json:"truncated"`
}

// SummaryWeek bounds "cette semaine".
type SummaryWeek struct {
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// SummaryKPIs are the list's four cards and the filter counts.
type SummaryKPIs struct {
	ActiveClasses   int `json:"active_classes"`
	ArchivedClasses int `json:"archived_classes"`
	// Students: distinct active students of the active classes.
	Students int `json:"students"`
	// ToGrade: the active classes' copies to grade, summed.
	ToGrade int `json:"to_grade"`
	// SessionsWeek: the active classes' sessions this week (not cancelled);
	// SessionsRemaining: those open or planned and not ended yet.
	SessionsWeek      int `json:"sessions_week"`
	SessionsRemaining int `json:"sessions_remaining"`
}

// SummarySemester is a semester of the owner's classes.
type SummarySemester struct {
	ID        uuid.UUID `json:"id"`
	Label     string    `json:"label"`
	YearLabel string    `json:"year_label"`
	StartsOn  string    `json:"starts_on"`
	Active    int       `json:"active"`
	Archived  int       `json:"archived"`
}

// ClassSummary is one active class's card figures.
type ClassSummary struct {
	ID              uuid.UUID `json:"id"`
	Students        int       `json:"students"`
	PendingRequests int       `json:"pending_requests"`
	ToGrade         int       `json:"to_grade"`
	// Today: the latest session of the day (org zone) that has started;
	// Next: the class overview's next session. Either may be the other.
	Today *SummarySession `json:"today_session"`
	Next  *SummarySession `json:"next_session"`
}

// SummarySession is a session on a card.
type SummarySession struct {
	ID       uuid.UUID `json:"id"`
	Status   string    `json:"status"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Room     *string   `json:"room"`
}

// summary answers GET /app/classes/summary for the actor's classes in the
// active org (read-only transaction; an impersonation reads).
func (s *Service) summary(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return err
	}
	scope := a.Scope()
	scope.ReadOnly = true
	var out Summary
	err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		var err error
		out, err = s.loadSummary(r, dbq.New(tx), a)
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

func (s *Service) loadSummary(r *http.Request, q *dbq.Queries, a auth.Actor) (Summary, error) {
	ctx := r.Context()
	org, err := q.GetOrg(ctx, a.ActiveOrgID)
	if err != nil {
		return Summary{}, err
	}
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		loc = time.UTC
	}
	now := s.now().UTC()
	local := now.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	week := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)) // Monday
	out := Summary{ServerTime: now, Week: SummaryWeek{week.UTC(), week.AddDate(0, 0, 7).UTC()}, Semesters: []SummarySemester{}, Classes: []ClassSummary{}}

	tot, err := q.ClassesSummaryTotals(ctx, dbq.ClassesSummaryTotalsParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return Summary{}, err
	}
	out.KPIs.ActiveClasses, out.KPIs.ArchivedClasses, out.KPIs.Students = int(tot.ActiveClasses), int(tot.ArchivedClasses), int(tot.Students)

	sems, err := q.ClassesSummarySemesters(ctx, dbq.ClassesSummarySemestersParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return Summary{}, err
	}
	for _, x := range sems {
		out.Semesters = append(out.Semesters, SummarySemester{x.ID, x.Label, x.YearLabel, x.StartsOn.Format(time.DateOnly), int(x.Active), int(x.Archived)})
	}

	counts, err := q.ClassesSummaryCounts(ctx, dbq.ClassesSummaryCountsParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID,
		WeekStart: out.Week.StartsAt, WeekEnd: out.Week.EndsAt, Now: now})
	if err != nil {
		return Summary{}, err
	}
	index := make(map[uuid.UUID]int, len(counts))
	for i, c := range counts {
		index[c.ID] = i
		out.Classes = append(out.Classes, ClassSummary{ID: c.ID, Students: int(c.Students), PendingRequests: int(c.PendingRequests), ToGrade: int(c.ToGrade)})
		out.KPIs.ToGrade += int(c.ToGrade)
		out.KPIs.SessionsWeek += int(c.WeekSessions)
		out.KPIs.SessionsRemaining += int(c.WeekRemaining)
	}

	out.Truncated = out.KPIs.ActiveClasses > len(out.Classes)

	sessions, err := q.ClassesSummarySessions(ctx, dbq.ClassesSummarySessionsParams{OrgID: a.ActiveOrgID, OwnerID: a.AccountID, DayStart: day.UTC(), Now: now})
	if err != nil {
		return Summary{}, err
	}
	for _, x := range sessions {
		i, ok := index[x.ClassID]
		if !ok {
			continue // a class created between the two reads
		}
		v := &SummarySession{ID: x.ID, Status: x.Status, StartsAt: x.StartsAt.UTC(), EndsAt: x.EndsAt.UTC()}
		if x.Room != "" {
			room := x.Room
			v.Room = &room
		}
		if x.Part == "today" {
			out.Classes[i].Today = v
		} else {
			out.Classes[i].Next = v
		}
	}
	return out, nil
}
