// Package assignments serves file-submission assignments (M5-T02a). An
// assignment is a manual column of the class's gradebook (its title,
// points, category and due date, through grading.CreateManual and
// grading.UpdateManual) with its instructions, an optional opening date and
// a state (draft, open). A student of the class submits text and files
// (any type, under 10 MB each, at most MaxFiles), each save a revision,
// until the due date on the server's clock; the professor reads every
// submission and its revisions. Grading from the submissions comes with
// M5-T02b (until then, the gradebook's cells). Spec:
// docs/specs/assignments.md.
package assignments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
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
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/rubrics"
)

const (
	// MaxFiles is the files of one submission (one revision).
	MaxFiles = 5
	// MaxAssignments per class.
	MaxAssignments = 100
	maxBodyLen     = 100000
	maxTextLen     = 50000
	localLayout    = "2006-01-02T15:04"
	// bodyLimit is a write's JSON body cap: up to 100,000 characters, four
	// bytes each at most, escaped.
	bodyLimit = 1 << 20
)

// The states.
const (
	Draft = "draft"
	Open  = "open"
)

// Service serves the assignment routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service // nil: file storage not configured (files refused)
	now   func() time.Time
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithFiles sets the files service submissions are checked with.
func (s *Service) WithFiles(fs *files.Service) *Service { s.files = fs; return s }

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's and the students' routes.
func (s *Service) Routes(reg *authz.Registry) {
	base := "/app/classes/{id}/assignments"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET "+base+"/{aid}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT "+base+"/{aid}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("POST "+base+"/{aid}/open", authz.Professor, s.run(authz.Update, s.open))
	reg.Handle("POST "+base+"/{aid}/close", authz.Professor, s.run(authz.Update, s.close))
	reg.Handle("DELETE "+base+"/{aid}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("GET "+base+"/{aid}/submissions", authz.Professor, s.run(authz.Read, s.submissions))
	reg.Handle("GET "+base+"/{aid}/submissions/{sid}", authz.Professor, s.run(authz.Read, s.submission))
	reg.Handle("PUT "+base+"/{aid}/extensions/{memberId}", authz.Professor, s.run(authz.Update, s.setExtension))
	reg.Handle("DELETE "+base+"/{aid}/extensions/{memberId}", authz.Professor, s.run(authz.Update, s.setExtension))
	reg.Handle("PUT "+base+"/{aid}/rubric", authz.Professor, s.run(authz.Update, s.setRubric))
	reg.Handle("DELETE "+base+"/{aid}/rubric", authz.Professor, s.run(authz.Update, s.setRubric))
	reg.Handle("PUT "+base+"/{aid}/show-rubric", authz.Professor, s.run(authz.Update, s.setShowRubric))
	reg.Handle("GET "+base+"/{aid}/grading", authz.Professor, s.run(authz.Read, s.gradingQueue))
	reg.Handle("PUT "+base+"/{aid}/grades/{memberId}", authz.Professor, s.run(authz.Update, s.setGrade))
	reg.Handle("POST "+base+"/{aid}/reminders/{memberId}", authz.Professor, s.run(authz.Update, s.remind))
	// PDF annotations (UX9-T04s).
	reg.Handle("GET "+base+"/{aid}/submissions/{sid}/annotations", authz.Professor, s.run(authz.Read, s.annotations))
	reg.Handle("POST "+base+"/{aid}/submissions/{sid}/annotations", authz.Professor, s.run(authz.Update, s.createAnnotation))
	reg.Handle("PUT "+base+"/{aid}/submissions/{sid}/annotations/{nid}", authz.Professor, s.run(authz.Update, s.updateAnnotation))
	reg.Handle("DELETE "+base+"/{aid}/submissions/{sid}/annotations/{nid}", authz.Professor, s.run(authz.Update, s.updateAnnotation))
	reg.Handle("PUT /app/classes/{id}/late-penalty", authz.Professor, s.run(authz.Update, s.setLatePenalty))
	reg.Handle("GET /app/me/classes/{id}/assignments", authz.Student, s.run(authz.Read, s.mine))
	reg.Handle("PUT /app/me/classes/{id}/assignments/{aid}/submission", authz.Student, s.save)
	reg.Handle("GET /app/me/classes/{id}/assignments/{aid}/annotations", authz.Student, s.run(authz.Read, s.myAnnotations))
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

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

// File is a submitted file, with its download route.
type File struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
	URL  string    `json:"url"`
}

func fileView(id uuid.UUID, name, mime string, size int64) File {
	return File{ID: id, Name: name, Mime: mime, Size: size, URL: "/app/files/" + id.String()}
}

// Summary is an assignment in the class's list.
type Summary struct {
	ID         uuid.UUID  `json:"id"`
	Title      string     `json:"title"`
	State      string     `json:"state"`
	CategoryID *uuid.UUID `json:"category_id"`
	MaxPoints  float64    `json:"max_points"`
	OpensAt    *time.Time `json:"opens_at"`
	ClosesAt   *time.Time `json:"closes_at"`
	// ClosedAt: when the professor closed it by hand (null: never; Manual
	// close). The due date then reads that instant too.
	ClosedAt    *time.Time `json:"closed_at"`
	PublishedAt *time.Time `json:"published_at"`
	Submissions int32      `json:"submissions"`
	UpdatedAt   time.Time  `json:"updated_at"`
	// Stats (UX9-T01s): the assignment's numbers over the class's active
	// students.
	Stats *Stats `json:"stats"`
}

// Assignment is an assignment with its instructions, as its professor reads
// it: with its rubric's snapshot (M5-T03b; null: none) and whether its
// column holds a grade (the rubric is then kept). Never a student's.
type Assignment struct {
	Summary
	BodyMD    string            `json:"body_md"`
	CreatedAt time.Time         `json:"created_at"`
	Rubric    *rubrics.Attached `json:"rubric"`
	Graded    bool              `json:"graded"`
	// ShowRubric: the students see their rubric's detail once the grades
	// are published ("Montrer la grille", M5-T05).
	ShowRubric bool   `json:"show_rubric"`
	stored     []byte // the rubric as stored
}

// class returns the class of the path: owned (read) or owned and writable
// (write: its row lock; read only 409).
func class(r *http.Request, a auth.Actor, q *dbq.Queries, write bool) (dbq.Class, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return dbq.Class{}, err
	}
	if write {
		return classes.Locked(r.Context(), q, a, id)
	}
	return classes.Owned(r.Context(), q, a, id)
}

