// Package adminhome serves the platform admin's home page (M0-T23): system
// health, pending onboarding, activity counters and recent audit events, in
// one read. Spec: docs/specs/admin-home.md.
package adminhome

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// ChangedEvent goes to every platform admin's user: topic when what the
	// home counts changes (Notify); the page refetches.
	ChangedEvent = "admin.home_changed"
	// CacheTTL is how long the costly aggregates (database size, storage
	// usage) are reused. The counters are read on every request: they are
	// cheap, and an admin.home_changed refetch must see the change.
	CacheTTL = 60 * time.Second
	// ActivityWindow is "this week" for the activity counters.
	ActivityWindow = 7 * 24 * time.Hour
	// Bounds of the lists on the page.
	maxInvites = 10
	maxUsage   = 5
	maxAudit   = 8
)

// Service serves GET /app/admin/home on the request pool.
type Service struct {
	pool        *pgxpool.Pool
	revision    string
	connections func() int
	now         func() time.Time

	mu        sync.Mutex
	storage   *Storage
	cachedAt  time.Time
	measuring chan struct{} // closed when the measurement in flight ends; nil when none
}

// New returns a Service. connections counts the open sockets (Hub.Connections;
// nil reports 0).
func New(pool *pgxpool.Pool, revision string, connections func() int) *Service {
	if connections == nil {
		connections = func() int { return 0 }
	}
	return &Service{pool: pool, revision: revision, connections: connections, now: time.Now}
}

// SetClock replaces the clock (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Routes registers the admin home route.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/admin/home", authz.Platform, s.HandleHome)
}

// Home is the response of GET /app/admin/home.
type Home struct {
	GeneratedAt time.Time     `json:"generated_at"`
	System      System        `json:"system"`
	Onboarding  Onboarding    `json:"onboarding"`
	Activity    Activity      `json:"activity"`
	Audit       []audit.Entry `json:"audit"`
}

// System is the platform's health.
type System struct {
	Revision      string `json:"revision"`
	WSConnections int    `json:"ws_connections"`
	// Backup is null until backups exist (M0-T22, deferred by the owner).
	Backup  *Backup `json:"backup"`
	Storage Storage `json:"storage"`
}

// Backup is the last nightly backup (M0-T22).
type Backup struct {
	At    time.Time `json:"at"`
	Bytes int64     `json:"bytes"`
}

// Storage holds the cached aggregates, measured at MeasuredAt.
type Storage struct {
	MeasuredAt time.Time   `json:"measured_at"`
	DBBytes    int64       `json:"db_bytes"`
	Files      int64       `json:"files"`
	FileBytes  int64       `json:"file_bytes"`
	TopOrgs    []OrgUsage  `json:"top_orgs"`
	TopProfs   []ProfUsage `json:"top_professors"`
}

// OrgUsage is an org's uploaded files.
type OrgUsage struct {
	OrgID   uuid.UUID `json:"org_id"`
	OrgName string    `json:"org_name"`
	Files   int64     `json:"files"`
	Bytes   int64     `json:"bytes"`
}

// ProfUsage is a professor's own uploaded files (org files count for the org).
type ProfUsage struct {
	AccountID   uuid.UUID `json:"account_id"`
	DisplayName string    `json:"display_name"`
	Files       int64     `json:"files"`
	Bytes       int64     `json:"bytes"`
}

// Onboarding is the open invites: counts, and the first maxInvites with
// expired ones first.
type Onboarding struct {
	Pending int64        `json:"pending"`
	Expired int64        `json:"expired"`
	Invites []OpenInvite `json:"invites"`
}

// OpenInvite is an invite neither accepted nor revoked, in an active org.
type OpenInvite struct {
	ID        uuid.UUID `json:"id"`
	OrgID     uuid.UUID `json:"org_id"`
	OrgName   string    `json:"org_name"`
	Email     string    `json:"email"`
	Status    string    `json:"status"` // pending or expired
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
	// OrgTimezone is the org's IANA zone (M7-T09): the expiry is shown in it.
	OrgTimezone string `json:"org_timezone"`
}

// Activity counts what exists: orgs, professors, and (M1-T26) classes,
// students and sessions. Read when the home loads; no push on these (a
// check-in would have to emit to the admins).
type Activity struct {
	Orgs int64 `json:"orgs"`
	// Professors is the active professor accounts; SeenThisWeek those who
	// signed in within ActivityWindow.
	Professors       int64 `json:"professors"`
	SeenThisWeek     int64 `json:"professors_seen_this_week"`
	AcceptedThisWeek int64 `json:"invites_accepted_this_week"`
	// Classes is the classes in use (not archived, their org not archived);
	// Students the active student accounts of active orgs.
	Classes  int64 `json:"classes"`
	Students int64 `json:"students"`
	// SessionsThisWeek is the attendance sessions opened within
	// ActivityWindow; ProfessorsWithoutClass the active professors with no
	// class in use (onboarding: who has not started).
	SessionsThisWeek       int64 `json:"sessions_this_week"`
	ProfessorsWithoutClass int64 `json:"professors_without_class"`
	// M3-T21: the quizzes open now (in active orgs), the quiz attempts
	// started and the grade publications made within ActivityWindow.
	QuizzesOpen          int64 `json:"quizzes_open"`
	AttemptsThisWeek     int64 `json:"attempts_this_week"`
	PublicationsThisWeek int64 `json:"grade_publications_this_week"`
}

