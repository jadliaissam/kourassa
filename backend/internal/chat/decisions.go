package chat

// Moderation v2 (UX3-T04s): the owner decides a report (delete the message,
// mute the author until a time, warn the author by private message,
// dismiss), reads a report in context with the author's history and
// semester stats, and the class's recent decisions. Owner only; the
// reporter stays anonymous to the class and to the author (the reporter's
// name and note appear only in the owner's reads, never in an event, a
// notification, the warning or the audit log). Spec: docs/specs/chat.md
// ("Moderation v2 (UX3-T04s)").

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// Decisions (the report's decision column).
const (
	DecisionDelete  = "delete"
	DecisionMute    = "mute"
	DecisionWarn    = "warn"
	DecisionDismiss = "dismiss"
)

const (
	// HistoryLimit bounds the author's history on the review.
	HistoryLimit = 20
	// defaultContext and maxContext: the messages on each side of the
	// reported one on the review (the jump's window, windowAround).
	defaultContext = 5
	maxContext     = 25
	// DecisionsPage is the recent decisions' default and maximum page.
	DecisionsPage = 50
)

// auditDecided is the audit action of a decision. A decision has no event of
// its own: the author learns of it only by the warning DM (its message
// event) and the mute's chat.mute on her own topic.
const auditDecided = "chat.report_decided"

