// Package chat serves a class's chat (M8-T01a): the owner's switches, the
// class channel's messages for the owner and the class's active students,
// the DMs between the owner and each active student (M8-T02a, dm.go),
// sending over REST or the socket (one service function, send.go), and a
// sender's delete of their own message (a tombstone). Delivery is the
// stored events chat.message and chat.deleted, ids only, on the class's
// topic for the class channel and on the two participants' user: topics
// for a DM; clients read the messages over REST. Spec: docs/specs/chat.md.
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
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// PageSize is a page's default and maximum.
	PageSize = 50
	// KindClass is the class channel's kind.
	KindClass = "class"
	// KindDM is a DM channel's kind (M8-T02a): one student member and the
	// class's owner.
	KindDM = "dm"
	// KindProject is a project channel's kind (M12-T06a): the project's
	// supervisor and linked students.
	KindProject = "project"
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
	EventSettings = "chat.settings" // {class}: a switch changed
	// EventMute is told on the member's own user: topic when the owner
	// mutes or unmutes them (M8-T04a): {class}; the student reads the
	// class's chat again (muted, can_send).
	EventMute = "chat.mute"
	// EventRead is told on the reader's own user: topic when her read mark
	// moves (M8-T05a): {channel, last_read_id}; her other tabs clear the
	// channel's badge.
	EventRead = "chat.read"
	// The reactions, pins and answers (UX3-T01s, extras.go); payloads in
	// docs/specs/chat.md. Stored, on the channel's topics like chat.message.
	EventReaction = "chat.message_reaction" // {channel, id, emoji, count}: never who
	// EventReactionMine is told on the reactor's own user: topic: {channel, id, emoji, active}.
	EventReactionMine = "chat.reaction_mine"
	EventPinned       = "chat.message_pinned"   // {channel, id, pinned}
	EventAnswered     = "chat.message_answered" // {channel, id, question_id, answered}
	// EventTyping is published (never stored) to the channel's audience
	// (M8-T05a): {channel, account_id, name}.
	EventTyping = "chat.typing"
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
	// reacts limits reactions (UX3-T01s): twice the send rate, per account.
	reacts *auth.Limiter
	// bulks limits the students list's bulk messages (UX4-T01s), per account.
	bulks *auth.Limiter
	// files checks an attachment in the bucket (M8-T03a); nil: a send
	// with a file is 503 files_not_configured.
	files *files.Service
	// hub publishes typing and answers presence (M8-T05a, set by Socket);
	// nil: no typing, nobody online.
	hub *realtime.Hub
}

// New returns a Service.
func New(pool *pgxpool.Pool, cfg Config) *Service {
	if cfg.SendRate <= 0 {
		cfg.SendRate = DefaultSendRate
	}
	// In process: the API runs as one instance (docs/specs/chat.md).
	return &Service{pool: pool, now: time.Now, sends: auth.NewLimiter(cfg.SendRate, SendWindow), reacts: auth.NewLimiter(2*cfg.SendRate, SendWindow),
		bulks: auth.NewLimiter(BulkMessageRate, BulkMessageWindow)}
}

// SetClock replaces the clock (tests): the end of a mute and the decisions'
// times are read with it.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// WithFiles lets messages carry attachments (M8-T03a): fs checks a sent
// file in the bucket.
func (s *Service) WithFiles(fs *files.Service) *Service {
	s.files = fs
	return s
}

