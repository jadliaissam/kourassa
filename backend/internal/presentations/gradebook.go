package presentations

// The gradebook link (PR-T05, docs/specs/presentations.md, "Gradebook"): a
// presentation may feed a manual column of its class's gradebook, over 20
// points. Several presentations may feed one column (one "Exposés" column
// for every group). The gradebook reads each assigned student's cell from
// the presentation's marks (internal/grading, LoadBook): the column's
// final switch, publication, overrides and rattrapage are the gradebook's,
// unchanged.

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// GradeLink is the gradebook column a presentation feeds.
type GradeLink struct {
	ColumnID   uuid.UUID  `json:"column_id"`
	Title      string     `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
	// FinalAt: when the column's marks were added to the gradebook (counted
	// in the averages); null: provisional.
	FinalAt *time.Time `json:"final_at"`
	// PublishedAt: when the column was published to the students; null: a
	// draft. Apart from the presentation's own marks publication.
	PublishedAt *time.Time `json:"published_at"`
	// Presentations: how many presentations feed the column, this one
	// included.
	Presentations int `json:"presentations"`
}

// links reads the class's presentation columns by id (one statement).
func links(ctx context.Context, q *dbq.Queries, org, class uuid.UUID) (map[uuid.UUID]GradeLink, error) {
	xs, err := q.PresentationGradeColumns(ctx, dbq.PresentationGradeColumnsParams{ClassID: class, OrgID: org})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]GradeLink, len(xs))
	for _, x := range xs {
		out[x.ID] = GradeLink{ColumnID: x.ID, Title: x.Title, CategoryID: x.CategoryID, FinalAt: x.GradesFinalAt,
			PublishedAt: x.GradesPublishedAt, Presentations: int(x.Presentations)}
	}
	return out, nil
}

// gradeInput is the body of PUT …/{pid}/gradebook: either an existing
// presentation column of the class (column_id), or a new column (title,
// default the presentation's; category_id, null: none).
type gradeInput struct {
	ColumnID   *uuid.UUID `json:"column_id"`
	Title      *string    `json:"title"`
	CategoryID *uuid.UUID `json:"category_id"`
}

// setGradebook answers PUT /app/classes/{id}/presentations/{pid}/gradebook
// {column_id} or {title, category_id}: 200 {presentation}. With column_id,
// the presentation feeds that column, one of the class's presentation
// columns (400 invalid_column otherwise); without, a new manual column over
// 20, provisional and a draft (409 too_many past the gradebook's manual
// columns). A column the presentation fed before and that nothing else
// feeds goes, while it holds no override (409 has_grades) and has no
// rattrapage (409 has_rattrapage). The same column again writes nothing.
// Audited presentation.gradebook_linked.
func (s *Service) setGradebook(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in gradeInput
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var to uuid.UUID
	if in.ColumnID != nil {
		if p.AssessmentID != nil && *p.AssessmentID == *in.ColumnID {
			return answer(w, r, q, c, p.ID, http.StatusOK)
		}
		x, err := q.LockGradebookColumn(ctx, dbq.LockGradebookColumnParams{ID: *in.ColumnID, ClassID: c.ID, OrgID: c.OrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!x.Presentation || x.Kind != grading.KindManual || x.LabID != nil || x.ReplacesAssessmentID != nil)) {
			return httpx.BadRequest("invalid_column", "column_id is not one of the class's presentation columns")
		} else if err != nil {
			return err
		}
		to = x.ID
	} else {
		title := p.Title
		if in.Title != nil {
			t := strings.Join(strings.Fields(*in.Title), " ")
			if t == "" || utf8.RuneCountInString(t) > grading.MaxColumnTitle ||
				strings.ContainsFunc(t, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
				return httpx.BadRequest("invalid_title", "a title of 1 to 200 characters")
			}
			title = t
		}
		if in.CategoryID != nil {
			ok, err := q.GradeCategoryExists(ctx, dbq.GradeCategoryExistsParams{ID: *in.CategoryID, ClassID: c.ID, OrgID: c.OrgID})
			if err != nil {
				return err
			}
			if !ok {
				return httpx.BadRequest("invalid_category", "category_id is not one of the class's categories")
			}
		}
		n, err := q.CountManualColumns(ctx, dbq.CountManualColumnsParams{ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		if int(n) >= grading.MaxManualColumns {
			return httpx.Conflict("too_many", "a class has at most 100 manual columns")
		}
		to = db.NewID()
		if err := q.CreatePresentationColumn(ctx, dbq.CreatePresentationColumnParams{ID: to, OrgID: c.OrgID, ClassID: c.ID, Title: title,
			CategoryID: in.CategoryID}); err != nil {
			return err
		}
	}
	if err := q.SetPresentationColumn(ctx, dbq.SetPresentationColumnParams{ID: p.ID, ClassID: c.ID, OrgID: c.OrgID, AssessmentID: &to}); err != nil {
		return err
	}
	if p.AssessmentID != nil {
		if err := release(ctx, q, c, *p.AssessmentID, false); err != nil {
			return err
		}
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "presentation.gradebook_linked", "presentation", p.ID, map[string]any{"assessment": to, "created": in.ColumnID == nil}); err != nil {
		return err
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// removeGradebook answers DELETE
// /app/classes/{id}/presentations/{pid}/gradebook: 200 {presentation}, no
// longer in the gradebook. The column goes when nothing else feeds it,
// while it holds no override (409 has_grades) and has no rattrapage (409
// has_rattrapage). Not linked: nothing changes. Audited
// presentation.gradebook_unlinked.
func (s *Service) removeGradebook(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, p, err := locked(r, a, q)
	if err != nil {
		return err
	}
	if p.AssessmentID == nil {
		return answer(w, r, q, c, p.ID, http.StatusOK)
	}
	ctx := r.Context()
	if err := q.SetPresentationColumn(ctx, dbq.SetPresentationColumnParams{ID: p.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := release(ctx, q, c, *p.AssessmentID, false); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "presentation.gradebook_unlinked", "presentation", p.ID, map[string]any{"assessment": *p.AssessmentID}); err != nil {
		return err
	}
	return answer(w, r, q, c, p.ID, http.StatusOK)
}

// release deletes column col once no presentation feeds it: refused while
// it holds an override or a grade (409 has_grades) or has a rattrapage (409
// has_rattrapage), or with keep, left as an ordinary manual column then.
// Another presentation still feeding it: it stays.
func release(ctx context.Context, q *dbq.Queries, c dbq.Class, col uuid.UUID, keep bool) error {
	x, err := q.LockGradebookColumn(ctx, dbq.LockGradebookColumnParams{ID: col, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	if n, err := q.CountColumnPresentations(ctx, dbq.CountColumnPresentationsParams{AssessmentID: &x.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if n > 0 {
		return nil
	}
	held, err := q.PresentationColumnHeld(ctx, dbq.PresentationColumnHeldParams{ID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if held && keep {
		return nil
	}
	if held {
		return httpx.Conflict("has_grades", "the column holds overrides: remove them in the gradebook first")
	}
	has, err := q.ColumnHasRattrapage(ctx, dbq.ColumnHasRattrapageParams{AssessmentID: &x.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if has && keep {
		return nil
	}
	if has {
		return httpx.Conflict("has_rattrapage", "the column has a rattrapage column: delete it first")
	}
	_, err = q.DeleteManualColumn(ctx, dbq.DeleteManualColumnParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID})
	return err
}
