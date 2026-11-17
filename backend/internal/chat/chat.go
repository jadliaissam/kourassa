// Package chat serves a class's chat (M8-T01a): the owner's switch, the
// class channel's messages for the owner and the class's active students,
// sending over REST or the socket (one service function, send.go), and a
// sender's delete of their own message (a tombstone). Delivery is the
// stored events chat.message and chat.deleted on the class's topic, ids
// only; clients read the messages over REST. Spec: docs/specs/chat.md.
package chat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// PageSize is a page's default and maximum.
	PageSize = 50
	// KindClass is the class channel's kind (KindDM comes with M8-T02).
	KindClass = "class"
	// SendWindow is the send limit's window (Config.SendRate per window).
	SendWindow = 10 * time.Second
	// DefaultSendRate is the send limit without a configuration.
	DefaultSendRate = 20
)

// The stored events on the class's topic. Payloads hold ids only; the
// client reads the channel again (?after= its last id).
const (
	EventMessage  = "chat.message"  // {channel, id}
	EventDeleted  = "chat.deleted"  // {channel, id}
	EventSettings = "chat.settings" // {class}: the switch changed
)

// Config tunes the service.
type Config struct {
	// SendRate is the messages an account may send per SendWindow, socket
	// and REST together (CHAT_SEND_RATE).
	SendRate int
}

// Service serves the chat routes and the chat.send socket message on the
// request pool.
type Service struct {
	pool  *pgxpool.Pool
	now   func() time.Time
	sends *auth.Limiter
}

// New returns a Service.
func New(pool *pgxpool.Pool, cfg Config) *Service {
	if cfg.SendRate <= 0 {
		cfg.SendRate = DefaultSendRate
	}
	// In process: the API runs as one instance (docs/specs/chat.md).
	return &Service{pool: pool, now: time.Now, sends: auth.NewLimiter(cfg.SendRate, SendWindow)}
}

// Routes registers the chat routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("PUT /app/classes/{id}/chat-settings", authz.Professor, s.run(authz.Update, s.setSettings))
	reg.Handle("GET /app/classes/{id}/chat", authz.Academic, s.run(authz.Read, s.channels))
	reg.Handle("GET /app/chat/channels/{id}/messages", authz.Academic, s.run(authz.Read, s.messages))
	reg.Handle("POST /app/chat/channels/{id}/messages", authz.Academic, s.post)
	reg.Handle("DELETE /app/chat/messages/{id}", authz.Academic, s.run(authz.Delete, s.delete))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error

// run checks that the actor works in an active org (the platform admin is
// refused, a write under impersonation too), then runs h in its scope,
// read-only for reads.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		w.Header().Set("Cache-Control", "no-store")
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func noRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	}
	return err
}

func errDisabled() error { return httpx.Forbidden("chat_disabled") }

// readOnly is why the class refuses messages, or "".
func readOnly(classArchived, orgArchived *time.Time, ownerStatus string) string {
	return classes.ReadOnlyReason(dbq.Class{ArchivedAt: classArchived}, dbq.Org{ArchivedAt: orgArchived}, ownerStatus)
}

// emit writes a chat event, last in the transaction, on the topics of a
// channel of that kind: a class channel's on its class's topic. A DM's go
// to its two participants' user: topics (M8-T02), never the class's: until
// then a DM event is an error.
func emit(ctx context.Context, q *dbq.Queries, kind string, class uuid.UUID, typ string, payload any) error {
	if kind != KindClass {
		return fmt.Errorf("chat: no topic for a %q channel's %s", kind, typ)
	}
	return realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, typ, payload)
}

// emitSettings tells the class's topic that its switch changed.
func emitSettings(ctx context.Context, q *dbq.Queries, class uuid.UUID) error {
	return realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, EventSettings, map[string]uuid.UUID{"class": class})
}

// Channel is a channel as its list shows it.
type Channel struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	// Enabled: the class's switch for a class channel.
	Enabled bool `json:"enabled"`
	// CanSend: the caller may post now (on, not read-only, not an
	// impersonation).
	CanSend bool `json:"can_send"`
}

