package chat

// Unread counts, typing and presence (M8-T05a, M8 decision 9). A reader's
// mark (chat_reads.last_read_id) is the only stored part: it moves forward
// through PUT /app/chat/channels/{id}/read and the unread counts are
// computed from it on each read. Typing is published, never stored, to the
// channel's audience; presence is read from the hub's live connections on
// request. Spec: docs/specs/chat.md ("Unread, typing, presence").

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// MaxUnread caps every unread count (a channel's, a class's, the
	// total): the web shows "99+" above 99.
	MaxUnread = 100
	// TypingMessage is the socket message a composer sends while its
	// reader types.
	TypingMessage = "chat.typing"
	// TypingEvery is the least time between two typing signals of one
	// connection in one channel; extra ones are dropped silently.
	TypingEvery = 3 * time.Second
)

func errInvalidRead() error {
	return httpx.BadRequest("invalid_last_read_id", "last_read_id must be a message of this channel")
}

// Read is a reader's mark in a channel.
type Read struct {
	ChannelID  uuid.UUID `json:"channel_id"`
	LastReadID uuid.UUID `json:"last_read_id"`
}

// markRead answers PUT /app/chat/channels/{id}/read {last_read_id}:
// {read: {channel_id, last_read_id}}, the mark as stored. The channel's
// read rules (404 without access, 403 chat_disabled for a student while
// off); last_read_id must be a message of the channel (a tombstone too),
// else 400 invalid_last_read_id. The mark never moves back: the same or a
// lower id changes nothing and answers the stored mark. A move is told
// chat.read {channel, last_read_id} on the reader's own user: topic (her
// other tabs). An impersonation is refused (403 read_only_impersonation,
// the route is a write); a read-only class is not (a mark is the reader's
// own state, and an archived class's history is still read).
func (s *Service) markRead(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		LastReadID *uuid.UUID `json:"last_read_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.LastReadID == nil || *in.LastReadID == uuid.Nil {
		return errInvalidRead()
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ch, err := s.access(r, q, a, id)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ok, err := q.ChatMessageInChannel(ctx, dbq.ChatMessageInChannelParams{ID: *in.LastReadID, ChannelID: ch.ID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	if !ok {
		return errInvalidRead()
	}
	last, err := q.AdvanceChatRead(ctx, dbq.AdvanceChatReadParams{ChannelID: ch.ID, AccountID: a.AccountID, OrgID: a.ActiveOrgID,
		ClassID: ch.ClassID, LastReadID: *in.LastReadID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		// Not moved: the stored mark is at or above it.
		last, err = q.ChatReadOf(ctx, dbq.ChatReadOfParams{ChannelID: ch.ID, AccountID: a.AccountID, OrgID: a.ActiveOrgID})
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		// Last: the reader's other tabs clear the channel's badge.
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(a.AccountID)}, EventRead,
			map[string]uuid.UUID{"channel": ch.ID, "last_read_id": last}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Read{"read": {ChannelID: ch.ID, LastReadID: last}})
}

// ClassUnread is a class's unread total for the navigation.
type ClassUnread struct {
	ClassID uuid.UUID `json:"class_id"`
	Unread  int       `json:"unread"`
}

// unread answers GET /app/chat/unread: {classes: [{class_id, unread}],
// total}, the caller's unread per class over the channels they read in
// their classes that are not archived, in an org that is not archived
// (ChatUnreadByClass), classes without
// unread left out, ordered by class id. Each count, and the total, is
// capped at MaxUnread. One query, at most 500 classes.
func (s *Service) unread(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	rows, err := q.ChatUnreadByClass(r.Context(), dbq.ChatUnreadByClassParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	out := make([]ClassUnread, 0, len(rows))
	total := 0
	for _, x := range rows {
		n := min(int(x.Unread), MaxUnread)
		out = append(out, ClassUnread{ClassID: x.ClassID, Unread: n})
		total += n
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"classes": out, "total": min(total, MaxUnread)})
}

// online is the hub's presence, nobody without a hub.
func (s *Service) online(org uuid.UUID, accounts []uuid.UUID) map[uuid.UUID]bool {
	if s.hub == nil {
		return map[uuid.UUID]bool{}
	}
	return s.hub.Online(org, accounts)
}

// presence answers GET /app/classes/{id}/chat/presence. The class's owner:
// {online_member_ids, online_count}, the class's active students (account not disabled)
// with a live socket in the class's org now, in member id order. An active
// student: {professor_online, online_count}, whether the owner has one, while either
// switch is on (403 chat_disabled when both are off); never her
// classmates'. Anyone else 404. From the hub on each call, never stored; an
// impersonation's socket is nobody's presence.
func (s *Service) presence(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.chatClass(r, q, a, id)
	if err != nil {
		return err
	}
	if !x.IsOwner && !x.ChatClassEnabled && !x.ChatDmEnabled {
		return errDisabled()
	}
	ms, err := q.ChatPresenceMembers(r.Context(), dbq.ChatPresenceMembersParams{ClassID: x.ID, OrgID: x.OrgID})
	if err != nil {
		return err
	}
	accounts := make([]uuid.UUID, 0, len(ms)+1)
	for _, m := range ms {
		accounts = append(accounts, m.AccountID)
	}
	accounts = append(accounts, x.OwnerID)
	on := s.online(x.OrgID, accounts)
	// The count: the class's people with a live socket, its active
	// students and its professor (UX3-T02s). Nobody's identity.
	count := 0
	for _, acc := range accounts {
		if on[acc] {
			count++
		}
	}
	if x.IsOwner {
		ids := []uuid.UUID{}
		for _, m := range ms {
			if on[m.AccountID] {
				ids = append(ids, m.ID)
			}
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"online_member_ids": ids, "online_count": count})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"professor_online": on[x.OwnerID], "online_count": count})
}

// socketTyping handles chat.typing {channel_id}: the caller is typing in
// the channel. Read rights and the send's own state are needed: the
// channel's access (not_found), the switch (chat_disabled, the owner too:
// nobody would read), a writable class (class_read_only) and, in the class
// channel, not muted (chat_muted; a muted student still types in her DM).
// An impersonation is refused by the guard (a write). At most one per
// TypingEvery per channel and connection, checked before the database:
// extras are acked ok and dropped; a refused one does not use the slot.
// Published, never stored, {channel, account_id, name} to the channel's
// audience only: the class's topic for the class channel, the owner's and
// the member's user: topics for a DM. The ack carries nothing.
func (s *Service) socketTyping(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in struct {
		ChannelID uuid.UUID `json:"channel_id"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.ChannelID == uuid.Nil {
		return nil, httpx.BadRequest("invalid_message", "channel_id is required")
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return nil, err
	}
	// The limit first, on the channel asked for: a dropped frame costs no
	// transaction. A refusal below gives the slot back, so refusals are
	// always acked.
	key := TypingMessage + ":" + in.ChannelID.String()
	if s.hub == nil || !realtime.Throttle(ctx, key, TypingEvery) {
		return nil, nil
	}
	topics, err := s.typingTopics(ctx, a, in.ChannelID)
	if err != nil {
		realtime.Unthrottle(ctx, key)
		return nil, err
	}
	// Many viewers, one payload: name stays the Latin name (an open old tab
	// still shows one) and name_ar is the Arabic one or null; the web picks
	// (docs/plans/NAMES.md decision 7).
	payload := map[string]any{"channel": in.ChannelID, "account_id": a.AccountID, "name": a.DisplayName, "name_ar": a.DisplayNameAr}
	for _, t := range topics {
		s.hub.Publish(t, EventTyping, payload)
	}
	return nil, nil
}

