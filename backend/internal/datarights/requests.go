package datarights

// Staff requests (DR-T01s): a professor asks the platform admin to export or
// delete the data of a student of theirs; the admin rejects, or approves by
// doing it (staff.go). Spec: docs/specs/data-rights.md "Staff requests
// (DR-T01s)".

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

const (
	// MaxRequestText bounds a request's reason and a rejection's note.
	MaxRequestText = 500
	pageDefault    = 20
	pageMax        = 50
)

// Request kinds and states.
const (
	KindExport   = "export"
	KindDeletion = "deletion"
)

var requestStates = map[string]bool{"open": true, "withdrawn": true, "rejected": true, "approved": true, "cancelled": true}

// StudentRef is the student a request is about, as the professor sees it.
type StudentRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
}

// Request is a request as its professor sees it: never the file, never who
// decided.
type Request struct {
	ID           uuid.UUID  `json:"id"`
	Kind         string     `json:"kind"`
	State        string     `json:"state"`
	Student      StudentRef `json:"student"`
	Reason       string     `json:"reason"`
	DecisionNote *string    `json:"decision_note"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
	CancelledAt  *time.Time `json:"cancelled_at"`
}

// AdminStudent is the student a request is about, as the admin sees it.
type AdminStudent struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	Status      string    `json:"status"`
}

// Person is the professor who asked.
type Person struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
}

// AdminRequest is a request as the platform admin sees it.
type AdminRequest struct {
	ID           uuid.UUID    `json:"id"`
	Kind         string       `json:"kind"`
	State        string       `json:"state"`
	Student      AdminStudent `json:"student"`
	Requester    Person       `json:"requester"`
	Reason       string       `json:"reason"`
	DecisionNote *string      `json:"decision_note"`
	CreatedAt    time.Time    `json:"created_at"`
	DecidedAt    *time.Time   `json:"decided_at"`
	CancelledAt  *time.Time   `json:"cancelled_at"`
}

func adminRequestOf(x dbq.ListOrgDataRequestsRow) AdminRequest {
	return AdminRequest{ID: x.ID, Kind: x.Kind, State: x.State,
		Student:   AdminStudent{ID: x.StudentID, DisplayName: x.StudentName, Email: x.StudentEmail, Status: x.StudentStatus},
		Requester: Person{ID: x.RequestedBy, DisplayName: x.RequesterName, Email: x.RequesterEmail},
		Reason:    x.Reason, DecisionNote: x.DecisionNote, CreatedAt: x.CreatedAt, DecidedAt: x.DecidedAt, CancelledAt: x.CancelledAt}
}

func adminRequestOne(x dbq.GetDataRequestRow) AdminRequest {
	return adminRequestOf(dbq.ListOrgDataRequestsRow{ID: x.ID, StudentID: x.StudentID, RequestedBy: x.RequestedBy, Kind: x.Kind,
		Reason: x.Reason, State: x.State, DecisionNote: x.DecisionNote, DecidedAt: x.DecidedAt, CancelledAt: x.CancelledAt,
		CreatedAt: x.CreatedAt, StudentName: x.StudentName, StudentEmail: x.StudentEmail, StudentStatus: x.StudentStatus,
		RequesterName: x.RequesterName, RequesterEmail: x.RequesterEmail})
}

func requestOf(x dbq.ListProfessorDataRequestsRow) Request {
	return Request{ID: x.ID, Kind: x.Kind, State: x.State, Student: StudentRef{ID: x.StudentID, DisplayName: x.StudentName},
		Reason: x.Reason, DecisionNote: x.DecisionNote, CreatedAt: x.CreatedAt, DecidedAt: x.DecidedAt, CancelledAt: x.CancelledAt}
}

func requestOne(x dbq.GetDataRequestRow) Request {
	return Request{ID: x.ID, Kind: x.Kind, State: x.State, Student: StudentRef{ID: x.StudentID, DisplayName: x.StudentName},
		Reason: x.Reason, DecisionNote: x.DecisionNote, CreatedAt: x.CreatedAt, DecidedAt: x.DecidedAt, CancelledAt: x.CancelledAt}
}

// requestText checks a reason or a note: trimmed, 1 to MaxRequestText
// characters, no control character but line breaks and tabs. Empty is
// nil when optional.
func requestText(v, code string, optional bool) (*string, error) {
	v = strings.TrimSpace(v)
	bad := httpx.BadRequest(code, "1 to 500 characters, no control characters")
	if v == "" {
		if optional {
			return nil, nil
		}
		return nil, bad
	}
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > MaxRequestText {
		return nil, bad
	}
	for _, c := range v {
		if (c < 0x20 && c != '\n' && c != '\r' && c != '\t') || c == 0x7f {
			return nil, bad
		}
	}
	return &v, nil
}

// requestCursor and parseRequestCursor: the lists' keyset on (created_at, id).
func requestCursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + " " + id.String()))
}

// requestPage reads ?limit= (1 to 50, default 20) and ?before= (a cursor).
func requestPage(r *http.Request) (lim int, at *time.Time, id *uuid.UUID, err error) {
	lim = pageDefault
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > pageMax {
			return 0, nil, nil, httpx.BadRequest("bad_limit", "limit: 1 to 50")
		}
		lim = n
	}
	c := r.URL.Query().Get("before")
	if c == "" {
		return lim, nil, nil, nil
	}
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return 0, nil, nil, bad
	}
	ts, ids, ok := strings.Cut(string(b), " ")
	if !ok {
		return 0, nil, nil, bad
	}
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return 0, nil, nil, bad
	}
	u, err := uuid.Parse(ids)
	if err != nil {
		return 0, nil, nil, bad
	}
	return lim, &t, &u, nil
}

// tellDecided writes the professor's bell for a decided request (in the
// action's transaction) and returns the recipients for notify.Tell, which
// runs last.
func tellDecided(ctx context.Context, q *dbq.Queries, a auth.Actor, org, request, professor uuid.UUID, kind, state string) ([]uuid.UUID, error) {
	return notify.Accounts(ctx, q, org, nil, []uuid.UUID{professor}, notify.DataRequestDecided,
		map[string]string{"request": request.String(), "kind": kind, "state": state}, a.AccountID)
}

// createRequest answers POST /app/data-requests {student_id, kind, reason}
// (a professor): 201 {request}. Only for a student of theirs (an active
// member of a class they own, a project or a PhD record they supervise, in
// the active org); any other is 404. One open request per student and kind.
func (s *Service) createRequest(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in struct {
		StudentID string `json:"student_id"`
		Kind      string `json:"kind"`
		Reason    string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Kind != KindExport && in.Kind != KindDeletion {
		return httpx.BadRequest("invalid_kind", "kind: export or deletion")
	}
	reason, err := requestText(in.Reason, "invalid_reason", false)
	if err != nil {
		return err
	}
	student, err := uuid.Parse(in.StudentID)
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	var out Request
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		mine, err := q.IsProfessorsStudent(ctx, dbq.IsProfessorsStudentParams{StudentID: student, OrgID: org, ProfessorID: a.AccountID})
		if err != nil {
			return err
		}
		if !mine {
			return httpx.NotFound("not_found")
		}
		st, err := q.GetDataRightsStudent(ctx, dbq.GetDataRightsStudentParams{ID: student, OrgID: &org})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		switch {
		case st.Status == "pending_deletion" && in.Kind == KindDeletion:
			return httpx.Conflict("deletion_pending", "this account is already frozen for deletion")
		case st.Status != "active" && st.Status != "pending_deletion":
			return httpx.Conflict("account_not_active", "this account is not active")
		}
		id := db.NewID()
		row, err := q.CreateDataRequest(ctx, dbq.CreateDataRequestParams{ID: id, OrgID: org, StudentID: student, RequestedBy: a.AccountID, Kind: in.Kind, Reason: *reason})
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "student_data_requests_open_key" {
			return httpx.Conflict("request_open", "a request of this kind is already open for this student")
		} else if err != nil {
			return err
		}
		out = Request{ID: row.ID, Kind: in.Kind, State: "open", Student: StudentRef{ID: st.ID, DisplayName: st.DisplayName}, Reason: *reason, CreatedAt: row.CreatedAt}
		return audit.Org(ctx, q, a, org, "student.data_request_created", "data_request", id, map[string]any{"kind": in.Kind, "student": student})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Request{"request": out})
}

// listRequests answers GET /app/data-requests?student=&before=&limit= (a
// professor): their own requests in the active org, newest first.
func (s *Service) listRequests(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Read); err != nil {
		return err
	}
	var student *uuid.UUID
	if v := r.URL.Query().Get("student"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("bad_student", "student: an account id")
		}
		student = &id
	}
	lim, at, before, err := requestPage(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	out := []Request{}
	next := ""
	err = db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var rows []dbq.ListProfessorDataRequestsRow
		if student != nil {
			xs, err := q.ListProfessorStudentDataRequests(ctx, dbq.ListProfessorStudentDataRequestsParams{StudentID: *student, OrgID: a.ActiveOrgID,
				RequestedBy: a.AccountID, BeforeID: before, BeforeAt: at, Lim: int32(lim + 1)})
			if err != nil {
				return err
			}
			for _, x := range xs {
				rows = append(rows, dbq.ListProfessorDataRequestsRow(x))
			}
		} else {
			rows, err = q.ListProfessorDataRequests(ctx, dbq.ListProfessorDataRequestsParams{RequestedBy: a.AccountID, OrgID: a.ActiveOrgID,
				BeforeID: before, BeforeAt: at, Lim: int32(lim + 1)})
			if err != nil {
				return err
			}
		}
		if len(rows) > lim {
			rows = rows[:lim]
			next = requestCursor(rows[lim-1].CreatedAt, rows[lim-1].ID)
		}
		for _, x := range rows {
			out = append(out, requestOf(x))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"requests": out, "next": next})
}

// withdrawRequest answers POST /app/data-requests/{id}/withdraw (the
// professor who asked, while it is open): 200 {request}.
func (s *Service) withdrawRequest(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	var out Request
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		// RLS shows a professor only the requests they asked.
		cur, err := q.LockDataRequest(ctx, dbq.LockDataRequestParams{ID: id, OrgID: org})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cur.RequestedBy != a.AccountID) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if cur.State != "open" {
			return httpx.Conflict("request_closed", "this request is no longer open")
		}
		if _, err := q.WithdrawDataRequest(ctx, dbq.WithdrawDataRequestParams{ID: id, OrgID: org, RequestedBy: a.AccountID}); err != nil {
			return err
		}
		x, err := q.GetDataRequest(ctx, dbq.GetDataRequestParams{ID: id, OrgID: org})
		if err != nil {
			return err
		}
		out = requestOne(x)
		return audit.Org(ctx, q, a, org, "student.data_request_withdrawn", "data_request", id, map[string]any{"kind": cur.Kind})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Request{"request": out})
}

// adminTx runs fn in a transaction scoped to the URL's org ({id}; 404 for a
// malformed or unknown org), as the platform admin. An impersonation never
// gets here (its kind is the professor's), and authz.Authorize refuses one
// writing anyway.
func (s *Service) adminTx(r *http.Request, write bool, fn func(q *dbq.Queries, tx pgx.Tx, a auth.Actor, org uuid.UUID) error) error {
	a, _ := auth.ActorFrom(r.Context())
	act := authz.Read
	if write {
		act = authz.Update
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
		return err
	}
	if a.Impersonating() {
		return httpx.Forbidden(authz.CodeReadOnlyImpersonation)
	}
	org, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	scope := db.Scope{OrgID: org, AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: !write}
	return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.GetOrg(r.Context(), org); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		return fn(q, tx, a, org)
	})
}

// adminListRequests answers GET /app/admin/orgs/{id}/data-requests?state=
// &before=&limit=: the org's requests, newest first.
func (s *Service) adminListRequests(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	state := r.URL.Query().Get("state")
	if state != "" && !requestStates[state] {
		return httpx.BadRequest("bad_state", "state: open, withdrawn, rejected, approved or cancelled")
	}
	lim, at, before, err := requestPage(r)
	if err != nil {
		return err
	}
	out := []AdminRequest{}
	next := ""
	err = s.adminTx(r, false, func(q *dbq.Queries, _ pgx.Tx, _ auth.Actor, org uuid.UUID) error {
		ctx := r.Context()
		var rows []dbq.ListOrgDataRequestsRow
		if state != "" {
			xs, err := q.ListOrgDataRequestsByState(ctx, dbq.ListOrgDataRequestsByStateParams{OrgID: org, State: state, BeforeID: before, BeforeAt: at, Lim: int32(lim + 1)})
			if err != nil {
				return err
			}
			for _, x := range xs {
				rows = append(rows, dbq.ListOrgDataRequestsRow(x))
			}
		} else {
			rows, err = q.ListOrgDataRequests(ctx, dbq.ListOrgDataRequestsParams{OrgID: org, BeforeID: before, BeforeAt: at, Lim: int32(lim + 1)})
			if err != nil {
				return err
			}
		}
		if len(rows) > lim {
			rows = rows[:lim]
			next = requestCursor(rows[lim-1].CreatedAt, rows[lim-1].ID)
		}
		for _, x := range rows {
			out = append(out, adminRequestOf(x))
		}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"requests": out, "next": next})
}

// adminRejectRequest answers POST /app/admin/orgs/{id}/data-requests/
// {requestId}/reject {note?}: an open request is rejected, the note kept for
// the professor, who is told (bell). 200 {request}.
func (s *Service) adminRejectRequest(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Note string `json:"note"`
	}
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	note, err := requestText(in.Note, "invalid_note", true)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("requestId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	var out AdminRequest
	err = s.adminTx(r, true, func(q *dbq.Queries, tx pgx.Tx, a auth.Actor, org uuid.UUID) error {
		ctx := r.Context()
		cur, err := q.LockDataRequest(ctx, dbq.LockDataRequestParams{ID: id, OrgID: org})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if cur.State != "open" {
			return httpx.Conflict("request_closed", "this request is no longer open")
		}
		if _, err := q.RejectDataRequest(ctx, dbq.RejectDataRequestParams{ID: id, OrgID: org, DecidedBy: &a.AccountID, Note: note}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, org, "student.data_request_rejected", "data_request", id, map[string]any{"kind": cur.Kind}); err != nil {
			return err
		}
		x, err := q.GetDataRequest(ctx, dbq.GetDataRequestParams{ID: id, OrgID: org})
		if err != nil {
			return err
		}
		out = adminRequestOne(x)
		to, err := tellDecided(ctx, q, a, org, id, cur.RequestedBy, cur.Kind, "rejected")
		if err != nil {
			return err
		}
		return notify.Tell(ctx, q, to, notify.DataRequestDecided)
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]AdminRequest{"request": out})
}
