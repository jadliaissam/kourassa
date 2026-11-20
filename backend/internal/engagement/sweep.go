package engagement

// The badge sweep (M11-T02a): every SweepEvery on the main sweeper, each
// class with engagement on (and accepting changes) is loaded in its org's
// scope, its active members evaluated (Evaluate), and each member's newly
// earned badges written once (ON CONFLICT DO NOTHING) with, in the same
// transaction, a bell notification and a badge.earned event per badge on
// the student's user topic. A second run finds the badges held and writes
// and emits nothing. Spec: docs/specs/engagement.md ("Badges").

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// SweepEvery is the badge sweep's interval (M11 decision 5).
	SweepEvery = 5 * time.Minute
	// SweepTimeout bounds one run (many classes; each class is its own
	// transactions, so a run cut short resumes at the next one).
	SweepTimeout = 4 * time.Minute
	// sweepClasses bounds the classes of one run.
	sweepClasses = 5000
	// EarnedEvent is the stored event on the student's user topic for each
	// badge awarded ({class_id, badge}); RemovedEvent when the professor
	// removes one.
	EarnedEvent  = "badge.earned"
	RemovedEvent = "badge.removed"
)

// BadgeNotice is the payload of badge.earned and badge.removed: the class
// and the catalogue key, nothing else.
type BadgeNotice struct {
	ClassID uuid.UUID `json:"class_id"`
	Badge   string    `json:"badge"`
}

