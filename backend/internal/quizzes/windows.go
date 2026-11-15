package quizzes

// Open-quiz badges (M3-T10): a quiz's opening and closing are announced on
// its class topic, quiz.opened and quiz.closed ({quiz}: IDs only), so the
// students' class lists show it live. The publish of a quiz already open and
// a close by hand announce in their transaction; the sweeper (AnnounceDue)
// announces the openings and closings the clock brings. A close moved while
// the quiz is open announces quiz.opened again (its end changed).
// window_announced keeps each announcement to one. Spec:
// docs/specs/quizzes.md (Open-quiz badges).

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// The class events of a quiz's window.
const (
	QuizOpened = "quiz.opened"
	QuizClosed = "quiz.closed"
)

// AnnounceEvery is the sweeper task's interval: a badge appears or goes at
// most this long after the window opens or closes.
const AnnounceEvery = 5 * time.Second

const announceBatch = 500

// announce records news of the quiz's window ("opened", "closed", or "none"
// on a return to draft) and, when it is news, tells the class. An opening
// also notifies the class's active students (M7-T01c), once: the window is
// announced opened once per publication (window_announced), and a closed
// quiz never opens again. by is the acting account (uuid.Nil: the sweeper),
// never notified. Emit last in the transaction: the notification rows
// first, then the class: topic, then the students' user: topics ("class:"
// sorts before "user:", the order every emitter takes).
func announce(ctx context.Context, q *dbq.Queries, org, class, quiz uuid.UUID, news string, now time.Time, by uuid.UUID) error {
	n, err := q.AnnounceQuizWindow(ctx, dbq.AnnounceQuizWindowParams{ID: quiz, OrgID: org, Event: news, Now: now})
	if err != nil || n == 0 || news == "none" {
		return err
	}
	typ := QuizOpened
	var told []uuid.UUID
	if news == "closed" {
		typ = QuizClosed
	} else {
		x, err := q.QuizNotice(ctx, dbq.QuizNoticeParams{ID: quiz, OrgID: org})
		if err != nil {
			return err
		}
		if told, err = notify.ClassStudents(ctx, q, org, class, nil, notify.QuizOpened,
			map[string]any{"class": class, "class_title": x.ClassTitle, "quiz": quiz, "quiz_title": x.Title}, by); err != nil {
			return err
		}
	}
	if err := realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, typ, map[string]uuid.UUID{"quiz": quiz}); err != nil {
		return err
	}
	return notify.Tell(ctx, q, told, notify.QuizOpened)
}

// reannounce tells the class again that an open quiz is open (its close
// moved): the badges only, no notification (the quiz did not open again).
func reannounce(ctx context.Context, q *dbq.Queries, class, quiz uuid.UUID) error {
	return realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, QuizOpened, map[string]uuid.UUID{"quiz": quiz})
}

// AnnounceDue is the sweeper task: the windows the clock opened or closed
// since the last run are announced, each in its org's scope.
func (s *Service) AnnounceDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueQuizWindowsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		var err error
		due, err = dbq.New(tx).DueQuizWindows(ctx, dbq.DueQuizWindowsParams{Now: now, Lim: announceBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			return announce(ctx, dbq.New(tx), d.OrgID, d.ClassID, d.ID, d.Event, now, uuid.Nil)
		})
		if err != nil {
			slog.ErrorContext(ctx, "quizzes: announcing a window failed", "quiz", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// AttemptUpdated tells a student one of their attempts changed (its
// deadline: a moved close, a close by hand, an extension; M3-T11), on their
// user topic, no payload: the quiz screen reads the attempt again.
const AttemptUpdated = "attempt.updated"

// tellStudents emits AttemptUpdated to the students whose attempts moved.
// Last in the transaction.
func tellStudents(ctx context.Context, q *dbq.Queries, moved []dbq.RecomputeAttemptDeadlinesRow) error {
	topics := make([]string, 0, len(moved))
	for _, m := range moved {
		if m.AccountID != uuid.Nil {
			topics = append(topics, realtime.UserTopic(m.AccountID))
		}
	}
	return realtime.EmitEach(ctx, q, topics, AttemptUpdated, nil)
}
