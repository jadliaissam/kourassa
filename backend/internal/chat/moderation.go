package chat

// Moderation (M8-T04a, M8 decision 8): the class's owner mutes a student in
// the class channel, and reads and handles the reports students make on
// class-channel messages. The owner's deletion of any message is delete
// (chat.go). Nobody else moderates: a student is refused the professor's
// routes (403), another professor gets 404, an impersonation reads only,
// the platform admin has no chat. Spec: docs/specs/chat.md ("Moderation").

import (
	"context"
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
	// Until (UX3-T04s): when the mute ends; null when it has no end or the
	// member is not muted.
	Until *time.Time `json:"until"`
}

// MaxMute bounds a mute with an end (UX3-T04s): the end is in the future
// and at most this far.
const MaxMute = 366 * 24 * time.Hour

func errMuteUntil() error {
	return httpx.BadRequest("invalid_until", "the end of a mute must be in the future and within a year")
}

// checkUntil validates the end of a mute (nil: no end) against now.
func checkUntil(until *time.Time, now time.Time) (*time.Time, error) {
	if until == nil {
		return nil, nil
	}
	u := until.UTC().Truncate(time.Microsecond)
	if !u.After(now) || u.After(now.Add(MaxMute)) {
		return nil, errMuteUntil()
	}
	return &u, nil
}

// muteActive says whether a mute stored as (at, until) holds at now: set
// and without an end or not yet ended (UX3-T04s: expiry is this comparison,
// at every check and read; nothing sweeps it).
func muteActive(at, until *time.Time, now time.Time) bool {
	return at != nil && (until == nil || until.After(now))
}

