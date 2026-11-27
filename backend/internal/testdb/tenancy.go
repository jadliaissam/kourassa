package testdb

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

// Tenant is a seeded org with one professor who is a member of it.
type Tenant struct {
	Org       dbq.Org
	Professor dbq.Account
}

// Scope is the professor's request scope in the tenant's org.
func (tn Tenant) Scope() db.Scope {
	return db.Scope{OrgID: tn.Org.ID, AccountID: tn.Professor.ID, Role: db.RoleProfessor}
}

// NewTenant seeds an org (slug must be unique in the database), a professor
// and their membership, as the owner (RLS bypassed).
func NewTenant(t testing.TB, pool *pgxpool.Pool, slug string) Tenant {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(pool)
	org, err := q.CreateOrg(ctx, dbq.CreateOrgParams{ID: db.NewID(), Name: "Org " + slug, Slug: slug, Timezone: "Africa/Casablanca", LocaleDefault: "fr"})
	if err != nil {
		t.Fatalf("seed org %s: %v", slug, err)
	}
	prof, err := q.CreateAccount(ctx, dbq.CreateAccountParams{
		ID: db.NewID(), Kind: db.RoleProfessor, Email: "prof@" + slug + ".test", DisplayName: "Prof " + slug,
	})
	if err != nil {
		t.Fatalf("seed professor %s: %v", slug, err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: org.ID, ProfessorID: prof.ID}); err != nil {
		t.Fatalf("seed membership %s: %v", slug, err)
	}
	return Tenant{Org: org, Professor: prof}
}

// CrossTenantCase describes one org-scoped resource for the cross-tenant
// suite. Later tasks add a case per org-scoped table (and, from M0-T05, per
// endpoint through the same shape). Optional funcs that are nil are skipped.
type CrossTenantCase struct {
	Name string
	// Seed creates one row belonging to tn as the owner (RLS bypassed) and
	// returns a handle the other funcs receive.
	Seed func(ctx context.Context, q *dbq.Queries, tn Tenant) (any, error)
	// SeedRaw replaces Seed for a table with no query left to write it
	// (raw SQL as the owner).
	SeedRaw func(ctx context.Context, owner dbq.DBTX, tn Tenant) (any, error)
	// Read reports whether the seeded row is visible in tx.
	Read func(ctx context.Context, tx pgx.Tx, h any) (bool, error)
	// Insert tries to create a new row belonging to victim; it must fail.
	Insert func(ctx context.Context, tx pgx.Tx, victim Tenant) error
	// Update and Delete try to change the seeded row and return the rows
	// affected; 0 rows or a permission error both count as blocked.
	Update func(ctx context.Context, tx pgx.Tx, h any) (int64, error)
	Delete func(ctx context.Context, tx pgx.Tx, h any) (int64, error)
}

// RunCrossTenant runs each case against two fresh tenants A and B with a row
// seeded in B: under A's scope (and under an empty scope) the row is
// invisible and cannot be inserted, updated or deleted; under B's scope it is
// visible, which proves each check can fail.
func RunCrossTenant(t *testing.T, cases []CrossTenantCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			pool := New(t)
			a, b := NewTenant(t, pool, "tenant-a"), NewTenant(t, pool, "tenant-b")
			var h any
			var err error
			if c.SeedRaw != nil {
				h, err = c.SeedRaw(ctx, pool, b)
			} else {
				h, err = c.Seed(ctx, dbq.New(pool), b)
			}
			if err != nil {
				t.Fatalf("seed: %v", err)
			}
			read := func(s db.Scope) bool {
				t.Helper()
				var seen bool
				err := db.InTx(ctx, pool, s, func(tx pgx.Tx) (err error) { seen, err = c.Read(ctx, tx, h); return err })
				if err != nil {
					t.Fatalf("read: %v", err)
				}
				return seen
			}
			if !read(b.Scope()) {
				t.Fatal("control: the row is not visible to its own org")
			}
			if read(a.Scope()) {
				t.Error("select: B's row is visible under A's scope")
			}
			if read(db.Scope{}) {
				t.Error("select: B's row is visible without an org scope")
			}
			if c.Insert != nil {
				err := db.InTx(ctx, pool, a.Scope(), func(tx pgx.Tx) error { return c.Insert(ctx, tx, b) })
				if !IsPermissionDenied(err) {
					t.Errorf("insert: a row for B under A's scope: err = %v, want an RLS/permission error", err)
				}
			}
			for _, w := range []struct {
				name string
				fn   func(context.Context, pgx.Tx, any) (int64, error)
			}{{"update", c.Update}, {"delete", c.Delete}} {
				if w.fn == nil {
					continue
				}
				var n int64
				err := db.InTx(ctx, pool, a.Scope(), func(tx pgx.Tx) (err error) { n, err = w.fn(ctx, tx, h); return err })
				if (err != nil && !IsPermissionDenied(err)) || n != 0 {
					t.Errorf("%s: B's row under A's scope: %d rows, err = %v", w.name, n, err)
				}
			}
			if !read(b.Scope()) {
				t.Error("B's row is gone after A's attempts")
			}
		})
	}
}

// IsPermissionDenied reports a Postgres insufficient_privilege error (42501),
// which covers both a missing grant and a row-level security violation.
func IsPermissionDenied(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42501"
}
