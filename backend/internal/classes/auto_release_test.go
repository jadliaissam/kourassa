package classes_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/db"
)

// TestClassAutoRelease (UX11-T01s): the class's own save of grade_release
// arms or disarms its draft manual columns' automatic release, and archiving
// disarms them (docs/specs/gradebook.md, Manual columns, automatically).
func TestClassAutoRelease(t *testing.T) {
	f := newFixture(t)
	a := f.world.ProfA
	c := f.create(t, a, body("L3", f.course(t, a, "Algo"), f.semA, ""))
	col := db.NewID()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points) VALUES ($1, $2, $3, 'manual', 'Oral', 20)`, col, f.world.A.Org.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	armed := func() bool {
		t.Helper()
		var at *time.Time
		if err := f.owner.QueryRow(context.Background(), `SELECT grades_auto_at FROM assessments WHERE id = $1`, col).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at != nil
	}
	path := "/app/classes/" + c.ID.String()
	step := func(method, p, b string, want bool) {
		t.Helper()
		if rec := f.do(method, p, b, a); rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, p, rec.Code, rec.Body)
		}
		if armed() != want {
			t.Fatalf("%s %s %s: armed %v, want %v", method, p, b, !want, want)
		}
	}
	if armed() {
		t.Fatal("armed at creation")
	}
	step("PUT", path, `{"grade_release":"auto"}`, true)
	step("POST", path+"/archive", ``, false)
	step("POST", path+"/unarchive", ``, true)
	step("PUT", path, `{"grade_release":"manual"}`, false)
	step("POST", path+"/archive", ``, false)
	step("POST", path+"/unarchive", ``, false)
}
