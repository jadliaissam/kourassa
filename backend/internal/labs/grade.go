package labs

// Lab grade (M4-T07): a lab may be graded /20 in one of the class's
// categories. Its grade is a manual column of the gradebook (kind manual, 20
// points) that names the lab (assessments.lab_id): typing a grade (the
// gradebook's cell route, from the gradebook or the lab's grid), overrides,
// publication and withdrawal, rattrapage, the class's numbers, the export
// and the student's Grades tab are the manual column's, unchanged. The lab
// only creates the column, moves it to another category, keeps its title
// the lab's, and removes it while it holds nothing. The column's date is the
// lab's end (grading.labDue). Spec: docs/specs/labs.md (Lab grade).

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Grade is a graded lab's column: its id in the gradebook, its category
// (null: shown, not counted) and its publication (null: a draft).
type Grade struct {
	ColumnID    uuid.UUID  `json:"column_id"`
	CategoryID  *uuid.UUID `json:"category_id"`
	PublishedAt *time.Time `json:"published_at"`
}

// setGrade answers PUT /app/classes/{id}/labs/{lid}/grade {category_id}:
// {lab}. The lab is graded /20 in that category (null: none): its column is
// created, or moved to the category. Any lab state. The same category again
// writes nothing. 400 invalid_category; 409 too_many past the gradebook's
// manual columns.
func (s *Service) setGrade(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		CategoryID *uuid.UUID `json:"category_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if in.CategoryID != nil {
		ok, err := q.GradeCategoryExists(ctx, dbq.GradeCategoryExistsParams{ID: *in.CategoryID, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if !ok {
			return httpx.BadRequest("invalid_category", "category_id is not one of the class's categories")
		}
	}
	col, err := q.LockLabColumn(ctx, dbq.LockLabColumnParams{LabID: &x.ID, ClassID: c.ID, OrgID: c.OrgID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		n, err := q.CountManualColumns(ctx, dbq.CountManualColumnsParams{ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if int(n) >= grading.MaxManualColumns {
			return httpx.Conflict("too_many", "a class has at most 100 manual columns")
		}
		id := db.NewID()
		if err := q.CreateLabColumn(ctx, dbq.CreateLabColumnParams{ID: id, OrgID: c.OrgID, ClassID: c.ID, Title: x.Title,
			CategoryID: in.CategoryID, LabID: &x.ID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.graded", "lab", x.ID, map[string]any{"assessment": id, "category": in.CategoryID}); err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		n, err := q.SetLabColumnCategory(ctx, dbq.SetLabColumnCategoryParams{ID: col.ID, LabID: &x.ID, OrgID: c.OrgID, CategoryID: in.CategoryID})
		if err != nil {
			return err
		}
		if n > 0 {
			if err := audit.Org(ctx, q, a, c.OrgID, "lab.graded", "lab", x.ID, map[string]any{"assessment": col.ID, "category": in.CategoryID}); err != nil {
				return err
			}
		}
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// removeGrade answers DELETE /app/classes/{id}/labs/{lid}/grade: {lab}, the
// lab no longer graded: its column goes, only while it holds no grade and
// no override (409 has_grades) and has no rattrapage column (409
// has_rattrapage). An ungraded lab: nothing changes.
func (s *Service) removeGrade(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if err := ungrade(r, a, q, c, x.ID); err != nil {
		return err
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// ungrade removes the lab's column while it holds nothing (409 has_grades,
// has_rattrapage); no column: nothing.
func ungrade(r *http.Request, a auth.Actor, q *dbq.Queries, c dbq.Class, lab uuid.UUID) error {
	ctx := r.Context()
	col, err := q.LockLabColumn(ctx, dbq.LockLabColumnParams{LabID: &lab, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	held, err := q.LabColumnHasEntries(ctx, dbq.LabColumnHasEntriesParams{ID: col.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if held {
		return httpx.Conflict("has_grades", "the lab's column holds grades: remove them in the gradebook first")
	}
	has, err := q.ColumnHasRattrapage(ctx, dbq.ColumnHasRattrapageParams{AssessmentID: &col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if has {
		return httpx.Conflict("has_rattrapage", "the lab's column has a rattrapage column: delete it first")
	}
	if _, err := q.DeleteLabColumn(ctx, dbq.DeleteLabColumnParams{ID: col.ID, LabID: &lab, OrgID: c.OrgID}); err != nil {
		return err
	}
	return audit.Org(ctx, q, a, c.OrgID, "lab.ungraded", "lab", lab, map[string]any{"assessment": col.ID})
}
