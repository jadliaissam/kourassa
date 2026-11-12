package quizzes

// The live progress panel (M3-T11, internal/attempts/progress.go) also
// follows what the professor changes here: a moved close, a close by hand
// and an extension move the deadlines of attempts in progress, and an
// extension changes the student's row. Each is pushed on the quiz's staff
// channel after the commit, only the fields that changed.
// Spec: docs/specs/attempts.md (Live progress).

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attempts"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// WithPublisher sets the hub the staff channels are pushed through.
func (s *Service) WithPublisher(p attempts.Publisher) *Service {
	s.pub = p
	return s
}

type afterKey struct{}

// afterCommit runs f once the request's transaction commits (a push must
// not tell of a change that rolled back).
func afterCommit(ctx context.Context, f func()) {
	if after, ok := ctx.Value(afterKey{}).(*[]func()); ok {
		*after = append(*after, f)
	}
}

// memberExtension is an extension just set for one member.
type memberExtension struct {
	member  uuid.UUID
	minutes int32
}

// progressPatch is a partial row of the panel: the fields left out stay.
type progressPatch struct {
	MemberID         uuid.UUID  `json:"member_id"`
	AttemptID        *uuid.UUID `json:"attempt_id,omitempty"`
	DeadlineAt       *time.Time `json:"deadline_at,omitempty"`
	ExtensionMinutes *int32     `json:"extension_minutes,omitempty"`
}

// pushMoved pushes, after the commit, each moved attempt's new deadline and,
// with ext, that member's extension (also when they have no attempt).
func (s *Service) pushMoved(ctx context.Context, quiz uuid.UUID, moved []dbq.RecomputeAttemptDeadlinesRow, ext *memberExtension) {
	if s.pub == nil || (len(moved) == 0 && ext == nil) {
		return
	}
	rows := make([]progressPatch, 0, len(moved)+1)
	extDone := false
	for _, m := range moved {
		id, at := m.ID, m.DeadlineAt
		p := progressPatch{MemberID: m.MemberID, AttemptID: &id, DeadlineAt: &at}
		if ext != nil && ext.member == m.MemberID {
			p.ExtensionMinutes, extDone = &ext.minutes, true
		}
		rows = append(rows, p)
	}
	if ext != nil && !extDone {
		rows = append(rows, progressPatch{MemberID: ext.member, ExtensionMinutes: &ext.minutes})
	}
	afterCommit(ctx, func() {
		for _, p := range rows {
			s.pub.Publish(attempts.StaffTopic(quiz), attempts.ProgressEvent, p)
		}
	})
}
