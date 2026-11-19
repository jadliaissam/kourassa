// Package courses serves a professor's own courses (M1-T01): the shell a
// class requires (title, description, teaching language). Courses belong to
// the professor, not to an org, so one course can feed classes in several
// orgs. Spec: docs/specs/courses.md.
package courses

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strconv"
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
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// PageSize bounds one page of the list.
	PageSize       = 50
	maxTitleLen    = 200
	maxDescription = 5000
)

// ContentUpdated goes out on the topic of every class that reads a course
// when its sections, chapters, items, syllabus or title change (M2-T10a):
// the students' open pages refetch. Its payload is empty (no IDs, no
// content), so it says nothing about content a class keeps hidden.
const ContentUpdated = realtime.ContentUpdated

// contentChanged emits ContentUpdated on each class of the course, across
// the owner's orgs, in the transaction of the change: two statements however
// many classes (realtime.EmitEach). Call it last, after the audit row.
func contentChanged(ctx context.Context, q *dbq.Queries, owner, course uuid.UUID) error {
	topics, err := q.CourseClassTopics(ctx, dbq.CourseClassTopicsParams{CourseID: course, OwnerID: owner})
	if err != nil {
		return err
	}
	return realtime.EmitEach(ctx, q, topics, ContentUpdated, nil)
}

// Languages a course can be taught in.
var Languages = []string{"fr", "ar", "en"}

// Service serves the course routes on the request pool.
type Service struct {
	pool      *pgxpool.Pool
	files     *files.Service // course files (M2-T04); nil: refused
	providers []string       // video providers on (M2-T05)
	// copyLimits bounds one copy of sections (M2-T09).
	copyLimits CopyLimits
	now        func() time.Time
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, providers: AllProviders, copyLimits: DefaultCopyLimits, now: time.Now}
}

// WithClock sets the clock (tests): a rubric's attached_at (M5-T03b).
func (s *Service) WithClock(now func() time.Time) *Service {
	s.now = now
	return s
}

// WithVideoProviders sets the video providers a course may embed (M2-T05,
// VIDEO_PROVIDERS).
func (s *Service) WithVideoProviders(p []string) *Service {
	s.providers = p
	return s
}

// WithFiles gives the service the files service for course files (M2-T04).
func (s *Service) WithFiles(fs *files.Service) *Service {
	s.files = fs
	return s
}

// Routes registers the professor's course routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/courses", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/courses", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET /app/courses/{id}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT /app/courses/{id}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("PUT /app/courses/{id}/syllabus", authz.Professor, s.run(authz.Update, s.setSyllabus))
	s.sectionRoutes(reg)
	s.itemRoutes(reg)
	s.fileRoutes(reg)
	s.questionRoutes(reg)
	// The AI question drafts (M9-T04a, drafts.go).
	s.draftRoutes(reg)
}

