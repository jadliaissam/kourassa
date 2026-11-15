package labs

// Per-student reopen (M4-T06): the class's owner reopens a lab (live or
// normal, usually closed or past its due date) for one student until an
// instant. Until then that student's saves are taken although the lab stays
// closed for everyone else, and a live lab's presence rule is lifted for
// them (an excused absence); the release rule stays (only released
// exercises). It may be granted in advance (an open lab: the student goes
// on after the due date or the close). The student is told by one stored
// event on their user: topic (lab.extension), the owner's grid by an
// ephemeral lab.extension_set on lab:{id}. Spec: docs/specs/labs.md
// (Per-student reopen).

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

// The reopen's events: to the student (stored, user:{id}) and to the
// owner's grid (ephemeral, lab:{id}).
const (
	ExtensionEvent = "lab.extension"
	ExtensionSet   = "lab.extension_set"
)

// maxExtension is how far ahead a reopen may run.
const maxExtension = 366 * 24 * time.Hour

// Extension is a student's reopen of a lab, as the API answers it.
type Extension struct {
	MemberID uuid.UUID `json:"member_id"`
	Until    time.Time `json:"until"`
}

// ExtensionNotice is the payload of lab.extension (to the student; until
// null: removed).
type ExtensionNotice struct {
	ClassID uuid.UUID  `json:"class_id"`
	LabID   uuid.UUID  `json:"lab_id"`
	Until   *time.Time `json:"until"`
}

// ExtensionPush is the payload of lab.extension_set (to the owner's grid;
// until null: removed).
type ExtensionPush struct {
	LabID    uuid.UUID  `json:"lab_id"`
	MemberID uuid.UUID  `json:"member_id"`
	Until    *time.Time `json:"until"`
}

// setExtension answers PUT /app/classes/{id}/labs/{lid}/extensions/{memberId}
// {until} ({extension}) and DELETE … ({extension: null}). until is the org's
// wall clock (YYYY-MM-DDTHH:MM), in the future and within a year (400
// invalid_until). The member is an active student of the class (of the
// session's group for a live lab whose session has one; 404 otherwise). Any
// state but a draft (409 lab_draft). The same date again, or removing none,
// changes nothing.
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
	// The class's lock, a live lab's session shared, the lab's row: a save
	// (the lab shared) reads the reopen before or after this change.
	c, x, err := s.locked(r, a, q)
	if err != nil {
		return err
	}
	ctx := r.Context()
	if x.State == Draft {
		return httpx.Conflict("lab_draft", "a draft lab is not reopened: open it")
	}
	cur, err := q.GetLabExtension(ctx, dbq.GetLabExtensionParams{LabID: x.ID, MemberID: mid, OrgID: c.OrgID})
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
			return httpx.JSON(w, http.StatusOK, map[string]any{"extension": nil})
		}
		if _, err := q.DeleteLabExtension(ctx, dbq.DeleteLabExtensionParams{LabID: x.ID, MemberID: mid, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.extension_removed", "lab", x.ID, map[string]any{"member": mid}); err != nil {
			return err
		}
		account, tell = cur.AccountID, cur.Notify
	} else {
		t, err := s.extensionUntil(r, q, c.OrgID, in.Until)
		if err != nil {
			return err
		}
		m, err := q.LabExtensionMember(ctx, dbq.LabExtensionMemberParams{MemberID: mid, LabID: x.ID, OrgID: c.OrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		if exists && cur.Until.Equal(t) {
			return extensionAnswer(w, &Extension{MemberID: mid, Until: cur.Until})
		}
		if err := q.SetLabExtension(ctx, dbq.SetLabExtensionParams{LabID: x.ID, MemberID: mid, OrgID: c.OrgID, ClassID: c.ID, Until: t, GrantedBy: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "lab.extension_granted", "lab", x.ID, map[string]any{"member": mid, "until": t.UTC().Format(time.RFC3339)}); err != nil {
			return err
		}
		until, account, tell = &t, m.AccountID, m.Notify
		// The student's bell (M7-T01c): granted or moved, on a lab they see
		// now, for an active account. A removal notifies nothing.
		if m.Bell {
			if told, err = notify.Account(ctx, q, c.OrgID, &c.ID, account, notify.LabExtension, map[string]any{"class": c.ID, "class_title": c.Title,
				"lab": x.ID, "lab_title": x.Title, "until": t.UTC().Format(time.RFC3339)}, a.AccountID); err != nil {
				return err
			}
		}
	}
	// The student is told once, by a stored event (last: the topic stays
	// locked until the commit), only when active with an account not
	// disabled; their page reads the lab again.
	// The bell's event after it, on the same one topic.
	if tell {
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(account)}, ExtensionEvent, ExtensionNotice{ClassID: c.ID, LabID: x.ID, Until: until}); err != nil {
			return err
		}
	}
	if err := notify.Tell(ctx, q, told, notify.LabExtension); err != nil {
		return err
	}
	push := ExtensionPush{LabID: x.ID, MemberID: mid, Until: until}
	afterCommit(ctx, func() { s.publish(x.ID, ExtensionSet, push) })
	if until == nil {
		return httpx.JSON(w, http.StatusOK, map[string]any{"extension": nil})
	}
	return extensionAnswer(w, &Extension{MemberID: mid, Until: *until})
}

// extensionUntil reads a reopen's date in the org's wall clock: in the
// future (the server's clock, the save's) and at most a year ahead.
func (s *Service) extensionUntil(r *http.Request, q *dbq.Queries, org uuid.UUID, v string) (time.Time, error) {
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
	if !t.After(now) || t.After(now.Add(maxExtension)) {
		return time.Time{}, httpx.BadRequest("invalid_until", "until is in the future, within a year")
	}
	return t, nil
}

func extensionAnswer(w http.ResponseWriter, e *Extension) error {
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]*Extension{"extension": e})
}
