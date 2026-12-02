package chat

// Search, jump to a message and shared files (UX3-T03s). Spec:
// docs/specs/chat.md ("Search, jump, shared files (UX3-T03s)"). Three reads,
// none stores anything. The search reads only inside the channels the caller
// may read now (ChatSearchChannels: the same rules as access()), live
// messages only, so a tombstone, another class's, another org's or a DM's
// third party's message is never reachable.

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// SearchPageSize is a search page's default size; MaxSearchLimit its maximum.
	SearchPageSize  = 20
	MaxSearchLimit  = 50
	MinQueryRunes   = 2
	MaxQueryRunes   = 100
	searchCountCap  = 1000
	excerptWidth    = 160
	excerptLead     = 40
	maxWindowSide   = 25
	defaultWindow   = 10
	maxHighlightLen = 255
)

// Scopes of a search.
const (
	ScopeAll      = "all"
	ScopeMessages = "messages"
	ScopePeople   = "people"
	ScopeFiles    = "files"
)

// Span is a highlighted range of an excerpt (or a name), in UTF-16 code
// units (what a JavaScript string indexes), end exclusive.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

// Highlight is a text cut around its first match: Text is at most 160
// characters, CutStart and CutEnd say the original goes on before and after
// it, Matches are the ranges of the query in Text.
type Highlight struct {
	Text     string `json:"text"`
	CutStart bool   `json:"cut_start"`
	CutEnd   bool   `json:"cut_end"`
	Matches  []Span `json:"matches"`
}

// SearchChannel is a conversation with matches.
type SearchChannel struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	MemberID   *uuid.UUID `json:"member_id,omitempty"`
	MemberName string     `json:"member_name,omitempty"`
	Matches    int        `json:"matches"`
	// Partial: the channel has live messages older than the window that was
	// searched (its newest SearchWindow messages), so a match there may be
	// missing. SearchedFrom is the time of the oldest message searched (null
	// for an empty channel).
	Partial      bool       `json:"partial"`
	SearchedFrom *time.Time `json:"searched_from"`
}

// MessageHit is a message found by its text.
type MessageHit struct {
	ID          uuid.UUID `json:"id"`
	ChannelID   uuid.UUID `json:"channel_id"`
	ChannelKind string    `json:"channel_kind"`
	Sender      *Sender   `json:"sender"`
	Mine        bool      `json:"mine"`
	CreatedAt   time.Time `json:"created_at"`
	Excerpt     Highlight `json:"excerpt"`
	File        *File     `json:"file"`
}

// FileHit is a message found by its attachment's name.
type FileHit struct {
	MessageID   uuid.UUID `json:"message_id"`
	ChannelID   uuid.UUID `json:"channel_id"`
	ChannelKind string    `json:"channel_kind"`
	Sender      *Sender   `json:"sender"`
	CreatedAt   time.Time `json:"created_at"`
	File        File      `json:"file"`
	Name        Highlight `json:"name"`
}

// PersonHit is a person found by name.
type PersonHit struct {
	ID   uuid.UUID `json:"id"`
	Name Highlight `json:"name"`
	// AltName is the version of the name not shown, highlighted too, or
	// null (docs/plans/NAMES.md decision 9): a hit on it is explained.
	AltName *Highlight `json:"alt_name"`
	Role    string     `json:"role"`
	// DMChannelID is the caller's readable DM with this person, or null.
	DMChannelID *uuid.UUID `json:"dm_channel_id"`
}

// SearchTotals are the counts of each scope, exact up to 1000 (Capped says
// a 1000 cap cut a list); All is their sum.
type SearchTotals struct {
	All      int  `json:"all"`
	Messages int  `json:"messages"`
	People   int  `json:"people"`
	Files    int  `json:"files"`
	Capped   bool `json:"capped"`
}

