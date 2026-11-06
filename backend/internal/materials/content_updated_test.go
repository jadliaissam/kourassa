package materials_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/courses"
)

// TestContentUpdated (M2-T10a): every edit of a course's content emits
// exactly one content.updated per class of that course, in the change's
// transaction, with an empty payload; a save that changes nothing, a
// refused change and another course's classes get none. Each class topic
// keeps its seq without a gap, content.released included.
func TestContentUpdated(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	newCourse := func(title string) uuid.UUID {
		return decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", fmt.Sprintf(`{"title":%q,"language":"fr"}`, title), w.ProfA)).Course.ID
	}
	course, other := newCourse("Algo"), newCourse("Réseaux")
	// The other course's section, before its class exists (the copy's source).
	src := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+other.String()+"/sections", `{"title":"Couches"}`, w.ProfA)).Section.ID
	sem := f.semester(t)
	c1, c2, c3 := f.classOf(t, course, sem), f.classOf(t, course, sem), f.classOf(t, other, sem)
	base := "/app/courses/" + course.String()
	want := 0
	step := func(name string, rec *httptest.ResponseRecorder, code int, emits bool) *httptest.ResponseRecorder {
		t.Helper()
		if rec.Code != code {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if emits {
			want++
		}
		for _, c := range []uuid.UUID{c1, c2} {
			if n := f.events(t, c, courses.ContentUpdated); n != want {
				t.Errorf("%s: %d content.updated on a class of the course, want %d", name, n, want)
			}
		}
		if n := f.events(t, c3, courses.ContentUpdated); n != 0 {
			t.Errorf("%s: %d content.updated on another course's class", name, n)
		}
		return rec
	}
	sec := decode[struct{ Section courses.Section }](t, step("create section", f.do("POST", base+"/sections", `{"title":"Intro"}`, w.ProfA), http.StatusCreated, true)).Section.ID
	ch := decode[struct{ Section courses.Section }](t, step("create chapter",
		f.do("POST", base+"/sections", fmt.Sprintf(`{"title":"Histoire","parent_id":%q}`, sec), w.ProfA), http.StatusCreated, true)).Section.ID
	step("rename", f.do("PUT", base+"/sections/"+ch.String(), `{"title":"Histoire 2"}`, w.ProfA), http.StatusOK, true)
	step("rename, same title", f.do("PUT", base+"/sections/"+ch.String(), `{"title":"Histoire 2"}`, w.ProfA), http.StatusOK, false)
	items := base + "/sections/" + sec.String() + "/items"
	p1 := decode[struct{ Item courses.Item }](t, step("create page", f.do("POST", items, `{"kind":"page","title":"Bienvenue","body_md":"v1"}`, w.ProfA), http.StatusCreated, true)).Item.ID
	p2 := decode[struct{ Item courses.Item }](t, step("create link",
		f.do("POST", items, `{"kind":"link","title":"Wiki","url":"https://fr.wikipedia.org"}`, w.ProfA), http.StatusCreated, true)).Item.ID
	step("edit page", f.do("PUT", base+"/items/"+p1.String(), `{"title":"Bienvenue","body_md":"v2 secret"}`, w.ProfA), http.StatusOK, true)
	step("edit page, no change", f.do("PUT", base+"/items/"+p1.String(), `{"title":"Bienvenue","body_md":"v2 secret"}`, w.ProfA), http.StatusOK, false)
	step("reorder items", f.do("PUT", items+"/order", fmt.Sprintf(`{"ids":[%q,%q]}`, p2, p1), w.ProfA), http.StatusOK, true)
	step("reorder, refused", f.do("PUT", items+"/order", fmt.Sprintf(`{"ids":[%q]}`, p2), w.ProfA), http.StatusBadRequest, false)
	step("delete item", f.do("DELETE", base+"/items/"+p2.String(), "", w.ProfA), http.StatusNoContent, true)
	step("syllabus", f.do("PUT", base+"/syllabus", `{"syllabus_md":"# Plan"}`, w.ProfA), http.StatusOK, true)
	step("syllabus, same", f.do("PUT", base+"/syllabus", `{"syllabus_md":"# Plan"}`, w.ProfA), http.StatusOK, false)
	step("course title", f.do("PUT", base, `{"title":"Algo 2","language":"fr"}`, w.ProfA), http.StatusOK, true)
	step("copy", f.do("POST", base+"/sections/copy", fmt.Sprintf(`{"source_id":%q,"section_ids":[%q]}`, other, src), w.ProfA), http.StatusOK, true)
	step("reorder sections", f.do("PUT", base+"/sections/order", fmt.Sprintf(`{"parent_id":null,"ids":[%q,%q]}`,
		decode[struct{ Sections []courses.Section }](t, f.do("GET", base+"/sections", "", w.ProfA)).Sections[1].ID, sec), w.ProfA), http.StatusOK, true)
	// A release on one class between edits: its topic's seq goes on.
	if rec := f.do("PUT", "/app/classes/"+c1.String()+"/materials/"+sec.String(), `{"mode":"visible"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	step("delete chapter", f.do("DELETE", base+"/sections/"+ch.String(), "", w.ProfA), http.StatusNoContent, true)

	for _, c := range []uuid.UUID{c1, c2} {
		rows, err := f.owner.Query(ctx, `SELECT seq, type, payload::text FROM events WHERE topic = $1 ORDER BY seq`, "class:"+c.String())
		if err != nil {
			t.Fatal(err)
		}
		var seqs []int64
		for rows.Next() {
			var seq int64
			var typ, payload string
			if err := rows.Scan(&seq, &typ, &payload); err != nil {
				t.Fatal(err)
			}
			if typ == courses.ContentUpdated && payload != "{}" {
				t.Errorf("content.updated payload %s, want {}", payload)
			}
			seqs = append(seqs, seq)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		for i, s := range seqs {
			if s != int64(i+1) {
				t.Fatalf("class %s: seqs %v, want 1..n without a gap", c, seqs)
			}
		}
	}
}