// Chat is a class's chat as the caller sees it.
type Chat struct {
	ClassEnabled bool `json:"class_enabled"`
	// ReadOnly is why the class refuses messages ("" when it does not):
	// class_archived, org_archived, owner_inactive.
	ReadOnly string    `json:"read_only"`
	Channels []Channel `json:"channels"`
}

func chatOf(a auth.Actor, x dbq.ChatClassRow) Chat {
	out := Chat{ClassEnabled: x.ChatClassEnabled, ReadOnly: readOnly(x.ClassArchivedAt, x.OrgArchivedAt, x.OwnerStatus), Channels: []Channel{}}
	// The owner sees the class channel on or off (its history stays); a
	// student only when it is on.
	if x.ChannelID != nil && (x.IsOwner || x.ChatClassEnabled) {
		out.Channels = append(out.Channels, Channel{ID: *x.ChannelID, Kind: KindClass, Enabled: x.ChatClassEnabled,
			CanSend: x.ChatClassEnabled && out.ReadOnly == "" && !a.Impersonating()})
	}
	return out
}

func chatClass(r *http.Request, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatClassRow, error) {
	x, err := q.ChatClass(r.Context(), dbq.ChatClassParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	return x, noRows(err)
}

// channels answers GET /app/classes/{id}/chat: {chat}. The owner and the
// class's active students only (404 otherwise); a student's list is empty
// while the switch is off.
func (s *Service) channels(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := chatClass(r, q, a, id)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Chat{"chat": chatOf(a, x)})
}

// setSettings answers PUT /app/classes/{id}/chat-settings {class_enabled}:
// {chat}. The owner only (another's class 404), refused on a read-only class
// (409 class_read_only) and under impersonation (403). Turning it on makes
// the class channel the first time. A change is audited
// class.chat_settings_changed and told on the class's topic
// (chat.settings); a save that changes nothing writes nothing.
func (s *Service) setSettings(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		ClassEnabled *bool `json:"class_enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.ClassEnabled == nil {
		return httpx.BadRequest("invalid_settings", "class_enabled (true or false) is required")
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	on := *in.ClassEnabled
	if on {
		if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID}); err != nil {
			return err
		}
	}
	changed := on != c.ChatClassEnabled
	if changed {
		if err := q.SetClassChat(ctx, dbq.SetClassChatParams{Enabled: on, ID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.chat_settings_changed", "class", c.ID, map[string]any{"class_enabled": on}); err != nil {
			return err
		}
	}
	x, err := chatClass(r, q, a, c.ID)
	if err != nil {
		return err
	}
	if changed {
		// Last: the students' open pages show or hide the channel.
		if err := emitSettings(r.Context(), q, c.ID); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Chat{"chat": chatOf(a, x)})
}

// access loads channel id for the caller: the class's owner or an active
// student (404 otherwise, and for a DM channel until M8-T02). A student is
// refused a channel whose switch is off (403 chat_disabled); the owner
// keeps reading it.
func access(r *http.Request, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatChannelRow, error) {
	ch, err := q.ChatChannel(r.Context(), dbq.ChatChannelParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return ch, noRows(err)
	}
	if ch.Kind != KindClass {
		return ch, httpx.NotFound("not_found")
	}
	if !ch.IsOwner && !ch.ChatClassEnabled {
		return ch, errDisabled()
	}
	return ch, nil
}

// Sender is who wrote a message.
type Sender struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Role: professor or student.
	Role string `json:"role"`
}

// Deleted is a tombstone's facts.
type Deleted struct {
	At time.Time `json:"at"`
	// By: author (the sender deleted it), professor (M8-T04), account (the
	// sender's account was deleted: "compte supprimé"), or "" when the
	// professor's account that deleted it is gone.
	By string `json:"by"`
}

// Message is a message as a channel shows it. A deleted one has no body.
type Message struct {
	ID        uuid.UUID `json:"id"`
	ChannelID uuid.UUID `json:"channel_id"`
	// Sender is null when the sender's account was deleted.
	Sender    *Sender   `json:"sender"`
	Mine      bool      `json:"mine"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	Deleted   *Deleted  `json:"deleted"`
}

