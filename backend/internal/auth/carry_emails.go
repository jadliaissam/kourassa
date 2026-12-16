package auth

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// CarriedEmail is an address a student merge carries from the absorbed
// account to the kept one (docs/specs/student-merge.md "Login emails"):
// the kept account signs in with it too.
type CarriedEmail struct {
	Email        string
	PasswordHash *string
	VerifiedAt   *time.Time
	// Proposed: the address waits for the kept account's yes before it
	// signs in (an address never proven, or a proposal already).
	Proposed bool
}

// AbsorbedEmails reads, before a merge deletes it, the addresses of the
// account it absorbs: its signup address (proven: with its password, so the
// student signs in as before; never proven, as a prepared account's list
// address: proposed) and its login emails as they are (password, proof and
// proposal kept).
func AbsorbedEmails(ctx context.Context, q *dbq.Queries, acct dbq.Account) ([]CarriedEmail, error) {
	out := []CarriedEmail{{Email: acct.Email, VerifiedAt: acct.EmailVerifiedAt, Proposed: acct.EmailVerifiedAt == nil}}
	if acct.EmailVerifiedAt != nil {
		out[0].PasswordHash = acct.PasswordHash
	}
	own, err := q.ListAccountEmails(ctx, acct.ID)
	if err != nil {
		return nil, err
	}
	proposed, err := q.ListProposedAccountEmails(ctx, acct.ID)
	if err != nil {
		return nil, err
	}
	isProposed := map[uuid.UUID]bool{}
	for _, id := range proposed {
		isProposed[id] = true
	}
	for _, e := range own {
		out = append(out, CarriedEmail{Email: e.Email, PasswordHash: e.PasswordHash, VerifiedAt: e.VerifiedAt, Proposed: isProposed[e.ID]})
	}
	return out, nil
}

// CarryEmails adds carried to keep's login emails, after the merge deleted
// the absorbed account in the caller's transaction (so its addresses are
// free). An address keep already has, one past MaxLoginEmails, or one that
// another account or an open invitation holds meanwhile, is left out
// (each insert runs in a savepoint). No email is sent. It returns the
// addresses added.
func CarryEmails(ctx context.Context, tx pgx.Tx, keep dbq.Account, carried []CarriedEmail, by uuid.UUID) ([]string, error) {
	q := dbq.New(tx)
	if err := q.LockAccountEmails(ctx, keep.ID); err != nil {
		return nil, err
	}
	own, err := q.ListAccountEmails(ctx, keep.ID)
	if err != nil {
		return nil, err
	}
	has := map[string]bool{strings.ToLower(keep.Email): true}
	for _, e := range own {
		has[strings.ToLower(e.Email)] = true
	}
	n := len(own)
	added := []string{}
	for _, c := range carried {
		if n >= MaxLoginEmails {
			break
		}
		if c.Email == "" || has[strings.ToLower(c.Email)] {
			continue
		}
		if used, err := addressInUse(ctx, tx, c.Email, time.Now()); err != nil {
			return nil, err
		} else if used {
			continue
		}
		sp, err := tx.Begin(ctx)
		if err != nil {
			return nil, err
		}
		e, err := dbq.New(sp).CreateCarriedAccountEmail(ctx, dbq.CreateCarriedAccountEmailParams{ID: db.NewID(), AccountID: keep.ID, Email: c.Email,
			PasswordHash: c.PasswordHash, VerifiedAt: c.VerifiedAt, CreatedBy: &by})
		if isUniqueViolation(err) {
			if err := sp.Rollback(ctx); err != nil {
				return nil, err
			}
			continue
		} else if err != nil {
			_ = sp.Rollback(ctx)
			return nil, err
		}
		if c.Proposed {
			if err := dbq.New(sp).ProposeAccountEmail(ctx, e.ID); err != nil {
				_ = sp.Rollback(ctx)
				return nil, err
			}
		}
		if err := sp.Commit(ctx); err != nil {
			return nil, err
		}
		has[strings.ToLower(c.Email)] = true
		n++
		added = append(added, c.Email)
	}
	return added, nil
}
