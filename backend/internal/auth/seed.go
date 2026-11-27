package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// SeedAdmin creates the platform admin with this email and password unless an
// account with that email already exists (created reports which). It never
// changes an existing account, so rerunning it at every startup is safe and
// a changed SEED_ADMIN_PASSWORD does not reset anything. owner must be a pool
// of the schema owner: it runs before any request scope exists.
func SeedAdmin(ctx context.Context, owner *pgxpool.Pool, hasher *Hasher, email, password string) (created bool, err error) {
	email = strings.TrimSpace(email)
	if len(email) < 3 || len(email) > maxEmailLen || !strings.Contains(email, "@") {
		return false, errors.New("seed admin: email is not valid")
	}
	if err := ValidatePassword(password); err != nil {
		return false, fmt.Errorf("seed admin: %w", err)
	}
	q := dbq.New(owner)
	switch _, err := q.GetGlobalAccountByEmail(ctx, email); {
	case err == nil:
		return false, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return false, fmt.Errorf("seed admin: %w", err)
	}
	hash, err := hasher.Hash(ctx, password)
	if err != nil {
		return false, err
	}
	now := time.Now()
	acct, err := q.CreatePasswordAccount(ctx, dbq.CreatePasswordAccountParams{
		ID: db.NewID(), Kind: db.RolePlatformAdmin, Email: email, EmailVerifiedAt: &now,
		PasswordHash: &hash, DisplayName: "Platform admin",
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23505" {
		// Another instance seeded it first, or the address is a student's.
		if _, err := q.GetGlobalAccountByEmail(ctx, email); errors.Is(err, pgx.ErrNoRows) {
			return false, errors.New("seed admin: this address belongs to a student account: use another one")
		} else if err != nil {
			return false, fmt.Errorf("seed admin: %w", err)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("seed admin: %w", err)
	}
	if err := insertAudit(ctx, q, nil, "auth.admin_seeded", &acct.ID, map[string]any{}); err != nil {
		return true, fmt.Errorf("audit admin seed: %w", err)
	}
	return true, nil
}
