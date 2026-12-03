package classes

// Reusing an archived class for a new one (UX12-T03s, docs/specs/classes.md
// "Reuse"): the new class gets the archived class's settings, groups, grade
// categories, engagement and at-risk settings and AI instructions (and its
// class channel when the copied switch is on), a fresh join code, and
// nothing of its students, sessions, work, grades or chat.

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// reuse answers POST /app/classes/{id}/reuse: the body is a create's body
// over the archived source's settings (each key optional: title, course,
// semester and the settings default to the source's). 201 {class}. The
// source must be the actor's own (404) and archived (409
// class_not_archived). One transaction: any failure creates nothing.
func (s *Service) reuse(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	// Locked so the purge (which takes the row first) cannot remove it under the copy.
	src, err := q.GetClassForUpdate(ctx, dbq.GetClassForUpdateParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if src.ArchivedAt == nil {
		return httpx.Conflict("class_not_archived", "only an archived class can be reused")
	}
	in, err := decode(w, r, settingsOf(src))
	if err != nil {
		return err
	}
	course, semester, err := links(ctx, q, a, in)
	if err != nil {
		return err
	}
	newID := db.NewID()
	c, err := withFreshCode(ctx, tx, func(q *dbq.Queries, code string) (dbq.Class, error) {
		return q.CloneClass(ctx, dbq.CloneClassParams{
			ID: newID, SourceID: src.ID, OrgID: a.ActiveOrgID, OwnerID: a.AccountID, CourseID: in.CourseID, SemesterID: in.SemesterID, Title: in.Title,
			JoinCode: code, JoinEnabled: in.JoinEnabled, JoinAutoApprove: in.JoinAutoApprove, ProjectorShowNames: in.ProjectorShowNames,
			DefaultSessionMinutes: in.DefaultSessionMinutes, DefaultLateAfterMinutes: in.DefaultLateAfterMinutes,
			QrStepSeconds: in.QrStepSeconds, GradeRelease: in.GradeRelease,
			AllocatedCoursMinutes: in.AllocatedCoursMinutes, AllocatedTdMinutes: in.AllocatedTdMinutes, AllocatedTpMinutes: in.AllocatedTpMinutes,
		})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if _, err := q.CloneClassGroups(ctx, dbq.CloneClassGroupsParams{ClassID: c.ID, SourceID: src.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if _, err := q.CloneClassGradeCategories(ctx, dbq.CloneClassGradeCategoriesParams{ClassID: c.ID, SourceID: src.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if _, err := q.CloneClassEngagement(ctx, dbq.CloneClassEngagementParams{ClassID: c.ID, SourceID: src.ID, OrgID: c.OrgID, OwnerID: a.AccountID}); err != nil {
		return err
	}
	if _, err := q.CloneClassRisk(ctx, dbq.CloneClassRiskParams{ClassID: c.ID, SourceID: src.ID, OrgID: c.OrgID, OwnerID: a.AccountID}); err != nil {
		return err
	}
	// The class channel exists once its switch is on (chat's own rule).
	if c.ChatClassEnabled {
		if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: &c.ID}); err != nil {
			return err
		}
	}
	if _, err := q.CloneClassAIPrompt(ctx, dbq.CloneClassAIPromptParams{ClassID: c.ID, SourceID: src.ID, OwnerID: a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "class.reused", "class", c.ID, map[string]any{"source": src.ID, "course": c.CourseID, "semester": c.SemesterID}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"class": s.view(c, course, semester)})
}
