package classes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// Groups and members of a class (M1-T03). Spec: docs/specs/class-members.md.

const (
	maxGroupName = 50
	// MaxBulk bounds one bulk move: a class holds a few hundred students.
	MaxBulk = 500
)

// GroupKinds are the kinds of group a class has, in display order.
var GroupKinds = []string{"cours", "td", "tp"}

// Group is a group as the API returns it.
type Group struct {
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Name    string    `json:"name"`
	Members int64     `json:"members"`
}

// MemberGroup is one of a member's groups.
type MemberGroup struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	Name string    `json:"name"`
}

// Member is a member as the professor's list shows it.
type Member struct {
	ID          uuid.UUID     `json:"id"`
	AccountID   uuid.UUID     `json:"account_id"`
	DisplayName string        `json:"display_name"`
	Email       string        `json:"email"`
	Status      string        `json:"status"`
	JoinedAt    time.Time     `json:"joined_at"`
	Groups      []MemberGroup `json:"groups"`
	// ChatMutedAt: muted in the class channel since then (M8-T04a), or
	// null; an expired mute (UX3-T04s) reads as null.
	ChatMutedAt *time.Time `json:"chat_muted_at"`
	// ChatMutedUntil: when the mute ends (UX3-T04s), null when it has no end
	// or the member is not muted.
	ChatMutedUntil *time.Time `json:"chat_muted_until"`
}

// owned loads the actor's class for a read (404 otherwise).
func owned(ctx context.Context, q *dbq.Queries, a auth.Actor, r *http.Request) (dbq.Class, error) {
	id, err := classID(r)
	if err != nil {
		return dbq.Class{}, err
	}
	c, err := q.GetClass(ctx, dbq.GetClassParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	return c, notFoundIfNoRows(err)
}

// Owned loads the actor's own class in the active org for a read (404
// otherwise); for packages that hang routes under a class (roster).
func Owned(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.Class, error) {
	c, err := q.GetClass(ctx, dbq.GetClassParams{ID: id, OrgID: a.ActiveOrgID, OwnerID: a.AccountID})
	return c, notFoundIfNoRows(err)
}

// Locked loads the actor's own class for a change, locked until the commit,
// and refuses a read-only one (409 class_read_only).
func Locked(ctx context.Context, q *dbq.Queries, a auth.Actor, id uuid.UUID) (dbq.Class, error) {
	return locked(ctx, q, a, id)
}

// lockedFrom is locked() with the class id from the path.
func lockedFrom(ctx context.Context, q *dbq.Queries, a auth.Actor, r *http.Request) (dbq.Class, error) {
	id, err := classID(r)
	if err != nil {
		return dbq.Class{}, err
	}
	return locked(ctx, q, a, id)
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

func (s *Service) listGroups(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := owned(ctx, q, a, r)
	if err != nil {
		return err
	}
	rows, err := q.ListClassGroups(ctx, dbq.ListClassGroupsParams{OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return err
	}
	out := make([]Group, 0, len(rows))
	for _, g := range rows {
		out = append(out, Group{g.ID, g.Kind, g.Name, g.Members})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string][]Group{"groups": out})
}

func groupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxGroupName ||
		strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) {
		return "", httpx.BadRequest("invalid_group_name", "a name of 1 to 50 characters is required")
	}
	return name, nil
}

func groupTaken(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		return httpx.Conflict("group_exists", "this class already has a group of that kind with that name")
	}
	return err
}

