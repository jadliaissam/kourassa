package grading

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of a class's categories.
const (
	MaxCategories = 12
	MaxNameLen    = 60
)

// Service serves a class's grading rules on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
	// baseURL (PUBLIC_BASE_URL) builds the link in the grade email.
	baseURL string
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithBaseURL sets the site's address for the link in the grade email.
func (s *Service) WithBaseURL(u string) *Service { s.baseURL = u; return s }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// Routes registers the professor's grading routes (M3-T04), the gradebook's
// read (M3-T13) and its writes (M3-T14), and the student's grades with the
// professor's view of one student (M3-T17).
func (s *Service) Routes(reg *authz.Registry) {
	s.studentRoutes(reg)
	reg.Handle("GET /app/classes/{id}/gradebook", authz.Professor, s.run(authz.Read, s.gradebook))
	reg.Handle("GET /app/classes/{id}/gradebook/export", authz.Professor, s.export)
	reg.Handle("POST /app/classes/{id}/gradebook/columns", authz.Professor, s.run(authz.Create, s.createColumn))
	reg.Handle("PUT /app/classes/{id}/gradebook/columns/{aid}", authz.Professor, s.run(authz.Update, s.updateColumn))
	reg.Handle("DELETE /app/classes/{id}/gradebook/columns/{aid}", authz.Professor, s.run(authz.Delete, s.deleteColumn))
	reg.Handle("PUT /app/classes/{id}/gradebook/columns/{aid}/excluded", authz.Professor, s.run(authz.Update, s.setExcluded))
	reg.Handle("PUT /app/classes/{id}/gradebook/columns/{aid}/grades/{mid}", authz.Professor, s.run(authz.Update, s.setGrade))
	reg.Handle("PUT /app/classes/{id}/gradebook/columns/{aid}/overrides/{mid}", authz.Professor, s.run(authz.Update, s.setOverride))
	reg.Handle("DELETE /app/classes/{id}/gradebook/columns/{aid}/overrides/{mid}", authz.Professor, s.run(authz.Delete, s.removeOverride))
	reg.Handle("POST /app/classes/{id}/gradebook/publish", authz.Professor, s.publishRoute)
	reg.Handle("POST /app/classes/{id}/gradebook/unpublish", authz.Professor, s.unpublishRoute)
	reg.Handle("POST /app/classes/{id}/gradebook/finalize", authz.Professor, s.run(authz.Update, s.finalizeRoute(true)))
	reg.Handle("POST /app/classes/{id}/gradebook/unfinalize", authz.Professor, s.run(authz.Update, s.finalizeRoute(false)))
	reg.Handle("GET /app/classes/{id}/grading", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/classes/{id}/grading", authz.Professor, s.run(authz.Update, s.setConfig))
	reg.Handle("POST /app/classes/{id}/grade-categories", authz.Professor, s.run(authz.Create, s.createCategory))
	reg.Handle("PUT /app/classes/{id}/grade-categories/order", authz.Professor, s.run(authz.Update, s.reorderCategories))
	reg.Handle("PUT /app/classes/{id}/grade-categories/{cid}", authz.Professor, s.run(authz.Update, s.updateCategory))
	reg.Handle("DELETE /app/classes/{id}/grade-categories/{cid}", authz.Professor, s.run(authz.Delete, s.deleteCategory))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

// Rules is a class's grading config as the API returns it.
type Rules struct {
	Scale          int     `json:"scale"`
	PassMark       float64 `json:"pass_mark"`
	RattrapageRule string  `json:"rattrapage_rule"`
	FinalRounding  float64 `json:"final_rounding"`
	GradeRelease   string  `json:"grade_release"`
}

// Category is a grade category as the API returns it. Share is its part of
// the final grade when every category counts (Shares).
type Category struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Weight   float64   `json:"weight"`
	Share    float64   `json:"share"`
	Position int32     `json:"position"`
	// DropLowest: the lowest N counted cells of a student that the
	// category's average leaves out (M10-T05); 0 by default.
	DropLowest int       `json:"drop_lowest"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// View is the answer of every grading route.
type View struct {
	Rules      Rules      `json:"rules"`
	Categories []Category `json:"categories"`
}

func rulesOf(c dbq.Class) Rules {
	cfg := ParseConfig(c.GradingConfig)
	return Rules{Scale: cfg.Scale, PassMark: cfg.PassMark, RattrapageRule: cfg.RattrapageRule, FinalRounding: cfg.FinalRounding, GradeRelease: c.GradeRelease}
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// view writes the class's rules and categories.
func view(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, status int) error {
	rows, err := q.ListGradeCategories(r.Context(), dbq.ListGradeCategoriesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	weights := make([]float64, len(rows))
	for i, x := range rows {
		weights[i] = x.Weight
	}
	shares := Shares(weights, nil)
	out := View{Rules: rulesOf(c), Categories: make([]Category, 0, len(rows))}
	for i, x := range rows {
		out.Categories = append(out.Categories, Category{ID: x.ID, Name: x.Name, Weight: x.Weight, Share: shares[i], Position: x.Position, DropLowest: int(x.DropLowest), UpdatedAt: x.UpdatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, out)
}

// get answers GET /app/classes/{id}/grading: {rules, categories}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	c, err := classes.Owned(r.Context(), q, a, id)
	if err != nil {
		return err
	}
	return view(w, r, q, c, http.StatusOK)
}

// setConfig answers PUT /app/classes/{id}/grading {pass_mark,
// rattrapage_rule, final_rounding, grade_release}: 200 {rules, categories}.
// A save that changes nothing writes nothing.
func (s *Service) setConfig(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		PassMark       *float64 `json:"pass_mark"`
		RattrapageRule string   `json:"rattrapage_rule"`
		FinalRounding  *float64 `json:"final_rounding"`
		GradeRelease   string   `json:"grade_release"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	switch {
	case in.PassMark == nil || !ValidPassMark(*in.PassMark):
		return httpx.BadRequest("invalid_pass_mark", "the pass mark is more than 0 and at most 20, with two decimals at most")
	case !slices.Contains(RattrapageRules, in.RattrapageRule):
		return httpx.BadRequest("invalid_rattrapage_rule", "rattrapage_rule is best_of_two, replace_exam, capped_at_pass or average_of_two")
	case in.FinalRounding == nil || !slices.Contains(Roundings, *in.FinalRounding):
		return httpx.BadRequest("invalid_rounding", "final_rounding is 0, 0.25, 0.5 or 1")
	case !slices.Contains(ReleaseModes, in.GradeRelease):
		return httpx.BadRequest("invalid_grade_release", "grade_release is manual or auto")
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	before := rulesOf(c)
	after := Rules{Scale: Scale, PassMark: *in.PassMark, RattrapageRule: in.RattrapageRule, FinalRounding: *in.FinalRounding, GradeRelease: in.GradeRelease}
	var changed []string
	add := func(diff bool, name string) {
		if diff {
			changed = append(changed, name)
		}
	}
	add(before.PassMark != after.PassMark, "pass_mark")
	add(before.RattrapageRule != after.RattrapageRule, "rattrapage_rule")
	add(before.FinalRounding != after.FinalRounding, "final_rounding")
	add(before.GradeRelease != after.GradeRelease, "grade_release")
	if len(changed) > 0 {
		raw, err := json.Marshal(Config{Scale: Scale, PassMark: after.PassMark, RattrapageRule: after.RattrapageRule, FinalRounding: after.FinalRounding})
		if err != nil {
			return err
		}
		if c, err = q.SetClassGrading(ctx, dbq.SetClassGradingParams{ID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID, GradeRelease: after.GradeRelease, GradingConfig: raw}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.grading_updated", "class", c.ID, map[string]any{"changed": changed}); err != nil {
			return err
		}
		// The automatic release of manual columns (UX11-T01s): switched on,
		// the class's draft manual columns are checked AutoSettle from now;
		// switched off, their checks go.
		if before.GradeRelease != after.GradeRelease {
			if err := classes.SyncAutoRelease(ctx, q, c, s.now()); err != nil {
				return err
			}
		}
	}
	return view(w, r, q, c, http.StatusOK)
}

type categoryInput struct {
	Name   string   `json:"name"`
	Weight *float64 `json:"weight"`
	// DropLowest: absent is 0 on create and keeps the stored value on update. At most the category's columns less one
	// (checked against the stored columns on save).
	DropLowest *int `json:"drop_lowest"`
}

func (in *categoryInput) check() error {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Name == "" || utf8.RuneCountInString(in.Name) > MaxNameLen ||
		strings.ContainsFunc(in.Name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return httpx.BadRequest("invalid_name", "a name of 1 to 60 characters is required")
	}
	if in.Weight == nil || !ValidWeight(*in.Weight) {
		return httpx.BadRequest("invalid_weight", "a weight is more than 0 and at most 1000, with two decimals at most")
	}
	if in.DropLowest != nil && (*in.DropLowest < 0 || *in.DropLowest > MaxCategoryColumns) {
		return httpx.BadRequest("invalid_drop_lowest", "drop_lowest is a whole number from 0 up to the category's columns less one")
	}
	// As stored: two decimals.
	*in.Weight = math.Round(*in.Weight*100) / 100
	return nil
}

// MaxCategoryColumns bounds drop_lowest before the columns are counted: a
// class has 200 quizzes at most and a few hundred columns.
const MaxCategoryColumns = 500

// dropFits checks drop_lowest against the category's columns: at most their
// number less one (so one cell at least counts); a category with no column
// or one accepts 0 only. The engine caps per student anyway (Compute).
func dropFits(r *http.Request, q *dbq.Queries, c dbq.Class, cat uuid.UUID, drop int) error {
	if drop == 0 {
		return nil
	}
	n, err := q.CountCategoryColumns(r.Context(), dbq.CountCategoryColumnsParams{CategoryID: &cat, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if drop > int(n)-1 {
		return httpx.BadRequest("invalid_drop_lowest", "drop_lowest is at most the category's columns less one")
	}
	return nil
}

func nameFree(r *http.Request, q *dbq.Queries, c dbq.Class, name string, except uuid.UUID) error {
	taken, err := q.GradeCategoryNameTaken(r.Context(), dbq.GradeCategoryNameTakenParams{ClassID: c.ID, OrgID: c.OrgID, Name: name, ExceptID: except})
	if err != nil {
		return err
	}
	if taken {
		return httpx.Conflict("name_taken", "the class already has a category with this name")
	}
	return nil
}

// createCategory answers POST /app/classes/{id}/grade-categories {name,
// weight}: 201 {rules, categories}, the new one last. 409 name_taken,
// too_many.
func (s *Service) createCategory(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in categoryInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	n, err := q.CountGradeCategories(ctx, dbq.CountGradeCategoriesParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if int(n) >= MaxCategories {
		return httpx.Conflict("too_many", "a class has at most 12 categories")
	}
	if err := nameFree(r, q, c, in.Name, uuid.Nil); err != nil {
		return err
	}
	// A new category has no column yet: only 0 fits.
	if in.DropLowest != nil && *in.DropLowest != 0 {
		return httpx.BadRequest("invalid_drop_lowest", "a new category has no column yet: drop_lowest is 0")
	}
	cat := db.NewID()
	if err := q.CreateGradeCategory(ctx, dbq.CreateGradeCategoryParams{ID: cat, OrgID: c.OrgID, ClassID: c.ID, Name: in.Name, Weight: *in.Weight, Position: n, DropLowest: 0}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.grade_category_created", "class", c.ID, map[string]any{"category": cat, "weight": *in.Weight}); err != nil {
		return err
	}
	return view(w, r, q, c, http.StatusCreated)
}

// updateCategory answers PUT /app/classes/{id}/grade-categories/{cid}
// {name, weight}: 200 {rules, categories}; an unchanged save writes nothing.
func (s *Service) updateCategory(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in categoryInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.check(); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	cid, err := pathID(r, "cid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	cur, err := q.GetGradeCategoryForUpdate(ctx, dbq.GetGradeCategoryForUpdateParams{ID: cid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		return err
	}
	if err := nameFree(r, q, c, in.Name, cid); err != nil {
		return err
	}
	// Absent keeps the stored value; the bound is checked only on a change,
	// so a stale value never blocks a rename or a reweigh.
	drop := int(cur.DropLowest)
	if in.DropLowest != nil {
		drop = *in.DropLowest
	}
	if drop != int(cur.DropLowest) {
		if err := dropFits(r, q, c, cid, drop); err != nil {
			return err
		}
	}
	n, err := q.UpdateGradeCategory(ctx, dbq.UpdateGradeCategoryParams{ID: cid, ClassID: c.ID, OrgID: c.OrgID, Name: in.Name, Weight: *in.Weight, DropLowest: int32(drop)})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "class.grade_category_updated", "class", c.ID, map[string]any{"category": cid, "weight": *in.Weight, "drop_lowest": drop}); err != nil {
			return err
		}
	}
	return view(w, r, q, c, http.StatusOK)
}

// reorderCategories answers PUT /app/classes/{id}/grade-categories/order
// {ids}: the class's categories in that order; ids must be exactly them (400
// invalid_order).
func (s *Service) reorderCategories(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	current, err := q.GradeCategoryIDs(ctx, dbq.GradeCategoryIDsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	given, have := slices.Clone(in.IDs), slices.Clone(current)
	cmp := func(x, y uuid.UUID) int { return strings.Compare(x.String(), y.String()) }
	slices.SortFunc(given, cmp)
	slices.SortFunc(have, cmp)
	if len(given) == 0 || !slices.Equal(given, have) {
		return httpx.BadRequest("invalid_order", "ids must be exactly the class's categories, each once")
	}
	n, err := q.ReorderGradeCategories(ctx, dbq.ReorderGradeCategoriesParams{Ids: in.IDs, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "class.grade_categories_reordered", "class", c.ID, map[string]any{"moved": n}); err != nil {
			return err
		}
	}
	return view(w, r, q, c, http.StatusOK)
}

// deleteCategory answers DELETE /app/classes/{id}/grade-categories/{cid}:
// 200 {rules, categories}, the ones after it moved up. From M3-T05 a
// category that holds assessments is refused (409 category_in_use).
func (s *Service) deleteCategory(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	cid, err := pathID(r, "cid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	x, err := q.GetGradeCategoryForUpdate(ctx, dbq.GetGradeCategoryForUpdateParams{ID: cid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		}
		return err
	}
	used, err := q.GradeCategoryInUse(ctx, dbq.GradeCategoryInUseParams{CategoryID: &cid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if used {
		return httpx.Conflict("category_in_use", "quizzes of the class are in this category: move them first")
	}
	if n, err := q.DeleteGradeCategory(ctx, dbq.DeleteGradeCategoryParams{ID: cid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := q.CloseGradeCategoryGap(ctx, dbq.CloseGradeCategoryGapParams{ClassID: c.ID, OrgID: c.OrgID, Position: x.Position}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.grade_category_deleted", "class", c.ID, map[string]any{"category": cid}); err != nil {
		return err
	}
	return view(w, r, q, c, http.StatusOK)
}
