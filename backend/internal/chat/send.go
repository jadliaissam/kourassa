package chat

// Sending (M8-T01a): POST /app/chat/channels/{id}/messages and the socket
// message chat.send run the same function, send. One transaction checks
// the caller's access, the class's read-only state and the switch, stores
// the message and emits chat.message on the channel's topics (emit). (sender_id,
// client_id) is the natural idempotency key: a resend returns the stored
// message and emits nothing (the hub's dedupe is off for chat.send).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// MaxBody bounds a message (characters, after trimming; the table
	// checks the same).
	MaxBody = 2000
	// SendMessage is the socket message type.
	SendMessage = "chat.send"
	// bodyLimit is a send's JSON body cap: 2,000 characters, escaped.
	bodyLimit = 1 << 15
)

// clientIDs are the browser's ids for a message (a UUID, in practice).
var clientIDs = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Input is a send: REST takes the channel from the path.
type Input struct {
	ClientID string `json:"client_id"`
	Body     string `json:"body"`
	// FileID is an attachment (M8-T03a): the sender's own uploaded
	// chat_attachment in the active org, never sent before. With one, the
	// body may be empty.
	FileID *uuid.UUID `json:"file_id"`
	// ReplyTo is the message this one answers (UX3-T01s): a live message
	// of the same channel (400 invalid_reply otherwise).
	ReplyTo *string `json:"reply_to"`
}

// attachment is a send's file, checked before its transaction: the file,
// or the refusal to answer when the send is not a resend.
type attachment struct {
	file *dbq.File
	err  error
}

func errInvalidReply() error {
	return httpx.BadRequest("invalid_reply", "reply_to must be a message of this channel that is not deleted")
}

func errInvalidFile() error {
	return httpx.BadRequest("invalid_file", "file_id is not a chat attachment of yours that can be sent")
}

// blank says whether b is only white space (a message with a file may
// have no text).
func blank(b string) bool {
	return utf8.ValidString(b) && strings.TrimSpace(b) == ""
}

// Body normalizes and checks a message's text: CRLF and CR become LF, the
// ends are trimmed, 1 to 2,000 characters remain, valid UTF-8, no control
// character but newline and tab, and no bidi embedding, override or
// isolate (U+202A–U+202E, U+2066–U+2069: they can disguise a message;
// the marks LRM and RLM, ZWJ and ZWNJ stay) (400 invalid_body).
func Body(b string) (string, error) {
	bad := httpx.BadRequest("invalid_body", "a message of 1 to 2,000 characters is required")
	if !utf8.ValidString(b) {
		return "", bad
	}
	b = strings.ReplaceAll(b, "\r\n", "\n")
	b = strings.ReplaceAll(b, "\r", "\n")
	b = strings.TrimSpace(b)
	if b == "" || utf8.RuneCountInString(b) > MaxBody || strings.ContainsFunc(b, refused) {
		return "", bad
	}
	return b, nil
}

func refused(r rune) bool {
	switch {
	case r == '\n', r == '\t':
		return false
	case unicode.IsControl(r):
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// errRateLimited is the send limit's refusal; the message carries the
// seconds to wait (an ack has no header).
func errRateLimited(wait time.Duration) *httpx.Error {
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: strconv.Itoa(int(math.Ceil(wait.Seconds())))}
}

// nextID is a new message id above the channel's last one: a UUIDv7, or,
// when the clock gave one at or below last (same millisecond, a clock
// step back), last plus one in its random bits (the version and variant
// bits kept). The channel is locked, so ids grow in commit order.
// (Carrying out of the 62 random bits would take about 2^61 messages in
// one millisecond.)
func nextID(last *uuid.UUID) uuid.UUID {
	id := db.NewID()
	if last == nil || bytes.Compare(id[:], last[:]) > 0 {
		return id
	}
	id = *last
	for i := 15; i >= 8; i-- {
		if i == 8 {
			id[8] = id[8]&0xc0 | (id[8]+1)&0x3f
			break
		}
		id[i]++
		if id[i] != 0 {
			break
		}
	}
	return id
}

// writeTarget loads channel id for a write by a, its class shared then the
// channel locked (ShareChatClass, ChatWriteTarget):
// the access of ChatChannel, else 404. The switch and read-only checks are
// the caller's.
func (s *Service) writeTarget(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatWriteTargetRow, error) {
	if err := q.ShareChatClass(ctx, dbq.ShareChatClassParams{ID: id, OrgID: a.ActiveOrgID}); err != nil {
		return dbq.ChatWriteTargetRow{}, err
	}
	if err := q.ShareChatProject(ctx, dbq.ShareChatProjectParams{ID: id, OrgID: a.ActiveOrgID}); err != nil {
		return dbq.ChatWriteTargetRow{}, err
	}
	ch, err := q.ChatWriteTarget(ctx, dbq.ChatWriteTargetParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: s.now()})
	if err != nil {
		return ch, noRows(err)
	}
	return ch, nil
}