// applyMute mutes (or, with muted false, unmutes) the class member m, the
// class's lock held by the caller. A mute holds until `until` (nil: no
// end). Changing nothing writes nothing: a mute still holding with the same
// end keeps its time and end; one with another end keeps its time and takes
// the end (audited again). An unmute of a mute that already ended only
// clears the stale columns, silently. report (a decision's) goes in the
// audit meta. Returns the resulting state.
func (s *Service) applyMute(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, m dbq.ChatMuteTargetRow, muted bool, until *time.Time, report *uuid.UUID) (Mute, error) {
	now := s.now().Truncate(time.Microsecond)
	active := muteActive(m.ChatMutedAt, m.ChatMutedUntil, now)
	at, end := m.ChatMutedAt, m.ChatMutedUntil
	action, changed := "", false
	switch {
	case muted && (!active || !sameTime(m.ChatMutedUntil, until)):
		if !active {
			at = &now
		}
		end, action, changed = until, "chat.member_muted", true
	case !muted && active:
		at, end, action, changed = nil, nil, "chat.member_unmuted", true
	case !muted && at != nil:
		// An ended mute: tidy the columns, nothing to say.
		at, end = nil, nil
		if err := q.SetChatMute(ctx, dbq.SetChatMuteParams{MemberID: m.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return Mute{}, err
		}
	}
	if changed {
		if err := q.SetChatMute(ctx, dbq.SetChatMuteParams{MutedAt: at, MutedUntil: end, MemberID: m.ID, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
			return Mute{}, err
		}
		meta := map[string]any{"member": m.ID}
		if end != nil {
			meta["until"] = end
		}
		if report != nil {
			meta["report"] = *report
		}
		if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, meta); err != nil {
			return Mute{}, err
		}
		// Last: the member's open pages read the chat again. Their own
		// topic only: a classmate never learns of it.
		if err := realtime.EmitEach(ctx, q, []string{realtime.UserTopic(m.AccountID)}, EventMute, map[string]uuid.UUID{"class": c.ID}); err != nil {
			return Mute{}, err
		}
	}
	if !muteActive(at, end, now) {
		return Mute{MemberID: m.ID}, nil
	}
	return Mute{MemberID: m.ID, Muted: true, MutedAt: at, Until: end}, nil
}

func sameTime(x, y *time.Time) bool {
	if x == nil || y == nil {
		return x == y
	}
	return x.Equal(*y)
}

// setMute answers PUT /app/classes/{id}/members/{memberId}/chat-mute
// {muted, until?}: 200 {mute}. The owner only (another's class 404), on an
// active member of the class whose account is not disabled (404
// otherwise), not on a read-only class (409 class_read_only), not under
// impersonation (403). until (UX3-T04s, with muted true): the end of the
// mute, in the future and within a year (400 invalid_until); none: no
// end, as before. Under the class's lock (classes.Locked), which every
// send shares first, so a send in flight commits before the mute or sees
// it. A change is audited chat.member_muted (with the end) or
// chat.member_unmuted and told to the member on their user: topic
// (chat.mute {class}); a save that changes nothing writes nothing (a
// second mute keeps the first time).
func (s *Service) setMute(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Muted *bool      `json:"muted"`
		Until *time.Time `json:"until"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Muted == nil {
		return httpx.BadRequest("invalid_mute", "muted (true or false) is required")
	}
	if !*in.Muted && in.Until != nil {
		return errMuteUntil()
	}
	until, err := checkUntil(in.Until, s.now())
	if err != nil {
		return err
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
	mute, err := s.applyMute(ctx, q, a, c, m, *in.Muted, until, nil)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]Mute{"mute": mute})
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

// Report kinds (UX3-T04s): the reason enum of a new report. A report made
// before, or without one, reads as KindOther.
const (
	KindDisrespectful = "disrespectful"
	KindSpam          = "spam"
	KindCheating      = "cheating"
	KindPersonalData  = "personal_data"
	KindOther         = "other"
)

// ReportKinds lists the kinds in display order.
var ReportKinds = []string{KindDisrespectful, KindSpam, KindCheating, KindPersonalData, KindOther}

// kindOf checks a report's kind (nil: none given, stored as NULL).
func kindOf(in *string) (*string, error) {
	if in == nil {
		return nil, nil
	}
	for _, k := range ReportKinds {
		if *in == k {
			return in, nil
		}
	}
	return nil, httpx.BadRequest("invalid_kind", "kind is one of disrespectful, spam, cheating, personal_data, other")
}

// kindName is a stored kind as the reads show it: never null.
func kindName(k *string) string {
	if k == nil {
		return KindOther
	}
	return *k
}

func errNotReportable() error {
	return httpx.BadRequest("not_reportable", "only another's message in the class channel can be reported")
}

// report answers POST /app/chat/messages/{id}/report {kind?, details?}
// (reason is the old name of details): 201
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
		Kind    *string `json:"kind"`
		Details *string `json:"details"`
		// Reason: the details' name before UX3-T04s; details wins.
		Reason *string `json:"reason"`
	}
	// No body: no kind, no details.
	if r.ContentLength != 0 {
		if err := decodeOptional(w, r, &in); err != nil {
			return err
		}
	}
	if in.Details == nil {
		in.Details = in.Reason
	}
	reason, err := Reason(in.Details)
	if err != nil {
		return err
	}
	kind, err := kindOf(in.Kind)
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
	ch, err := s.writeTarget(ctx, q, a, chID)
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
	at, err := q.InsertChatReport(ctx, dbq.InsertChatReportParams{ID: rid, OrgID: a.ActiveOrgID, ClassID: *ch.ClassID, MessageID: m.ID, ReporterID: a.AccountID, AuthorID: m.SenderID, Kind: kind, Reason: reason})
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("already_reported", "you already reported this message")
	} else if err != nil {
		return err
	}
	title, err := q.ChatClassTitle(ctx, dbq.ChatClassTitleParams{ID: *ch.ClassID, OrgID: a.ActiveOrgID})
	if err != nil {
		return err
	}
	to, err := notify.Account(ctx, q, a.ActiveOrgID, ch.ClassID, ch.OwnerID, NotifyReported,
		map[string]any{"class": *ch.ClassID, "class_title": title, "channel": ch.ID, "message": m.ID, "report": rid}, a.AccountID)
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

// Decision is what the owner decided on a report (UX3-T04s).
type Decision struct {
	// Kind: delete, mute, warn or dismiss (a report handled before
	// UX3-T04s reads as dismiss).
	Kind string `json:"kind"`
	// Warned: the author was also warned by DM (always true for warn).
	Warned bool `json:"warned"`
	// MuteUntil: the end of the mute decided (null: no end, or not a mute).
	MuteUntil *time.Time `json:"mute_until"`
	At        time.Time  `json:"at"`
}

func decisionOf(kind *string, warned bool, until, at *time.Time) *Decision {
	if at == nil {
		return nil
	}
	k := "dismiss"
	if kind != nil {
		k = *kind
	}
	return &Decision{Kind: k, Warned: warned, MuteUntil: until, At: *at}
}

// Report is a report as the owner's list shows it.
type Report struct {
	ID uuid.UUID `json:"id"`
	// Message as the channel shows it to the owner (a tombstone has no
	// body and no file).
	Message  Message  `json:"message"`
	Reporter Reporter `json:"reporter"`
	// Kind (UX3-T04s): the reason enum, never null ("other" for a report
	// made without one). Details: the reporter's note (null when none),
	// also under its old name Reason. Both are for the owner only.
	Kind    string    `json:"kind"`
	Details *string   `json:"details"`
	Reason  *string   `json:"reason"`
	Created time.Time `json:"created_at"`
	// HandledAt: when the owner marked it handled (null: open).
	HandledAt *time.Time `json:"handled_at"`
	// Decision: null while open.
	Decision *Decision `json:"decision"`
}

// listReports answers GET /app/classes/{id}/chat/reports?status=open|handled&before=&limit=:
// {reports, more, counts}, newest first, keyset on the report's id (before: the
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
	// The first page is "before the greatest id".
	before := uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff")
	if v := qs.Get("before"); v != "" {
		u, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		before = u
	}
	var rows []dbq.ListOpenChatReportsRow
	if open {
		rows, err = q.ListOpenChatReports(ctx, dbq.ListOpenChatReportsParams{ClassID: c.ID, OrgID: c.OrgID, Before: before, Lim: int32(lim + 1)})
	} else {
		var handled []dbq.ListHandledChatReportsRow
		handled, err = q.ListHandledChatReports(ctx, dbq.ListHandledChatReportsParams{ClassID: c.ID, OrgID: c.OrgID, Before: before, Lim: int32(lim + 1)})
		for _, x := range handled {
			rows = append(rows, dbq.ListOpenChatReportsRow(x))
		}
	}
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
		out = append(out, Report{ID: x.ID, Message: msg, Reporter: Reporter{x.ReporterID, x.ReporterName}, Kind: kindName(x.Kind), Details: x.Reason, Reason: x.Reason,
			Created: x.CreatedAt, HandledAt: x.HandledAt, Decision: decisionOf(x.Decision, x.Warned, x.MuteUntil, x.HandledAt)})
	}
	counts, err := q.ChatReportCounts(ctx, dbq.ChatReportCountsParams{ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"reports": out, "more": more, "counts": map[string]int32{"open": counts.Open, "handled": counts.Handled}})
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
