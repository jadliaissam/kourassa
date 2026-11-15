// Package announcements serves a class's announcements (M7-T02a): the
// class's owner writes them in Markdown to the whole class or one of its
// groups, now or at a scheduled time; they can be edited (marked edited
// once published) and deleted. Publishing (at once, or the sweeper when the
// time comes) notifies the students once (announcement.published, bell and
// email, publish.go); students read the published ones of their class and
// group (student.go). Spec: docs/specs/announcements.md.
package announcements

import (
	"encoding/base64"
	"errors"
	"net/http"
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
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// MaxTitle and MaxBody bound an announcement (runes; the table checks
	// the same).
	MaxTitle = 200
	MaxBody  = 20000
	// PageSize is a list's default page; MaxPage bounds it.
	PageSize = 20
	MaxPage  = 50
	// localLayout is publish_at's format, in the org's wall clock.
	localLayout = "2006-01-02T15:04"
	// bodyLimit is a write's JSON body cap: 20,000 characters, escaped.
	bodyLimit = 1 << 18
)

// States of an announcement, as the professor reads them.
const (
	Scheduled = "scheduled"
	Published = "published"
)

// Service serves the announcement routes and the publication sweeper on the
// request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns a Service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock sets the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the professor's routes (the class's owner in the active
// org; another's class 404) and the student's read.
func (s *Service) Routes(reg *authz.Registry) {
	base := "/app/classes/{id}/announcements"
	reg.Handle("GET "+base, authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST "+base, authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("PUT "+base+"/{aid}", authz.Professor, s.run(authz.Update, s.update))
	reg.Handle("DELETE "+base+"/{aid}", authz.Professor, s.run(authz.Delete, s.delete))
	reg.Handle("GET /app/me/classes/{id}/announcements", authz.Student, s.run(authz.Read, s.mine))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		w.Header().Set("Cache-Control", "no-store")
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

// Group is an announcement's group (null: the whole class).
type Group struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	Name string    `json:"name"`
}

// View is an announcement as its professor reads it.
type View struct {
	ID          uuid.UUID  `json:"id"`
	Group       *Group     `json:"group"`
	Title       string     `json:"title"`
	BodyMD      string     `json:"body_md"`
	State       string     `json:"state"`
	PublishAt   time.Time  `json:"publish_at"`
	PublishedAt *time.Time `json:"published_at"`
	EditedAt    *time.Time `json:"edited_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func group(id *uuid.UUID, kind, name *string) *Group {
	if id == nil || kind == nil || name == nil {
		return nil
	}
	return &Group{ID: *id, Kind: *kind, Name: *name}
}

func view(x dbq.ListAnnouncementsRow) View {
	state := Scheduled
	if x.PublishedAt != nil {
		state = Published
	}
	return View{x.ID, group(x.GroupID, x.GroupKind, x.GroupName), x.Title, x.BodyMd, state, x.PublishAt, x.PublishedAt, x.EditedAt, x.CreatedAt}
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
	if t == "" || utf8.RuneCountInString(t) > MaxTitle ||
		strings.ContainsFunc(t, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest("invalid_title", "a title of 1 to 200 characters is required")
	}
	return t, nil
}

func body(b string) (string, error) {
	if utf8.RuneCountInString(b) > MaxBody || !utf8.ValidString(b) || strings.ContainsRune(b, 0) {
		return "", httpx.BadRequest("invalid_body", "the text is at most 20,000 characters")
	}
	return b, nil
}

// cursor and parseCursor: the lists' keyset on (publish_at, id).
func cursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + " " + id.String()))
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

// page reads ?limit= (1 to 50, default 20) and ?before= (a cursor).
func page(r *http.Request) (lim int, at *time.Time, id *uuid.UUID, err error) {
	qs := r.URL.Query()
	lim = PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > MaxPage {
			return 0, nil, nil, httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	if c := qs.Get("before"); c != "" {
		if at, id, err = parseCursor(c); err != nil {
			return 0, nil, nil, err
		}
	}
	return lim, at, id, nil
}

// list answers GET /app/classes/{id}/announcements?before=&limit=:
// {announcements, next}, the class's scheduled and published ones (not the
// deleted), latest publish_at first. An archived class's list still reads.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	c, err := classes.Owned(r.Context(), q, a, cid)
	if err != nil {
		return err
	}
	lim, at, id, err := page(r)
	if err != nil {
		return err
	}
	rows, err := q.ListAnnouncements(r.Context(), dbq.ListAnnouncementsParams{ClassID: c.ID, OrgID: c.OrgID, BeforeAt: at, BeforeID: id, Lim: int32(lim + 1)})
	if err != nil {
		return err
	}
	next := ""
	if len(rows) > lim {
		rows = rows[:lim]
		last := rows[lim-1]
		next = cursor(last.PublishAt, last.ID)
	}
	out := make([]View, 0, len(rows))
	for _, x := range rows {
		out = append(out, view(x))
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"announcements": out, "next": next})
}

// input is a create's or an update's body.
type input struct {
	Title   string     `json:"title"`
	BodyMD  string     `json:"body_md"`
	GroupID *uuid.UUID `json:"group_id"`
	// PublishAt is the org's wall clock (YYYY-MM-DDTHH:MM); "" now.
	PublishAt string `json:"publish_at"`
}

// checked is a validated input.
type checked struct {
	title, body string
	group       *uuid.UUID
	at          time.Time
}

// check validates in for class c: the group one of the class's, publish_at
// now ("" or within the current minute) or later; an earlier minute is 400
// publish_at_past. A publish_at that is keep's minute (the stored date sent
// back unchanged, even past: a form opened before the sweeper ran) keeps
// keep as is.
func (s *Service) check(r *http.Request, q *dbq.Queries, c dbq.Class, in input, now time.Time, keep *time.Time) (checked, error) {
	var x checked
	var err error
	if x.title, err = title(in.Title); err != nil {
		return x, err
	}
	if x.body, err = body(in.BodyMD); err != nil {
		return x, err
	}
	ctx := r.Context()
	if in.GroupID != nil {
		if _, err := q.GetClassGroup(ctx, dbq.GetClassGroupParams{ID: *in.GroupID, OrgID: c.OrgID, ClassID: c.ID}); errors.Is(err, pgx.ErrNoRows) {
			return x, httpx.BadRequest("invalid_group", "not a group of this class")
		} else if err != nil {
			return x, err
		}
		x.group = in.GroupID
	}
	x.at = now
	if in.PublishAt != "" {
		org, err := q.GetOrg(ctx, c.OrgID)
		if err != nil {
			return x, err
		}
		loc, err := time.LoadLocation(org.Timezone)
		if err != nil {
			loc = time.UTC
		}
		t, err := time.ParseInLocation(localLayout, in.PublishAt, loc)
		if err != nil {
			return x, httpx.BadRequest("invalid_publish_at", "publish_at is a local date and time, YYYY-MM-DDTHH:MM")
		}
		if keep != nil && keep.Truncate(time.Minute).Equal(t) {
			x.at = *keep
			return x, nil
		}
		if t.Before(now.Truncate(time.Minute)) {
			return x, httpx.BadRequest("publish_at_past", "publish_at is now or later")
		}
		if t.After(now) {
			x.at = t
		}
	}
	return x, nil
}

func sameGroup(a, b *uuid.UUID) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// answer writes the announcement id of class c as its professor reads it.
func answer(w http.ResponseWriter, r *http.Request, q *dbq.Queries, c dbq.Class, id uuid.UUID, status int) error {
	x, err := q.GetAnnouncement(r.Context(), dbq.GetAnnouncementParams{ID: id, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	return httpx.JSON(w, status, map[string]View{"announcement": view(dbq.ListAnnouncementsRow(x))})
}

// create answers POST /app/classes/{id}/announcements {title, body_md,
// group_id, publish_at}: 201 {announcement}. publish_at "" (or the current
// minute) publishes at once and notifies; later schedules it (the sweeper
// publishes it then).
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	now := s.now()
	x, err := s.check(r, q, c, in, now, nil)
	if err != nil {
		return err
	}
	id := db.NewID()
	if err := q.CreateAnnouncement(ctx, dbq.CreateAnnouncementParams{ID: id, OrgID: c.OrgID, ClassID: c.ID, GroupID: x.group, AuthorID: a.AccountID,
		Title: x.title, BodyMd: x.body, PublishAt: x.at}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "announcement.created", "announcement", id,
		map[string]any{"class": c.ID, "group": x.group, "scheduled": x.at.After(now)}); err != nil {
		return err
	}
	// Last: the publication's events.
	if !x.at.After(now) {
		if _, err := publish(ctx, q, c.OrgID, id, now, a.AccountID); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, id, http.StatusCreated)
}

// update answers PUT /app/classes/{id}/announcements/{aid} {title, body_md,
// group_id, publish_at}: {announcement}. A scheduled one changes all four
// (publish_at "" publishes it now). A published one changes its title and
// text only, marked edited and never notified again; another group or
// another publish_at ("" or its own date: unchanged) is 409
// announcement_published.
func (s *Service) update(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	cur, err := q.LockAnnouncement(ctx, dbq.LockAnnouncementParams{ID: aid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	now := s.now()
	published := cur.PublishedAt != nil
	conflict := httpx.Conflict("announcement_published", "a published announcement keeps its group and date")
	if published && !sameGroup(in.GroupID, cur.GroupID) {
		return conflict
	}
	x, err := s.check(r, q, c, in, now, &cur.PublishAt)
	if err != nil {
		return err
	}
	if published {
		if in.PublishAt != "" && !x.at.Equal(cur.PublishAt) {
			return conflict
		}
		x.at = cur.PublishAt
	}
	var changed []string
	if x.title != cur.Title {
		changed = append(changed, "title")
	}
	if x.body != cur.BodyMd {
		changed = append(changed, "body")
	}
	if !sameGroup(x.group, cur.GroupID) {
		changed = append(changed, "group")
	}
	if !x.at.Equal(cur.PublishAt) {
		changed = append(changed, "publish_at")
	}
	if len(changed) == 0 {
		return answer(w, r, q, c, aid, http.StatusOK)
	}
	p := dbq.UpdateAnnouncementParams{ID: aid, ClassID: c.ID, OrgID: c.OrgID, GroupID: x.group, Title: x.title, BodyMd: x.body, PublishAt: x.at}
	if published {
		p.EditedAt = &now
	}
	if err := q.UpdateAnnouncement(ctx, p); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "announcement.updated", "announcement", aid, map[string]any{"class": c.ID, "changed": changed}); err != nil {
		return err
	}
	// Last: the events. An edit after publication refreshes the open tabs
	// and notifies no one; a scheduled one whose time is now is published.
	if published {
		if err := emit(ctx, q, c.ID, EventUpdated, aid); err != nil {
			return err
		}
	} else if !x.at.After(now) {
		if _, err := publish(ctx, q, c.OrgID, aid, now, a.AccountID); err != nil {
			return err
		}
	}
	return answer(w, r, q, c, aid, http.StatusOK)
}

// delete answers DELETE /app/classes/{id}/announcements/{aid}: 204. The
// announcement leaves the lists (kept as deleted); a scheduled one is never
// published. Its earlier notifications stay (the bell's link opens the
// class).
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	aid, err := pathID(r, "aid")
	if err != nil {
		return err
	}
	cur, err := q.LockAnnouncement(ctx, dbq.LockAnnouncementParams{ID: aid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if _, err := q.DeleteAnnouncement(ctx, dbq.DeleteAnnouncementParams{ID: aid, ClassID: c.ID, OrgID: c.OrgID, Now: s.now()}); err != nil {
		return err
	}
	published := cur.PublishedAt != nil
	if err := audit.Org(ctx, q, a, c.OrgID, "announcement.deleted", "announcement", aid, map[string]any{"class": c.ID, "published": published}); err != nil {
		return err
	}
	if published {
		if err := emit(ctx, q, c.ID, EventDeleted, aid); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
