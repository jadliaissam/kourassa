package chat

// Moderation (M8-T04a, M8 decision 8): the class's owner mutes a student in
// the class channel, and reads and handles the reports students make on
// class-channel messages. The owner's deletion of any message is delete
// (chat.go). Nobody else moderates: a student is refused the professor's
// routes (403), another professor gets 404, an impersonation reads only,
// the platform admin has no chat. Spec: docs/specs/chat.md ("Moderation").

import (
	"errors"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// MaxReason bounds a report's reason (characters, after trimming; the
	// table checks the same).
	MaxReason = 300
	// NotifyReported is the bell notification to the class's owner when a
	// student reports a message: {class, class_title, channel, message,
	// report}, ids and the class's title only (never the message nor the
	// reason). No email (notify.Category has none for it).
	NotifyReported = "chat.reported"
)

func pathUUID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// Mute is a member's mute as the owner sees it.
type Mute struct {
	MemberID uuid.UUID `json:"member_id"`
	Muted    bool      `json:"muted"`
	// MutedAt: since when (null when not muted).
	MutedAt *time.Time `json:"muted_at"`
}

// setMute answers PUT /app/classes/{id}/members/{memberId}/chat-mute
// {muted}: 200 {mute}. The owner only (another's class 404), on an active
// member of the class whose account is not disabled (404 otherwise), not
// on a read-only class (409 class_read_only), not under impersonation
// (403). Under the class's lock (classes.Locked), which every send shares
// first, so a send in flight commits before the mute or sees it. A change
// is audited chat.member_muted or chat.member_unmuted and told to the
// member on their user: topic (chat.mute {class}); a save that changes
// nothing writes nothing (a second mute keeps the first time).
func (s *Service) setMute(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Muted *bool `json:"muted"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Muted == nil {
		return httpx.BadRequest("invalid_mute", "muted (true or false) is required")
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	mid, err := pathUUID(r, "memberId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	m, err := q.ChatMuteTarget(ctx, dbq.ChatMuteTargetParams{MemberID: mid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	at := m.ChatMutedAt
	if *in.Muted != (at != nil) {
		action := "chat.member_unmuted"
		at = nil
		if *in.Muted {
			// Postgres keeps microseconds: answer with what a reread returns.
			now := s.now().Truncate(time.Microsecond)
			at, action = &now, "chat.member_muted"
		}
		if err := q.SetChatMute(ctx, dbq.SetChatMuteParams{MutedAt: at, MemberID: m.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, map[string]any{"member": m.ID}); err != nil {
			return err
		}
		// Last: the member's open pages read the chat again. Their own
		// topic only: a classmate never learns of it.
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(m.AccountID)}, EventMute, map[string]uuid.UUID{"class": c.ID}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Mute{"mute": {MemberID: m.ID, Muted: at != nil, MutedAt: at}})
}

// Reason normalizes and checks a report's reason like a message's body
// (Body's rules), at most 300 characters; blank is none (nil). 400
// invalid_reason.
func Reason(in *string) (*string, error) {
	if in == nil || blank(*in) {
		return nil, nil
	}
	b, err := Body(*in)
	if err != nil || utf8.RuneCountInString(b) > MaxReason {
		return nil, httpx.BadRequest("invalid_reason", "a reason is at most 300 characters, without control characters")
	}
	return &b, nil
}

func errNotReportable() error {
	return httpx.BadRequest("not_reportable", "only another's message in the class channel can be reported")
}

// report answers POST /app/chat/messages/{id}/report {reason?}: 201
// {report: {id, created_at}}. An active student of the class (the route is
// student-only) reports a live message of the class channel that is not
// their own: a DM's message or their own is 400 not_reportable, a deleted
// one 409 message_deleted, a second report of the same message 409
// already_reported. The channel's rules apply (404 without access, 403
// chat_disabled while off, 409 class_read_only); a muted student may
// report. Under the class's share, the channel's and the message's locks
// (the delete's order), so a report never lands on a message deleted
// meanwhile. The class's owner gets the chat.reported bell notification,
// once per message and reporter.
func (s *Service) report(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Reason *string `json:"reason"`
	}
	// No body: no reason.
	if r.ContentLength != 0 {
		if err := decodeOptional(w, r, &in); err != nil {
			return err
		}
	}
	reason, err := Reason(in.Reason)
	if err != nil {
		return err
	}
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
	if !ch.IsOwner && !ch.Enabled {
		return errDisabled()
	}
	if ro := readOnly(ch.ClassArchivedAt, ch.OrgArchivedAt, ch.OwnerStatus); ro != "" {
		return classes.ErrReadOnly(ro)
	}
	if ch.Kind != KindClass || ch.IsOwner {
		return errNotReportable()
	}
	m, err := q.LockChatMessage(ctx, dbq.LockChatMessageParams{ID: id, OrgID: a.ActiveOrgID})
	if err != nil {
		return noRows(err)
	}
	if m.SenderID != nil && *m.SenderID == a.AccountID {
		return errNotReportable()
	}
	if m.DeletedAt != nil {
		return httpx.Conflict("message_deleted", "this message was deleted")
	}
	rid := db.NewID()
	at, err := q.InsertChatReport(ctx, dbq.InsertChatReportParams{ID: rid, OrgID: a.ActiveOrgID, ClassID: ch.ClassID, MessageID: m.ID, ReporterID: a.AccountID, Reason: reason})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("already_reported", "you already reported this message")
	} else if err != nil {
		return err
	}
	title, err := q.ChatClassTitle(ctx, dbq.ChatClassTitleParams{ID: ch.ClassID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	to, err := notify.Account(ctx, q, a.ActiveOrgID, &ch.ClassID, ch.OwnerID, NotifyReported,
		map[string]any{"class": ch.ClassID, "class_title": title, "channel": ch.ID, "message": m.ID, "report": rid}, a.AccountID)
	if err != nil {
		return err
	}
	// Last: the owner's bell.
	if err := notify.Tell(ctx, q, to, NotifyReported); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"report": map[string]any{"id": rid, "created_at": at}})
}

// Reporter is who made a report.
type Reporter struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Report is a report as the owner's list shows it.
type Report struct {
	ID uuid.UUID `json:"id"`
	// Message as the channel shows it to the owner (a tombstone has no
	// body and no file).
	Message  Message   `json:"message"`
	Reporter Reporter  `json:"reporter"`
	Reason   *string   `json:"reason"`
	Created  time.Time `json:"created_at"`
	// HandledAt: when the owner marked it handled (null: open).
	HandledAt *time.Time `json:"handled_at"`
}

// listReports answers GET /app/classes/{id}/chat/reports?status=open|handled&before=&limit=:
// {reports, more}, newest first, keyset on the report's id (before: the
// previous page's last id). status defaults to open (400 bad_status);
// limit 1 to 50, default 50. The owner only (another's class 404), read
// whatever the switch and on a read-only class.
func (s *Service) listReports(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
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
	open := true
	switch qs.Get("status") {
	case "", "open":
	case "handled":
		open = false
	default:
		return httpx.BadRequest("bad_status", "status must be open or handled")
	}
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
	rows, err := q.ListChatReports(ctx, dbq.ListChatReportsParams{ClassID: c.ID, OrgID: c.OrgID, Open: open, Before: before, Lim: int32(lim + 1)})
	if err != nil {
		return err
	}
	more := len(rows) > lim
	if more {
		rows = rows[:lim]
	}
	out := make([]Report, 0, len(rows))
	for _, x := range rows {
		msg := message(a, dbq.GetChatMessageRow{ID: x.MessageID, ChannelID: x.ChannelID, SenderID: x.SenderID, SenderName: x.SenderName, SenderKind: x.SenderKind,
			Body: x.Body, CreatedAt: x.MessageCreatedAt, DeletedAt: x.DeletedAt, DeletedBy: x.DeletedBy,
			FileID: x.FileID, FileName: x.FileName, FileMime: x.FileMime, FileSize: x.FileSize})
		out = append(out, Report{ID: x.ID, Message: msg, Reporter: Reporter{x.ReporterID, x.ReporterName}, Reason: x.Reason, Created: x.CreatedAt, HandledAt: x.HandledAt})
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"reports": out, "more": more})
}

// handleReport answers PUT /app/classes/{id}/chat/reports/{reportId}/handled:
// 200 {report: {id, handled_at}}. The owner only (another's class or an
// unknown report 404), not on a read-only class (409 class_read_only).
// Idempotent: a handled report keeps its first time and is not audited
// again; the first is audited chat.report_handled.
func (s *Service) handleReport(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rid, err := pathUUID(r, "reportId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Locked(ctx, q, a, id)
	if err != nil {
		return err
	}
	n, err := q.HandleChatReport(ctx, dbq.HandleChatReportParams{Now: s.now(), By: a.AccountID, ID: rid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n == 1 {
		if err := audit.Org(ctx, q, a, c.OrgID, "chat.report_handled", "class", c.ID, map[string]any{"report": rid}); err != nil {
			return err
		}
	}
	x, err := q.ChatReport(ctx, dbq.ChatReportParams{ID: rid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"report": map[string]any{"id": x.ID, "handled_at": x.HandledAt}})
}
