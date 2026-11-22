package materials_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
)

type overviewResp struct {
	CourseID        uuid.UUID      `json:"course_id"`
	Students        int            `json:"students"`
	NotifyOnRelease bool           `json:"notify_on_release"`
	Counts          map[string]int `json:"counts"`
	Progress        struct {
		Percent      *int       `json:"percent"`
		Done         int        `json:"done"`
		Possible     int        `json:"possible"`
		VisibleItems int        `json:"visible_items"`
		LastActivity *time.Time `json:"last_activity_at"`
	} `json:"progress"`
	NotFinished struct {
		Count int `json:"count"`
	} `json:"not_finished"`
	Sections []materials.StatsNode `json:"sections"`
}

type supportsWorld struct {
	f                 fixture
	course, class     uuid.UUID
	other             uuid.UUID
	a, a1, b, c       uuid.UUID
	ap1, ap2, c1, bp1 uuid.UUID
	base              string
	students          []uuid.UUID // accounts of s1..s5 (active)
	members           []uuid.UUID
	pending, removed  uuid.UUID
	elsewhere         uuid.UUID
	elsewhereAccount  uuid.UUID
	pendingAccount    uuid.UUID
	removedAccount    uuid.UUID
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func (f fixture) student(t *testing.T, class uuid.UUID, name, status string) (account, member uuid.UUID) {
	t.Helper()
	account, member = db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, $4)`, account, f.w.A.Org.ID, account.String()+"@s.test", name)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, $5)`, member, f.w.A.Org.ID, class, account, status)
	return
}

func (f fixture) done(t *testing.T, class, member, item uuid.UUID, at string) {
	t.Helper()
	f.exec(t, `INSERT INTO item_progress (member_id, item_id, class_id, org_id, done_at) VALUES ($1, $2, $3, $4, $5::timestamptz)`, member, item, class, f.w.A.Org.ID, at)
}

// newSupports builds: sections A (items ap1, ap2; chapter a1 with c1), B (bp1),
// C (empty); five active students, a pending, a removed, and a student of
// another class of the course. Nothing is released.
func newSupports(t *testing.T) supportsWorld {
	t.Helper()
	f := newFixture(t)
	w := f.w
	s := supportsWorld{f: f}
	s.course = decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	sec := func(body string) uuid.UUID {
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+s.course.String()+"/sections", body, w.ProfA)).Section.ID
	}
	item := func(section uuid.UUID, title string) uuid.UUID {
		body := fmt.Sprintf(`{"kind":"page","title":%q,"body_md":"x"}`, title)
		return decode[struct{ Item courses.Item }](t, f.do("POST", "/app/courses/"+s.course.String()+"/sections/"+section.String()+"/items", body, w.ProfA)).Item.ID
	}
	s.a, s.b, s.c = sec(`{"title":"Intro"}`), sec(`{"title":"Tris"}`), sec(`{"title":"Graphes"}`)
	s.a1 = sec(fmt.Sprintf(`{"title":"Histoire","parent_id":%q}`, s.a))
	s.ap1, s.ap2, s.c1, s.bp1 = item(s.a, "AP1"), item(s.a, "AP2"), item(s.a1, "C1"), item(s.b, "BP1")
	sem := f.semester(t)
	s.class, s.other = f.classOf(t, s.course, sem), f.classOf(t, s.course, sem)
	s.base = "/app/classes/" + s.class.String() + "/materials"
	for i := 1; i <= 5; i++ {
		acc, m := f.student(t, s.class, fmt.Sprintf("S%d", i), "active")
		s.students, s.members = append(s.students, acc), append(s.members, m)
	}
	s.pendingAccount, s.pending = f.student(t, s.class, "Pending", "pending")
	s.removedAccount, s.removed = f.student(t, s.class, "Removed", "removed")
	s.elsewhereAccount, s.elsewhere = f.student(t, s.other, "Elsewhere", "active")
	return s
}

func (s supportsWorld) set(t *testing.T, section uuid.UUID, body string) {
	t.Helper()
	if rec := s.f.do("PUT", s.base+"/"+section.String(), body, s.f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}
}

func (s supportsWorld) overview(t *testing.T) overviewResp {
	t.Helper()
	rec := s.f.do("GET", s.base+"/overview", "", s.f.w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body)
	}
	return decode[overviewResp](t, rec)
}

