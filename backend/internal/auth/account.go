package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

// Account and security on the Me page (M1-T07b): a password change and the
// language and theme saved on the account. Spec: docs/specs/auth.md.

// HandleChangePassword answers POST /app/me/password {current_password,
// new_password} (Self; an impersonation is refused by the registry): the
// current password is required; the account's other sessions, the
// impersonations it started and an admin's impersonations of it end, this
// one stays. A wrong current password counts as a failed re-authentication
// (HandleReauth): 403 wrong_password and audited, and the
// MaxReauthFailures-th ends the session (401 reauth_locked). Attempts share
// the re-authentication rate limit per account.
//
// An account without a password (Google only) sets its first one with
// {new_password}, after a re-authentication with Google within ReauthWindow
// (403 reauth_required), which this spends.
func (s *Service) HandleChangePassword(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-store")
	a, _ := ActorFrom(r.Context())
	if ok, retry := s.limiter.Allow("reauth:" + a.AccountID.String()); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return httpx.TooManyRequests()
	}
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if len(in.Current) > maxLoginPasswordLen {
		return httpx.BadRequest("bad_request", "current_password is too long")
	}
	if err := ValidatePassword(in.New); err != nil {
		return httpx.BadRequest("invalid_password", err.Error())
	}
	ctx := r.Context()
	var acct dbq.Account
	scope := a.Scope()
	scope.ReadOnly = true
	if err := db.InTx(ctx, s.pool, scope, func(tx pgx.Tx) (err error) {
		acct, err = dbq.New(tx).GetAccount(ctx, a.AccountID)
		return err
	}); err != nil {
		return fmt.Errorf("change password: read account: %w", err)
	}
	if acct.PasswordHash == nil {
		return s.setFirstPassword(w, r, a, in.New)
	}
	if in.Current == "" {
		return httpx.BadRequest("bad_request", "current_password is required")
	}
	ok, err := s.hasher.Verify(ctx, in.Current, *acct.PasswordHash)
	if err != nil && !errors.Is(err, errBadHash) {
		return fmt.Errorf("change password: verify %s: %w", acct.ID, err)
	}
	if !ok {
		if allowed, _ := s.reauthFails.Allow(a.SessionID.String()); allowed {
			s.auditReauthFailure(ctx, a)
			return httpx.Forbidden("wrong_password")
		}
		if err := s.lockSession(ctx, a); err != nil {
			return err
		}
		s.clearCookie(w)
		return httpx.Unauthorized("reauth_locked")
	}
	hash, err := s.hasher.Hash(ctx, in.New)
	if err != nil {
		return err
	}
	var ended int64
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		// A reset (or another change) between the check and here wins.
		if n, err := q.ChangeAccountPassword(ctx, dbq.ChangeAccountPasswordParams{ID: a.AccountID, NewHash: &hash, OldHash: acct.PasswordHash}); err != nil {
			return err
		} else if n != 1 {
			return httpx.Conflict("password_changed", "the password changed meanwhile: sign in again")
		}
		imps, err := EndImpersonations(ctx, tx, dbq.DeleteImpersonationsEndingParams{AccountID: &a.AccountID, ImpersonatorID: &a.AccountID}, "password_changed")
		if err != nil {
			return err
		}
		n, err := q.DeleteOtherAccountSessions(ctx, dbq.DeleteOtherAccountSessionsParams{AccountID: a.AccountID, Keep: a.SessionID})
		if err != nil {
			return err
		}
		// The AI clients connected to the account lose access too (MCP).
		if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &a.AccountID}, MCPRevokedPasswordChanged, &a.AccountID); err != nil {
			return err
		}
		ended = n + int64(imps)
		return insertAudit(ctx, q, &a.AccountID, "auth.password_changed", &a.AccountID, map[string]any{"sessions_ended": ended})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"sessions_ended": ended})
}

