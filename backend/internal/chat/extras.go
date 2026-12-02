package chat

// Reactions, replies, pins and accepted answers (UX3-T01s). Spec:
// docs/specs/chat.md ("Reactions, replies, pins, answers (UX3-T01s)"). A
// reply is a field of the send (send.go, Input.ReplyTo); the rest are the
// routes below. Every write takes the channel's locks like a send or a delete
// (writeTarget, then the message), checks the same refusals in the same
// order (mute, rate limit, read-only, switch), and tells the channel's
// topics last (emit).

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// MaxPins bounds a channel's pinned messages (409 pin_limit).
	MaxPins = 10
	// ExcerptLen is a reply's quoted excerpt, in characters.
	ExcerptLen = 140
)

// ReactionEmojis is the static set a message may be reacted to with, in
// display order (the class's list also carries it).
var ReactionEmojis = []string{"👍", "❤️", "😂", "🎉", "😮", "😢", "🙏", "👏"}

// Reaction is one emoji's count on a message.
type Reaction struct {
	Emoji string `json:"emoji"`
	Count int    `json:"count"`
	// Mine: the caller reacted with it.
	Mine bool `json:"mine"`
}

// ReplyTo is the quoted parent of a reply. A deleted parent has no excerpt
// (Deleted true).
type ReplyTo struct {
	ID uuid.UUID `json:"id"`
	// Author is the parent's sender's name, null for a deleted account.
	Author  *string `json:"author"`
	Excerpt string  `json:"excerpt"`
	Deleted bool    `json:"deleted"`
}

// Answer marks a message as the accepted answer to QuestionID.
type Answer struct {
	QuestionID uuid.UUID `json:"question_id"`
	At         time.Time `json:"at"`
}

// excerptOf is the quote of a parent's text (its attachment's name when it
// has none): white space collapsed, at most ExcerptLen characters, then an
// ellipsis.
func excerptOf(body, file string) string {
	t := strings.Join(strings.Fields(body), " ")
	if t == "" {
		t = file
	}
	if utf8.RuneCountInString(t) > ExcerptLen {
		t = string([]rune(t)[:ExcerptLen]) + "…"
	}
	return t
}

func replyOf(x dbq.GetChatMessageRow) *ReplyTo {
	if x.ReplyToID == nil {
		return nil
	}
	r := &ReplyTo{ID: *x.ReplyToID, Author: names.Shown(x.ReplySenderName), Deleted: x.ReplyDeletedAt != nil}
	if !r.Deleted {
		r.Excerpt = excerptOf(x.ReplyExcerpt, x.ReplyFileName)
	}
	return r
}