// AwardBadges is the sweeper's task: each class with engagement on gets its
// newly earned badges. It returns the first error after trying every class.
func (s *Service) AwardBadges(ctx context.Context) error {
	now := s.now()
	var due []dbq.EngagementSweepClassesRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).EngagementSweepClasses(ctx, sweepClasses)
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, c := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.awardClass(ctx, c.ClassID, c.OrgID, now); err != nil {
			slog.ErrorContext(ctx, "engagement: badge sweep failed", "class", c.ClassID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// classFacts is one class's loaded rows for the sweep.
type classFacts struct {
	title    string
	accounts map[uuid.UUID]uuid.UUID // member → account
	held     map[uuid.UUID]map[string]bool
	facts    BadgeFacts
}

// loadBadgeFacts reads one class's rows in its org's scope (the sweep's: no
// account, so the reader's definer answers). ok is false when the class has
// engagement off now.
func loadBadgeFacts(ctx context.Context, q *dbq.Queries, class, org uuid.UUID, now time.Time) (classFacts, bool, error) {
	out := classFacts{accounts: map[uuid.UUID]uuid.UUID{}, held: map[uuid.UUID]map[string]bool{}}
	title, err := q.BadgeSweepClass(ctx, dbq.BadgeSweepClassParams{ClassID: class, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, false, nil
	} else if err != nil {
		return out, false, err
	}
	out.title = title
	members, err := q.BadgeMembers(ctx, dbq.BadgeMembersParams{ClassID: class, OrgID: org})
	if err != nil {
		return out, false, err
	}
	for _, m := range members {
		out.accounts[m.ID] = m.AccountID
		out.facts.Members = append(out.facts.Members, BadgeMember{ID: m.ID, JoinedAt: m.JoinedAt})
	}
	held, err := q.ClassBadges(ctx, dbq.ClassBadgesParams{ClassID: class, OrgID: org})
	if err != nil {
		return out, false, err
	}
	for _, b := range held {
		if out.held[b.MemberID] == nil {
			out.held[b.MemberID] = map[string]bool{}
		}
		out.held[b.MemberID][b.Badge] = true
	}
	// Nothing to evaluate: no member, or every member holds every badge.
	open := false
	for id := range out.accounts {
		if len(out.held[id]) < len(Badges) {
			open = true
			break
		}
	}
	if !open {
		return out, true, nil
	}
	sessions, err := q.BadgeSessions(ctx, dbq.BadgeSessionsParams{ClassID: class, OrgID: org})
	if err != nil {
		return out, false, err
	}
	for _, r := range sessions {
		out.facts.Sessions = append(out.facts.Sessions, SessionRecord{MemberID: r.MemberID, SessionID: r.SessionID, At: r.At, Closed: r.Closed, Status: r.Status})
	}
	attempts, err := q.BadgeAttempts(ctx, dbq.BadgeAttemptsParams{ClassID: class, OrgID: org})
	if err != nil {
		return out, false, err
	}
	for _, t := range attempts {
		out.facts.Attempts = append(out.facts.Attempts, Attempt{MemberID: t.MemberID, QuizID: t.QuizID, State: "scored", Score: t.Score, Total: t.Total, Published: t.Published})
	}
	works, err := q.BadgeWorks(ctx, dbq.BadgeWorksParams{ClassID: class, OrgID: org})
	if err != nil {
		return out, false, err
	}
	if len(works) > 0 {
		type key struct{ work, member uuid.UUID }
		ext, err := q.BadgeExtensions(ctx, dbq.BadgeExtensionsParams{ClassID: class, OrgID: org})
		if err != nil {
			return out, false, err
		}
		until := map[key]time.Time{}
		for _, e := range ext {
			until[key{e.WorkID, e.MemberID}] = e.Until
		}
		saves, err := q.BadgeFirstSaves(ctx, dbq.BadgeFirstSavesParams{ClassID: class, OrgID: org})
		if err != nil {
			return out, false, err
		}
		firstAt := map[key]time.Time{}
		for _, s := range saves {
			firstAt[key{s.WorkID, s.MemberID}] = s.FirstAt
		}
		for _, m := range out.facts.Members {
			for _, w := range works {
				d := Deadline{MemberID: m.ID, WorkID: w.WorkID, Due: w.Due}
				if u, ok := until[key{w.WorkID, m.ID}]; ok {
					d.Until = &u
				}
				if f, ok := firstAt[key{w.WorkID, m.ID}]; ok {
					d.FirstAt = &f
				}
				out.facts.Deadlines = append(out.facts.Deadlines, d)
			}
		}
	}
	sections, err := q.BadgeSections(ctx, dbq.BadgeSectionsParams{ClassID: class, OrgID: org, Now: now})
	if err != nil {
		return out, false, err
	}
	for _, x := range sections {
		out.facts.Sections = append(out.facts.Sections, SectionProgress{MemberID: x.MemberID, SectionID: x.SectionID, Items: int(x.Items), Done: int(x.Done)})
	}
	plus, err := q.BadgePlusMarks(ctx, dbq.BadgePlusMarksParams{ClassID: class, OrgID: org})
	if err != nil {
		return out, false, err
	}
	for _, m := range plus {
		out.facts.Marks = append(out.facts.Marks, Mark{MemberID: m, Value: 1})
	}
	return out, true, nil
}

// awardClass evaluates one class (read in one read-only transaction) and
// writes each member's new badges in a transaction of their own: the
// member's one user topic is the only topic it locks.
func (s *Service) awardClass(ctx context.Context, class, org uuid.UUID, now time.Time) error {
	var (
		cf classFacts
		ok bool
	)
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		cf, ok, err = loadBadgeFacts(ctx, dbq.New(tx), class, org, now)
		return err
	}); err != nil || !ok {
		return err
	}
	var first error
	for member, badges := range Evaluate(cf.facts, now) {
		var fresh []string
		for _, b := range badges {
			if !cf.held[member][b] {
				fresh = append(fresh, b)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		account := cf.accounts[member]
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			written, err := q.AwardBadges(ctx, dbq.AwardBadgesParams{Now: now, Badges: fresh, MemberID: member, ClassID: class, OrgID: org})
			if err != nil || len(written) == 0 {
				return err
			}
			var told []uuid.UUID
			for _, b := range written {
				if told, err = notify.Account(ctx, q, org, &class, account, notify.BadgeEarned,
					map[string]any{"class": class, "class_title": cf.title, "badge": b}, uuid.Nil); err != nil {
					return err
				}
			}
			// Last, on the one topic: the badges, then the bell's event.
			for _, b := range written {
				if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(account), EarnedEvent, BadgeNotice{ClassID: class, Badge: b}); err != nil {
					return err
				}
			}
			return notify.Tell(ctx, q, told, notify.BadgeEarned)
		})
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}
