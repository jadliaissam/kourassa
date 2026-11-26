// Package labs serves a class's labs (M4): live labs tied to one of the
// class's attendance sessions and normal labs with optional dates, their
// exercises in Markdown; the class's owner authors them (M4-T01a).
// Files, submissions, the live grid, feedback, reopens, the grade and
// import came with the next M4 tasks. Spec: docs/specs/labs.md.
package labs

import (
	"context"
	"errors"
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
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// MaxLabs per class and MaxExercises per lab.
	MaxLabs      = 200
	MaxExercises = 50
	maxTitleLen  = 200
	maxBodyLen   = 100000
	localLayout  = "2006-01-02T15:04"
	// bodyLimit is the JSON body cap of a write that holds a long text: up
	// to 100,000 characters, four bytes each at most in UTF-8, escaped.
	bodyLimit = 1 << 20
)

// The kinds and states.
const (
	Live   = "live"
	Normal = "normal"
	Draft  = "draft"
	Open   = "open"
	Closed = "closed"
)

// MaxFiles is the materials a lab may hold.
const MaxFiles = 20

// Service serves the lab routes on the request pool.
type Service struct {
	pool  *pgxpool.Pool
	files *files.Service // nil: file storage not configured (files refused)
	now   func() time.Time
	// pub pushes to the labs' staff channels (Socket, M4-T04); nil without a hub.
	pub Publisher
	// drafts holds the running drafting signals (UX10-T01s).
	drafts *drafts
	// rooms holds each live lab's latest room message (UX10-T02s).
	rooms *rooms
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, now: time.Now, drafts: newDrafts(), rooms: newRooms()}
}

// WithFiles sets the files service the lab files are checked with (M4-T01b).
func (s *Service) WithFiles(fs *files.Service) *Service { s.files = fs; return s }

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's lab routes.
func (s *Service) Routes(reg *authz.Registry) {
	base := "/app/classes/{id}/labs"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, s.create))
	// Import from another of the professor's classes (M4-T08).
	reg.Handle("POST "+base+"/import", authz.Professor, s.run(authz.Create, s.importLabs))
	reg.Handle("GET "+base+"/{lid}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT "+base+"/{lid}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("DELETE "+base+"/{lid}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("POST "+base+"/{lid}/open", authz.Professor, s.run(authz.Update, s.transition(Open)))
	reg.Handle("POST "+base+"/{lid}/close", authz.Professor, s.run(authz.Update, s.transition(Closed)))
	reg.Handle("POST "+base+"/{lid}/exercises", authz.Professor, s.run(authz.Create, s.createExercise))
	reg.Handle("PUT "+base+"/{lid}/exercises/order", authz.Professor, s.run(authz.Update, s.orderExercises))
	reg.Handle("PUT "+base+"/{lid}/exercises/{eid}", authz.Professor, s.run(authz.Update, s.updateExercise))
	reg.Handle("DELETE "+base+"/{lid}/exercises/{eid}", authz.Professor, s.run(authz.Delete, s.deleteExercise))
	reg.Handle("POST "+base+"/{lid}/exercises/{eid}/release", authz.Professor, s.run(authz.Update, s.releaseExercise))
	// Live lab tools (UX10-T02s).
	reg.Handle("PUT "+base+"/{lid}/auto-release", authz.Professor, s.run(authz.Update, s.setAutoRelease))
	reg.Handle("GET "+base+"/{lid}/room", authz.Professor, s.run(authz.Read, s.room))
	reg.Handle("GET "+base+"/{lid}/projection", authz.Professor, s.run(authz.Read, s.projection))
	reg.Handle("POST "+base+"/{lid}/message", authz.Professor, s.run(authz.Update, s.sendMessage))
	reg.Handle("POST "+base+"/{lid}/help/{hid}/take", authz.Professor, s.run(authz.Update, s.helpAction(true)))
	reg.Handle("POST "+base+"/{lid}/help/{hid}/close", authz.Professor, s.run(authz.Update, s.helpAction(false)))
	// A student's reopen (M4-T06).
	reg.Handle("PUT "+base+"/{lid}/extensions/{memberId}", authz.Professor, s.run(authz.Update, s.setExtension))
	reg.Handle("DELETE "+base+"/{lid}/extensions/{memberId}", authz.Professor, s.run(authz.Update, s.setExtension))
	// The lab's grade (M4-T07): its gradebook column.
	reg.Handle("PUT "+base+"/{lid}/grade", authz.Professor, s.run(authz.Update, s.setGrade))
	reg.Handle("DELETE "+base+"/{lid}/grade", authz.Professor, s.run(authz.Update, s.removeGrade))
	// Files (M4-T01b): the checks need the bucket, outside the transaction.
	reg.Handle("POST "+base+"/{lid}/files", authz.Professor, s.attachFile)
	reg.Handle("DELETE "+base+"/{lid}/files/{fid}", authz.Professor, s.run(authz.Update, s.detachFile))
	reg.Handle("PUT "+base+"/{lid}/exercises/{eid}/file", authz.Professor, s.setExerciseFile)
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
		// Pushes wait for the commit (afterCommit).
		var after []func()
		r = r.WithContext(context.WithValue(r.Context(), afterKey{}, &after))
		if err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) }); err != nil {
			return err
		}
		for _, f := range after {
			f()
		}
		return nil
	}
}

