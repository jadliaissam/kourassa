// Package labs serves a class's labs (M4): live labs tied to one of the
// class's attendance sessions and normal labs with optional dates, their
// exercises in Markdown; the class's owner authors them (M4-T01a).
// Submissions, files, feedback, grades and import come in the next M4
// tasks. Spec: docs/specs/labs.md.
package labs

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
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxLabs per class and MaxExercises per lab.
	MaxLabs      = 200
	MaxExercises = 50
	maxTitleLen  = 200
	maxBodyLen   = 100000
	localLayout  = "2006-01-02T15:04"
)

// The kinds and states.
const (
	Live   = "live"
	Normal = "normal"
	Draft  = "draft"
	Open   = "open"
	Closed = "closed"
)

// Service serves the lab routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's lab routes.
func (s *Service) Routes(reg *authz.Registry) {
	base := "/app/classes/{id}/labs"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET "+base+"/{lid}", authz.Professor, s.run(authz.Read, s.get))
	reg.Handle("PUT "+base+"/{lid}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("DELETE "+base+"/{lid}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("POST "+base+"/{lid}/open", authz.Professor, s.run(authz.Update, s.transition(Open)))
	reg.Handle("POST "+base+"/{lid}/close", authz.Professor, s.run(authz.Update, s.transition(Closed)))
	reg.Handle("POST "+base+"/{lid}/exercises", authz.Professor, s.run(authz.Create, s.createExercise))
	reg.Handle("PUT "+base+"/{lid}/exercises/order", authz.Professor, s.run(authz.Update, s.orderExercises))
	reg.Handle("PUT "+base+"/{lid}/exercises/{eid}", authz.Professor, s.run(authz.Update, s.updateExercise))
	reg.Handle("DELETE "+base+"/{lid}/exercises/{eid}", authz.Professor, s.run(authz.Delete, s.deleteExercise))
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

// Exercise is a lab's exercise.
type Exercise struct {
	ID         uuid.UUID  `json:"id"`
	Position   int32      `json:"position"`
	Title      string     `json:"title"`
	BodyMD     string     `json:"body_md"`
	ReleasedAt *time.Time `json:"released_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

// Lab is a lab with its text and exercises.
type Lab struct {
	Summary
	BodyMD    string     `json:"body_md"`
	CreatedAt time.Time  `json:"created_at"`
	Items     []Exercise `json:"exercises_list"`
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

// list answers GET /app/classes/{id}/labs: {labs}, newest first.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, err := class(r, a, q, false)
	if err != nil {
		return err
	}
	rows, err := q.ListLabs(r.Context(), dbq.ListLabsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	out := make([]Summary, 0, len(rows))
	for _, x := range rows {
		out = append(out, Summary{x.ID, x.Kind, x.Title, x.State, x.SessionID, x.SessionStatus, x.SessionAt, x.OpensAt, x.ClosesAt, x.Exercises, x.UpdatedAt})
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
		items = append(items, Exercise{e.ID, e.Position, e.Title, e.BodyMd, e.ReleasedAt, e.UpdatedAt})
	}
	return Lab{
		Summary:   Summary{x.ID, x.Kind, x.Title, x.State, x.SessionID, x.SessionStatus, x.SessionAt, x.OpensAt, x.ClosesAt, int32(len(items)), x.UpdatedAt},
		BodyMD:    x.BodyMd,
		CreatedAt: x.CreatedAt,
		Items:     items,
	}, x, nil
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

// session checks a live lab's session: one of the class's, not closed.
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
	if status == "closed" {
		return httpx.Conflict("session_closed", "the session is closed")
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
	if _, err := q.LockLab(r.Context(), dbq.LockLabParams{ID: id, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return c, dbq.GetLabRow{}, noRows(err)
	}
	x, err := q.GetLab(r.Context(), dbq.GetLabParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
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
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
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
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.updated", "lab", x.ID, map[string]any{"changed": changed}); err != nil {
			return err
		}
	}
	return s.answer(w, r, q, c, x.ID, http.StatusOK)
}

func same(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

// transition answers POST …/open (a draft opens; a live lab's session must
// not be closed) and POST …/close (an open lab closes; for good, until the
// per-student reopen of M4-T06). The same again changes nothing.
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
		}
		return s.answer(w, r, q, c, x.ID, http.StatusOK)
	}
}

// delete answers DELETE /app/classes/{id}/labs/{lid}: 204, a draft only
// (409 lab_open: once open, students may have answered).
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	if x.State != Draft {
		return httpx.Conflict("lab_open", "only a draft lab can be deleted")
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
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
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