// View is a course as the API returns it.
type View struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Language    string    `json:"language"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	// SyllabusMD is the syllabus (M2-T01), Markdown: on one course's
	// answers, not in the list.
	SyllabusMD *string `json:"syllabus_md,omitempty"`
}

func view(c dbq.Course) View {
	return View{ID: c.ID, Title: c.Title, Description: c.Description, Language: c.Language, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

// full is view with the syllabus.
func full(c dbq.Course) View {
	v := view(c)
	v.SyllabusMD = &c.SyllabusMd
	return v
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// run checks that the actor may act on its own courses, then runs h in the
// professor's scope (read-only for reads; owner RLS backs the owner_id
// filter every query carries).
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

// input is the body of create and update.
type input struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Language    string `json:"language"`
}

func (in *input) normalize() error {
	in.Title = strings.TrimSpace(in.Title)
	// Control and format characters (bidi overrides such as U+202E) are
	// refused: a title is one line shown in lists.
	if in.Title == "" || utf8.RuneCountInString(in.Title) > maxTitleLen ||
		strings.ContainsFunc(in.Title, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	in.Description = strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(in.Description))
	if utf8.RuneCountInString(in.Description) > maxDescription ||
		strings.ContainsFunc(in.Description, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return httpx.BadRequest("invalid_description", "the description has at most 5000 characters")
	}
	if !slices.Contains(Languages, in.Language) {
		return httpx.BadRequest("invalid_language", "language must be fr, ar or en")
	}
	return nil
}

func cursor(c dbq.Course) string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.CreatedAt.Format(time.RFC3339Nano) + " " + c.ID.String()))
}

func parseCursor(c string) (*time.Time, *uuid.UUID, error) {
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, nil, bad
	}
	at, id, ok := strings.Cut(string(b), " ")
	if !ok {
		return nil, nil, bad
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, nil, bad
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, nil, bad
	}
	return &t, &u, nil
}

// list answers GET /app/courses?cursor=&limit=: the professor's courses,
// newest first, PageSize at most per page.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	qs := r.URL.Query()
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	p := dbq.ListCoursesParams{OwnerID: a.AccountID, Lim: int32(lim + 1)}
	if c := qs.Get("cursor"); c != "" {
		var err error
		if p.BeforeAt, p.BeforeID, err = parseCursor(c); err != nil {
			return err
		}
	}
	rows, err := q.ListCourses(r.Context(), p)
	if err != nil {
		return err
	}
	out := struct {
		Courses []View `json:"courses"`
		Next    string `json:"next"`
	}{Courses: []View{}}
	for i, c := range rows {
		if i == lim {
			out.Next = cursor(rows[i-1])
			break
		}
		out.Courses = append(out.Courses, view(c))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.normalize(); err != nil {
		return err
	}
	c, err := q.CreateCourse(r.Context(), dbq.CreateCourseParams{
		ID: db.NewID(), OwnerID: a.AccountID, Title: in.Title, Description: in.Description, Language: in.Language,
	})
	if err != nil {
		return err
	}
	if err := audit.Platform(r.Context(), q, a, "course.created", "course", c.ID, nil); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]View{"course": view(c)})
}

// courseID parses {id}; anything else is the same 404 as another owner's course.
func courseID(r *http.Request) (uuid.UUID, error) {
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

func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	c, err := q.GetCourse(r.Context(), dbq.GetCourseParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]View{"course": full(c)})
}

// update answers PUT /app/courses/{id}; a save that changes nothing writes
// nothing (no update, no audit row).
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	var in input
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := in.normalize(); err != nil {
		return err
	}
	ctx := r.Context()
	before, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	var fields []string
	if in.Title != before.Title {
		fields = append(fields, "title")
	}
	if in.Description != before.Description {
		fields = append(fields, "description")
	}
	if in.Language != before.Language {
		fields = append(fields, "language")
	}
	c := before
	if len(fields) > 0 {
		if c, err = q.UpdateCourse(ctx, dbq.UpdateCourseParams{
			ID: id, OwnerID: a.AccountID, Title: in.Title, Description: in.Description, Language: in.Language,
		}); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.updated", "course", id, map[string]any{"fields": fields}); err != nil {
			return err
		}
		if err := contentChanged(ctx, q, a.AccountID, id); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"course": full(c)})
}

// MaxSyllabus bounds a syllabus, in characters.
const MaxSyllabus = 50000

// setSyllabus answers PUT /app/courses/{id}/syllabus {syllabus_md} (M2-T01):
// Markdown up to MaxSyllabus characters (CRLF stored as LF; no NUL or other
// control character but newline and tab). Rendering and sanitizing happen in
// the browser. A save that changes nothing writes nothing; a change is
// audited (course.syllabus_updated, its length only).
func (s *Service) setSyllabus(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := courseID(r)
	if err != nil {
		return err
	}
	var in struct {
		SyllabusMD string `json:"syllabus_md"`
	}
	// 50,000 characters of Arabic are ~100 KB of UTF-8: room for that.
	if err := httpx.DecodeJSONLimit(w, r, &in, 256<<10); err != nil {
		return err
	}
	md := strings.TrimRight(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(in.SyllabusMD), " \t\n")
	if !utf8.ValidString(md) || utf8.RuneCountInString(md) > MaxSyllabus ||
		strings.ContainsFunc(md, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return httpx.BadRequest("invalid_syllabus", "the syllabus has at most 50000 characters")
	}
	ctx := r.Context()
	c, err := q.GetCourseForUpdate(ctx, dbq.GetCourseForUpdateParams{ID: id, OwnerID: a.AccountID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if c.SyllabusMd != md {
		before := c.SyllabusMd
		if c, err = q.SetCourseSyllabus(ctx, dbq.SetCourseSyllabusParams{ID: id, OwnerID: a.AccountID, SyllabusMd: md}); err != nil {
			return err
		}
		// Images taken out of the saved syllabus.
		if err := releaseCourseFiles(ctx, q, a, id, removedFrom(before, md)); err != nil {
			return err
		}
		if err := audit.Platform(ctx, q, a, "course.syllabus_updated", "course", id, map[string]any{"length": utf8.RuneCountInString(md)}); err != nil {
			return err
		}
		if err := contentChanged(ctx, q, a.AccountID, id); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]View{"course": full(c)})
}
