package grading

// Publishing grades (M3-T16). A column's grades are a draft until they are
// published: students see nothing of it before. The professor publishes one
// column, several or all (one action); a class in auto mode has its quizzes
// published by the sweeper once they are closed and every attempt is
// scored. One action tells each concerned student once: grade.published on
// their user topic and, when the org sends it, one email without any grade
// in it. Spec: docs/specs/gradebook.md (Publishing).

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// GradePublished tells a student grades of one of their classes were
	// published ({class}: the ID only); their screens read them again.
	// GradeUnpublished tells them a publication was withdrawn ({class}).
	GradeUnpublished = "grade.unpublished"
	GradePublished   = "grade.published"
	// PublishEvery is the automatic release's interval: a closed quiz of a
	// class in auto mode is published at most this long after its last
	// attempt is scored.
	PublishEvery = 15 * time.Second
	// MaxPublishColumns bounds one publish action.
	MaxPublishColumns = 600
	// publishBatch bounds the classes one automatic run releases.
	publishBatch  = 200
	emailTemplate = "grades_published"
)

// Published is what one publish action did.
type Published struct {
	// Columns: the columns it published (those already published are not
	// published again).
	Columns []uuid.UUID
	// Students told (an event each), and emails queued (one each, when the
	// org sends them).
	Students, Emails int
	// topics: the told students' user topics, for tell; notified: the
	// accounts a notification was written for (the same students).
	topics   []string
	notified []uuid.UUID
}

// tell emits grade.published to the students p's action told, then
// notification.created on the same topics (already held, in the same
// order). It locks their topics until the commit: call it last in the
// transaction.
func (p Published) tell(ctx context.Context, q *dbq.Queries, class uuid.UUID) error {
	if err := realtime.EmitEach(ctx, q, p.topics, GradePublished, map[string]uuid.UUID{"class": class}); err != nil {
		return err
	}
	return notify.Tell(ctx, q, p.notified, notify.GradesPublished)
}

// publish publishes the given columns of c's gradebook that are not
// published yet, in tx, and tells the students who have something to see in
// them: a cell that is not pending. by is the professor, nil for the
// automatic release. Nothing new to publish: nothing written. The events
// are the caller's to emit, last in its transaction (Published.tell).
func (s *Service) publish(ctx context.Context, tx pgx.Tx, c dbq.Class, ids []uuid.UUID, by *auth.Actor, now time.Time) (Published, error) {
	q := dbq.New(tx)
	done, err := q.PublishGrades(ctx, dbq.PublishGradesParams{Now: &now, Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil || len(done) == 0 {
		return Published{}, err
	}
	out := Published{Columns: done}
	to, err := told(ctx, q, c, done, now)
	if err != nil {
		return out, err
	}
	out.Students = len(to)
	info, err := q.PublicationContext(ctx, dbq.PublicationContextParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return out, err
	}
	if info.GradeEmailEnabled && notify.ClassEmail(c, notify.CatGrades) && len(to) > 0 {
		// The org's switch wins; then the class's (the professor's,
		// M7-T01d4); then each student's own (category grades). All but
		// the org's are off by default.
		accounts := make([]uuid.UUID, len(to))
		for i, r := range to {
			accounts[i] = r.AccountID
		}
		wanted, err := notify.EmailWanted(ctx, q, accounts, notify.CatGrades)
		if err != nil {
			return out, err
		}
		for _, r := range to {
			if !wanted[r.AccountID] {
				continue
			}
			// No grade in the email: the class, its teacher, and the link.
			if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: emailTemplate, To: r.Email, Locale: r.Locale, Data: map[string]string{
				"class": c.Title, "professor": mailer.Name(info.Professor, info.ProfessorAr, r.Locale), "url": s.baseURL + "/home",
			}}); err != nil {
				return out, err
			}
			out.Emails++
		}
	}
	pub := db.NewID()
	var who *uuid.UUID
	if by != nil {
		who = &by.AccountID
	}
	if err := q.InsertGradePublication(ctx, dbq.InsertGradePublicationParams{ID: pub, OrgID: c.OrgID, ClassID: c.ID, AssessmentIds: done,
		PublishedBy: who, Students: int32(out.Students), Emails: int32(out.Emails)}); err != nil {
		return out, err
	}
	// One notification per student told (M7-T01a): the class and how many
	// columns, never a grade.
	accounts := make([]uuid.UUID, len(to))
	for i, r := range to {
		accounts[i] = r.AccountID
	}
	if out.notified, err = notify.Accounts(ctx, q, c.OrgID, &c.ID, accounts, notify.GradesPublished,
		map[string]any{"class": c.ID, "class_title": c.Title, "publication": pub, "columns": len(done)}, actorAccount(by)); err != nil {
		return out, err
	}
	meta := map[string]any{"publication": pub, "assessments": done, "students": out.Students, "emails": out.Emails}
	if by != nil {
		err = audit.Org(ctx, q, *by, c.OrgID, "gradebook.published", "class", c.ID, meta)
	} else {
		err = audit.OrgSystem(ctx, q, c.OrgID, "gradebook.auto_published", "class", c.ID, meta)
	}
	if err != nil {
		return out, err
	}
	out.topics = make([]string, len(to))
	for i, r := range to {
		out.topics[i] = realtime.UserTopic(r.AccountID)
	}
	return out, nil
}