func message(a auth.Actor, x dbq.GetChatMessageRow) Message {
	m := Message{ID: x.ID, ChannelID: x.ChannelID, Body: x.Body, CreatedAt: x.CreatedAt}
	if x.SenderID != nil && x.SenderName != nil && x.SenderKind != nil {
		m.Sender = &Sender{*x.SenderID, *x.SenderName, *x.SenderKind}
		m.Mine = *x.SenderID == a.AccountID
	}
	if x.DeletedAt != nil {
		m.Body = ""
		d := &Deleted{At: *x.DeletedAt}
		switch {
		case m.Sender == nil:
			d.By = "account"
		case x.DeletedBy == nil:
		case *x.DeletedBy == *x.SenderID:
			d.By = "author"
		default:
			d.By = "professor"
		}
		m.Deleted = d
	}
	return m
}

// messages answers GET /app/chat/channels/{id}/messages?before=|after=&limit=:
// {messages, more}. Keyset on the message id: before (or neither: the
// newest) returns the page newest first; after returns the page oldest
// first. more says whether the page was cut at limit (1 to 50, default 50).
func (s *Service) messages(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ch, err := access(r, q, a, id)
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
	cursor := func(name string) (*uuid.UUID, error) {
		v := qs.Get(name)
		if v == "" {
			return nil, nil
		}
		u, err := uuid.Parse(v)
		if err != nil {
			return nil, httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		return &u, nil
	}
	before, err := cursor("before")
	if err != nil {
		return err
	}
	after, err := cursor("after")
	if err != nil {
		return err
	}
	if before != nil && after != nil {
		return httpx.BadRequest("bad_cursor", "before or after, not both")
	}
	ctx := r.Context()
	var rows []dbq.GetChatMessageRow
	if after != nil {
		xs, err := q.ChatMessagesAfter(ctx, dbq.ChatMessagesAfterParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID, After: *after, Lim: int32(lim + 1)})
		if err != nil {
			return err
		}
		for _, x := range xs {
			rows = append(rows, dbq.GetChatMessageRow(x))
		}
	} else {
		xs, err := q.ChatMessagesBefore(ctx, dbq.ChatMessagesBeforeParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID, Before: before, Lim: int32(lim + 1)})
		if err != nil {
			return err
		}
		for _, x := range xs {
			rows = append(rows, dbq.GetChatMessageRow(x))
		}
	}
	more := len(rows) > lim
	if more {
		rows = rows[:lim]
	}
	out := make([]Message, 0, len(rows))
	for _, x := range rows {
		out = append(out, message(a, x))
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"messages": out, "more": more})
}

// delete answers DELETE /app/chat/messages/{id}: 204. The sender deletes
// their own message (another's: 403 not_author until M8-T04 lets the
// owner moderate): the body goes, a tombstone stays, chat.deleted is told.
// The channel's rules apply (404 without access, 403 chat_disabled for a
// student while off, 409 class_read_only), checked before the message is
// locked, under the channel's lock and the class's share (ChatWriteTarget).
// Deleting a deleted message changes nothing (204).
func (s *Service) delete(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	chID, err := q.ChatMessageChannel(ctx, dbq.ChatMessageChannelParams{ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	ch, err := writeTarget(ctx, q, a, chID)
	if err != nil {
		return err
	}
	if !ch.IsOwner && !ch.ChatClassEnabled {
		return errDisabled()
	}
	m, err := q.LockChatMessage(ctx, dbq.LockChatMessageParams{ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	if m.SenderID == nil || *m.SenderID != a.AccountID {
		return httpx.Forbidden("not_author")
	}
	if reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); reason != "" {
		return classes.ErrReadOnly(reason)
	}
	if m.DeletedAt == nil {
		if err := q.TombstoneChatMessage(ctx, dbq.TombstoneChatMessageParams{ID: m.ID, OrgID: a.ActiveOrgID, Now: s.now(), By: a.AccountID}); err != nil {
			return err
		}
		if err := emit(ctx, q, ch.Kind, ch.ClassID, EventDeleted, map[string]uuid.UUID{"channel": ch.ID, "id": m.ID}); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
