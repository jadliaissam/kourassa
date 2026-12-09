package invites

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/httpx"
	"github.com/jadliaissam/kourassa/backend/internal/names"
)

var _ auth.GoogleInvites = (*Service)(nil)

// AcceptWithGoogle accepts the invitation for a Google identity whose
// verified email is the invited one: the only way Google leads to a new
// professor account (docs/specs/auth.md "Google sign-in"). The caller starts
// the session and applies the rate limit.
func (s *Service) AcceptWithGoogle(ctx context.Context, token string, id auth.GoogleIdentity) (dbq.Account, uuid.UUID, error) {
	var first Found
	err := db.InTx(ctx, s.pool, db.Scope{ReadOnly: true}, func(tx pgx.Tx) (err error) {
		first, err = Lookup(ctx, tx, token, s.now())
		return err
	})
	if err != nil {
		return dbq.Account{}, uuid.Nil, err
	}
	// An invite's address never changes, so these hold inside accept.
	refuse := func(code string) (dbq.Account, uuid.UUID, error) {
		return dbq.Account{}, uuid.Nil, &httpx.Error{Status: http.StatusForbidden, Code: code, Message: "google sign-in refused"}
	}
	switch {
	case !id.EmailVerified:
		return refuse(auth.GoogleUnverifiedEmail)
	case !auth.SameEmail(first.Link.Email, id.Email):
		return refuse(auth.GoogleEmailMismatch)
	}
	acct, err := s.accept(ctx, token, first.OrgID, newProfessor{google: &id, names: names.Stored{
		Latin: googleName(id.Name, first.Link.Email), Arabic: names.ArabicIfValid(id.Name)}})
	var he *httpx.Error
	if errors.As(err, &he) && he.Code == "not_found" {
		// The invite went away under the lock: a link code for the web.
		err = errLink("invite_not_found")
	}
	if err != nil {
		return dbq.Account{}, uuid.Nil, err
	}
	return acct, first.OrgID, nil
}

// googleName is Google's name made fit for a display name (1 to 100
// characters, no control characters), else the address's local part.
func googleName(name, email string) string {
	local, _, _ := strings.Cut(email, "@")
	for _, v := range []string{name, local} {
		v = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, strings.ToValidUTF8(v, "")))
		if r := []rune(v); len(r) > 100 {
			v = strings.TrimSpace(string(r[:100]))
		}
		if v != "" {
			return v
		}
	}
	return "?"
}
