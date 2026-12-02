// Package feedback serves professors' feedback (M1-T24): a professor sends
// the page and app version they are on, a text and an optional screenshot;
// it is stored in their active org, emailed to the platform admins and
// listed for the admin with a "handled" toggle. Students never see it.
// Spec: docs/specs/feedback.md.
package feedback

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/files"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

const (
	maxBody  = 4000
	maxPage  = 500
	pageSize = 50
)

// appSHA is a build revision as the web app reports it: a git sha, "dev"
// or "e2e".
var appSHA = regexp.MustCompile(`^[0-9A-Za-z._-]{0,64}$`)

// Config is what the service needs from the server's configuration.
type Config struct {
	// BaseURL (PUBLIC_BASE_URL) builds the admin link in the email.
	BaseURL string
	// PerHour bounds a professor's feedback per hour (FEEDBACK_RATE_PER_HOUR;
	// 0 is the default, 10).
	PerHour int
}

// Service serves the feedback routes on the request pool.
type Service struct {
	pool    *pgxpool.Pool
	files   *files.Service
	cfg     Config
	limiter *auth.Limiter
}

// New returns a Service; fs checks screenshots in the bucket.
func New(pool *pgxpool.Pool, fs *files.Service, cfg Config) *Service {
	if cfg.PerHour <= 0 {
		cfg.PerHour = 10
	}
	return &Service{pool: pool, files: fs, cfg: cfg, limiter: auth.NewLimiter(cfg.PerHour, time.Hour)}
}

// Routes registers the professor's send and the admin's list and toggle.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("POST /app/feedback", authz.Professor, s.send)
	reg.Handle("GET /app/admin/feedback", authz.Platform, s.list)
	reg.Handle("PUT /app/admin/feedback/{id}/handled", authz.Platform, s.setHandled)
}

type sendBody struct {
	Page   string     `json:"page"`
	AppSHA string     `json:"app_sha"`
	Body   string     `json:"body"`
	FileID *uuid.UUID `json:"file_id"`
}

// send answers POST /app/feedback {page, app_sha, body, file_id?}: 201
// {feedback: {id, created_at}}. The screenshot must be a
// feedback_screenshot file the professor uploaded in the active org.
func (s *Service) send(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Create); err != nil {
		return err
	}
	var in sendBody
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	in.Page, in.Body = strings.TrimSpace(in.Page), strings.TrimSpace(in.Body)
	if in.Body == "" || utf8.RuneCountInString(in.Body) > maxBody {
		return httpx.BadRequest("invalid_body", "the text must be 1 to 4000 characters")
	}
	if in.Page == "" || utf8.RuneCountInString(in.Page) > maxPage || !utf8.ValidString(in.Page) {
		return httpx.BadRequest("invalid_page", "page must be 1 to 500 characters")
	}
	if !appSHA.MatchString(in.AppSHA) {
		return httpx.BadRequest("invalid_app_sha", "app_sha is not a revision")
	}
	key := a.AccountID.String()
	if ok, wait := s.limiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
		return httpx.TooManyRequests()
	}
	fb, err := s.store(r.Context(), a, in)
	if err != nil {
		// Only feedback actually sent counts against the limit.
		s.limiter.Release(key)
		return err
	}
	return httpx.JSON(w, http.StatusCreated, map[string]any{"feedback": map[string]any{"id": fb.ID, "created_at": fb.CreatedAt}})
}

// store checks the screenshot, then records the feedback and queues its
// emails in one transaction.
func (s *Service) store(ctx context.Context, a auth.Actor, in sendBody) (dbq.Feedback, error) {
	var file *dbq.File
	if in.FileID != nil {
		err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
			f, err := dbq.New(tx).GetOrgFile(ctx, dbq.GetOrgFileParams{ID: *in.FileID, OrgID: &a.ActiveOrgID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && (f.Purpose != files.PurposeFeedbackScreenshot || f.OwnerID != a.AccountID)) {
				return httpx.BadRequest("invalid_file_id", "file_id is not a screenshot you uploaded")
			}
			file = &f
			return err
		})
		if err != nil {
			return dbq.Feedback{}, err
		}
		// A round trip to the bucket, outside the transaction.
		if err := s.files.CheckUploaded(ctx, *file); err != nil {
			return dbq.Feedback{}, err
		}
	}
	var fb dbq.Feedback
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if file != nil {
			if err := q.MarkFileUploaded(ctx, dbq.MarkFileUploadedParams{ID: file.ID, OrgID: &a.ActiveOrgID}); err != nil {
				return err
			}
			if _, err := q.AddOrgFileRef(ctx, dbq.AddOrgFileRefParams{ID: file.ID, OrgID: &a.ActiveOrgID, Delta: 1}); err != nil {
				return err
			}
		}
		var err error
		fb, err = q.CreateFeedback(ctx, dbq.CreateFeedbackParams{ID: db.NewID(), OrgID: a.ActiveOrgID, AccountID: a.AccountID,
			Page: in.Page, AppSha: in.AppSHA, Body: in.Body, FileID: in.FileID})
		if err != nil {
			return err
		}
		return s.notify(ctx, tx, q, a, fb)
	})
	return fb, err
}