func (s *Service) createGroup(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if !isKind(in.Kind) {
		return httpx.BadRequest("invalid_group_kind", "kind must be cours, td or tp")
	}
	name, err := groupName(in.Name)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := lockedFrom(ctx, q, a, r)
	if err != nil {
		return err
	}
	// In a savepoint: a duplicate name answers 409 and the transaction lives on.
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	g, err := dbq.New(sp).CreateClassGroup(ctx, dbq.CreateClassGroupParams{ID: db.NewID(), OrgID: c.OrgID, ClassID: c.ID, Kind: in.Kind, Name: name})
	if err != nil {
		_ = sp.Rollback(ctx)
		return groupTaken(err)
	}
	if err := sp.Commit(ctx); err != nil {
		return err
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.group_created", "class", c.ID, map[string]any{"group": g.ID, "kind": g.Kind}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]Group{"group": {g.ID, g.Kind, g.Name, 0}})
}

func isKind(k string) bool {
	for _, x := range GroupKinds {
		if x == k {
			return true
		}
	}
	return false
}

func (s *Service) renameGroup(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Name string `json:"name"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	name, err := groupName(in.Name)
	if err != nil {
		return err
	}
	gid, err := pathID(r, "groupId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := lockedFrom(ctx, q, a, r)
	if err != nil {
		return err
	}
	before, err := q.GetClassGroup(ctx, dbq.GetClassGroupParams{ID: gid, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	g := before
	if name != before.Name {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if g, err = dbq.New(sp).RenameClassGroup(ctx, dbq.RenameClassGroupParams{ID: gid, OrgID: c.OrgID, ClassID: c.ID, Name: name}); err != nil {
			_ = sp.Rollback(ctx)
			return groupTaken(err)
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.group_renamed", "class", c.ID, map[string]any{"group": gid}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]Group{"group": {g.ID, g.Kind, g.Name, 0}})
}

// deleteGroup removes a group; its members stay in the class, without it. A
// group with attendance sessions stays (409 group_has_sessions), as one with
// announcements not deleted (409 group_has_announcements) or with timetable
// slots (409 group_has_slots, M7-T06a).
func (s *Service) deleteGroup(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	gid, err := pathID(r, "groupId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := lockedFrom(ctx, q, a, r)
	if err != nil {
		return err
	}
	// Its announcements (M7-T02a) are addressed to its members: deleted
	// first by the professor (a deleted one goes with the group).
	has, err := q.GroupHasAnnouncements(ctx, dbq.GroupHasAnnouncementsParams{GroupID: &gid, ClassID: c.ID, OrgID: c.OrgID})
	if err != nil {
		return err
	}
	if has {
		return httpx.Conflict("group_has_announcements", "this group has announcements")
	}
	// Its timetable slots (M7-T06a) generate its sessions: deleted first by
	// the professor (the foreign key's cascade serves the class's purge).
	if has, err := q.GroupHasTimetableSlots(ctx, dbq.GroupHasTimetableSlotsParams{GroupID: &gid, ClassID: c.ID, OrgID: c.OrgID}); err != nil {
		return err
	} else if has {
		return httpx.Conflict("group_has_slots", "this group has timetable slots")
	}
	n, err := q.DeleteClassGroup(ctx, dbq.DeleteClassGroupParams{ID: gid, OrgID: c.OrgID, ClassID: c.ID})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" && pe.TableName == "attendance_sessions" {
		// Its attendance history names it (M1-T10).
		return httpx.Conflict("group_has_sessions", "this group has attendance sessions")
	} else if err != nil {
		return err
	}
	if n == 0 {
		return httpx.NotFound("not_found")
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.group_deleted", "class", c.ID, map[string]any{"group": gid}); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func memberCursor(m dbq.ListClassMembersRow) string {
	// Postgres's lower(), as the query sorts: Go's ToLower can differ by collation.
	return base64.RawURLEncoding.EncodeToString([]byte(m.ID.String() + m.SortName))
}

func parseMemberCursor(c string) (*uuid.UUID, *string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil || len(b) < 36 {
		return nil, nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	id, err := uuid.Parse(string(b[:36]))
	if err != nil {
		return nil, nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	name := string(b[36:])
	return &id, &name, nil
}

// listMembers answers GET /app/classes/{id}/members?status=&group=&cursor=&limit=:
// group is a group id or "unassigned"; status active (default), pending or removed.
func (s *Service) listMembers(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := owned(ctx, q, a, r)
	if err != nil {
		return err
	}
	qs := r.URL.Query()
	p := dbq.ListClassMembersParams{OrgID: c.OrgID, ClassID: c.ID, Status: qs.Get("status")}
	switch p.Status {
	case "":
		p.Status = "active"
	case "active", "pending", "removed":
	default:
		return httpx.BadRequest("bad_status", "status must be active, pending or removed")
	}
	switch g := qs.Get("group"); g {
	case "":
	case "unassigned":
		p.Unassigned = true
	default:
		id, err := uuid.Parse(g)
		if err != nil {
			return httpx.BadRequest("bad_group", "group must be a group id or unassigned")
		}
		p.GroupID = &id
	}
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > PageSize {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	p.Lim = int32(lim + 1)
	if cur := qs.Get("cursor"); cur != "" {
		if p.AfterID, p.AfterName, err = parseMemberCursor(cur); err != nil {
			return err
		}
	}
	p.Now = s.clock()
	rows, err := q.ListClassMembers(ctx, p)
	if err != nil {
		return err
	}
	out := struct {
		Members []Member `json:"members"`
		Next    string   `json:"next"`
	}{Members: []Member{}}
	for i, m := range rows {
		if i == lim {
			out.Next = memberCursor(rows[i-1])
			break
		}
		var groups []MemberGroup
		if err := json.Unmarshal(m.Groups, &groups); err != nil {
			return err
		}
		out.Members = append(out.Members, Member{m.ID, m.AccountID, m.DisplayName, m.Email, m.Status, m.JoinedAt, groups, mutedTime(m.ChatMutedAt), mutedTime(m.ChatMutedUntil)})
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

type bulkBody struct {
	MemberIDs []uuid.UUID `json:"member_ids"`
	// GroupID moves the members into that group; without it, Kind removes them
	// from their group of that kind.
	GroupID *uuid.UUID `json:"group_id"`
	Kind    string     `json:"kind"`
}

// moveMembers answers POST /app/classes/{id}/members/move: one request and one
// transaction for any number of members (up to MaxBulk), all or nothing.
func (s *Service) moveMembers(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in bulkBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ids := dedupe(in.MemberIDs)
	if len(ids) == 0 || len(ids) > MaxBulk {
		return httpx.BadRequest("invalid_members", "member_ids must hold 1 to 500 members")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := lockedFrom(ctx, q, a, r)
	if err != nil {
		return err
	}
	meta := map[string]any{"count": len(ids)}
	if in.GroupID != nil {
		g, err := MoveIntoGroup(ctx, q, c, ids, *in.GroupID)
		if err != nil {
			return err
		}
		meta["group"] = g.ID
	} else {
		live, err := q.CountLiveClassMembers(ctx, dbq.CountLiveClassMembersParams{OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
		if err != nil {
			return err
		}
		if live != int64(len(ids)) {
			return httpx.BadRequest("invalid_members", "every member_id must be a member of this class")
		}
		if !isKind(in.Kind) {
			return httpx.BadRequest("invalid_group_kind", "without group_id, kind (cours, td or tp) says which group to leave")
		}
		if _, err := q.UnassignMembers(ctx, dbq.UnassignMembersParams{OrgID: c.OrgID, ClassID: c.ID, Kind: in.Kind, Ids: ids}); err != nil {
			return err
		}
		meta["kind"] = in.Kind
	}
	if err := audit.Org(ctx, q, a, c.OrgID, "class.members_moved", "class", c.ID, meta); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int{"moved": len(ids)})
}

// MoveIntoGroup puts the pending or active members ids of the class into the
// group, each leaving its other group of that kind: one statement, all or
// nothing (400 invalid_members when an id is not a live member of the class,
// checked before the move and again by its row count; 400 invalid_group for a
// group of another class). The caller holds the class's lock. The students
// list's bulk action (UX4-T01s) and POST .../members/move share it.
func MoveIntoGroup(ctx context.Context, q *dbq.Queries, c dbq.Class, ids []uuid.UUID, groupID uuid.UUID) (dbq.ClassGroup, error) {
	live, err := q.CountLiveClassMembers(ctx, dbq.CountLiveClassMembersParams{OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
	if err != nil {
		return dbq.ClassGroup{}, err
	}
	if live != int64(len(ids)) {
		return dbq.ClassGroup{}, httpx.BadRequest("invalid_members", "every member_id must be a member of this class")
	}
	g, err := q.GetClassGroup(ctx, dbq.GetClassGroupParams{ID: groupID, OrgID: c.OrgID, ClassID: c.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return g, httpx.BadRequest("invalid_group", "group_id is not a group of this class")
	} else if err != nil {
		return g, err
	}
	n, err := q.MoveMembersToGroup(ctx, dbq.MoveMembersToGroupParams{GroupID: g.ID, Kind: g.Kind, OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
	if err != nil {
		return g, err
	}
	if n != int64(len(ids)) {
		// A member left between the count and the move: all or nothing.
		return g, httpx.BadRequest("invalid_members", "every member_id must be a member of this class")
	}
	return g, nil
}

func dedupe(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]bool, len(ids))
	out := ids[:0:0]
	for _, id := range ids {
		if id != uuid.Nil && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// MembershipChanged is the stored event on a member's user: topic when their
// membership of a class changes (removed now; joined and approved in M1-T05).
// A connection that receives it on its own topic resubscribes (realtime), so
// a removed student loses the class: topic at once.
const MembershipChanged = realtime.MembershipChanged

// Removed is the members a removal took out of a class.
type Removed struct {
	IDs      []uuid.UUID
	accounts []uuid.UUID
}

// RemoveMembers is the removal of many members, the path of the bulk removal
// and of the roster import's "remove the absent": the status becomes
// removed, the groups and the official-list claims are dropped, the history
// stays; a member already removed is left alone. The caller holds the class
// lock, audits, and calls Emit last (the removed students' topics are
// recomputed, realtime).
func RemoveMembers(ctx context.Context, q *dbq.Queries, c dbq.Class, ids []uuid.UUID) (Removed, error) {
	var out Removed
	gone, err := q.StudentsRemoveMembers(ctx, dbq.StudentsRemoveMembersParams{OrgID: c.OrgID, ClassID: c.ID, Ids: ids})
	if err != nil || len(gone) == 0 {
		return out, err
	}
	for _, g := range gone {
		out.IDs = append(out.IDs, g.ID)
		out.accounts = append(out.accounts, g.AccountID)
	}
	if err := q.StudentsDeleteMemberGroups(ctx, dbq.StudentsDeleteMemberGroupsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: out.IDs}); err != nil {
		return out, err
	}
	err = q.StudentsReleaseRosterClaims(ctx, dbq.StudentsReleaseRosterClaimsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: out.IDs})
	return out, err
}

// Emit tells the removed students' open pages that they lost the class.
func (r Removed) Emit(ctx context.Context, q *dbq.Queries, c dbq.Class) error {
	topics := make([]string, len(r.accounts))
	for i, a := range r.accounts {
		topics[i] = realtime.UserTopic(a)
	}
	return realtime.EmitEach(ctx, q, topics, MembershipChanged, map[string]any{"class": c.ID, "status": "removed"})
}

// removeMember answers POST /app/classes/{id}/members/{memberId}/remove: the
// member leaves the class (status removed, groups dropped); their data stays.
func (s *Service) removeMember(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	mid, err := pathID(r, "memberId")
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := dbq.New(tx)
	c, err := lockedFrom(ctx, q, a, r)
	if err != nil {
		return err
	}
	m, err := q.GetClassMemberForUpdate(ctx, dbq.GetClassMemberForUpdateParams{ID: mid, OrgID: c.OrgID, ClassID: c.ID})
	if err != nil {
		return notFoundIfNoRows(err)
	}
	if m.Status != "removed" {
		if err := q.DeleteMemberGroups(ctx, dbq.DeleteMemberGroupsParams{MemberID: m.ID, OrgID: c.OrgID}); err != nil {
			return err
		}
		if err := q.ReleaseRosterClaim(ctx, dbq.ReleaseRosterClaimParams{OrgID: c.OrgID, ClassID: c.ID, MemberID: &m.ID}); err != nil {
			return err
		}
		if _, err := q.SetClassMemberStatus(ctx, dbq.SetClassMemberStatusParams{ID: m.ID, OrgID: c.OrgID, ClassID: c.ID, Status: "removed"}); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, c.OrgID, "class.member_removed", "class", c.ID, map[string]any{"member": m.ID, "account": m.AccountID}); err != nil {
			return err
		}
		// Last: the topic stays locked until the commit (realtime.Emit).
		if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(m.AccountID), MembershipChanged,
			map[string]any{"class": c.ID, "status": "removed"}); err != nil {
			return err
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// Topics is the hub's topic set: the account's own user: topic, and the
// class: topics of its active memberships (students) and own classes
// (professors) in the active org. Recomputed at connect and on a
// membership change (realtime.MembershipChanged).
func Topics(pool *pgxpool.Pool) realtime.Topics {
	return func(ctx context.Context, a auth.Actor) ([]string, error) {
		topics := []string{realtime.UserTopic(a.AccountID)}
		if a.ActiveOrgID == uuid.Nil {
			return topics, nil
		}
		scope := a.Scope()
		scope.ReadOnly = true
		var ids []uuid.UUID
		err := db.InTx(ctx, pool, scope, func(tx pgx.Tx) (err error) {
			ids, err = dbq.New(tx).ClassTopicsFor(ctx, dbq.ClassTopicsForParams{OrgID: a.ActiveOrgID, AccountID: a.AccountID})
			return err
		})
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			topics = append(topics, ClassTopic(id))
		}
		return topics, nil
	}
}

// ClassTopic is the topic of one class's stored events.
func ClassTopic(id uuid.UUID) string { return "class:" + id.String() }

// mutedTime reads a mute column the queries compute with a CASE (an
// expired mute is NULL): a time or nil.
func mutedTime(v any) *time.Time {
	if t, ok := v.(time.Time); ok {
		return &t
	}
	return nil
}
