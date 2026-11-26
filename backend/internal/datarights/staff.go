package datarights

// The platform admin's export and deletion of a student's data (DR-T01s),
// on the student's own export (collect, writeZip) and deletion (the sweeper's
// purge) machinery. Doing it approves the student's open request of that
// kind. Spec: docs/specs/data-rights.md "Staff requests (DR-T01s)".

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// StudentDataRights is the admin's view of one student's data rights.
type StudentDataRights struct {
	ID          uuid.UUID  `json:"id"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	DeletionAt  *time.Time `json:"deletion_at"`
	// DeletionBy is "student" (her own) or "staff"; nil with no deletion.
	DeletionBy *string `json:"deletion_by"`
}

// staffRefusal maps a definer's error code to the API error.
func staffRefusal(code string) error {
	switch code {
	case "not_found":
		return httpx.NotFound("not_found")
	case "account_not_active":
		return httpx.Conflict(code, "this account is not active")
	case "deletion_scheduled":
		return httpx.Conflict(code, "a deletion is already scheduled by the staff")
	case "deletion_due":
		return httpx.Conflict(code, "the deletion is due: the purge may have begun")
	case "no_deletion":
		return httpx.Conflict(code, "no deletion is pending")
	case "not_staff_deletion":
		return httpx.Conflict(code, "the student asked for this deletion: only she can cancel it, by signing in")
	}
	return fmt.Errorf("datarights: unknown refusal %q", code)
}

// staffStudent reads the URL's student ({studentId}) in the org: 404 for a
// malformed id, an account of another org or one that is not a student.
func staffStudent(ctx context.Context, r *http.Request, q *dbq.Queries, org uuid.UUID) (dbq.GetDataRightsStudentRow, error) {
	id, err := uuid.Parse(r.PathValue("studentId"))
	if err != nil {
		return dbq.GetDataRightsStudentRow{}, httpx.NotFound("not_found")
	}
	st, err := q.GetDataRightsStudent(ctx, dbq.GetDataRightsStudentParams{ID: id, OrgID: &org})
	if errors.Is(err, pgx.ErrNoRows) {
		return st, httpx.NotFound("not_found")
	}
	return st, err
}

// spendReauth spends this session's re-authentication (within
// auth.ReauthWindow), else 403 reauth_required. A later refusal rolls the
// transaction back, so it is spent only when the action happens.
func (s *Service) spendReauth(ctx context.Context, q *dbq.Queries, a auth.Actor) error {
	since := s.now().Add(-auth.ReauthWindow)
	if _, err := q.SpendSessionReauth(ctx, dbq.SpendSessionReauthParams{ID: a.SessionID, Since: &since}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.Forbidden("reauth_required")
	} else if err != nil {
		return err
	}
	return nil
}

// approve marks the student's open request of kind approved (the admin did
// it), audits it and writes its professor's bell. It returns the bell's
// recipients for notify.Tell, which runs last in the transaction.
func approve(ctx context.Context, q *dbq.Queries, a auth.Actor, org, student uuid.UUID, kind string) ([]uuid.UUID, error) {
	rows, err := q.ApproveDataRequests(ctx, dbq.ApproveDataRequestsParams{DecidedBy: &a.AccountID, OrgID: org, StudentID: student, Kind: kind})
	if err != nil {
		return nil, err
	}
	var to []uuid.UUID
	for _, x := range rows {
		if err := audit.Org(ctx, q, a, org, "student.data_request_approved", "data_request", x.ID, map[string]any{"kind": kind}); err != nil {
			return nil, err
		}
		t, err := tellDecided(ctx, q, a, org, x.ID, x.RequestedBy, kind, "approved")
		if err != nil {
			return nil, err
		}
		to = append(to, t...)
	}
	return to, nil
}

func deletionDate(at time.Time, tz string) string {
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return at.In(loc).Format("02/01/2006")
}

// adminStudentDataRights answers GET /app/admin/orgs/{id}/students/
// {studentId}/data-rights: the account's deletion state and its open
// requests.
func (s *Service) adminStudentDataRights(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	var out struct {
		Student  StudentDataRights `json:"student"`
		Requests []AdminRequest    `json:"requests"`
	}
	out.Requests = []AdminRequest{}
	err := s.adminTx(r, false, func(q *dbq.Queries, _ pgx.Tx, _ auth.Actor, org uuid.UUID) error {
		ctx := r.Context()
		st, err := staffStudent(ctx, r, q, org)
		if err != nil {
			return err
		}
		out.Student = StudentDataRights{ID: st.ID, DisplayName: st.DisplayName, Email: st.Email, Status: st.Status}
		if st.Status == "pending_deletion" && st.DeletionRequestedAt != nil {
			at := st.DeletionRequestedAt.Add(Grace)
			by := "student"
			if st.DeletionSource != nil {
				by = "staff"
			}
			out.Student.DeletionAt, out.Student.DeletionBy = &at, &by
		}
		rows, err := q.ListStudentOpenDataRequests(ctx, dbq.ListStudentOpenDataRequestsParams{StudentID: st.ID, OrgID: org})
		for _, x := range rows {
			out.Requests = append(out.Requests, adminRequestOf(dbq.ListOrgDataRequestsRow(x)))
		}
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// adminExport answers POST /app/admin/orgs/{id}/students/{studentId}/export:
// the student's own export (the same file), read in her own scope so RLS
// gives exactly what she would get; then, in the admin's scope, the
// re-authentication is spent, her open export request approved and the
// export audited (actor the admin), committed before the stream.
func (s *Service) adminExport(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	var st dbq.GetDataRightsStudentRow
	var org uuid.UUID
	if err := s.adminTx(r, false, func(q *dbq.Queries, _ pgx.Tx, _ auth.Actor, o uuid.UUID) (err error) {
		org = o
		st, err = staffStudent(ctx, r, q, o)
		return err
	}); err != nil {
		return err
	}
	var out Export
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org, AccountID: st.ID, Role: db.RoleStudent, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		out, err = s.collect(ctx, tx, st.ID, org)
		return err
	}); err != nil {
		return err
	}
	err := s.adminTx(r, true, func(q *dbq.Queries, _ pgx.Tx, a auth.Actor, _ uuid.UUID) error {
		if err := s.spendReauth(ctx, q, a); err != nil {
			return err
		}
		to, err := approve(ctx, q, a, org, st.ID, KindExport)
		if err != nil {
			return err
		}
		meta := exportCounts(out)
		meta["by"] = "admin"
		if err := audit.Org(ctx, q, a, org, "student.data_exported", "account", st.ID, meta); err != nil {
			return err
		}
		return notify.Tell(ctx, q, to, notify.DataRequestDecided)
	})
	if err != nil {
		return err
	}
	stream(w, r, out)
	return nil
}

// adminScheduleDeletion answers POST /app/admin/orgs/{id}/students/
// {studentId}/deletion: after a re-authentication, the student is frozen
// for Grace on the staff's behalf (app_schedule_staff_deletion; her own
// pending deletion is taken over with its date), her sessions end, her open
// deletion request is approved, and she is emailed (the institution did
// it; no reason). Neither signing in nor a password reset cancels it; the
// sweeper purges it as any deletion. 202 {deletion_at, previous}.
func (s *Service) adminScheduleDeletion(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	var res struct {
		Error       string    `json:"error"`
		RequestedAt time.Time `json:"requested_at"`
		Previous    string    `json:"previous"`
	}
	err := s.adminTx(r, true, func(q *dbq.Queries, tx pgx.Tx, a auth.Actor, org uuid.UUID) error {
		st, err := staffStudent(ctx, r, q, org)
		if err != nil {
			return err
		}
		if err := s.spendReauth(ctx, q, a); err != nil {
			return err
		}
		raw, err := q.ScheduleStaffDeletion(ctx, dbq.ScheduleStaffDeletionParams{OrgID: org, StudentID: st.ID})
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &res); err != nil {
			return fmt.Errorf("datarights: decode schedule: %w", err)
		}
		if res.Error != "" {
			return staffRefusal(res.Error)
		}
		if _, err := q.DeleteAllAccountSessions(ctx, st.ID); err != nil {
			return err
		}
		// Her open reset links are spent: no link sent before (or kept by an
		// older binary, which cancels on a reset) can bring the account back.
		now := s.now()
		if err := q.SpendPasswordResets(ctx, dbq.SpendPasswordResetsParams{AccountID: st.ID, Now: &now}); err != nil {
			return err
		}
		to, err := approve(ctx, q, a, org, st.ID, KindDeletion)
		if err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, org, "student.deletion_scheduled", "account", st.ID, map[string]any{"previous": res.Previous}); err != nil {
			return err
		}
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "account_deletion_scheduled", To: st.Email, Locale: st.Locale,
			Data: map[string]string{"org": st.OrgName, "date": deletionDate(res.RequestedAt.Add(Grace), st.OrgTimezone)}}); err != nil {
			return err
		}
		return notify.Tell(ctx, q, to, notify.DataRequestDecided)
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusAccepted, map[string]any{"deletion_at": res.RequestedAt.Add(Grace), "previous": res.Previous})
}

// adminCancelDeletion answers DELETE /app/admin/orgs/{id}/students/
// {studentId}/deletion: a deletion the staff scheduled, within its Grace,
// is cancelled (app_cancel_staff_deletion), the approved deletion request
// becomes cancelled (its professor is told) and the student is emailed.
// A plain staff deletion gives the account back: 200 {status: "active",
// deletion_by: null}. A takeover of her own deletion gives back her own,
// on its date (signing in or a reset cancels it again): 200 {status:
// "pending_deletion", deletion_by: "student"}.
func (s *Service) adminCancelDeletion(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	var restored bool
	err := s.adminTx(r, true, func(q *dbq.Queries, tx pgx.Tx, a auth.Actor, org uuid.UUID) error {
		st, err := staffStudent(ctx, r, q, org)
		if err != nil {
			return err
		}
		code, err := q.CancelStaffDeletion(ctx, dbq.CancelStaffDeletionParams{OrgID: org, StudentID: st.ID})
		if err != nil {
			return err
		}
		switch code {
		case "active":
		case "self":
			restored = true
		default:
			return staffRefusal(code)
		}
		rows, err := q.CancelDeletionRequests(ctx, dbq.CancelDeletionRequestsParams{OrgID: org, StudentID: st.ID})
		if err != nil {
			return err
		}
		var to []uuid.UUID
		for _, x := range rows {
			t, err := tellDecided(ctx, q, a, org, x.ID, x.RequestedBy, KindDeletion, "cancelled")
			if err != nil {
				return err
			}
			to = append(to, t...)
		}
		meta := map[string]any{"by": "admin"}
		data := map[string]string{"org": st.OrgName, "url": s.baseURL + "/login"}
		if restored {
			// Her own deletion stays set for its date: the email says so.
			meta["restored"] = "self"
			if st.DeletionRequestedAt == nil {
				return errors.New("datarights: a restored deletion without its date")
			}
			data["date"] = deletionDate(st.DeletionRequestedAt.Add(Grace), st.OrgTimezone)
		}
		if err := audit.Org(ctx, q, a, org, "student.deletion_cancelled", "account", st.ID, meta); err != nil {
			return err
		}
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "account_deletion_cancelled", To: st.Email, Locale: st.Locale, Data: data}); err != nil {
			return err
		}
		return notify.Tell(ctx, q, to, notify.DataRequestDecided)
	})
	if err != nil {
		return err
	}
	if restored {
		return httpx.JSON(w, http.StatusOK, map[string]any{"status": "pending_deletion", "deletion_by": "student"})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"status": "active", "deletion_by": nil})
}