// notify queues the email to each active platform admin, in the same
// transaction: no feedback, no email.
func (s *Service) notify(ctx context.Context, tx pgx.Tx, q *dbq.Queries, a auth.Actor, fb dbq.Feedback) error {
	org, err := q.GetOrg(ctx, fb.OrgID)
	if err != nil {
		return err
	}
	admins, err := q.PlatformAdminRecipients(ctx)
	if err != nil {
		return err
	}
	if len(admins) == 0 {
		slog.WarnContext(ctx, "feedback: no active platform admin to email", "feedback", fb.ID)
	}
	shot, sha := "no", fb.AppSha
	if fb.FileID != nil {
		shot = "yes"
	}
	if sha == "" {
		sha = "?"
	}
	for _, ad := range admins {
		if _, err := mailer.Enqueue(ctx, tx, mailer.Payload{Template: "feedback", To: ad.Email, Locale: ad.Locale, Data: map[string]string{
			"org": org.Name, "author": mailer.Name(a.DisplayName, a.DisplayNameAr, ad.Locale), "author_email": a.Email, "page": fb.Page, "app_sha": sha, "body": fb.Body,
			"screenshot": shot, "url": s.cfg.BaseURL + "/admin/feedback",
		}}); err != nil {
			return err
		}
	}
	return nil
}

// Item is one feedback in the admin list.
type Item struct {
	ID          uuid.UUID `json:"id"`
	OrgID       uuid.UUID `json:"org_id"`
	OrgName     string    `json:"org_name"`
	AuthorID    uuid.UUID `json:"author_id"`
	AuthorName  string    `json:"author_name"`
	AuthorEmail string    `json:"author_email"`
	Page        string    `json:"page"`
	AppSHA      string    `json:"app_sha"`
	Body        string    `json:"body"`
	// ScreenshotURL is the download route of the screenshot, or empty.
	ScreenshotURL string     `json:"screenshot_url"`
	CreatedAt     time.Time  `json:"created_at"`
	HandledAt     *time.Time `json:"handled_at"`
	// OrgTimezone is the org's IANA zone (M7-T09): the dates are shown in it.
	OrgTimezone string `json:"org_timezone"`
}

func cursor(created time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(created.Format(time.RFC3339Nano) + " " + id.String()))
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

// list answers GET /app/admin/feedback?status=open|all&cursor=: every org's
// feedback, newest first, 50 a page; open (not handled) by default.
func (s *Service) list(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Read); err != nil {
		return err
	}
	p := dbq.ListFeedbackParams{OpenOnly: true, Lim: pageSize + 1}
	switch r.URL.Query().Get("status") {
	case "", "open":
	case "all":
		p.OpenOnly = false
	default:
		return httpx.BadRequest("invalid_status", "status is open or all")
	}
	if c := r.URL.Query().Get("cursor"); c != "" {
		var err error
		if p.BeforeAt, p.BeforeID, err = parseCursor(c); err != nil {
			return err
		}
	}
	scope := a.Scope()
	scope.ReadOnly = true
	var rows []dbq.ListFeedbackRow
	if err := db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) (err error) {
		rows, err = dbq.New(tx).ListFeedback(r.Context(), p)
		return err
	}); err != nil {
		return err
	}
	next := ""
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		next = cursor(rows[pageSize-1].CreatedAt, rows[pageSize-1].ID)
	}
	out := make([]Item, 0, len(rows))
	for _, x := range rows {
		it := Item{ID: x.ID, OrgID: x.OrgID, OrgName: x.OrgName, AuthorID: x.AccountID, AuthorName: x.AuthorName, AuthorEmail: x.AuthorEmail,
			Page: x.Page, AppSHA: x.AppSha, Body: x.Body, CreatedAt: x.CreatedAt, HandledAt: x.HandledAt, OrgTimezone: x.OrgTimezone}
		if x.FileID != nil {
			it.ScreenshotURL = "/app/files/" + x.FileID.String()
		}
		out = append(out, it)
	}
	w.Header().Set("Cache-Control", "no-store")
	return httpx.JSON(w, http.StatusOK, map[string]any{"feedback": out, "next_cursor": next})
}

// setHandled answers PUT /app/admin/feedback/{id}/handled {handled}: 204.
// The change runs in the feedback's org scope (like the admin's other org
// writes) and is audited; an unchanged state writes nothing.
func (s *Service) setHandled(w http.ResponseWriter, r *http.Request) error {
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, authz.Update); err != nil {
		return err
	}
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	var in struct {
		Handled *bool `json:"handled"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Handled == nil {
		return httpx.BadRequest("invalid_handled", "handled is required")
	}
	ctx := r.Context()
	var org uuid.UUID
	if err := db.InTx(ctx, s.pool, db.Scope{AccountID: a.AccountID, Role: a.Kind, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		org, err = dbq.New(tx).GetFeedbackOrg(ctx, id)
		return err
	}); errors.Is(err, pgx.ErrNoRows) {
		return httpx.NotFound("not_found")
	} else if err != nil {
		return err
	}
	scope := db.Scope{OrgID: org, AccountID: a.AccountID, Role: db.RolePlatformAdmin}
	err = db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		p := dbq.SetFeedbackHandledParams{ID: id, OrgID: org}
		action := "feedback.reopened"
		if *in.Handled {
			now := time.Now()
			p.HandledAt, p.HandledBy, action = &now, &a.AccountID, "feedback.handled"
		}
		if _, err := q.SetFeedbackHandled(ctx, p); errors.Is(err, pgx.ErrNoRows) {
			return nil // already in that state
		} else if err != nil {
			return err
		}
		return audit.Org(ctx, q, a, org, action, "feedback", id, nil)
	})
	if err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
