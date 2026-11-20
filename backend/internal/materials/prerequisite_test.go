package materials_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/courses"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/materials"
)

// userEvents counts the events of a type on an account's own topic, for a
// section.
func (f fixture) userEvents(t *testing.T, account, section uuid.UUID, typ string) int {
	t.Helper()
	var n, noClass int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE payload->>'class' IS NULL) FROM events WHERE topic = $1 AND type = $2 AND payload->>'section' = $3`,
		"user:"+account.String(), typ, section.String()).Scan(&n, &noClass); err != nil {
		t.Fatal(err)
	}
	if noClass > 0 {
		t.Errorf("%d %s on a user topic without the class id", noClass, typ)
	}
	return n
}

// userEventsOf counts the events of a type on an account's own topic that
// name the class and the section.
func (f fixture) userEventsOf(t *testing.T, account, class, section uuid.UUID, typ string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2 AND payload->>'section' = $3 AND payload->>'class' = $4`,
		"user:"+account.String(), typ, section.String(), class.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// classEvents counts the events of a type on the class topic for a section.
func (f fixture) classEvents(t *testing.T, class, section uuid.UUID, typ string) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM events WHERE topic = $1 AND type = $2 AND payload->>'section' = $3`,
		"class:"+class.String(), typ, section.String()).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// visibleTo asks the database's rule for one member, as a student read would.
func (f fixture) visibleTo(t *testing.T, class, section, member, account uuid.UUID) bool {
	t.Helper()
	var v bool
	err := db.InTx(context.Background(), f.api, db.Scope{OrgID: f.w.A.Org.ID, AccountID: account, Role: db.RoleStudent}, func(tx pgx.Tx) (err error) {
		v, err = dbq.New(tx).SectionVisibleTo(context.Background(), dbq.SectionVisibleToParams{ClassID: class, OrgID: f.w.A.Org.ID, SectionID: section, Now: *f.now, MemberID: member})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// TestPrerequisiteRelease (M10-T06a): a section released "after an item"
// opens for the student who marks that item done, at once and on their own
// topic, and stays closed for a classmate; un-marking closes it again; a
// chapter follows its section; a "not before" date holds it until the date
// (the sweeper then tells the student); the prerequisite must be an item of
// an earlier section released to the whole class, and a section holding one
// cannot be hidden; deleting the prerequisite hides the section; nothing of
// the section reaches the classmate through the reader, its items or the
// professor's view of their progress.
func TestPrerequisiteRelease(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	org := w.A.Org.ID
	course := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"Algo","language":"fr"}`, w.ProfA)).Course.ID
	sec := func(body string) uuid.UUID {
		return decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+course.String()+"/sections", body, w.ProfA)).Section.ID
	}
	item := func(section uuid.UUID, body string) uuid.UUID {
		return decode[struct{ Item courses.Item }](t, f.do("POST", "/app/courses/"+course.String()+"/sections/"+section.String()+"/items", body, w.ProfA)).Item.ID
	}
	intro, suite, hidden, last := sec(`{"title":"Intro"}`), sec(`{"title":"Suite secrète"}`), sec(`{"title":"Cachée"}`), sec(`{"title":"Fin"}`)
	suiteCh := sec(fmt.Sprintf(`{"title":"Chapitre secret","parent_id":%q}`, suite))
	pre := item(intro, `{"kind":"page","title":"Lisez-moi","body_md":"# Lisez-moi"}`)
	secret := item(suite, `{"kind":"page","title":"Page secrète","body_md":"le secret"}`)
	chSecret := item(suiteCh, `{"kind":"page","title":"Page du chapitre","body_md":"x"}`)
	hiddenItem := item(hidden, `{"kind":"page","title":"Cachée","body_md":"x"}`)
	lastItem := item(last, `{"kind":"page","title":"Fin","body_md":"x"}`)

	class := f.classOf(t, course, f.semester(t))
	member := func(acc uuid.UUID) uuid.UUID {
		t.Helper()
		id := db.NewID()
		if _, err := f.owner.Exec(ctx, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, id, org, class, acc); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mA := member(w.StudentA.ID)
	accB, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: "b@prereq.test", DisplayName: "B"})
	if err != nil {
		t.Fatal(err)
	}
	mB := member(accB.ID)
	sessB, _, err := f.authn.StartSession(ctx, accB, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	cookieB := &http.Cookie{Name: auth.CookieName, Value: sessB.Token}

	base := "/app/classes/" + class.String() + "/materials"
	set := func(section uuid.UUID, body string) *httptest.ResponseRecorder {
		t.Helper()
		return f.do("PUT", base+"/"+section.String(), body, w.ProfA)
	}
	after := func(prereq uuid.UUID, extra string) string {
		return fmt.Sprintf(`{"mode":"after_item","prerequisite_item_id":%q%s}`, prereq, extra)
	}
	for _, s := range []uuid.UUID{intro, suiteCh} {
		if rec := set(s, `{"mode":"visible"}`); rec.Code != http.StatusOK {
			t.Fatal(rec.Body)
		}
	}

	// Refusals at save: the prerequisite must be an item of this course, of
	// an earlier section, released to the whole class.
	otherCourse := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"BDD","language":"fr"}`, w.ProfA)).Course.ID
	otherSec := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+otherCourse.String()+"/sections", `{"title":"X"}`, w.ProfA)).Section.ID
	foreignItem := decode[struct{ Item courses.Item }](t, f.do("POST", "/app/courses/"+otherCourse.String()+"/sections/"+otherSec.String()+"/items", `{"kind":"page","title":"X","body_md":"x"}`, w.ProfA)).Item.ID
	// Another professor's (another org's) item: owner RLS hides it.
	bCourse := decode[struct{ Course courses.View }](t, f.do("POST", "/app/courses", `{"title":"B","language":"fr"}`, w.ProfB)).Course.ID
	bSec := decode[struct{ Section courses.Section }](t, f.do("POST", "/app/courses/"+bCourse.String()+"/sections", `{"title":"B"}`, w.ProfB)).Section.ID
	bItem := decode[struct{ Item courses.Item }](t, f.do("POST", "/app/courses/"+bCourse.String()+"/sections/"+bSec.String()+"/items", `{"kind":"page","title":"B","body_md":"b"}`, w.ProfB)).Item.ID
	for name, tc := range map[string]struct {
		section uuid.UUID
		body    string
		code    int
		err     string
	}{
		"another professor's item":  {suite, after(bItem, ""), http.StatusBadRequest, "invalid_prerequisite"},
		"no prerequisite":           {suite, `{"mode":"after_item"}`, http.StatusBadRequest, "invalid_prerequisite"},
		"an unknown item":           {suite, after(uuid.New(), ""), http.StatusBadRequest, "invalid_prerequisite"},
		"another course's item":     {suite, after(foreignItem, ""), http.StatusBadRequest, "invalid_prerequisite"},
		"an item of a later one":    {intro, after(lastItem, ""), http.StatusBadRequest, "prerequisite_not_earlier"},
		"an item of itself":         {suite, after(secret, ""), http.StatusBadRequest, "prerequisite_not_earlier"},
		"its own chapter's item":    {suite, after(chSecret, ""), http.StatusBadRequest, "prerequisite_not_earlier"},
		"a hidden section's item":   {last, after(hiddenItem, ""), http.StatusConflict, "prerequisite_hidden"},
		"a hidden chapter's parent": {last, after(chSecret, ""), http.StatusConflict, "prerequisite_hidden"},
		"a bad date":                {suite, after(pre, `,"opens_at":"demain"`), http.StatusBadRequest, "invalid_opens_at"},
	} {
		if rec := set(tc.section, tc.body); rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.err) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// Released after "Lisez-moi": nobody sees it yet; no class event.
	rec := set(suite, after(pre, ""))
	rel := decode[struct{ Release materials.Release }](t, rec).Release
	if rec.Code != http.StatusOK || rel.Mode != "after_item" || rel.PrerequisiteItemID == nil || *rel.PrerequisiteItemID != pre || rel.ReleasedAt == nil {
		t.Fatalf("after_item: %d %s", rec.Code, rec.Body)
	}
	if n := f.classEvents(t, class, suite, materials.ContentReleased); n != 0 {
		t.Errorf("%d content.released on the class topic for an after_item release", n)
	}
	var audited int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'class.material_release' AND target_id = $1 AND meta->>'prerequisite' = $2`, class, pre.String()).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("audit: %d %v", audited, err)
	}
	l := decode[listResp](t, f.do("GET", base, "", w.ProfA))
	if n := l.Sections[1]; n.ID != suite || n.Release.Mode != "after_item" || n.Visible || n.Release.PrerequisiteTitle == nil || *n.Release.PrerequisiteTitle != "Lisez-moi" {
		t.Errorf("professor's list: %+v", n)
	}
	// Saving the same again: no event either.
	set(suite, after(pre, ""))

	// The prerequisite's section is held: it cannot be hidden or put behind
	// a prerequisite; a date stays allowed.
	if rec := set(intro, `{"mode":"hidden"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "prerequisite_in_use") {
		t.Errorf("hiding the prerequisite's section: %d %s", rec.Code, rec.Body)
	}
	// A chain: the next section after an item of an after_item section.
	if rec := set(last, after(secret, "")); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "prerequisite_hidden") {
		t.Errorf("a chain: %d %s", rec.Code, rec.Body)
	}

	me := "/app/me/classes/" + class.String()
	list := func(c *http.Cookie) (string, []materials.StudentSection) {
		t.Helper()
		rec := f.do("GET", me+"/materials", "", c)
		if rec.Code != http.StatusOK {
			t.Fatalf("materials: %d %s", rec.Code, rec.Body)
		}
		return rec.Body.String(), decode[struct{ Sections []materials.StudentSection }](t, rec).Sections
	}
	sees := func(c *http.Cookie) bool {
		t.Helper()
		body, _ := list(c)
		listed := strings.Contains(body, "Suite secrète") || strings.Contains(body, "Page secrète") || strings.Contains(body, "Page du chapitre")
		code := f.do("GET", me+"/items/"+secret.String(), "", c).Code
		chCode := f.do("GET", me+"/items/"+chSecret.String(), "", c).Code
		if listed != (code == http.StatusOK) || listed != (chCode == http.StatusOK) {
			t.Errorf("the list (%v) and the items (%d, %d) disagree", listed, code, chCode)
		}
		return listed
	}
	if sees(w.StudentAC) || sees(cookieB) || f.visibleTo(t, class, suite, mA, w.StudentA.ID) {
		t.Fatal("open before the prerequisite is done")
	}
	_, got := list(w.StudentAC)
	if len(got) != 1 || len(got[0].Items) != 1 || !got[0].Items[0].Unlocks {
		t.Errorf("the prerequisite is not marked: %+v", got)
	}
	if rec := f.do("PUT", me+"/items/"+secret.String()+"/done", `{"done":true}`, w.StudentAC); rec.Code != http.StatusNotFound {
		t.Errorf("done on a closed item: %d", rec.Code)
	}

	// A marks it done: A sees the section and its chapter at once, B does
	// not; the event is on A's topic only.
	classBefore := f.classEvents(t, class, suite, materials.ContentReleased)
	if rec := f.do("PUT", me+"/items/"+pre.String()+"/done", `{"done":true}`, w.StudentAC); rec.Code != http.StatusOK {
		t.Fatalf("done: %d %s", rec.Code, rec.Body)
	}
	if !sees(w.StudentAC) || sees(cookieB) {
		t.Error("after A's done: A should see it, B not")
	}
	if !f.visibleTo(t, class, suite, mA, w.StudentA.ID) || !f.visibleTo(t, class, suiteCh, mA, w.StudentA.ID) || f.visibleTo(t, class, suite, mB, accB.ID) || f.visible(t, class, suite) {
		t.Error("the rule per member")
	}
	if f.userEventsOf(t, w.StudentA.ID, class, suite, materials.ContentReleased) != 1 || f.userEvents(t, accB.ID, suite, materials.ContentReleased) != 0 ||
		f.classEvents(t, class, suite, materials.ContentReleased) != classBefore {
		t.Error("content.released: once on A's topic, never on B's or the class's")
	}
	// Done again: no second event.
	f.do("PUT", me+"/items/"+pre.String()+"/done", `{"done":true}`, w.StudentAC)
	if n := f.userEvents(t, w.StudentA.ID, suite, materials.ContentReleased); n != 1 {
		t.Errorf("a repeated done: %d events", n)
	}
	// The professor's view of each student's progress follows the rule.
	progress := func(m uuid.UUID) string {
		return f.do("GET", "/app/classes/"+class.String()+"/members/"+m.String()+"/progress", "", w.ProfA).Body.String()
	}
	if !strings.Contains(progress(mA), "Page secrète") || strings.Contains(progress(mB), "Page secrète") {
		t.Error("member progress per student")
	}

	// A un-marks it: closed again, content.hidden on A's topic.
	f.do("PUT", me+"/items/"+pre.String()+"/done", `{"done":false}`, w.StudentAC)
	if sees(w.StudentAC) || f.userEventsOf(t, w.StudentA.ID, class, suite, materials.ContentHidden) != 1 {
		t.Error("un-marking re-locks")
	}

	// Not before a date: 2026-03-22 10:00 in Casablanca is 09:00Z.
	rec = set(suite, after(pre, `,"opens_at":"2026-03-22T10:00"`))
	if rel := decode[struct{ Release materials.Release }](t, rec).Release; rec.Code != http.StatusOK || rel.OpensAt == nil || rel.ReleasedAt != nil {
		t.Fatalf("after_item with a date: %d %s", rec.Code, rec.Body)
	}
	f.do("PUT", me+"/items/"+pre.String()+"/done", `{"done":true}`, w.StudentAC)
	if sees(w.StudentAC) || f.userEvents(t, w.StudentA.ID, suite, materials.ContentReleased) != 1 {
		t.Error("open before its date")
	}
	*f.now = time.Date(2026, 3, 22, 9, 0, 0, 0, time.UTC)
	if !sees(w.StudentAC) || sees(cookieB) {
		t.Error("at its date: A should see it, B not")
	}
	for range 2 {
		if err := f.svc.ReleaseDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if f.userEventsOf(t, w.StudentA.ID, class, suite, materials.ContentReleased) != 2 || f.userEvents(t, accB.ID, suite, materials.ContentReleased) != 0 {
		t.Error("the sweeper tells A once (with the class id), and not B")
	}
	if n := f.classEvents(t, class, suite, materials.ContentReleased); n != 0 {
		t.Errorf("the sweeper: %d class events", n)
	}

	// Released to everyone, then back to after_item: the class topic says
	// content.hidden (a refetch shows each student the truth), A sees it.
	set(suite, `{"mode":"visible"}`)
	if !sees(cookieB) {
		t.Error("visible to all")
	}
	hiddenBefore := f.classEvents(t, class, suite, materials.ContentHidden)
	set(suite, after(pre, ""))
	if sees(cookieB) || !sees(w.StudentAC) || f.classEvents(t, class, suite, materials.ContentHidden) != hiddenBefore+1 {
		t.Error("back to after_item")
	}

	// A done mark kept after the prerequisite's section is put on a later
	// date opens nothing: the prerequisite must be visible to the class.
	set(intro, `{"mode":"scheduled","opens_at":"2026-04-01T10:00"}`)
	if f.visibleTo(t, class, suite, mA, w.StudentA.ID) {
		t.Error("open while the prerequisite's section is closed")
	}
	set(intro, `{"mode":"visible"}`)

	// Another professor; a student on the professor's route.
	if rec := f.do("PUT", base+"/"+suite.String(), after(pre, ""), w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("another professor: %d", rec.Code)
	}
	if rec := f.do("PUT", base+"/"+suite.String(), after(pre, ""), w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("a student: %d", rec.Code)
	}

	// Deleting the prerequisite: the release goes, the section is hidden.
	if rec := f.do("DELETE", "/app/courses/"+course.String()+"/items/"+pre.String(), "", w.ProfA); rec.Code != http.StatusOK && rec.Code != http.StatusNoContent {
		t.Fatalf("delete the prerequisite: %d %s", rec.Code, rec.Body)
	}
	if sees(w.StudentAC) {
		t.Error("open after its prerequisite was deleted")
	}
	l = decode[listResp](t, f.do("GET", base, "", w.ProfA))
	if l.Sections[1].Release.Mode != "hidden" {
		t.Errorf("after the delete: %+v", l.Sections[1].Release)
	}
	// Now the intro can be hidden.
	if rec := set(intro, `{"mode":"hidden"}`); rec.Code != http.StatusOK {
		t.Errorf("hide after: %d %s", rec.Code, rec.Body)
	}
}
