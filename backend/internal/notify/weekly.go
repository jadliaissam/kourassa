package notify

// The weekly summary email (UX12-T07s, docs/plans/UX.md decision 14): a
// professor who turned the weekly_summary category on gets, on Monday from
// 07:00 in each org's zone, one email per org with the copies to grade (the
// gradebook's rule, as the classes summary), the week's sessions and the
// week's deadlines. Never a grade, a student's name or a student's data.
// Spec: docs/specs/notifications.md "Weekly summary".

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

const (
	// WeeklyEvery is the sweeper's interval: a summary leaves at most this
	// long after Monday 07:00 (later after downtime, until Monday ends in the
	// org's zone; a Monday missed entirely is not caught up).
	WeeklyEvery = 5 * time.Minute
	// TemplateWeekly is the email's template.
	TemplateWeekly = "weekly_summary"
	// weeklyBatch is one read of the due pairs (the definer's bound).
	weeklyBatch = 500
	// weeklyMaxRows bounds each list of the email (sessions, deadlines,
	// classes to grade); the rest is counted in "more".
	weeklyMaxRows = 20
)

// SendWeeklySummaries is the sweeper task weekly_summary.send: each due
// (org, professor) pair in a transaction of its own (the professor's scope
// in the org), so one failure never stops the others; the failed pair is
// tried again on the next run.
func (s *Service) SendWeeklySummaries(ctx context.Context) error {
	now := s.now().UTC()
	var afterOrg, afterAccount *uuid.UUID
	var first error
	sent := 0
	for {
		var batch []dbq.WeeklySummaryDueRow
		if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
			batch, err = dbq.New(tx).WeeklySummaryDue(ctx, dbq.WeeklySummaryDueParams{Now: now, AfterOrg: afterOrg, AfterAccount: afterAccount, Lim: weeklyBatch})
			return err
		}); err != nil {
			return err
		}
		for _, d := range batch {
			ok, err := s.sendWeekly(ctx, d, now)
			if err != nil {
				slog.ErrorContext(ctx, "notify: weekly summary failed", "org", d.OrgID, "account", d.AccountID, "err", err)
				if first == nil {
					first = err
				}
				continue
			}
			if ok {
				sent++
			}
		}
		if len(batch) < weeklyBatch {
			break
		}
		last := batch[len(batch)-1]
		afterOrg, afterAccount = &last.OrgID, &last.AccountID
	}
	if sent > 0 {
		slog.InfoContext(ctx, "notify: weekly summaries queued", "count", sent)
	}
	return first
}

// sendWeekly claims the pair's week and queues its email in one
// transaction: false when another run claimed it first, the professor
// turned the switch off meanwhile or has no active class in the org (the
// week is claimed then, nothing is sent).
func (s *Service) sendWeekly(ctx context.Context, d dbq.WeeklySummaryDueRow, now time.Time) (sent bool, err error) {
	week := time.Date(d.WeekStart.Year(), d.WeekStart.Month(), d.WeekStart.Day(), 0, 0, 0, 0, time.UTC)
	scope := db.Scope{OrgID: d.OrgID, AccountID: d.AccountID, Role: db.RoleProfessor}
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.ClaimWeeklySummary(ctx, dbq.ClaimWeeklySummaryParams{OrgID: d.OrgID, AccountID: d.AccountID, WeekStart: week}); errors.Is(err, pgx.ErrNoRows) {
			return nil // this week is already sent
		} else if err != nil {
			return err
		}
		if want, err := Wants(ctx, q, d.AccountID, CatWeeklySummary); err != nil || !want {
			return err
		}
		acc, err := q.GetAccount(ctx, d.AccountID)
		if err != nil {
			return err
		}
		org, err := q.GetOrg(ctx, d.OrgID)
		if err != nil {
			return err
		}
		if acc.Status != "active" || acc.Kind != db.RoleProfessor || org.ArchivedAt != nil {
			return nil
		}
		data, ok, err := weeklyData(ctx, q, org, d.AccountID, week, now)
		if err != nil || !ok {
			return err
		}
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: TemplateWeekly, To: acc.Email, Locale: acc.Locale, Data: data}); err != nil {
			return err
		}
		sent = true
		return nil
	})
	return sent && err == nil, err
}

// weeklyRow is one line of a list in the email; the template words it in
// the recipient's language.
type weeklyRow map[string]string

