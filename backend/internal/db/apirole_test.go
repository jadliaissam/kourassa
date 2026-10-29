package db_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func roleURL(base, user, password string) string {
	return strings.Replace(base, "//kourassa:kourassa@", "//"+user+":"+password+"@", 1)
}

func TestEnsureLoginRole(t *testing.T) {
	url := testdb.URL(t)
	if !strings.Contains(url, "//kourassa:kourassa@") {
		t.Skip("test assumes the dev/CI DATABASE_URL credentials")
	}
	owner := testdb.Pool(t, url)
	name := "kourassa_api_" + strings.ReplaceAll(db.NewID().String(), "-", "")[20:]
	t.Cleanup(func() { _, _ = owner.Exec(context.Background(), "DROP ROLE IF EXISTS "+name) })

	if err := db.EnsureLoginRole(ctx, owner, roleURL(url, name, "pw-one")); err != nil {
		t.Fatal(err)
	}
	api := testdb.Pool(t, roleURL(url, name, "pw-one"))
	if err := db.CheckRestricted(ctx, api); err != nil {
		t.Fatal(err)
	}
	if err := db.CheckRestricted(ctx, owner); err == nil {
		t.Error("CheckRestricted accepts the superuser pool")
	}

	// Without InTx the role is still subject to RLS: a student of some org is
	// invisible, and the superuser role cannot be assumed.
	tn := testdb.NewTenant(t, owner, "api-role")
	if _, err := dbq.New(owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &tn.Org.ID, Email: "s@api.test", DisplayName: "S"}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := api.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE kind = 'student'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("login role sees %d students without a scope (err %v)", n, err)
	}
	if err := db.InTx(ctx, api, db.Scope{OrgID: tn.Org.ID}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE kind = 'student'`).Scan(&n)
	}); err != nil || n != 1 {
		t.Errorf("in the org's scope: %d students, err %v", n, err)
	}
	if _, err := api.Exec(ctx, `SET ROLE kourassa`); err == nil {
		t.Error("login role can assume the owner role")
	}
	if _, err := api.Exec(ctx, `CREATE TABLE should_fail (id int)`); err == nil {
		t.Error("login role can create tables")
	}

	// Rerunning rotates the password.
	if err := db.EnsureLoginRole(ctx, owner, roleURL(url, name, "pw-two")); err != nil {
		t.Fatal(err)
	}
	if p, err := pgxpool.New(ctx, roleURL(url, name, "pw-one")); err == nil {
		defer p.Close()
		if p.Ping(ctx) == nil {
			t.Error("old password still works")
		}
	}
	p2 := testdb.Pool(t, roleURL(url, name, "pw-two"))
	if err := p2.Ping(ctx); err != nil {
		t.Errorf("new password: %v", err)
	}
}

func TestEnsureLoginRoleRejectsBadInput(t *testing.T) {
	owner := testdb.New(t)
	for name, u := range map[string]string{
		"no password":       "postgres://kourassa_api_x@localhost/x",
		"app role":          "postgres://kourassa_app:pw@localhost/x",
		"upper case":        "postgres://Kourassa_Api:pw@localhost/x",
		"quote in name":     "postgres://a%22b:pw@localhost/x",
		"migrating user":    "postgres://kourassa:pw@localhost/x",
		"unparsable":        "://",
		"semicolon in name": "postgres://a%3Bdrop:pw@localhost/x",
	} {
		if err := db.EnsureLoginRole(ctx, owner, u); err == nil {
			t.Errorf("%s: accepted %q", name, u)
		}
	}
}

// A wrong API_DATABASE_URL naming an existing superuser must not strip its
// rights.
func TestEnsureLoginRoleRefusesExistingPrivilegedRole(t *testing.T) {
	url := testdb.URL(t)
	owner := testdb.Pool(t, url)
	name := "kourassa_su_" + strings.ReplaceAll(db.NewID().String(), "-", "")[20:]
	if _, err := owner.Exec(ctx, "CREATE ROLE "+name+" LOGIN SUPERUSER"); err != nil {
		t.Skipf("cannot create a superuser here: %v", err)
	}
	t.Cleanup(func() { _, _ = owner.Exec(context.Background(), "DROP ROLE IF EXISTS "+name) })
	if err := db.EnsureLoginRole(ctx, owner, roleURL(url, name, "pw")); err == nil {
		t.Fatal("EnsureLoginRole accepted an existing superuser")
	}
	var super bool
	if err := owner.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = $1`, name).Scan(&super); err != nil || !super {
		t.Errorf("superuser attribute changed: %v %v", super, err)
	}
}