// MessageHits and FileHits are a ranked, keyset-paginated page; NextCursor
// is passed back as cursor (with the same scope, query and filters).
type MessageHits struct {
	Hits       []MessageHit `json:"hits"`
	More       bool         `json:"more"`
	NextCursor string       `json:"next_cursor"`
}

type FileHits struct {
	Hits       []FileHit `json:"hits"`
	More       bool      `json:"more"`
	NextCursor string    `json:"next_cursor"`
}

// SearchResult answers GET /app/classes/{id}/chat/search.
type SearchResult struct {
	Query string `json:"query"`
	Scope string `json:"scope"`
	// Totals is told with the first page only (null with a cursor).
	Totals   *SearchTotals   `json:"totals"`
	Channels []SearchChannel `json:"channels"`
	Messages *MessageHits    `json:"messages"`
	Files    *FileHits       `json:"files"`
	People   []PersonHit     `json:"people"`
}

func parseTime(qs map[string][]string, name string) (*time.Time, error) {
	v := ""
	if x := qs[name]; len(x) > 0 {
		v = x[0]
	}
	if v == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return nil, httpx.BadRequest("bad_period", name+" must be an RFC 3339 time")
	}
	return &t, nil
}

func limitOf(v string, def, max int) (int, error) {
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > max {
		return 0, httpx.BadRequest("bad_limit", "limit must be between 1 and "+strconv.Itoa(max))
	}
	return n, nil
}

// likePattern is the folded query as a LIKE pattern matching anywhere, its
// \, % and _ made ordinary characters.
func likePattern(fq string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(fq) + "%"
}

type cursorKey struct {
	rank int32
	id   uuid.UUID
}

func parseCursor(v string) (*cursorKey, error) {
	if v == "" {
		return nil, nil
	}
	r, id, ok := strings.Cut(v, ".")
	n, err := strconv.Atoi(r)
	u, err2 := uuid.Parse(id)
	if !ok || err != nil || err2 != nil || n < 0 || n > 3 {
		return nil, httpx.BadRequest("bad_cursor", "invalid cursor")
	}
	return &cursorKey{int32(n), u}, nil
}

func (c cursorKey) String() string { return strconv.Itoa(int(c.rank)) + "." + c.id.String() }

// The search's bounds.
const (
	// SearchChannelCap is a channel's candidates (its hits among the window).
	SearchChannelCap = 1001
	// SearchTotalCap is what a scope counts and ranks at most (the newest
	// matches).
	SearchTotalCap = 1000
)

// SearchWindow is how many of a channel's newest live messages (and, for the
// file search, attachments) are searched. A variable only so a test can
// lower it; production never changes it.
var SearchWindow = 2000

// candidate is a match before its page is read: a message (or the message of
// a file), its channel and rank.
type candidate struct {
	id      uuid.UUID
	channel uuid.UUID
	rank    int32
}

// found is a scope's candidates: the newest SearchTotalCap of them and the
// matches per channel (each capped at SearchTotalCap); capped says a cap cut a
// list.
type found struct {
	list    []candidate
	perChan map[uuid.UUID]int
	capped  bool
}

func newFound(cs []candidate) found {
	f := found{perChan: map[uuid.UUID]int{}}
	// Newest first; a channel keeps its newest SearchChannelCap.
	sort.Slice(cs, func(i, j int) bool { return cs[i].id.String() > cs[j].id.String() })
	kept := cs[:0:0]
	seen := map[uuid.UUID]int{}
	for _, c := range cs {
		if seen[c.channel] >= SearchChannelCap {
			continue
		}
		seen[c.channel]++
		kept = append(kept, c)
	}
	cs = kept
	for ch, n := range seen {
		if n > SearchTotalCap {
			n, f.capped = SearchTotalCap, true
		}
		f.perChan[ch] = n
	}
	if len(cs) > SearchTotalCap {
		cs, f.capped = cs[:SearchTotalCap], true
	}
	f.list = cs
	return f
}

func (f found) total() int { return len(f.list) }

