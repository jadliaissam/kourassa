// Package studentmerge is the platform admin's merge of two student
// accounts of one org (M10-T07a, docs/specs/student-merge.md): a look-up,
// a preview and the merge itself. Every route is authz.Platform.
//
// The work is in two SECURITY DEFINER functions (migration 00113):
// app_student_merge_preview reads, app_merge_students re-checks under the
// accounts' locks and moves everything in one transaction, in which this
// package also spends the admin's re-authentication and emits the kept
// account's membership.changed events.
package studentmerge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/audit"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// Limits of the look-up.
const (
	minQuery    = 2
	maxQuery    = 100
	maxStudents = 20
)

// Service serves the merge routes on the request pool.
type Service struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

// New returns a Service on pool, the request pool.
func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool, now: time.Now} }

// SetClock replaces the clock the re-authentication window is read with
// (tests).
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// Routes registers the admin's merge routes.
func (s *Service) Routes(reg *authz.Registry) {
	reg.Handle("GET /app/admin/orgs/{id}/students", authz.Platform, s.handleSearch)
	reg.Handle("POST /app/admin/orgs/{id}/student-merges/preview", authz.Platform, s.handlePreview)
	reg.Handle("POST /app/admin/orgs/{id}/student-merges", authz.Platform, s.handleMerge)
}

// Student is one account of the look-up.
type Student struct {
	ID              uuid.UUID  `json:"id"`
	DisplayName     string     `json:"display_name"`
	AltName         *string    `json:"alt_name"`
	Email           string     `json:"email"`
	Status          string     `json:"status"`
	InstitutionalID *string    `json:"institutional_id"`
	CreatedAt       time.Time  `json:"created_at"`
	LastSeenAt      *time.Time `json:"last_seen_at"`
	// Classes counts the account's memberships (any status).
	Classes int32 `json:"classes"`
}

// Account is one side of the preview, with its identity.
type Account struct {
	ID                 uuid.UUID  `json:"id"`
	DisplayName        string     `json:"display_name"`
	AltName            *string    `json:"alt_name"`
	Email              string     `json:"email"`
	Status             string     `json:"status"`
	InstitutionalID    *string    `json:"institutional_id"`
	InstitutionalEmail *string    `json:"institutional_email"`
	CreatedAt          time.Time  `json:"created_at"`
	LastSeenAt         *time.Time `json:"last_seen_at"`
}

// Counts is what moves, per kind (the preview's and the merge's).
type Counts struct {
	Memberships    int64 `json:"memberships"`
	Attendance     int64 `json:"attendance"`
	Participation  int64 `json:"participation"`
	Justifications int64 `json:"justifications"`
	Attempts       int64 `json:"attempts"`
	// Grades counts the grades and the overrides.
	Grades int64 `json:"grades"`
	// Submissions are assignment submissions.
	Submissions int64 `json:"submissions"`
	// LabAnswers are lab submissions.
	LabAnswers    int64 `json:"lab_answers"`
	ChatMessages  int64 `json:"chat_messages"`
	Notifications int64 `json:"notifications"`
	// Files are the absorbed account's files, its photo aside (released).
	Files int64 `json:"files"`
}

// Class is a membership of the absorbed account that moves.
type Class struct {
	ID     uuid.UUID `json:"id"`
	Title  string    `json:"title"`
	Status string    `json:"status"`
}

// DroppedRequest is a join request (pending or rejected, holding no record)
// deleted because the other account is in the same class. Side says whose:
// "keep" or "absorb".
type DroppedRequest struct {
	ClassID uuid.UUID `json:"class_id"`
	Title   string    `json:"title"`
	Side    string    `json:"side"`
}

// Conflict is a class where both accounts hold a membership the merge
// cannot drop.
type Conflict struct {
	ClassID      uuid.UUID `json:"class_id"`
	Title        string    `json:"title"`
	KeepStatus   string    `json:"keep_status"`
	AbsorbStatus string    `json:"absorb_status"`
}

