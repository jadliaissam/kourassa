package surveys

// A survey's holder (SG-T01s, docs/plans/SURVEYS-GLOBAL.md §2): the class
// a class survey belongs to, or the professor who owns a global survey.
// The professor's handlers take an owner (how a route resolves its holder)
// and read and write through the holder, so one handler serves both kinds.
// Child rows are always read by survey_id and org_id; a child's class_id
// comes from its survey row (the queries read it), never from the request.

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// holder is what a survey belongs to, resolved for the caller.
type holder struct {
	OrgID uuid.UUID
	// ClassID is the class of a class survey, nil for a global survey.
	ClassID *uuid.UUID
	// OwnerID is the professor: the class's owner, or the global survey's.
	OwnerID uuid.UUID
	// Title is the class's title, "" for a global survey.
	Title string
	// ReadOnly is the reason writes are refused ("" when they are not). A
	// write resolver refuses it itself; a read keeps it for the view.
	ReadOnly string
	// class is the class row (nil for a global survey).
	class *dbq.Class
}

// global reports a global survey's holder.
func (h holder) global() bool { return h.ClassID == nil }

// globalOwner is the owner_id a new survey stores: the owner for a global
// survey, nil for a class survey (its owner is its class's).
func (h holder) globalOwner() *uuid.UUID {
	if !h.global() {
		return nil
	}
	id := h.OwnerID
	return &id
}

func classHolder(c dbq.Class) holder {
	id := c.ID
	return holder{OrgID: c.OrgID, ClassID: &id, OwnerID: c.OwnerID, Title: c.Title, class: &c}
}

// owner is how a route resolves the holder: read for the reads, write
// (locked, read-only refused) for the writes.
type owner struct {
	read  func(r *http.Request, a auth.Actor, q *dbq.Queries) (holder, error)
	write func(r *http.Request, a auth.Actor, q *dbq.Queries) (holder, error)
}

// classOwner: the caller's class of the path ({id}); classes.Owned for a
// read, classes.Locked for a write (409 class_read_only).
var classOwner = owner{
	read: func(r *http.Request, a auth.Actor, q *dbq.Queries) (holder, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return holder{}, err
		}
		c, err := classes.Owned(r.Context(), q, a, id)
		if err != nil {
			return holder{}, err
		}
		return classHolder(c), nil
	},
	write: func(r *http.Request, a auth.Actor, q *dbq.Queries) (holder, error) {
		id, err := pathID(r, "id")
		if err != nil {
			return holder{}, err
		}
		c, err := classes.Locked(r.Context(), q, a, id)
		if err != nil {
			return holder{}, err
		}
		return classHolder(c), nil
	},
}

// globalOwner: the caller, a professor working in the active org (the
// session holds an active membership and an active account), as the owner
// of global surveys. The org archived makes them read-only: a write
// answers 409 survey_read_only. The survey row itself is locked by
// lockedSurvey.
var globalOwner = owner{
	read: func(r *http.Request, a auth.Actor, q *dbq.Queries) (holder, error) {
		return globalHolder(r.Context(), a, q)
	},
	write: func(r *http.Request, a auth.Actor, q *dbq.Queries) (holder, error) {
		h, err := globalHolder(r.Context(), a, q)
		if err == nil && h.ReadOnly != "" {
			err = errSurveyReadOnly(h.ReadOnly)
		}
		return h, err
	},
}

func globalHolder(ctx context.Context, a auth.Actor, q *dbq.Queries) (holder, error) {
	if a.Kind != db.RoleProfessor || a.ActiveOrgID == uuid.Nil {
		return holder{}, httpx.NotFound("not_found")
	}
	o, err := q.GetOrg(ctx, a.ActiveOrgID)
	if err != nil {
		return holder{}, noRows(err)
	}
	h := holder{OrgID: a.ActiveOrgID, OwnerID: a.AccountID}
	// The owner is the actor: the session drops an org whose membership
	// ended (every route then answers 404), and an inactive account has no
	// session.
	if o.ArchivedAt != nil {
		h.ReadOnly = "org_archived"
	}
	return h, nil
}