// setFirstPassword gives a Google-only account a password: the account's
// other sessions end, as after a change.
func (s *Service) setFirstPassword(w http.ResponseWriter, r *http.Request, a Actor, password string) error {
	ctx := r.Context()
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return err
	}
	var ended int64
	err = db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		since := s.now().Add(-ReauthWindow)
		if _, err := q.SpendSessionReauth(ctx, dbq.SpendSessionReauthParams{ID: a.SessionID, Since: &since}); errors.Is(err, pgx.ErrNoRows) {
			return httpx.Forbidden("reauth_required")
		} else if err != nil {
			return err
		}
		if n, err := q.SetFirstAccountPassword(ctx, dbq.SetFirstAccountPasswordParams{ID: a.AccountID, PasswordHash: &hash}); err != nil {
			return err
		} else if n != 1 {
			return httpx.Conflict("password_changed", "the password changed meanwhile: sign in again")
		}
		imps, err := EndImpersonations(ctx, tx, dbq.DeleteImpersonationsEndingParams{AccountID: &a.AccountID, ImpersonatorID: &a.AccountID}, "password_changed")
		if err != nil {
			return err
		}
		n, err := q.DeleteOtherAccountSessions(ctx, dbq.DeleteOtherAccountSessionsParams{AccountID: a.AccountID, Keep: a.SessionID})
		if err != nil {
			return err
		}
		// The AI clients connected to the account lose access too (MCP).
		if _, err := RevokeMCPGrants(ctx, q, MCPGrantFilter{AccountID: &a.AccountID}, MCPRevokedPasswordChanged, &a.AccountID); err != nil {
			return err
		}
		ended = n + int64(imps)
		return insertAudit(ctx, q, &a.AccountID, "auth.password_set", &a.AccountID, map[string]any{"sessions_ended": ended})
	})
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string]int64{"sessions_ended": ended})
}

