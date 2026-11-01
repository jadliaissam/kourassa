// Package participation is the professor's +1 / −1 marks for students of a
// class (M1-T16): given from the live roster (with the session) or from the
// student's page (without), listed per student, deleted (undo or history).
// Professor-only: no student route reads them. Spec:
// docs/specs/participation.md.
package participation

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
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
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Tags are the quick tags: the first four for a +1, the others for a −1.
var (
	PlusTags  = []string{"answer", "question", "help", "board"}
	MinusTags = []string{"chatter", "phone", "unprepared", "disruption"}
)

const (
	noteMax  = 200
	pageSize = 50
)

// Service serves the marks.
type Service struct{ pool *pgxpool.Pool }

// New returns the service.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Routes registers the professor's routes (the class owner, active org).
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /app/classes/{id}/participation", authz.Professor, s.run(authz.Create, s.create))
	reg.Handle("GET /app/classes/{id}/participation", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("GET /app/classes/{id}/participation/totals", authz.Professor, s.run(authz.Read, s.totals))
	reg.Handle("DELETE /app/classes/{id}/participation/{markId}", authz.Professor, s.run(authz.Delete, s.delete))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// Mark is a mark as the API returns it.
type Mark struct {
	ID        uuid.UUID  `json:"id"`
	MemberID  uuid.UUID  `json:"member_id"`
	SessionID *uuid.UUID `json:"session_id"`
	Value     int16      `json:"value"`
	Tag       *string    `json:"tag"`
	Note      *string    `json:"note"`
	CreatedAt time.Time  `json:"created_at"`
}

func view(m dbq.ParticipationMark) Mark {
	return Mark{ID: m.ID, MemberID: m.MemberID, SessionID: m.SessionID, Value: m.Value, Tag: m.Tag, Note: m.Note, CreatedAt: m.CreatedAt}
}

func classID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// create answers POST .../participation {member_id, value, tag?, note?,
// session_id?}: 201 {mark}. The member is an active student of the class;
// the session, when given, is one of the class's. Audited.
func (s *Service) create(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		MemberID  uuid.UUID  `json:"member_id"`
		SessionID *uuid.UUID `json:"session_id"`
		Value     int16      `json:"value"`
		Tag       *string    `json:"tag"`
		Note      *string    `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Value != 1 && in.Value != -1 {
		return httpx.BadRequest("invalid_value", "value is 1 or -1")
	}
	if in.Tag != nil {
		tags := PlusTags
		if in.Value == -1 {
			tags = MinusTags
		}
		if !slices.Contains(tags, *in.Tag) {
			return httpx.BadRequest("invalid_tag", "this tag is not one of this kind of mark's")
		}
	}
	if in.Note != nil {
		n := strings.TrimSpace(*in.Note)
		switch {
		case n == "":
			in.Note = nil
		case !utf8.ValidString(n) || strings.ContainsRune(n, 0) || utf8.RuneCountInString(n) > noteMax:
			return httpx.BadRequest("invalid_note", "the note is at most 200 characters")
		default:
			in.Note = &n
		}
	}
	cid, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	if _, err := q.GetActiveMember(ctx, dbq.GetActiveMemberParams{MemberID: in.MemberID, ClassID: c.ID, OrgID: c.OrgID}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.BadRequest("invalid_member", "this student is not an active member of the class")
	} else if err != nil {
		return err
	}
	if in.SessionID != nil {
		if _, err := q.SessionOfClass(ctx, dbq.SessionOfClassParams{ID: *in.SessionID, ClassID: c.ID, OrgID: c.OrgID}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.BadRequest("invalid_session", "this session is not an opened session of the class")
		} else if err != nil {
			return err
		}
	}
	m, err := q.CreateParticipationMark(ctx, dbq.CreateParticipationMarkParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, MemberID: in.MemberID,
		SessionID: in.SessionID, Value: in.Value, Tag: in.Tag, Note: in.Note, CreatedBy: a.AccountID})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "participation.mark_added", "class", c.ID,
		map[string]any{"mark": m.ID, "member": m.MemberID, "value": m.Value, "tag": m.Tag, "session": m.SessionID}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Mark{"mark": view(m)})
}

// list answers GET .../participation?member_id=&before=: {marks, next} for
// one student, newest first, 50 a page (next: the cursor, or "").
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := classID(r)
	if err != nil {
		return err
	}
	member, err := uuid.Parse(r.URL.Query().Get("member_id"))
	if err != nil {
		return httpx.BadRequest("invalid_member", "member_id is required")
	}
	p := dbq.ListParticipationMarksParams{MemberID: member, Lim: pageSize + 1}
	if before := r.URL.Query().Get("before"); before != "" {
		at, id, ok := parseCursor(before)
		if !ok {
			return httpx.BadRequest("invalid_cursor", "bad cursor")
		}
		p.BeforeAt, p.BeforeID = &at, &id
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	p.OrgID, p.ClassID = c.OrgID, c.ID
	rows, err := q.ListParticipationMarks(ctx, p)
	if err != nil {
		return err
	}
	next := ""
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		last := rows[len(rows)-1]
		next = strconv.FormatInt(last.CreatedAt.UnixMicro(), 10) + "_" + last.ID.String()
	}
	out := make([]Mark, 0, len(rows))
	for _, m := range rows {
		out = append(out, view(m))
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"marks": out, "next": next})
}

func parseCursor(s string) (time.Time, uuid.UUID, bool) {
	us, idStr, ok := strings.Cut(s, "_")
	if !ok {
		return time.Time{}, uuid.Nil, false
	}
	n, err := strconv.ParseInt(us, 10, 64)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return time.Time{}, uuid.Nil, false
	}
	return time.UnixMicro(n), id, true
}

// Total is a member's count of +1 and −1 in the class.
type Total struct {
	MemberID uuid.UUID `json:"member_id"`
	Plus     int32     `json:"plus"`
	Minus    int32     `json:"minus"`
}

// totals answers GET .../participation/totals: {totals} for every member
// with a mark (one row per member; the live roster's +n / −n).
func (s *Service) totals(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	rows, err := q.ParticipationTotals(ctx, dbq.ParticipationTotalsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	out := make([]Total, 0, len(rows))
	for _, t := range rows {
		out = append(out, Total{MemberID: t.MemberID, Plus: t.Plus, Minus: t.Minus})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Total{"totals": out})
}

// delete answers DELETE .../participation/{markId}: the undo in the toast and
// the delete from the history. 204; audited.
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := classID(r)
	if err != nil {
		return err
	}
	mid, err := uuid.Parse(r.PathValue("markId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	m, err := q.DeleteParticipationMark(ctx, dbq.DeleteParticipationMarkParams{ID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "participation.mark_deleted", "class", c.ID,
		map[string]any{"mark": m.ID, "member": m.MemberID, "value": m.Value}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