// Preview is the answer of the preview route.
type Preview struct {
	Keep            Account          `json:"keep"`
	Absorb          Account          `json:"absorb"`
	Classes         []Class          `json:"classes"`
	Counts          Counts           `json:"counts"`
	DroppedRequests []DroppedRequest `json:"dropped_requests"`
	Conflicts       []Conflict       `json:"conflicts"`
}

// Result is the answer of the merge.
type Result struct {
	KeptID uuid.UUID `json:"kept_id"`
	Counts Counts    `json:"counts"`
	// LoginEmails: the absorbed account's addresses that became login
	// emails of the kept account (auth.CarryEmails).
	LoginEmails []string `json:"login_emails"`
}

// plan is what the definers return: an error code, or the plan.
type plan struct {
	Error           string           `json:"error"`
	Classes         []Class          `json:"classes"`
	Counts          Counts           `json:"counts"`
	DroppedRequests []DroppedRequest `json:"dropped_requests"`
	Conflicts       []Conflict       `json:"conflicts"`
}

// refusal maps a definer's error code to the API error.
func refusal(code string) error {
	switch code {
	case "same_account":
		return httpx.BadRequest("same_account", "the two accounts are the same")
	case "not_found":
		return httpx.NotFound("not_found")
	case "pending_deletion":
		return httpx.Conflict("pending_deletion", "an account is being deleted")
	case "account_not_active":
		return httpx.Conflict("account_not_active", "the account to keep is not active")
	}
	return fmt.Errorf("studentmerge: unknown refusal %q", code)
}

// conflictError is a 409 merge_conflict, rendered with the conflicts.
type conflictError struct{ conflicts []Conflict }

func (e *conflictError) Error() string { return "merge_conflict" }

// orgTx runs fn in a transaction scoped to the URL's org (404 for a
// malformed or unknown org), as the admin.
func (s *Service) orgTx(r *http.Request, write bool, fn func(q *dbq.Queries, tx pgx.Tx, a auth.Actor, org uuid.UUID) error) error {
	a, _ := auth.ActorFrom(r.Context())
	act := authz.Read
	if write {
		act = authz.Update
	}
	if err := authz.Authorize(a, authz.Resource{Category: authz.PlatformData}, act); err != nil {
		return err
	}
	org, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return httpx.NotFound("not_found")
	}
	scope := db.Scope{OrgID: org, AccountID: a.AccountID, Role: db.RolePlatformAdmin, ReadOnly: !write}
	return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error {
		q := dbq.New(tx)
		if _, err := q.GetOrg(r.Context(), org); errors.Is(err, pgx.ErrNoRows) {
			return httpx.NotFound("not_found")
		} else if err != nil {
			return err
		}
		return fn(q, tx, a, org)
	})
}

// handleSearch answers GET /app/admin/orgs/{id}/students?q=: at most 20 of
// the org's students whose name, email or institutional ID holds q (2 to
// 100 characters, trimmed), by name. Former-student accounts are never
// listed.
func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if n := utf8.RuneCountInString(text); n < minQuery || n > maxQuery {
		return httpx.BadRequest("invalid_query", "q: 2 to 100 characters")
	}
	pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.ToLower(text)) + "%"
	out := []Student{}
	err := s.orgTx(r, false, func(q *dbq.Queries, _ pgx.Tx, _ auth.Actor, org uuid.UUID) error {
		rows, err := q.SearchMergeStudents(r.Context(), dbq.SearchMergeStudentsParams{OrgID: org, Pattern: pattern, Lim: maxStudents})
		for _, x := range rows {
			out = append(out, Student{ID: x.ID, DisplayName: x.DisplayName, AltName: names.Alt(x.AltName), Email: x.Email, Status: x.Status,
				InstitutionalID: x.InstitutionalID, CreatedAt: x.CreatedAt, LastSeenAt: x.LastSeenAt, Classes: x.Classes})
		}
		return err
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Student{"students": out})
}

