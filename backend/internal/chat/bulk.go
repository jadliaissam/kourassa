package chat

// The students list's bulk actions that are the chat's (UX4-T01s, spec
// docs/specs/class-members.md "The students list"): a mute or an unmute of
// a selection, and one message to each selected student's DM. The routes are
// the students package's (it checks the selection under the class's lock);
// the rules are the single actions' (applyMute's, openDM's and store's).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// BulkMessageRate is how many bulk messages an account may send per
// BulkMessageWindow (one bulk message is one use, whatever its recipients:
// the per-message send limit does not apply to it).
const (
	BulkMessageRate   = 5
	BulkMessageWindow = time.Minute
)

// AllowBulk takes one use of a's bulk-message budget: ok, or the wait.
func (s *Service) AllowBulk(a auth.Actor) (bool, time.Duration) {
	return s.bulks.Allow(a.AccountID.String())
}

// ReleaseBulk gives the use back (nothing was sent: a refusal or a resend).
func (s *Service) ReleaseBulk(a auth.Actor) { s.bulks.Release(a.AccountID.String()) }

// CheckClientID checks a client_id (the same rule as a send's).
func CheckClientID(id string) error {
	if !clientIDs.MatchString(id) {
		return httpx.BadRequest("invalid_client_id", "client_id is 1 to 64 letters, digits, - or _")
	}
	return nil
}

// MuteUntil checks the end of a mute against the service's clock (nil: none).
func (s *Service) MuteUntil(until *time.Time) (*time.Time, error) {
	return checkUntil(until, s.now())
}

// BulkMute mutes (or unmutes) the targets with applyMute's rules in a
// constant number of statements: a mute still holding with the same end
// changes nothing; one with another end keeps its time and takes the end;
// an unmute of a mute that ended only tidies the columns, silently. The
// class's lock is held by the caller, who checked that each target is an
// active member of an account that is not disabled. One audit row for the
// members that changed (class member ids only), and the stored event to
// each of their user: topics. Returns how many changed.
func (s *Service) BulkMute(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, targets []dbq.StudentsBulkTargetsRow, muted bool, until *time.Time) (int, error) {
	now := s.now().Truncate(time.Microsecond)
	var fresh, renew, clear, changed []dbq.StudentsBulkTargetsRow
	var tidy []uuid.UUID
	for _, m := range targets {
		active := muteActive(m.ChatMutedAt, m.ChatMutedUntil, now)
		switch {
		case muted && !active:
			fresh = append(fresh, m)
		case muted && !sameTime(m.ChatMutedUntil, until):
			renew = append(renew, m)
		case !muted && active:
			clear = append(clear, m)
		case !muted && m.ChatMutedAt != nil:
			tidy = append(tidy, m.ID)
		}
	}
	ids := func(ms []dbq.StudentsBulkTargetsRow) []uuid.UUID {
		out := make([]uuid.UUID, len(ms))
		for i, m := range ms {
			out[i] = m.ID
		}
		return out
	}
	set := func(ms []dbq.StudentsBulkTargetsRow, extra []uuid.UUID, p dbq.SetChatMuteManyParams) error {
		p.OrgID, p.ClassID, p.Ids = c.OrgID, c.ID, append(ids(ms), extra...)
		if len(p.Ids) == 0 {
			return nil
		}
		_, err := q.SetChatMuteMany(ctx, p)
		return err
	}
	if err := set(fresh, nil, dbq.SetChatMuteManyParams{MutedAt: &now, MutedUntil: until}); err != nil {
		return 0, err
	}
	if err := set(renew, nil, dbq.SetChatMuteManyParams{KeepAt: true, MutedUntil: until}); err != nil {
		return 0, err
	}
	if err := set(clear, tidy, dbq.SetChatMuteManyParams{}); err != nil {
		return 0, err
	}
	changed = append(append(changed, fresh...), renew...)
	changed = append(changed, clear...)
	if len(changed) == 0 {
		return 0, nil
	}
	action := "chat.members_muted"
	meta := map[string]any{"count": len(changed), "members": ids(changed)}
	if !muted {
		action = "chat.members_unmuted"
	} else if until != nil {
		meta["until"] = until
	}
	if err := audit.Org(ctx, q, a, c.OrgID, action, "class", c.ID, meta); err != nil {
		return 0, err
	}
	// Last: the members' open pages read the chat again (their own topics
	// only: a classmate never learns of it).
	topics := make([]string, len(changed))
	for i, m := range changed {
		topics[i] = realtime.UserTopic(m.AccountID)
	}
	if err := realtime.EmitEach(ctx, q, topics, EventMute, map[string]uuid.UUID{"class": c.ID}); err != nil {
		return 0, err
	}
	return len(changed), nil
}