// Summary is a lab in the class's list.
type Summary struct {
	ID            uuid.UUID  `json:"id"`
	Kind          string     `json:"kind"`
	Title         string     `json:"title"`
	State         string     `json:"state"`
	SessionID     *uuid.UUID `json:"session_id"`
	SessionStatus *string    `json:"session_status"`
	SessionAt     *time.Time `json:"session_at"`
	OpensAt       *time.Time `json:"opens_at"`
	ClosesAt      *time.Time `json:"closes_at"`
	Exercises     int32      `json:"exercises"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// File is a lab's material or an exercise's file, with its download route.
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

// Exercise is a lab's exercise: its text, or a file, or both.
type Exercise struct {
	ID         uuid.UUID  `json:"id"`
	Position   int32      `json:"position"`
	Title      string     `json:"title"`
	BodyMD     string     `json:"body_md"`
	File       *File      `json:"file"`
	ReleasedAt *time.Time `json:"released_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Lab is a lab with its text, materials and exercises.
type Lab struct {
	Summary
	BodyMD    string     `json:"body_md"`
	CreatedAt time.Time  `json:"created_at"`
	Files     []File     `json:"files"`
	Items     []Exercise `json:"exercises_list"`
	// Grade: the lab's gradebook column (M4-T07); null: not graded.
	Grade *Grade `json:"grade"`
	// AutoReleasePercent is a live lab's threshold (UX10-T02s); null: off.
	AutoReleasePercent *int16 `json:"auto_release_percent"`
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

func title(t string) (string, error) {
	t = strings.TrimSpace(t)
	if t == "" || utf8.RuneCountInString(t) > maxTitleLen ||
		strings.ContainsFunc(t, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	return t, nil
}

func body(b string) (string, error) {
	if utf8.RuneCountInString(b) > maxBodyLen || !utf8.ValidString(b) || strings.ContainsRune(b, 0) {
		return "", httpx.BadRequest("invalid_body", "the text is at most 100,000 characters")
	}
	return b, nil
}

// class returns the class of the path: owned (read) or owned and writable
// (write: an archived class, an archived org or an inactive owner is 409).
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

// list answers GET /app/classes/{id}/labs: {labs}, newest first, each with
// its grade and progress (UX10-T01s).
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	rows, err := q.ListLabs(r.Context(), dbq.ListLabsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	// The progress of every lab that is not a draft, in one read (UX10-T01s).
	prog, err := q.LabListProgress(r.Context(), dbq.LabListProgressParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	byLab := make(map[uuid.UUID]Progress, len(prog))
	for _, p := range prog {
		byLab[p.ID] = progress(int(p.Students), int(p.Exercises), int(p.Finished), int(p.InProgress))
	}
	out := make([]ListItem, 0, len(rows))
	for _, x := range rows {
		item := ListItem{Summary: Summary{x.ID, x.Kind, x.Title, x.State, x.SessionID, x.SessionStatus, x.SessionAt, x.OpensAt, x.ClosesAt, x.Exercises, x.UpdatedAt}}
		if x.GradeColumnID != nil {
			item.Grade = &Grade{ColumnID: *x.GradeColumnID, CategoryID: x.GradeCategoryID, PublishedAt: x.GradePublishedAt}
		}
		if p, ok := byLab[x.ID]; ok && x.State != Draft {
			item.Progress = &p
		}
		out = append(out, item)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"labs": out})
}

func (s *Service) load(ctx context.Context, q *dbq.Queries, c dbq.Class, id uuid.UUID) (Lab, dbq.GetLabRow, error) {
	x, err := q.GetLab(ctx, dbq.GetLabParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return Lab{}, x, noRows(err)
	}
	ex, err := q.ListLabExercises(ctx, dbq.ListLabExercisesParams{LabID: id, OrgID: c.OrgID})
	if err != nil {
		return Lab{}, x, err
	}
	items := make([]Exercise, 0, len(ex))
	for _, e := range ex {
		item := Exercise{ID: e.ID, Position: e.Position, Title: e.Title, BodyMD: e.BodyMd, ReleasedAt: e.ReleasedAt, UpdatedAt: e.UpdatedAt}
		if e.FileID != nil && e.FileName != nil {
			f := fileView(*e.FileID, *e.FileName, *e.FileMime, *e.FileSize)
			item.File = &f
		}
		items = append(items, item)
	}
	fs, err := q.ListLabFiles(ctx, dbq.ListLabFilesParams{LabID: id, OrgID: c.OrgID})
	if err != nil {
		return Lab{}, x, err
	}
	materials := make([]File, 0, len(fs))
	for _, f := range fs {
		materials = append(materials, fileView(f.ID, f.Name, f.Mime, f.Size))
	}
	lab := Lab{
		Summary:   Summary{x.ID, x.Kind, x.Title, x.State, x.SessionID, x.SessionStatus, x.SessionAt, x.OpensAt, x.ClosesAt, int32(len(items)), x.UpdatedAt},
		BodyMD:    x.BodyMd,
		CreatedAt: x.CreatedAt,
		Files:     materials,
		Items:     items,

		AutoReleasePercent: x.AutoReleasePercent,
	}
	if x.GradeColumnID != nil {
		lab.Grade = &Grade{ColumnID: *x.GradeColumnID, CategoryID: x.GradeCategoryID, PublishedAt: x.GradePublishedAt}
	}
	return lab, x, nil
}

func (s *Service) answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, id uuid.UUID, status int) error {
	lab, _, err := s.load(r.Context(), q, c, id)
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, status, map[string]Lab{"lab": lab})
}

// get answers GET /app/classes/{id}/labs/{lid}: {lab}.
func (s *Service) get(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	id, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	return s.answer(w, r, q, c, id, http.StatusOK)
}

// session checks a live lab's session: one of the class's, not closed or
// cancelled (H-T01s).
func session(ctx context.Context, q *dbq.Queries, c dbq.Class, id *uuid.UUID) error {
	if id == nil {
		return httpx.BadRequest("session_required", "a live lab belongs to one of the class's sessions")
	}
	status, err := q.LabSession(ctx, dbq.LabSessionParams{ID: *id, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.BadRequest("invalid_session", "not a session of this class")
	} else if err != nil {
		return err
	}
	switch status {
	case "closed":
		return httpx.Conflict("session_closed", "the session is closed")
	case "cancelled":
		return httpx.Conflict("session_cancelled", "the session is cancelled")
	}
	return nil
}

// create answers POST /app/classes/{id}/labs {title, kind, session_id}: 201
// {lab}, a draft. A live lab names a planned or open session of the class;
// a normal lab none. 409 too_many past MaxLabs.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Title     string     `json:"title"`
		Kind      string     `json:"kind"`
		SessionID *uuid.UUID `json:"session_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, err := class(r, a, q, true)
	if err != nil {
		return err
	}
	ctx := r.Context()
	t, err := title(in.Title)
	if err != nil {
		return err
	}
	switch in.Kind {
	case Live:
		if err := session(ctx, q, c, in.SessionID); err != nil {
			return err
		}
	case Normal:
		if in.SessionID != nil {
			return httpx.BadRequest("invalid_session", "a normal lab belongs to no session")
		}
	default:
		return httpx.BadRequest("invalid_kind", "kind is live or normal")
	}
	n, err := q.CountLabs(ctx, dbq.CountLabsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n >= MaxLabs {
		return httpx.Conflict("too_many", "a class has at most 200 labs")
	}
	id := db.NewID()
	if err := q.CreateLab(ctx, dbq.CreateLabParams{ID: id, OrgID: c.OrgID, ClassID: c.ID, Kind: in.Kind, Title: t, SessionID: in.SessionID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.created", "lab", id, map[string]any{"class": c.ID, "kind": in.Kind}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, id, http.StatusCreated)
}

// locked loads the lab of the path for a write, under its row lock.
func (s *Service) locked(r *http.Request, a auth.Actor, q *dbq.Queries) (dbq.Class, dbq.GetLabRow, error) {
	c, err := class(r, a, q, true)
	if err != nil {
		return c, dbq.GetLabRow{}, err
	}
	id, err := pathID(r, "lid")
	if err != nil {
		return c, dbq.GetLabRow{}, err
	}
	ctx := r.Context()
	// A live lab's session first, under a shared lock (M4-T03): the
	// session's close takes the session, then closes its labs; taking them
	// in the same order, an opening and that close wait for each other, and
	// an opening sees the session's state as committed. The class's lock
	// keeps the lab's session the same meanwhile.
	pre, err := q.GetLab(ctx, dbq.GetLabParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return c, pre, noRows(err)
	}
	if pre.SessionID != nil {
		if _, err := q.ShareLockSession(ctx, dbq.ShareLockSessionParams{ID: *pre.SessionID, OrgID: c.OrgID}); err != nil {
			return c, pre, err
		}
	}
	if _, err := q.LockLab(ctx, dbq.LockLabParams{ID: id, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return c, dbq.GetLabRow{}, noRows(err)
	}
	x, err := q.GetLab(ctx, dbq.GetLabParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	return c, x, noRows(err)
}

func localTime(v string, loc *time.Location) (*time.Time, error) {
	if v == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(localLayout, v, loc)
	if err != nil {
		return nil, httpx.BadRequest("invalid_dates", "opens_at and closes_at are local dates and times, YYYY-MM-DDTHH:MM")
	}
	return &t, nil
}

// update answers PUT /app/classes/{id}/labs/{lid} {title, body_md,
// session_id, opens_at, closes_at}: {lab}. A closed lab is locked (409
// lab_closed); a live lab's session changes only while the lab is a draft;
// a normal lab's dates are the org's wall clock (YYYY-MM-DDTHH:MM, "" none).
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Title     string     `json:"title"`
		BodyMD    string     `json:"body_md"`
		SessionID *uuid.UUID `json:"session_id"`
		OpensAt   string     `json:"opens_at"`
		ClosesAt  string     `json:"closes_at"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
	}
	t, err := title(in.Title)
	if err != nil {
		return err
	}
	b, err := body(in.BodyMD)
	if err != nil {
		return err
	}
	p := dbq.UpdateLabParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID, Title: t, BodyMd: b}
	changed := []string{}
	if x.Kind == Live {
		if in.OpensAt != "" || in.ClosesAt != "" {
			return httpx.BadRequest("invalid_dates", "a live lab follows its session: no dates")
		}
		p.SessionID = x.SessionID
		if in.SessionID != nil && *in.SessionID != *x.SessionID {
			if x.State != Draft {
				return httpx.Conflict("lab_open", "the session changes only while the lab is a draft")
			}
			if err := session(ctx, q, c, in.SessionID); err != nil {
				return err
			}
			p.SessionID = in.SessionID
			changed = append(changed, "session")
		}
	} else {
		if in.SessionID != nil {
			return httpx.BadRequest("invalid_session", "a normal lab belongs to no session")
		}
		org, err := q.GetOrg(ctx, c.OrgID)
		if err != nil {
			return err
		}
		loc, err := time.LoadLocation(org.Timezone)
		if err != nil {
			loc = time.UTC
		}
		if p.OpensAt, err = localTime(in.OpensAt, loc); err != nil {
			return err
		}
		if p.ClosesAt, err = localTime(in.ClosesAt, loc); err != nil {
			return err
		}
		if p.OpensAt != nil && p.ClosesAt != nil && !p.ClosesAt.After(*p.OpensAt) {
			return httpx.BadRequest("invalid_dates", "the due date comes after the opening")
		}
		// An open lab's due date in the past would close it at once, for good.
		if x.State == Open && p.ClosesAt != nil && !same(p.ClosesAt, x.ClosesAt) && !p.ClosesAt.After(s.now()) {
			return httpx.Conflict("lab_past_due", "an open lab's due date is in the future")
		}
		if !same(p.OpensAt, x.OpensAt) || !same(p.ClosesAt, x.ClosesAt) {
			changed = append(changed, "dates")
		}
	}
	if t != x.Title {
		changed = append(changed, "title")
	}
	if b != x.BodyMd {
		changed = append(changed, "body")
	}
	if len(changed) > 0 {
		if err := q.UpdateLab(ctx, p); err != nil {
			return err
		}
		// A graded lab's column carries its title (M4-T07).
		if t != x.Title {
			if err := q.SetLabColumnTitle(ctx, dbq.SetLabColumnTitleParams{LabID: &x.ID, OrgID: c.OrgID, Title: t}); err != nil {
				return err
			}
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.updated", "lab", x.ID, map[string]any{"changed": changed}); err != nil {
			return err
		}
		// An open lab whose opening date moved into the past: its students
		// see it now and are told, once (M7-T01c).
		var told []uuid.UUID
		if x.State == Open && slices.Contains(changed, "dates") {
			if told, err = NotifyOpened(ctx, q, c.OrgID, x.ID, s.now(), a.AccountID); err != nil {
				return err
			}
		}
		// An open lab's dates moved: the students' "TP en cours" badge
		// (M4-T09b) is read again, as for a quiz whose close moved.
		if x.State == Open && slices.Contains(changed, "dates") {
			if err := announce(ctx, q, c.ID, x.ID, Open); err != nil {
				return err
			}
		}
		// Last: the bells, after the class: topic (sorted order).
		if err := notify.Tell(ctx, q, told, notify.LabOpened); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

func same(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

// transition answers POST …/open (a draft opens; a live lab's session must
// not be closed) and POST …/close (an open lab closes, for good: a student
// may still be reopened for, M4-T06). The same again changes nothing.
func (s *Service) transition(to string) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		c, x, err := s.locked(r, a, q)
		if err != nil {
			return err
		}
		ctx := r.Context()
		if x.State != to {
			switch {
			case to == Open && x.State == Draft:
				if x.Kind == Live && x.SessionStatus != nil && *x.SessionStatus == "closed" {
					return httpx.Conflict("session_closed", "the lab's session is closed")
				}
				// Its session was cancelled (H-T01s): the lab cannot run.
				if x.Kind == Live && x.SessionStatus != nil && *x.SessionStatus == "cancelled" {
					return httpx.Conflict("session_cancelled", "the lab's session is cancelled")
				}
				// Opened past its due date, the sweeper would close it at once, for good.
				if x.ClosesAt != nil && !x.ClosesAt.After(s.now()) {
					return httpx.Conflict("lab_past_due", "the due date has passed: move it first")
				}
			case to == Closed && x.State == Open:
			default:
				return httpx.Conflict("invalid_state", "a draft opens, an open lab closes")
			}
			if err := q.SetLabState(ctx, dbq.SetLabStateParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID, State: to}); err != nil {
				return err
			}
			action := "lab.opened"
			if to == Closed {
				action = "lab.closed"
			}
			if err := audit.Org(ctx, q, a, c.OrgID, action, "lab", x.ID, nil); err != nil {
				return err
			}
			// Its pending help requests close with it (UX10-T02s).
			if to == Closed {
				if err := CloseLabsHelp(ctx, q, c.OrgID, []uuid.UUID{x.ID}); err != nil {
					return err
				}
			}
			// Opened: its students are told when they see it now (a normal
			// lab past its opening date or with none, a live lab whose
			// session is open; otherwise later, by the sweeper or the
			// session's opening), once (M7-T01c).
			var told []uuid.UUID
			if to == Open {
				if told, err = NotifyOpened(ctx, q, c.OrgID, x.ID, s.now(), a.AccountID); err != nil {
					return err
				}
			}
			// Last: the class: topic, then the bells' user: topics.
			if err := announce(ctx, q, c.ID, x.ID, to); err != nil {
				return err
			}
			if err := notify.Tell(ctx, q, told, notify.LabOpened); err != nil {
				return err
			}
			afterCommit(ctx, func() { s.publish(x.ID, StateChanged, State{LabID: x.ID, State: to}) })
		}
		return s.answer(w, r, q, c, x.ID, http.StatusOK)
	}
}

