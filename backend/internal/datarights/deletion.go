package datarights

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
)

const (
	// Grace is how long a deletion waits; signing in or resetting the
	// password meanwhile cancels it. The purge function checks the same 7
	// days (and a minute) on the database's clock.
	Grace = auth.DeletionGrace
	// PurgeEvery is the sweeper's period for due deletions.
	PurgeEvery = 10 * time.Minute
	purgeBatch = 50
)

// requestDeletion answers POST /app/me/deletion {confirm}: after a
// re-authentication on this session (POST /app/auth/reauth within
// auth.ReauthWindow, spent here) and with the account's email typed as the
// confirmation, the account is frozen for Grace: every session ends (the
// cookie is cleared), the student is emailed, and the sweeper purges it
// after Grace unless they sign in first. 202 {deletion_at}. Audited. An
// impersonation is refused.
func (s *Service) requestDeletion(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := auth.ActorFrom(r.Context())
	if err := authz.Authorize(a, authz.Resource{Category: authz.OrgData, OrgID: a.ActiveOrgID}, authz.Delete); err != nil {
		return err
	}
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	var at time.Time
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.ExportAccount(ctx, dbq.ExportAccountParams{AccountID: a.AccountID, OrgID: &a.ActiveOrgID})
		if err != nil {
			return err
		}
		if !strings.EqualFold(strings.TrimSpace(in.Confirm), acct.Email) {
			return httpx.BadRequest("confirm_mismatch", "type the account's email address to confirm")
		}
		since := s.now().Add(-auth.ReauthWindow)
		if _, err := q.SpendSessionReauth(ctx, dbq.SpendSessionReauthParams{ID: a.SessionID, Since: &since}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.Forbidden("reauth_required")
		} else if err != nil {
			return err
		}
		req, err := q.RequestStudentDeletion(ctx, dbq.RequestStudentDeletionParams{ID: a.AccountID, OrgID: &a.ActiveOrgID})
		if err != nil {
			return err
		}
		at = req.Add(Grace)
		if _, err := q.DeleteAllAccountSessions(ctx, a.AccountID); err != nil {
			return err
		}
		if err := audit.Org(ctx, q, a, a.ActiveOrgID, "student.deletion_requested", "account", a.AccountID, nil); err != nil {
			return err
		}
		loc, err := time.LoadLocation(acct.OrgTimezone)
		if err != nil {
			loc = time.UTC
		}
		_, err = mailer.Enqueue(ctx, tx, mailer.Payload{Template: "account_deletion_requested", To: acct.Email, Locale: acct.Locale,
			Data: map[string]string{"org": acct.OrgName, "date": at.In(loc).Format("02/01/2006"), "url": s.baseURL + "/login"}})
		return err
	})
	if err != nil {
		return err
	}
	if s.authn != nil {
		s.authn.ClearCookie(w)
	}
	return httpx.JSON(w, http.StatusAccepted, map[string]time.Time{"deletion_at": at})
}

// PurgeDue is the sweeper's task: every student whose Grace is over is
// purged, each on its own: their files' objects leave the storage first
// (a retry finds them gone), then app_purge_student removes the rest in one
// transaction. It returns the first error after trying every one.
func (s *Service) PurgeDue(ctx context.Context) error {
	var due []dbq.DueStudentDeletionsRow
	if err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		due, err = dbq.New(tx).DueStudentDeletions(ctx, purgeBatch)
		return err
	}); err != nil {
		return err
	}
	var first error
	for _, d := range due {
		if err := s.purge(ctx, d.ID, d.OrgID); err != nil {
			slog.ErrorContext(ctx, "datarights: purge failed", "account", d.ID, "err", err)
			if first == nil {
				first = err
			}
		}
	}
	return first
}

func (s *Service) purge(ctx context.Context, id, org uuid.UUID) error {
	var keys []string
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org, ReadOnly: true}, func(tx pgx.Tx) (err error) {
		keys, err = dbq.New(tx).StudentFileKeys(ctx, dbq.StudentFileKeysParams{AccountID: id, OrgID: &org})
		return err
	}); err != nil {
		return err
	}
	if len(keys) > 0 && s.store == nil {
		return errors.New("datarights: files to remove but no storage configured")
	}
	for _, k := range keys {
		if err := s.store.Delete(ctx, k); err != nil {
			return err
		}
	}
	var former uuid.UUID
	if err := db.InTx(ctx, s.pool, db.Scope{OrgID: org}, func(tx pgx.Tx) (err error) {
		former, err = dbq.New(tx).PurgeStudent(ctx, id)
		return err
	}); err != nil {
		return err
	}
	if former != uuid.Nil {
		slog.InfoContext(ctx, "datarights: student purged", "former", former, "files", len(keys))
	}
	return nil
}
