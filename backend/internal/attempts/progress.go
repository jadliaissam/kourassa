package attempts

// Live progress (M3-T11): the professor's panel of a quiz shows each active
// student of the class with their latest attempt (not started, in progress
// with the answers given and the time left, submitted, scored) and their
// extension. The list is read over REST (GET …/quizzes/{qid}/progress); a
// professor's socket attaches to the quiz's ephemeral staff channel
// (quiz.progress_watch), where each change is pushed after its commit as the
// student's row (attempt.progress): a start, a save, a submit, a scoring.
// After a reconnect the client attaches again and reads the list again.
// Spec: docs/specs/attempts.md (Live progress).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The staff channel's messages.
const (
	ProgressWatch = "quiz.progress_watch"
	ProgressLeave = "quiz.progress_leave"
	// ProgressEvent is a student's row, pushed on the staff channel.
	ProgressEvent = "attempt.progress"
	progressSlot  = "quiz_progress"
)

// Publisher sends ephemeral messages (the realtime hub).
type Publisher interface {
	Publish(topic, typ string, data any) int
}

// StaffTopic is a quiz's ephemeral staff channel.
func StaffTopic(quiz uuid.UUID) string { return "assessment:" + quiz.String() + ":staff" }

// Progress is one student's row. Without an attempt only the member, the
// name and the extension are set.
type Progress struct {
	MemberID         uuid.UUID  `json:"member_id"`
	Name             string     `json:"name,omitempty"`
	ExtensionMinutes *int32     `json:"extension_minutes,omitempty"`
	AttemptsUsed     *int32     `json:"attempts_used,omitempty"`
	AttemptID        *uuid.UUID `json:"attempt_id"`
	AttemptNo        *int32     `json:"attempt_no,omitempty"`
	// State: not_started, in_progress, submitted, grading (M5-T01b), scored.
	State       string     `json:"state"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	DeadlineAt  *time.Time `json:"deadline_at,omitempty"`
	SubmittedAt *time.Time `json:"submitted_at,omitempty"`
	Answered    *int32     `json:"answered,omitempty"`
	Questions   *int32     `json:"questions,omitempty"`
}

// progress answers GET /app/classes/{id}/quizzes/{qid}/progress (the class
// owner): {students, server_time}.
func (s *Service) progress(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	qid, err := pathID(r, "qid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	x, err := q.OwnedQuiz(ctx, dbq.OwnedQuizParams{ID: qid, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && x.ClassID != cid) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	rows, err := q.QuizProgress(ctx, dbq.QuizProgressParams{QuizID: qid, ClassID: cid, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	out := make([]Progress, 0, len(rows))
	for _, x := range rows {
		ext := (x.ExtensionS + 59) / 60
		used := x.AttemptsUsed
		p := Progress{MemberID: x.MemberID, Name: x.DisplayName, ExtensionMinutes: &ext, AttemptsUsed: &used, AttemptID: x.AttemptID, State: "not_started"}
		if x.AttemptID != nil {
			answered, questions := x.Answered, x.Questions
			p.AttemptNo, p.State, p.StartedAt, p.DeadlineAt, p.SubmittedAt = x.AttemptNo, *x.State, x.StartedAt, x.DeadlineAt, x.SubmittedAt
			p.Answered, p.Questions = &answered, &questions
		}
		out = append(out, p)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"students": out, "server_time": s.now()})
}

// watch answers quiz.progress_watch {quiz_id} (the class owner, a read):
// the connection is attached to the quiz's staff channel; the client reads
// the list next, so nothing pushed meanwhile is missed.
func (s *Service) watch(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in struct {
		QuizID uuid.UUID `json:"quiz_id"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.QuizID == uuid.Nil {
		return nil, httpx.BadRequest("bad_message", "quiz_id is required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return nil, err
	}
	scope := a.Scope()
	scope.ReadOnly = true
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).OwnedQuiz(ctx, dbq.OwnedQuizParams{ID: in.QuizID, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return map[string]uuid.UUID{"quiz_id": in.QuizID}, realtime.Attach(ctx, progressSlot, StaffTopic(in.QuizID))
}

// rowOf reads one attempt's row (in the caller's transaction).
func rowOf(ctx context.Context, q *dbq.Queries, org, attempt uuid.UUID) (uuid.UUID, Progress, error) {
	x, err := q.AttemptProgress(ctx, dbq.AttemptProgressParams{ID: attempt, OrgID: org})
	if err != nil {
		return uuid.Nil, Progress{}, err
	}
	id, no, answered, questions := x.AttemptID, x.AttemptNo, x.Answered, x.Questions
	return x.AssessmentID, Progress{MemberID: x.MemberID, AttemptID: &id, AttemptNo: &no, State: x.State, StartedAt: &x.StartedAt,
		DeadlineAt: &x.DeadlineAt, SubmittedAt: x.SubmittedAt, Answered: &answered, Questions: &questions}, nil
}

// push sends a row to the quiz's staff channel (no hub: nothing).
func (s *Service) push(quiz uuid.UUID, row Progress) {
	if s.pub != nil {
		s.pub.Publish(StaffTopic(quiz), ProgressEvent, row)
	}
}

// pushAfter reads the attempt's row now and pushes it once the request commits.
func (s *Service) pushAfter(ctx context.Context, q *dbq.Queries, org, attempt uuid.UUID) error {
	if s.pub == nil {
		return nil
	}
	quiz, row, err := rowOf(ctx, q, org, attempt)
	if err != nil {
		return err
	}
	afterCommit(ctx, func() { s.push(quiz, row) })
	return nil
}