// delete answers DELETE /app/classes/{id}/labs/{lid}: 204, a draft only
// (409 lab_open: once open, students may have answered). A graded lab's
// column goes with it while it holds nothing (M4-T07); otherwise 409
// has_grades or has_rattrapage, as the grade's removal.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State != Draft {
		return httpx.Conflict("lab_open", "only a draft lab can be deleted")
	}
	if err := ungrade(r, a, q, c, x.ID); err != nil {
		return err
	}
	// Its files are released (they go after a day, M3-T19e).
	held, err := q.LabHeldFiles(r.Context(), dbq.LabHeldFilesParams{LabID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	for _, id := range held {
		if err := release(r.Context(), q, c.OrgID, id); err != nil {
			return err
		}
	}
	if _, err := q.DeleteLab(r.Context(), dbq.DeleteLabParams{ID: x.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(r.Context(), q, a, c.OrgID, "lab.deleted", "lab", x.ID, map[string]any{"class": c.ID}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// exerciseInput reads {title, body_md}.
func exerciseInput(w http.ResponseWriter, r *http.Request) (string, string, error) {
	var in struct {
		Title  string `json:"title"`
		BodyMD string `json:"body_md"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return "", "", err
	}
	t, err := title(in.Title)
	if err != nil {
		return "", "", err
	}
	b, err := body(in.BodyMD)
	return t, b, err
}

// createExercise answers POST …/{lid}/exercises {title, body_md}: 201 {lab},
// the exercise last. Not on a closed lab (409 lab_closed); 409 too_many past
// MaxExercises.
func (s *Service) createExercise(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	t, b, err := exerciseInput(w, r)
	if err != nil {
		return err
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
	}
	ctx := r.Context()
	n, err := q.CountLabExercises(ctx, dbq.CountLabExercisesParams{LabID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n >= MaxExercises {
		return httpx.Conflict("too_many", "a lab has at most 50 exercises")
	}
	id := db.NewID()
	if err := q.CreateLabExercise(ctx, dbq.CreateLabExerciseParams{ID: id, OrgID: c.OrgID, ClassID: c.ID, LabID: x.ID, Position: n, Title: t, BodyMd: b}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.exercise_created", "lab", x.ID, map[string]any{"exercise": id}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, x.ID, http.StatusCreated)
}

// updateExercise answers PUT …/{lid}/exercises/{eid} {title, body_md}:
// {lab}. Not on a closed lab.
func (s *Service) updateExercise(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	t, b, err := exerciseInput(w, r)
	if err != nil {
		return err
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
	}
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if n, err := q.UpdateLabExercise(ctx, dbq.UpdateLabExerciseParams{ID: eid, LabID: x.ID, OrgID: c.OrgID, Title: t, BodyMd: b}); err != nil {
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.exercise_updated", "lab", x.ID, map[string]any{"exercise": eid}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// deleteExercise answers DELETE …/{lid}/exercises/{eid}: {lab}. A draft
// lab only (409 lab_open: once open, students may have answered it).
func (s *Service) deleteExercise(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State != Draft {
		return httpx.Conflict("lab_open", "exercises are deleted only while the lab is a draft")
	}
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	held, err := q.LabExerciseFileID(ctx, dbq.LabExerciseFileIDParams{ID: eid, LabID: x.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if held != nil {
		if err := release(ctx, q, c.OrgID, *held); err != nil {
			return err
		}
	}
	if n, err := q.DeleteLabExercise(ctx, dbq.DeleteLabExerciseParams{ID: eid, LabID: x.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := q.CloseLabExerciseGap(ctx, dbq.CloseLabExerciseGapParams{LabID: x.ID, OrgID: c.OrgID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.exercise_deleted", "lab", x.ID, map[string]any{"exercise": eid}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// orderExercises answers PUT …/{lid}/exercises/order {ids}: {lab}, the
// lab's exercises in that order (every one, once). Not on a closed lab.
func (s *Service) orderExercises(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		IDs []uuid.UUID `json:"ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
	}
	ctx := r.Context()
	cur, err := q.ListLabExercises(ctx, dbq.ListLabExercisesParams{LabID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	have := map[uuid.UUID]bool{}
	for _, e := range cur {
		have[e.ID] = true
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range in.IDs {
		if !have[id] || seen[id] {
			return httpx.BadRequest("invalid_order", "ids are the lab's exercises, each once")
		}
		seen[id] = true
	}
	if len(in.IDs) != len(cur) {
		return httpx.BadRequest("invalid_order", "ids are the lab's exercises, each once")
	}
	for i, id := range in.IDs {
		if _, err := q.SetLabExercisePosition(ctx, dbq.SetLabExercisePositionParams{ID: id, LabID: x.ID, OrgID: c.OrgID, Position: int32(i)}); err != nil {
			return err
		}
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.exercises_reordered", "lab", x.ID, map[string]any{"count": len(in.IDs)}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// uploaded loads file id, a lab file the actor uploaded in the active org,
// and checks its bytes in the bucket (outside any transaction: a round trip).
func (s *Service) uploaded(r *http.Request, a auth.Actor, id uuid.UUID) (dbq.File, error) {
	if s.files == nil {
		return dbq.File{}, files.ErrNotConfigured
	}
	var f dbq.File
	err := db.InTx(r.Context(), s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		f, err = dbq.New(tx).GetOrgFile(r.Context(), dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeLabFile || f.OwnerID != a.AccountID)) {
			return httpx.BadRequest("invalid_file_id", "file_id is not a lab file you uploaded")
		}
		return err
	})
	if err != nil {
		return f, err
	}
	return f, s.files.CheckUploaded(r.Context(), f)
}

// take records the file's upload and one more reference, in the write's
// transaction.
func take(ctx context.Context, q *dbq.Queries, f dbq.File) error {
	if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: f.ID, OrgID: f.OrgID}); err != nil {
		return err
	}
	_, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: f.ID, OrgID: f.OrgID, Delta: 1})
	return err
}

// release drops one reference: a file nothing points to any more goes after
// a day, with its object (M3-T19e).
func release(ctx context.Context, q *dbq.Queries, org uuid.UUID, id uuid.UUID) error {
	_, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: id, OrgID: &org, Delta: -1})
	return err
}

// attachFile answers POST /app/classes/{id}/labs/{lid}/files {file_id}: 201
// {lab}, the uploaded lab file among the lab's materials. Not on a closed
// lab; 409 too_many past MaxFiles; the same file again changes nothing.
func (s *Service) attachFile(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		FileID uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	f, err := s.uploaded(r, a, in.FileID)
	if err != nil {
		return err
	}
	return db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, x, err := s.locked(r, a, q)
		if err != nil {
			return err
		}
		if x.State == Closed {
			return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
		}
		ctx := r.Context()
		// Added first, counted after (under the lab's lock): the same file
		// again changes nothing, even in a full lab.
		added, err := q.AddLabFile(ctx, dbq.AddLabFileParams{LabID: x.ID, FileID: f.ID, OrgID: c.OrgID, ClassID: c.ID})
		if err != nil {
			return err
		}
		if added > 0 {
			n, err := q.CountLabFiles(ctx, dbq.CountLabFilesParams{LabID: x.ID, OrgID: c.OrgID})
			if err != nil {
				return err
			}
			if n > MaxFiles {
				return httpx.Conflict("too_many_files", "a lab has at most 20 files")
			}
			if err := take(ctx, q, f); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "lab.file_added", "lab", x.ID, map[string]any{"file": f.ID}); err != nil {
				return err
			}
		}
		return s.answer(w, r, q, c, x.ID, http.StatusCreated)
	})
}

