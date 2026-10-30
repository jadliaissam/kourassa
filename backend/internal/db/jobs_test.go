package db_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// jobs is a platform table (no RLS, migration 00005): the restricted request
// role, with no org scope at all, must be able to enqueue and to claim, update
// and delete jobs, and must not be able to do anything else to the table.
func TestJobsTableAsRestrictedRole(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	id := db.NewID()
	mustInTx(t, api, db.Scope{}, func(_ *dbq.Queries, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO jobs (id, kind, run_at) VALUES ($1, 'k', now())`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET state = 'running', attempts = 1, locked_until = now() WHERE id = $1`, id); err != nil {
			return err
		}
		var got uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE id = $1 FOR UPDATE SKIP LOCKED`, id).Scan(&got); err != nil || got != id {
			t.Errorf("select for update skip locked: id=%v err=%v", got, err)
		}
		_, err := tx.Exec(ctx, `DELETE FROM jobs WHERE id = $1`, id)
		return err
	})

	// No DDL, no TRUNCATE: a request-scoped bug cannot wipe the queue.
	var canTruncate, canDDL bool
	if err := owner.QueryRow(ctx, `SELECT has_table_privilege($1, 'jobs', 'TRUNCATE'), has_schema_privilege($1, 'public', 'CREATE')`, db.AppRole).
		Scan(&canTruncate, &canDDL); err != nil {
		t.Fatal(err)
	}
	if canTruncate || canDDL {
		t.Errorf("%s: truncate=%v create=%v", db.AppRole, canTruncate, canDDL)
	}
	if err := inTx(t, api, db.Scope{}, func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `TRUNCATE jobs`)
		return err
	}); err == nil {
		t.Error("the request role truncated jobs")
	}
	// A bad row is refused by the table's own checks.
	for _, stmt := range []string{
		`INSERT INTO jobs (id, kind, run_at) VALUES (gen_random_uuid(), 'Bad Kind', now())`,
		`INSERT INTO jobs (id, kind, run_at, state) VALUES (gen_random_uuid(), 'k', now(), 'running')`,
		`INSERT INTO jobs (id, kind, run_at, payload) VALUES (gen_random_uuid(), 'k', now(), '[]')`,
		`INSERT INTO jobs (id, kind, run_at, max_attempts) VALUES (gen_random_uuid(), 'k', now(), 0)`,
	} {
		if err := inTx(t, api, db.Scope{}, func(_ *dbq.Queries, tx pgx.Tx) error { _, err := tx.Exec(ctx, stmt); return err }); err == nil {
			t.Errorf("accepted: %s", stmt)
		}
	}
}