func load(ctx context.Context, q *dbq.Queries, c dbq.Class, id uuid.UUID) (Assignment, error) {
	x, err := q.GetAssignment(ctx, dbq.GetAssignmentParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Assignment{}, noRows(err)
	}
	return Assignment{
		Summary: Summary{ID: x.ID, Title: x.Title, State: x.State, CategoryID: x.CategoryID, MaxPoints: x.MaxPoints, OpensAt: x.OpensAt,
			ClosesAt: x.ClosesAt, ClosedAt: x.ClosedAt, PublishedAt: x.GradesPublishedAt, Submissions: x.Submissions, UpdatedAt: x.UpdatedAt},
		BodyMD: x.BodyMd, CreatedAt: x.CreatedAt, ShowRubric: x.ShowRubric, stored: x.Rubric,
	}, nil
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, id uuid.UUID, status int) error {
	now := s.now()
	ctx := r.Context()
	v, err := load(ctx, q, c, id)
	if err != nil {
		return err
	}
	if v.Rubric, err = rubrics.Describe(ctx, q, c.OwnerID, v.stored); err != nil {
		return err
	}
	if v.Graded, err = q.AssignmentGraded(ctx, dbq.AssignmentGradedParams{ID: id, OrgID: c.OrgID}); err != nil {
		return err
	}
	st, err := stats(ctx, q, c, due{id: v.ClosesAt}, now)
	if err != nil {
		return err
	}
	v.Stats = st[id]
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, map[string]Assignment{"assignment": v})
}