// BulkDMResult is the outcome of a bulk message.
type BulkDMResult struct {
	// Sent: messages stored now. Already: recipients whose message of this
	// client_id was stored before (a replay).
	Sent    int
	Already int
	// SentTo: the members whose DM got the message now (not Already ones).
	SentTo []uuid.UUID
	// Skipped: selected students who could not receive it.
	Skipped []uuid.UUID
}

// bulkClientID is the client_id of a recipient's message of a bulk send:
// derived from the request's id and the member, so a replay stores nothing
// twice. 1+40 characters.
func bulkClientID(key string, member uuid.UUID) string {
	h := sha256.Sum256([]byte(key + "|" + member.String()))
	return "b" + hex.EncodeToString(h[:20])
}

// BulkDM sends body from the class's owner a to the DM of each member of
// ids, through the single send's rules (ChatDMTarget's locks and access,
// ensureDM, the channel's lock and last id, the sender's read mark, the
// event to the two user: topics), in the caller's transaction: any error
// rolls the whole send back. The class's lock is held by the caller. The
// class refusing DMs is 403 chat_disabled (409 class_read_only first, as
// openDM). A student the DM target does not return (not active, or an
// account disabled since the caller's check) is skipped, not sent to. A
// class mute does not stop a DM (a DM is never muted). The caller checked
// the body, the key and the bulk limit. Every user: topic the sends will emit
// to (the owner's and each recipient's) is locked first, in sorted order
// (realtime.LockTopics): the per-recipient events would otherwise take them
// in recipient order and could deadlock with a transaction that takes
// overlapping topics in sorted order.
func (s *Service) BulkDM(ctx context.Context, q *dbq.Queries, a auth.Actor, c dbq.Class, to []dbq.StudentsBulkTargetsRow, key, body string) (BulkDMResult, error) {
	var res BulkDMResult
	topics := []string{realtime.UserTopic(a.AccountID)}
	for _, m := range to {
		topics = append(topics, realtime.UserTopic(m.AccountID))
	}
	if err := realtime.LockTopics(ctx, q, topics); err != nil {
		return res, err
	}
	for _, m := range to {
		id := m.ID
		t, err := q.ChatDMTarget(ctx, dbq.ChatDMTargetParams{AccountID: a.AccountID, MemberID: &id, ID: c.ID, OrgID: c.OrgID})
		if errors.Is(err, pgx.ErrNoRows) {
			res.Skipped = append(res.Skipped, id)
			continue
		} else if err != nil {
			return res, err
		}
		if ro := readOnly(t.ClassArchivedAt, t.OrgArchivedAt, t.OwnerStatus); ro != "" {
			return res, classes.ErrReadOnly(ro)
		}
		if !t.ChatDmEnabled {
			return res, errDisabled()
		}
		chID, _, err := ensureDM(ctx, q, t)
		if err != nil {
			return res, err
		}
		ch, err := s.writeTarget(ctx, q, a, chID)
		if err != nil {
			return res, err
		}
		mid := nextID(ch.LastMessageID)
		if _, err := q.InsertChatMessage(ctx, dbq.InsertChatMessageParams{ID: mid, OrgID: c.OrgID, ClassID: &c.ID, ChannelID: ch.ID,
			SenderID: &a.AccountID, ClientID: bulkClientID(key, id), Body: body}); errors.Is(err, pgx.ErrNoRows) {
			res.Already++
			continue
		} else if err != nil {
			return res, err
		}
		if err := q.SetChatChannelLast(ctx, dbq.SetChatChannelLastParams{LastID: &mid, ID: ch.ID, OrgID: c.OrgID}); err != nil {
			return res, err
		}
		if _, err := q.AdvanceChatRead(ctx, dbq.AdvanceChatReadParams{ChannelID: ch.ID, AccountID: a.AccountID, OrgID: c.OrgID,
			ClassID: &c.ID, LastReadID: mid}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return res, err
		}
		// Last: the event.
		if err := emit(ctx, q, ch, EventMessage, map[string]uuid.UUID{"channel": ch.ID, "id": mid}); err != nil {
			return res, err
		}
		res.Sent++
		res.SentTo = append(res.SentTo, id)
	}
	return res, nil
}
