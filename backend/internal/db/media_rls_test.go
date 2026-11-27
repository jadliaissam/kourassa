package db_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestMediaColumns (MD-T01s): kourassa_app may update the media columns of
// courses and classes (and only through their RLS: the owner's course, the
// active org's class), each a foreign key to files.
func TestMediaColumns(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "media-a"), testdb.NewTenant(t, pool, "media-b")
	q := dbq.New(pool)
	class, err := seedClass(ctx, q, a)
	if err != nil {
		t.Fatal(err)
	}
	prof, org := db.NewID(), db.NewID()
	if _, err := q.CreateFile(ctx, dbq.CreateFileParams{ID: prof, OwnerKind: "professor", OwnerID: a.Professor.ID, Purpose: "course_logo",
		ObjectKey: "professors/" + a.Professor.ID.String() + "/" + prof.String(), Name: "l.png", Mime: "image/png", Size: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateFile(ctx, dbq.CreateFileParams{ID: org, OwnerKind: "org", OrgID: &a.Org.ID, OwnerID: a.Professor.ID, Purpose: "class_banner",
		ObjectKey: "orgs/" + a.Org.ID.String() + "/" + org.String(), Name: "b.png", Mime: "image/png", Size: 10}); err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ table, column string }{{"courses", "logo_file_id"}, {"courses", "banner_file_id"}, {"classes", "logo_file_id"}, {"classes", "banner_file_id"}, {"orgs", "banner_file_id"}} {
		var ok bool
		if err := pool.QueryRow(ctx, `SELECT has_column_privilege('kourassa_app', $1, $2, 'UPDATE')`, x.table, x.column).Scan(&ok); err != nil || !ok {
			t.Errorf("UPDATE (%s) on %s: %v %v", x.column, x.table, ok, err)
		}
	}
	update := func(s db.Scope, sql string, args ...any) (int64, error) {
		var n int64
		err := inTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	setCourse := `UPDATE courses SET logo_file_id = $2 WHERE id = $1`
	setClass := `UPDATE classes SET banner_file_id = $2 WHERE id = $1`
	if n, err := update(a.Scope(), setCourse, class.CourseID, prof); err != nil || n != 1 {
		t.Errorf("owner sets the course logo: %d %v", n, err)
	}
	if n, err := update(a.Scope(), setClass, class.ID, org); err != nil || n != 1 {
		t.Errorf("owner sets the class banner: %d %v", n, err)
	}
	for name, s := range map[string]db.Scope{"other professor": b.Scope(), "other professor in A's org": {OrgID: a.Org.ID, AccountID: b.Professor.ID, Role: db.RoleProfessor}} {
		if n, err := update(s, setCourse, class.CourseID, nil); err != nil || n != 0 {
			t.Errorf("%s clears the course logo: %d %v", name, n, err)
		}
	}
	if n, err := update(b.Scope(), setClass, class.ID, nil); err != nil || n != 0 {
		t.Errorf("another org clears the class banner: %d %v", n, err)
	}
	var pe *pgconn.PgError
	if _, err := update(a.Scope(), setClass, class.ID, db.NewID()); !errors.As(err, &pe) || pe.Code != "23503" {
		t.Errorf("a missing file: %v", err)
	}
}

// TestAdoptMediaFileScope (MD-T01s): app_adopt_media_file moves a media
// row from exactly its upload key to its own key, only in the caller's
// scope (the active org's file, the professor's own); anything else is left
// as it was and answers no key.
func TestAdoptMediaFileScope(t *testing.T) {
	pool := testdb.New(t)
	a, b := testdb.NewTenant(t, pool, "adopt-a"), testdb.NewTenant(t, pool, "adopt-b")
	q := dbq.New(pool)
	type file struct {
		id  uuid.UUID
		key string
	}
	create := func(org *uuid.UUID, owner uuid.UUID, purpose string, key func(id uuid.UUID) string) file {
		t.Helper()
		id := db.NewID()
		p := dbq.CreateFileParams{ID: id, OwnerKind: "professor", OwnerID: owner, Purpose: purpose, ObjectKey: key(id), Name: "l.png", Mime: "image/png", Size: 10}
		if org != nil {
			p.OwnerKind, p.OrgID = "org", org
		}
		if _, err := q.CreateFile(ctx, p); err != nil {
			t.Fatal(err)
		}
		return file{id, p.ObjectKey}
	}
	orgKey := func(id uuid.UUID) string { return "orgs/" + a.Org.ID.String() + "/" + id.String() + ".upload" }
	profKey := func(id uuid.UUID) string {
		return "professors/" + a.Professor.ID.String() + "/" + id.String() + ".upload"
	}
	orgLogo := create(&a.Org.ID, a.Professor.ID, "org_logo", orgKey)
	courseLogo := create(nil, a.Professor.ID, "course_logo", profKey)
	roster := create(&a.Org.ID, a.Professor.ID, "roster", orgKey)
	other := db.NewID()
	wrongID := create(&a.Org.ID, a.Professor.ID, "org_banner", func(uuid.UUID) string { return "orgs/" + a.Org.ID.String() + "/" + other.String() + ".upload" })
	twice := create(nil, a.Professor.ID, "class_banner", func(id uuid.UUID) string { return profKey(id) + ".upload" })
	own := create(&a.Org.ID, a.Professor.ID, "org_banner", func(id uuid.UUID) string { return "orgs/" + a.Org.ID.String() + "/" + id.String() })

	adopt := func(s db.Scope, f file) string {
		t.Helper()
		var from string
		err := inTx(t, pool, s, func(q *dbq.Queries, _ pgx.Tx) (err error) {
			from, err = q.AdoptMediaFile(ctx, f.id)
			return err
		})
		if err != nil {
			return "error: " + err.Error()
		}
		return from
	}
	key := func(f file) string {
		t.Helper()
		var k string
		if err := pool.QueryRow(ctx, `SELECT object_key FROM files WHERE id = $1`, f.id).Scan(&k); err != nil {
			t.Fatal(err)
		}
		return k
	}
	otherProfInA := db.Scope{OrgID: a.Org.ID, AccountID: b.Professor.ID, Role: db.RoleProfessor}
	refused := []struct {
		name string
		s    db.Scope
		f    file
	}{
		{"another org's admin scope", b.Scope(), orgLogo},
		{"another professor", b.Scope(), courseLogo},
		{"another professor in A's org", otherProfInA, courseLogo},
		{"no GUCs (org file)", db.Scope{}, orgLogo},
		{"no GUCs (professor file)", db.Scope{}, courseLogo},
		{"a purpose that is not media", a.Scope(), roster},
		{"another file's upload key", a.Scope(), wrongID},
		{"a doubled suffix", a.Scope(), twice},
		{"already at its own key", a.Scope(), own},
		{"no such file", a.Scope(), file{id: db.NewID()}},
	}
	for _, r := range refused {
		if got := adopt(r.s, r.f); got != "" && !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: moved from %q", r.name, got)
		}
		if r.f.key != "" && key(r.f) != r.f.key {
			t.Errorf("%s: key now %q", r.name, key(r.f))
		}
	}
	for _, f := range []file{orgLogo, courseLogo} {
		if got := adopt(a.Scope(), f); got != f.key {
			t.Errorf("own scope adopts %s: %q", f.key, got)
		}
		if want := strings.TrimSuffix(f.key, ".upload"); key(f) != want {
			t.Errorf("after adopt: %q, want %q", key(f), want)
		}
		if got := adopt(a.Scope(), f); got != "" {
			t.Errorf("adopt again: %q", got)
		}
	}
}
