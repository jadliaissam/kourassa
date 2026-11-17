package chat

// Sending (M8-T01a): POST /app/chat/channels/{id}/messages and the socket
// message chat.send run the same function, send. One transaction checks
// the caller's access, the class's read-only state and the switch, stores
// the message and emits chat.message on the class's topic. (sender_id,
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

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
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
}

// Body normalizes and checks a message's text: CRLF and CR become LF, the
// ends are trimmed, 1 to 2,000 characters remain, valid UTF-8 and no
// control character but newline and tab (400 invalid_body).
func Body(b string) (string, error) {
	bad := httpx.BadRequest("invalid_body", "a message of 1 to 2,000 characters is required")
	if !utf8.ValidString(b) {
		return "", bad
	}
	b = strings.ReplaceAll(b, "\r\n", "\n")
	b = strings.ReplaceAll(b, "\r", "\n")
	b = strings.TrimSpace(b)
	if b == "" || utf8.RuneCountInString(b) > MaxBody ||
		strings.ContainsFunc(b, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return "", bad
	}
	return b, nil
}

// errRateLimited is the send limit's refusal; the message carries the
// seconds to wait (an ack has no header).
func errRateLimited(wait time.Duration) *httpx.Error {
	return &httpx.Error{Status: http.StatusTooManyRequests, Code: "rate_limited", Message: strconv.Itoa(int(math.Ceil(wait.Seconds())))}
}

// nextID is a new message id above the channel's last one: a UUIDv7, or,
// when the clock gave one at or below last (same millisecond, a clock
// step back), last plus one in its random bits. The channel is locked, so
// ids grow in commit order. (Carrying out of the 62 random bits would take
// about 2^61 messages in one millisecond.)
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

// send stores in as a message of channel id from a: (the message, whether
// it is new, the wait when the send limit refused it). A resend of a stored
// client_id returns that message (new false) and emits nothing; the same
// client_id in another channel is 409 client_id_reused.
func (s *Service) send(ctx context.Context, a auth.Actor, id uuid.UUID, in Input) (Message, bool, time.Duration, error) {
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return Message{}, false, 0, err
	}
	if !clientIDs.MatchString(in.ClientID) {
		return Message{}, false, 0, httpx.BadRequest("invalid_client_id", "client_id is 1 to 64 letters, digits, - or _")
	}
	body, err := Body(in.Body)
	if err != nil {
		return Message{}, false, 0, err
	}
	// The attempt takes a slot up front, so parallel sends cannot all pass;
	// a resend that finds its message gives it back.
	key := a.AccountID.String()
	if ok, wait := s.sends.Allow(key); !ok {
		return Message{}, false, max(wait, time.Second), nil
	}
	var (
		out   Message
		fresh bool
	)
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		var err error
		out, fresh, err = s.store(ctx, dbq.New(tx), a, id, in.ClientID, body)
		return err
	})
	if err == nil && !fresh {
		s.sends.Release(key)
	}
	return out, fresh, 0, err
}

func (s *Service) store(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID, clientID, body string) (Message, bool, error) {
	ch, err := q.ChatChannel(ctx, dbq.ChatChannelParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return Message{}, false, noRows(err)
	}
	if ch.Kind != KindClass {
		return Message{}, false, httpx.NotFound("not_found")
	}
	// A resend: before the switch and read-only checks, so a message
	// stored just before they changed is still acknowledged.
	if m, ok, err := s.resent(ctx, q, a, ch.ID, clientID); ok || err != nil {
		return m, false, err
	}
	if reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); reason != "" {
		return Message{}, false, classes.ErrReadOnly(reason)
	}
	if !ch.ChatClassEnabled {
		return Message{}, false, errDisabled()
	}
	last, err := q.LockChatChannel(ctx, dbq.LockChatChannelParams{ID: ch.ID, OrgID: a.ActiveOrgID})
	if err != nil {
		return Message{}, false, noRows(err)
	}
	mid := nextID(last)
	_, err = q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: mid, OrgID: a.ActiveOrgID, ClassID: ch.ClassID, ChannelID: ch.ID,
		SenderID: a.AccountID, ClientID: clientID, Body: body})
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent send with the same client_id won.
		m, ok, err := s.resent(ctx, q, a, ch.ID, clientID)
		if err == nil && !ok {
			err = errReused()
		}
		return m, false, err
	} else if err != nil {
		return Message{}, false, err
	}
	if err := q.SetChatChannelLast(ctx, dbq.SetChatChannelLastParams{LastID: &mid, ID: ch.ID, OrgID: a.ActiveOrgID}); err != nil {
		return Message{}, false, err
	}
	x, err := q.GetChatMessage(ctx, dbq.GetChatMessageParams{ID: mid, OrgID: a.ActiveOrgID})
	if err != nil {
		return Message{}, false, err
	}
	// Last: the class's topic.
	if err := emit(ctx, q, ch.ClassID, EventMessage, map[string]uuid.UUID{"channel": ch.ID, "id": mid}); err != nil {
		return Message{}, false, err
	}
	return message(a, x), true, nil
}

func errReused() error {
	return httpx.Conflict("client_id_reused", "this client_id was used for another message")
}

// resent finds a's message with clientID: ok when it is in channel; another
// channel's is 409 client_id_reused (its content is never returned).
func (s *Service) resent(ctx context.Context, q *dbq.Queries, a auth.Actor, channel uuid.UUID, clientID string) (Message, bool, error) {
	prev, err := q.ChatMessageByClientID(ctx, dbq.ChatMessageByClientIDParams{SenderID: a.AccountID, ClientID: clientID, OrgID: a.ActiveOrgID})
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
	return message(a, x), true, nil
}

// post answers POST /app/chat/channels/{id}/messages {client_id, body}:
// 201 {message}, or 200 {message} for a resend. 429 rate_limited with
// Retry-After past the send limit.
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

// Socket registers chat.send {channel_id, client_id, body}: ack {message}.
// No dedupe: client_id is the natural key.
func (s *Service) Socket(h *realtime.Hub) {
	h.Register(SendMessage, realtime.Handler{Access: authz.Academic, Write: true, Run: s.socketSend})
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
