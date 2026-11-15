package classes

// The purge of archived classes (M3-T19c). An archived class is purged a
// year after its archiving (purge_at). The sweeper task classes.purge_due
// (PurgeDue, hourly) first prompts the class's owner to export it, 30 days
// ahead (an email; the notice is recorded even when no email can go), then
// at purge_at, and never sooner than 30 days after that notice, deletes the
// class and everything of it (app_purge_class) in one transaction, with a
// files.delete_object job per file it held, so the objects leave the bucket
// exactly when the rows do. Unarchiving clears both dates. Spec:
// docs/specs/classes.md (Purge).

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// PurgeEvery is the purge task's interval.
const PurgeEvery = time.Hour

// PurgeNotice is how long before the purge its owner is prompted, and the
// least time between that prompt and the purge.
const PurgeNotice = 30 * 24 * time.Hour

const purgeBatch = 100

// PurgeDue is the sweeper task: the notices due, then the purges due, each
// class in its own transaction in its org's scope. It returns the first
// error after trying every class.
func (s *Service) PurgeDue(ctx context.Context) error {
	var notices, purges []struct{ ID, OrgID uuid.UUID }
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		n, err := q.ClassesDuePurgeNotice(ctx, purgeBatch)
		if err != nil {
			return err
		}
		for _, x := range n {
			notices = append(notices, struct{ ID, OrgID uuid.UUID }{x.ID, x.OrgID})
		}
		p, err := q.ClassesDuePurge(ctx, purgeBatch)
		for _, x := range p {
			purges = append(purges, struct{ ID, OrgID uuid.UUID }{x.ID, x.OrgID})
		}
		return err
	}); err != nil {
		return err
	}
	var first error
	fail := func(what string, id uuid.UUID, err error) {
		slog.ErrorContext(ctx, "classes: "+what+" failed", "class", id, "err", err)
		if first == nil {
			first = err
		}
	}
	for _, c := range notices {
		if err := s.purgeNotice(ctx, c.ID, c.OrgID); err != nil {
			fail("purge notice", c.ID, err)
		}
	}
	for _, c := range purges {
		if err := s.purge(ctx, c.ID, c.OrgID); err != nil {
			fail("purge", c.ID, err)
		}
	}
	return first
}

// purgeNotice records the notice and emails the owner, when active, the
// class and the day it will really be purged (purge_at, or 30 days from
// now when sooner), in their language.
func (s *Service) purgeNotice(ctx context.Context, id, org uuid.UUID) error {
	return db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := q.MarkClassPurgeNotice(ctx, dbq.MarkClassPurgeNoticeParams{ID: id, OrgID: org})
		if err == pgx.ErrNoRows {
			return nil // unarchived or noticed meanwhile
		}
		if err != nil {
			return err
		}
		// Active owners who turned the notice on (off by default; M7-T01d3).
		emailed := c.OwnerStatus == "active"
		if emailed {
			if emailed, err = notify.Wants(ctx, q, c.OwnerID, notify.CatPurgeNotices); err != nil {
				return err
			}
		}
		if emailed {
			loc, err := time.LoadLocation(c.OrgTimezone)
			if err != nil {
				loc = time.UTC
			}
			if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "class_purge_notice", To: c.OwnerEmail, Locale: c.OwnerLocale,
				Data: map[string]string{"class": c.Title, "date": c.PurgeOn.In(loc).Format("02/01/2006"),
					"url": s.baseURL + "/workspace/" + org.String() + "/classes/" + id.String()}}); err != nil {
				return err
			}
		}
		return audit.OrgSystem(ctx, q, org, "class.purge_notice", "class", id, map[string]any{"emailed": emailed})
	})
}

// purge deletes the class (app_purge_class checks it is due, under its
// lock) and queues the removal of each file object it held.
func (s *Service) purge(ctx context.Context, id, org uuid.UUID) error {
	var keys []string
	purged := false
	err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rows, err := q.PurgeClass(ctx, dbq.PurgeClassParams{ID: id, OrgID: org})
		if err != nil {
			return err
		}
		// No row: not due any more (unarchived meanwhile) or purged already.
		for _, r := range rows {
			purged = purged || r.Purged
			if r.ObjectKey != "" {
				keys = append(keys, r.ObjectKey)
			}
		}
		if !purged {
			return nil
		}
		for _, k := range keys {
			if _, err := jobs.Enqueue(ctx, tx, files.KindDeleteObject, files.DeleteObjectPayload{Key: k}); err != nil {
				return err
			}
		}
		return audit.OrgSystem(ctx, q, org, "class.purged", "class", id, map[string]any{"files": len(keys)})
	})
	if err == nil && purged {
		slog.InfoContext(ctx, "classes: class purged", "class", id, "files", len(keys))
	}
	return err
}
