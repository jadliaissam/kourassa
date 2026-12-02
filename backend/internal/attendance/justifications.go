package attendance

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/absence"
	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
)

// Absence justifications (M1-T21). A student justifies their own absent or
// late record with a file (uploaded first, purpose justification) and/or a
// note; the class's professor approves (the record becomes excused, as a
// correction) or rejects, with an optional note; the student is emailed.
// Spec: docs/specs/attendance.md.

const (
	justificationNoteMax = 1000
	decisionNoteMax      = 500
)

func (s *Service) justificationRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/me/classes/{id}/justifications", authz.Student, s.run(authz.Read, s.myJustifiable))
	reg.Handle("POST /app/me/classes/{id}/justifications", authz.Student, s.justify)
	reg.Handle("GET /app/classes/{id}/justifications", authz.Professor, s.run(authz.Read, s.listJustifications))
	reg.Handle("POST /app/classes/{id}/justifications/{jid}/approve", authz.Professor, s.decide("approved"))
	reg.Handle("POST /app/classes/{id}/justifications/{jid}/reject", authz.Professor, s.decide("rejected"))
}

// cleanText trims s and checks it is at most max characters (no NUL); ""
// means none.
func cleanText(s string, max int, code string) (*string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) || utf8.RuneCountInString(s) > max {
		return nil, httpx.BadRequest(code, "invalid text or too long")
	}
	return &s, nil
}

// MyJustifiable is one of the student's absent or late records.
type MyJustifiable struct {
	SessionID     uuid.UUID  `json:"session_id"`
	OpenedAt      *time.Time `json:"opened_at"`
	GroupName     string     `json:"group_name"`
	Status        string     `json:"status"`
	Justification *struct {
		ID           uuid.UUID `json:"id"`
		Status       string    `json:"status"`
		DecisionNote *string   `json:"decision_note"`
		CreatedAt    time.Time `json:"created_at"`
	} `json:"justification"`
}

// myJustifiable answers GET /app/me/classes/{id}/justifications: the
// student's absent and late records in the class, with their latest
// justification (the student's own records only).
func (s *Service) myJustifiable(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	rows, err := dbq.New(tx).MyJustifiableRecords(r.Context(), dbq.MyJustifiableRecordsParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	out := make([]MyJustifiable, 0, len(rows))
	for _, x := range rows {
		m := MyJustifiable{SessionID: x.SessionID, OpenedAt: x.OpenedAt, GroupName: x.GroupName, Status: x.Status}
		if x.JustificationID != uuid.Nil {
			m.Justification = &struct {
				ID           uuid.UUID `json:"id"`
				Status       string    `json:"status"`
				DecisionNote *string   `json:"decision_note"`
				CreatedAt    time.Time `json:"created_at"`
			}{x.JustificationID, x.JustificationStatus, x.DecisionNote, x.JustifiedAt}
		}
		out = append(out, m)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]MyJustifiable{"records": out})
}