// SendToChannel stores in as a message of channelID from a, returning the
// stored message, whether it is newly created (false on client_id resend),
// and any rate-limit retry wait duration.
func (s *Service) SendToChannel(ctx context.Context, a auth.Actor, channelID uuid.UUID, in Input) (Message, bool, time.Duration, error) {
	return s.send(ctx, a, channelID, in)
}

// send stores in as a message of channel id from a: (the message, whether
// it is new, the wait when the send limit refused it). A resend of a stored
// client_id returns that message (new false), emits nothing and does not
// count against the limit; the same client_id in another channel is 409
// client_id_reused.
func (s *Service) send(ctx context.Context, a auth.Actor, id uuid.UUID, in Input) (Message, bool, time.Duration, error) {
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return Message{}, false, 0, err
	}
	if !clientIDs.MatchString(in.ClientID) {
		return Message{}, false, 0, httpx.BadRequest("invalid_client_id", "client_id is 1 to 64 letters, digits, - or _")
	}
	body, err := Body(in.Body)
	if err != nil && in.FileID != nil && blank(in.Body) {
		body, err = "", nil
	}
	if err != nil {
		return Message{}, false, 0, err
	}
	var reply *uuid.UUID
	if in.ReplyTo != nil {
		u, err := uuid.Parse(*in.ReplyTo)
		if err != nil {
			return Message{}, false, 0, errInvalidReply()
		}
		reply = &u
	}
	var att attachment
	if in.FileID != nil {
		if att, err = s.attachment(ctx, a, *in.FileID); err != nil {
			return Message{}, false, 0, err
		}
	}
	var (
		out   Message
		fresh bool
		wait  time.Duration
	)
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		var err error
		out, fresh, wait, err = s.store(ctx, dbq.New(tx), a, id, in.ClientID, body, att, reply)
		return err
	})
	return out, fresh, wait, err
}

// attachment checks file id before a send's transaction (the bucket is a
// network round trip): a's own chat_attachment in the active org, never
// sent (uploaded_at is set by the send that takes it, so a file is sent
// once, never again after its message is deleted), its object in the
// bucket with the signed size and type. A refusal (400
// invalid_file, 409 upload_missing or upload_mismatch) is kept in the
// result, answered only when the send is not a resend (a resend returns
// the stored message whatever it carries); a failure is returned.
func (s *Service) attachment(ctx context.Context, a auth.Actor, id uuid.UUID) (attachment, error) {
	if s.files == nil {
		return attachment{}, files.ErrNotConfigured
	}
	var f dbq.File
	err := db.InTx(ctx, s.pool, db.Scope{OrgID: a.ActiveOrgID, AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		f, err = dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: id, OrgID: &a.ActiveOrgID})
		return err
	})
	// uploaded_at: sent once already (TakeChatFile alone sets it).
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeChatAttachment || f.OwnerID != a.AccountID || f.UploadedAt != nil)) {
		return attachment{err: errInvalidFile()}, nil
	} else if err != nil {
		return attachment{}, err
	}
	if err := s.files.CheckUploaded(ctx, f); err != nil {
		var he *httpx.Error
		if errors.As(err, &he) {
			return attachment{err: err}, nil
		}
		return attachment{}, err
	}
	return attachment{file: &f}, nil
}