type bulkResp struct {
	Changed  int         `json:"changed"`
	Sections []uuid.UUID `json:"sections"`
}

func (s supportsWorld) bulk(t *testing.T, body string, code int) bulkResp {
	t.Helper()
	rec := s.f.do("POST", s.base+"/release", body, s.f.w.ProfA)
	if rec.Code != code {
		t.Fatalf("bulk %s: %d %s", body, rec.Code, rec.Body)
	}
	if code != http.StatusOK {
		return bulkResp{}
	}
	return decode[bulkResp](t, rec)
}

func (s supportsWorld) audits(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := s.f.owner.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2`, action, s.class).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestSupportsOverview (UX6-T01s): item and section counts, percentages and
// the not-finished students count only the class's active students (a pending
// and a removed member and another class's student are never counted),
// states and the parent rule, last activity, and paging.
func TestSupportsOverview(t *testing.T) {
	s := newSupports(t)
	f := s.f
	s.set(t, s.a, `{"mode":"visible"}`)
	s.set(t, s.a1, `{"mode":"visible"}`)
	s.set(t, s.b, `{"mode":"scheduled","opens_at":"2026-04-01T10:00"}`)
	// s1 finished A's three items; s2 one; s3 only the hidden BP1 (not an item the class sees: s3 has not finished anything).
	for _, it := range []uuid.UUID{s.ap1, s.ap2, s.c1} {
		f.done(t, s.class, s.members[0], it, "2026-03-21T10:00:00Z")
	}
	f.done(t, s.class, s.members[1], s.ap1, "2026-03-20T10:00:00Z")
	f.done(t, s.class, s.members[2], s.bp1, "2026-03-19T10:00:00Z")
	// Never counted: a removed member, a pending one, another class's student.
	f.done(t, s.class, s.removed, s.ap1, "2026-03-22T10:00:00Z")
	f.done(t, s.class, s.pending, s.ap1, "2026-03-22T10:00:00Z")
	f.done(t, s.other, s.elsewhere, s.ap1, "2026-03-22T10:00:00Z")

	o := s.overview(t)
	if o.CourseID != s.course || o.Students != 5 || !o.NotifyOnRelease {
		t.Fatalf("head: %+v", o)
	}
	if o.Counts["visible"] != 2 || o.Counts["scheduled"] != 1 || o.Counts["hidden"] != 1 || o.Counts["after_item"] != 0 {
		t.Errorf("counts: %v", o.Counts)
	}
	// 3 visible items x 5 students; 3 + 1 done there (BP1 is hidden).
	if o.Progress.Possible != 15 || o.Progress.Done != 4 || o.Progress.VisibleItems != 3 || o.Progress.Percent == nil || *o.Progress.Percent != 27 {
		t.Errorf("progress: %+v", o.Progress)
	}
	if o.Progress.LastActivity == nil || !o.Progress.LastActivity.Equal(time.Date(2026, 3, 21, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("last activity (removed, pending and other class's rows must not count): %v", o.Progress.LastActivity)
	}
	if o.NotFinished.Count != 3 {
		t.Errorf("not finished: %d, want 3 (S3, S4, S5)", o.NotFinished.Count)
	}
	if len(o.Sections) != 3 {
		t.Fatalf("sections: %d", len(o.Sections))
	}
	a, b, c := o.Sections[0], o.Sections[1], o.Sections[2]
	if a.ID != s.a || a.State != "visible" || !a.Visible || len(a.Items) != 2 || a.Items[0].Done != 2 || a.Items[1].Done != 1 {
		t.Errorf("A: %+v", a)
	}
	if a.Items[0].DonePct == nil || *a.Items[0].DonePct != 40 || a.Items[0].LastDoneAt == nil || !a.Items[0].LastDoneAt.Equal(time.Date(2026, 3, 21, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("AP1: %+v", a.Items[0])
	}
	if a.DonePct == nil || *a.DonePct != 30 || a.CompletedStudents == nil || *a.CompletedStudents != 1 || a.SubtreeCompletedStudents == nil || *a.SubtreeCompletedStudents != 1 {
		t.Errorf("A progress: pct %v completed %v subtree %v", a.DonePct, a.CompletedStudents, a.SubtreeCompletedStudents)
	}
	if a.Chapters == nil || len(*a.Chapters) != 1 {
		t.Fatalf("A chapters: %+v", a.Chapters)
	}
	if ch := (*a.Chapters)[0]; ch.ID != s.a1 || !ch.Visible || ch.HeldBySection || ch.DonePct == nil || *ch.DonePct != 20 || ch.Items[0].Kind != "page" {
		t.Errorf("a1: %+v", ch)
	}
	if b.State != "scheduled" || b.Visible || b.Items[0].Done != 1 || b.Items[0].LastDoneAt == nil {
		t.Errorf("B: %+v", b)
	}
	if c.State != "hidden" || len(c.Items) != 0 || c.DonePct != nil || c.CompletedStudents != nil {
		t.Errorf("C: %+v", c)
	}
	// A chapter released under a section that is not: held.
	s.set(t, s.a, `{"mode":"hidden"}`)
	o = s.overview(t)
	if ch := (*o.Sections[0].Chapters)[0]; ch.Visible || !ch.HeldBySection || ch.State != "visible" {
		t.Errorf("held chapter: %+v", ch)
	}
	s.set(t, s.a, `{"mode":"visible"}`)

	// Paging of the not-finished students: name order, a cursor, the total.
	type page struct {
		Count    int `json:"count"`
		Students []materials.NotFinishedStudent
		Next     string `json:"next"`
	}
	p1 := decode[page](t, f.do("GET", s.base+"/not-finished?limit=1", "", f.w.ProfA))
	if p1.Count != 3 || len(p1.Students) != 1 || p1.Students[0].DisplayName != "S3" || p1.Students[0].AccountID != s.students[2] || p1.Students[0].ID != s.members[2] || p1.Next == "" {
		t.Fatalf("page 1: %+v", p1)
	}
	p2 := decode[page](t, f.do("GET", s.base+"/not-finished?limit=1&cursor="+p1.Next, "", f.w.ProfA))
	if len(p2.Students) != 1 || p2.Students[0].DisplayName != "S4" || p2.Next == "" {
		t.Fatalf("page 2: %+v", p2)
	}
	p3 := decode[page](t, f.do("GET", s.base+"/not-finished?limit=1&cursor="+p2.Next, "", f.w.ProfA))
	if len(p3.Students) != 1 || p3.Students[0].DisplayName != "S5" || p3.Next != "" {
		t.Fatalf("page 3: %+v", p3)
	}
	// B is released now: s3's mark on its item counts, s3 is no longer listed.
	s.set(t, s.b, `{"mode":"visible"}`)
	if o := s.overview(t); o.NotFinished.Count != 2 {
		t.Errorf("after releasing B: %d, want 2 (S4, S5)", o.NotFinished.Count)
	}
	// Nothing released: everybody is listed (nobody could finish anything).
	s.bulk(t, `{"mode":"hidden"}`, http.StatusOK)
	if o := s.overview(t); o.NotFinished.Count != 5 {
		t.Errorf("nothing released: %d, want 5", o.NotFinished.Count)
	}
	for _, q := range []string{"limit=0", "limit=101", "limit=x", "cursor=!!"} {
		if rec := f.do("GET", s.base+"/not-finished?"+q, "", f.w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	// Another class of the course sees only its own students (nothing is
	// released there: its one student is listed, ours are not).
	oth := decode[page](t, f.do("GET", "/app/classes/"+s.other.String()+"/materials/not-finished", "", f.w.ProfA))
	if oth.Count != 1 || len(oth.Students) != 1 || oth.Students[0].DisplayName != "Elsewhere" {
		t.Errorf("other class: %+v", oth)
	}
	// An empty class: no percentage.
	empty := f.classOf(t, s.course, f.semester2(t))
	eo := decode[overviewResp](t, f.do("GET", "/app/classes/"+empty.String()+"/materials/overview", "", f.w.ProfA))
	if eo.Students != 0 || eo.Progress.Percent != nil || eo.NotFinished.Count != 0 || eo.Sections[0].Items[0].DonePct != nil {
		t.Errorf("empty class: %+v", eo)
	}
}

// semester2 is another semester of org A (a second class needs none, but the
// helper keeps the fixture's year).
func (f fixture) semester2(t *testing.T) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, f.w.A.Org.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestSupportsBulkRelease: show all and hide all (the class, or one section
// with its chapters) in one transaction, idempotent, audited, with the events
// and the refusals; nothing changes on a refusal.
func TestSupportsBulkRelease(t *testing.T) {
	s := newSupports(t)
	f := s.f
	released := func() int { return f.events(t, s.class, materials.ContentReleased) }
	hidden := func() int { return f.events(t, s.class, materials.ContentHidden) }
	rows := func() int {
		var n int
		if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM class_section_release WHERE class_id = $1`, s.class).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	s.set(t, s.a, `{"mode":"visible"}`)
	s.set(t, s.b, `{"mode":"scheduled","opens_at":"2026-04-01T10:00"}`)
	base := released()

	// Show all: A is already visible; the other three change.
	r := s.bulk(t, `{"mode":"visible"}`, http.StatusOK)
	if r.Changed != 3 || len(r.Sections) != 3 || rows() != 4 {
		t.Fatalf("show all: %+v rows %d", r, rows())
	}
	o := s.overview(t)
	if o.Counts["visible"] != 4 || o.Counts["hidden"] != 0 || o.Counts["scheduled"] != 0 {
		t.Errorf("counts after show all: %v", o.Counts)
	}
	if !f.visible(t, s.class, s.a1) || !f.visible(t, s.class, s.b) {
		t.Error("the database rule does not show the released sections")
	}
	var at *time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT released_at FROM class_section_release WHERE class_id = $1 AND section_id = $2`, s.class, s.b).Scan(&at); err != nil || at == nil {
		t.Errorf("released_at of the scheduled one: %v %v", at, err)
	}
	if released() != base+1 || s.audits(t, "class.material_bulk_release") != 1 {
		t.Errorf("one event and one audit expected: %d events (was %d), %d audits", released(), base, s.audits(t, "class.material_bulk_release"))
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'class.material_bulk_release' AND target_id = $1`, s.class).Scan(&meta); err != nil || meta == "" {
		t.Fatalf("audit meta: %v", err)
	}
	// Idempotent: nothing written, audited or emitted.
	if r := s.bulk(t, `{"mode":"visible"}`, http.StatusOK); r.Changed != 0 || len(r.Sections) != 0 || released() != base+1 || s.audits(t, "class.material_bulk_release") != 1 {
		t.Errorf("repeat: %+v", r)
	}

	// Hide one section: it and its chapter; B stays.
	r = s.bulk(t, fmt.Sprintf(`{"mode":"hidden","section_id":%q}`, s.a), http.StatusOK)
	if r.Changed != 2 || f.visible(t, s.class, s.a) || f.visible(t, s.class, s.a1) || !f.visible(t, s.class, s.b) || hidden() != 1 {
		t.Errorf("hide section: %+v hidden events %d", r, hidden())
	}
	if r := s.bulk(t, fmt.Sprintf(`{"mode":"hidden","section_id":%q}`, s.a), http.StatusOK); r.Changed != 0 || hidden() != 1 {
		t.Errorf("hide section twice: %+v", r)
	}
	// Show one chapter alone, under a hidden section: released, not seen.
	if r := s.bulk(t, fmt.Sprintf(`{"mode":"visible","section_id":%q}`, s.a1), http.StatusOK); r.Changed != 1 || f.visible(t, s.class, s.a1) {
		t.Errorf("show chapter: %+v", r)
	}

	// A prerequisite held by a section outside the scope refuses the hide,
	// and nothing changes (all or nothing).
	s.set(t, s.a, `{"mode":"visible"}`)
	s.set(t, s.c, fmt.Sprintf(`{"mode":"after_item","prerequisite_item_id":%q}`, s.bp1)) // C comes after B
	n := rows()
	s.bulk(t, fmt.Sprintf(`{"mode":"hidden","section_id":%q}`, s.b), http.StatusConflict)
	if rows() != n || !f.visible(t, s.class, s.b) {
		t.Error("a refused bulk changed something")
	}
	// Hide all removes the dependent too, so it is allowed.
	hiddenBefore := hidden() // C went from visible to after_item: its own hide event
	r = s.bulk(t, `{"mode":"hidden"}`, http.StatusOK)
	if r.Changed != n || rows() != 0 || hidden() != hiddenBefore+1 {
		t.Errorf("hide all: %+v rows %d hidden events %d (had %d rows)", r, rows(), hidden(), n)
	}
	// Show all turns an after_item section into a visible one.
	s.set(t, s.b, `{"mode":"visible"}`)
	s.set(t, s.c, fmt.Sprintf(`{"mode":"after_item","prerequisite_item_id":%q}`, s.bp1))
	if r := s.bulk(t, `{"mode":"visible"}`, http.StatusOK); r.Changed != 3 || !f.visible(t, s.class, s.c) {
		t.Errorf("show all over after_item: %+v", r)
	}

	// Refusals.
	s.bulk(t, `{"mode":"later"}`, http.StatusBadRequest)
	s.bulk(t, `{}`, http.StatusBadRequest)
	s.bulk(t, `{"mode":"visible","section_id":"nope"}`, http.StatusNotFound)
	s.bulk(t, fmt.Sprintf(`{"mode":"visible","section_id":%q}`, uuid.New()), http.StatusNotFound)
	otherCourse := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"BDD","language":"fr"}`, f.w.ProfA)).Course.ID
	foreign := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+otherCourse.String()+"/sections", `{"title":"X"}`, f.w.ProfA)).Section.ID
	s.bulk(t, fmt.Sprintf(`{"mode":"visible","section_id":%q}`, foreign), http.StatusNotFound)
}

// TestSupportsNotifySwitch: the release notification switch is on by default
// (the bell has always gone out), the professor can turn it off, and off
// silences all three paths (a single release, the sweeper, the bulk release);
// on again, a bulk release sends one bell for the whole action, only the class's active
// students. Each change is audited once.
func TestSupportsNotifySwitch(t *testing.T) {
	s := newSupports(t)
	f := s.f
	bells := func(acc uuid.UUID) int { return len(nt.Payloads(t, f.owner, acc, notify.ContentReleased)) }
	if !s.overview(t).NotifyOnRelease {
		t.Fatal("the switch is off by default")
	}
	// On: a single release tells.
	s.set(t, s.a, `{"mode":"visible"}`)
	for _, acc := range s.students {
		if bells(acc) != 1 {
			t.Fatalf("a single release with the switch on: %d bells", bells(acc))
		}
	}
	// Off: audited once, a repeat is silent.
	put := func(body string) int { return f.do("PUT", s.base+"/settings", body, f.w.ProfA).Code }
	if put(`{"notify_on_release":false}`) != http.StatusOK || put(`{"notify_on_release":false}`) != http.StatusOK || s.audits(t, "class.material_settings") != 1 || s.overview(t).NotifyOnRelease {
		t.Fatalf("switch off: audits %d", s.audits(t, "class.material_settings"))
	}
	if put(`{}`) != http.StatusBadRequest || put(`{"notify_on_release":"yes"}`) != http.StatusBadRequest {
		t.Error("invalid settings accepted")
	}
	// Off silences the single release, the sweeper and the bulk release.
	s.set(t, s.b, `{"mode":"scheduled","opens_at":"2026-03-21T13:00"}`)
	*f.now = f.now.Add(2 * time.Hour)
	if err := f.svc.ReleaseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.set(t, s.c, `{"mode":"visible"}`)
	// The sweeper really released B (stamped, audited) before we count bells.
	var stamp *time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT released_at FROM class_section_release WHERE class_id = $1 AND section_id = $2`, s.class, s.b).Scan(&stamp); err != nil || stamp == nil {
		t.Fatalf("the sweeper did not stamp B: %v %v", stamp, err)
	}
	if s.audits(t, "class.material_released") != 1 {
		t.Fatalf("class.material_released audits: %d, want 1", s.audits(t, "class.material_released"))
	}
	s.bulk(t, `{"mode":"hidden"}`, http.StatusOK)
	s.bulk(t, `{"mode":"visible"}`, http.StatusOK)
	for _, acc := range s.students {
		if bells(acc) != 1 { // the first release only
			t.Fatalf("a bell with the switch off: %d", bells(acc))
		}
	}
	// Back on: a bulk show of A (with a1), B and C is one bell, not four.
	s.bulk(t, `{"mode":"hidden"}`, http.StatusOK)
	if put(`{"notify_on_release":true}`) != http.StatusOK || s.audits(t, "class.material_settings") != 2 {
		t.Fatal("switch on")
	}
	s.bulk(t, `{"mode":"visible"}`, http.StatusOK)
	for _, acc := range s.students {
		if bells(acc) != 2 {
			t.Fatalf("%d bells, want 2 (the first release and one for the bulk show)", bells(acc))
		}
		if nt.Told(t, f.owner, acc, notify.ContentReleased) != 2 {
			t.Fatalf("notification.created: %d, want 2 (one per notifying action)", nt.Told(t, f.owner, acc, notify.ContentReleased))
		}
	}
	for _, acc := range []uuid.UUID{s.pendingAccount, s.removedAccount, s.elsewhereAccount} {
		if bells(acc) != 0 {
			t.Errorf("a non-member or inactive member was told: %d", bells(acc))
		}
	}
	// The bulk bell names no section (several are new): a count, no title.
	last := nt.Payloads(t, f.owner, s.students[0], notify.ContentReleased)[1]
	if last["sections"] != float64(3) || last["section_title"] != nil || last["section"] != nil || last["class_title"] == nil {
		t.Errorf("bulk bell payload: %v", last)
	}
	// Repeat: nothing new. A single release tells once more.
	s.bulk(t, `{"mode":"visible"}`, http.StatusOK)
	if bells(s.students[0]) != 2 {
		t.Errorf("repeat told again: %d", bells(s.students[0]))
	}
	s.set(t, s.c, `{"mode":"hidden"}`)
	s.set(t, s.c, `{"mode":"visible"}`)
	if bells(s.students[0]) != 3 {
		t.Errorf("a single release with the switch on: %d", bells(s.students[0]))
	}
	// A bulk action that makes one section new names it.
	s.bulk(t, fmt.Sprintf(`{"mode":"hidden","section_id":%q}`, s.c), http.StatusOK)
	s.bulk(t, fmt.Sprintf(`{"mode":"visible","section_id":%q}`, s.c), http.StatusOK)
	if ps := nt.Payloads(t, f.owner, s.students[0], notify.ContentReleased); len(ps) != 4 || ps[3]["section_title"] != "Graphes" || ps[3]["sections"] != nil {
		t.Errorf("a one-section bulk bell: %v", ps)
	}
}