// list answers GET /app/classes/{id}/assignments: {assignments, counts,
// late_penalty}, by due date: each assignment with its stats (UX9-T01s), the
// list's filter counts and the class's late-penalty rule (null: none).
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := q.ListAssignments(ctx, dbq.ListAssignmentsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	now := s.now()
	ds := make(due, len(rows))
	for _, x := range rows {
		ds[x.ID] = x.ClosesAt
	}
	st, err := stats(ctx, q, c, ds, now)
	if err != nil {
		return err
	}
	out := make([]Summary, 0, len(rows))
	for _, x := range rows {
		out = append(out, Summary{ID: x.ID, Title: x.Title, State: x.State, CategoryID: x.CategoryID, MaxPoints: x.MaxPoints, OpensAt: x.OpensAt,
			ClosesAt: x.ClosesAt, ClosedAt: x.ClosedAt, PublishedAt: x.GradesPublishedAt, Submissions: x.Submissions, UpdatedAt: x.UpdatedAt, Stats: st[x.ID]})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"assignments": out, "counts": countsOf(out, now), "late_penalty": RuleOf(c)})
}

// input is a create's or an update's body: the column's fields, the dates
// in the org's wall clock (YYYY-MM-DDTHH:MM; opens_at "" none), and the
// instructions.
type input struct {
	Title      string     `json:"title"`
	MaxPoints  float64    `json:"max_points"`
	CategoryID *uuid.UUID `json:"category_id"`
	OpensAt    string     `json:"opens_at"`
	ClosesAt   string     `json:"closes_at"`
	BodyMD     string     `json:"body_md"`
}

// checked is an input read: the dates as instants.
type checked struct {
	column  grading.ManualColumn
	opensAt *time.Time
	body    string
}

func (in input) check(ctx context.Context, q *dbq.Queries, c dbq.Class) (checked, error) {
	org, err := q.GetOrg(ctx, c.OrgID)
	if err != nil {
		return checked{}, err
	}
	loc, err := time.LoadLocation(org.Timezone)
	if err != nil {
		loc = time.UTC
	}
	bad := httpx.BadRequest("invalid_dates", "a due date is required (YYYY-MM-DDTHH:MM), after the opening when one is set")
	closes, err := time.ParseInLocation(localLayout, in.ClosesAt, loc)
	if err != nil {
		return checked{}, bad
	}
	var opens *time.Time
	if in.OpensAt != "" {
		t, err := time.ParseInLocation(localLayout, in.OpensAt, loc)
		if err != nil || !closes.After(t) {
			return checked{}, bad
		}
		opens = &t
	}
	if utf8.RuneCountInString(in.BodyMD) > maxBodyLen || !utf8.ValidString(in.BodyMD) || strings.ContainsRune(in.BodyMD, 0) {
		return checked{}, httpx.BadRequest("invalid_body", "the instructions are at most 100,000 characters")
	}
	return checked{column: grading.ManualColumn{Title: in.Title, CategoryID: in.CategoryID, MaxPoints: in.MaxPoints, ClosesAt: &closes}, opensAt: opens, body: in.BodyMD}, nil
}

// create answers POST /app/classes/{id}/assignments {title, max_points,
// category_id, opens_at, closes_at, body_md}: 201 {assignment}, a draft and
// its gradebook column. The column's checks (400 invalid_title,
// invalid_max_points, invalid_category; 409 too_many) and invalid_dates,
// invalid_body; 409 too_many past MaxAssignments.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	c, err := class(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	x, err := in.check(ctx, q, c)
	if err != nil {
		return err
	}
	rows, err := q.ListAssignments(ctx, dbq.ListAssignmentsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if len(rows) >= MaxAssignments {
		return httpx.Conflict("too_many", "a class has at most 100 assignments")
	}
	id, err := grading.CreateManual(r, q, a, c, x.column)
	if err != nil {
		return err
	}
	if err := q.CreateAssignment(ctx, dbq.CreateAssignmentParams{AssessmentID: id, OrgID: c.OrgID, ClassID: c.ID, BodyMd: x.body, OpensAt: x.opensAt}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "assignment.created", "assessment", id, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, id, http.StatusCreated)
}

