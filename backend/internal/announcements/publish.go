package announcements

// Publication (M7-T02a): an announcement is published once (published_at,
// claimed by ClaimAnnouncement), at its creation or update when its time is
// now, or by the sweeper (PublishDue) when its time comes. In the same
// transaction its students are notified (announcement.published, to the
// group's active students when it has a group; never the author; the email
// when the class's switch and the student's are both on, notify.email) and
// the class's open tabs told (announcement.published on class:{id}).

import (
	"context"
	"errors"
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

// The stored events on a class's topic ({announcement}): the open tabs of
// the class (its students and its owner) read the list again. A group's
// announcement is told on the whole class's topic: the payload holds the id
// only, and the list read decides who sees it.
const (
	EventPublished = "announcement.published"
	EventUpdated   = "announcement.updated"
	EventDeleted   = "announcement.deleted"
)

// PublishEvery is the sweeper task's interval: an announcement is published
// at most this long after its time.
const PublishEvery = 30 * time.Second

const publishBatch = 200

// StaleAfter: an announcement published this long after its publish_at
// (its class unarchived, a long downtime) is shown and told to the open
// tabs, but notifies no one (neither bell nor email): old news.
const StaleAfter = 24 * time.Hour

func emit(ctx context.Context, q *dbq.Queries, class uuid.UUID, typ string, id uuid.UUID) error {
	return realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, typ, map[string]uuid.UUID{"announcement": id})
}

// publish publishes announcement id of org when its time came and it is not
// published or deleted yet (false otherwise), in q's transaction, by
// (uuid.Nil: the sweeper; never notified); past StaleAfter, published
// without a notification. Call it last: it emits the
// class's event, then the students' notification.created.
func publish(ctx context.Context, q *dbq.Queries, org, id uuid.UUID, now time.Time, by uuid.UUID) (bool, error) {
	x, err := q.ClaimAnnouncement(ctx, dbq.ClaimAnnouncementParams{Now: now, ID: id, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var told []uuid.UUID
	if now.Sub(x.PublishAt) <= StaleAfter {
		told, err = notify.ClassStudents(ctx, q, org, x.ClassID, x.GroupID, notify.AnnouncementPublished,
			map[string]any{"class": x.ClassID, "class_title": x.ClassTitle, "announcement": id, "announcement_title": x.Title}, by)
		if err != nil {
			return false, err
		}
	}
	// The class: topic, then the students' user: topics (sorted order).
	if err := emit(ctx, q, x.ClassID, EventPublished, id); err != nil {
		return false, err
	}
	return true, notify.Tell(ctx, q, told, notify.AnnouncementPublished)
}

// PublishDue is the sweeper task: the announcements whose time came are
// published, once, each in its org's scope and its own transaction (an
// archived class's wait until it is unarchived). It returns the first error
// after trying every one.
func (s *Service) PublishDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueAnnouncementsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueAnnouncements(ctx, dbq.DueAnnouncementsParams{Now: now, Lim: publishBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			_, err := publish(ctx, dbq.New(tx), d.OrgID, d.ID, now, uuid.Nil)
			return err
		})
		if err != nil {
			slog.ErrorContext(ctx, "announcements: publishing failed", "announcement", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}