// TestSupportsAccess: every new route, for another professor and another
// org's professor (404, also for another class's ids), a student (403), an
// impersonation (reads allowed, writes 403), an archived class (reads, and
// writes 409).
func TestSupportsAccess(t *testing.T) {
	s := newSupports(t)
	f := s.f
	w := f.w
	s.set(t, s.a, `{"mode":"visible"}`)
	// A colleague in the same org (with a course and a section of their own).
	ctx := context.Background()
	colleagueAcc, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "colleague@world-a.test", DisplayName: "Colleague"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbq.New(f.owner).AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: w.A.Org.ID, ProfessorID: colleagueAcc.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, colleagueAcc, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	colleague := &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	foreignSection := func(c *http.Cookie) string {
		course := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Autre","language":"fr"}`, c)).Course.ID
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course.String()+"/sections", `{"title":"X"}`, c)).Section.ID.String()
	}
	rowsBefore := func() string {
		var out string
		if err := f.owner.QueryRow(ctx, `SELECT coalesce(string_agg(section_id::text || mode, ',' ORDER BY section_id), '') FROM class_section_release WHERE class_id = $1`, s.class).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := rowsBefore()
	// A section id of a colleague's course or of another org's course is 404
	// for the owner, and nothing changes.
	for name, sid := range map[string]string{"a colleague's course": foreignSection(colleague), "another org's course": foreignSection(w.ProfB)} {
		for _, mode := range []string{"visible", "hidden"} {
			if rec := f.do("POST", s.base+"/release", fmt.Sprintf(`{"mode":%q,"section_id":%q}`, mode, sid), w.ProfA); rec.Code != http.StatusNotFound {
				t.Errorf("bulk %s with %s's section: %d", mode, name, rec.Code)
			}
		}
	}
	if rowsBefore() != before {
		t.Error("a refused bulk changed the releases")
	}
	routes := []struct {
		method, path, body string
		write              bool
	}{
		{"GET", "/overview", "", false},
		{"GET", "/not-finished", "", false},
		{"PUT", "/settings", `{"notify_on_release":false}`, true},
		{"POST", "/release", `{"mode":"hidden"}`, true},
	}
	for _, rt := range routes {
		path := s.base + rt.path
		for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB, "a colleague of the same org": colleague} {
			if rec := f.do(rt.method, path, rt.body, c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d", name, rt.path, rec.Code)
			}
		}
		for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
			if rec := f.do(rt.method, path, rt.body, c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, rt.path, rec.Code)
			}
		}
		if rec := f.do(rt.method, path, rt.body, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("anonymous %s: %d", rt.path, rec.Code)
		}
		rec := f.do(rt.method, path, rt.body, w.ImpersonatingA)
		if rt.write && rec.Code != http.StatusForbidden || !rt.write && rec.Code != http.StatusOK {
			t.Errorf("impersonation %s: %d", rt.path, rec.Code)
		}
	}
	// Nothing was changed by the refused calls.
	if rowsBefore() != before || !s.overview(t).NotifyOnRelease {
		t.Error("a refused call changed the class")
	}
	// An archived class: reads work, writes are 409.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, s.class)
	for _, rt := range routes {
		rec := f.do(rt.method, s.base+rt.path, rt.body, w.ProfA)
		if rt.write && rec.Code != http.StatusConflict || !rt.write && rec.Code != http.StatusOK {
			t.Errorf("archived %s: %d %s", rt.path, rec.Code, rec.Body)
		}
	}
	// An unknown class.
	if rec := f.do("GET", "/app/classes/"+uuid.NewString()+"/materials/overview", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown class: %d", rec.Code)
	}
}