// justify answers POST /app/me/classes/{id}/justifications {session_id,
// note?, file_id?}: 201 {justification}. The record is the student's own
// (their active membership), absent or late; one pending at a time.
func (s *Service) justify(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in struct {
		SessionID uuid.UUID  `json:"session_id"`
		Note      string     `json:"note"`
		FileID    *uuid.UUID `json:"file_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	note, err := cleanText(in.Note, justificationNoteMax, "invalid_note")
	if err != nil {
		return err
	}
	if note == nil && in.FileID == nil {
		return httpx.BadRequest("empty_justification", "a file or a note is required")
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	ctx := r.Context()
	org := a.ActiveOrgID
	// The file: the student's own, of purpose justification, uploaded.
	if in.FileID != nil {
		if s.files == nil {
			return files.ErrNotConfigured
		}
		var f dbq.File
		err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) (err error) {
			f, err = dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: *in.FileID, OrgID: &org})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeJustification || f.OwnerID != a.AccountID)) {
				return httpx.BadRequest("invalid_file_id", "file_id is not a justification you uploaded")
			}
			return err
		})
		if err != nil {
			return err
		}
		if err := s.files.CheckUploaded(ctx, f); err != nil {
			return err
		}
	}
	var out dbq.AbsenceJustification
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		rec, err := q.OwnRecordForJustification(ctx, dbq.OwnRecordForJustificationParams{SessionID: in.SessionID, ClassID: cid, OrgID: org, AccountID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			// Not a record of the student's (or no such session): never
			// another student's.
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		// A read-only class (archived, its org archived, its owner gone)
		// cannot be decided on: no justification either.
		if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: rec.ClassArchivedAt}, dbq.Org{ArchivedAt: rec.OrgArchivedAt}, rec.OwnerStatus); reason != "" {
			return classes.ErrReadOnly(reason)
		}
		// A cancelled session's records count nowhere (H-T01s).
		if rec.SessionStatus == "cancelled" {
			return sessionCancelled()
		}
		if rec.Status != "absent" && rec.Status != "late" {
			return httpx.Conflict("not_justifiable", "only an absent or late record can be justified")
		}
		if in.FileID != nil {
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: *in.FileID, OrgID: &org}); err != nil {
				return err
			}
			if n, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{Delta: 1, ID: *in.FileID, OrgID: &org}); err != nil || n != 1 {
				if err == nil {
					err = errors.New("justification file not referenced")
				}
				return err
			}
		}
		out, err = q.CreateJustification(ctx, dbq.CreateJustificationParams{ID: db.NewID(), OrgID: org, ClassID: cid, SessionID: rec.SessionID,
			MemberID: rec.MemberID, FileID: in.FileID, Note: note})
		if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) && pe.Code == "23505" && pe.ConstraintName == "absence_justifications_one_pending" {
			return httpx.Conflict("justification_pending", "a justification of this record is already pending")
		}
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"justification": map[string]any{"id": out.ID, "status": out.Status, "created_at": out.CreatedAt}})
}

// Justification is one as the professor sees it.
type Justification struct {
	ID           uuid.UUID  `json:"id"`
	MemberID     uuid.UUID  `json:"member_id"`
	Name         string     `json:"name"`
	SessionID    uuid.UUID  `json:"session_id"`
	OpenedAt     *time.Time `json:"opened_at"`
	GroupName    string     `json:"group_name"`
	RecordStatus string     `json:"record_status"`
	Note         *string    `json:"note"`
	FileName     *string    `json:"file_name"`
	FileURL      *string    `json:"file_url"`
	Status       string     `json:"status"`
	DecisionNote *string    `json:"decision_note"`
	CreatedAt    time.Time  `json:"created_at"`
	DecidedAt    *time.Time `json:"decided_at"`
}

// listJustifications answers GET /app/classes/{id}/justifications?status=&member_id=&session_id=:
// {justifications}, pending first, 200 at most.
func (s *Service) listJustifications(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	p := dbq.ListJustificationsParams{}
	if v := r.URL.Query().Get("status"); v != "" {
		if v != "pending" && v != "approved" && v != "rejected" {
			return httpx.BadRequest("invalid_status", "status is pending, approved or rejected")
		}
		p.Status = &v
	}
	if v := r.URL.Query().Get("member_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("invalid_member", "member_id is not an id")
		}
		p.MemberID = &id
	}
	if v := r.URL.Query().Get("session_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("invalid_session", "session_id is not an id")
		}
		p.SessionID = &id
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	p.OrgID, p.ClassID = c.OrgID, c.ID
	rows, err := q.ListJustifications(ctx, p)
	if err != nil {
		return err
	}
	out := make([]Justification, 0, len(rows))
	for _, x := range rows {
		j := Justification{ID: x.ID, MemberID: x.MemberID, Name: x.DisplayName, SessionID: x.SessionID, OpenedAt: x.OpenedAt, GroupName: x.GroupName,
			RecordStatus: x.RecordStatus, Note: x.Note, FileName: x.FileName, Status: x.Status, DecisionNote: x.DecisionNote, CreatedAt: x.CreatedAt, DecidedAt: x.DecidedAt}
		if x.FileID != nil {
			u := "/app/files/" + x.FileID.String()
			j.FileURL = &u
		}
		// Health data stays with the professor: an impersonating admin sees
		// that a justification exists, not its note or file.
		if a.Impersonating() {
			j.Note, j.FileName, j.FileURL = nil, nil, nil
		}
		out = append(out, j)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Justification{"justifications": out})
}

// decide answers POST .../justifications/{jid}/approve|reject {note?}: a
// pending one only (409 justification_decided). Approval sets the record to
// excused as a correction (reason: the justification). Audited; the student
// is emailed.
func (s *Service) decide(to string) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
			return err
		}
		var in struct {
			Note string `json:"note"`
		}
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
		note, err := cleanText(in.Note, decisionNoteMax, "invalid_note")
		if err != nil {
			return err
		}
		var pushRow *RosterRow
		var out map[string]any
		err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
			var err error
			out, pushRow, err = s.decideTx(r, a, tx, to, note)
			return err
		})
		if err != nil {
			return err
		}
		if pushRow != nil {
			s.pub.Publish(StaffTopic(pushRow.SessionID), RosterUpdate, *pushRow)
		}
		return httpx.JSON(w, http.StatusOK, out)
	}
}

// decideTx is decide's transaction: the decision, the correction on an
// approval, the audit and the email; pushRow gets the roster row to push.
func (s *Service) decideTx(r *http.Request, a auth.Actor, tx pgx.Tx, to string, note *string) (map[string]any, *RosterRow, error) {
	var pushRow *RosterRow
	var told absence.Told
	cid, err := pathID(r, "id")
	if err != nil {
		return nil, nil, err
	}
	jid, err := pathID(r, "jid")
	if err != nil {
		return nil, nil, err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return nil, nil, err
	}
	j, err := q.GetJustificationForUpdate(ctx, dbq.GetJustificationForUpdateParams{ID: jid, ClassID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, httpx.NotFound("not_found")
	} else if err != nil {
		return nil, nil, err
	}
	if j.Status != "pending" {
		return nil, nil, httpx.Conflict("justification_decided", "this justification is already decided")
	}
	if j.SessionStatus == "cancelled" {
		return nil, nil, sessionCancelled()
	}
	rec, err := q.GetAttendanceRecord(ctx, dbq.GetAttendanceRecordParams{SessionID: j.SessionID, MemberID: j.MemberID, OrgID: c.OrgID})
	if err != nil {
		return nil, nil, err
	}
	// The professor may have corrected the record meanwhile (present):
	// an approval would overwrite it. A rejection is still possible.
	if to == "approved" && rec.Status != "absent" && rec.Status != "late" {
		return nil, nil, httpx.Conflict("not_justifiable", "the record is no longer absent or late")
	}
	if _, err := q.DecideJustification(ctx, dbq.DecideJustificationParams{Status: to, DecidedBy: &a.AccountID, DecisionNote: note, ID: j.ID, OrgID: c.OrgID}); err != nil {
		return nil, nil, err
	}
	if to == "approved" {
		reason := "Justificatif accepté"
		upd, err := q.CorrectAttendanceRecord(ctx, dbq.CorrectAttendanceRecordParams{SessionID: j.SessionID, MemberID: j.MemberID, ClassID: c.ID, OrgID: c.OrgID,
			Status: "excused", CorrectedBy: &a.AccountID, Reason: &reason})
		if err != nil {
			return nil, nil, err
		}
		// As any correction (M1-T17): audited with from/to, pushed to the
		// live roster after the commit.
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.record_corrected", "class", c.ID,
			map[string]any{"session": j.SessionID, "member": j.MemberID, "from": rec.Status, "to": upd.Status}); err != nil {
			return nil, nil, err
		}
		// The record is excused now: the student's absence alerts are
		// re-evaluated (M7-T07a; re-armed below a level). Told at the end.
		if told, err = absence.Evaluate(ctx, q, c, []uuid.UUID{j.MemberID}); err != nil {
			return nil, nil, err
		}
		if s.pub != nil {
			st, src := upd.Status, upd.Source
			pushRow = &RosterRow{SessionID: j.SessionID, MemberID: j.MemberID, Status: &st, CheckedInAt: upd.CheckedInAt, Source: &src}
		}
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "attendance.justification_"+to, "class", c.ID,
		map[string]any{"justification": j.ID, "session": j.SessionID, "member": j.MemberID}); err != nil {
		return nil, nil, err
	}
	prof, err := q.GetAccount(ctx, a.AccountID)
	if err != nil {
		return nil, nil, err
	}
	data := map[string]string{"class": c.Title, "professor": mailer.Name(prof.DisplayName, prof.DisplayNameAr, j.Locale), "url": s.cfg.BaseURL + "/home/classes/" + c.ID.String()}
	if note != nil {
		data["note"] = *note
	}
	// The class's absence switch (M7-T01d4) and the student's (M7-T01d3),
	// both off by default.
	wanted := false
	if notify.ClassEmail(c, notify.CatAbsence) {
		if wanted, err = notify.Wants(ctx, q, j.AccountID, notify.CatAbsence); err != nil {
			return nil, nil, err
		}
	}
	if wanted {
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "justification_" + to, To: j.Email, Locale: j.Locale, Data: data}); err != nil {
			return nil, nil, err
		}
	}
	// Last: the bells of the absence alerts, if any.
	if err := told.Tell(ctx, q); err != nil {
		return nil, nil, err
	}
	return map[string]any{"justification": map[string]any{"id": j.ID, "status": to}}, pushRow, nil
}
