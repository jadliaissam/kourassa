package assignments_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/jadliaissam/kourassa/backend/internal/grading"
)

// TestGradeArmsAutoRelease (UX11-T01s): a grade from the grading queue in a
// class in auto mode arms the column's automatic release (its check 10
// minutes later); in manual mode it arms nothing.
func TestGradeArmsAutoRelease(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	class, member := f.class(t)
	base := "/app/classes/" + class.String() + "/assignments"
	rec := f.do("POST", base, `{"title":"Devoir","max_points":10,"category_id":null,"opens_at":"","closes_at":"2026-04-10T18:00","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	d := assignment(t, rec)
	one := base + "/" + d.ID.String()
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	armed := func() *time.Time {
		t.Helper()
		var at *time.Time
		if err := f.owner.QueryRow(ctx, `SELECT grades_auto_at FROM assessments WHERE id = $1`, d.ID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	grade := func(points string) {
		t.Helper()
		if rec := f.do("PUT", one+"/grades/"+member.String(), `{"points":`+points+`,"comment":""}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("grade: %d %s", rec.Code, rec.Body)
		}
	}
	grade("6")
	if armed() != nil {
		t.Fatal("armed in manual mode")
	}
	f.exec(t, `UPDATE classes SET grade_release = 'auto' WHERE id = $1`, class)
	grade("7")
	if at := armed(); at == nil || !at.Equal(f.now.Add(grading.AutoSettle)) {
		t.Fatalf("not armed by the queue's grade: %v", at)
	}
}
