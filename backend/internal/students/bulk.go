package students

// The bulk actions (UX4-T01s): each takes a selection of member ids (the
// Students list's checkboxes), is the class owner's, runs in one
// transaction under the class's lock and is all or nothing: one id that is
// not a member of this class (or not in the state the action needs) fails
// the whole request, with nothing changed. Each writes one audit row with the
// class member ids (never account ids); the single actions' rules apply.

import (
	"context"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/participation"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

func errMembers() error {
	return httpx.BadRequest("invalid_members", "member_ids must hold 1 to 200 distinct members of this class (100 for a message)")
}

// selection checks the selection's shape: 1 to max ids as sent, none nil. A
// repeated id counts once.
func selection(raw []uuid.UUID, max int) ([]uuid.UUID, error) {
	if len(raw) == 0 || len(raw) > max {
		return nil, errMembers()
	}
	seen := make(map[uuid.UUID]bool, len(raw))
	ids := make([]uuid.UUID, 0, len(raw))
	for _, id := range raw {
		if id == uuid.Nil {
			return nil, errMembers()
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// targets locks the class (404 for another's, 409 class_read_only) and the
// selection's members (in id order): every id must be a member of the class,
// else 400 invalid_members.
func targets(ctx context.Context, q *dbq.Queries, a auth.Actor, r *http.Request, ids []uuid.UUID) (dbq.Class, []dbq.StudentsBulkTargetsRow, error) {
	cid, err := classID(r)
	if err != nil {
		return dbq.Class{}, nil, err
	}
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return c, nil, err
	}
	ts, err := q.StudentsBulkTargets(ctx, dbq.StudentsBulkTargetsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
	if err != nil {
		return c, nil, err
	}
	if len(ts) != len(ids) {
		return c, nil, errMembers()
	}
	return c, ts, nil
}

// all checks that every target satisfies ok (else 400 invalid_members).
func all(ts []dbq.StudentsBulkTargetsRow, ok func(dbq.StudentsBulkTargetsRow) bool) error {
	for _, t := range ts {
		if !ok(t) {
			return errMembers()
		}
	}
	return nil
}

func idsOf(ts []dbq.StudentsBulkTargetsRow) []uuid.UUID {
	out := make([]uuid.UUID, len(ts))
	for i, t := range ts {
		out[i] = t.ID
	}
	return out
}

// bulkGroup answers POST .../students/bulk/group {member_ids, group_id}:
// 200 {moved}. Each student joins the group, leaving their other group of
// its kind (the single move's rule: pending and active members). 400
// invalid_group for a group of another class.
func (s *Service) bulkGroup(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		MemberIDs []uuid.UUID `json:"member_ids"`
		GroupID   uuid.UUID   `json:"group_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ids, err := selection(in.MemberIDs, MaxBulk)
	if err != nil {
		return err
	}
	cid, err := classID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := classes.Locked(ctx, q, a, cid)
	if err != nil {
		return err
	}
	// The single move's own code (pending and active members, one statement).
	g, err := classes.MoveIntoGroup(ctx, q, c, ids, in.GroupID)
	if err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.members_moved", "class", c.ID, map[string]any{"count": len(ids), "group": g.ID, "members": ids}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int{"moved": len(ids)})
}

// bulkPoints answers POST .../students/bulk/points {client_id, member_ids,
// value, tag?, note?}: 201 {awarded, already} (200 when nothing new was
// stored: a replay). One mark of value 1 or -1 for each active student, the
// single mark's tag and note rules (a quick tag of that kind of mark; a note
// of at most 200 characters), not tied to a session. client_id (1 to 64
// letters, digits, - or _) is the idempotency key: each mark's id is derived
// from the class, the actor, the key and the member, so a retry or a double
// click stores nothing twice (already counts the marks that existed); a
// replay with other values keeps the first marks.
func (s *Service) bulkPoints(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		ClientID  string      `json:"client_id"`
		MemberIDs []uuid.UUID `json:"member_ids"`
		Value     int16       `json:"value"`
		Tag       *string     `json:"tag"`
		Note      *string     `json:"note"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if err := chat.CheckClientID(in.ClientID); err != nil {
		return err
	}
	if in.Value != 1 && in.Value != -1 {
		return httpx.BadRequest("invalid_value", "value is 1 or -1")
	}
	if in.Tag != nil {
		tags := participation.PlusTags
		if in.Value == -1 {
			tags = participation.MinusTags
		}
		if !slices.Contains(tags, *in.Tag) {
			return httpx.BadRequest("invalid_tag", "this tag is not one of this kind of mark's")
		}
	}
	if in.Note != nil {
		n := strings.TrimSpace(*in.Note)
		switch {
		case n == "":
			in.Note = nil
		case !utf8.ValidString(n) || strings.ContainsRune(n, 0) || utf8.RuneCountInString(n) > 200:
			return httpx.BadRequest("invalid_note", "the note is at most 200 characters")
		default:
			in.Note = &n
		}
	}
	ids, err := selection(in.MemberIDs, MaxBulk)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, ts, err := targets(ctx, q, a, r, ids)
	if err != nil {
		return err
	}
	if err := all(ts, func(t dbq.StudentsBulkTargetsRow) bool { return t.Status == "active" }); err != nil {
		return err
	}
	markIDs := make([]uuid.UUID, len(ts))
	for i, t := range ts {
		markIDs[i] = uuid.NewSHA1(markNamespace, []byte(c.ID.String()+"|"+a.AccountID.String()+"|"+in.ClientID+"|"+t.ID.String()))
	}
	made, err := q.BulkCreateParticipationMarks(ctx, dbq.BulkCreateParticipationMarksParams{OrgID: c.OrgID, ClassID: c.ID, Value: in.Value, Tag: in.Tag,
		Note: in.Note, CreatedBy: a.AccountID, MarkIds: markIDs, MemberIds: idsOf(ts)})
	if err != nil {
		return err
	}
	res := map[string]int{"awarded": len(made), "already": len(ids) - len(made)}
	if len(made) == 0 {
		return httpx.JSON(w, http.StatusOK, res)
	}
	meta := map[string]any{"count": len(made), "value": in.Value, "members": made}
	if in.Tag != nil {
		meta["tag"] = *in.Tag
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "participation.marks_added_bulk", "class", c.ID, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, res)
}

// markNamespace derives the ids of a bulk points request's marks.
var markNamespace = uuid.MustParse("6b1f6e0e-4f0a-5c63-9f0b-1f2a3d4c5e6f")

// bulkMute answers POST .../students/bulk/mute {member_ids, muted, until?}:
// 200 {changed, unchanged}. The single mute's rules (the end in the future
// and within a year, only with muted true; a mute still holding with the
// same end changes nothing), on active students whose account is not
// disabled.
func (s *Service) bulkMute(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		MemberIDs []uuid.UUID `json:"member_ids"`
		Muted     *bool       `json:"muted"`
		Until     *time.Time  `json:"until"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Muted == nil {
		return httpx.BadRequest("invalid_mute", "muted (true or false) is required")
	}
	if !*in.Muted && in.Until != nil {
		return httpx.BadRequest("invalid_until", "an unmute has no end")
	}
	until, err := s.chat.MuteUntil(in.Until)
	if err != nil {
		return err
	}
	ids, err := selection(in.MemberIDs, MaxBulk)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, ts, err := targets(ctx, q, a, r, ids)
	if err != nil {
		return err
	}
	if err := all(ts, func(t dbq.StudentsBulkTargetsRow) bool { return t.Status == "active" && t.AccountStatus != "disabled" }); err != nil {
		return err
	}
	changed, err := s.chat.BulkMute(ctx, q, a, c, ts, *in.Muted, until)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int{"changed": changed, "unchanged": len(ids) - changed})
}

// bulkRemove answers POST .../students/bulk/remove {member_ids}: 200
// {removed, unchanged}. The single removal's rules: the status becomes
// removed, the groups and the official-list claims are dropped, the history
// stays (attendance, grades), the student's open pages lose the class; a
// removed member is left alone (unchanged). Any status of the class's
// members, pending ones included.
func (s *Service) bulkRemove(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		MemberIDs []uuid.UUID `json:"member_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ids, err := selection(in.MemberIDs, MaxBulk)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, _, err := targets(ctx, q, a, r, ids)
	if err != nil {
		return err
	}
	gone, err := q.StudentsRemoveMembers(ctx, dbq.StudentsRemoveMembersParams{OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
	if err != nil {
		return err
	}
	if len(gone) > 0 {
		removed := make([]uuid.UUID, len(gone))
		topics := make([]string, len(gone))
		for i, g := range gone {
			removed[i] = g.ID
			topics[i] = realtime.UserTopic(g.AccountID)
		}
		if err := q.StudentsDeleteMemberGroups(ctx, dbq.StudentsDeleteMemberGroupsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: removed}); err != nil {
			return err
		}
		if err := q.StudentsReleaseRosterClaims(ctx, dbq.StudentsReleaseRosterClaimsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: removed}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.members_removed_bulk", "class", c.ID, map[string]any{"count": len(removed), "members": removed}); err != nil {
			return err
		}
		// Last: the removed students' topics are recomputed (realtime).
		if err := realtime.EmitEach(ctx, q, topics, classes.MembershipChanged, map[string]any{"class": c.ID, "status": "removed"}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]int{"removed": len(gone), "unchanged": len(ids) - len(gone)})
}

// MessageResult is a bulk message's answer.
type MessageResult struct {
	// Sent: DMs stored now; Already: recipients whose message of this
	// client_id was stored before (a replay of the same request).
	Sent    int `json:"sent"`
	Already int `json:"already"`
	// Skipped: selected students who could not receive it (no longer
	// active, or an account disabled), with why.
	Skipped []Skipped `json:"skipped"`
}

// Skipped is a selected student a message did not reach.
type Skipped struct {
	MemberID uuid.UUID `json:"member_id"`
	Reason   string    `json:"reason"`
}

// bulkMessage answers POST .../students/bulk/message {client_id, body,
// member_ids}: 201 {sent, already, skipped} (200 when nothing new was
// stored: a replay). The professor's DM to each student through the chat's
// send path, in one transaction, one text. Refusals of the whole request:
// 400 for a malformed body, key or selection, or an id that is not a member
// of the class; 409 class_read_only; 403 chat_disabled while the class's DM
// switch is off; 429 rate_limited (5 bulk messages a minute per account,
// Retry-After); 409 no_recipients when no selected student can receive it.
// A student who is not active any more or whose account is disabled is
// skipped and reported, the others get the message (a partial result, since
// a stale list is the usual cause and a refusal would make the professor
// resend to everyone). A class mute does not stop a DM. client_id is the
// idempotency key: a replay stores nothing twice (already counts those).
// No email is sent.
func (s *Service) bulkMessage(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in struct {
		ClientID  string      `json:"client_id"`
		Body      string      `json:"body"`
		MemberIDs []uuid.UUID `json:"member_ids"`
	}
	if err := httpx.DecodeJSONLimit(w, r, &in, 1<<16); err != nil {
		return err
	}
	if err := chat.CheckClientID(in.ClientID); err != nil {
		return err
	}
	body, err := chat.Body(in.Body)
	if err != nil {
		return err
	}
	ids, err := selection(in.MemberIDs, MaxMessage)
	if err != nil {
		return err
	}
	if ok, wait := s.chat.AllowBulk(a); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(max(wait, time.Second).Seconds()))))
		return httpx.TooManyRequests()
	}
	var res MessageResult
	err = db.InTx(r.Context(), s.pool, a.Scope(), func(tx pgx.Tx) error {
		ctx := r.Context()
		q := dbq.New(tx)
		c, ts, err := targets(ctx, q, a, r, ids)
		if err != nil {
			return err
		}
		if !c.ChatDmEnabled {
			return httpx.Forbidden("chat_disabled")
		}
		res = MessageResult{Skipped: []Skipped{}}
		var to []dbq.StudentsBulkTargetsRow
		for _, t := range ts {
			switch {
			case t.Status != "active":
				res.Skipped = append(res.Skipped, Skipped{t.ID, "not_active"})
			case t.AccountStatus == "disabled":
				res.Skipped = append(res.Skipped, Skipped{t.ID, "account_disabled"})
			default:
				to = append(to, t)
			}
		}
		if len(to) == 0 {
			return httpx.Conflict("no_recipients", "none of the selected students can receive a message")
		}
		out, err := s.chat.BulkDM(ctx, q, a, c, to, in.ClientID, body)
		if err != nil {
			return err
		}
		res.Sent, res.Already = out.Sent, out.Already
		for _, id := range out.Skipped {
			res.Skipped = append(res.Skipped, Skipped{id, "unavailable"})
		}
		if res.Sent == 0 && res.Already == 0 {
			// Every recipient went away between the check and the send.
			return httpx.Conflict("no_recipients", "none of the selected students can receive a message")
		}
		if res.Sent == 0 {
			return nil
		}
		return audit.Org(ctx, q, a, c.OrgID, "chat.dm_bulk_sent", "class", c.ID, map[string]any{"count": res.Sent, "skipped": len(res.Skipped), "members": out.SentTo})
	})
	if err != nil || res.Sent == 0 {
		s.chat.ReleaseBulk(a)
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	status := http.StatusCreated
	if res.Sent == 0 {
		status = http.StatusOK
	}
	return httpx.JSON(w, status, res)
}