// HandleHome answers GET /app/admin/home.
func (s *Service) HandleHome(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Read); err != nil {
		return err
	}
	ctx := r.Context()
	now := s.now()
	storage, err := s.cachedStorage(ctx, a, now)
	if err != nil {
		return err
	}
	out := Home{
		GeneratedAt: now,
		System:      System{Revision: s.revision, WSConnections: s.connections(), Storage: storage},
		Onboarding:  Onboarding{Invites: []OpenInvite{}},
		Audit:       []audit.Entry{},
	}
	scope := a.Scope()
	scope.ReadOnly = true
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		c, err := q.AdminHomeCounts(ctx, dbq.AdminHomeCountsParams{Since: now.Add(-ActivityWindow), Now: now})
		if err != nil {
			return err
		}
		out.Onboarding.Pending, out.Onboarding.Expired = c.InvitesPending, c.InvitesExpired
		m1, err := q.AdminHomeActivity(ctx, now.Add(-ActivityWindow))
		if err != nil {
			return err
		}
		m3, err := q.AdminHomeQuizActivity(ctx, now.Add(-ActivityWindow))
		if err != nil {
			return err
		}
		out.Activity = Activity{Orgs: c.Orgs, Professors: c.Professors, SeenThisWeek: c.ProfessorsSeen, AcceptedThisWeek: c.InvitesAccepted,
			Classes: m1.Classes, Students: m1.Students, SessionsThisWeek: m1.SessionsWeek, ProfessorsWithoutClass: m1.ProfessorsWithoutClass,
			QuizzesOpen: m3.QuizzesOpen, AttemptsThisWeek: m3.AttemptsWeek, PublicationsThisWeek: m3.PublicationsWeek}
		invites, err := q.AdminHomeOpenInvites(ctx, dbq.AdminHomeOpenInvitesParams{Now: now, Lim: maxInvites})
		if err != nil {
			return err
		}
		for _, i := range invites {
			status := "pending"
			if !now.Before(i.ExpiresAt) {
				status = "expired"
			}
			out.Onboarding.Invites = append(out.Onboarding.Invites, OpenInvite{i.ID, i.OrgID, i.OrgName, i.Email, status, i.ExpiresAt, i.CreatedAt, i.OrgTimezone})
		}
		entries, err := q.ListAuditForAdmin(ctx, dbq.ListAuditForAdminParams{Lim: maxAudit})
		for _, e := range entries {
			out.Audit = append(out.Audit, audit.EntryOf(e))
		}
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, out)
}

// cachedStorage returns the storage aggregates, measured again when older
// than CacheTTL. One measurement runs at a time, outside the lock: other
// requests wait for it (or for their own context) rather than repeat it, and
// retry if it failed.
func (s *Service) cachedStorage(ctx context.Context, a auth.Actor, now time.Time) (Storage, error) {
	for {
		s.mu.Lock()
		if s.storage != nil && (now.Sub(s.cachedAt)).Abs() < CacheTTL {
			st := *s.storage
			s.mu.Unlock()
			return st, nil
		}
		if wait := s.measuring; wait != nil {
			s.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return Storage{}, ctx.Err()
			}
		}
		done := make(chan struct{})
		s.measuring = done
		s.mu.Unlock()

		st, err := s.measure(ctx, a, now)
		s.mu.Lock()
		if err == nil {
			s.storage, s.cachedAt = &st, now
		}
		s.measuring = nil
		close(done)
		s.mu.Unlock()
		return st, err
	}
}

// measure reads the storage aggregates in the admin's read-only scope.
func (s *Service) measure(ctx context.Context, a auth.Actor, now time.Time) (Storage, error) {
	st := Storage{MeasuredAt: now, TopOrgs: []OrgUsage{}, TopProfs: []ProfUsage{}}
	scope := a.Scope()
	scope.ReadOnly = true
	err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		var err error
		if st.DBBytes, err = q.DatabaseSize(ctx); err != nil {
			return err
		}
		t, err := q.AdminHomeFileTotals(ctx)
		if err != nil {
			return err
		}
		st.Files, st.FileBytes = t.Files, t.Bytes
		orgs, err := q.AdminHomeTopOrgUsage(ctx, maxUsage)
		if err != nil {
			return err
		}
		for _, o := range orgs {
			st.TopOrgs = append(st.TopOrgs, OrgUsage(o))
		}
		profs, err := q.AdminHomeTopProfessorUsage(ctx, maxUsage)
		for _, p := range profs {
			st.TopProfs = append(st.TopProfs, ProfUsage(p))
		}
		return err
	})
	if err != nil {
		return Storage{}, err
	}
	return st, nil
}

// Notify emits admin.home_changed on every active platform admin's user:
// topic, in tx, the transaction that changes what the home counts (invites
// now; classes and students from M1). The payload says what changed (a
// kind, no IDs). Emit locks each topic until the commit, so call it last in
// the transaction; the topics are taken in sorted order. It must be the
// transaction's only emitter: one that also emits other topics (M1) has to
// take all of them, these included, in one sorted pass instead.
func Notify(ctx context.Context, tx pgx.Tx, kind string) error {
	ids, err := dbq.New(tx).ListPlatformAdminIDs(ctx)
	if err != nil {
		return err
	}
	topics := make([]string, len(ids))
	for i, id := range ids {
		topics[i] = "user:" + id.String()
	}
	slices.Sort(topics)
	for _, t := range topics {
		if _, err := realtime.Emit(ctx, tx, t, ChangedEvent, map[string]string{"kind": kind}); err != nil {
			return err
		}
	}
	return nil
}
