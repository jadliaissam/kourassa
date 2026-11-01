package attendance

import (
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Corrections and advisory flags (M1-T17). The professor sets any student's
// record in an opened session (open or closed) to present, late, absent or
// excused, with a reason; audited and pushed to the staff screens. Flags are
// computed on read from the check-ins' advisory notes and never block a
// check-in. Spec: docs/specs/attendance.md.

const reasonMax = 500

var recordStatuses = []string{"present", "late", "absent", "excused"}

func (s *Service) correctionRoutes(reg *authz.Registry) {
	reg.Handle("PUT /app/classes/{id}/attendance/sessions/{sessionId}/records/{memberId}", authz.Professor, s.correct)
	reg.Handle("GET /app/classes/{id}/attendance/sessions/{sessionId}/flags", authz.Professor, s.run(authz.Read, s.flags))
}

// correct answers PUT .../records/{memberId} {status, reason}: 200 {record}.
// The student is expected in the session (active, in its group) or already
// has a record there. Its own transaction (the session row locked, so a
// check-in or the close waits), then the push.
func (s *Service) correct(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	var in struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if !slices.Contains(recordStatuses, in.Status) {
		return httpx.BadRequest("invalid_status", "status is present, late, absent or excused")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" || !utf8.ValidString(in.Reason) || strings.ContainsRune(in.Reason, 0) || utf8.RuneCountInString(in.Reason) > reasonMax {
		return httpx.BadRequest("invalid_reason", "a reason of 1 to 500 characters is required")
	}
	member, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Update); err != nil {
		return err
	}
	var (
		out     RosterRow
		session uuid.UUID
	)
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		ctx := r.Context()
		q := dbq.New(tx)
		c, x, err := locked(ctx, q, a, r)
		if err != nil {
			return err
		}
		if x.Status == "planned" {
			return httpx.Conflict("session_not_open", "this session has not started")
		}
		m, err := q.GetSessionMember(ctx, dbq.GetSessionMemberParams{SessionID: x.ID, OrgID: c.OrgID, MemberID: member})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.BadRequest("invalid_member", "this student is not in the class")
		} else if err != nil {
			return err
		}
		prev, err := q.GetAttendanceRecord(ctx, dbq.GetAttendanceRecordParams{SessionID: x.ID, MemberID: m.ID, OrgID: c.OrgID})
		had := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !had && (m.Status != "active" || !m.InGroup) {
			return httpx.BadRequest("invalid_member", "this student is not expected in this session")
		}
		rec, err := q.CorrectAttendanceRecord(ctx, dbq.CorrectAttendanceRecordParams{SessionID: x.ID, MemberID: m.ID, ClassID: c.ID, OrgID: c.OrgID,
			Status: in.Status, CorrectedBy: &a.AccountID, Reason: &in.Reason})
		if err != nil {
			return err
		}
		from := any(nil)
		if had {
			from = prev.Status
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "attendance.record_corrected", "class", c.ID,
			map[string]any{"session": x.ID, "member": m.ID, "from": from, "to": rec.Status, "reason": in.Reason}); err != nil {
			return err
		}
		session = x.ID
		out = RosterRow{SessionID: x.ID, MemberID: m.ID, Name: m.DisplayName, Status: &rec.Status, CheckedInAt: rec.CheckedInAt, Source: &rec.Source}
		return nil
	})
	if err != nil {
		return err
	}
	if s.pub != nil {
		push := out
		push.Name = ""
		s.pub.Publish(StaffTopic(session), RosterUpdate, push)
	}
	return httpx.JSON(w, http.StatusOK, map[string]RosterRow{"record": out})
}

// Flag is one advisory signal on a session's check-ins.
type Flag struct {
	// Kind: same_device (two or more students checked in from one IP and
	// browser), other_network (three or more from one IP other than the
	// session's usual one), late_outlier (a check-in long after most).
	Kind    string       `json:"kind"`
	Members []FlagMember `json:"members"`
}

// FlagMember is a student a flag names.
type FlagMember struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
}

const (
	// otherNetworkMin: students from one IP other than the usual one.
	otherNetworkMin = 3
	// outlierAfter: a check-in this long after the median one is an outlier
	// (with at least outlierMinCheckIns check-ins to judge).
	outlierAfter       = 15 * time.Minute
	outlierMinCheckIns = 5
)

// Flags computes the advisory flags from the check-ins in time order. The
// IPs and user agents only group students: they are not returned.
func Flags(rows []dbq.SessionCheckInNotesRow) []Flag {
	out := []Flag{}
	member := func(r dbq.SessionCheckInNotesRow) FlagMember {
		return FlagMember{MemberID: r.MemberID, Name: r.DisplayName}
	}
	byDevice := map[string][]FlagMember{}
	var devices []string
	byIP := map[string][]FlagMember{}
	for _, r := range rows {
		if r.Ip == "" {
			continue
		}
		byIP[r.Ip] = append(byIP[r.Ip], member(r))
		if r.UserAgent == "" {
			continue
		}
		key := r.Ip + "\x00" + r.UserAgent
		if _, ok := byDevice[key]; !ok {
			devices = append(devices, key)
		}
		byDevice[key] = append(byDevice[key], member(r))
	}
	for _, d := range devices {
		if len(byDevice[d]) >= 2 {
			out = append(out, Flag{Kind: "same_device", Members: byDevice[d]})
		}
	}
	// The usual network: the IP most check-ins came from.
	ips := make([]string, 0, len(byIP))
	for ip := range byIP {
		ips = append(ips, ip)
	}
	sort.Slice(ips, func(i, j int) bool {
		if len(byIP[ips[i]]) != len(byIP[ips[j]]) {
			return len(byIP[ips[i]]) > len(byIP[ips[j]])
		}
		return ips[i] < ips[j]
	})
	for i, ip := range ips {
		if i > 0 && len(byIP[ip]) >= otherNetworkMin {
			out = append(out, Flag{Kind: "other_network", Members: byIP[ip]})
		}
	}
	if len(rows) >= outlierMinCheckIns {
		median := *rows[len(rows)/2].CheckedInAt
		var late []FlagMember
		for _, r := range rows {
			if r.CheckedInAt.Sub(median) > outlierAfter {
				late = append(late, member(r))
			}
		}
		if len(late) > 0 {
			out = append(out, Flag{Kind: "late_outlier", Members: late})
		}
	}
	return out
}

// flags answers GET .../sessions/{sessionId}/flags: {flags}, advisory.
func (s *Service) flags(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	sid, err := pathID(r, "sessionId")
	if err != nil {
		return err
	}
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	x, err := q.GetAttendanceSession(ctx, dbq.GetAttendanceSessionParams{ID: sid, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFound(err)
	}
	rows, err := q.SessionCheckInNotes(ctx, dbq.SessionCheckInNotesParams{OrgID: c.OrgID, SessionID: x.ID})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Flag{"flags": Flags(rows)})
}