// actorAccount is the acting account (uuid.Nil: the automatic release).
func actorAccount(by *auth.Actor) uuid.UUID {
	if by == nil {
		return uuid.Nil
	}
	return by.AccountID
}

// told lists the accounts of the active students who have something to see
// in the given columns of c's gradebook as it stands: a cell that is not
// pending.
func told(ctx context.Context, q *dbq.Queries, c dbq.Class, cols []uuid.UUID, now time.Time) ([]dbq.PublicationRecipientsRow, error) {
	book, err := LoadBook(ctx, q, c, now)
	if err != nil {
		return nil, err
	}
	in := make(map[uuid.UUID]bool, len(cols))
	for _, id := range cols {
		in[id] = true
	}
	var members []uuid.UUID
	for _, row := range book.Students {
		for j, col := range book.Columns {
			if in[col.ID] && row.Cells[j].Status != Pending {
				members = append(members, row.MemberID)
				break
			}
		}
	}
	if len(members) == 0 {
		return nil, nil
	}
	return q.PublicationRecipients(ctx, dbq.PublicationRecipientsParams{MemberIds: members, ClassID: c.ID, OrgID: c.OrgID})
}

// PublishView is the answer of the publish route: the gradebook, and what
// the action did.
type PublishView struct {
	GradebookView
	Published int `json:"published"`
	Notified  int `json:"notified"`
}

