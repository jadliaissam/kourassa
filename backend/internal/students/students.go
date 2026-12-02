// Package students is the professor's students list (UX4-T01s, spec
// docs/specs/class-members.md "The students list"): one read of a class's
// active students with their figures (attendance rate, provisional average,
// participation, risk flags), the filter counts, server-side filtering,
// sorting and keyset pagination; and the bulk actions on a selection (add to
// a group, award points, mute, remove, message). Every figure follows the
// definition of the screen it summarises, so the numbers agree across
// screens; nothing here is a second rule.
package students

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/grading"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/overview"
	"github.com/jadliaissam/kourassa/backend/internal/risk"
)

// The list's limits and thresholds.
const (
	// DefaultLimit and MaxLimit bound a page ("1–10 sur 36").
	DefaultLimit = 10
	MaxLimit     = 100
	// Cap is how many active students the read takes into account (the
	// gradebook's own cap); a class over it is truncated, flagged.
	Cap = 2000
	// MaxBulk bounds a bulk action's selection.
	MaxBulk = 200
	// MaxMessage bounds a bulk message's selection: the send holds the class's
	// lock and about 7 statements per recipient.
	MaxMessage = 100
	// LowAttendance is the rate, in %, under which a student is in the
	// "Présence < 70 %" filter: the overview's line, with the at-risk rule's
	// minimum of counted sessions.
	LowAttendance = overview.UnderRate
	// LowAverage is the provisional average, on 20, under which a student is
	// in the "Moyenne < 10" filter.
	LowAverage = 10.0
)

// Service serves the students list to the class's owner.
type Service struct {
	pool *pgxpool.Pool
	chat *chat.Service
	now  func() time.Time
}

// New returns the service; chat sends the bulk messages and applies the
// bulk mutes.
func New(pool *pgxpool.Pool, c *chat.Service) *Service {
	return &Service{pool: pool, chat: c, now: time.Now}
}

// WithClock sets the service's clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the owner's routes (the class's owner, active org).
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/classes/{id}/students", authz.Professor, s.run(authz.Read, s.list))
	reg.Handle("POST /app/classes/{id}/students/bulk/group", authz.Professor, s.run(authz.Update, s.bulkGroup))
	reg.Handle("POST /app/classes/{id}/students/bulk/points", authz.Professor, s.run(authz.Create, s.bulkPoints))
	reg.Handle("POST /app/classes/{id}/students/bulk/mute", authz.Professor, s.run(authz.Update, s.bulkMute))
	reg.Handle("POST /app/classes/{id}/students/bulk/remove", authz.Professor, s.run(authz.Update, s.bulkRemove))
	reg.Handle("POST /app/classes/{id}/students/bulk/message", authz.Professor, s.bulkMessage)
	s.profileRoutes(reg)
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, act); err != nil {
			return err
		}
		scope := a.Scope()
		scope.ReadOnly = !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

func classID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return uuid.Nil, httpx.NotFound("not_found")
	}
	return id, nil
}

// Group is a group of the class with its active members.
type Group struct {
	ID      uuid.UUID `json:"id"`
	Kind    string    `json:"kind"`
	Name    string    `json:"name"`
	Members int       `json:"members"`
}

// GroupRef is one of a student's groups.
type GroupRef struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	Name string    `json:"name"`
}

// Attendance is a student's present rate over the class's closed sessions:
// the at-risk rule's (present and late over present, late and absent;
// excused out). Rate is in % to one decimal, null without a counted record.
type Attendance struct {
	Rate     *float64 `json:"rate"`
	Attended int      `json:"attended"`
	Counted  int      `json:"counted"`
}

// Participation is a student's marks: the +1 and −1 given, and their sum.
type Participation struct {
	Plus  int `json:"plus"`
	Minus int `json:"minus"`
	Net   int `json:"net"`
}

