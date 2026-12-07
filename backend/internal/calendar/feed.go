package calendar

// The iCal feed (M7-T05b): a secret URL per account, GET /cal/{token}.ics,
// read with no cookie by a calendar app. The account shows, creates or
// regenerates, and turns off its feed under /app/me/calendar/feed; only the
// SHA-256 of the token is stored, so the URL is shown once, in the answer
// that creates it. Spec: docs/specs/calendar.md (T05b).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

const (
	// FeedPast and FeedAhead are the feed's window around now.
	FeedPast  = 14 * 24 * time.Hour
	FeedAhead = 90 * 24 * time.Hour
	// DefaultFeedPerHour is the reads of one feed URL per hour.
	DefaultFeedPerHour = 60
	// DefaultFeedPerIPHour is the reads of any feed URL per client IP per
	// hour: generous (a household or a school's NAT with many calendars
	// never reaches it), it bounds the token lookups of one client.
	DefaultFeedPerIPHour = 300
	// feedCache lets a client (or a calendar app's fetcher) keep the feed
	// 15 minutes.
	feedCache = "private, max-age=900"
	// tokenLen is a token's length: 32 bytes in unpadded URL-safe base64.
	tokenLen = 43
)

// FeedConfig is what the feed needs besides the pool.
type FeedConfig struct {
	// BaseURL is the site's address (PUBLIC_BASE_URL): the feed's URL and
	// its links back to the web pages.
	BaseURL string
	// PerHour bounds the reads of one feed URL per hour
	// (CALENDAR_FEED_RATE_PER_HOUR); 0 is DefaultFeedPerHour.
	PerHour int
	// PerIPHour bounds the reads of /cal/ per client IP per hour, before
	// any lookup (CALENDAR_FEED_IP_RATE_PER_HOUR); 0 is DefaultFeedPerIPHour.
	PerIPHour int
	// TrustProxyHeaders: the client IP from X-Real-IP (behind the web nginx).
	TrustProxyHeaders bool
}

// WithFeed sets the feed's configuration.
func (s *Service) WithFeed(c FeedConfig) *Service {
	if c.PerHour <= 0 {
		c.PerHour = DefaultFeedPerHour
	}
	if c.PerIPHour <= 0 {
		c.PerIPHour = DefaultFeedPerIPHour
	}
	s.baseURL = strings.TrimRight(c.BaseURL, "/")
	s.feedLimiter = auth.NewLimiter(c.PerHour, time.Hour)
	s.feedIPLimiter = auth.NewLimiter(c.PerIPHour, time.Hour)
	s.trustProxy = c.TrustProxyHeaders
	return s
}

// feedRoutes registers the account's feed routes and the public feed.
func (s *Service) feedRoutes(reg *authz.Registry) {
	reg.Handle("GET /app/me/calendar/feed", authz.Academic, s.feedStatus)
	reg.Handle("POST /app/me/calendar/feed", authz.Academic, s.feedCreate)
	reg.Handle("DELETE /app/me/calendar/feed", authz.Academic, s.feedDelete)
	// No session: the token in the path is the credential. The mux needs a
	// whole segment, so the handler takes the ".ics" off itself.
	reg.Handle("GET /cal/{file}", authz.Public, s.feed)
}

// FeedState is the account's feed: null when it has none.
type FeedState struct {
	CreatedAt time.Time `json:"created_at"`
}

func newFeedToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, feedHash(token), nil
}

func feedHash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// feedURL is the URL of token's feed.
func (s *Service) feedURL(token string) string { return s.baseURL + "/cal/" + token + ".ics" }

// ownFeed runs h on the actor's own row (AccountData: never another's), in
// its scope; read-only for reads (under impersonation the registry refuses
// the writes first).
func (s *Service) ownFeed(act authz.Action, h func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.AccountData, AccountID: a.AccountID}, act); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, dbq.New(tx)) })
	}
}

func currentFeed(ctx context.Context, q *dbq.Queries, account uuid.UUID) (*FeedState, error) {
	at, err := q.GetCalendarFeed(ctx, account)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &FeedState{CreatedAt: at}, nil
}

// feedAudit writes a feed event: in the student's org, or with no org for
// a professor (the feed spans their orgs).
func feedAudit(ctx context.Context, q *dbq.Queries, a auth.Actor, action string, meta map[string]any) error {
	if a.Kind == db.RoleStudent {
		return audit.Org(ctx, q, a, a.ActiveOrgID, action, "account", a.AccountID, meta)
	}
	return audit.Platform(ctx, q, a, action, "account", a.AccountID, meta)
}

// feedStatus answers GET /app/me/calendar/feed: {feed: null | {created_at}}
// (never the URL: only its hash is kept).
func (s *Service) feedStatus(w http.ResponseWriter, r *http.Request) error {
	return s.ownFeed(authz.Read, func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		f, err := currentFeed(r.Context(), q, a.AccountID)
		if err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"feed": f})
	})(w, r)
}

