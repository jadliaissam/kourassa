package db

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// apiRoleName limits the LOGIN role name taken from API_DATABASE_URL to plain
// lowercase identifiers.
var apiRoleName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

// EnsureLoginRole creates the LOGIN role named in url (or updates its
// password) as a member of AppRole, with NOSUPERUSER NOBYPASSRLS, so a pool
// that connects with url is subject to RLS even without SET ROLE. owner must
// be a pool of the schema owner (a superuser or a role with CREATEROLE). It
// runs at startup after Migrate; concurrent instances serialise on an advisory
// lock, and the role is cluster-wide, so it is shared by every database.
func EnsureLoginRole(ctx context.Context, owner *pgxpool.Pool, url string) error {
	pc, err := pgxpool.ParseConfig(url)
	if err != nil {
		return fmt.Errorf("parse database url: %w", err)
	}
	name, password := pc.ConnConfig.User, pc.ConnConfig.Password
	switch {
	case !apiRoleName.MatchString(name):
		return fmt.Errorf("login role %q: want a lowercase identifier", name)
	case name == AppRole:
		return fmt.Errorf("login role must not be %s", AppRole)
	case password == "":
		return errors.New("login role needs a password in the url")
	}
	return pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('kourassa:login-role'))`); err != nil {
			return err
		}
		if me := ""; tx.QueryRow(ctx, `SELECT current_user`).Scan(&me) == nil && me == name {
			return fmt.Errorf("login role %q is the migrating user; the request role must be a different one", name)
		}
		// Never rewrite a role that is not already a plain login role: a wrong
		// API_DATABASE_URL naming e.g. the superuser must not strip its rights.
		var exists, super, bypass, login bool
		err := tx.QueryRow(ctx, `SELECT true, rolsuper, rolbypassrls, rolcanlogin FROM pg_roles WHERE rolname = $1`, name).
			Scan(&exists, &super, &bypass, &login)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if exists && (super || bypass || !login) {
			return fmt.Errorf("role %q exists and is a superuser, bypasses RLS or cannot log in; refusing to change it", name)
		}
		// format() quotes the identifier and the password literal server-side.
		var stmt string
		err = tx.QueryRow(ctx, `SELECT format(
			CASE WHEN EXISTS (SELECT FROM pg_roles WHERE rolname = $1)
			     THEN 'ALTER ROLE %1$I LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD %2$L'
			     ELSE 'CREATE ROLE %1$I LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD %2$L'
			END, $1::text, $2::text)`, name, password).Scan(&stmt)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("create login role: %w", err)
		}
		_, err = tx.Exec(ctx, fmt.Sprintf("GRANT %s TO %s", pgx.Identifier{AppRole}.Sanitize(), pgx.Identifier{name}.Sanitize()))
		return err
	})
}

// CheckRestricted fails when the pool's user is a superuser or bypasses RLS:
// the request pool must not be able to ignore the policies.
func CheckRestricted(ctx context.Context, pool *pgxpool.Pool) error {
	var user string
	var super, bypass bool
	err := pool.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).
		Scan(&user, &super, &bypass)
	if err != nil {
		return err
	}
	if super || bypass {
		return fmt.Errorf("request pool user %q is a superuser or has BYPASSRLS", user)
	}
	return nil
}