// page returns up to lim+1 candidates after the cursor in rank order (rank,
// then newest first): the extra one says there is more.
func (f found) page(cur *cursorKey, lim int) []candidate {
	cs := append([]candidate(nil), f.list...)
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].rank != cs[j].rank {
			return cs[i].rank < cs[j].rank
		}
		return cs[i].id.String() > cs[j].id.String()
	})
	if cur != nil {
		i := 0
		for i < len(cs) && !(cs[i].rank > cur.rank || (cs[i].rank == cur.rank && cs[i].id.String() < cur.id.String())) {
			i++
		}
		cs = cs[i:]
	}
	if len(cs) > lim+1 {
		cs = cs[:lim+1]
	}
	return cs
}

// coverage is what a channel's search covered: the window's size, its oldest
// message's time, and whether the channel has live messages older than it.
type coverage struct {
	n        int
	from     time.Time
	hasOlder bool
}

type filters struct {
	from         *uuid.UUID
	since, until *time.Time
}

// messageCandidates finds the matching messages among the newest
// SearchWindow messages of each channel, with each channel's coverage, in one
// statement (ChatSearchMessageWindow).
func messageCandidates(ctx context.Context, q *dbq.Queries, org uuid.UUID, ids []uuid.UUID, fq, pattern string, fl filters) (found, map[uuid.UUID]coverage, error) {
	rows, err := q.ChatSearchMessageWindow(ctx, dbq.ChatSearchMessageWindowParams{Channels: ids, OrgID: org, Win: int32(SearchWindow), WinPlusOne: int32(SearchWindow + 1), Q: fq, Pattern: pattern, FromID: fl.from, Since: fl.since, Until: fl.until})
	if err != nil {
		return found{}, nil, err
	}
	var cs []candidate
	cov := map[uuid.UUID]coverage{}
	for _, r := range rows {
		if r.ID == uuid.Nil {
			cov[r.ChannelID] = coverage{n: int(r.N), from: r.OldestAt, hasOlder: r.HasOlder}
			continue
		}
		cs = append(cs, candidate{r.ID, r.ChannelID, r.Rank})
	}
	return newFound(cs), cov, nil
}

func fileCandidates(ctx context.Context, q *dbq.Queries, org uuid.UUID, ids []uuid.UUID, fq, pattern string, fl filters) (found, error) {
	rows, err := q.ChatSearchFileCandidates(ctx, dbq.ChatSearchFileCandidatesParams{Channels: ids, Q: fq, OrgID: org, Win: int32(SearchWindow), Pattern: pattern, FromID: fl.from, Since: fl.since, Until: fl.until})
	if err != nil {
		return found{}, err
	}
	cs := make([]candidate, 0, len(rows))
	for _, r := range rows {
		cs = append(cs, candidate{r.ID, r.ChannelID, r.Rank})
	}
	return newFound(cs), nil
}

