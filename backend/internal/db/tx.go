package db

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AppRole is the NOLOGIN role request transactions switch to. Unlike the
// connecting user (the schema owner, a superuser in production), it is
// subject to row-level security. Created by migration 00001.
const AppRole = "kourassa_app"

// Roles carried in app.role. They mirror accounts.kind.
const (
	RolePlatformAdmin = "platform_admin"
	RoleProfessor     = "professor"
	RoleStudent       = "student"
)

// Scope is who a transaction runs for. A zero OrgID means "no org": RLS then
// hides every org-scoped row. A zero AccountID and an empty Role are unset.
type Scope struct {
	OrgID     uuid.UUID // sessions.active_org_id (or the student's org)
	AccountID uuid.UUID
	Role      string // one of the Role* constants
	// ReadOnly runs the transaction as READ ONLY, so Postgres itself rejects any
	// write (SQLSTATE 25006). Impersonation sessions use it: it backstops the
	// authz rule for "reads that write".
	ReadOnly bool
}

func setting(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

// InTx runs fn in a transaction as AppRole with the scope settings
// app.org_id, app.account_id and app.role, all transaction-local (SET LOCAL
// semantics), so nothing leaks to the next user of the pooled connection. The
// role switch and the three settings cost one round trip. fn's error (or a
// panic) rolls back; otherwise the transaction commits.
//
// Every request-path query runs through InTx. Using the pool directly runs as
// the owner and bypasses RLS: that is for migrations, startup and tests only.
func InTx(ctx context.Context, pool *pgxpool.Pool, s Scope, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: accessMode(s.ReadOnly)}, func(tx pgx.Tx) error {
		// set_config('role', r, true) is SET LOCAL ROLE r.
		if _, err := tx.Exec(ctx, `SELECT set_config('role', $1, true),
			set_config('app.org_id', $2, true),
			set_config('app.account_id', $3, true),
			set_config('app.role', $4, true)`,
			AppRole, setting(s.OrgID), setting(s.AccountID), s.Role); err != nil {
			return err
		}
		return fn(tx)
	})
}

func accessMode(readOnly bool) pgx.TxAccessMode {
	if readOnly {
		return pgx.ReadOnly
	}
	return pgx.ReadWrite
}