// attachReactions fills the reactions of ms (one page: one query, never one
// per message).
func attachReactions(ctx context.Context, q *dbq.Queries, a auth.Actor, ms []Message) error {
	ids := make([]uuid.UUID, 0, len(ms))
	for _, m := range ms {
		if m.Deleted == nil {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.ChatReactionsOf(ctx, dbq.ChatReactionsOfParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID, Ids: ids})
	if err != nil {
		return err
	}
	by := map[uuid.UUID][]Reaction{}
	for _, x := range rows {
		by[x.MessageID] = append(by[x.MessageID], Reaction{Emoji: x.Emoji, Count: int(x.N), Mine: x.Mine})
	}
	for i := range ms {
		if rs := by[ms[i].ID]; rs != nil {
			ms[i].Reactions = rs
		}
	}
	return nil
}

// lockMessage loads message id for a write by a: its channel's class shared
// and the channel locked (writeTarget: 404 without access), then the message
// locked (404 unknown).
func (s *Service) lockMessage(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatWriteTargetRow, dbq.LockChatMessageRow, error) {
	chID, err := q.ChatMessageChannel(ctx, dbq.ChatMessageChannelParams{ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return dbq.ChatWriteTargetRow{}, dbq.LockChatMessageRow{}, noRows(err)
	}
	ch, err := s.writeTarget(ctx, q, a, chID)
	if err != nil {
		return ch, dbq.LockChatMessageRow{}, err
	}
	m, err := q.LockChatMessage(ctx, dbq.LockChatMessageParams{ID: id, OrgID: a.ActiveOrgID})
	return ch, m, noRows(err)
}

func errMessageDeleted() error {
	return httpx.Conflict("message_deleted", "the message is deleted")
}

// ownerWrite checks the owner-only writes (pins, answers): the caller owns
// the class (anyone else 404), the channel is the class's (409
// not_class_channel), the class is writable (409 class_read_only) and, when
// the write adds (add), the switch is on (403 chat_disabled).
func ownerWrite(ch dbq.ChatWriteTargetRow, add bool) error {
	if !ch.IsOwner || ch.ClassID == nil {
		return httpx.NotFound("not_found")
	}
	if ch.Kind != KindClass {
		return httpx.Conflict("not_class_channel", "pins and answers are for the class channel")
	}
	if reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); reason != "" {
		return classes.ErrReadOnly(reason)
	}
	if add && !ch.Enabled {
		return errDisabled()
	}
	return nil
}

func auditMeta(ch dbq.ChatWriteTargetRow, m dbq.LockChatMessageRow) map[string]any {
	// The sender as the class member, never the account (see delete).
	meta := map[string]any{"class": ch.ClassID, "channel": ch.ID}
	if m.SenderMemberID != nil {
		meta["member"] = *m.SenderMemberID
	}
	return meta
}

// messageAnswer answers 200 {message} with message id as the caller reads it.
func messageAnswer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries, id uuid.UUID) error {
	x, err := q.GetChatMessage(r.Context(), dbq.GetChatMessageParams{ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	ms := []Message{message(a, x)}
	if err := attachReactions(r.Context(), q, a, ms); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Message{"message": ms[0]})
}

// react answers PUT /app/chat/messages/{id}/reaction {emoji, on?}:
// {message_id, emoji, active, reactions}. The caller's reaction with that
// emoji (one of ReactionEmojis, 400 invalid_emoji) is added (on true),
// removed (on false) or toggled (on absent); a repeat changes nothing and
// tells nothing. Reacting is writing to the channel: a student of the
// channel, the owner, never a muted member (403 chat_muted), not past the
// reaction limit (429 rate_limited), not on a read-only class (409
// class_read_only) or a channel that is off (403 chat_disabled), never on a
// deleted message (409 message_deleted). Removing a reaction is refused
// the same (a muted student keeps hers). A change is told on the channel's
// topics (chat.message_reaction: the count, never who) and, with mine, on the
// reactor's own user: topic (chat.reaction_mine).
func (s *Service) react(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Emoji string `json:"emoji"`
		On    *bool  `json:"on"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if !validEmoji(in.Emoji) {
		return httpx.BadRequest("invalid_emoji", "emoji must be one of the class's reaction emojis")
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ch, m, err := s.lockMessage(ctx, q, a, id)
	if err != nil {
		return err
	}
	if ch.Kind == KindProject {
		return httpx.Conflict("not_class_channel", "reactions are not supported on project chat")
	}
	reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus)
	if ch.Muted && ch.Enabled && reason == "" {
		return ErrMuted()
	}
	if ok, wait := s.reacts.Allow(a.AccountID.String()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(max(wait, time.Second).Seconds()))))
		return httpx.TooManyRequests()
	}
	if reason != "" {
		return classes.ErrReadOnly(reason)
	}
	if !ch.Enabled {
		return errDisabled()
	}
	if m.DeletedAt != nil {
		return errMessageDeleted()
	}
	var changed, active bool
	remove := func() error {
		n, err := q.RemoveChatReaction(ctx, dbq.RemoveChatReactionParams{MessageID: m.ID, AccountID: a.AccountID, Emoji: in.Emoji, OrgID: a.ActiveOrgID})
		changed, active = n > 0, false
		return err
	}
	add := func() error {
		n, err := q.AddChatReaction(ctx, dbq.AddChatReactionParams{MessageID: m.ID, AccountID: a.AccountID, Emoji: in.Emoji, OrgID: a.ActiveOrgID})
		changed, active = n > 0, true
		return err
	}
	switch {
	case in.On == nil:
		// A toggle: removing what is there, else adding.
		if err = remove(); err == nil && !changed {
			err = add()
		}
	case *in.On:
		err = add()
	default:
		err = remove()
	}
	if err != nil {
		return err
	}
	if in.On != nil {
		active = *in.On
	}
	rs := []Message{{ID: m.ID, Reactions: []Reaction{}}}
	if err := attachReactions(ctx, q, a, rs); err != nil {
		return err
	}
	count := 0
	for _, x := range rs[0].Reactions {
		if x.Emoji == in.Emoji {
			count = x.Count
		}
	}
	if changed {
		if err := emit(ctx, q, ch, EventReaction, map[string]any{"channel": ch.ID, "id": m.ID, "emoji": in.Emoji, "count": count}); err != nil {
			return err
		}
		// The reactor's own tabs: whether she now reacts with it.
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(a.AccountID)}, EventReactionMine,
			map[string]any{"channel": ch.ID, "id": m.ID, "emoji": in.Emoji, "active": active}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"message_id": m.ID, "emoji": in.Emoji, "active": active, "reactions": rs[0].Reactions})
}

func validEmoji(e string) bool {
	for _, x := range ReactionEmojis {
		if x == e {
			return true
		}
	}
	return false
}

// pins answers GET /app/chat/channels/{id}/pins: {messages}, the channel's
// pinned messages as the channel shows them, newest pin first, at most
// MaxPins. Anyone who can read the channel (a DM has none).
func (s *Service) pins(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ch, err := s.access(r, q, a, id)
	if err != nil {
		return err
	}
	xs, err := q.ChatPinned(r.Context(), dbq.ChatPinnedParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID, Lim: MaxPins})
	if err != nil {
		return err
	}
	out := make([]Message, 0, len(xs))
	for _, x := range xs {
		out = append(out, message(a, dbq.GetChatMessageRow(x)))
	}
	if err := attachReactions(r.Context(), q, a, out); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"messages": out})
}

// pin answers PUT /app/chat/messages/{id}/pin: 200 {message}. The class's
// owner pins a live message of the class channel (not a DM: 409
// not_class_channel); at most MaxPins per channel (409 pin_limit); pinning a
// pinned message changes nothing. Audited chat.message_pinned (the class,
// the channel and the sender's member id) and told (chat.message_pinned).
func (s *Service) pin(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ch, m, err := s.lockMessage(ctx, q, a, id)
	if err != nil {
		return err
	}
	if ch.Kind == KindProject {
		return httpx.Conflict("not_class_channel", "reactions are not supported on project chat")
	}
	if err := ownerWrite(ch, true); err != nil {
		return err
	}
	if m.DeletedAt != nil {
		return errMessageDeleted()
	}
	n, err := q.AddChatPin(ctx, dbq.AddChatPinParams{MessageID: m.ID, OrgID: a.ActiveOrgID, ClassID: *ch.ClassID, ChannelID: ch.ID, PinnedBy: &a.AccountID})
	if err != nil {
		return err
	}
	if n > 0 {
		// The channel is locked: the count is the channel's, race-free. An
		// error rolls the insert back.
		c, err := q.CountChatPins(ctx, dbq.CountChatPinsParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID})
		if err != nil {
			return err
		}
		if c > MaxPins {
			return httpx.Conflict("pin_limit", "a channel holds at most "+strconv.Itoa(MaxPins)+" pinned messages")
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "chat.message_pinned", "chat_message", m.ID, auditMeta(ch, m)); err != nil {
			return err
		}
		if err := emit(ctx, q, ch, EventPinned, map[string]any{"channel": ch.ID, "id": m.ID, "pinned": true}); err != nil {
			return err
		}
	}
	return messageAnswer(w, r, a, q, m.ID)
}

// unpin answers DELETE /app/chat/messages/{id}/pin: 204. Unpinning what is
// not pinned changes nothing. Allowed while the channel is off (the owner
// tidies), not on a read-only class. Audited chat.message_unpinned, told.
func (s *Service) unpin(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ch, m, err := s.lockMessage(ctx, q, a, id)
	if err != nil {
		return err
	}
	if ch.Kind == KindProject {
		return httpx.Conflict("not_class_channel", "reactions are not supported on project chat")
	}
	if err := ownerWrite(ch, false); err != nil {
		return err
	}
	n, err := q.RemoveChatPin(ctx, dbq.RemoveChatPinParams{MessageID: m.ID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	if n > 0 {
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "chat.message_unpinned", "chat_message", m.ID, auditMeta(ch, m)); err != nil {
			return err
		}
		if err := emit(ctx, q, ch, EventPinned, map[string]any{"channel": ch.ID, "id": m.ID, "pinned": false}); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// markAnswer answers PUT /app/chat/messages/{id}/answer: 200 {message}. The
// class's owner marks a live reply of the class channel as the answer to its
// question (the message it replies to, live: 409 not_a_reply for a message
// that replies to nothing, 409 message_deleted for a deleted one or a deleted
// question). A question has one answer: marking another reply moves the mark
// (the old one is told answered false). Marking the answer again changes
// nothing. Audited chat.answer_marked, told (chat.message_answered).
func (s *Service) markAnswer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ch, m, err := s.lockMessage(ctx, q, a, id)
	if err != nil {
		return err
	}
	if ch.Kind == KindProject {
		return httpx.Conflict("not_class_channel", "reactions are not supported on project chat")
	}
	if err := ownerWrite(ch, true); err != nil {
		return err
	}
	if m.DeletedAt != nil {
		return errMessageDeleted()
	}
	if m.ReplyToID == nil {
		return httpx.Conflict("not_a_reply", "only a reply can be marked as the answer")
	}
	question := *m.ReplyToID
	live, err := q.ChatQuestionLive(ctx, dbq.ChatQuestionLiveParams{ID: question, ChannelID: ch.ID, OrgID: a.ActiveOrgID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err != nil || !live {
		return errMessageDeleted()
	}
	cur, err := q.ChatAnswerOf(ctx, dbq.ChatAnswerOfParams{QuestionID: question, OrgID: a.ActiveOrgID})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err == nil && cur == m.ID {
		return messageAnswer(w, r, a, q, m.ID)
	}
	meta := auditMeta(ch, m)
	meta["question"] = question
	if err == nil {
		if err := q.RemoveChatAnswerOfQuestion(ctx, dbq.RemoveChatAnswerOfQuestionParams{QuestionID: question, OrgID: a.ActiveOrgID}); err != nil {
			return err
		}
		meta["replaced"] = cur
	}
	if err := q.AddChatAnswer(ctx, dbq.AddChatAnswerParams{QuestionID: question, MessageID: m.ID, OrgID: a.ActiveOrgID, ClassID: *ch.ClassID,
		ChannelID: ch.ID, MarkedBy: &a.AccountID}); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, a.ActiveOrgID, "chat.answer_marked", "chat_message", m.ID, meta); err != nil {
		return err
	}
	if meta["replaced"] != nil {
		if err := emit(ctx, q, ch, EventAnswered, map[string]any{"channel": ch.ID, "id": cur, "question_id": question, "answered": false}); err != nil {
			return err
		}
	}
	if err := emit(ctx, q, ch, EventAnswered, map[string]any{"channel": ch.ID, "id": m.ID, "question_id": question, "answered": true}); err != nil {
		return err
	}
	return messageAnswer(w, r, a, q, m.ID)
}

// unmarkAnswer answers DELETE /app/chat/messages/{id}/answer: 204. Allowed
// while the channel is off, not on a read-only class; unmarking what is not
// an answer changes nothing. Audited chat.answer_unmarked, told.
func (s *Service) unmarkAnswer(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	ch, m, err := s.lockMessage(ctx, q, a, id)
	if err != nil {
		return err
	}
	if ch.Kind == KindProject {
		return httpx.Conflict("not_class_channel", "reactions are not supported on project chat")
	}
	if err := ownerWrite(ch, false); err != nil {
		return err
	}
	question, err := q.RemoveChatAnswer(ctx, dbq.RemoveChatAnswerParams{MessageID: m.ID, OrgID: a.ActiveOrgID})
	if err == nil {
		meta := auditMeta(ch, m)
		meta["question"] = question
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "chat.answer_unmarked", "chat_message", m.ID, meta); err != nil {
			return err
		}
		if err := emit(ctx, q, ch, EventAnswered, map[string]any{"channel": ch.ID, "id": m.ID, "question_id": question, "answered": false}); err != nil {
			return err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
