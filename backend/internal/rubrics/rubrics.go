// Package rubrics serves the professor's rubric library (M5-T03a): grading
// grids of criteria × levels with points. A rubric belongs to the professor's
// account, not to an org, like a course, so one rubric serves classes in
// several orgs. Attaching one to an assessment or a question (M5-T03b) copies
// it, so a rubric may be edited or deleted at any time. Spec:
// docs/specs/rubrics.md.
package rubrics

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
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
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Bounds of a rubric (docs/specs/rubrics.md).
const (
	MaxRubrics          = 200
	MaxTitle            = 200
	MaxDescription      = 2000
	MaxCriteria         = 20
	MaxCriterionTitle   = 200
	MaxCriterionDesc    = 1000
	MaxLevels           = 10
	MaxLevelTitle       = 100
	MaxLevelDescription = 1000
	// MaxPoints bounds one level's points, as a gradebook column's (two
	// decimals at most).
	MaxPoints = 1000
	// bodyLimit: 20 criteria of 10 levels at their longest, in Arabic.
	bodyLimit = 2 << 20
	// copyPrefix starts a duplicate's title.
	copyPrefix = "Copie de "
)

// Service serves the rubric routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Routes registers the professor's rubric routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/rubrics", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/rubrics", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET /app/rubrics/{id}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/rubrics/{id}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("DELETE /app/rubrics/{id}", authz.Professor, s.run(authz.Delete, s.remove))
	reg.Handle("POST /app/rubrics/{id}/duplicate", authz.Professor, s.run(authz.Create, s.duplicate))
	// UX12-T05s: built-in templates, importing from a course or a CSV.
	reg.Handle("GET /app/rubrics/templates", authz.Professor, s.run(authz.Read, s.templates))
	reg.Handle("POST /app/rubrics/from-template", authz.Professor, s.run(authz.Create, s.fromTemplate))
	reg.Handle("GET /app/rubrics/import/course/{courseId}", authz.Professor, s.run(authz.Read, s.courseRubrics))
	reg.Handle("POST /app/rubrics/import/course", authz.Professor, s.run(authz.Create, s.importCourse))
	reg.Handle("POST /app/rubrics/import/csv", authz.Professor, s.run(authz.Create, s.importCSV))
}

// Level is one level of a criterion.
type Level struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Points      float64   `json:"points"`
}

// Criterion is one criterion of a rubric, its levels in display order.
type Criterion struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Levels      []Level   `json:"levels"`
}

// MaxOf is a criterion's most points: its highest level's.
func (c Criterion) MaxOf() float64 {
	m := 0.0
	for _, l := range c.Levels {
		m = math.Max(m, l.Points)
	}
	return m
}

// Total is a rubric's most points: the sum of its criteria's, two decimals.
func Total(cs []Criterion) float64 {
	t := 0.0
	for _, c := range cs {
		t += c.MaxOf()
	}
	return math.Round(t*100) / 100
}

