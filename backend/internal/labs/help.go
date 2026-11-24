package labs

// Help requests (UX10-T02s): a student of a live lab's room asks for help
// ("Demander de l'aide"), the professor's queue shows it, "Je viens" takes
// it, a close ends it. Stored (lab_help_requests): the queue survives a
// reload and a second device, and a take is one. One pending request per
// student and lab. Pushed, ids only, on the lab's staff channel and to the
// student's user: topic. Spec: docs/specs/labs.md (Live lab tools).

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// HelpUpdated is pushed on every change of a request.
	HelpUpdated = "lab.help_updated"
	// MaxHelpNote bounds a request's note (characters).
	MaxHelpNote = 280
	// MaxHelpPerLab bounds a student's requests in one lab.
	MaxHelpPerLab = 20
	// HelpEvery is the least time between two requests of a student in a lab.
	HelpEvery = 30 * time.Second
)

// The states of a request and the reasons of a close.
const (
	HelpOpen      = "open"
	HelpTaken     = "taken"
	HelpClosed    = "closed"
	HelpResolved  = "resolved"
	HelpWithdrawn = "withdrawn"
)

// HelpRequest is a request in the professor's queue.
type HelpRequest struct {
	ID         uuid.UUID  `json:"id"`
	MemberID   uuid.UUID  `json:"member_id"`
	Name       string     `json:"name"`
	ExerciseID *uuid.UUID `json:"exercise_id"`
	Note       string     `json:"note"`
	State      string     `json:"state"`
	TakenBy    *uuid.UUID `json:"taken_by"`
	TakenAt    *time.Time `json:"taken_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// MyHelp is the student's own request.
type MyHelp struct {
	ID         uuid.UUID  `json:"id"`
	ExerciseID *uuid.UUID `json:"exercise_id"`
	Note       string     `json:"note"`
	State      string     `json:"state"`
	TakenAt    *time.Time `json:"taken_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// HelpPush is lab.help_updated on the lab's staff channel (ids only).
type HelpPush struct {
	LabID      uuid.UUID  `json:"lab_id"`
	HelpID     uuid.UUID  `json:"help_id"`
	MemberID   uuid.UUID  `json:"member_id"`
	ExerciseID *uuid.UUID `json:"exercise_id"`
	State      string     `json:"state"`
}

// MyHelpPush is lab.help_updated on the student's user: topic.
type MyHelpPush struct {
	LabID  uuid.UUID `json:"lab_id"`
	HelpID uuid.UUID `json:"help_id"`
	State  string    `json:"state"`
}

// pushHelp tells the lab's staff channel and the student's connections.
func (s *Service) pushHelp(lab, account uuid.UUID, p HelpPush) {
	s.publish(lab, HelpUpdated, p)
	if s.pub != nil {
		s.pub.Publish(realtime.UserTopic(account), HelpUpdated, MyHelpPush{LabID: lab, HelpID: p.HelpID, State: p.State})
	}
}

// helpNote checks a note: trimmed, at most MaxHelpNote characters, one line.
func helpNote(n string) (string, error) {
	n = strings.TrimSpace(n)
	if utf8.RuneCountInString(n) > MaxHelpNote || !utf8.ValidString(n) || strings.ContainsFunc(n, badTextRune(false)) {
		return "", httpx.BadRequest("invalid_note", "a note is one line of at most 280 characters")
	}
	return n, nil
}

// badTextRune refuses control characters (line breaks when lines is set
// are allowed) and the bidirectional overrides.
func badTextRune(lines bool) func(rune) bool {
	return func(r rune) bool {
		switch {
		case lines && r == '\n':
			return false
		case unicode.IsControl(r):
			return true
		case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
			return true
		}
		return false
	}
}

// inRoom checks that the actor may ask for help in live lab lid of class
// cid now: an active member who sees the lab (404), the lab under its
// shared lock (the save's: a close waits or is seen), the class writable
// (409 class_read_only), a live lab (409 not_live), open (409 lab_closed),
// present or late in its session (403 not_present). It returns the member.
func inRoom(ctx context.Context, q *dbq.Queries, a auth.Actor, cid, lid uuid.UUID, now time.Time, open bool) (uuid.UUID, error) {
	member, err := q.MyActiveMember(ctx, dbq.MyActiveMemberParams{ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return uuid.Nil, noRows(err)
	}
	lab, err := q.SaveContext(ctx, dbq.SaveContextParams{ID: lid, ClassID: cid, OrgID: a.ActiveOrgID})
	if err != nil {
		return uuid.Nil, noRows(err)
	}
	if _, err := q.MyLab(ctx, dbq.MyLabParams{ID: lid, ClassID: cid, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: now}); err != nil {
		return uuid.Nil, noRows(err)
	}
	if reason := classes.ReadOnlyReason(dbq.Class{ArchivedAt: lab.ClassArchivedAt}, dbq.Org{ArchivedAt: lab.OrgArchivedAt}, lab.OwnerStatus); reason != "" {
		return uuid.Nil, classes.ErrReadOnly(reason)
	}
	if lab.Kind != Live {
		return uuid.Nil, httpx.Conflict("not_live", "a normal lab has no room")
	}
	if !open {
		return member, nil
	}
	if lab.State != Open {
		return uuid.Nil, httpx.Conflict("lab_closed", "the lab is closed")
	}
	if lab.SessionID != nil {
		if ok, err := isPresent(ctx, q, a.ActiveOrgID, *lab.SessionID, member); err != nil {
			return uuid.Nil, err
		} else if !ok {
			return uuid.Nil, httpx.Forbidden("not_present")
		}
	}
	return member, nil
}

// askHelp answers POST /app/me/classes/{id}/labs/{lid}/help
// {exercise_id?, note?}: 201 {help}.
func (s *Service) askHelp(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		ExerciseID *uuid.UUID `json:"exercise_id"`
		Note       string     `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	note, err := helpNote(in.Note)
	if err != nil {
		return err
	}
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	now := s.now()
	member, err := inRoom(ctx, q, a, cid, lid, now, true)
	if err != nil {
		return err
	}
	if in.ExerciseID != nil {
		ex, err := q.LabExerciseOf(ctx, dbq.LabExerciseOfParams{ID: *in.ExerciseID, LabID: lid, OrgID: a.ActiveOrgID})
		if err != nil {
			return noRows(err)
		}
		if ex.ReleasedAt == nil {
			return httpx.NotFound("not_found")
		}
	}
	h, err := q.MyHelpHistory(ctx, dbq.MyHelpHistoryParams{LabID: lid, MemberID: member, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	if h.Pending > 0 {
		return httpx.Conflict("help_pending", "you already asked for help")
	}
	if h.N >= MaxHelpPerLab {
		return httpx.Conflict("help_limit", "too many help requests in this lab")
	}
	if wait := h.LastAt.Add(HelpEvery).Sub(now); h.N > 0 && wait > 0 {
		return rateLimited(wait)
	}
	id := db.NewID()
	n, err := q.CreateHelp(ctx, dbq.CreateHelpParams{ID: id, OrgID: a.ActiveOrgID, ClassID: cid, LabID: lid, MemberID: member, ExerciseID: in.ExerciseID, Note: note})
	if err != nil {
		return err
	} else if n == 0 {
		// Another device's request made it first.
		return httpx.Conflict("help_pending", "you already asked for help")
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "lab.help_requested", "lab", lid, map[string]any{"help": id, "exercise": in.ExerciseID}); err != nil {
		return err
	}
	x, err := q.MyPendingHelp(ctx, dbq.MyPendingHelpParams{LabID: lid, MemberID: member, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	account := a.AccountID
	afterCommit(ctx, func() {
		s.pushHelp(lid, account, HelpPush{LabID: lid, HelpID: id, MemberID: member, ExerciseID: in.ExerciseID, State: HelpOpen})
	})
	return httpx.JSON(w, http.StatusCreated, map[string]MyHelp{"help": myHelp(x)})
}

func myHelp(x dbq.MyPendingHelpRow) MyHelp {
	return MyHelp{ID: x.ID, ExerciseID: x.ExerciseID, Note: x.Note, State: x.State, TakenAt: x.TakenAt, CreatedAt: x.CreatedAt}
}

// rateLimited is a limit's refusal; the message carries the seconds to wait.
func rateLimited(wait time.Duration) *httpx.Error {
	secs := int((wait + time.Second - 1) / time.Second)
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: strconv.Itoa(secs)}
}

// withdrawHelp answers DELETE /app/me/classes/{id}/labs/{lid}/help: 200
// {help}, the student's pending request closed (withdrawn); none: 404.
func (s *Service) withdrawHelp(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	cid, err := pathID(r, "id")
	if err != nil {
		return err
	}
	lid, err := pathID(r, "lid")
	if err != nil {
		return err
	}
	ctx := r.Context()
	member, err := inRoom(ctx, q, a, cid, lid, s.now(), false)
	if err != nil {
		return err
	}
	x, err := q.LockMyPendingHelp(ctx, dbq.LockMyPendingHelpParams{LabID: lid, MemberID: member, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	if err := q.CloseHelp(ctx, dbq.CloseHelpParams{ID: x.ID, OrgID: a.ActiveOrgID, Reason: HelpWithdrawn}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "lab.help_withdrawn", "lab", lid, map[string]any{"help": x.ID}); err != nil {
		return err
	}
	account := a.AccountID
	afterCommit(ctx, func() {
		s.pushHelp(lid, account, HelpPush{LabID: lid, HelpID: x.ID, MemberID: member, ExerciseID: x.ExerciseID, State: HelpClosed})
	})
	out := MyHelp{ID: x.ID, ExerciseID: x.ExerciseID, Note: x.Note, State: HelpClosed, TakenAt: x.TakenAt, CreatedAt: x.CreatedAt}
	return httpx.JSON(w, http.StatusOK, map[string]MyHelp{"help": out})
}

// myPendingHelp is the student's pending request in a live lab (nil: none).
func myPendingHelp(ctx context.Context, q *dbq.Queries, org, lab, member uuid.UUID) (*MyHelp, error) {
	x, err := q.MyPendingHelp(ctx, dbq.MyPendingHelpParams{LabID: lab, MemberID: member, OrgID: org})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	h := myHelp(x)
	return &h, nil
}

// helpAction answers POST /app/classes/{id}/labs/{lid}/help/{hid}/take and
// …/close (the class's owner): 200 {help}. A take of a request the caller
// took already, or a close of a closed one, changes nothing and is not
// audited again.
func (s *Service) helpAction(take bool) handler {
	return func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		c, x, err := s.locked(r, a, q)
		if err != nil {
			return err
		}
		hid, err := pathID(r, "hid")
		if err != nil {
			return err
		}
		if x.Kind != Live {
			return httpx.Conflict("not_live", "a normal lab has no room")
		}
		ctx := r.Context()
		// The request's row lock orders two takes (two clicks, two devices).
		h, err := q.LockHelp(ctx, dbq.LockHelpParams{ID: hid, LabID: x.ID, OrgID: c.OrgID})
		if err != nil {
			return noRows(err)
		}
		changed := false
		switch {
		case take && h.State == HelpOpen:
			if err := q.TakeHelp(ctx, dbq.TakeHelpParams{ID: h.ID, OrgID: c.OrgID, TakenBy: a.AccountID}); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "lab.help_taken", "lab", x.ID, map[string]any{"help": h.ID, "member": h.MemberID}); err != nil {
				return err
			}
			changed = true
		case take && h.State == HelpTaken:
			if h.TakenBy == nil || *h.TakenBy != a.AccountID {
				return httpx.Conflict("help_taken", "someone else is on the way")
			}
		case take:
			return httpx.Conflict("help_closed", "the request is closed")
		case h.State != HelpClosed:
			if err := q.CloseHelp(ctx, dbq.CloseHelpParams{ID: h.ID, OrgID: c.OrgID, Reason: HelpResolved}); err != nil {
				return err
			}
			if err := audit.Org(ctx, q, a, c.OrgID, "lab.help_closed", "lab", x.ID, map[string]any{"help": h.ID, "member": h.MemberID}); err != nil {
				return err
			}
			changed = true
		}
		if changed {
			if h, err = q.LockHelp(ctx, dbq.LockHelpParams{ID: hid, LabID: x.ID, OrgID: c.OrgID}); err != nil {
				return err
			}
			p := HelpPush{LabID: x.ID, HelpID: h.ID, MemberID: h.MemberID, ExerciseID: h.ExerciseID, State: h.State}
			account := h.AccountID
			afterCommit(ctx, func() { s.pushHelp(p.LabID, account, p) })
		}
		out := HelpRequest{ID: h.ID, MemberID: h.MemberID, Name: h.Name, ExerciseID: h.ExerciseID, Note: h.Note, State: h.State, TakenBy: h.TakenBy, TakenAt: h.TakenAt, CreatedAt: h.CreatedAt}
		return httpx.JSON(w, http.StatusOK, map[string]HelpRequest{"help": out})
	}
}

// CloseLabsHelp closes the pending requests of labs that just closed, in
// the close's transaction (the owner's close, a session's close).
func CloseLabsHelp(ctx context.Context, q *dbq.Queries, org uuid.UUID, labs []uuid.UUID) error {
	if len(labs) == 0 {
		return nil
	}
	_, err := q.CloseLabsHelp(ctx, dbq.CloseLabsHelpParams{LabIds: labs, OrgID: org})
	return err
}
