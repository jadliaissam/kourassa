package notify

// The email preferences' routes (M7-T01d1): an account reads and sets its
// own switch per category. Not audited (a preference on one's own data,
// like marking read). Spec: docs/specs/notifications.md (Email).

import (
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// Pref is one category's email switch.
type Pref struct {
	Category string `json:"category"`
	Email    bool   `json:"email"`
	// Default is the category's switch when never changed.
	Default bool `json:"default"`
}

// prefsRun runs h in the actor's own scope (its rows need no active org;
// read-only for reads, and under impersonation the registry refuses the
// write first). The platform admin has no category: an empty list.
func (s *Service) prefsRun(act authz.Action, h handler) httpx.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		a, _ := auth.ActorFrom(r.Context())
		if err := authz.Authorize(a, authz.Resource{Category: authz.AccountData, AccountID: a.AccountID}, act); err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		if len(Categories(a.Kind)) == 0 {
			return h(w, r, a, nil)
		}
		scope := a.Scope()
		scope.ReadOnly = scope.ReadOnly || !act.IsWrite()
		return db.InTx(r.Context(), s.pool, scope, func(tx pgx.Tx) error { return h(w, r, a, tx) })
	}
}

// prefsOf is the account's switch for each of its categories, in order.
func prefsOf(r *http.Request, a auth.Actor, tx pgx.Tx) ([]Pref, error) {
	out := []Pref{}
	cats := Categories(a.Kind)
	if tx == nil || len(cats) == 0 {
		return out, nil
	}
	rows, err := dbq.New(tx).ListNotificationPrefs(r.Context(), a.AccountID)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(rows))
	for _, x := range rows {
		set[x.Category] = x.Email
	}
	for _, c := range cats {
		on, ok := set[c]
		if !ok {
			on = DefaultEmail(c)
		}
		out = append(out, Pref{Category: c, Email: on, Default: DefaultEmail(c)})
	}
	return out, nil
}

// getPrefs answers GET /app/notifications/prefs: {prefs: [{category, email,
// default}]}, the account's categories (a student's five, a professor's
// three; none for the platform admin).
func (s *Service) getPrefs(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	out, err := prefsOf(r, a, tx)
	if err != nil {
		return err
	}
	return httpx.JSON(w, http.StatusOK, map[string][]Pref{"prefs": out})
}

// setPref answers PUT /app/notifications/prefs {category, email}: the
// switch stored, then {prefs} as the GET. A category the account does not
// have: 400 bad_category.
func (s *Service) setPref(w http.ResponseWriter, r *http.Request, a auth.Actor, tx pgx.Tx) error {
	var in struct {
		Category string `json:"category"`
		Email    *bool  `json:"email"`
	}
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		return err
	}
	if tx == nil || !slices.Contains(Categories(a.Kind), in.Category) {
		return httpx.BadRequest("bad_category", "unknown notification category")
	}
	if in.Email == nil {
		return httpx.BadRequest("bad_email", "email must be true or false")
	}
	if err := dbq.New(tx).SetNotificationPref(r.Context(), dbq.SetNotificationPrefParams{AccountID: a.AccountID, Category: in.Category, Email: *in.Email}); err != nil {
		return err
	}
	return s.getPrefs(w, r, a, tx)
}