// Routes registers the chat routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("PUT /app/classes/{id}/chat-settings", authz.Professor, s.run(authz.Update, s.setSettings))
	reg.Handle("GET /app/classes/{id}/chat", authz.Academic, s.run(authz.Read, s.channels))
	reg.Handle("POST /app/classes/{id}/chat/dms", authz.Academic, s.run(authz.Create, s.openDM))
	reg.Handle("GET /app/classes/{id}/chat/dms", authz.Professor, s.run(authz.Read, s.listDMs))
	reg.Handle("GET /app/chat/channels/{id}/messages", authz.Academic, s.run(authz.Read, s.messages))
	reg.Handle("POST /app/chat/channels/{id}/messages", authz.Academic, s.post)
	reg.Handle("DELETE /app/chat/messages/{id}", authz.Academic, s.run(authz.Delete, s.delete))
	// Moderation (M8-T04a, moderation.go).
	reg.Handle("PUT /app/classes/{id}/members/{memberId}/chat-mute", authz.Professor, s.run(authz.Update, s.setMute))
	reg.Handle("POST /app/chat/messages/{id}/report", authz.Student, s.run(authz.Create, s.report))
	reg.Handle("GET /app/classes/{id}/chat/reports", authz.Professor, s.run(authz.Read, s.listReports))
	reg.Handle("PUT /app/classes/{id}/chat/reports/{reportId}/handled", authz.Professor, s.run(authz.Update, s.handleReport))
	// Moderation v2 (UX3-T04s, decisions.go).
	reg.Handle("GET /app/classes/{id}/chat/reports/{reportId}", authz.Professor, s.run(authz.Read, s.review))
	reg.Handle("POST /app/classes/{id}/chat/reports/{reportId}/decision", authz.Professor, s.run(authz.Update, s.decide))
	reg.Handle("GET /app/classes/{id}/chat/decisions", authz.Professor, s.run(authz.Read, s.recent))
	// Unread and presence (M8-T05a, unread.go).
	reg.Handle("PUT /app/chat/channels/{id}/read", authz.Academic, s.run(authz.Update, s.markRead))
	reg.Handle("GET /app/chat/unread", authz.Academic, s.run(authz.Read, s.unread))
	reg.Handle("GET /app/classes/{id}/chat/presence", authz.Academic, s.run(authz.Read, s.presence))
	// Reactions, pins, accepted answers (UX3-T01s, extras.go).
	reg.Handle("PUT /app/chat/messages/{id}/reaction", authz.Academic, s.run(authz.Create, s.react))
	reg.Handle("GET /app/chat/channels/{id}/pins", authz.Academic, s.run(authz.Read, s.pins))
	reg.Handle("PUT /app/chat/messages/{id}/pin", authz.Professor, s.run(authz.Update, s.pin))
	reg.Handle("DELETE /app/chat/messages/{id}/pin", authz.Professor, s.run(authz.Update, s.unpin))
	reg.Handle("PUT /app/chat/messages/{id}/answer", authz.Professor, s.run(authz.Update, s.markAnswer))
	reg.Handle("DELETE /app/chat/messages/{id}/answer", authz.Professor, s.run(authz.Update, s.unmarkAnswer))
	// Search, jump to a message, shared files (UX3-T03s, search.go).
	reg.Handle("GET /app/classes/{id}/chat/search", authz.Academic, s.run(authz.Read, s.search))
	reg.Handle("GET /app/chat/channels/{id}/around/{messageId}", authz.Academic, s.run(authz.Read, s.window))
	reg.Handle("GET /app/chat/channels/{id}/files", authz.Academic, s.run(authz.Read, s.sharedFiles))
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

// emit writes a chat event, last in the transaction, on the topics of the
// write's channel: a class channel's on its class's topic; a DM's on its
// two participants' user: topics (the class's owner and the member's
// account), never the class's, so a DM never shows to a classmate.
func emit(ctx context.Context, q *dbq.Queries, ch dbq.ChatWriteTargetRow, typ string, payload any) error {
	var topics []string
	switch {
	case ch.Kind == KindClass && ch.ClassID != nil:
		topics = []string{classes.ClassTopic(*ch.ClassID)}
	case ch.Kind == KindDM && ch.DmAccountID != nil:
		topics = []string{realtime.UserTopic(ch.OwnerID), realtime.UserTopic(*ch.DmAccountID)}
	case ch.Kind == KindProject && ch.ProjectID != nil:
		ids, err := q.ProjectChatTopicsFor(ctx, dbq.ProjectChatTopicsForParams{ProjectID: *ch.ProjectID, OrgID: ch.OrgID})
		if err != nil {
			return err
		}
		topics = make([]string, 0, len(ids))
		for _, id := range ids {
			topics = append(topics, realtime.UserTopic(id))
		}
	default:
		return fmt.Errorf("chat: no topic for a %q channel's %s", ch.Kind, typ)
	}
	return realtime.EmitEach(ctx, q, topics, typ, payload)
}