// search answers GET /app/classes/{id}/chat/search?q=&scope=&from=&since=&until=&channel=&cursor=&limit=.
// See the spec for the contract.
func (s *Service) search(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := s.chatClass(r, q, a, id)
	if err != nil {
		return err
	}
	if !x.IsOwner && !x.ChatClassEnabled && !x.ChatDmEnabled {
		return errDisabled()
	}
	qs := r.URL.Query()
	raw := strings.TrimSpace(qs.Get("q"))
	if raw == "" {
		return httpx.BadRequest("missing_query", "q is required")
	}
	if len([]rune(raw)) > MaxQueryRunes {
		return httpx.BadRequest("query_too_long", "q is at most 100 characters")
	}
	ctx := r.Context()
	fq, err := q.ChatFoldQuery(ctx, raw)
	if err != nil {
		return err
	}
	if len([]rune(fq)) < MinQueryRunes {
		return httpx.BadRequest("query_too_short", "q is at least 2 characters")
	}
	scope := qs.Get("scope")
	switch scope {
	case "":
		scope = ScopeAll
	case ScopeAll, ScopeMessages, ScopePeople, ScopeFiles:
	default:
		return httpx.BadRequest("bad_scope", "scope is all, messages, people or files")
	}
	lim, err := limitOf(qs.Get("limit"), SearchPageSize, MaxSearchLimit)
	if err != nil {
		return err
	}
	var from, channel *uuid.UUID
	for name, dst := range map[string]**uuid.UUID{"from": &from, "channel": &channel} {
		if v := qs.Get(name); v != "" {
			u, err := uuid.Parse(v)
			if err != nil {
				return httpx.BadRequest("bad_"+name, name+" must be an id")
			}
			*dst = &u
		}
	}
	since, err := parseTime(qs, "since")
	if err != nil {
		return err
	}
	until, err := parseTime(qs, "until")
	if err != nil {
		return err
	}
	if since != nil && until != nil && !since.Before(*until) {
		return httpx.BadRequest("bad_period", "since must be before until")
	}
	cur, err := parseCursor(qs.Get("cursor"))
	if err != nil {
		return err
	}
	if cur != nil && scope != ScopeMessages && scope != ScopeFiles {
		return httpx.BadRequest("bad_cursor", "cursor needs scope messages or files")
	}

	chans, err := q.ChatSearchChannels(ctx, dbq.ChatSearchChannelsParams{ClassID: &x.ID, OrgID: a.ActiveOrgID, AccountID: a.AccountID})
	if err != nil {
		return err
	}
	kinds := map[uuid.UUID]dbq.ChatSearchChannelsRow{}
	ids := make([]uuid.UUID, 0, len(chans))
	for _, c := range chans {
		kinds[c.ID] = c
		ids = append(ids, c.ID)
	}
	if channel != nil {
		if _, ok := kinds[*channel]; !ok {
			// As access(): 404 for a channel the caller may not read,
			// 403 chat_disabled for a student's channel whose switch is off.
			ch, err := s.access(r, q, a, *channel)
			if err != nil {
				return err
			}
			// Readable by access() yet not in this class's set: not here.
			_ = ch
			return httpx.NotFound("not_found")
		}
		ids = []uuid.UUID{*channel}
	}
	first := cur == nil
	out := SearchResult{Query: raw, Scope: scope, Channels: []SearchChannel{}}
	pattern := likePattern(fq)
	org := a.ActiveOrgID
	fl := filters{from, since, until}

	// The people the caller has a readable DM with: a student's is the
	// professor, the owner's are the DMs' students; never the caller.
	dmWith := map[uuid.UUID]uuid.UUID{}
	for _, id := range ids {
		k := kinds[id]
		if k.Kind != KindDM {
			continue
		}
		if x.IsOwner && k.MemberAccountID != nil {
			dmWith[*k.MemberAccountID] = id
		} else if !x.IsOwner {
			dmWith[x.OwnerID] = id
		}
	}
	delete(dmWith, a.AccountID)
	dmPeople := make([]uuid.UUID, 0, len(dmWith))
	for p := range dmWith {
		dmPeople = append(dmPeople, p)
	}

	// Counts and conversations are told with the first page only; a later
	// page needs only its own scope's candidates.
	var msgs, fls found
	var cov map[uuid.UUID]coverage
	if first || scope == ScopeMessages {
		if msgs, cov, err = messageCandidates(ctx, q, org, ids, fq, pattern, fl); err != nil {
			return err
		}
	}
	if first || scope == ScopeFiles {
		if fls, err = fileCandidates(ctx, q, org, ids, fq, pattern, fl); err != nil {
			return err
		}
	}
	var people []dbq.ChatSearchPeopleRow
	if first {
		nPeople, err := q.ChatSearchPeopleCount(ctx, dbq.ChatSearchPeopleCountParams{OrgID: &org, ClassID: x.ID, Channels: ids, Pattern: pattern, DmPeople: dmPeople})
		if err != nil {
			return err
		}
		t := SearchTotals{Messages: msgs.total(), Files: fls.total(), People: int(nPeople), Capped: msgs.capped || fls.capped}
		if t.People > SearchTotalCap {
			t.People, t.Capped = SearchTotalCap, true
		}
		t.All = t.Messages + t.Files + t.People
		out.Totals = &t
		for _, id := range ids {
			k := kinds[id]
			sc := SearchChannel{ID: k.ID, Kind: k.Kind, MemberID: k.MemberID, Matches: msgs.perChan[id]}
			if k.Kind == KindDM {
				sc.MemberName = k.MemberName
			}
			if c, ok := cov[id]; ok {
				from := c.from
				sc.SearchedFrom, sc.Partial = &from, c.hasOlder
			}
			out.Channels = append(out.Channels, sc)
		}
		if scope == ScopeAll || scope == ScopePeople {
			people, err = q.ChatSearchPeople(ctx, dbq.ChatSearchPeopleParams{Q: fq, OrgID: &org, ClassID: x.ID, Channels: ids, Pattern: pattern, DmPeople: dmPeople, Lim: int32(lim)})
			if err != nil {
				return err
			}
		}
	}

	var msgPage, filePage []candidate
	if scope == ScopeAll || scope == ScopeMessages {
		msgPage = msgs.page(cur, lim)
	}
	if scope == ScopeAll || scope == ScopeFiles {
		filePage = fls.page(cur, lim)
	}
	msgMore, fileMore := len(msgPage) > lim, len(filePage) > lim
	if msgMore {
		msgPage = msgPage[:lim]
	}
	if fileMore {
		filePage = filePage[:lim]
	}
	idsOf := func(cs []candidate) []uuid.UUID {
		out := make([]uuid.UUID, 0, len(cs))
		for _, c := range cs {
			out = append(out, c.id)
		}
		return out
	}
	var msgRows []dbq.ChatSearchMessagesByIDRow
	var fileRows []dbq.ChatSearchFilesByIDRow
	if len(msgPage) > 0 {
		if msgRows, err = q.ChatSearchMessagesByID(ctx, dbq.ChatSearchMessagesByIDParams{OrgID: org, Channels: ids, Ids: idsOf(msgPage)}); err != nil {
			return err
		}
	}
	if len(filePage) > 0 {
		if fileRows, err = q.ChatSearchFilesByID(ctx, dbq.ChatSearchFilesByIDParams{OrgID: org, Channels: ids, Ids: idsOf(filePage)}); err != nil {
			return err
		}
	}
	hl := &highlighter{ctx: ctx, q: q, fq: []rune(fq)}
	for _, m := range msgRows {
		hl.add(m.Body)
	}
	for _, f := range fileRows {
		hl.add(f.FileName)
	}
	for _, p := range people {
		hl.add(p.Name)
		hl.add(p.AltName)
	}
	if err := hl.load(); err != nil {
		return err
	}
	sender := func(id *uuid.UUID, name string, kind *string) *Sender {
		if id != nil && name != "" && kind != nil {
			return &Sender{*id, name, *kind}
		}
		return nil
	}
	if scope == ScopeAll || scope == ScopeMessages {
		byID := map[uuid.UUID]dbq.ChatSearchMessagesByIDRow{}
		for _, m := range msgRows {
			byID[m.ID] = m
		}
		mh := &MessageHits{Hits: []MessageHit{}, More: msgMore}
		for _, c := range msgPage {
			m, ok := byID[c.id]
			if !ok {
				continue // deleted since the candidates were read
			}
			h := MessageHit{ID: m.ID, ChannelID: m.ChannelID, ChannelKind: kinds[m.ChannelID].Kind, Sender: sender(m.SenderID, m.SenderName, m.SenderKind),
				CreatedAt: m.CreatedAt, Excerpt: hl.cut(m.Body, excerptWidth)}
			h.Mine = h.Sender != nil && h.Sender.ID == a.AccountID
			if m.FileID != nil && m.FileName != nil && m.FileMime != nil && m.FileSize != nil {
				h.File = &File{*m.FileID, *m.FileName, *m.FileMime, *m.FileSize}
			}
			mh.Hits = append(mh.Hits, h)
		}
		if msgMore && len(msgPage) > 0 {
			last := msgPage[len(msgPage)-1]
			mh.NextCursor = cursorKey{last.rank, last.id}.String()
		}
		out.Messages = mh
	}
	if scope == ScopeAll || scope == ScopeFiles {
		byID := map[uuid.UUID]dbq.ChatSearchFilesByIDRow{}
		for _, f := range fileRows {
			byID[f.ID] = f
		}
		fh := &FileHits{Hits: []FileHit{}, More: fileMore}
		for _, c := range filePage {
			f, ok := byID[c.id]
			if !ok {
				continue
			}
			fh.Hits = append(fh.Hits, FileHit{MessageID: f.ID, ChannelID: f.ChannelID, ChannelKind: kinds[f.ChannelID].Kind, Sender: sender(f.SenderID, f.SenderName, f.SenderKind),
				CreatedAt: f.CreatedAt, File: File{f.FileID, f.FileName, f.FileMime, f.FileSize}, Name: hl.cut(f.FileName, maxHighlightLen)})
		}
		if fileMore && len(filePage) > 0 {
			last := filePage[len(filePage)-1]
			fh.NextCursor = cursorKey{last.rank, last.id}.String()
		}
		out.Files = fh
	}
	if first && (scope == ScopeAll || scope == ScopePeople) {
		out.People = []PersonHit{}
		for _, p := range people {
			ph := PersonHit{ID: p.ID, Name: hl.cut(p.Name, maxHighlightLen), Role: p.Kind}
			if p.AltName != "" {
				alt := hl.cut(p.AltName, maxHighlightLen)
				ph.AltName = &alt
			}
			if ch, ok := dmWith[p.ID]; ok {
				c := ch
				ph.DMChannelID = &c
			}
			out.People = append(out.People, ph)
		}
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// highlighter places the folded query in original texts. app_fold changes
// text character by character (accents and marks dropped, ligatures
// expanded, white space collapsed), so each distinct character is folded by
// the database once (ChatFoldChars; the answers are kept for the process, a
// character's fold never changes) and a text's match is mapped back to its
// own characters.
type highlighter struct {
	ctx   context.Context
	q     *dbq.Queries
	fq    []rune
	texts []string
	// local holds this request's folds, so a full process cache never
	// leaves a character at its identity fold.
	local map[rune]foldedChar
}

type foldedChar struct {
	to    []rune
	space bool
}

// foldCache holds the folds of the characters seen, at most foldCacheMax of
// them (a flood of rare characters cannot grow it).
var (
	foldCache    sync.Map // rune -> foldedChar
	foldCacheLen atomic.Int64
)

const foldCacheMax = 20000

func (h *highlighter) add(t string) { h.texts = append(h.texts, t) }

func (h *highlighter) lookup(r rune) foldedChar {
	if v, ok := h.local[r]; ok {
		return v
	}
	if v, ok := foldCache.Load(r); ok {
		return v.(foldedChar)
	}
	return foldedChar{to: []rune{r}}
}

// load folds the characters of the texts the cache does not know yet; a
// request whose characters are all known asks nothing.
func (h *highlighter) load() error {
	h.local = map[rune]foldedChar{}
	seen := map[rune]bool{}
	var chars []string
	for _, t := range h.texts {
		for _, r := range t {
			if seen[r] {
				continue
			}
			seen[r] = true
			if _, ok := foldCache.Load(r); !ok {
				chars = append(chars, string(r))
			}
		}
	}
	if len(chars) == 0 {
		return nil
	}
	rows, err := h.q.ChatFoldChars(h.ctx, chars)
	if err != nil {
		return err
	}
	for _, r := range rows {
		c := []rune(r.Ch)
		if len(c) != 1 {
			continue
		}
		fc := foldedChar{to: []rune(r.Folded), space: r.IsSpace}
		h.local[c[0]] = fc
		if foldCacheLen.Load() < foldCacheMax {
			if _, loaded := foldCache.LoadOrStore(c[0], fc); !loaded {
				foldCacheLen.Add(1)
			}
		}
	}
	return nil
}

// match returns the ranges of the folded query in text, as rune offsets of
// text, end exclusive.
func (h *highlighter) match(text []rune) [][2]int {
	var folded []rune
	var orig []int
	pend, pendAt := false, 0
	for i, r := range text {
		f := h.lookup(r)
		if f.space {
			if !pend && len(folded) > 0 {
				pend, pendAt = true, i
			}
			continue
		}
		if len(f.to) == 0 {
			continue
		}
		if pend {
			folded, orig = append(folded, ' '), append(orig, pendAt)
			pend = false
		}
		for _, fr := range f.to {
			folded, orig = append(folded, fr), append(orig, i)
		}
	}
	var out [][2]int
	n := len(h.fq)
	for i := 0; n > 0 && i+n <= len(folded); {
		if string(folded[i:i+n]) == string(h.fq) {
			// The match ends after the characters that fold to nothing (marks,
			// combining accents) following its last one.
			end := orig[i+n-1] + 1
			for end < len(text) {
				if f := h.lookup(text[end]); f.space || len(f.to) > 0 {
					break
				}
				end++
			}
			out = append(out, [2]int{orig[i], end})
			i += n
		} else {
			i++
		}
	}
	return out
}

// cut returns text cut to width characters around its first match, with its
// matches in UTF-16 units of the cut text.
func (h *highlighter) cut(text string, width int) Highlight {
	rs := []rune(text)
	ms := h.match(rs)
	start := 0
	if len(ms) > 0 && ms[0][0] > excerptLead {
		start = ms[0][0] - excerptLead
	}
	if start+width > len(rs) {
		start = len(rs) - width
		if start < 0 {
			start = 0
		}
	}
	end := start + width
	if end > len(rs) {
		end = len(rs)
	}
	out := Highlight{Text: string(rs[start:end]), CutStart: start > 0, CutEnd: end < len(rs), Matches: []Span{}}
	// u16[i] is the UTF-16 offset of rune start+i in the cut text.
	u16 := make([]int, 0, end-start+1)
	n := 0
	for _, r := range rs[start:end] {
		u16 = append(u16, n)
		n += len(utf16.Encode([]rune{r}))
	}
	u16 = append(u16, n)
	for _, m := range ms {
		if m[0] >= start && m[1] <= end {
			out.Matches = append(out.Matches, Span{u16[m[0]-start], u16[m[1]-start]})
		}
	}
	return out
}

// window answers GET /app/chat/channels/{id}/around/{messageId}?limit=: the
// messages around a message so the thread can scroll to it. limit is the
// count on each side (1 to 25, default 10). Same message shape as the page
// (reactions, reply_to, pin, answer), newest first like the default read:
// {messages, more, more_after, target}. more says older messages exist (the
// next ?before= is the last one's id), more_after that newer ones do (?after=
// the first one's id). A deleted target is a tombstone in the window, as in
// the thread. 404 when the channel is not readable or the message is not
// in it.
func (s *Service) window(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	target, err := uuid.Parse(r.PathValue("messageId"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	ch, err := s.access(r, q, a, id)
	if err != nil {
		return err
	}
	side, err := limitOf(r.URL.Query().Get("limit"), defaultWindow, maxWindowSide)
	if err != nil {
		return err
	}
	out, moreOlder, moreNewer, err := windowAround(r.Context(), q, a, ch, target, side)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"messages": out, "more": moreOlder, "more_after": moreNewer, "target": target})
}

// windowAround reads side messages on each side of target in channel ch
// and target itself, newest first, with their reactions; the report review
// (UX3-T04s) shares it with the jump. 404 when target is not in ch.
func windowAround(ctx context.Context, q *dbq.Queries, a auth.Actor, ch dbq.ChatChannelRow, target uuid.UUID, side int) ([]Message, bool, bool, error) {
	t, err := q.GetChatMessage(ctx, dbq.GetChatMessageParams{ID: target, OrgID: a.ActiveOrgID})
	if err != nil {
		return nil, false, false, noRows(err)
	}
	if t.ChannelID != ch.ID {
		return nil, false, false, httpx.NotFound("not_found")
	}
	older, err := q.ChatMessagesBefore(ctx, dbq.ChatMessagesBeforeParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID, Before: &target, Lim: int32(side + 1)})
	if err != nil {
		return nil, false, false, err
	}
	newer, err := q.ChatMessagesAfter(ctx, dbq.ChatMessagesAfterParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID, After: target, Lim: int32(side + 1)})
	if err != nil {
		return nil, false, false, err
	}
	moreOlder, moreNewer := len(older) > side, len(newer) > side
	if moreOlder {
		older = older[:side]
	}
	if moreNewer {
		newer = newer[:side]
	}
	out := make([]Message, 0, len(older)+len(newer)+1)
	for i := len(newer) - 1; i >= 0; i-- {
		out = append(out, message(a, dbq.GetChatMessageRow(newer[i])))
	}
	out = append(out, message(a, t))
	for _, x := range older {
		out = append(out, message(a, dbq.GetChatMessageRow(x)))
	}
	if err := attachReactions(ctx, q, a, out); err != nil {
		return nil, false, false, err
	}
	return out, moreOlder, moreNewer, nil
}

