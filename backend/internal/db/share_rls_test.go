package db_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestCourseCollaboratorPolicies (M10-T04a): the collaborator policies of
// migration 00109, in the database alone. A share gives its professor reads
// (every role) and content writes (edit only) on that course's rows while
// both accounts are active professors (migration 00112 dropped the shared-org
// rule: a share across orgs works); nothing on the owner's other courses or
// files, nothing for a student or admin scope or a deactivated account, and never the share rows' writes, a course delete or an owner change.
func TestCourseCollaboratorPolicies(t *testing.T) {
	pool := testdb.New(t)
	q := dbq.New(pool)
	a, b := testdb.NewTenant(t, pool, "share-a"), testdb.NewTenant(t, pool, "share-b")
	colleague, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "c@share-a.test", DisplayName: "C"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: a.Org.ID, ProfessorID: colleague.ID}); err != nil {
		t.Fatal(err)
	}
	owner := a.Professor.ID
	course := seedShareCourse(t, pool, owner, "Partagé")
	other := seedShareCourse(t, pool, owner, "Privé")
	cs := db.Scope{OrgID: a.Org.ID, AccountID: colleague.ID, Role: db.RoleProfessor}
	share := func(prof uuid.UUID, role string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, $4, $2)
			ON CONFLICT (course_id, professor_id) DO UPDATE SET role = excluded.role`, course.course, owner, prof, role); err != nil {
			t.Fatal(err)
		}
	}
	// visible counts the rows of the course (and of the private one) a scope sees.
	visible := func(s db.Scope, c shareCourse) int {
		t.Helper()
		var n int
		mustInTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM courses WHERE id = $1)
				+ (SELECT count(*) FROM course_sections WHERE course_id = $1)
				+ (SELECT count(*) FROM course_items WHERE course_id = $1)
				+ (SELECT count(*) FROM questions WHERE course_id = $1)
				+ (SELECT count(*) FROM course_files WHERE course_id = $1)
				+ (SELECT count(*) FROM files WHERE id = $2)`, c.course, c.file).Scan(&n)
		})
		return n
	}
	// writes tries each content write and returns how many went through.
	writes := func(s db.Scope) (n int64, denied int) {
		t.Helper()
		for _, sql := range []string{
			`UPDATE courses SET syllabus_md = 'x' WHERE id = $1`,
			`UPDATE course_sections SET title = 'x' WHERE course_id = $1`,
			`UPDATE course_items SET title = 'x' WHERE course_id = $1`,
			`UPDATE questions SET prompt_md = 'x' WHERE course_id = $1`,
			`DELETE FROM course_items WHERE course_id = $1 AND kind = 'page'`,
			`DELETE FROM questions WHERE course_id = $1`,
		} {
			err := inTx(t, pool, s, func(_ *dbq.Queries, tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, sql, course.course)
				n += tag.RowsAffected()
				return err
			})
			if err != nil {
				denied++
			}
		}
		return n, denied
	}
	insertSection := func(s db.Scope, c shareCourse, ownerID uuid.UUID) error {
		return inTx(t, pool, s, func(q *dbq.Queries, _ pgx.Tx) error {
			_, err := q.CreateSection(ctx, dbq.CreateSectionParams{ID: db.NewID(), CourseID: c.course, OwnerID: ownerID, Title: "x", Position: 9})
			return err
		})
	}
	const all = 7 // the course, a section, two items, a question, a file link, a file

	// Not shared: nothing.
	if n := visible(cs, course); n != 0 {
		t.Errorf("before the share: %d rows", n)
	}

	// read: every read, no write.
	share(colleague.ID, "read")
	if n := visible(cs, course); n != all {
		t.Errorf("a reader sees %d rows, want %d", n, all)
	}
	if n := visible(cs, other); n != 0 {
		t.Errorf("a reader sees the owner's other course: %d rows", n)
	}
	if n, _ := writes(cs); n != 0 {
		t.Errorf("a reader wrote %d rows", n)
	}
	if err := insertSection(cs, course, owner); err == nil {
		t.Error("a reader inserted a section")
	}
	share(colleague.ID, "copy")
	if n, _ := writes(cs); n != 0 {
		t.Errorf("a copier wrote %d rows", n)
	}

	// The share rows: their own, read only.
	mustInTx(t, pool, cs, func(_ *dbq.Queries, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM course_collaborators`).Scan(&n); err != nil || n != 1 {
			t.Errorf("share rows seen: %d %v", n, err)
		}
		for _, sql := range []string{
			`UPDATE course_collaborators SET role = 'edit' WHERE professor_id = app_account_id()`,
			`DELETE FROM course_collaborators WHERE professor_id = app_account_id()`,
		} {
			if tag, err := tx.Exec(ctx, sql); err != nil || tag.RowsAffected() != 0 {
				t.Errorf("%s: %v %d", sql, err, tag.RowsAffected())
			}
		}
		return nil
	})
	err = inTx(t, pool, cs, func(_ *dbq.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, 'edit', $3)`, other.course, owner, colleague.ID)
		return err
	})
	if err == nil {
		t.Error("a collaborator shared the owner's course with themselves")
	}

	// edit: the content writes; still no delete of the course, no owner change.
	share(colleague.ID, "edit")
	if n, denied := writes(cs); n != 7 || denied != 0 {
		t.Errorf("an editor wrote %d rows (%d denied), want 7", n, denied)
	}
	if err := insertSection(cs, course, owner); err != nil {
		t.Errorf("an editor's section: %v", err)
	}
	if err := insertSection(cs, course, colleague.ID); err == nil {
		t.Error("a section owned by the editor in the owner's course")
	}
	if err := insertSection(cs, other, owner); err == nil {
		t.Error("an editor wrote into the owner's other course")
	}
	for _, sql := range []string{
		`DELETE FROM courses WHERE id = $1`,
		`UPDATE courses SET owner_id = app_account_id() WHERE id = $1`,
		`UPDATE files SET ref_count = 0 WHERE id = (SELECT file_id FROM course_files WHERE course_id = $1)`,
		`DELETE FROM course_files WHERE course_id = $1`,
	} {
		var affected int64
		err := inTx(t, pool, cs, func(_ *dbq.Queries, tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, course.course)
			affected = tag.RowsAffected()
			return err
		})
		if err == nil && affected != 0 {
			t.Errorf("an editor: %s changed %d rows", sql, affected)
		}
	}
	if n := visible(cs, other); n != 0 {
		t.Errorf("an editor sees the owner's other course: %d rows", n)
	}

	// The same professor in another kind of scope: nothing (the admin reads
	// every files row for the usage, files.admin_read, as before).
	for name, s := range map[string]struct {
		scope db.Scope
		want  int
	}{
		"student role":        {db.Scope{OrgID: a.Org.ID, AccountID: colleague.ID, Role: db.RoleStudent}, 0},
		"platform admin role": {db.Scope{AccountID: colleague.ID, Role: db.RolePlatformAdmin}, 1},
		"no scope":            {db.Scope{}, 0},
	} {
		if n := visible(s.scope, course); n != s.want {
			t.Errorf("%s: %d rows, want %d", name, n, s.want)
		}
	}

	// A share across orgs (owner, 2026-11-20, migration 00112): the same
	// access as one inside the org; the other org's membership never mattered.
	mine := visible(cs, course)
	share(b.Professor.ID, "edit")
	if n := visible(b.Scope(), course); n != mine || n == 0 {
		t.Errorf("a share across orgs gives %d rows, want %d", n, mine)
	}
	if n, _ := writes(b.Scope()); n == 0 {
		t.Error("an editor of another org wrote nothing")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM course_collaborators WHERE professor_id = $1`, b.Professor.ID); err != nil {
		t.Fatal(err)
	}
	if n := visible(b.Scope(), course); n != 0 {
		t.Errorf("after the share across orgs ended: %d rows", n)
	}

	// Memberships and orgs do not matter: a disabled membership and an
	// archived org leave the access as it was.
	if _, err := pool.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE professor_id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, a.Org.ID); err != nil {
		t.Fatal(err)
	}
	if n := visible(cs, course); n != mine {
		t.Errorf("membership disabled and org archived: %d rows, want %d", n, mine)
	}
	if _, err := pool.Exec(ctx, `UPDATE org_memberships SET status = 'active' WHERE professor_id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, a.Org.ID); err != nil {
		t.Fatal(err)
	}
	// The collaborator's account deactivated: nothing; back, back.
	if _, err := pool.Exec(ctx, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	if n := visible(cs, course); n != 0 {
		t.Errorf("account disabled: %d rows", n)
	}
	if _, err := pool.Exec(ctx, `UPDATE accounts SET status = 'active' WHERE id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	if n := visible(cs, course); n != mine {
		t.Errorf("account back: %d rows, want %d", n, mine)
	}
	// The share removed: nothing.
	if _, err := pool.Exec(ctx, `DELETE FROM course_collaborators WHERE professor_id = $1`, colleague.ID); err != nil {
		t.Fatal(err)
	}
	if n := visible(cs, course); n != 0 {
		t.Errorf("unshared: %d rows", n)
	}

	// The owner's own access is unchanged; B sees nothing of it.
	// (the editor deleted the page and the question, and added a section).
	if n := visible(a.Scope(), course); n != all-2+1 {
		t.Errorf("the owner sees %d rows", n)
	}

	// The helpers: the pair check is internal; the look-up finds professors only.
	err = inTx(t, pool, cs, func(_ *dbq.Queries, tx pgx.Tx) error {
		var ok bool
		return tx.QueryRow(ctx, `SELECT app_professors_share_org($1, $2)`, owner, b.Professor.ID).Scan(&ok)
	})
	if !testdb.IsPermissionDenied(err) {
		t.Errorf("app_professors_share_org from a request: %v", err)
	}
	mustInTx(t, pool, b.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		if x, err := q.FindColleague(ctx, "c@share-a.test"); err != nil || x.ID != colleague.ID {
			t.Errorf("B finds A's professor (across orgs, 00112): %+v %v", x, err)
		}
		return nil
	})
	mustInTx(t, pool, a.Scope(), func(q *dbq.Queries, _ pgx.Tx) error {
		if x, err := q.FindColleague(ctx, "C@SHARE-A.TEST"); err != nil || x.ID != colleague.ID {
			t.Errorf("A finds its colleague: %+v %v", x, err)
		}
		if x, err := q.FindColleague(ctx, "prof@share-b.test"); err != nil || x.ID != b.Professor.ID {
			t.Errorf("A finds B's professor (across orgs, 00112): %+v %v", x, err)
		}
		return nil
	})
}

type shareCourse struct{ course, file uuid.UUID }

// seedShareCourse is a course of owner with a section, a page, a file item
// (and its file), and a question, as the owner (RLS bypassed).
func seedShareCourse(t *testing.T, pool *pgxpool.Pool, owner uuid.UUID, title string) shareCourse {
	t.Helper()
	c, f, s := db.NewID(), db.NewID(), db.NewID()
	for _, x := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, $3, 'fr')`, []any{c, owner, title}},
		{`INSERT INTO files (id, owner_kind, owner_id, purpose, object_key, name, mime, size, ref_count, uploaded_at)
			VALUES ($1::uuid, 'professor', $2::uuid, 'course_file', 'professors/' || $2::text || '/' || $1::text, 'f.pdf', 'application/pdf', 10, 1, now())`, []any{f, owner}},
		{`INSERT INTO course_files (course_id, owner_id, file_id) VALUES ($1, $2, $3)`, []any{c, owner, f}},
		{`INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, 'S', 0)`, []any{s, c, owner}},
		{`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, body_md, position) VALUES ($1, $2, $3, $4, 'page', 'P', 'b', 0)`, []any{db.NewID(), c, owner, s}},
		{`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, file_id, position) VALUES ($1, $2, $3, $4, 'file', 'F', $5, 1)`, []any{db.NewID(), c, owner, s, f}},
		{`INSERT INTO questions (id, course_id, owner_id, kind, prompt_md, answer_key) VALUES ($1, $2, $3, 'true_false', 'Q', '{"value": true}')`, []any{db.NewID(), c, owner}},
	} {
		if _, err := pool.Exec(ctx, x.sql, x.args...); err != nil {
			t.Fatal(err)
		}
	}
	return shareCourse{course: c, file: f}
}
