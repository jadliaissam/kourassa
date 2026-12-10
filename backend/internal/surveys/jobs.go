package surveys

// The timed steps (SV-T02s), run by the sweeper: the scheduled opening's
// notice to the students, the reminder reminder_hours before the closing
// date, and the closing job (an open survey whose closes_at passed is
// closed and its professor told with the response count). Each step is
// marked on the survey row under its lock (open_notified_at, reminded_at,
// status closed), so a run that overlaps or repeats does nothing twice.
// A global survey has only the closing job: its owner is told, with no
// class and scope global (SG-T02s).
// Spec: docs/specs/surveys.md (§6 Notifications).

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// DueEvery is the sweeper's period for the timed steps.
	DueEvery = time.Minute
	dueBatch = 200
)

// RunDue is the sweeper's task: every due step (app_due_surveys), each in
// its own transaction in the survey's org. It returns the first error
// after trying every one.
func (s *Service) RunDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueSurveysRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueSurveys(ctx, dbq.DueSurveysParams{Now: now, Lim: dueBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			return step(ctx, dbq.New(tx), d, now)
		})
		if err != nil {
			slog.ErrorContext(ctx, "surveys: a timed step failed", "survey", d.ID, "step", d.Kind, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// step runs one due step under the survey's lock, checking again that it
// is due (a professor's change may have come first); the notifications'
// events are the last statements.
func step(ctx context.Context, q *dbq.Queries, d dbq.DueSurveysRow, now time.Time) error {
	x, err := q.LockDueSurvey(ctx, dbq.LockDueSurveyParams{ID: d.ID, OrgID: d.OrgID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // deleted meanwhile
		}
		return err
	}
	sv := x.Survey
	payload := notice(sv.ClassID, x.ClassTitle, sv.ID, sv.Title)
	if sv.ClassID == nil {
		// A global survey (only ever closed here): no class, its scope.
		payload["class_title"] = nil
		payload["scope"] = ScopeGlobal
	}
	effective := sv.OpensAt == nil || !now.Before(*sv.OpensAt)
	before := sv.ClosesAt == nil || now.Before(*sv.ClosesAt)
	toStudents := sv.ClassID != nil && sv.Status == StatusOpen && sv.Access != AccessPublic && effective && before
	var told []uuid.UUID
	var kind string
	switch d.Kind {
	case "close":
		n, err := q.CloseDueSurvey(ctx, dbq.CloseDueSurveyParams{Now: now, ID: sv.ID, OrgID: sv.OrgID})
		if err != nil || n == 0 {
			return err
		}
		class, err := q.CountSurveyResponses(ctx, dbq.CountSurveyResponsesParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: SourceClass})
		if err != nil {
			return err
		}
		public, err := q.CountSurveyResponses(ctx, dbq.CountSurveyResponsesParams{SurveyID: sv.ID, OrgID: sv.OrgID, Source: SourcePublic})
		if err != nil {
			return err
		}
		meta := map[string]any{"class": sv.ClassID, "reason": "due", "responses": class + public}
		if sv.ClassID == nil {
			meta["scope"] = ScopeGlobal
		}
		if err := audit.OrgSystem(ctx, q, sv.OrgID, "survey.closed", "survey", sv.ID, meta); err != nil {
			return err
		}
		payload["responses"] = class + public
		payload["class_responses"] = class
		payload["public_responses"] = public
		kind = notify.SurveyClosed
		told, err = notify.Account(ctx, q, sv.OrgID, sv.ClassID, x.OwnerID, kind, payload, uuid.Nil)
		if err != nil {
			return err
		}
	case "open":
		if !toStudents || sv.OpenNotifiedAt != nil {
			return nil
		}
		if err := q.MarkSurveyOpenNotified(ctx, dbq.MarkSurveyOpenNotifiedParams{Now: now, ID: sv.ID, OrgID: sv.OrgID}); err != nil {
			return err
		}
		accounts, err := q.SurveyTargetAccounts(ctx, dbq.SurveyTargetAccountsParams{ClassID: *sv.ClassID, OrgID: sv.OrgID, GroupIds: sv.GroupIds})
		if err != nil {
			return err
		}
		kind = notify.SurveyOpened
		told, err = notify.Accounts(ctx, q, sv.OrgID, sv.ClassID, accounts, kind, payload, uuid.Nil)
		if err != nil {
			return err
		}
	case "remind":
		if !toStudents || sv.ReminderHours == nil || sv.RemindedAt != nil || sv.ClosesAt == nil ||
			now.Before(sv.ClosesAt.Add(-time.Duration(*sv.ReminderHours)*time.Hour)) {
			return nil
		}
		if err := q.MarkSurveyReminded(ctx, dbq.MarkSurveyRemindedParams{Now: now, ID: sv.ID, OrgID: sv.OrgID}); err != nil {
			return err
		}
		accounts, err := q.SurveyReminderAccounts(ctx, dbq.SurveyReminderAccountsParams{ClassID: *sv.ClassID, OrgID: sv.OrgID,
			GroupIds: sv.GroupIds, SurveyID: sv.ID})
		if err != nil {
			return err
		}
		payload["closes_at"] = sv.ClosesAt.UTC()
		kind = notify.SurveyReminder
		told, err = notify.Accounts(ctx, q, sv.OrgID, sv.ClassID, accounts, kind, payload, uuid.Nil)
		if err != nil {
			return err
		}
	default:
		return nil
	}
	return notify.Tell(ctx, q, told, kind)
}