// get answers GET /app/classes/{id}/assignments/{aid}: {assignment}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	id, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	return s.answer(w, r, q, c, id, http.StatusOK)
}

// locked loads the assignment of the path for a write: the class's lock,
// then the column's, then the assignment's.
func locked(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, dbq.LockGradebookColumnRow, string, error) {
	c, err := class(r, a, q, true)
	if err != nil {
		return c, dbq.LockGradebookColumnRow{}, "", err
	}
	id, err := pathID(r, "aid")
	if err != nil {
		return c, dbq.LockGradebookColumnRow{}, "", err
	}
	ctx := r.Context()
	col, err := q.LockGradebookColumn(ctx, dbq.LockGradebookColumnParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return c, col, "", noRows(err)
	}
	state, err := q.LockAssignment(ctx, dbq.LockAssignmentParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	return c, col, state, noRows(err)
}

// update answers PUT /app/classes/{id}/assignments/{aid} (create's body):
// {assignment}. The column's fields as the gradebook writes them (409
// grades_above_max), the instructions and the opening date. Nothing
// changed writes nothing.
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	c, col, _, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	x, err := in.check(ctx, q, c)
	if err != nil {
		return err
	}
	cur, err := load(ctx, q, c, col.ID)
	if err != nil {
		return err
	}
	if _, err := grading.UpdateManual(r, q, a, c, col, x.column); err != nil {
		return err
	}
	// A due date moved ahead again reopens an assignment closed by hand.
	if cur.ClosedAt != nil && x.column.ClosesAt.After(s.now()) {
		if _, err := q.ReopenAssignment(ctx, dbq.ReopenAssignmentParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.reopened", "assessment", col.ID, nil); err != nil {
			return err
		}
	}
	same := (cur.OpensAt == nil && x.opensAt == nil) || (cur.OpensAt != nil && x.opensAt != nil && cur.OpensAt.Equal(*x.opensAt))
	if !same || cur.BodyMD != x.body {
		if err := q.UpdateAssignment(ctx, dbq.UpdateAssignmentParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID, BodyMd: x.body, OpensAt: x.opensAt}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.updated", "assessment", col.ID, nil); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, col.ID, http.StatusOK)
}

// open answers POST …/{aid}/open: {assignment}, a draft opened (students
// see it from its opening date). Open already: nothing changes.
func (s *Service) open(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, col, _, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.OpenAssignment(ctx, dbq.OpenAssignmentParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.opened", "assessment", col.ID, nil); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, col.ID, http.StatusOK)
}

// close answers POST …/{aid}/close: {assignment}, the professor's manual
// close (owner 2026-12-05): submission ends now. An open assignment past
// its opening gets closed_at now and, while its due date is still ahead,
// its column's due date moved to now (through the gradebook's write, so the
// gradebook, the stats, the calendar and the students read it past due). A
// student's running extension is kept. Past its due date it only records
// the close, which ends late work under the class's late-penalty rule.
// Closed already: nothing changes. A draft or one not open yet: 409
// invalid_state.
func (s *Service) close(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, col, state, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	cur, err := load(ctx, q, c, col.ID)
	if err != nil {
		return err
	}
	now := s.now()
	if cur.ClosedAt != nil {
		return s.answer(w, r, q, c, col.ID, http.StatusOK)
	}
	if state != Open || (cur.OpensAt != nil && cur.OpensAt.After(now)) {
		return httpx.Conflict("invalid_state", "only an open assignment past its opening closes")
	}
	if _, err := q.CloseAssignment(ctx, dbq.CloseAssignmentParams{Now: now, ID: col.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	moved := col.ClosesAt == nil || col.ClosesAt.After(now)
	if moved {
		m := grading.ManualColumn{Title: col.Title, CategoryID: col.CategoryID, MaxPoints: col.MaxPoints, ClosesAt: &now}
		if _, err := grading.UpdateManual(r, q, a, c, col, m); err != nil {
			return err
		}
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "assignment.closed", "assessment", col.ID, map[string]any{"due_moved": moved}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, col.ID, http.StatusOK)
}

// delete answers DELETE …/{aid}: 204, the assignment and its column, while
// no student submitted (409 has_submissions) and no rattrapage column
// replaces it (409 has_rattrapage); its grades and overrides go with the
// column.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, col, _, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	// A rattrapage column of it (the gradebook's) goes first.
	if has, err := q.ColumnHasRattrapage(ctx, dbq.ColumnHasRattrapageParams{AssessmentID: &col.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if has {
		return httpx.Conflict("has_rattrapage", "the assignment's column has a rattrapage column: delete it first")
	}
	n, err := q.DeleteAssignmentColumn(ctx, dbq.DeleteAssignmentColumnParams{ID: col.ID, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.Conflict("has_submissions", "students have submitted to this assignment")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "assignment.deleted", "class", c.ID, map[string]any{"assessment": col.ID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Submitted is a student's latest submission.
type Submitted struct {
	ID        uuid.UUID `json:"id"`
	Rev       int32     `json:"rev"`
	TextMD    string    `json:"text_md"`
	Files     []File    `json:"files"`
	UpdatedAt time.Time `json:"updated_at"`
}

func submittedFiles(ctx context.Context, q *dbq.Queries, org, id uuid.UUID) ([]File, error) {
	fs, err := q.AssignmentSubmissionFiles(ctx, dbq.AssignmentSubmissionFilesParams{SubmissionID: id, OrgID: org})
	if err != nil {
		return nil, err
	}
	out := make([]File, 0, len(fs))
	for _, f := range fs {
		out = append(out, fileView(f.ID, f.Name, f.Mime, f.Size))
	}
	return out, nil
}

// Mine is an assignment as its student sees it, with their submission
// (null before the first save).
type Mine struct {
	ID         uuid.UUID  `json:"id"`
	Title      string     `json:"title"`
	MaxPoints  float64    `json:"max_points"`
	OpensAt    *time.Time `json:"opens_at"`
	ClosesAt   *time.Time `json:"closes_at"`
	BodyMD     string     `json:"body_md"`
	Submission *Submitted `json:"submission"`
	// ExtensionUntil: the student's own extension (M5-T02c) while it runs
	// past the due date; they save until then.
	ExtensionUntil *time.Time `json:"extension_until"`
}

// mine answers GET /app/me/classes/{id}/assignments: {assignments,
// server_time, late_penalty}, the open assignments of the class past their
// opening, with the student's submission; empty for anyone not an active
// member. late_penalty is the class's rule (UX9-T01s; null: none, or no
// assignment listed): with one, late work is taken.
func (s *Service) mine(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	now := s.now()
	rows, err := q.MyAssignments(ctx, dbq.MyAssignmentsParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: now})
	if err != nil {
		return err
	}
	out := make([]Mine, 0, len(rows))
	var late *LatePenalty
	for _, x := range rows {
		late = rule(x.LatePenaltyUnit, x.LatePenaltyAmount, x.LatePenaltyPeriod, x.LatePenaltyCap)
		m := Mine{ID: x.ID, Title: x.Title, MaxPoints: x.MaxPoints, OpensAt: x.OpensAt, ClosesAt: x.ClosesAt, BodyMD: x.BodyMd, ExtensionUntil: x.ExtensionUntil}
		if x.SubmissionID != nil {
			sub, err := q.AssignmentSubmissionOf(ctx, dbq.AssignmentSubmissionOfParams{ID: *x.SubmissionID, AssessmentID: x.ID, OrgID: a.ActiveOrgID})
			if err != nil {
				return err
			}
			fs, err := submittedFiles(ctx, q, a.ActiveOrgID, sub.ID)
			if err != nil {
				return err
			}
			m.Submission = &Submitted{ID: sub.ID, Rev: sub.Rev, TextMD: sub.TextMd, Files: fs, UpdatedAt: sub.UpdatedAt}
		}
		out = append(out, m)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"assignments": out, "server_time": now, "late_penalty": late})
}

// save answers PUT /app/me/classes/{id}/assignments/{aid}/submission {rev,
// text_md, file_ids}: {submission}. rev is the revision the student edited
// from (0: none yet); another is 409 submission_changed with the stored
// submission. Each file is an assignment_submission file the student
// uploaded, in the bucket (400 invalid_file_id; 409 upload_missing).
// Nothing changed: no revision. 404 for an assignment the student does not
// see; 409 assignment_closed at or past its due date (the server's clock),
// or the student's extension when it ends later (M5-T02c), unless the class
// has a late-penalty rule (UX9-T01s: late work is taken, its grade
// penalised); a read-only class 409.
func (s *Service) save(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		Rev     int32       `json:"rev"`
		TextMD  string      `json:"text_md"`
		FileIDs []uuid.UUID `json:"file_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	text := strings.TrimRight(in.TextMD, " \n\t")
	if utf8.RuneCountInString(text) > maxTextLen || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return httpx.BadRequest("invalid_submission", "the text is at most 50,000 characters")
	}
	if len(in.FileIDs) > MaxFiles {
		return httpx.BadRequest("too_many_files", "a submission has at most 5 files")
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.FileIDs {
		if seen[id] {
			return httpx.BadRequest("invalid_file_id", "a file is listed twice")
		}
		seen[id] = true
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	// The student's own files, checked in the bucket (outside the
	// transaction: a round trip each).
	fs := make([]dbq.File, 0, len(in.FileIDs))
	if len(in.FileIDs) > 0 {
		if s.files == nil {
			return files.ErrNotConfigured
		}
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
			q := dbq.New(tx)
			for _, id := range in.FileIDs {
				f, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
				if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeAssignmentSubmission || f.OwnerID != a.AccountID)) {
					return httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for an assignment")
				} else if err != nil {
					return err
				}
				fs = append(fs, f)
			}
			return nil
		})
		if err != nil {
			return err
		}
		for _, f := range fs {
			if err := s.files.CheckUploaded(ctx, f); err != nil {
				return err
			}
		}
	}
	var out Submitted
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		member, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if err != nil {
			return noRows(err)
		}
		x, err := q.AssignmentSaveContext(ctx, dbq.AssignmentSaveContextParams{ID: aid, ClassID: cid, OrgID: a.ActiveOrgID})
		if err != nil {
			return noRows(err)
		}
		now := s.now()
		// Unseen: a draft, or before its opening.
		if x.State != Open || (x.OpensAt != nil && x.OpensAt.After(now)) {
			return httpx.NotFound("not_found")
		}
		if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: x.ClassArchivedAt}, dbq.Org{ArchivedAt: x.OrgArchivedAt}, x.OwnerStatus); reason != "" {
			return classes.ErrReadOnly(reason)
		}
		// Closed by hand: the late-penalty rule takes no more late work.
		if (x.ClosesAt == nil || !x.ClosesAt.After(now)) && (!x.LateAccepted || x.ClosedAt != nil) {
			// Past the due date: taken only while the student's own
			// extension runs (the assignment is held shared: a grant or a
			// removal lands before or after this save).
			until, err := q.MyAssignmentExtension(ctx, dbq.MyAssignmentExtensionParams{AssessmentID: aid, MemberID: member, OrgID: a.ActiveOrgID})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err != nil || !until.After(now) {
				return httpx.Conflict("assignment_closed", "the due date has passed")
			}
		}
		cur, err := q.LockAssignmentSubmission(ctx, dbq.LockAssignmentSubmissionParams{AssessmentID: aid, MemberID: member, OrgID: a.ActiveOrgID})
		exists := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var base int32
		if exists {
			base = cur.Rev
		}
		if in.Rev != base {
			return httpx.Conflict("submission_changed", "the submission changed since you opened it (another device?)")
		}
		if exists && (x.ClosesAt == nil || !x.ClosesAt.After(now)) {
			// Past the due date, a graded cell is final: an edit would leave the
			// stored lateness and penalty out of step with the grade.
			graded, err := q.AssignmentCellGraded(ctx, dbq.AssignmentCellGradedParams{AssessmentID: aid, MemberID: member, OrgID: a.ActiveOrgID})
			if err != nil {
				return err
			}
			if graded {
				return httpx.Conflict("assignment_closed", "the submission is graded")
			}
		}
		subID := cur.ID
		if exists {
			prev, err := q.AssignmentSubmissionFiles(ctx, dbq.AssignmentSubmissionFilesParams{SubmissionID: cur.ID, OrgID: a.ActiveOrgID})
			if err != nil {
				return err
			}
			ids := make([]uuid.UUID, 0, len(prev))
			for _, f := range prev {
				ids = append(ids, f.ID)
			}
			if cur.TextMd == text && slices.Equal(ids, in.FileIDs) {
				// Nothing changed: no revision.
				out, err = stored(ctx, q, a.ActiveOrgID, aid, cur.ID)
				return err
			}
		} else {
			if text == "" && len(fs) == 0 {
				return httpx.BadRequest("invalid_submission", "a submission has text or a file")
			}
			subID = db.NewID()
			n, err := q.CreateAssignmentSubmission(ctx, dbq.CreateAssignmentSubmissionParams{ID: subID, OrgID: a.ActiveOrgID, ClassID: cid, AssessmentID: aid, MemberID: member, TextMd: text})
			if err != nil {
				return err
			} else if n == 0 {
				return httpx.Conflict("submission_changed", "the submission changed since you opened it (another device?)")
			}
		}
		rev := base + 1
		if exists {
			if err := q.UpdateAssignmentSubmission(ctx, dbq.UpdateAssignmentSubmissionParams{ID: subID, OrgID: a.ActiveOrgID, Rev: rev, TextMd: text}); err != nil {
				return err
			}
		}
		revID := db.NewID()
		if err := q.CreateAssignmentRevision(ctx, dbq.CreateAssignmentRevisionParams{ID: revID, OrgID: a.ActiveOrgID, ClassID: cid, SubmissionID: subID, Rev: rev, TextMd: text}); err != nil {
			return err
		}
		for i, f := range fs {
			// Still there (the unreferenced-file cleanup may have taken it since).
			if _, err := q.GetOrgFile(ctx, dbq.GetOrgFileParams{ID: f.ID, OrgID: &a.ActiveOrgID}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.BadRequest("invalid_file_id", "a file is not one you uploaded for an assignment")
			} else if err != nil {
				return err
			}
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
				return err
			}
			if err := q.AddAssignmentRevisionFile(ctx, dbq.AddAssignmentRevisionFileParams{RevisionID: revID, FileID: f.ID, OrgID: a.ActiveOrgID, ClassID: cid, Position: int32(i)}); err != nil {
				return err
			}
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "assignment.submitted", "assessment", aid, map[string]any{"rev": rev, "files": len(fs)}); err != nil {
			return err
		}
		out, err = stored(ctx, q, a.ActiveOrgID, aid, subID)
		return err
	})
	if err != nil {
		var he *httpx.Error
		if errors.As(err, &he) && he.Code == "submission_changed" {
			return s.conflict(w, r, a, cid, aid)
		}
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Submitted{"submission": out})
}

func stored(ctx context.Context, q *dbq.Queries, org, aid, id uuid.UUID) (Submitted, error) {
	sub, err := q.AssignmentSubmissionOf(ctx, dbq.AssignmentSubmissionOfParams{ID: id, AssessmentID: aid, OrgID: org})
	if err != nil {
		return Submitted{}, err
	}
	fs, err := submittedFiles(ctx, q, org, id)
	if err != nil {
		return Submitted{}, err
	}
	return Submitted{ID: sub.ID, Rev: sub.Rev, TextMD: sub.TextMd, Files: fs, UpdatedAt: sub.UpdatedAt}, nil
}

// conflict answers 409 submission_changed with the stored submission (the
// student sees it and saves again over it).
func (s *Service) conflict(w http.ResponseWriter, r *http.Request, a auth.Actor, cid, aid uuid.UUID) error {
	var cur *Submitted
	err := db.InTx(r.Context(), s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		member, err := q.MyActiveMember(r.Context(), dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
		if err != nil {
			return err
		}
		id, err := q.MyAssignmentSubmissionID(r.Context(), dbq.MyAssignmentSubmissionIDParams{AssessmentID: aid, MemberID: member, OrgID: a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		v, err := stored(r.Context(), q, a.ActiveOrgID, aid, id)
		cur = &v
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusConflict, map[string]any{
		"error":      map[string]string{"code": "submission_changed", "message": "the submission changed since you opened it (another device?)"},
		"submission": cur,
	})
}

// Row is a student of the class in the professor's list, with their
// submission's latest revision (none: null).
type Row struct {
	MemberID     uuid.UUID  `json:"member_id"`
	Name         string     `json:"name"`
	SubmissionID *uuid.UUID `json:"submission_id"`
	Rev          *int32     `json:"rev"`
	SubmittedAt  *time.Time `json:"submitted_at"`
	// ExtensionUntil: the student's extension (M5-T02c), past or not.
	ExtensionUntil *time.Time `json:"extension_until"`
	// RemindedAt: the student's last reminder about the assignment
	// (UX9-T01s; null: none).
	RemindedAt *time.Time `json:"reminded_at"`
}

// submissions answers GET …/{aid}/submissions: {students}, the class's
// active students by name with their submission.
func (s *Service) submissions(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	id, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := load(ctx, q, c, id); err != nil {
		return err
	}
	rows, err := q.AssignmentSubmissions(ctx, dbq.AssignmentSubmissionsParams{AssessmentID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := make([]Row, 0, len(rows))
	for _, x := range rows {
		out = append(out, Row{MemberID: x.MemberID, Name: x.DisplayName, SubmissionID: x.SubmissionID, Rev: x.Rev, SubmittedAt: x.UpdatedAt, ExtensionUntil: x.ExtensionUntil,
			RemindedAt: timeOf(x.RemindedAt)})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"students": out})
}

// Revision is one save of a submission.
type Revision struct {
	Rev       int32     `json:"rev"`
	TextMD    string    `json:"text_md"`
	Files     []File    `json:"files"`
	CreatedAt time.Time `json:"created_at"`
}

// Submission is a student's submission with every revision, newest first.
type Submission struct {
	ID        uuid.UUID  `json:"id"`
	MemberID  uuid.UUID  `json:"member_id"`
	Name      string     `json:"name"`
	Rev       int32      `json:"rev"`
	UpdatedAt time.Time  `json:"updated_at"`
	Revisions []Revision `json:"revisions"`
}

// submission answers GET …/{aid}/submissions/{sid}: {submission}.
func (s *Service) submission(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	id, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if _, err := load(ctx, q, c, id); err != nil {
		return err
	}
	x, err := q.AssignmentSubmissionOf(ctx, dbq.AssignmentSubmissionOfParams{ID: sid, AssessmentID: id, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	revs, err := q.AssignmentRevisions(ctx, dbq.AssignmentRevisionsParams{SubmissionID: sid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := Submission{ID: x.ID, MemberID: x.MemberID, Name: x.DisplayName, Rev: x.Rev, UpdatedAt: x.UpdatedAt, Revisions: make([]Revision, 0, len(revs))}
	for _, rv := range revs {
		var fs []File
		if err := json.Unmarshal(rv.Files, &fs); err != nil {
			return err
		}
		for i := range fs {
			fs[i].URL = "/app/files/" + fs[i].ID.String()
		}
		out.Revisions = append(out.Revisions, Revision{Rev: rv.Rev, TextMD: rv.TextMd, Files: fs, CreatedAt: rv.CreatedAt})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]Submission{"submission": out})
}
