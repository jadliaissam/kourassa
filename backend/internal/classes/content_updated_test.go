package classes_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// TestCourseRelinkUpdatesContent (M2-T10a): linking a class to another
// course sends content.updated on that class's topic, once; a save that
// keeps the course, and another class, get none. app_course_class_ids
// answers only for the transaction's own account.
func TestCourseRelinkUpdatesContent(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	algo, reseaux := f.course(t, w.ProfA, "Algo"), f.course(t, w.ProfA, "Réseaux")
	c := f.create(t, w.ProfA, body("L3", algo, f.semA, ""))
	other := f.create(t, w.ProfA, body("L2", algo, f.semA, ""))
	count := func(class uuid.UUID) int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "class:"+class.String(), realtime.ContentUpdated).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	put := func(b string) {
		t.Helper()
		if rec := f.do("PUT", "/app/classes/"+c.ID.String(), b, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("update: %d %s", rec.Code, rec.Body)
		}
	}
	put(`{"title":"L3 bis"}`)
	if n := count(c.ID); n != 0 {
		t.Errorf("%d content.updated after a title change, want 0", n)
	}
	put(fmt.Sprintf(`{"course_id":%q}`, reseaux))
	if n := count(c.ID); n != 1 {
		t.Errorf("%d content.updated after the course changed, want 1", n)
	}
	put(fmt.Sprintf(`{"course_id":%q}`, reseaux))
	if n, m := count(c.ID), count(other.ID); n != 1 || m != 0 {
		t.Errorf("content.updated: %d on the class (want 1), %d on another class (want 0)", n, m)
	}

	// The definer lists the classes of the transaction's own account only.
	classesOf := func(scope db.Scope, owner uuid.UUID) (n int) {
		t.Helper()
		err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM app_course_class_ids($1, $2)`, algo, owner).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := classesOf(db.Scope{OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor}, w.A.Professor.ID); n != 1 {
		t.Errorf("owner: %d classes of the course, want 1", n)
	}
	if n := classesOf(db.Scope{OrgID: w.B.Org.ID, AccountID: w.B.Professor.ID, Role: db.RoleProfessor}, w.A.Professor.ID); n != 0 {
		t.Errorf("another professor passing the owner's id: %d classes, want 0", n)
	}
}