// feedCreate answers POST /app/me/calendar/feed: a new token (replacing the
// old one, whose URL stops at once), {feed: {created_at}, url, replaced};
// the URL is in this answer only. Audited calendar.feed_created {replaced}.
func (s *Service) feedCreate(w http.ResponseWriter, r *http.Request) error {
	return s.ownFeed(authz.Create, func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		ctx := r.Context()
		token, hash, err := newFeedToken()
		if err != nil {
			return err
		}
		old, err := q.DeleteCalendarFeed(ctx, a.AccountID)
		if err != nil {
			return err
		}
		at, err := q.CreateCalendarFeed(ctx, dbq.CreateCalendarFeedParams{AccountID: a.AccountID, TokenHash: hash, CreatedAt: s.now().UTC()})
		if err != nil {
			return err
		}
		if err := feedAudit(ctx, q, a, "calendar.feed_created", map[string]any{"replaced": old > 0}); err != nil {
			return err
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"feed": FeedState{CreatedAt: at}, "url": s.feedURL(token), "replaced": old > 0})
	})(w, r)
}

// feedDelete answers DELETE /app/me/calendar/feed: the feed turned off
// (its URL stops at once), {feed: null}; audited calendar.feed_revoked when
// there was one.
func (s *Service) feedDelete(w http.ResponseWriter, r *http.Request) error {
	return s.ownFeed(authz.Delete, func(w http.ResponseWriter, r *http.Request, a auth.Actor, q *dbq.Queries) error {
		n, err := q.DeleteCalendarFeed(r.Context(), a.AccountID)
		if err != nil {
			return err
		}
		if n > 0 {
			if err := feedAudit(r.Context(), q, a, "calendar.feed_revoked", nil); err != nil {
				return err
			}
		}
		return httpx.JSON(w, http.StatusOK, map[string]any{"feed": nil})
	})(w, r)
}

// feedAccount is whom a feed token belongs to.
type feedAccount struct {
	id     uuid.UUID
	kind   string
	org    *uuid.UUID
	locale string
}