// emitSettings tells the class's topic that a switch changed.
func emitSettings(ctx context.Context, q *dbq.Queries, class uuid.UUID) error {
	return realtime.EmitEach(ctx, q, []string{classes.ClassTopic(class)}, EventSettings, map[string]uuid.UUID{"class": class})
}

// Channel is a channel as its list shows it.
type Channel struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	// Enabled: the class's switch of the channel's kind.
	Enabled bool `json:"enabled"`
	// MemberID: a DM's student member (absent for a class channel).
	MemberID *uuid.UUID `json:"member_id,omitempty"`
	// CanSend: the caller may post now (on, not read-only, not an
	// impersonation).
	CanSend bool `json:"can_send"`
	// Unread (M8-T05a): others' live messages above the caller's read
	// mark, counted up to MaxUnread.
	Unread int `json:"unread"`
}

// Chat is a class's chat as the caller sees it.
type Chat struct {
	ClassEnabled bool `json:"class_enabled"`
	// DMEnabled: the DM switch (M8-T02a). While on, a student may open
	// their DM with the professor (POST /app/classes/{id}/chat/dms).
	DMEnabled bool `json:"dm_enabled"`
	// ReadOnly is why the class refuses messages ("" when it does not):
	// class_archived, org_archived, owner_inactive.
	ReadOnly string `json:"read_only"`
	// Muted: the caller is muted in the class channel (M8-T04a): they
	// read it and cannot post there (its can_send is false); their DM is
	// unaffected. Always false for the owner.
	Muted bool `json:"muted"`
	// MutedUntil (UX3-T04s): when the mute ends; null while it has no end
	// or the caller is not muted. A mute is over once this time has passed
	// (the next read says muted false; no event is sent at the end).
	MutedUntil *time.Time `json:"muted_until"`
	Channels   []Channel  `json:"channels"`
	// Upload is what an attachment may be (M8-T03b): the values the
	// upload enforces (files.ChatAttachmentLimits, the class's org), so the
	// composer checks a file before sending it. null without the files
	// service.
	Upload *Upload `json:"upload"`
	// ReactionEmojis is the set a message may be reacted to with
	// (UX3-T01s), in display order.
	ReactionEmojis []string `json:"reaction_emojis"`
}

// Upload is a chat attachment's limits: at most MaxBytes, one of Types
// (lowercased extensions).
type Upload struct {
	MaxBytes int64    `json:"max_bytes"`
	Types    []string `json:"types"`
}

// upload reads the limits of an attachment in the caller's active org
// (the class's: chatClass reads the class there).
func (s *Service) upload(ctx context.Context, q *dbq.Queries, a auth.Actor) (*Upload, error) {
	if s.files == nil {
		return nil, nil
	}
	o, err := q.GetOrg(ctx, a.ActiveOrgID)
	if err != nil {
		return nil, err
	}
	l := s.files.ChatAttachmentLimits(o)
	types := l.Types
	if types == nil {
		types = []string{}
	}
	return &Upload{MaxBytes: l.MaxBytes, Types: types}, nil
}

// chatAnswer is chatOf with the upload limits.
func (s *Service) chatAnswer(ctx context.Context, q *dbq.Queries, a auth.Actor, x dbq.ChatClassRow) (Chat, error) {
	out := chatOf(a, x)
	u, err := s.upload(ctx, q, a)
	out.Upload = u
	return out, err
}

