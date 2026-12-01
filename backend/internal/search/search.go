// Package search is the professor's global search (UX1-T02s, spec
// docs/specs/search.md): one read that finds, among what the caller already
// reads through the existing screens, students, assignments, quizzes, labs,
// materials and classes whose name matches a query.
package search

import (
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/quizzes"
)

// Query length bounds, in code points, after trimming.
const (
	MinQuery = 3
	MaxQuery = 100
	// PerKind is the most hits of each kind.
	PerKind = 5
)

// Service serves the search.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns the service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// Routes registers the professor's route (the active org only).
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/orgs/{org}/search", authz.Professor, s.search)
}

// StudentHit is a student of one of the caller's classes. ID is the class
// member's (the student's page of that class).
type StudentHit struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	AltName         *string   `json:"alt_name"`
	Email           string    `json:"email"`
	InstitutionalID *string   `json:"institutional_id"`
	ClassID         uuid.UUID `json:"class_id"`
	ClassTitle      string    `json:"class_title"`
	ClassArchived   bool      `json:"class_archived"`
}

// WorkHit is an assignment or a quiz (ID: its assessment).
type WorkHit struct {
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	State         string    `json:"state"`
	ClassID       uuid.UUID `json:"class_id"`
	ClassTitle    string    `json:"class_title"`
	ClassArchived bool      `json:"class_archived"`
}

// LabHit is a lab (Kind: live or normal).
type LabHit struct {
	ID            uuid.UUID `json:"id"`
	Title         string    `json:"title"`
	Kind          string    `json:"kind"`
	State         string    `json:"state"`
	ClassID       uuid.UUID `json:"class_id"`
	ClassTitle    string    `json:"class_title"`
	ClassArchived bool      `json:"class_archived"`
}

// MaterialHit is an item (Kind: page or link) of one of the caller's courses.
type MaterialHit struct {
	ID           uuid.UUID `json:"id"`
	Title        string    `json:"title"`
	Kind         string    `json:"kind"`
	CourseID     uuid.UUID `json:"course_id"`
	CourseTitle  string    `json:"course_title"`
	SectionID    uuid.UUID `json:"section_id"`
	SectionTitle string    `json:"section_title"`
}

// ClassHit is one of the caller's classes.
type ClassHit struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Archived    bool      `json:"archived"`
	CourseTitle *string   `json:"course_title"`
}

// Result is the body of the search: each list holds at most PerKind hits,
// best first, and is never null.
type Result struct {
	Q           string        `json:"q"`
	Students    []StudentHit  `json:"students"`
	Assignments []WorkHit     `json:"assignments"`
	Quizzes     []WorkHit     `json:"quizzes"`
	Labs        []LabHit      `json:"labs"`
	Materials   []MaterialHit `json:"materials"`
	Classes     []ClassHit    `json:"classes"`
}

// ParseQuery returns the query as searched: trimmed and NFC-normalised. It
// answers 400 q_too_short (under MinQuery code points, or missing), q_too_long
// (over MaxQuery) or invalid_q (not UTF-8, or a NUL byte).
func ParseQuery(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", httpx.BadRequest("invalid_q", "q is not valid text")
	}
	q := norm.NFC.String(strings.TrimSpace(raw))
	switch n := utf8.RuneCountInString(q); {
	case n < MinQuery:
		return "", httpx.BadRequest("q_too_short", "q needs at least 3 characters")
	case n > MaxQuery:
		return "", httpx.BadRequest("q_too_long", "q has at most 100 characters")
	}
	return q, nil
}

// search answers GET /app/orgs/{org}/search?q=: a Result. The org in the path
// must be the session's active org (anything else, a malformed id included,
// is 404, as for every org-scoped read). The caller is a professor (Professor
// access: the admin and students are 403). Nothing is written or audited.
func (s *Service) search(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	org, err := uuid.Parse(r.PathValue("org"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: org}, authz.Read); err != nil {
		return err
	}
	q, err := ParseQuery(r.URL.Query().Get("q"))
	if err != nil {
		return err
	}
	res := Result{Q: q, Students: []StudentHit{}, Assignments: []WorkHit{}, Quizzes: []WorkHit{}, Labs: []LabHit{}, Materials: []MaterialHit{}, Classes: []ClassHit{}}
	scope := a.Scope()
	scope.ReadOnly = true
	err = db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return s.find(r, a, org, q, tx, &res) })
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, res)
}

// find runs the six queries (a fixed number, each limited to PerKind rows).
func (s *Service) find(r *http.Request, a auth.Actor, org uuid.UUID, q string, tx pgx.Tx, res *Result) error {
	ctx := r.Context()
	qs := dbq.New(tx)
	// What the query folds to must still be a query: marks, tatweels and
	// zero-width characters alone are nothing.
	n, err := qs.FoldedQueryLength(ctx, q)
	if err != nil {
		return err
	}
	if n < MinQuery {
		return httpx.BadRequest("q_too_short", "q needs at least 3 characters")
	}
	st, err := qs.SearchStudents(ctx, dbq.SearchStudentsParams{Q: q, OwnerID: a.AccountID, OrgID: org})
	if err != nil {
		return err
	}
	for _, x := range st {
		res.Students = append(res.Students, StudentHit{x.MemberID, x.DisplayName, names.Alt(x.AltName), x.Email, x.InstitutionalID, x.ClassID, x.ClassTitle, x.ClassArchived})
	}
	for kind, out := range map[string]*[]WorkHit{"manual": &res.Assignments, "quiz": &res.Quizzes} {
		rows, err := qs.SearchAssessments(ctx, dbq.SearchAssessmentsParams{OwnerID: a.AccountID, OrgID: org, Kind: kind, Q: q})
		if err != nil {
			return err
		}
		for _, x := range rows {
			state := x.State
			if kind == "quiz" {
				state = quizzes.Effective(state, x.OpensAt, x.ClosesAt, s.now())
			}
			*out = append(*out, WorkHit{x.ID, x.Title, state, x.ClassID, x.ClassTitle, x.ClassArchived})
		}
	}
	labs, err := qs.SearchLabs(ctx, dbq.SearchLabsParams{OwnerID: a.AccountID, OrgID: org, Q: q})
	if err != nil {
		return err
	}
	for _, x := range labs {
		res.Labs = append(res.Labs, LabHit{x.ID, x.Title, x.Kind, x.State, x.ClassID, x.ClassTitle, x.ClassArchived})
	}
	mats, err := qs.SearchMaterials(ctx, dbq.SearchMaterialsParams{OwnerID: a.AccountID, Q: q})
	if err != nil {
		return err
	}
	for _, x := range mats {
		res.Materials = append(res.Materials, MaterialHit{x.ID, x.Title, x.Kind, x.CourseID, x.CourseTitle, x.SectionID, x.SectionTitle})
	}
	cls, err := qs.SearchClasses(ctx, dbq.SearchClassesParams{OwnerID: a.AccountID, OrgID: org, Q: q})
	if err != nil {
		return err
	}
	for _, x := range cls {
		res.Classes = append(res.Classes, ClassHit{x.ID, x.Title, x.Archived, x.CourseTitle})
	}
	return nil
}