// publishRoute answers POST /app/classes/{id}/gradebook/publish
// {assessment_ids} or {all: true}: 200 {rules, categories, columns,
// students, server_time, published, notified}. One action: the given
// columns of the gradebook (or every one not published yet) are published,
// and each student with something to see in them is told once. Columns
// already published are left as they are; ids that are not columns of the
// class's gradebook are refused (400 invalid_columns).
func (s *Service) publishRoute(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		AssessmentIDs []uuid.UUID `json:"assessment_ids"`
		All           bool        `json:"all"`
		// ConfirmUngraded: publish although work waits for a grade.
		ConfirmUngraded bool `json:"confirm_ungraded"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.All == (len(in.AssessmentIDs) > 0) || len(in.AssessmentIDs) > MaxPublishColumns {
		return httpx.BadRequest("invalid_columns", "give assessment_ids (1 to 600 columns of the gradebook) or all")
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	return db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		ctx := r.Context()
		q := dbq.New(tx)
		c, err := classes.Locked(ctx, q, a, id)
		if err != nil {
			return err
		}
		ids := in.AssessmentIDs
		if in.All {
			if ids, err = q.UnpublishedColumnIDs(ctx, dbq.UnpublishedColumnIDsParams{ClassID: c.ID, OrgID: c.OrgID}); err != nil {
				return err
			}
		} else {
			seen := make(map[uuid.UUID]bool, len(ids))
			for _, x := range ids {
				seen[x] = true
			}
			n, err := q.CountGradebookColumns(ctx, dbq.CountGradebookColumnsParams{Ids: ids, ClassID: c.ID, OrgID: c.OrgID})
			if err != nil {
				return err
			}
			if int(n) != len(seen) {
				return httpx.BadRequest("invalid_columns", "assessment_ids are columns of the class's gradebook")
			}
		}
		now := s.now()
		if !in.ConfirmUngraded && len(ids) > 0 {
			// Work handed in and not graded is left out of the students'
			// averages: the professor says so before it is published.
			book, err := LoadBook(ctx, q, c, now)
			if err != nil {
				return err
			}
			for _, col := range book.Columns {
				if col.ToGrade > 0 && col.PublishedAt == nil && slices.Contains(ids, col.ID) {
					return httpx.Conflict("ungraded_work", "work waits for a grade in these columns: grade it, or confirm with confirm_ungraded")
				}
			}
		}
		var done Published
		if len(ids) > 0 {
			if done, err = s.publish(ctx, tx, c, ids, &a, now); err != nil {
				return err
			}
		}
		b, err := LoadBook(ctx, q, c, now)
		if err != nil {
			return err
		}
		// The events last among the transaction's statements.
		if err := done.tell(ctx, q, c.ID); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		return httpx.JSON(w, http.StatusOK, PublishView{GradebookView: GradebookView{Rules: rulesOf(c), Book: b, ServerTime: now},
			Published: len(done.Columns), Notified: done.Students})
	})
}

// unpublishRoute answers POST /app/classes/{id}/gradebook/unpublish
// {assessment_ids}: 200, the gradebook plus published (the columns it
// withdrew) and notified. The professor undoes a publication at any time
// (owner, 2026-11-12): the columns are drafts again, students see nothing
// of them, and the automatic release leaves them alone until they are
// published by hand again. No email: the students who could see something
// get grade.unpublished, so their screens stop showing it. Columns that are
// not published are left as they are.
func (s *Service) unpublishRoute(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		AssessmentIDs []uuid.UUID `json:"assessment_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.AssessmentIDs) == 0 || len(in.AssessmentIDs) > MaxPublishColumns {
		return httpx.BadRequest("invalid_columns", "give assessment_ids, 1 to 600 columns of the gradebook")
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	return db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		ctx := r.Context()
		q := dbq.New(tx)
		c, err := classes.Locked(ctx, q, a, id)
		if err != nil {
			return err
		}
		seen := make(map[uuid.UUID]bool, len(in.AssessmentIDs))
		for _, x := range in.AssessmentIDs {
			seen[x] = true
		}
		n, err := q.CountGradebookColumns(ctx, dbq.CountGradebookColumnsParams{Ids: in.AssessmentIDs, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if int(n) != len(seen) {
			return httpx.BadRequest("invalid_columns", "assessment_ids are columns of the class's gradebook")
		}
		now := s.now()
		done, err := q.UnpublishGrades(ctx, dbq.UnpublishGradesParams{Ids: in.AssessmentIDs, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		var to []dbq.PublicationRecipientsRow
		if len(done) > 0 {
			if to, err = told(ctx, q, c, done, now); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "gradebook.unpublished", "class", c.ID, map[string]any{"assessments": done, "students": len(to)}); err != nil {
				return err
			}
		}
		b, err := LoadBook(ctx, q, c, now)
		if err != nil {
			return err
		}
		// The events last among the transaction's statements.
		topics := make([]string, len(to))
		for i, x := range to {
			topics[i] = realtime.UserTopic(x.AccountID)
		}
		if err := realtime.EmitEach(ctx, q, topics, GradeUnpublished, map[string]uuid.UUID{"class": c.ID}); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		return httpx.JSON(w, http.StatusOK, PublishView{GradebookView: GradebookView{Rules: rulesOf(c), Book: b, ServerTime: now},
			Published: len(done), Notified: len(to)})
	})
}

// PublishDue is the sweeper task of the automatic release: for each class in
// auto mode, the quizzes that are closed, fully scored and not published,
// and the armed manual columns that are fully graded (UX11-T01s), are
// published in one action (one email per student for the class's batch).
func (s *Service) PublishDue(ctx context.Context) error {
	now := s.now()
	var due []dbq.DueGradePublicationsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		var err error
		due, err = dbq.New(tx).DueGradePublications(ctx, dbq.DueGradePublicationsParams{Now: now, Lim: publishBatch})
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: d.OrgID}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			// The class as it is now, locked: a change of its mode or a
			// publish by hand does not cross this one.
			c, err := q.AutoReleaseClass(ctx, dbq.AutoReleaseClassParams{ID: d.ClassID, OrgID: d.OrgID})
			if err == pgx.ErrNoRows {
				return nil
			}
			if err != nil {
				return err
			}
			ids, err := q.AutoReleaseQuizIDs(ctx, dbq.AutoReleaseQuizIDsParams{ClassID: c.ID, OrgID: c.OrgID, Now: now})
			if err != nil {
				return err
			}
			ready, err := s.checkArmed(ctx, q, c, now)
			if err != nil {
				return err
			}
			ids = append(ids, ready...)
			if len(ids) == 0 {
				return nil
			}
			done, err := s.publish(ctx, tx, c, ids, nil, now)
			if err != nil {
				return err
			}
			return done.tell(ctx, q, c.ID)
		})
		if err != nil {
			slog.ErrorContext(ctx, "grading: automatic release failed", "class", d.ClassID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

// checkArmed checks the armed manual columns of c due at now (UX11-T01s),
// c's row locked: it answers the complete ones, for the caller to publish
// (which clears their mark), and clears the others' mark: they wait for
// their next write. Complete is every cell graded or excused: readiness
// ready and no blank, even one counting 0 past the column's date. One
// gradebook computed, whatever the number of columns.
func (s *Service) checkArmed(ctx context.Context, q *dbq.Queries, c dbq.Class, now time.Time) ([]uuid.UUID, error) {
	armed, err := q.ArmedColumnIDs(ctx, dbq.ArmedColumnIDsParams{ClassID: c.ID, OrgID: c.OrgID, Now: now})
	if err != nil || len(armed) == 0 {
		return nil, err
	}
	book, err := LoadBook(ctx, q, c, now)
	if err != nil {
		return nil, err
	}
	cols := make(map[uuid.UUID]BookColumnView, len(book.Columns))
	for _, col := range book.Columns {
		cols[col.ID] = col
	}
	var ready []uuid.UUID
	for _, id := range armed {
		col, ok := cols[id]
		if ok && col.ReplacesID == nil && col.Readiness == ReadinessReady && col.Missing == 0 {
			ready = append(ready, id)
			continue
		}
		if err := q.SetGradesAutoAt(ctx, dbq.SetGradesAutoAtParams{At: nil, ID: id, OrgID: c.OrgID}); err != nil {
			return nil, err
		}
	}
	return ready, nil
}