func chatOf(a auth.Actor, x dbq.ChatClassRow) Chat {
	out := Chat{ClassEnabled: x.ChatClassEnabled, DMEnabled: x.ChatDmEnabled, ReadOnly: readOnly(x.ClassArchivedAt, x.OrgArchivedAt, x.OwnerStatus),
		Muted: x.Muted && !x.IsOwner, Channels: []Channel{}, ReactionEmojis: ReactionEmojis}
	if t, ok := x.MutedUntil.(time.Time); ok && out.Muted {
		out.MutedUntil = &t
	}
	// The owner sees the class channel on or off (its history stays); a
	// student only when it is on.
	if x.ChannelID != nil && (x.IsOwner || x.ChatClassEnabled) {
		out.Channels = append(out.Channels, Channel{ID: *x.ChannelID, Kind: KindClass, Enabled: x.ChatClassEnabled,
			CanSend: x.ChatClassEnabled && out.ReadOnly == "" && !a.Impersonating() && !out.Muted, Unread: int(x.ClassUnread)})
	}
	// A student's own DM, once made, while the DM switch is on. The
	// owner's DMs are in their own list (GET .../chat/dms).
	if x.DmChannelID != nil && !x.IsOwner && x.ChatDmEnabled {
		out.Channels = append(out.Channels, Channel{ID: *x.DmChannelID, Kind: KindDM, Enabled: true, MemberID: x.MemberID,
			CanSend: out.ReadOnly == "" && !a.Impersonating(), Unread: int(x.DmUnread)})
	}
	return out
}

func (s *Service) chatClass(r *http.Request, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatClassRow, error) {
	x, err := q.ChatClass(r.Context(), dbq.ChatClassParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: s.now()})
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
	x, err := s.chatClass(r, q, a, id)
	if err != nil {
		return err
	}
	out, err := s.chatAnswer(r.Context(), q, a, x)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Chat{"chat": out})
}