// Student is one line of the list.
type Student struct {
	ID          uuid.UUID  `json:"id"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	Status      string     `json:"status"`
	JoinedAt    time.Time  `json:"joined_at"`
	Groups      []GroupRef `json:"groups"`
	// Muted: muted in the class chat now (an ended mute is not), with the
	// start and the end (null without one).
	Muted      bool       `json:"muted"`
	MutedAt    *time.Time `json:"muted_at"`
	MutedUntil *time.Time `json:"muted_until"`
	// Matched: the student is matched with an entry of the official list;
	// null when the class has no official list.
	Matched    *bool         `json:"matched"`
	Attendance Attendance    `json:"attendance"`
	Average    *float64      `json:"average"`
	Marks      Participation `json:"participation"`
	// Flags: the at-risk rules that flag the student now (not snoozed),
	// in rule order; empty with the class's risk feature off.
	Flags []string `json:"flags"`
	// AccountActive: false for a student whose account is disabled (never
	// flagged, never in the attendance filter, cannot receive a message).
	AccountActive bool `json:"account_active"`
}

// NoGroup counts the students with no group of each kind.
type NoGroup struct {
	Cours int `json:"cours"`
	TD    int `json:"td"`
	TP    int `json:"tp"`
}

// Counts are the filters' counts over the class's whole active roster, whatever
// the filter in use.
type Counts struct {
	All     int     `json:"all"`
	Pending int     `json:"pending"`
	NoGroup NoGroup `json:"no_group"`
	// LowAttendance: the overview's "under 70 %" figure (same rule).
	LowAttendance int `json:"low_attendance"`
	LowAverage    int `json:"low_average"`
	Muted         int `json:"muted"`
	// Unmatched: not matched with the official list (0 without one).
	Unmatched int `json:"unmatched"`
	Flagged   int `json:"flagged"`
}

// List is the read's answer.
type List struct {
	Students []Student `json:"students"`
	// Next is the cursor of the next page ("" at the end).
	Next string `json:"next"`
	// Total is the number of students matching the filters; From is the
	// 1-based position of the page's first (0 for an empty page): "1–10 sur 36".
	Total  int     `json:"total"`
	From   int     `json:"from"`
	Counts Counts  `json:"counts"`
	Groups []Group `json:"groups"`
	// HasRoster: the class has an official list; RiskEnabled: the class's
	// risk feature is on (flags are computed); Capped: the class has more
	// active students than Cap and the list holds the first Cap by name.
	HasRoster   bool `json:"has_roster"`
	RiskEnabled bool `json:"risk_enabled"`
	Capped      bool `json:"capped"`
	// Thresholds the filters use, for the screen's labels.
	LowAttendance int       `json:"low_attendance_threshold"`
	LowAverage    float64   `json:"low_average_threshold"`
	ServerTime    time.Time `json:"server_time"`
}

// The sort keys.
const (
	SortName          = "name"
	SortAttendance    = "attendance"
	SortAverage       = "average"
	SortParticipation = "participation"
	SortJoined        = "joined"
)

var sortKeys = []string{SortName, SortAttendance, SortAverage, SortParticipation, SortJoined}

// row is a student with the sort keys.
type row struct {
	Student
	fold       string
	groupIDs   map[uuid.UUID]bool
	kinds      map[string]bool
	lowAtt     bool
	lowAvg     bool
	unmatched  bool
	searchText string
}

// key is a row's value for a sort: null sorts after every value, whatever
// the direction.
type key struct {
	null bool
	n    float64
	t    string
}

func (r row) key(sortBy string) key {
	switch sortBy {
	case SortAttendance:
		if r.Attendance.Rate == nil {
			return key{null: true}
		}
		return key{n: *r.Attendance.Rate}
	case SortAverage:
		if r.Average == nil {
			return key{null: true}
		}
		return key{n: *r.Average}
	case SortParticipation:
		return key{n: float64(r.Marks.Net)}
	case SortJoined:
		return key{n: float64(r.JoinedAt.UnixMicro())}
	}
	return key{t: r.fold}
}

// order compares two (key, id) pairs in the list's order: nulls last, then
// by value in the direction, then by id.
func order(a, b key, aid, bid uuid.UUID, desc bool) int {
	switch {
	case a.null && b.null:
	case a.null:
		return 1
	case b.null:
		return -1
	default:
		c := 0
		switch {
		case a.t != b.t:
			c = strings.Compare(a.t, b.t)
		case a.n < b.n:
			c = -1
		case a.n > b.n:
			c = 1
		}
		if c != 0 {
			if desc {
				return -c
			}
			return c
		}
	}
	c := strings.Compare(aid.String(), bid.String())
	if desc {
		return -c
	}
	return c
}

// cursor is the position after a page's last row, opaque to the client: the
// sort and direction it belongs to (a cursor of another sort is refused), the
// last student's id and how many rows the pages before it served. No name or
// figure travels in the URL. The next page starts after that student in the
// current order; if they left the list in between (removed, or no longer
// matching the filters) it starts at the served count, which can skip or
// repeat a row around the change.
type cursor struct {
	S  string    `json:"s"`
	D  string    `json:"d"`
	ID uuid.UUID `json:"id"`
	N  int       `json:"n"`
}

func encodeCursor(sortBy string, desc bool, id uuid.UUID, served int) string {
	b, _ := json.Marshal(cursor{S: sortBy, D: dirName(desc), ID: id, N: served})
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s, sortBy string, desc bool) (cursor, error) {
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return cursor{}, bad
	}
	var c cursor
	if err := json.Unmarshal(b, &c); err != nil || c.S != sortBy || c.D != dirName(desc) || c.ID == uuid.Nil || c.N < 0 {
		return cursor{}, bad
	}
	return c, nil
}

func dirName(desc bool) string {
	if desc {
		return "desc"
	}
	return "asc"
}

var folder = transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// fold is a name as the list sorts and searches it: without accents or
// case ("Élodie" sorts with E).
func fold(s string) string {
	out, _, err := transform.String(folder, strings.ToLower(s))
	if err != nil {
		return strings.ToLower(s)
	}
	return out
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// filters are the read's parameters.
type filters struct {
	group     *uuid.UUID
	noGroup   string
	lowAtt    bool
	lowAvg    bool
	muted     bool
	unmatched bool
	flagged   bool
	q         string
}

func flag(qs map[string][]string, name string) (bool, error) {
	v := ""
	if x := qs[name]; len(x) > 0 {
		v = x[0]
	}
	switch v {
	case "":
		return false, nil
	case "1", "true":
		return true, nil
	}
	return false, httpx.BadRequest("bad_filter", name+" is 1 or true")
}

// load reads everything the list shows, then filters, sorts and pages in
// memory: the class holds a few hundred students (Cap bounds it) and the
// average and the flags are computed in Go from the gradebook and the
// at-risk rules, so a database-side filter would not see them.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	qs := r.URL.Query()
	sortBy := qs.Get("sort")
	if sortBy == "" {
		sortBy = SortName
	}
	if !slices.Contains(sortKeys, sortBy) {
		return httpx.BadRequest("bad_sort", "sort is name, attendance, average, participation or joined")
	}
	var desc bool
	switch qs.Get("dir") {
	case "", "asc":
	case "desc":
		desc = true
	default:
		return httpx.BadRequest("bad_dir", "dir is asc or desc")
	}
	lim := DefaultLimit
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > MaxLimit {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 100")
		}
		lim = n
	}
	var f filters
	var err error
	if g := qs.Get("group"); g != "" {
		id, err := uuid.Parse(g)
		if err != nil {
			return httpx.BadRequest("bad_group", "group must be a group id")
		}
		f.group = &id
	}
	if k := qs.Get("no_group"); k != "" {
		if !slices.Contains(classes.GroupKinds, k) {
			return httpx.BadRequest("bad_group", "no_group is cours, td or tp")
		}
		f.noGroup = k
	}
	if f.group != nil && f.noGroup != "" {
		return httpx.BadRequest("bad_group", "group and no_group are exclusive")
	}
	for name, dst := range map[string]*bool{"low_attendance": &f.lowAtt, "low_average": &f.lowAvg, "muted": &f.muted, "unmatched": &f.unmatched, "flagged": &f.flagged} {
		if *dst, err = flag(qs, name); err != nil {
			return err
		}
	}
	if f.q = fold(strings.TrimSpace(qs.Get("q"))); len([]rune(f.q)) > 100 {
		return httpx.BadRequest("bad_q", "q is at most 100 characters")
	}
	var after *cursor
	if c := qs.Get("cursor"); c != "" {
		cur, err := decodeCursor(c, sortBy, desc)
		if err != nil {
			return err
		}
		after = &cur
	}

	ctx := r.Context()
	q := dbq.New(tx)
	cid, err := classID(r)
	if err != nil {
		return err
	}
	c, err := classes.Owned(ctx, q, a, cid)
	if err != nil {
		return err
	}
	now := s.now().UTC()
	out, rows, err := s.load(ctx, q, c, now)
	if err != nil {
		return err
	}
	if f.group != nil {
		found := false
		for _, g := range out.Groups {
			found = found || g.ID == *f.group
		}
		if !found {
			return httpx.BadRequest("bad_group", "group is not a group of this class")
		}
	}

	kept := rows[:0:0]
	for _, x := range rows {
		if f.match(x) {
			kept = append(kept, x)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool {
		return order(kept[i].key(sortBy), kept[j].key(sortBy), kept[i].ID, kept[j].ID, desc) < 0
	})
	start := 0
	if after != nil {
		start = min(after.N, len(kept))
		if i := slices.IndexFunc(kept, func(x row) bool { return x.ID == after.ID }); i >= 0 {
			start = i + 1
		}
	}
	end := min(start+lim, len(kept))
	out.Total = len(kept)
	if end > start {
		out.From = start + 1
	}
	out.Students = make([]Student, 0, end-start)
	for _, x := range kept[start:end] {
		out.Students = append(out.Students, x.Student)
	}
	if end < len(kept) {
		last := kept[end-1]
		out.Next = encodeCursor(sortBy, desc, last.ID, end)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

func (f filters) match(r row) bool {
	switch {
	case f.group != nil && !r.groupIDs[*f.group]:
		return false
	case f.noGroup != "" && r.kinds[f.noGroup]:
		return false
	case f.lowAtt && !r.lowAtt, f.lowAvg && !r.lowAvg, f.muted && !r.Muted, f.unmatched && !r.unmatched, f.flagged && len(r.Flags) == 0:
		return false
	case f.q != "" && !strings.Contains(r.searchText, f.q):
		return false
	}
	return true
}

// load reads the roster, the groups, the attendance, the marks, the claims,
// the gradebook and the at-risk flags: one statement per part and a fixed set
// for the gradebook and the rules, whatever the class's size. It returns
// the answer without the page, and the rows.
func (s *Service) load(ctx context.Context, q *dbq.Queries, c dbq.Class, now time.Time) (List, []row, error) {
	cid, oid := c.ID, c.OrgID
	members, err := q.StudentsRosterMembers(ctx, dbq.StudentsRosterMembersParams{Now: now, OrgID: oid, ClassID: cid})
	if err != nil {
		return List{}, nil, err
	}
	capped := len(members) > Cap
	if capped {
		members = members[:Cap]
	}
	groupRows, err := q.StudentsRosterGroups(ctx, dbq.StudentsRosterGroupsParams{OrgID: oid, ClassID: cid})
	if err != nil {
		return List{}, nil, err
	}
	att, err := q.StudentsRosterAttendance(ctx, dbq.StudentsRosterAttendanceParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return List{}, nil, err
	}
	marks, err := q.ParticipationTotals(ctx, dbq.ParticipationTotalsParams{OrgID: oid, ClassID: cid})
	if err != nil {
		return List{}, nil, err
	}
	claims, err := q.StudentsRosterClaims(ctx, dbq.StudentsRosterClaimsParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return List{}, nil, err
	}
	pending, err := q.StudentsPendingCount(ctx, dbq.StudentsPendingCountParams{ClassID: cid, OrgID: oid})
	if err != nil {
		return List{}, nil, err
	}
	book, err := grading.LoadBook(ctx, q, c, now)
	if err != nil {
		return List{}, nil, err
	}
	st, err := risk.LoadSettings(ctx, q, c)
	if err != nil {
		return List{}, nil, err
	}
	flags := map[uuid.UUID][]string{}
	if st.Enabled {
		facts, err := risk.LoadFactsWithBook(ctx, q, c, now, book)
		if err != nil {
			return List{}, nil, err
		}
		for _, m := range risk.Evaluate(st.Rules, facts, now) {
			for _, fl := range m.Flags {
				flags[m.MemberID] = append(flags[m.MemberID], fl.Rule)
			}
		}
	}

	out := List{Students: []Student{}, Groups: []Group{}, HasRoster: claims.Entries > 0, RiskEnabled: st.Enabled, Capped: capped,
		LowAttendance: LowAttendance, LowAverage: LowAverage, ServerTime: now}
	out.Counts.Pending = int(pending)

	byMember := make(map[uuid.UUID]int, len(members))
	rows := make([]row, len(members))
	for i, m := range members {
		byMember[m.ID] = i
		x := &rows[i]
		x.ID, x.DisplayName, x.Email, x.Status, x.JoinedAt = m.ID, m.DisplayName, m.Email, "active", m.JoinedAt
		x.Groups, x.Flags = []GroupRef{}, []string{}
		x.AccountActive = m.AccountStatus == "active"
		x.groupIDs, x.kinds = map[uuid.UUID]bool{}, map[string]bool{}
		x.fold = fold(m.DisplayName)
		// q matches either name version (docs/plans/NAMES.md decision 8).
		x.searchText = x.fold + "\n" + fold(m.AltName) + "\n" + strings.ToLower(m.Email)
		if at, ok := m.ChatMutedAt.(time.Time); ok {
			x.Muted, x.MutedAt = true, &at
			if until, ok := m.ChatMutedUntil.(time.Time); ok {
				x.MutedUntil = &until
			}
		}
	}
	// Groups: the class's groups (empty ones too) and each member's.
	gi := map[uuid.UUID]int{}
	for _, g := range groupRows {
		i, ok := gi[g.ID]
		if !ok {
			i = len(out.Groups)
			gi[g.ID] = i
			out.Groups = append(out.Groups, Group{ID: g.ID, Kind: g.Kind, Name: g.Name})
		}
		if g.MemberID == uuid.Nil {
			continue
		}
		if j, ok := byMember[g.MemberID]; ok {
			out.Groups[i].Members++
			rows[j].Groups = append(rows[j].Groups, GroupRef{ID: g.ID, Kind: g.Kind, Name: g.Name})
			rows[j].groupIDs[g.ID] = true
			rows[j].kinds[g.Kind] = true
		}
	}
	for _, x := range att {
		if j, ok := byMember[x.MemberID]; ok {
			rows[j].Attendance.Attended, rows[j].Attendance.Counted = int(x.Attended), int(x.Counted)
			if x.Counted > 0 {
				rate := round1(float64(x.Attended) / float64(x.Counted) * 100)
				rows[j].Attendance.Rate = &rate
			}
		}
	}
	for _, x := range marks {
		if j, ok := byMember[x.MemberID]; ok {
			rows[j].Marks = Participation{Plus: int(x.Plus), Minus: int(x.Minus), Net: int(x.Plus - x.Minus)}
		}
	}
	for _, b := range book.Students {
		if j, ok := byMember[b.MemberID]; ok {
			rows[j].Average = b.FinalRounded
		}
	}
	claimed := make(map[uuid.UUID]bool, len(claims.Claimed))
	for _, id := range claims.Claimed {
		claimed[id] = true
	}
	for i := range rows {
		x := &rows[i]
		if out.HasRoster {
			m := claimed[x.ID]
			x.Matched = &m
			x.unmatched = !m
		}
		if x.AccountActive {
			x.Flags = append(x.Flags, flags[x.ID]...)
			// The overview's under-rate rule: the at-risk rule's minimum of
			// counted sessions, over the whole class period.
			x.lowAtt = x.Attendance.Counted >= risk.MinRateSessions && x.Attendance.Attended*100 < LowAttendance*x.Attendance.Counted
		}
		x.lowAvg = x.Average != nil && *x.Average < LowAverage
		out.Counts.All++
		out.Counts.LowAttendance += btoi(x.lowAtt)
		out.Counts.LowAverage += btoi(x.lowAvg)
		out.Counts.Muted += btoi(x.Muted)
		out.Counts.Unmatched += btoi(x.unmatched)
		out.Counts.Flagged += btoi(len(x.Flags) > 0)
		out.Counts.NoGroup.Cours += btoi(!x.kinds["cours"])
		out.Counts.NoGroup.TD += btoi(!x.kinds["td"])
		out.Counts.NoGroup.TP += btoi(!x.kinds["tp"])
	}
	return out, rows, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