// weeklyData is the email's data: the org, the week's Monday, the copies to
// grade (in all and per class with some), the week's sessions (planned or
// open) and deadlines (assignments due, quizzes and labs closing). Titles
// only (cut to MaxLabel runes); times in the org's zone. false: the
// professor has no active class in the org.
func weeklyData(ctx context.Context, q *dbq.Queries, org dbq.Org, account uuid.UUID, week, now time.Time) (map[string]string, bool, error) {
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		loc = time.UTC
	}
	from := time.Date(week.Year(), week.Month(), week.Day(), 0, 0, 0, 0, loc)
	to := from.AddDate(0, 0, 7)
	classes, err := q.WeeklySummaryClasses(ctx, dbq.WeeklySummaryClassesParams{OrgID: org.ID, OwnerID: account})
	if err != nil || len(classes) == 0 {
		return nil, false, err
	}
	titles := make(map[uuid.UUID]string, len(classes))
	for _, c := range classes {
		titles[c.ID] = Label(c.Title)
	}
	counts, err := q.ClassesSummaryCounts(ctx, dbq.ClassesSummaryCountsParams{OrgID: org.ID, OwnerID: account, WeekStart: from.UTC(), WeekEnd: to.UTC(), Now: now})
	if err != nil {
		return nil, false, err
	}
	toGrade, sessionsCount := 0, 0 // sessionsCount is set from the listed rows below
	var grading []weeklyRow
	for _, c := range counts {
		toGrade += int(c.ToGrade)
		if c.ToGrade > 0 {
			grading = append(grading, weeklyRow{"class": titles[c.ID], "count": strconv.Itoa(int(c.ToGrade))})
		}
	}

	at := func(t time.Time) weeklyRow {
		l := t.In(loc)
		return weeklyRow{"day": strconv.Itoa((int(l.Weekday())+6)%7 + 1), "date": l.Format("02/01"), "time": l.Format("15:04")}
	}
	sessions, err := q.ProfessorCalendarSessions(ctx, dbq.ProfessorCalendarSessionsParams{OrgID: org.ID, AccountID: account, FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, false, err
	}
	var sessionRows []weeklyRow
	for _, x := range sessions {
		if x.StartsAt.Before(from) {
			continue // open since last week
		}
		r := at(x.StartsAt)
		r["class"] = Label(x.ClassTitle)
		sessionRows = append(sessionRows, r)
	}
	sessionsCount = len(sessionRows) // the count matches the listed rows

	type deadline struct {
		at          time.Time
		kind, title string
		class       string
	}
	var ds []deadline
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	assignments, err := q.ProfessorCalendarAssignments(ctx, dbq.ProfessorCalendarAssignmentsParams{OrgID: org.ID, AccountID: account, FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, false, err
	}
	for _, x := range assignments {
		ds = append(ds, deadline{x.DueAt, "assignment", x.Title, x.ClassTitle})
	}
	quizzes, err := q.ProfessorCalendarQuizzes(ctx, dbq.ProfessorCalendarQuizzesParams{OrgID: org.ID, AccountID: account, FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, false, err
	}
	for _, x := range quizzes {
		if in(x.EndsAt) {
			ds = append(ds, deadline{x.EndsAt, "quiz", x.Title, x.ClassTitle})
		}
	}
	labs, err := q.ProfessorCalendarLabs(ctx, dbq.ProfessorCalendarLabsParams{OrgID: org.ID, AccountID: account, FromAt: from.UTC(), ToAt: to.UTC()})
	if err != nil {
		return nil, false, err
	}
	for _, x := range labs {
		// The calendar's close (calendar.labClose): its due date, or its
		// close when closed earlier by hand.
		closeAt := x.ClosesAt
		if x.State == "closed" && x.ClosedAt != nil && (closeAt == nil || x.ClosedAt.Before(*closeAt)) {
			closeAt = x.ClosedAt
		}
		if closeAt != nil && in(*closeAt) {
			ds = append(ds, deadline{*closeAt, "lab", x.Title, x.ClassTitle})
		}
	}
	slices.SortStableFunc(ds, func(a, b deadline) int { return a.at.Compare(b.at) })
	var deadlineRows []weeklyRow
	for _, x := range ds {
		r := at(x.at)
		r["kind"], r["title"], r["class"] = x.kind, Label(x.title), Label(x.class)
		deadlineRows = append(deadlineRows, r)
	}

	data := map[string]string{
		"org":            Label(org.Name),
		"week":           from.Format("02/01/2006"),
		"to_grade":       strconv.Itoa(toGrade),
		"sessions_count": strconv.Itoa(sessionsCount),
		"url":            siteURL() + "/workspace/" + org.ID.String(),
		"prefs_url":      siteURL() + "/account",
	}
	for key, rows := range map[string][]weeklyRow{"grading": grading, "sessions": sessionRows, "deadlines": deadlineRows} {
		if len(rows) > weeklyMaxRows {
			data["more_"+key] = strconv.Itoa(len(rows) - weeklyMaxRows)
			rows = rows[:weeklyMaxRows]
		}
		if len(rows) > 0 {
			b, err := json.Marshal(rows)
			if err != nil {
				return nil, false, err
			}
			data[key] = string(b)
		}
	}
	return data, true, nil
}