// wellFormed: 43 characters of URL-safe base64 decoding to 32 bytes.
func wellFormed(token string) bool {
	if len(token) != tokenLen {
		return false
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	return err == nil && len(b) == 32
}

// feed answers GET /cal/{token}.ics: the account's items over now - 14
// days to now + 90 days as iCalendar. Past the per-IP limit: 429, before
// anything else. A malformed or unknown token, or the account no longer
// active: the same 404. Past the per-token limit: 429.
func (s *Service) feed(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	ipKey := "unknown"
	if ip, ok := auth.ClientIP(r, s.trustProxy); ok {
		ipKey = auth.LimitKey(ip)
	}
	if ok, retry := s.feedIPLimiter.Allow(ipKey); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	notFound := httpx.NotFound("not_found")
	token, ok := strings.CutSuffix(r.PathValue("file"), ".ics")
	if !ok || !wellFormed(token) {
		return notFound
	}
	hash := feedHash(token)
	ctx := r.Context()
	var acct feedAccount
	// The lookup comes first: the limiter only keeps keys of real feeds (an
	// unknown token costs one indexed read, never memory).
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT account_id, kind, org_id, locale FROM app_calendar_feed_account($1)`, hash).
			Scan(&acct.id, &acct.kind, &acct.org, &acct.locale)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	if err != nil {
		return err
	}
	if ok, retry := s.feedLimiter.Allow(hex.EncodeToString(hash)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	now := s.now().UTC()
	win := Window{From: now.Add(-FeedPast), To: now.Add(FeedAhead)}
	events, err := s.feedEvents(ctx, acct, win, now)
	if errors.Is(err, errNoFeed) {
		return notFound
	}
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Cache-Control", feedCache)
	w.Header().Set("X-Robots-Tag", "noindex")
	return WriteICS(w, feedLabels(acct.locale).name, now, events)
}

var errNoFeed = errors.New("calendar: no feed for this account kind")

// feedEvents builds a feed's events: a student's own calendar in their org;
// a professor's over every org they are an active member of (the feed has
// no active org), each read in that org's scope. Deduplicated by UID.
func (s *Service) feedEvents(ctx context.Context, acct feedAccount, win Window, now time.Time) ([]Event, error) {
	l := feedLabels(acct.locale)
	seen := map[string]bool{}
	events := []Event{}
	add := func(items []Item, link func(Item) string, professor bool) {
		for _, x := range items {
			e := l.event(x, s.baseURL+link(x), professor)
			if seen[e.UID] {
				continue
			}
			seen[e.UID] = true
			events = append(events, e)
		}
	}
	switch acct.kind {
	case db.RoleStudent:
		if acct.org == nil {
			return nil, errNoFeed
		}
		org := *acct.org
		var items []Item
		err := db.InTx(ctx, s.pool, db.Scope{OrgID: org, AccountID: acct.id, Role: db.RoleStudent, ReadOnly: true}, func(tx pgx.Tx) (err error) {
			items, err = Student(ctx, dbq.New(tx), org, acct.id, win, now)
			return err
		})
		if err != nil {
			return nil, err
		}
		add(items, studentLink, false)
	case db.RoleProfessor:
		var orgs []dbq.ListMyOrgsRow
		err := db.InTx(ctx, s.pool, db.Scope{AccountID: acct.id, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) (err error) {
			orgs, err = dbq.New(tx).ListMyOrgs(ctx, acct.id)
			return err
		})
		if err != nil {
			return nil, err
		}
		for _, o := range orgs {
			var items []Item
			err := db.InTx(ctx, s.pool, db.Scope{OrgID: o.ID, AccountID: acct.id, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) (err error) {
				items, err = Professor(ctx, dbq.New(tx), o.ID, acct.id, win)
				return err
			})
			if err != nil {
				return nil, err
			}
			add(items, professorLink(o.ID), true)
		}
	default:
		return nil, errNoFeed
	}
	// The builders sort per org; a professor's orgs are merged here.
	sort.SliceStable(events, func(i, j int) bool {
		if !events[i].Start.Equal(events[j].Start) {
			return events[i].Start.Before(events[j].Start)
		}
		return events[i].UID < events[j].UID
	})
	return events, nil
}

// studentLink is the web page of a student's item: a lab's own page, an
// office hour the calendar, else the class page.
func studentLink(x Item) string {
	if x.ClassID == nil {
		return "/home/calendar"
	}
	if x.Kind == Lab {
		return "/home/classes/" + x.ClassID.String() + "/labs/" + x.ID.String()
	}
	if x.Kind == PresentationKind {
		return "/home/classes/" + x.ClassID.String() + "?tab=presentations"
	}
	return "/home/classes/" + x.ClassID.String()
}

// professorLink is the web page of a professor's item in org: the quiz,
// assignment or lab editor, a session's class attendance tab, an office
// hour the calendar.
func professorLink(org uuid.UUID) func(Item) string {
	return func(x Item) string {
		if x.ClassID == nil {
			return "/workspace/" + org.String() + "/calendar"
		}
		base := "/workspace/" + org.String() + "/classes/" + x.ClassID.String()
		switch x.Kind {
		case Quiz:
			return base + "/quizzes/" + x.ID.String()
		case Assignment:
			return base + "/assignments/" + x.ID.String()
		case Lab:
			return base + "/labs/" + x.ID.String()
		case PresentationKind:
			return base + "?tab=presentations"
		}
		return base + "?tab=attendance"
	}
}

// labels are the feed's words in one language (fr, or ar).
type labels struct {
	name     string
	kinds    map[string]string
	extended string
}

var feedLabelSets = map[string]labels{
	"fr": {name: "Kourassa · Calendrier", extended: "Prolongé pour vous",
		kinds: map[string]string{Quiz: "Quiz", Assignment: "Devoir", Lab: "TP", Session: "Séance", OfficeHourKind: "Permanence", PresentationKind: "Exposé"}},
	"ar": {name: "Kourassa · التقويم", extended: "ممدَّد لك",
		kinds: map[string]string{Quiz: "اختبار", Assignment: "فرض", Lab: "عمل تطبيقي", Session: "حصة", OfficeHourKind: "ساعات المكتب", PresentationKind: "عرض"}},
}

func feedLabels(locale string) labels {
	if l, ok := feedLabelSets[locale]; ok {
		return l
	}
	return feedLabelSets["fr"]
}

// event is an item as a VEVENT: "Kind · title — class" (a session: its
// group, if any, as its title), the class (and the extension mark) as the
// description. Titles only: no grade, score, other person or Markdown body
// is in an Item. An office hour (UX12-T02s): "Permanence · room", its
// classes as the description, the room as its location, one UID per
// occurrence, busy time in the professor's feed only.
func (l labels) event(x Item, url string, professor bool) Event {
	if x.OfficeHour != nil {
		titles := make([]string, 0, len(x.OfficeHour.Classes))
		for _, c := range x.OfficeHour.Classes {
			titles = append(titles, c.Title)
		}
		return Event{UID: x.Kind + "-" + x.ID.String() + "-" + icsTime(x.Start) + "@kourassa", Summary: l.kinds[x.Kind] + " · " + x.OfficeHour.Room,
			Description: strings.Join(titles, ", "), Location: x.OfficeHour.Room, URL: url, Start: x.Start, End: x.End, Busy: professor}
	}
	title := x.Title
	if x.Kind == Session && x.Group != nil {
		title = x.Group.Name
	}
	summary := l.kinds[x.Kind]
	if title != "" {
		summary += " · " + title
	}
	summary += " — " + x.ClassTitle
	desc := x.ClassTitle
	if x.Extended {
		desc += "\n" + l.extended
	}
	e := Event{UID: x.Kind + "-" + x.ID.String() + "@kourassa", Summary: summary, Description: desc, URL: url,
		Start: x.Start, End: x.End, Busy: x.Kind == Session}
	// A presentation (PR-T01s): its room as the location, busy time.
	if x.Presentation != nil {
		e.Location, e.Busy = x.Presentation.Room, true
	}
	return e
}
