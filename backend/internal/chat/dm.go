package chat

// DMs (M8-T02a): one channel per class member, between that student and
// the class's owner. It is made on first use by either side
// (POST /app/classes/{id}/chat/dms), never by a read. The messages routes
// and chat.send serve it like the class channel (access in ChatChannel and
// ChatWriteTarget); its events go to the two participants' user: topics.

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// openDM answers POST /app/classes/{id}/chat/dms {member_id?}: the DM
// channel of a member, made the first time (201 {channel}) or the existing
// one (200 {channel}). A student opens their own (no body, {} or their own
// member id); the class's owner names the member (400 invalid_member
// without one). 404 unless the member is an active student of the class
// and the caller is that student or the class's owner. 409 class_read_only
// on a read-only class, then 403 chat_disabled while the DM switch is off
// (for both sides). Under the class's share lock (ChatDMTarget), so a
// switch, an archive or a removal cannot pass between the checks and the
// insert; parallel opens make one channel (the unique index).
func (s *Service) openDM(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		MemberID *uuid.UUID `json:"member_id"`
	}
	// No body (also a chunked empty one): the caller's own DM.
	if r.ContentLength != 0 {
		if err := decodeOptional(w, r, &in); err != nil {
			return err
		}
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if a.Kind == db.RoleProfessor && in.MemberID == nil {
		return httpx.BadRequest("invalid_member", "member_id is required")
	}
	ctx := r.Context()
	t, err := q.ChatDMTarget(ctx, dbq.ChatDMTargetParams{AccountID: a.AccountID, MemberID: in.MemberID, ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	ro := readOnly(t.ClassArchivedAt, t.OrgArchivedAt, t.OwnerStatus)
	if ro != "" {
		return classes.ErrReadOnly(ro)
	}
	if !t.ChatDmEnabled {
		return errDisabled()
	}
	ch, created, err := ensureDM(ctx, q, t)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	return httpx.JSON(w, status, map[string]Channel{"channel": {ID: ch, Kind: KindDM, Enabled: true, MemberID: &t.MemberID,
		CanSend: !a.Impersonating()}})
}

// ensureDM is the member's DM channel of target t (ChatDMTarget, so the
// class and member are shared-locked), made the first time (created true).
// Parallel makes produce one channel (the unique index).
func ensureDM(ctx context.Context, q *dbq.Queries, t dbq.ChatDMTargetRow) (uuid.UUID, bool, error) {
	if t.ChannelID != nil {
		return *t.ChannelID, false, nil
	}
	made, err := q.InsertDMChannel(ctx, dbq.InsertDMChannelParams{ID: db.NewID(), OrgID: t.OrgID, ClassID: &t.ClassID, MemberID: &t.MemberID})
	switch {
	case err == nil:
		return made, true, nil
	case errors.Is(err, pgx.ErrNoRows):
		// A parallel open made it first (and has committed: the insert
		// waited for it).
		made, err = q.DMChannelOf(ctx, dbq.DMChannelOfParams{MemberID: &t.MemberID, OrgID: t.OrgID})
		return made, false, err
	}
	return uuid.Nil, false, err
}

// decodeOptional is httpx.DecodeJSON where an empty body (a chunked one
// without a length) leaves v as it is.
func decodeOptional(w http.ResponseWriter, r *http.Request, v any) error {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<12))
	if err != nil {
		return httpx.BadRequest("bad_request", "invalid JSON body")
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	return httpx.DecodeJSON(w, r, v)
}

// DM is a row of the owner's DM list.
type DM struct {
	ChannelID uuid.UUID `json:"channel_id"`
	MemberID  uuid.UUID `json:"member_id"`
	// Name: the student's display name (no email, no photo).
	Name          string    `json:"name"`
	LastMessageID uuid.UUID `json:"last_message_id"`
	LastMessageAt time.Time `json:"last_message_at"`
	// Unread (M8-T05a): the student's live messages above the owner's read
	// mark, counted up to MaxUnread.
	Unread int `json:"unread"`
}

// listDMs answers GET /app/classes/{id}/chat/dms?before=&limit=: {dms,
// more}, the owner's DMs of the class that have a message, of its active
// members, newest last message first. Keyset on the last message id
// (before: the previous page's last last_message_id); limit 1 to 50,
// default 50. The owner only (a colleague, another org 404; a student 403
// by the route's access class). Read whatever the DM switch (the owner
// keeps the history).
func (s *Service) listDMs(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	qs := r.URL.Query()
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	var before *uuid.UUID
	if v := qs.Get("before"); v != "" {
		u, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		before = &u
	}
	rows, err := q.ChatDMList(ctx, dbq.ChatDMListParams{ClassID: &c.ID, OrgID: c.OrgID, AccountID: &a.AccountID, Before: before, Lim: int32(lim + 1)})
	if err != nil {
		return err
	}
	more := len(rows) > lim
	if more {
		rows = rows[:lim]
	}
	out := make([]DM, 0, len(rows))
	for _, x := range rows {
		if x.MemberID == nil || x.LastMessageID == nil {
			continue // not a DM, no message: the query excludes both
		}
		out = append(out, DM{ChannelID: x.ID, MemberID: *x.MemberID, Name: x.DisplayName, LastMessageID: *x.LastMessageID, LastMessageAt: x.LastMessageAt,
			Unread: int(x.Unread)})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"dms": out, "more": more})
}