// View is one rubric as the API returns it.
type View struct {
	ID          uuid.UUID   `json:"id"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Criteria    []Criterion `json:"criteria"`
	TotalPoints float64     `json:"total_points"`
	Rev         int32       `json:"rev"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// Summary is a rubric in the list.
type Summary struct {
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	CriteriaCount int       `json:"criteria_count"`
	// LevelCount is the most levels a criterion has (UX12-T05s).
	LevelCount  int       `json:"level_count"`
	TotalPoints float64   `json:"total_points"`
	UpdatedAt   time.Time `json:"updated_at"`
	Uses        Uses      `json:"uses"`
}

// levelCount is the most levels one of cs has.
func levelCount(cs []Criterion) int {
	n := 0
	for _, c := range cs {
		n = max(n, len(c.Levels))
	}
	return n
}

func decodeCriteria(raw []byte) ([]Criterion, error) {
	var cs []Criterion
	if err := json.Unmarshal(raw, &cs); err != nil {
		return nil, fmt.Errorf("rubric criteria: %w", err)
	}
	return cs, nil
}

func view(x dbq.Rubric) (View, error) {
	cs, err := decodeCriteria(x.Criteria)
	if err != nil {
		return View{}, err
	}
	return View{ID: x.ID, Title: x.Title, Description: x.Description, Criteria: cs, TotalPoints: Total(cs), Rev: x.Rev,
		CreatedAt: x.CreatedAt, UpdatedAt: x.UpdatedAt}, nil
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// run checks that the actor may act on its own rubrics, then runs h in the
// professor's scope (read-only for reads; owner RLS backs the owner_id
// filter every query carries). Mirrors the courses.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OwnedData, OwnerID: a.AccountID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

// levelIn and criterionIn are the body's: an id may be left out (a new one).
type levelIn struct {
	ID          *uuid.UUID `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Points      *float64   `json:"points"`
}

type criterionIn struct {
	ID          *uuid.UUID `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Levels      []levelIn  `json:"levels"`
}

// input is the body of create and update (rev: update only).
type input struct {
	Rev         *int32        `json:"rev"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Criteria    []criterionIn `json:"criteria"`
}

// oneLine trims s and reports whether it has 1 to max characters and no
// control or format character (bidi overrides such as U+202E).
func oneLine(s string, max int) (string, bool) {
	s = strings.TrimSpace(s)
	ok := s != "" && utf8.RuneCountInString(s) <= max &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
	return s, ok
}

// text trims s (CRLF as LF) and reports whether it has at most max
// characters and no control character but newline and tab.
func text(s string, max int) (string, bool) {
	s = strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s))
	ok := utf8.RuneCountInString(s) <= max &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
	return s, ok
}

// ValidPoints: 0 to MaxPoints, two decimals at most (the gradebook's rule).
func ValidPoints(p float64) bool {
	return !math.IsNaN(p) && !math.IsInf(p, 0) && p >= 0 && p <= MaxPoints && math.Abs(p*100-math.Round(p*100)) < 1e-6
}

// at names a position in an error message (1-based).
func at(i int) string { return fmt.Sprint(i + 1) }

// check validates and normalizes the body: the stored criteria, ids given to
// the new ones. Each refusal is a 400 with a stable code.
func (in *input) check() ([]Criterion, error) {
	var ok bool
	if in.Title, ok = oneLine(in.Title, MaxTitle); !ok {
		return nil, httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	if in.Description, ok = text(in.Description, MaxDescription); !ok {
		return nil, httpx.BadRequest("invalid_description", "the description has at most 2000 characters")
	}
	if len(in.Criteria) < 1 || len(in.Criteria) > MaxCriteria {
		return nil, httpx.BadRequest("invalid_criteria", "a rubric has 1 to 20 criteria")
	}
	seen := map[uuid.UUID]bool{}
	id := func(p *uuid.UUID) (uuid.UUID, error) {
		if p == nil || *p == uuid.Nil {
			return db.NewID(), nil
		}
		if seen[*p] {
			return uuid.Nil, httpx.BadRequest("duplicate_id", "two criteria or levels share an id")
		}
		seen[*p] = true
		return *p, nil
	}
	out := make([]Criterion, 0, len(in.Criteria))
	for i, c := range in.Criteria {
		var x Criterion
		var err error
		if x.ID, err = id(c.ID); err != nil {
			return nil, err
		}
		if x.Title, ok = oneLine(c.Title, MaxCriterionTitle); !ok {
			return nil, httpx.BadRequest("invalid_criterion_title", "criterion "+at(i)+": a title of 1 to 200 characters is required")
		}
		if x.Description, ok = text(c.Description, MaxCriterionDesc); !ok {
			return nil, httpx.BadRequest("invalid_criterion_description", "criterion "+at(i)+": the description has at most 1000 characters")
		}
		if len(c.Levels) < 1 || len(c.Levels) > MaxLevels {
			return nil, httpx.BadRequest("invalid_levels", "criterion "+at(i)+": a criterion has 1 to 10 levels")
		}
		x.Levels = make([]Level, 0, len(c.Levels))
		for j, l := range c.Levels {
			var y Level
			if y.ID, err = id(l.ID); err != nil {
				return nil, err
			}
			where := "criterion " + at(i) + ", level " + at(j)
			if y.Title, ok = oneLine(l.Title, MaxLevelTitle); !ok {
				return nil, httpx.BadRequest("invalid_level_title", where+": a title of 1 to 100 characters is required")
			}
			if y.Description, ok = text(l.Description, MaxLevelDescription); !ok {
				return nil, httpx.BadRequest("invalid_level_description", where+": the description has at most 1000 characters")
			}
			if l.Points == nil || !ValidPoints(*l.Points) {
				return nil, httpx.BadRequest("invalid_points", where+": points are from 0 to 1000, with two decimals at most")
			}
			y.Points = math.Round(*l.Points*100) / 100
			if y.Points == 0 {
				y.Points = 0 // -0 as 0: the unchanged-save check compares the encoded document
			}
			x.Levels = append(x.Levels, y)
		}
		out = append(out, x)
	}
	return out, nil
}

func rubricID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func notFoundIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func respond(w http.ResponseWriter, status int, x dbq.Rubric) error {
	v, err := view(x)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, map[string]View{"rubric": v})
}

// list answers GET /app/rubrics: the professor's whole library (at most
// MaxRubrics), most recently updated first, each with its uses.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	rows, err := q.ListRubrics(r.Context(), a.AccountID)
	if err != nil {
		return err
	}
	uses, err := libraryUses(r.Context(), q, a)
	if err != nil {
		return err
	}
	out := struct {
		Rubrics []Summary `json:"rubrics"`
	}{Rubrics: make([]Summary, 0, len(rows))}
	for _, x := range rows {
		cs, err := decodeCriteria(x.Criteria)
		if err != nil {
			return err
		}
		u := Uses{Recent: []UseLabel{}}
		if p := uses[x.ID]; p != nil {
			u = *p
		}
		out.Rubrics = append(out.Rubrics, Summary{ID: x.ID, Title: x.Title, CriteriaCount: len(cs), LevelCount: levelCount(cs), TotalPoints: Total(cs),
			UpdatedAt: x.UpdatedAt, Uses: u})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// insert stores a new rubric of the actor's under the library's cap (409
// too_many_rubrics), audited rubric.created (meta: ids only, never the
// title: free text).
func insert(r *http.Request, a auth.Actor, q *dbq.Queries, title, description string, cs []Criterion, meta map[string]any) (dbq.Rubric, error) {
	ctx := r.Context()
	if err := q.LockRubricCreate(ctx, "rubrics:"+a.AccountID.String()); err != nil {
		return dbq.Rubric{}, err
	}
	n, err := q.CountRubrics(ctx, a.AccountID)
	if err != nil {
		return dbq.Rubric{}, err
	}
	if n >= MaxRubrics {
		return dbq.Rubric{}, httpx.Conflict("too_many_rubrics", "you have 200 rubrics, the most there may be")
	}
	raw, err := json.Marshal(cs)
	if err != nil {
		return dbq.Rubric{}, err
	}
	x, err := q.CreateRubric(ctx, dbq.CreateRubricParams{ID: db.NewID(), OwnerID: a.AccountID, Title: title, Description: description, Criteria: raw})
	if err != nil {
		return dbq.Rubric{}, err
	}
	if err := audit.Platform(ctx, q, a, "rubric.created", "rubric", x.ID, meta); err != nil {
		return dbq.Rubric{}, err
	}
	return x, nil
}

// create answers POST /app/rubrics {title, description, criteria}: 201
// {rubric}.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	if in.Rev != nil {
		return httpx.BadRequest("bad_request", "rev is for an update")
	}
	cs, err := in.check()
	if err != nil {
		return err
	}
	x, err := insert(r, a, q, in.Title, in.Description, cs, nil)
	if err != nil {
		return err
	}
	return respond(w, http.StatusCreated, x)
}

// update answers PUT /app/rubrics/{id} {rev, title, description, criteria}:
// the whole document replaces the stored one. rev is the revision edited
// from; another is 409 rubric_changed with the stored rubric. A save that
// changes nothing writes nothing (rev kept, no audit row).
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := rubricID(r)
	if err != nil {
		return err
	}
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	if in.Rev == nil {
		return httpx.BadRequest("invalid_rev", "rev is required")
	}
	cs, err := in.check()
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := q.GetRubricForUpdate(ctx, dbq.GetRubricForUpdateParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if *in.Rev != cur.Rev {
		v, err := view(cur)
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		return httpx.JSON(w, http.StatusConflict, map[string]any{
			"error":  map[string]string{"code": "rubric_changed", "message": "the rubric changed since you opened it (another tab?)"},
			"rubric": v,
		})
	}
	raw, err := json.Marshal(cs)
	if err != nil {
		return err
	}
	before, err := decodeCriteria(cur.Criteria)
	if err != nil {
		return err
	}
	stored, err := json.Marshal(before)
	if err != nil {
		return err
	}
	if in.Title == cur.Title && in.Description == cur.Description && bytes.Equal(raw, stored) {
		return respond(w, http.StatusOK, cur)
	}
	x, err := q.UpdateRubric(ctx, dbq.UpdateRubricParams{ID: id, OwnerID: a.AccountID, Title: in.Title, Description: in.Description, Criteria: raw})
	if err != nil {
		return err
	}
	if err := audit.Platform(ctx, q, a, "rubric.updated", "rubric", id, map[string]any{"rev": x.Rev}); err != nil {
		return err
	}
	return respond(w, http.StatusOK, x)
}

// remove answers DELETE /app/rubrics/{id}: 204. Attached copies (M5-T03b)
// are snapshots, so a rubric goes at any time.
func (s *Service) remove(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := rubricID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.DeleteRubric(ctx, dbq.DeleteRubricParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Platform(ctx, q, a, "rubric.deleted", "rubric", id, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// duplicate answers POST /app/rubrics/{id}/duplicate (no body): 201 {rubric},
// a copy titled "Copie de …" (cut to the title's bound) with new ids, under
// the library's cap. Audited rubric.created with copied_from.
func (s *Service) duplicate(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := rubricID(r)
	if err != nil {
		return err
	}
	src, err := q.GetRubric(r.Context(), dbq.GetRubricParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	cs, err := decodeCriteria(src.Criteria)
	if err != nil {
		return err
	}
	cs = withNewIDs(cs)
	title := []rune(copyPrefix + src.Title)
	if len(title) > MaxTitle {
		title = title[:MaxTitle]
	}
	x, err := insert(r, a, q, strings.TrimSpace(string(title)), src.Description, cs, map[string]any{"copied_from": src.ID})
	if err != nil {
		return err
	}
	return respond(w, http.StatusCreated, x)
}
