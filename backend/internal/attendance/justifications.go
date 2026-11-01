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

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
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
	reg.Handle("POST /app/classes/{id}/justifications/{jid}/approve", authz.Professor, s.run(authz.Update, s.decide("approved")))
	reg.Handle("POST /app/classes/{id}/justifications/{jid}/reject", authz.Professor, s.run(authz.Update, s.decide("rejected")))
}

// cleanText trims s and checks it is at most max characters (no NUL); ""
// means none.
func cleanText(s string, max int, code string) (*string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) || utf8.RuneCountInString(s) > max {
		return nil, httpx.BadRequest(code, "too long")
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

// listJustifications answers GET /app/classes/{id}/justifications?status=&member_id=:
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
		out = append(out, j)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Justification{"justifications": out})
}

// decide answers POST .../justifications/{jid}/approve|reject {note?}: a
// pending one only (409 justification_decided). Approval sets the record to
// excused as a correction (reason: the justification). Audited; the student
// is emailed.
func (s *Service) decide(to string) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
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
		cid, err := pathID(r, "id")
		if err != nil {
			return err
		}
		jid, err := pathID(r, "jid")
		if err != nil {
			return err
		}
		ctx := r.Context()
		q := dbq.New(tx)
		c, err := classes.Locked(ctx, q, a, cid)
		if err != nil {
			return err
		}
		j, err := q.GetJustificationForUpdate(ctx, dbq.GetJustificationForUpdateParams{ID: jid, ClassID: c.ID, OrgID: c.OrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if j.Status != "pending" {
			return httpx.Conflict("justification_decided", "this justification is already decided")
		}
		if _, err := q.DecideJustification(ctx, dbq.DecideJustificationParams{Status: to, DecidedBy: &a.AccountID, DecisionNote: note, ID: j.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if to == "approved" {
			reason := "Justificatif accepté"
			if _, err := q.CorrectAttendanceRecord(ctx, dbq.CorrectAttendanceRecordParams{SessionID: j.SessionID, MemberID: j.MemberID, ClassID: c.ID, OrgID: c.OrgID,
				Status: "excused", CorrectedBy: &a.AccountID, Reason: &reason}); err != nil {
				return err
			}
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.justification_"+to, "class", c.ID,
			map[string]any{"justification": j.ID, "session": j.SessionID, "member": j.MemberID}); err != nil {
			return err
		}
		prof, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		data := map[string]string{"class": c.Title, "professor": prof.DisplayName, "url": s.cfg.BaseURL + "/home/classes/" + c.ID.String()}
		if note != nil {
			data["note"] = *note
		}
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "justification_" + to, To: j.Email, Locale: j.Locale, Data: data}); err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"justification": map[string]any{"id": j.ID, "status": to}})
	}
}