// meta is an audit event's metadata with the holder: {class} (null for a
// global survey) and, for a global survey, scope global.
func (h holder) meta(m map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m["class"] = h.ClassID
	if h.global() {
		m["scope"] = ScopeGlobal
	}
	return m
}

// lockOwner serializes a global survey's owner's creates and openings
// until the commit, so the bounds on their surveys hold (a class survey's
// are held by its class's lock).
func (h holder) lockOwner(ctx context.Context, q *dbq.Queries) error {
	if !h.global() {
		return nil
	}
	return q.LockGlobalSurveysOfOwner(ctx, h.OwnerID.String())
}

// boundName names the holder in the bound's message.
func (h holder) boundName() string {
	if h.global() {
		return "owner"
	}
	return "class"
}

// errSurveyReadOnly is the refusal of a write on a read-only global survey.
func errSurveyReadOnly(reason string) error {
	return httpx.Conflict("survey_read_only", "this survey is read-only ("+reason+")")
}

// surveys lists the holder's surveys with their counts (one when id is set).
func (h holder) surveys(ctx context.Context, q *dbq.Queries, id *uuid.UUID) ([]dbq.ListSurveysRow, error) {
	if !h.global() {
		return q.ListSurveys(ctx, dbq.ListSurveysParams{ClassID: *h.ClassID, OrgID: h.OrgID, ID: id})
	}
	xs, err := q.ListGlobalSurveys(ctx, dbq.ListGlobalSurveysParams{OwnerID: h.OwnerID, OrgID: h.OrgID, ID: id})
	out := make([]dbq.ListSurveysRow, len(xs))
	for i, x := range xs {
		out[i] = dbq.ListSurveysRow(x)
	}
	return out, err
}

// count is how many surveys the holder has (the MaxSurveys bound).
func (h holder) count(ctx context.Context, q *dbq.Queries) (int64, error) {
	if !h.global() {
		return q.CountSurveys(ctx, dbq.CountSurveysParams{ClassID: *h.ClassID, OrgID: h.OrgID})
	}
	return q.CountGlobalSurveys(ctx, dbq.CountGlobalSurveysParams{OwnerID: h.OwnerID, OrgID: h.OrgID})
}

// held handles one professor's route with its owner.
type held func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, o owner) error

// with binds a held handler to an owner.
func with(o owner, h held) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		return h(w, r, a, q, o)
	}
}

// locked resolves the holder for a write, then locks its survey of the
// path ({sid}) until the commit: 404 for a survey not the holder's.
func locked(r *http.Request, a auth.Actor, q *dbq.Queries, o owner) (holder, dbq.Survey, error) {
	h, err := o.write(r, a, q)
	if err != nil {
		return h, dbq.Survey{}, err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return h, dbq.Survey{}, err
	}
	sv, err := q.LockSurvey(r.Context(), dbq.LockSurveyParams{ID: sid, OrgID: h.OrgID, ClassID: h.ClassID, OwnerID: h.OwnerID})
	return h, sv, noRows(err)
}

// holderSurvey resolves the holder for a read and loads its survey of the
// path ({sid}) with its counts: 404 for a survey not the holder's.
func holderSurvey(r *http.Request, a auth.Actor, q *dbq.Queries, o owner) (holder, dbq.ListSurveysRow, error) {
	h, err := o.read(r, a, q)
	if err != nil {
		return h, dbq.ListSurveysRow{}, err
	}
	sid, err := pathID(r, "sid")
	if err != nil {
		return h, dbq.ListSurveysRow{}, err
	}
	xs, err := h.surveys(r.Context(), q, &sid)
	if err != nil {
		return h, dbq.ListSurveysRow{}, err
	}
	if len(xs) == 0 {
		return h, dbq.ListSurveysRow{}, httpx.NotFound("not_found")
	}
	return h, xs[0], nil
}
