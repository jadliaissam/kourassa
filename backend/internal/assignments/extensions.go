package assignments

// Per-student extensions (M5-T02c): the class's owner extends an assignment
// for one student until an instant after its due date. Until then that
// student's saves are taken although the due date has passed for everyone
// else, and their empty cell of the gradebook is not missing yet
// (grading.Facts.Until). It may be granted in advance (before the due
// date). The student is told by one stored event on their user: topic
// (assignment.extension). Spec: docs/specs/assignments.md (Per-student
// extensions).

import (
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// ExtensionEvent tells the student (stored, user:{id}).
const ExtensionEvent = "assignment.extension"

// maxExtension is how far ahead an extension may run.
const maxExtension = 366 * 24 * time.Hour

// Extension is a student's extension of an assignment, as the API answers it.
type Extension struct {
	MemberID uuid.UUID `json:"member_id"`
	Until    time.Time `json:"until"`
}

// ExtensionNotice is the payload of assignment.extension (until null:
// removed).
type ExtensionNotice struct {
	ClassID      uuid.UUID  `json:"class_id"`
	AssignmentID uuid.UUID  `json:"assignment_id"`
	Until        *time.Time `json:"until"`
}

// setExtension answers PUT /app/classes/{id}/assignments/{aid}/extensions/{memberId}
// {until} ({extension}) and DELETE … ({extension: null}). until is the org's
// wall clock (YYYY-MM-DDTHH:MM), in the future, after the due date and
// within a year (400 invalid_until). The member is an active student of the
// class (404 otherwise). An open assignment (a draft 409 assignment_draft).
// The same date again, or removing none, changes nothing.
func (s *Service) setExtension(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	remove := r.Method == http.MethodDelete
	var in struct {
		Until string `json:"until"`
	}
	if !remove {
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			return err
		}
	}
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	// The class's lock, the column's, the assignment's row: a save (the
	// assignment shared) reads the extension before or after this change.
	c, col, state, err := locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if state == Draft {
		return httpx.Conflict("assignment_draft", "a draft assignment is not extended: open it")
	}
	cur, err := q.GetAssignmentExtension(ctx, dbq.GetAssignmentExtensionParams{AssessmentID: col.ID, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	exists := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	var (
		until   *time.Time
		account uuid.UUID
		tell    bool
		told    []uuid.UUID
	)
	if remove {
		if !exists {
			return extensionAnswer(w, nil)
		}
		if _, err := q.DeleteAssignmentExtension(ctx, dbq.DeleteAssignmentExtensionParams{AssessmentID: col.ID, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.extension_removed", "assessment", col.ID, map[string]any{"member": mid}); err != nil {
			return err
		}
		account, tell = cur.AccountID, cur.Notify
	} else {
		t, err := s.extensionUntil(r, q, c.OrgID, col.ClosesAt, in.Until)
		if err != nil {
			return err
		}
		m, err := q.AssignmentExtensionMember(ctx, dbq.AssignmentExtensionMemberParams{AssessmentID: col.ID, MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return noRows(err)
		}
		if exists && cur.Until.Equal(t) {
			return extensionAnswer(w, &Extension{MemberID: mid, Until: cur.Until})
		}
		if err := q.SetAssignmentExtension(ctx, dbq.SetAssignmentExtensionParams{AssessmentID: col.ID, MemberID: mid, OrgID: c.OrgID, ClassID: c.ID, Until: t, GrantedBy: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "assignment.extension_granted", "assessment", col.ID, map[string]any{"member": mid, "until": t.UTC().Format(time.RFC3339)}); err != nil {
			return err
		}
		until, account, tell = &t, m.AccountID, m.Notify
		// The student's bell (M7-T01c): granted or moved, on an assignment
		// they see, for an active account. A removal notifies nothing.
		if m.Bell {
			if told, err = notify.Account(ctx, q, c.OrgID, &c.ID, account, notify.AssignmentExtension, map[string]any{"class": c.ID, "class_title": c.Title,
				"assignment": col.ID, "assignment_title": col.Title, "until": t.UTC().Format(time.RFC3339)}, a.AccountID); err != nil {
				return err
			}
		}
	}
	// The student is told once, by a stored event (last: the topic stays
	// locked until the commit), only when active with an account not
	// disabled; their page reads the assignments again.
	// The bell's event after it, on the same one topic.
	if tell {
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(account)}, ExtensionEvent, ExtensionNotice{ClassID: c.ID, AssignmentID: col.ID, Until: until}); err != nil {
			return err
		}
	}
	if err := notify.Tell(ctx, q, told, notify.AssignmentExtension); err != nil {
		return err
	}
	if until == nil {
		return extensionAnswer(w, nil)
	}
	return extensionAnswer(w, &Extension{MemberID: mid, Until: *until})
}

// extensionUntil reads an extension's date in the org's wall clock: in the
// future (the server's clock, the save's), after the due date (before it
// the extension would give nothing) and at most a year ahead.
func (s *Service) extensionUntil(r *http.Request, q *dbq.Queries, org uuid.UUID, due *time.Time, v string) (time.Time, error) {
	o, err := q.GetOrg(r.Context(), org)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(o.Timezone)
	if err != nil {
		loc = time.UTC
	}
	t, err := time.ParseInLocation(localLayout, v, loc)
	if err != nil {
		return time.Time{}, httpx.BadRequest("invalid_until", "until is a local date and time, YYYY-MM-DDTHH:MM")
	}
	now := s.now()
	if !t.After(now) || t.After(now.Add(maxExtension)) || (due != nil && !t.After(*due)) {
		return time.Time{}, httpx.BadRequest("invalid_until", "until is in the future, after the due date, within a year")
	}
	return t, nil
}

func extensionAnswer(w http.ResponseWriter, e *Extension) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]*Extension{"extension": e})
}
