package classes

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	personnames "github.com/jadliaissam/kourassa/backend/internal/names"
)

// The professor's page for one student of a class (M1-T20): identity and
// profile, attendance history with rates, the participation totals and a
// private note. Professor-only: no student route reads the note or the
// marks. Spec: docs/specs/class-members.md.

const noteMax = 2000

func (s *Service) detailRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/members/{memberId}", authz.Professor, s.run(authz.Read, s.memberDetails))
	reg.Handle("PUT /app/classes/{id}/members/{memberId}/note", authz.Professor, s.run(authz.Update, s.setNote))
}

// MemberRecord is one of the student's attendance records.
type MemberRecord struct {
	SessionID        uuid.UUID  `json:"session_id"`
	OpenedAt         *time.Time `json:"opened_at"`
	SessionStatus    string     `json:"session_status"`
	GroupName        string     `json:"group_name"`
	GroupKind        string     `json:"group_kind"`
	Status           string     `json:"status"`
	Source           string     `json:"source"`
	CheckedInAt      *time.Time `json:"checked_in_at"`
	CorrectionReason *string    `json:"correction_reason"`
}

// GroupRate is the student's rate at one group's closed sessions and the
// whole class's (M1-T19's definition).
type GroupRate struct {
	GroupID   uuid.UUID `json:"group_id"`
	GroupName string    `json:"group_name"`
	GroupKind string    `json:"group_kind"`
	Rate      *float64  `json:"rate"`
}

// rate is (present+late)/(present+late+absent), as M1-T19's.
func rate(came, absent int) *float64 {
	if came+absent == 0 {
		return nil
	}
	r := math.Round(float64(came)/float64(came+absent)*1000) / 1000
	return &r
}

// MemberRates is a member's attendance rate over the class's closed sessions
// and at each group's (the group's sessions and the whole class's, M1-T19's
// definition), counted in SQL. The student profile (UX4-T05s) reads it too.
func MemberRates(ctx context.Context, q *dbq.Queries, c dbq.Class, member uuid.UUID) (*float64, []GroupRate, error) {
	counts, err := q.MemberRates(ctx, dbq.MemberRatesParams{MemberID: member, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return nil, nil, err
	}
	var came, absent, wholeCame, wholeAbsent int32
	for _, x := range counts {
		came, absent = came+x.Came, absent+x.Absent
		if x.GroupID == nil {
			wholeCame, wholeAbsent = x.Came, x.Absent
		}
	}
	rates := make([]GroupRate, 0, len(counts))
	for _, x := range counts {
		if x.GroupID != nil {
			rates = append(rates, GroupRate{*x.GroupID, x.GroupName, x.GroupKind, rate(int(x.Came+wholeCame), int(x.Absent+wholeAbsent))})
		}
	}
	return rate(int(came), int(absent)), rates, nil
}

// GroupRates maps each group that has closed sessions with a record of the
// member to her rate there (the fraction 0 to 1 of MemberRates, null with none
// counted). Groups without a session are absent.
func GroupRates(ctx context.Context, q *dbq.Queries, c dbq.Class, member uuid.UUID) (map[uuid.UUID]*float64, error) {
	_, rs, err := MemberRates(ctx, q, c, member)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]*float64, len(rs))
	for _, g := range rs {
		out[g.GroupID] = g.Rate
	}
	return out, nil
}

// memberDetails answers GET /app/classes/{id}/members/{memberId}.
func (s *Service) memberDetails(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := owned(ctx, q, a, r)
	if err != nil {
		return err
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	m, err := q.MemberDetails(ctx, dbq.MemberDetailsParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID, Now: s.clock()})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	groups, err := q.MemberGroupsOf(ctx, dbq.MemberGroupsOfParams{MemberID: m.MemberID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	gs := make([]map[string]any, 0, len(groups))
	for _, g := range groups {
		gs = append(gs, map[string]any{"id": g.ID, "kind": g.Kind, "name": g.Name})
	}
	recs, err := q.MemberAttendance(ctx, dbq.MemberAttendanceParams{MemberID: m.MemberID, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	records := make([]MemberRecord, 0, len(recs))
	for _, x := range recs {
		records = append(records, MemberRecord{x.SessionID, x.OpenedAt, x.SessionStatus, x.GroupName, x.GroupKind, x.Status, x.Source, x.CheckedInAt, x.CorrectionReason})
	}
	// Rates over closed sessions (an open one counts at its close), counted
	// in SQL (not capped like the history).
	overall, rates, err := MemberRates(ctx, q, c, m.MemberID)
	if err != nil {
		return err
	}
	pt, err := q.MemberParticipationTotals(ctx, dbq.MemberParticipationTotalsParams{MemberID: m.MemberID, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	var note any
	if n, err := q.GetMemberNote(ctx, dbq.GetMemberNoteParams{MemberID: m.MemberID, OrgID: c.OrgID, ClassID: c.ID}); err == nil {
		note = map[string]any{"body": n.Body, "updated_at": n.UpdatedAt}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{
		"member": map[string]any{
			"member_id": m.MemberID, "name": m.DisplayName, "alt_name": personnames.Alt(m.AltName), "email": m.Email, "status": m.Status, "joined_at": m.JoinedAt,
			"institutional_id": m.InstitutionalID, "institutional_id_confirmed": m.InstitutionalIDConfirmedAt != nil,
			"institutional_email": verifiedEmail(m), "roster_matched": m.RosterMatched, "groups": gs,
			"chat_muted_at": mutedTime(m.ChatMutedAt), "chat_muted_until": mutedTime(m.ChatMutedUntil),
		},
		"attendance":    map[string]any{"rate": overall, "groups": rates, "records": records},
		"participation": map[string]any{"plus": pt.Plus, "minus": pt.Minus, "net": pt.Plus - pt.Minus},
		"note":          note,
	})
}

func verifiedEmail(m dbq.MemberDetailsRow) *string {
	if m.InstitutionalEmailVerifiedAt == nil {
		return nil
	}
	return m.InstitutionalEmail
}

// setNote answers PUT .../members/{memberId}/note {body}: the private note
// (trimmed, at most 2000 characters; empty deletes it). 200 {note}.
func (s *Service) setNote(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Body string `json:"body"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	body := strings.TrimSpace(in.Body)
	if !utf8.ValidString(body) || strings.ContainsRune(body, 0) || utf8.RuneCountInString(body) > noteMax {
		return httpx.BadRequest("invalid_note", "the note is at most 2000 characters")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := lockedFrom(ctx, q, a, r)
	if err != nil {
		return err
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	if _, err := q.MemberDetails(ctx, dbq.MemberDetailsParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID, Now: s.clock()}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	if body == "" {
		n, err := q.DeleteMemberNote(ctx, dbq.DeleteMemberNoteParams{MemberID: mid, OrgID: c.OrgID, ClassID: c.ID})
		if err != nil {
			return err
		}
		// Free text about a student (M3-T19d): its changes are audited, ids only.
		if n > 0 {
			if err := audit.Org(ctx, q, a, c.OrgID, "class.member_note_cleared", "class", c.ID, map[string]any{"member": mid}); err != nil {
				return err
			}
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"note": nil})
	}
	w.Header().Set("Cache-Control", "no-store")
	n, err := q.UpsertMemberNote(ctx, dbq.UpsertMemberNoteParams{MemberID: mid, OrgID: c.OrgID, ClassID: c.ID, Body: body, UpdatedBy: a.AccountID})
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.member_note_set", "class", c.ID, map[string]any{"member": mid}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"note": map[string]any{"body": n.Body, "updated_at": n.UpdatedAt}})
}