// store is send's transaction. Order: the channel locked and the class
// shared with the caller's access (so the switch, an archive, a removal or
// a mute cannot change between the checks and the insert), a resend, the
// file's refusal, the mute (M8-T04a, on a writable channel that is on), the
// send limit, read-only, the switch, the insert, the file's
// reference, the channel's last id, the sender's read mark (M8-T05a), and
// last the event on the channel's topics.
func (s *Service) store(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID, clientID, body string, att attachment, replyTo *uuid.UUID) (Message, bool, time.Duration, error) {
	ch, err := s.writeTarget(ctx, q, a, id)
	if err != nil {
		return Message{}, false, 0, err
	}
	// A resend: before the limit, the switch and the read-only checks, so a
	// message stored just before they changed is still acknowledged.
	if m, ok, err := s.resent(ctx, q, a, ch.ID, clientID); ok || err != nil {
		return m, false, 0, err
	}
	// The file's refusal: before the limit, like a validation error.
	if att.err != nil {
		return Message{}, false, 0, att.err
	}
	// The reply's parent: a live message of this channel, a validation error
	// like the file's (before the limit).
	var parent *dbq.ChatReplyTargetRow
	if replyTo != nil {
		p, err := q.ChatReplyTarget(ctx, dbq.ChatReplyTargetParams{ID: *replyTo, ChannelID: ch.ID, OrgID: a.ActiveOrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return Message{}, false, 0, errInvalidReply()
		} else if err != nil {
			return Message{}, false, 0, err
		}
		parent = &p
	}
	var fileID *uuid.UUID
	if att.file != nil {
		fileID = &att.file.ID
	}
	// Muted in the class channel (M8-T04a; a DM never is): before the
	// limit, so refused class sends never use up her DM's budget. Only on a
	// writable channel that is on; otherwise those refusals answer below.
	if ch.Muted && ch.Enabled && readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus) == "" {
		return Message{}, false, 0, ErrMuted()
	}
	key := a.AccountID.String()
	if ok, wait := s.sends.Allow(key); !ok {
		return Message{}, false, max(wait, time.Second), nil
	}
	if reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); reason != "" {
		if ch.Kind == KindProject {
			switch reason {
			case "class_archived":
				return Message{}, false, 0, httpx.Conflict("project_archived", "this project is archived")
			case "org_archived":
				return Message{}, false, 0, httpx.Conflict("org_archived", "this organization is archived")
			case "owner_inactive":
				return Message{}, false, 0, httpx.Conflict("supervisor_inactive", "this project's supervisor is inactive")
			}
		}
		return Message{}, false, 0, classes.ErrReadOnly(reason)
	}
	if !ch.Enabled {
		return Message{}, false, 0, errDisabled()
	}
	mid := nextID(ch.LastMessageID)
	at, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: mid, OrgID: a.ActiveOrgID, ClassID: ch.ClassID, ChannelID: ch.ID,
		SenderID: &a.AccountID, ClientID: clientID, Body: body, FileID: fileID, ReplyToID: replyTo})
	if pe := (*pgconn.PgError)(nil); errors.As(err, &pe) &&
		(pe.ConstraintName == "chat_messages_file_key" || pe.ConstraintName == "chat_messages_file_id_fkey") {
		// A concurrent send took the file first, or the unreferenced-file
		// sweep removed it since the check.
		s.sends.Release(key)
		return Message{}, false, 0, errInvalidFile()
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent send of the same client_id into another channel won
		// (one into this channel waited for the lock and was a resend).
		s.sends.Release(key)
		m, ok, err := s.resent(ctx, q, a, ch.ID, clientID)
		if err == nil && !ok {
			err = errReused()
		}
		return m, false, 0, err
	} else if err != nil {
		return Message{}, false, 0, err
	}
	var file *File
	if fileID != nil {
		f, err := q.TakeChatFile(ctx, dbq.TakeChatFileParams{ID: *fileID, OrgID: &a.ActiveOrgID, OwnerID: a.AccountID})
		if errors.Is(err, pgx.ErrNoRows) {
			s.sends.Release(key)
			return Message{}, false, 0, errInvalidFile()
		} else if err != nil {
			return Message{}, false, 0, err
		}
		file = &File{f.ID, f.Name, f.Mime, f.Size}
	}
	if err := q.SetChatChannelLast(ctx, dbq.SetChatChannelLastParams{LastID: &mid, ID: ch.ID, OrgID: a.ActiveOrgID}); err != nil {
		return Message{}, false, 0, err
	}
	// The sender has read up to her own message (M8-T05a): her mark moves
	// to it (never back), so the unread counts never scan her own
	// messages. Not told: her own messages are never unread.
	if _, err := q.AdvanceChatRead(ctx, dbq.AdvanceChatReadParams{ChannelID: ch.ID, AccountID: a.AccountID, OrgID: a.ActiveOrgID,
		ClassID: ch.ClassID, LastReadID: mid}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Message{}, false, 0, err
	}
	// Last: the event.
	if err := emit(ctx, q, ch, EventMessage, map[string]uuid.UUID{"channel": ch.ID, "id": mid}); err != nil {
		return Message{}, false, 0, err
	}
	out := Message{ID: mid, ChannelID: ch.ID, Sender: &Sender{a.AccountID, ch.MyName, ch.MyKind}, Mine: true, Body: body, File: file, CreatedAt: at, Reactions: []Reaction{}}
	if parent != nil {
		out.ReplyTo = &ReplyTo{ID: parent.ID, Author: names.Shown(parent.SenderName), Excerpt: excerptOf(parent.Excerpt, parent.FileName)}
	}
	return out, true, 0, nil
}