// decide answers POST /app/classes/{id}/chat/reports/{reportId}/decision
// {decision, mute_until?, warn?: {text}}: 200 {report: {id, handled_at,
// decision}}.
//
//   - A mute decision never shortens a mute still holding (the later end
//     stays, no end is the latest); the stored mute_until is what applied.
//   - decision: delete (the message's tombstone, as the owner's delete),
//     mute (the author, until mute_until: none means no end; in the future
//     and within a year, 400 invalid_until), warn (the author is sent warn.text
//     by private message; required), dismiss (handled, no action).
//   - warn.text may accompany delete, mute or dismiss ("also warn the
//     author privately"): the text is the client's (pre-filled, edited by
//     the owner), checked as a message's body (400 invalid_body).
//   - mute and warn (and warn.text) need an author who is an active member
//     (409 author_unavailable: the account was deleted, the member left); a
//     message of the owner has no author to mute or warn (400
//     invalid_decision).
//   - The warning is the owner's private message in the author's DM (made
//     if need be) through the one send function: so the DM switch applies
//     (403 chat_disabled while it is off, the whole decision then refused),
//     a read-only class refuses, the send limit applies; the author's mute
//     does not apply (a mute never covers DMs, and the sender is the
//     owner) and is not lifted by it; no email.
//   - A report is decided once (409 already_handled). Everything is one
//     transaction under the class's lock: any refusal leaves the report
//     open and nothing sent. The decision is stored on the report
//     (decision, warned, mute_until, handled_at, handled_by) and audited
//     chat.report_decided (meta: report, decision, warned, member, until;
//     never the reporter, the author's account id, the text).
func (s *Service) decide(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	var in struct {
		Decision  string     `json:"decision"`
		MuteUntil *time.Time `json:"mute_until"`
		Warn      *struct {
			Text string `json:"text"`
		} `json:"warn"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	switch in.Decision {
	case DecisionDelete, DecisionMute, DecisionWarn, DecisionDismiss:
	default:
		return httpx.BadRequest("invalid_decision", "decision is one of delete, mute, warn, dismiss")
	}
	if in.MuteUntil != nil && in.Decision != DecisionMute {
		return httpx.BadRequest("invalid_decision", "mute_until goes with a mute decision")
	}
	if in.Decision == DecisionWarn && in.Warn == nil {
		return httpx.BadRequest("invalid_decision", "a warn decision needs warn.text")
	}
	until, err := checkUntil(in.MuteUntil, s.now())
	if err != nil {
		return err
	}
	var text string
	if in.Warn != nil {
		if text, err = Body(in.Warn.Text); err != nil {
			return err
		}
	}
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
	rep, err := q.ChatReportForDecision(ctx, dbq.ChatReportForDecisionParams{ID: rid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	if rep.HandledAt != nil {
		return httpx.Conflict("already_handled", "this report was already handled")
	}
	needAuthor := in.Decision == DecisionMute || in.Warn != nil
	if needAuthor {
		if rep.SenderID != nil && *rep.SenderID == c.OwnerID {
			return httpx.BadRequest("invalid_decision", "the owner's own message has no author to mute or warn")
		}
		if rep.SenderID == nil || rep.AuthorMemberID == nil {
			return errAuthorGone()
		}
	}
	// The effects, then the record; any refusal rolls all back.
	if in.Warn != nil {
		if err := s.warn(ctx, q, a, c, *rep.AuthorMemberID, rid, text); err != nil {
			return err
		}
	}
	switch in.Decision {
	case DecisionDelete:
		ch, err := s.writeTarget(ctx, q, a, rep.ChannelID)
		if err != nil {
			return err
		}
		m, err := q.LockChatMessage(ctx, dbq.LockChatMessageParams{ID: rep.MessageID, OrgID: a.ActiveOrgID})
		if err != nil {
			return noRows(err)
		}
		if m.DeletedAt == nil {
			if err := s.tombstone(ctx, q, a, ch, m, false); err != nil {
				return err
			}
		}
	case DecisionMute:
		t, err := q.ChatMuteTarget(ctx, dbq.ChatMuteTargetParams{MemberID: *rep.AuthorMemberID, ClassID: c.ID, OrgID: c.OrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			return errAuthorGone()
		} else if err != nil {
			return err
		}
		// A mute decision never shortens a mute that still holds: the later
		// end stays (an open-ended mute stays open-ended); an open-ended
		// decision over a mute with an end makes it open-ended. The record
		// says what was applied.
		if muteActive(t.ChatMutedAt, t.ChatMutedUntil, s.now()) {
			until = laterEnd(t.ChatMutedUntil, until)
		}
		applied, err := s.applyMute(ctx, q, a, c, t, true, until, &rid)
		if err != nil {
			return err
		}
		until = applied.Until
	}
	now := s.now().Truncate(time.Microsecond)
	warned := in.Warn != nil
	n, err := q.DecideChatReport(ctx, dbq.DecideChatReportParams{Now: now, By: a.AccountID, Decision: in.Decision, Warned: warned,
		MuteUntil: until, ID: rid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if n != 1 {
		return httpx.Conflict("already_handled", "this report was already handled")
	}
	meta := map[string]any{"report": rid, "decision": in.Decision, "warned": warned}
	if rep.AuthorMemberID != nil {
		meta["member"] = *rep.AuthorMemberID
	}
	if until != nil {
		meta["until"] = until
	}
	if err := audit.Org(ctx, q, a, c.OrgID, auditDecided, "class", c.ID, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"report": map[string]any{
		"id": rid, "handled_at": now, "decision": decisionOf(&in.Decision, warned, until, &now)}})
}

// laterEnd is the later of two mute ends, nil (no end) being the latest.
func laterEnd(x, y *time.Time) *time.Time {
	if x == nil || y == nil {
		return nil
	}
	if x.After(*y) {
		return x
	}
	return y
}

func errAuthorGone() error {
	return httpx.Conflict("author_unavailable", "the author is no longer an active member of the class")
}

// warn sends text as the owner's private message to the author's DM (made
// if need be): the DM switch, a read-only class, the send limit and the
// message's checks are the send function's. The class is locked by the
// caller.
func (s *Service) warn(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, member, report uuid.UUID, text string) error {
	t, err := q.ChatDMTarget(ctx, dbq.ChatDMTargetParams{AccountID: a.AccountID, MemberID: &member, ID: c.ID, OrgID: c.OrgID})
	if errors.Is(err, pgx.ErrNoRows) {
		return errAuthorGone()
	} else if err != nil {
		return err
	}
	if !t.ChatDmEnabled {
		return errDisabled()
	}
	ch, _, err := ensureDM(ctx, q, t)
	if err != nil {
		return err
	}
	// The report's id is the client id: the warning is sent once.
	_, _, wait, err := s.store(ctx, q, a, ch, "warn-"+report.String(), text, attachment{}, nil)
	if err != nil {
		return err
	}
	if wait > 0 {
		return httpx.TooManyRequests()
	}
	return nil
}

// Author is who a report is about, as the owner reads it.
type Author struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
}

// HistoryItem is one of the author's other reports.
type HistoryItem struct {
	ID        uuid.UUID  `json:"id"`
	Kind      string     `json:"kind"`
	Created   time.Time  `json:"created_at"`
	HandledAt *time.Time `json:"handled_at"`
	Decision  *Decision  `json:"decision"`
	MessageID uuid.UUID  `json:"message_id"`
}

// Stats are the author's counts in the class's semester.
type Stats struct {
	Semester string    `json:"semester"`
	Since    time.Time `json:"since"`
	Until    time.Time `json:"until"`
	// Messages: sent in the class channel (live or deleted), up to 10000.
	Messages int32 `json:"messages"`
	// Reports received in the semester, up to 1000.
	Reports int32 `json:"reports"`
	// Decisions taken in the semester on her reports.
	Deleted   int32 `json:"deleted"`
	Muted     int32 `json:"muted"`
	Warned    int32 `json:"warned"`
	Dismissed int32 `json:"dismissed"`
}

// review answers GET /app/classes/{id}/chat/reports/{reportId}?limit=:
// {report, author, stats, history, context}. The owner only (another's
// class or report 404), read whatever the switch and on a read-only
// class. report is the list's row (the reporter and the details are the
// owner's); author is null when the sender's account or membership is
// gone (then stats is null and history empty); stats are the author's
// counts in the class's semester (the semester's dates in the org's
// zone); history her other reports in the class, newest first, at most
// 20; context the jump's window around the reported message (limit
// messages on each side, 1 to 25, default 5): {messages, more,
// more_after, target}.
func (s *Service) review(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	rid, err := pathUUID(r, "reportId")
	if err != nil {
		return err
	}
	side, err := limitOf(r.URL.Query().Get("limit"), defaultContext, maxContext)
	if err != nil {
		return err
	}
	ctx := r.Context()
	c, err := classes.Owned(ctx, q, a, id)
	if err != nil {
		return err
	}
	x, err := q.ChatReportReview(ctx, dbq.ChatReportReviewParams{ID: rid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return noRows(err)
	}
	msg := message(a, dbq.GetChatMessageRow{ID: x.MessageID, ChannelID: x.ChannelID, SenderID: x.SenderID, SenderName: x.SenderName, SenderKind: x.SenderKind,
		Body: x.Body, CreatedAt: x.MessageCreatedAt, DeletedAt: x.DeletedAt, DeletedBy: x.DeletedBy,
		FileID: x.FileID, FileName: x.FileName, FileMime: x.FileMime, FileSize: x.FileSize})
	out := map[string]any{"report": Report{ID: x.ID, Message: msg, Reporter: Reporter{x.ReporterID, x.ReporterName}, Kind: kindName(x.Kind),
		Details: x.Reason, Reason: x.Reason, Created: x.CreatedAt, HandledAt: x.HandledAt,
		Decision: decisionOf(x.Decision, x.Warned, x.MuteUntil, x.HandledAt)}}
	history := []HistoryItem{}
	var stats *Stats
	var author *Author
	if x.AuthorID != nil && x.AuthorMemberID != nil && x.AuthorName != "" {
		author = &Author{*x.AuthorMemberID, x.AuthorName}
		rows, err := q.ChatAuthorHistory(ctx, dbq.ChatAuthorHistoryParams{AuthorID: x.AuthorID, ClassID: c.ID, OrgID: c.OrgID, ExceptID: x.ID, Lim: HistoryLimit})
		if err != nil {
			return err
		}
		for _, h := range rows {
			history = append(history, HistoryItem{ID: h.ID, Kind: kindName(h.Kind), Created: h.CreatedAt, HandledAt: h.HandledAt,
				Decision: decisionOf(h.Decision, h.Warned, h.MuteUntil, h.HandledAt), MessageID: h.MessageID})
		}
		win, err := q.ChatSemesterWindow(ctx, dbq.ChatSemesterWindowParams{ID: c.ID, OrgID: c.OrgID})
		if err != nil {
			return err
		}
		st, err := q.ChatAuthorStats(ctx, dbq.ChatAuthorStatsParams{AuthorID: x.AuthorID, ChannelID: x.ChannelID, ClassID: c.ID, OrgID: c.OrgID, Since: win.Since, Until: win.Until})
		if err != nil {
			return err
		}
		stats = &Stats{Semester: win.Label, Since: win.Since, Until: win.Until, Messages: st.Messages, Reports: st.Reports,
			Deleted: st.Deleted, Muted: st.Muted, Warned: st.Warned, Dismissed: st.Dismissed}
	}
	out["author"], out["stats"], out["history"] = author, stats, history
	ch, err := s.accessCtx(ctx, q, a, x.ChannelID)
	if err != nil {
		return err
	}
	msgs, more, moreAfter, err := windowAround(ctx, q, a, ch, x.MessageID, side)
	if err != nil {
		return err
	}
	out["context"] = map[string]any{"messages": msgs, "more": more, "more_after": moreAfter, "target": x.MessageID}
	return httpx.JSON(w, http.StatusOK, out)
}

// RecentDecision is a row of the class's recent decisions.
type RecentDecision struct {
	ReportID  uuid.UUID `json:"report_id"`
	MessageID uuid.UUID `json:"message_id"`
	Kind      string    `json:"kind"`
	Decision  Decision  `json:"decision"`
	// DecidedBy: the owner's display name.
	DecidedBy *string `json:"decided_by"`
	Author    *Author `json:"author"`
}

// recent answers GET /app/classes/{id}/chat/decisions?before_at=&before=&limit=:
// {decisions, more}, the class's decided reports, newest decision first,
// keyset on (decision time, report id) (before_at and before: the previous
// page's last row's decision time and report id, both or none, 400
// bad_cursor); limit 1 to 50, default 50. The owner only; read whatever
// the switch and on a read-only class.
func (s *Service) recent(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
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
	lim := DecisionsPage
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > DecisionsPage {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	var beforeAt *time.Time
	var beforeID *uuid.UUID
	if qs.Get("before_at") != "" || qs.Get("before") != "" {
		t, err1 := time.Parse(time.RFC3339Nano, qs.Get("before_at"))
		u, err2 := uuid.Parse(qs.Get("before"))
		if err1 != nil || err2 != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		beforeAt, beforeID = &t, &u
	}
	var rows []dbq.ChatRecentDecisionsRow
	if beforeAt == nil {
		rows, err = q.ChatRecentDecisions(ctx, dbq.ChatRecentDecisionsParams{ClassID: c.ID, OrgID: c.OrgID, Lim: int32(lim + 1)})
	} else {
		var after []dbq.ChatRecentDecisionsBeforeRow
		after, err = q.ChatRecentDecisionsBefore(ctx, dbq.ChatRecentDecisionsBeforeParams{ClassID: c.ID, OrgID: c.OrgID, BeforeAt: *beforeAt, BeforeID: *beforeID, Lim: int32(lim + 1)})
		for _, x := range after {
			rows = append(rows, dbq.ChatRecentDecisionsRow(x))
		}
	}
	if err != nil {
		return err
	}
	more := len(rows) > lim
	if more {
		rows = rows[:lim]
	}
	out := make([]RecentDecision, 0, len(rows))
	for _, x := range rows {
		d := decisionOf(x.Decision, x.Warned, x.MuteUntil, x.HandledAt)
		if d == nil {
			continue
		}
		rd := RecentDecision{ReportID: x.ID, MessageID: x.MessageID, Kind: kindName(x.Kind), Decision: *d, DecidedBy: names.Shown(x.HandledByName)}
		if x.AuthorMemberID != nil && x.AuthorName != "" {
			rd.Author = &Author{*x.AuthorMemberID, x.AuthorName}
		}
		out = append(out, rd)
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"decisions": out, "more": more})
}
