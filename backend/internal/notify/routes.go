package notify

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

const (
	// PageSize is the list's default page; MaxPage bounds it.
	PageSize = 20
	MaxPage  = 50
	// UnreadCap: the unread count stops counting there (the bell shows
	// "99+").
	UnreadCap = 100
)

// Service serves the bell's routes and the prune on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// WithClock replaces the clock (tests).
func (s *Service) WithClock(now func() time.Time) *Service { s.now = now; return s }

// Routes registers the bell's routes: any signed-in account (Self). A
// person reads and marks only their own notifications in their active org.
// The platform admin has none: empty answers. Under impersonation the
// reads work and the marks are refused (403 read_only_impersonation, the
// registry's guard): nothing is marked read.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/notifications", authz.Self, s.run(authz.Read, s.list))
	reg.Handle("GET /app/notifications/unread-count", authz.Self, s.run(authz.Read, s.unreadCount))
	reg.Handle("POST /app/notifications/read-all", authz.Self, s.run(authz.Update, s.readAll))
	reg.Handle("POST /app/notifications/{id}/read", authz.Self, s.run(authz.Update, s.read))
	// The email preferences (M7-T01d1, prefs.go).
	reg.Handle("GET /app/notifications/prefs", authz.Self, s.prefsRun(authz.Read, s.getPrefs))
	reg.Handle("PUT /app/notifications/prefs", authz.Self, s.prefsRun(authz.Update, s.setPref))
}

type handler func(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error

// run checks the actor's own data (a write under impersonation: 403) and
// runs h in the actor's scope (read-only for reads). The platform admin's
// answers are empty without touching the database.
func (s *Service) run(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.AccountData, AccountID: a.AccountID}, act); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		if a.Kind == db.RolePlatformAdmin || a.ActiveOrgID == uuid.Nil {
			return h(w, r, a, nil)
		}
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// Item is one notification as the bell reads it.
type Item struct {
	ID        uuid.UUID       `json:"id"`
	Kind      string          `json:"kind"`
	ClassID   *uuid.UUID      `json:"class_id"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
	ReadAt    *time.Time      `json:"read_at"`
}

// List is a page of the list.
type List struct {
	Notifications []Item `json:"notifications"`
	// Next is the cursor of the following page ("" at the end).
	Next string `json:"next"`
}

func cursor(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.UTC().Format(time.RFC3339Nano) + " " + id.String()))
}

func parseCursor(c string) (*time.Time, *uuid.UUID, error) {
	bad := httpx.BadRequest("bad_cursor", "invalid cursor")
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, nil, bad
	}
	at, id, ok := strings.Cut(string(b), " ")
	if !ok {
		return nil, nil, bad
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return nil, nil, bad
	}
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, nil, bad
	}
	return &t, &u, nil
}

// list answers GET /app/notifications?before=&limit=: the actor's
// notifications in the active org, newest first, limit 1 to 50 (default 20),
// and the next page's cursor.
func (s *Service) list(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	qs := r.URL.Query()
	lim := PageSize
	if l := qs.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > MaxPage {
			return httpx.BadRequest("bad_limit", "limit must be between 1 and 50")
		}
		lim = n
	}
	p := dbq.ListNotificationsParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID, Lim: int32(lim + 1)}
	if c := qs.Get("before"); c != "" {
		var err error
		if p.BeforeAt, p.BeforeID, err = parseCursor(c); err != nil {
			return err
		}
	}
	out := List{Notifications: []Item{}}
	if tx == nil {
		return httpx.JSON(w, http.StatusOK, out)
	}
	rows, err := dbq.New(tx).ListNotifications(r.Context(), p)
	if err != nil {
		return err
	}
	for i, x := range rows {
		if i == lim {
			out.Next = cursor(rows[i-1].CreatedAt, rows[i-1].ID)
			break
		}
		out.Notifications = append(out.Notifications, Item{ID: x.ID, Kind: x.Kind, ClassID: x.ClassID, Payload: x.Payload, CreatedAt: x.CreatedAt, ReadAt: x.ReadAt})
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// unreadCount answers GET /app/notifications/unread-count: {unread}, exact
// up to 100 (100 means "100 or more").
func (s *Service) unreadCount(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var n int32
	if tx != nil {
		var err error
		if n, err = dbq.New(tx).CountUnreadNotifications(r.Context(), dbq.CountUnreadNotificationsParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID, Cap: UnreadCap}); err != nil {
			return err
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]int32{"unread": n})
}

// read answers POST /app/notifications/{id}/read: {marked: 1}, or 0 when it
// was read already. Another person's notification, or one of another org:
// 404. The account's other tabs get notification.read.
func (s *Service) read(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil || tx == nil {
		return httpx.NotFound("not_found")
	}
	ctx := r.Context()
	q := dbq.New(tx)
	key := dbq.MarkNotificationReadParams{ID: id, AccountID: a.AccountID, OrgID: a.ActiveOrgID}
	n, err := q.MarkNotificationRead(ctx, key)
	if err != nil {
		return err
	}
	if n == 0 {
		ok, err := q.NotificationExists(ctx, dbq.NotificationExistsParams(key))
		if err != nil {
			return err
		}
		if !ok {
			return httpx.NotFound("not_found")
		}
	} else if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(a.AccountID), Read, map[string]uuid.UUID{"id": id}); err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"marked": n})
}

// readAll answers POST /app/notifications/read-all: {marked: n}, every
// unread notification of the actor in the active org marked read.
func (s *Service) readAll(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var n int64
	if tx != nil {
		ctx := r.Context()
		var err error
		if n, err = dbq.New(tx).MarkAllNotificationsRead(ctx, dbq.MarkAllNotificationsReadParams{AccountID: a.AccountID, OrgID: a.ActiveOrgID}); err != nil {
			return err
		}
		if n > 0 {
			if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(a.AccountID), Read, map[string]bool{"all": true}); err != nil {
				return err
			}
		}
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"marked": n})
}

// Prune deletes the notifications older than Retention (sweeper task
// notifications.prune), in bounded batches, each its own transaction.
func (s *Service) Prune(ctx context.Context) error {
	before := s.now().Add(-Retention)
	total := 0
	for range pruneRounds {
		var n int32
		if err := db.InTx(ctx, s.pool, db.Scope{}, func(tx pgx.Tx) (err error) {
			n, err = dbq.New(tx).PruneNotifications(ctx, dbq.PruneNotificationsParams{Before: before, Lim: pruneBatch})
			return err
		}); err != nil {
			return err
		}
		total += int(n)
		if n < pruneBatch {
			break
		}
	}
	if total > 0 {
		slog.InfoContext(ctx, "notify: pruned notifications", "count", total)
	}
	return nil
}