// SharedFile is an attachment shared in a channel.
type SharedFile struct {
	MessageID uuid.UUID `json:"message_id"`
	File      File      `json:"file"`
	Sender    *Sender   `json:"sender"`
	CreatedAt time.Time `json:"created_at"`
}

// sharedFiles answers GET /app/chat/channels/{id}/files?before=&limit=:
// {files, more}. The live messages' attachments, newest first, keyset on the
// message id (before; limit 1 to 50, default 50). The bytes are read through
// GET /app/files/{id}, whose rules are unchanged.
func (s *Service) sharedFiles(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	ch, err := s.access(r, q, a, id)
	if err != nil {
		return err
	}
	qs := r.URL.Query()
	lim, err := limitOf(qs.Get("limit"), PageSize, PageSize)
	if err != nil {
		return err
	}
	var before *uuid.UUID
	if v := qs.Get("before"); v != "" {
		u, err := uuid.Parse(v)
		if err != nil {
			return httpx.BadRequest("bad_cursor", "invalid cursor")
		}
		before = &u
	}
	rows, err := q.ChatChannelFiles(r.Context(), dbq.ChatChannelFilesParams{ChannelID: ch.ID, OrgID: a.ActiveOrgID, Before: before, Lim: int32(lim + 1)})
	if err != nil {
		return err
	}
	more := len(rows) > lim
	if more {
		rows = rows[:lim]
	}
	out := make([]SharedFile, 0, len(rows))
	for _, f := range rows {
		sf := SharedFile{MessageID: f.MessageID, File: File{f.FileID, f.FileName, f.FileMime, f.FileSize}, CreatedAt: f.CreatedAt}
		if f.SenderID != nil && f.SenderName != "" && f.SenderKind != nil {
			sf.Sender = &Sender{*f.SenderID, f.SenderName, *f.SenderKind}
		}
		out = append(out, sf)
	}
	return httpx.JSON(w, http.StatusOK, map[string]any{"files": out, "more": more})
}