// TestSupportsRecipients: the aggregates count the bell's recipients, active
// members of ACTIVE accounts (a disabled account is neither told nor
// counted, and its marks do not count).
func TestSupportsRecipients(t *testing.T) {
	s := newSupports(t)
	f := s.f
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, s.students[4])
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion' WHERE id = $1`, s.students[3])
	s.set(t, s.a, `{"mode":"visible"}`)
	f.done(t, s.class, s.members[4], s.ap1, "2026-03-22T10:00:00Z") // a disabled account's mark
	f.done(t, s.class, s.members[0], s.ap1, "2026-03-21T10:00:00Z")
	o := s.overview(t)
	told := 0
	for _, acc := range s.students {
		told += len(nt.Payloads(t, f.owner, acc, notify.ContentReleased))
	}
	if o.Students != 3 || told != 3 {
		t.Errorf("students %d, told %d, want 3 and 3", o.Students, told)
	}
	if it := o.Sections[0].Items[0]; it.Done != 1 || it.LastDoneAt == nil || !it.LastDoneAt.Equal(time.Date(2026, 3, 21, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("a disabled account's mark counted: %+v", it)
	}
	// Not finished: S2 and S3 (S4, S5 are inactive, S1 finished AP1).
	if o.NotFinished.Count != 2 {
		t.Errorf("not finished: %d, want 2", o.NotFinished.Count)
	}
	page := decode[struct {
		Count    int `json:"count"`
		Students []materials.NotFinishedStudent
	}](t, f.do("GET", s.base+"/not-finished", "", f.w.ProfA))
	if page.Count != 2 || len(page.Students) != 2 || page.Students[0].DisplayName != "S2" || page.Students[1].DisplayName != "S3" {
		t.Errorf("not-finished list: %+v", page)
	}
	if a := o.Sections[0]; a.CompletedStudents == nil || *a.CompletedStudents != 0 {
		t.Errorf("completed: %v", a.CompletedStudents) // AP2 is not done by anybody
	}
	// The existing class progress read (M2-T08) agrees.
	cp := decode[classProgressResp](t, f.do("GET", "/app/classes/"+s.class.String()+"/progress", "", f.w.ProfA))
	if cp.Students != 3 {
		t.Errorf("class progress students: %d", cp.Students)
	}
	for _, it := range cp.Items {
		if it.ID == s.ap1 && it.Done != 1 {
			t.Errorf("class progress done: %d", it.Done)
		}
	}
}