// pair reads {keep_id, absorb_id}: 400 invalid_ids when one is missing or
// malformed, 400 same_account when they are equal.
func pair(w http.ResponseWriter, r *http.Request) (keep, absorb uuid.UUID, err error) {
	var in struct {
		KeepID   string `json:"keep_id"`
		AbsorbID string `json:"absorb_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	keep, kerr := uuid.Parse(in.KeepID)
	absorb, aerr := uuid.Parse(in.AbsorbID)
	if kerr != nil || aerr != nil || keep == uuid.Nil || absorb == uuid.Nil {
		return uuid.Nil, uuid.Nil, httpx.BadRequest("invalid_ids", "keep_id and absorb_id must be account ids")
	}
	if keep == absorb {
		return uuid.Nil, uuid.Nil, refusal("same_account")
	}
	return keep, absorb, nil
}

func decodePlan(raw []byte) (plan, error) {
	var p plan
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("studentmerge: decode plan: %w", err)
	}
	if p.Classes == nil {
		p.Classes = []Class{}
	}
	if p.DroppedRequests == nil {
		p.DroppedRequests = []DroppedRequest{}
	}
	if p.Conflicts == nil {
		p.Conflicts = []Conflict{}
	}
	return p, nil
}

func accountOf(x dbq.GetMergeStudentRow) Account {
	return Account{ID: x.ID, DisplayName: x.DisplayName, AltName: names.Alt(x.AltName), Email: x.Email, Status: x.Status, InstitutionalID: x.InstitutionalID,
		InstitutionalEmail: x.InstitutionalEmail, CreatedAt: x.CreatedAt, LastSeenAt: x.LastSeenAt}
}

// handlePreview answers POST /app/admin/orgs/{id}/student-merges/preview
// {keep_id, absorb_id}: reads only. 200 with the conflicts (empty when the
// merge can run); the merge's other errors otherwise.
func (s *Service) handlePreview(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	keep, absorb, err := pair(w, r)
	if err != nil {
		return err
	}
	var out Preview
	err = s.orgTx(r, false, func(q *dbq.Queries, _ pgx.Tx, _ auth.Actor, org uuid.UUID) error {
		ctx := r.Context()
		raw, err := q.StudentMergePreview(ctx, dbq.StudentMergePreviewParams{OrgID: org, KeepID: keep, AbsorbID: absorb})
		if err != nil {
			return err
		}
		p, err := decodePlan(raw)
		if err != nil {
			return err
		}
		if p.Error != "" {
			return refusal(p.Error)
		}
		k, err := q.GetMergeStudent(ctx, dbq.GetMergeStudentParams{OrgID: org, ID: keep})
		if err != nil {
			return err
		}
		a, err := q.GetMergeStudent(ctx, dbq.GetMergeStudentParams{OrgID: org, ID: absorb})
		if err != nil {
			return err
		}
		out = Preview{Keep: accountOf(k), Absorb: accountOf(a), Classes: p.Classes, Counts: p.Counts,
			DroppedRequests: p.DroppedRequests, Conflicts: p.Conflicts}
		return nil
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}

// merge runs the definer in the caller's transaction: the absorbed
// account's addresses read first, the merge, then those addresses added to
// the kept account's login emails (the owner, 2026-12-16: the kept account
// signs in with both), and decision 6's events. A refusal is an error.
func merge(ctx context.Context, tx pgx.Tx, q *dbq.Queries, a auth.Actor, org, keep, absorb uuid.UUID) (plan, []string, error) {
	var carried []auth.CarriedEmail
	if acct, err := q.GetAccount(ctx, absorb); err == nil && acct.OrgID != nil && *acct.OrgID == org {
		if carried, err = auth.AbsorbedEmails(ctx, q, acct); err != nil {
			return plan{}, nil, err
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return plan{}, nil, err
	}
	raw, err := q.MergeStudents(ctx, dbq.MergeStudentsParams{OrgID: org, KeepID: keep, AbsorbID: absorb, ActorID: a.AccountID})
	if err != nil {
		return plan{}, nil, err
	}
	p, err := decodePlan(raw)
	if err != nil {
		return p, nil, err
	}
	switch {
	case p.Error == "merge_conflict":
		return p, nil, &conflictError{conflicts: p.Conflicts}
	case p.Error != "":
		return p, nil, refusal(p.Error)
	}
	kept, err := q.GetAccount(ctx, keep)
	if err != nil {
		return p, nil, err
	}
	added, err := auth.CarryEmails(ctx, tx, kept, carried, a.AccountID)
	if err != nil {
		return p, nil, err
	}
	if len(added) > 0 {
		if err := audit.Org(ctx, q, a, org, "student.merge_emails_carried", "account", keep, map[string]any{"absorbed": absorb, "login_emails": len(added)}); err != nil {
			return p, nil, err
		}
	}
	// Decision 6: a signed-in kept account subscribes to the new classes at
	// once (emitted last, in the merge's transaction).
	for _, c := range p.Classes {
		if _, err := realtime.Emit(ctx, tx, realtime.UserTopic(keep), realtime.MembershipChanged,
			map[string]any{"class": c.ID, "status": c.Status}); err != nil {
			return p, nil, err
		}
	}
	return p, added, nil
}

// mergeAttempts is the merge's first try and its retries on a deadlock.
const mergeAttempts = 1 + 3

// isDeadlock reports Postgres's deadlock abort (SQLSTATE 40P01).
func isDeadlock(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "40P01"
}

// retryDeadlock runs fn, a whole transaction, and runs it again (up to
// mergeAttempts in all, after sleep) when Postgres aborted it as a
// deadlock's victim. The merge locks both accounts, then their
// memberships; a transaction taking them the other way round (the absorbed
// student's deletion request: the session, then the account; a professor's
// decision on a request: the membership, then a notification needing the
// account's key) can deadlock with it. Still deadlocked after the last
// attempt: 409 merge_busy. Any other result is returned as is.
func retryDeadlock(ctx context.Context, sleep func(ctx context.Context, attempt int) error, fn func() error) error {
	for attempt := 1; ; attempt++ {
		err := fn()
		if !isDeadlock(err) {
			return err
		}
		if attempt == mergeAttempts {
			return httpx.Conflict("merge_busy", "the accounts are busy, try again")
		}
		if err := sleep(ctx, attempt); err != nil {
			return err
		}
	}
}

// backoff waits a short, jittered time before the attempt-th retry.
func (s *Service) backoff(ctx context.Context, attempt int) error {
	d := time.Duration(attempt)*50*time.Millisecond + rand.N(50*time.Millisecond)
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// handleMerge answers POST /app/admin/orgs/{id}/student-merges {keep_id,
// absorb_id}: after a re-authentication of this session within
// auth.ReauthWindow (spent here, only when the merge happens), the absorbed
// account's classes and records move to the kept account and the absorbed
// account is deleted, in one transaction (retried on a deadlock, 409
// merge_busy when it keeps failing); membership.changed on the kept
// account's user: topic for each class that moved; audit student.merged.
// 200 {kept_id, counts}.
func (s *Service) handleMerge(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	keep, absorb, err := pair(w, r)
	if err != nil {
		return err
	}
	var out Result
	// The whole transaction, re-authentication included (it rolls back with
	// a failed attempt), is retried on a deadlock: see retryDeadlock.
	err = retryDeadlock(r.Context(), s.backoff, func() error {
		return s.orgTx(r, true, func(q *dbq.Queries, tx pgx.Tx, a auth.Actor, org uuid.UUID) error {
			ctx := r.Context()
			// Any refusal below returns an error: the transaction rolls back and
			// the re-authentication is not spent.
			since := s.now().Add(-auth.ReauthWindow)
			if _, err := q.SpendSessionReauth(ctx, dbq.SpendSessionReauthParams{ID: a.SessionID, Since: &since}); errors.Is(err, pgx.ErrNoRows) {
				return httpx.Forbidden("reauth_required")
			} else if err != nil {
				return err
			}
			p, carried, err := merge(ctx, tx, q, a, org, keep, absorb)
			if err != nil {
				return err
			}
			out = Result{KeptID: keep, Counts: p.Counts, LoginEmails: carried}
			return nil
		})
	})
	var ce *conflictError
	if errors.As(err, &ce) {
		return httpx.JSON(w, http.StatusConflict, map[string]any{
			"error":     map[string]string{"code": "merge_conflict", "message": "both accounts are members of the same class"},
			"conflicts": ce.conflicts,
		})
	}
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, out)
}