// detachFile answers DELETE …/{lid}/files/{fid}: {lab}, the file out of the
// lab's materials (it goes after a day, M3-T19e). Not on a closed lab.
func (s *Service) detachFile(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
	}
	fid, err := pathID(r, "fid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	n, err := q.RemoveLabFile(ctx, dbq.RemoveLabFileParams{LabID: x.ID, FileID: fid, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := release(ctx, q, c.OrgID, fid); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "lab.file_removed", "lab", x.ID, map[string]any{"file": fid}); err != nil {
		return err
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

// setExerciseFile answers PUT …/{lid}/exercises/{eid}/file {file_id}: {lab},
// the exercise given as that uploaded lab file (null: none; the previous
// one is released). Not on a closed lab.
func (s *Service) setExerciseFile(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var in struct {
		FileID *uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	var f dbq.File
	if in.FileID != nil {
		var err error
		if f, err = s.uploaded(r, a, *in.FileID); err != nil {
			return err
		}
	}
	return db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, x, err := s.locked(r, a, q)
		if err != nil {
			return err
		}
		if x.State == Closed {
			return httpx.Conflict("lab_closed", "a closed lab cannot be changed")
		}
		eid, err := pathID(r, "eid")
		if err != nil {
			return err
		}
		ctx := r.Context()
		cur, err := q.LabExerciseFileID(ctx, dbq.LabExerciseFileIDParams{ID: eid, LabID: x.ID, OrgID: c.OrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		// The same file, or none for none: nothing written, nothing audited.
		same := (cur == nil && in.FileID == nil) || (cur != nil && in.FileID != nil && *cur == *in.FileID)
		if !same {
			prev, err := q.SetLabExerciseFile(ctx, dbq.SetLabExerciseFileParams{ID: eid, LabID: x.ID, OrgID: c.OrgID, FileID: in.FileID})
			if err != nil {
				return err
			}
			if in.FileID != nil {
				if err := take(ctx, q, f); err != nil {
					return err
				}
			}
			if prev != nil {
				if err := release(ctx, q, c.OrgID, *prev); err != nil {
					return err
				}
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "lab.exercise_file_set", "lab", x.ID, map[string]any{"exercise": eid, "file": in.FileID}); err != nil {
				return err
			}
		}
		return s.answer(w, r, q, c, x.ID, http.StatusOK)
	})
}

// releaseExercise answers POST …/labs/{lid}/exercises/{eid}/release: {lab}.
// A live lab's exercise is shown to its students from its release on (M4-T03),
// once: the same again changes nothing. A draft's exercise may be released
// before the lab opens. 409 not_live for a normal lab (all its exercises
// show), 409 lab_closed once closed.
func (s *Service) releaseExercise(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	eid, err := pathID(r, "eid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	if x.Kind != Live {
		return httpx.Conflict("not_live", "a normal lab shows all its exercises")
	}
	if x.State == Closed {
		return httpx.Conflict("lab_closed", "the lab is closed")
	}
	if _, err := q.LabExerciseOf(ctx, dbq.LabExerciseOfParams{ID: eid, LabID: x.ID, OrgID: c.OrgID}); err != nil {
		return noRows(err)
	}
	n, err := q.ReleaseLabExercise(ctx, dbq.ReleaseLabExerciseParams{ID: eid, LabID: x.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.exercise_released", "lab", x.ID, map[string]any{"exercise": eid}); err != nil {
			return err
		}
		afterCommit(ctx, func() { s.publish(x.ID, ExerciseReleased, Released{LabID: x.ID, ExerciseID: eid}) })
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}
