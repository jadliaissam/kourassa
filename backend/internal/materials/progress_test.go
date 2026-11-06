package materials_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
)

type classProgressResp struct {
	Students int                   `json:"students"`
	Items    []materials.ItemCount `json:"items"`
}

type memberProgressResp struct {
	Released int                    `json:"released"`
	Done     int                    `json:"done"`
	Items    []materials.MemberItem `json:"items"`
}

// TestProgress (M2-T08 acceptance): the per-item counts and one student's
// progress match item_progress (only the class's active students count;
// the student's part lists released items only); the number of queries does
// not grow with the items or the students (no N+1); another professor, of
// the same org or another, cannot read them.
func TestProgress(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	course := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	sec := func(body string) uuid.UUID {
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course.String()+"/sections", body, w.ProfA)).Section.ID
	}
	item := func(section uuid.UUID, title string) uuid.UUID {
		body := fmt.Sprintf(`{"kind":"page","title":%q,"body_md":"x"}`, title)
		return decode[struct{ Item courses.Item }](t, f.do("POST", "/app/courses/"+course.String()+"/sections/"+section.String()+"/items", body, w.ProfA)).Item.ID
	}
	a, b := sec(`{"title":"Intro"}`), sec(`{"title":"Tris"}`)
	a1 := sec(fmt.Sprintf(`{"title":"Histoire","parent_id":%q}`, a))
	p1, p2, p3, hidden := item(a, "P1"), item(a, "P2"), item(a1, "P3"), item(b, "Secret B")
	sem := f.semester(t)
	class := f.classOf(t, course, sem)
	for _, s := range []uuid.UUID{a, a1} {
		if rec := f.do("PUT", "/app/classes/"+class.String()+"/materials/"+s.String(), `{"mode":"visible"}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
	}
	org := w.A.Org.ID
	member := func(acc uuid.UUID, status string) uuid.UUID {
		t.Helper()
		id := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, id, org, class, acc, status); err != nil {
			t.Fatal(err)
		}
		return id
	}
	n := 0
	student := func(status string) uuid.UUID {
		t.Helper()
		n++
		acc, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: fmt.Sprintf("s%d@progress.test", n), DisplayName: fmt.Sprintf("S%d", n)})
		if err != nil {
			t.Fatal(err)
		}
		return member(acc.ID, status)
	}
	done := func(m uuid.UUID, items ...uuid.UUID) {
		t.Helper()
		for _, i := range items {
			if _, err := f.owner.Exec(ctx, `INSERT INTO item_progress (member_id, item_id, class_id, org_id) VALUES ($1, $2, $3, $4)`, m, i, class, org); err != nil {
				t.Fatal(err)
			}
		}
	}
	m1 := member(w.StudentA.ID, "active")
	m2 := student("active")
	gone := student("removed")
	done(m1, p1, p3, hidden) // hidden: done before it was hidden
	done(m2, p1)
	done(gone, p1, p2)

	base := "/app/classes/" + class.String()
	classProgress := func() (classProgressResp, int64) {
		t.Helper()
		before := f.queries.Count()
		rec := f.do("GET", base+"/progress", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("progress: %d %s", rec.Code, rec.Body)
		}
		return decode[classProgressResp](t, rec), f.queries.Count() - before
	}
	memberProgress := func(m uuid.UUID) (memberProgressResp, int64) {
		t.Helper()
		before := f.queries.Count()
		rec := f.do("GET", base+"/members/"+m.String()+"/progress", "", w.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("member progress: %d %s", rec.Code, rec.Body)
		}
		return decode[memberProgressResp](t, rec), f.queries.Count() - before
	}
	// The counts match item_progress, active students only.
	want := func() map[uuid.UUID]int32 {
		t.Helper()
		rows, err := f.owner.Query(ctx, `SELECT p.item_id, count(*)::int FROM item_progress p JOIN class_members m ON m.id = p.member_id
			WHERE p.class_id = $1 AND m.status = 'active' GROUP BY p.item_id`, class)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[uuid.UUID]int32{}
		for rows.Next() {
			var id uuid.UUID
			var c int32
			if err := rows.Scan(&id, &c); err != nil {
				t.Fatal(err)
			}
			out[id] = c
		}
		return out
	}
	check := func(got classProgressResp) {
		t.Helper()
		wc := want()
		for _, it := range got.Items {
			if it.Done != wc[it.ID] {
				t.Errorf("item %s: done %d, item_progress says %d", it.Title, it.Done, wc[it.ID])
			}
		}
	}
	got, q1 := classProgress()
	if got.Students != 2 || len(got.Items) != 4 {
		t.Fatalf("class progress: %+v", got)
	}
	counts := map[uuid.UUID]int32{}
	for _, it := range got.Items {
		counts[it.ID] = it.Done
	}
	if counts[p1] != 2 || counts[p2] != 0 || counts[p3] != 1 || counts[hidden] != 1 {
		t.Errorf("counts: %+v", counts)
	}
	check(got)
	// One student: the released items in reading order, the hidden one not.
	mp, mq1 := memberProgress(m1)
	if mp.Released != 3 || mp.Done != 2 || len(mp.Items) != 3 || mp.Items[0].ID != p1 || mp.Items[1].ID != p2 || mp.Items[2].ID != p3 ||
		mp.Items[0].DoneAt == nil || mp.Items[1].DoneAt != nil || mp.Items[2].DoneAt == nil || mp.Items[2].SectionTitle != "Histoire" {
		t.Errorf("member progress: %+v", mp)
	}
	if gp, _ := memberProgress(gone); gp.Released != 3 || gp.Done != 2 {
		t.Errorf("a removed member keeps their history: %+v", gp)
	}

	// No N+1: more items, sections and students, same number of queries.
	c := sec(`{"title":"Graphes"}`)
	if rec := f.do("PUT", base+"/materials/"+c.String(), `{"mode":"visible"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	more := []uuid.UUID{}
	for i := range 6 {
		more = append(more, item(c, fmt.Sprintf("G%d", i)))
	}
	for range 5 {
		done(student("active"), more...)
	}
	done(m1, more[:3]...)
	got, q2 := classProgress()
	// A fixed count: begin, the request scope, the class, the reads (two),
	// commit.
	if q1 == 0 || mq1 == 0 || q1 > 6 || mq1 > 6 {
		t.Fatalf("queries: class progress %d, member progress %d, want 1..6", q1, mq1)
	}
	if q2 != q1 {
		t.Errorf("class progress: %d queries, then %d with more rows", q1, q2)
	}
	if got.Students != 7 || len(got.Items) != 10 {
		t.Errorf("class progress after: students %d, items %d", got.Students, len(got.Items))
	}
	check(got)
	mp, mq2 := memberProgress(m1)
	if mq2 != mq1 {
		t.Errorf("member progress: %d queries, then %d with more rows", mq1, mq2)
	}
	if mp.Released != 9 || mp.Done != 5 {
		t.Errorf("member progress after: %+v", mp)
	}

	// Access: another org's professor, a same-org professor, a student, an
	// unknown member, a member of another class.
	prof2, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@progress.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, prof2.ID); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, prof2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	p2c := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	paths := []string{base + "/progress", base + "/members/" + m1.String() + "/progress"}
	for _, path := range paths {
		for name, c := range map[string]*http.Cookie{"other org": w.ProfB, "same-org professor": p2c} {
			rec := f.do("GET", path, "", c)
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, path, rec.Code)
			}
			if body := rec.Body.String(); rec.Code == http.StatusOK || strings.Contains(body, "Secret B") || strings.Contains(body, "Histoire") {
				t.Errorf("%s %s leaks: %s", name, path, body)
			}
		}
		if rec := f.do("GET", path, "", w.StudentAC); rec.Code != http.StatusForbidden {
			t.Errorf("student %s: %d", path, rec.Code)
		}
	}
	if rec := f.do("GET", base+"/members/"+uuid.NewString()+"/progress", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown member: %d", rec.Code)
	}
	other := f.classOf(t, course, sem)
	if rec := f.do("GET", "/app/classes/"+other.String()+"/members/"+m1.String()+"/progress", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("a member of another class: %d", rec.Code)
	}

	// The release rule on the student's part: a chapter released "visible"
	// under a hidden section, and a section opening in an hour, each with a
	// done item, are neither listed nor counted until they open.
	release := func(s uuid.UUID, body string) {
		t.Helper()
		if rec := f.do("PUT", base+"/materials/"+s.String(), body, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("release: %d %s", rec.Code, rec.Body)
		}
	}
	b1 := sec(fmt.Sprintf(`{"title":"Sous Tris","parent_id":%q}`, b))
	release(b1, `{"mode":"visible"}`)
	underHidden := item(b1, "Sous secret")
	d := sec(`{"title":"Plus tard"}`)
	release(d, `{"mode":"scheduled","opens_at":"2026-03-21T13:00"}`) // 13:00Z, an hour after f.now
	later := item(d, "Bientôt")
	done(m1, underHidden, later)
	listed := func(mp memberProgressResp, id uuid.UUID) bool {
		for _, it := range mp.Items {
			if it.ID == id {
				return true
			}
		}
		return false
	}
	mp, _ = memberProgress(m1)
	if mp.Released != 9 || mp.Done != 5 || listed(mp, underHidden) || listed(mp, later) {
		t.Errorf("unreleased items reach the student's progress: %+v", mp)
	}
	if got, _ := classProgress(); len(got.Items) != 12 {
		t.Errorf("the class counts list every item: %d", len(got.Items))
	}
	*f.now = f.now.Add(90 * time.Minute)
	mp, _ = memberProgress(m1)
	if mp.Released != 10 || mp.Done != 6 || !listed(mp, later) || listed(mp, underHidden) {
		t.Errorf("once open, the scheduled section counts (the chapter under a hidden section still not): %+v", mp)
	}
}
