package labs

// The progress grid (M4-T04): the professor's table of a lab's students ×
// exercises is read over REST (GET …/labs/{lid}/submissions: the students
// and every answer); a professor's socket attaches to the lab's ephemeral
// staff channel (lab.grid_watch), where each change is pushed after its
// commit, ids only: a student's save (lab.submission_updated), a live lab's
// release (lab.exercise_released) and a state change (lab.state_changed). The client
// patches the one cell (or column) it names. After a reconnect the client
// attaches again and reads the grid again. Spec: docs/specs/labs.md
// (Progress grid and channel).

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The grid's channel: its client messages and the events pushed on it.
const (
	GridWatch = "lab.grid_watch"
	GridLeave = "lab.grid_leave"
	// SubmissionUpdated: a student's save made a new revision.
	SubmissionUpdated = "lab.submission_updated"
	// ExerciseReleased: a live lab's exercise was released.
	ExerciseReleased = "lab.exercise_released"
	// StateChanged: the lab opened or closed (by its owner or its due date).
	StateChanged = "lab.state_changed"
	gridSlot     = "lab_grid"
)

// The class's stored events of a lab's opening and closing (M4-T09b), on
// class:{id} ({lab}: an id only): the students' class lists show the
// "TP en cours" badge live, as the quizzes' (quiz.opened, quiz.closed). A
// session's opening and closing, which show and close live labs, come as
// its attendance.session event.
const (
	ClassLabOpened = "lab.opened"
	ClassLabClosed = "lab.closed"
)

// announce tells the class's members that a lab opened or closed, in the
// write's transaction.
func announce(ctx context.Context, q *dbq.Queries, class, lab uuid.UUID, state string) error {
	typ := ClassLabOpened
	if state == Closed {
		typ = ClassLabClosed
	}
	return realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, typ, map[string]uuid.UUID{"lab": lab})
}

// Publisher sends ephemeral messages (the realtime hub).
type Publisher interface {
	Publish(topic, typ string, data any) int
}

// Topic is a lab's ephemeral staff channel: only its class's owner attaches.
func Topic(lab uuid.UUID) string { return "lab:" + lab.String() }

// Submission is the payload of lab.submission_updated (ids and the revision's
// number only: the client fills the cell from it).
type Submission struct {
	LabID        uuid.UUID `json:"lab_id"`
	ExerciseID   uuid.UUID `json:"exercise_id"`
	MemberID     uuid.UUID `json:"member_id"`
	SubmissionID uuid.UUID `json:"submission_id"`
	Rev          int32     `json:"rev"`
}

// Released is the payload of lab.exercise_released.
type Released struct {
	LabID      uuid.UUID `json:"lab_id"`
	ExerciseID uuid.UUID `json:"exercise_id"`
}

// State is the payload of lab.state_changed.
type State struct {
	LabID uuid.UUID `json:"lab_id"`
	State string    `json:"state"`
}

// Socket registers the grid's client messages and pushes to the hub.
func (s *Service) Socket(h *realtime.Hub) {
	s.pub = h
	h.Register(GridWatch, realtime.Handler{Access: authz.Professor, Run: s.watch})
	h.Register(GridLeave, realtime.Handler{Access: authz.Professor, Run: func(ctx context.Context, _ auth.Actor, _ json.RawMessage) (any, error) {
		return nil, realtime.Detach(ctx, gridSlot)
	}})
	// A student's drafting signal (UX10-T01s): a write, so an impersonation
	// is refused.
	h.Register(DraftingMessage, realtime.Handler{Access: authz.Student, Write: true, Run: s.drafting})
}

// watch answers lab.grid_watch {lab_id} (the class's owner, a read): the
// connection is attached to the lab's channel; the client reads the grid
// next, so nothing pushed meanwhile is missed. Another professor's lab,
// of this org or another, is not_found.
func (s *Service) watch(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in struct {
		LabID uuid.UUID `json:"lab_id"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.LabID == uuid.Nil {
		return nil, httpx.BadRequest("bad_message", "lab_id is required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return nil, err
	}
	scope := a.Scope()
	scope.ReadOnly = true
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		_, err := dbq.New(tx).OwnedLab(ctx, dbq.OwnedLabParams{ID: in.LabID, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		return err
	}); err != nil {
		return nil, err
	}
	return map[string]uuid.UUID{"lab_id": in.LabID}, realtime.Attach(ctx, gridSlot, Topic(in.LabID))
}

// publish sends an event to the lab's channel (no hub: nothing).
func (s *Service) publish(lab uuid.UUID, typ string, data any) {
	if s.pub != nil {
		s.pub.Publish(Topic(lab), typ, data)
	}
}

type afterKey struct{}

// afterCommit runs f once the request's transaction has committed (run).
// Outside run there is no commit to wait for: f is dropped, logged.
func afterCommit(ctx context.Context, f func()) {
	after, ok := ctx.Value(afterKey{}).(*[]func())
	if !ok {
		slog.ErrorContext(ctx, "labs: afterCommit outside run: push dropped")
		return
	}
	*after = append(*after, f)
}