// ErrMuted is a muted student's refusal in the class channel (M8-T04a).
func ErrMuted() error { return httpx.Forbidden("chat_muted") }

func errReused() error {
	return httpx.Conflict("client_id_reused", "this client_id was used for another message")
}

// resent finds a's message with clientID: ok when it is in channel; another
// channel's is 409 client_id_reused (its content is never returned).
func (s *Service) resent(ctx context.Context, q *dbq.Queries, a auth.Actor, channel uuid.UUID, clientID string) (Message, bool, error) {
	prev, err := q.ChatMessageByClientID(ctx, dbq.ChatMessageByClientIDParams{SenderID: &a.AccountID, ClientID: clientID, OrgID: a.ActiveOrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, false, nil
	} else if err != nil {
		return Message{}, false, err
	}
	if prev.ChannelID != channel {
		return Message{}, false, errReused()
	}
	x, err := q.GetChatMessage(ctx, dbq.GetChatMessageParams{ID: prev.ID, OrgID: a.ActiveOrgID})
	if err != nil {
		return Message{}, false, err
	}
	m := []Message{message(a, x)}
	if err := attachReactions(ctx, q, a, m); err != nil {
		return Message{}, false, err
	}
	return m[0], true, nil
}

// post answers POST /app/chat/channels/{id}/messages {client_id, body,
// file_id?}: 201 {message}, or 200 {message} for a resend. 429
// rate_limited with Retry-After past the send limit.
func (s *Service) post(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	var in Input
	if err := httpx.DecodeJSONLimit(w, r, &in, bodyLimit); err != nil {
		return err
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	m, fresh, wait, err := s.send(r.Context(), a, id, in)
	return SendHTTPStatus(w, m, fresh, wait, err)
}

// SendHTTPStatus writes the standard HTTP response for a channel send result
// (201 on fresh, 200 on resend, 429 with Retry-After on rate limit).
func SendHTTPStatus(w http.ResponseWriter, m Message, fresh bool, wait time.Duration, err error) error {
	if wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		return httpx.TooManyRequests()
	}
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	status := http.StatusOK
	if fresh {
		status = http.StatusCreated
	}
	return httpx.JSON(w, status, map[string]Message{"message": m})
}

// Socket registers chat.send {channel_id, client_id, body, file_id?}: ack
// {message} (no dedupe: client_id is the natural key), and chat.typing
// {channel_id} (M8-T05a, unread.go); the hub also serves presence.
func (s *Service) Socket(h *realtime.Hub) {
	s.hub = h
	h.Register(SendMessage, realtime.Handler{Access: authz.Academic, Write: true, Run: s.socketSend})
	// Typing (M8-T05a, unread.go): a write for the guard, so an
	// impersonation is refused like a send.
	h.Register(TypingMessage, realtime.Handler{Access: authz.Academic, Write: true, Run: s.socketTyping})
}

func (s *Service) socketSend(ctx context.Context, a auth.Actor, data json.RawMessage) (any, error) {
	var in struct {
		ChannelID uuid.UUID `json:"channel_id"`
		Input
	}
	if err := json.Unmarshal(data, &in); err != nil || in.ChannelID == uuid.Nil {
		return nil, httpx.BadRequest("invalid_message", "channel_id, client_id and body are required")
	}
	m, _, wait, err := s.send(ctx, a, in.ChannelID, in.Input)
	if wait > 0 {
		return nil, errRateLimited(wait)
	}
	if err != nil {
		return nil, err
	}
	return map[string]Message{"message": m}, nil
}