// setSettings answers PUT /app/classes/{id}/chat-settings
// {class_enabled?, dm_enabled?}: {chat}. Each switch is optional (an absent
// one is kept) but one is required (400 invalid_settings). The owner only
// (another's class 404), refused on a read-only class (409
// class_read_only) and under impersonation (403). Turning the class switch
// on makes the class channel the first time (the DM switch makes nothing:
// a DM is made on first use). A change is audited
// class.chat_settings_changed with both switches and told on the class's
// topic (chat.settings); a save that changes nothing writes nothing.
func (s *Service) setSettings(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		ClassEnabled *bool `json:"class_enabled"`
		DMEnabled    *bool `json:"dm_enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.ClassEnabled == nil && in.DMEnabled == nil {
		return httpx.BadRequest("invalid_settings", "class_enabled or dm_enabled (true or false) is required")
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
	classOn, dmOn := c.ChatClassEnabled, c.ChatDmEnabled
	if in.ClassEnabled != nil {
		classOn = *in.ClassEnabled
	}
	if in.DMEnabled != nil {
		dmOn = *in.DMEnabled
	}
	if classOn {
		if err := q.EnsureClassChannel(ctx, dbq.EnsureClassChannelParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: &c.ID}); err != nil {
			return err
		}
	}
	changed := classOn != c.ChatClassEnabled || dmOn != c.ChatDmEnabled
	if changed {
		if err := q.SetClassChat(ctx, dbq.SetClassChatParams{ClassEnabled: classOn, DmEnabled: dmOn, ID: c.ID, OrgID: c.OrgID, OwnerID: a.AccountID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.chat_settings_changed", "class", c.ID, map[string]any{"class_enabled": classOn, "dm_enabled": dmOn}); err != nil {
			return err
		}
	}
	x, err := s.chatClass(r, q, a, c.ID)
	if err != nil {
		return err
	}
	if changed {
		// Last: the students' open pages show or hide the channels.
		if err := emitSettings(r.Context(), q, c.ID); err != nil {
			return err
		}
	}
	out, err := s.chatAnswer(r.Context(), q, a, x)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Chat{"chat": out})
}

// access loads channel id for the caller (404 otherwise): a class
// channel's owner or active student; a DM's class owner or its own member,
// while that member is active. A student is refused a channel whose
// switch is off (403 chat_disabled); the owner keeps reading it.
func (s *Service) access(r *http.Request, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatChannelRow, error) {
	return s.accessCtx(r.Context(), q, a, id)
}

func (s *Service) accessCtx(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.ChatChannelRow, error) {
	ch, err := q.ChatChannel(ctx, dbq.ChatChannelParams{ID: id, OrgID: a.ActiveOrgID, AccountID: a.AccountID, Now: s.now()})
	if err != nil {
		return ch, noRows(err)
	}
	if !ch.IsOwner && !ch.Enabled {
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
	// By: author (the sender deleted it), professor (the class's owner
	// deleted another's message, M8-T04a), account (the
	// sender's account was deleted: "compte supprimé"), or "" when the
	// professor's account that deleted it is gone.
	By string `json:"by"`
}

// File is a message's attachment (M8-T03a). Its bytes are read through
// GET /app/files/{id}.
type File struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Mime string    `json:"mime"`
	Size int64     `json:"size"`
}

// Message is a message as a channel shows it. A deleted one has no body
// and no file.
type Message struct {
	ID        uuid.UUID `json:"id"`
	ChannelID uuid.UUID `json:"channel_id"`
	// Sender is null when the sender's account was deleted.
	Sender *Sender `json:"sender"`
	Mine   bool    `json:"mine"`
	Body   string  `json:"body"`
	// File is the attachment, or null (M8-T03a).
	File      *File     `json:"file"`
	CreatedAt time.Time `json:"created_at"`
	Deleted   *Deleted  `json:"deleted"`
	// Reactions (UX3-T01s): per emoji, its count and whether the caller is
	// among them; never null, empty when none, none on a deleted message.
	Reactions []Reaction `json:"reactions"`
	// ReplyTo is the message this one answers, or null.
	ReplyTo *ReplyTo `json:"reply_to"`
	// Pinned: the owner pinned it in the class channel.
	Pinned bool `json:"pinned"`
	// Answer is set when the owner marked this message as the answer to
	// the question it replies to.
	Answer *Answer `json:"answer"`
	// AnswerID is the reply marked as the answer to this message, or null.
	AnswerID *uuid.UUID `json:"answer_id"`
}

func message(a auth.Actor, x dbq.GetChatMessageRow) Message {
	m := Message{ID: x.ID, ChannelID: x.ChannelID, Body: x.Body, CreatedAt: x.CreatedAt, Reactions: []Reaction{}}
	if x.SenderID != nil && x.SenderName != nil && x.SenderKind != nil {
		m.Sender = &Sender{*x.SenderID, *x.SenderName, *x.SenderKind}
		m.Mine = *x.SenderID == a.AccountID
	}
	if x.FileID != nil && x.FileName != nil && x.FileMime != nil && x.FileSize != nil {
		m.File = &File{*x.FileID, *x.FileName, *x.FileMime, *x.FileSize}
	}
	if x.DeletedAt != nil {
		m.Body = ""
		m.File = nil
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
		return m
	}
	m.Pinned = x.Pinned
	m.ReplyTo = replyOf(x)
	if x.AnswerOf != nil && x.AnswerAt != nil {
		m.Answer = &Answer{QuestionID: *x.AnswerOf, At: *x.AnswerAt}
	}
	m.AnswerID = x.AnswerID
	return m
}

// ParseMessagesQuery parses ?before=&after=&limit= for a channel's message list.
func ParseMessagesQuery(r *http.Request) (before, after *uuid.UUID, limit int, err error) {
	qs := r.URL.Query()
	limit = PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return nil, nil, 0, httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		limit = n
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
	before, err = cursor("before")
	if err != nil {
		return nil, nil, 0, err
	}
	after, err = cursor("after")
	if err != nil {
		return nil, nil, 0, err
	}
	if before != nil && after != nil {
		return nil, nil, 0, httpx.BadRequest("bad_cursor", "before or after, not both")
	}
	return before, after, limit, nil
}

// ListMessages returns one keyset-paginated page of messages for channelID
// along with whether more rows exist beyond limit.
func ListMessages(ctx context.Context, q *dbq.Queries, a auth.Actor, channelID uuid.UUID, before, after *uuid.UUID, limit int) ([]Message, bool, error) {
	var rows []dbq.GetChatMessageRow
	if after != nil {
		xs, err := q.ChatMessagesAfter(ctx, dbq.ChatMessagesAfterParams{ChannelID: channelID, OrgID: a.ActiveOrgID, After: *after, Lim: int32(limit + 1)})
		if err != nil {
			return nil, false, err
		}
		for _, x := range xs {
			rows = append(rows, dbq.GetChatMessageRow(x))
		}
	} else {
		xs, err := q.ChatMessagesBefore(ctx, dbq.ChatMessagesBeforeParams{ChannelID: channelID, OrgID: a.ActiveOrgID, Before: before, Lim: int32(limit + 1)})
		if err != nil {
			return nil, false, err
		}
		for _, x := range xs {
			rows = append(rows, dbq.GetChatMessageRow(x))
		}
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	out := make([]Message, 0, len(rows))
	for _, x := range rows {
		out = append(out, message(a, x))
	}
	if err := attachReactions(ctx, q, a, out); err != nil {
		return nil, false, err
	}
	return out, more, nil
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
	ch, err := s.access(r, q, a, id)
	if err != nil {
		return err
	}
	before, after, lim, err := ParseMessagesQuery(r)
	if err != nil {
		return err
	}
	out, more, err := ListMessages(r.Context(), q, a, ch.ID, before, after, lim)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"messages": out, "more": more})
}

// delete answers DELETE /app/chat/messages/{id}: 204. The sender deletes
// their own message, and the class's owner any message of the class's
// channels (M8-T04a: the class channel and every DM); anyone else 403
// not_author. The body and the file go, a tombstone stays (deleted_by says
// who), chat.deleted is told; the owner's deletion of another's message is
// audited chat.message_deleted (the class, the channel and the sender's
// class member id, never the account id nor the body). The channel's rules apply (404 without access, 403 chat_disabled
// for a student while off; the owner moderates while off, 409
// class_read_only), checked before the message is locked, under the
// channel's lock and the class's share (ChatWriteTarget). Deleting a
// deleted message changes nothing (204).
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
	ch, err := s.writeTarget(ctx, q, a, chID)
	if err != nil {
		return err
	}
	if !ch.IsOwner && !ch.Enabled {
		return errDisabled()
	}
	m, err := q.LockChatMessage(ctx, dbq.LockChatMessageParams{ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	own := m.SenderID != nil && *m.SenderID == a.AccountID
	if !own && !ch.IsOwner {
		return httpx.Forbidden("not_author")
	}
	if reason := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); reason != "" {
		return classes.ErrReadOnly(reason)
	}
	if m.DeletedAt == nil {
		if err := s.tombstone(ctx, q, a, ch, m, own); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// tombstone deletes live message m of channel ch as a (the sender, or the
// class's owner moderating, own false): the body and the file go, who and
// when stay, a moderation deletion is audited chat.message_deleted (the
// class, the channel and the sender's class member id, never the account
// id nor the body), and chat.deleted is told. The caller has the channel
// locked and checked the rights (delete, and a report's delete decision).
func (s *Service) tombstone(ctx context.Context, q *dbq.Queries, a auth.Actor, ch dbq.ChatWriteTargetRow, m dbq.LockChatMessageRow, own bool) error {
	if err := q.TombstoneChatMessage(ctx, dbq.TombstoneChatMessageParams{ID: m.ID, OrgID: a.ActiveOrgID, Now: s.now(), By: a.AccountID}); err != nil {
		return err
	}
	if !own {
		// The sender as the class member, never the account id: the
		// audit log outlives a student's deletion, and her member row
		// moves to the "former" account then (M8-T06a). A live message
		// of another than the owner is a member's (only members and the
		// owner write); a member id is always there.
		meta := map[string]any{"channel": ch.ID}
		if ch.ClassID != nil {
			meta["class"] = *ch.ClassID
		}
		if ch.ProjectID != nil {
			meta["project"] = *ch.ProjectID
		}
		if m.SenderMemberID != nil {
			meta["member"] = *m.SenderMemberID
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "chat.message_deleted", "chat_message", m.ID, meta); err != nil {
			return err
		}
	}
	return emit(ctx, q, ch, EventDeleted, map[string]uuid.UUID{"channel": ch.ID, "id": m.ID})
}