// HandlePreferences answers PUT /app/me/preferences {locale?, theme?} (Self):
// saved on the account and applied at every sign-in; the answer is the
// account as /app/me gives it.
func (s *Service) HandlePreferences(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var in struct {
		Locale *string `json:"locale"`
		Theme  *string `json:"theme"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Locale != nil && *in.Locale != "fr" && *in.Locale != "ar" {
		return httpx.BadRequest("invalid_locale", "locale is fr or ar")
	}
	if in.Theme != nil && *in.Theme != "system" && *in.Theme != "light" && *in.Theme != "dark" {
		return httpx.BadRequest("invalid_theme", "theme is system, light or dark")
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		row, err := dbq.New(tx).SetAccountPreferences(ctx, dbq.SetAccountPreferencesParams{ID: a.AccountID, Locale: in.Locale, Theme: in.Theme})
		if err != nil {
			return err
		}
		a.Locale, a.Theme, a.PrefsSaved = row.Locale, row.Theme, true
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return s.writeAccount(w, r.Context(), http.StatusOK, a)
}

// classSections are the class tabs a professor can pin on the phone
// (UX2-T04): every tab of the class page but the settings, which the
// sections sheet reaches on its own row. The web's ClassSection list.
var classSections = map[string]bool{
	"overview": true, "announcements": true, "discussion": true, "students": true, "attendance": true,
	"materials": true, "quizzes": true, "assignments": true, "labs": true, "grades": true,
}

// HandlePinnedSections answers PUT /app/me/pinned-sections {sections: [4 ids]}
// (Professor): the four class sections of the phone's section nav, saved on
// the account. Exactly four distinct known ids, in the order shown; the
// answer is the account as /app/me gives it. Not a language/theme save.
func (s *Service) HandlePinnedSections(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var in struct {
		Sections []string `json:"sections"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, id := range in.Sections {
		if !classSections[id] || seen[id] {
			return httpx.BadRequest("invalid_sections", "sections are distinct class sections")
		}
		seen[id] = true
	}
	if len(in.Sections) != 4 {
		return httpx.BadRequest("invalid_sections", "exactly four sections")
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		sections, err := dbq.New(tx).SetAccountPinnedClassSections(ctx, dbq.SetAccountPinnedClassSectionsParams{ID: a.AccountID, Sections: in.Sections})
		if err != nil {
			return err
		}
		a.PinnedSections = sections
		return nil
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return s.writeAccount(w, r.Context(), http.StatusOK, a)
}

// HandleAppInstalled answers PUT /app/me/app-installed {installed} (Self):
// the account says it has the Android app (the web's "I already have it",
// or the app itself after a sign-in), or no longer has it. The answer is the
// account as /app/me gives it; the web then hides (or shows again) its
// download card. Not a language/theme save.
func (s *Service) HandleAppInstalled(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var in struct {
		Installed *bool `json:"installed"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if in.Installed == nil {
		return httpx.BadRequest("invalid_installed", "installed is required")
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		at, err := dbq.New(tx).SetAccountAppInstalled(ctx, dbq.SetAccountAppInstalledParams{ID: a.AccountID, Installed: *in.Installed})
		a.AppInstalled = at != nil
		return err
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return s.writeAccount(w, r.Context(), http.StatusOK, a)
}

// HandleProfessorNames answers PUT /app/me/name {display_name,
// display_name_ar?} (Professor; UX12-T07s, the Account page's "Nom
// affiché"): the professor's own names, by the rules of PUT /app/me/profile
// (package names; docs/plans/NAMES.md decision 3). display_name is checked
// only when it differs from the stored one; display_name_ar absent keeps the
// stored one, "" or null clears it. 200 {account} as /app/me. A change is
// audited auth.name_changed with the changed fields' names, never their
// values; an unchanged save writes nothing. Refused under impersonation
// (the registry's guard).
func (s *Service) HandleProfessorNames(w http.ResponseWriter, r *http.Request) error {
	a, _ := ActorFrom(r.Context())
	var in struct {
		DisplayName string `json:"display_name"`
		// Raw, to tell an absent field (kept) from "" or null (cleared).
		DisplayNameAr json.RawMessage `json:"display_name_ar"`
		names.Parts
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, a.Scope(), func(tx pgx.Tx) error {
		q := dbq.New(tx)
		acct, err := q.GetAccount(ctx, a.AccountID)
		if err != nil {
			return err
		}
		before := storedOf(acct)
		after, nerr := names.Save(in.Parts, in.DisplayName, in.DisplayNameAr, before)
		if nerr != nil {
			return nerr
		}
		changed := names.Changed(before, after)
		setActorNames(&a, before)
		if len(changed) == 0 {
			return nil
		}
		row, err := q.SetProfessorNames(ctx, dbq.SetProfessorNamesParams{DisplayName: after.Latin, DisplayNameAr: after.Arabic,
			FirstName: after.First, LastName: after.Last, FirstNameAr: after.FirstAr, LastNameAr: after.LastAr, ID: a.AccountID})
		if err != nil {
			return err
		}
		setActorNames(&a, names.Stored{Latin: row.DisplayName, Arabic: row.DisplayNameAr, First: row.FirstName, Last: row.LastName,
			FirstAr: row.FirstNameAr, LastAr: row.LastNameAr})
		return insertAudit(ctx, q, &a.AccountID, "auth.name_changed", &a.AccountID, map[string]any{"fields": changed})
	})
	if err != nil {
		return err
	}
	w.Header().Set("Cache-Control", "no-store")
	return s.writeAccount(w, ctx, http.StatusOK, a)
}

// storedOf are an account's names as stored; readers drop the parts that no
// longer compose their full name (names.Stored.Checked).
func storedOf(a dbq.Account) names.Stored {
	return names.Stored{Latin: a.DisplayName, Arabic: a.DisplayNameAr, First: a.FirstName, Last: a.LastName,
		FirstAr: a.FirstNameAr, LastAr: a.LastNameAr}
}

func setActorNames(a *Actor, n names.Stored) {
	n = n.Checked()
	a.DisplayName, a.DisplayNameAr = n.Latin, n.Arabic
	a.FirstName, a.LastName, a.FirstNameAr, a.LastNameAr = n.First, n.Last, n.FirstAr, n.LastAr
}