// typingTopics checks a's typing in channel id (the access, then the
// send's state) and returns the channel's audience topics.
func (s *Service) typingTopics(ctx context.Context, a auth.Actor, id uuid.UUID) ([]string, error) {
	scope := a.Scope()
	scope.ReadOnly = true
	var (
		ch           dbq.ChatChannelRow
		projectUsers []uuid.UUID
	)
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		q := dbq.New(tx)
		ch, err = s.accessCtx(ctx, q, a, id)
		if err != nil {
			return err
		}
		if ch.Kind == KindProject && ch.ProjectID != nil {
			projectUsers, err = q.ProjectChatTopicsFor(ctx, dbq.ProjectChatTopicsForParams{ProjectID: *ch.ProjectID, OrgID: a.ActiveOrgID})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); reason != "" {
		return nil, classes.ErrReadOnly(reason)
	}
	if !ch.Enabled {
		return nil, errDisabled()
	}
	if ch.Muted {
		return nil, ErrMuted()
	}
	switch {
	case ch.Kind == KindClass && ch.ClassID != nil:
		return []string{classes.ClassTopic(*ch.ClassID)}, nil
	case ch.Kind == KindDM && ch.DmAccountID != nil:
		return []string{realtime.UserTopic(ch.OwnerID), realtime.UserTopic(*ch.DmAccountID)}, nil
	case ch.Kind == KindProject && ch.ProjectID != nil:
		topics := make([]string, 0, len(projectUsers))
		for _, uid := range projectUsers {
			topics = append(topics, realtime.UserTopic(uid))
		}
		return topics, nil
	}
	return nil, httpx.NotFound("not_found")
}
