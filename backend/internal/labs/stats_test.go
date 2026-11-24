package labs_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
)

type statsGrid struct {
	Students    []labs.GridStudent       `json:"students"`
	Submissions []labs.SubmissionSummary `json:"submissions"`
	Stats       labs.Stats               `json:"stats"`
	Drafting    []labs.Drafting          `json:"drafting"`
}

func (f fixture) grid(t *testing.T, one string, c *http.Cookie) statsGrid {
	t.Helper()
	rec := f.do("GET", one+"/submissions", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("grid: %d %s", rec.Code, rec.Body)
	}
	var g statsGrid
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func (f fixture) labList(t *testing.T, class uuid.UUID, c *http.Cookie) map[uuid.UUID]labs.ListItem {
	t.Helper()
	rec := f.do("GET", "/app/classes/"+class.String()+"/labs", "", c)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var v struct{ Labs []labs.ListItem }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]labs.ListItem{}
	for _, x := range v.Labs {
		out[x.ID] = x
	}
	return out
}

func answer(t *testing.T, f fixture, c *http.Cookie, class, lid, eid uuid.UUID, rev int, text string) {
	t.Helper()
	rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lid.String()+"/exercises/"+eid.String()+"/submission",
		fmt.Sprintf(`{"rev":%d,"text_md":%q,"file_ids":[]}`, rev, text), c)
	if rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
}

// newStatsLab creates a lab with n exercises and returns its path, id and
// exercises in order.
func (f fixture) newStatsLab(t *testing.T, class uuid.UUID, body string, n int) (string, uuid.UUID, []uuid.UUID) {
	t.Helper()
	base := "/app/classes/" + class.String() + "/labs"
	rec := f.do("POST", base, body, f.w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	l := lab(t, rec)
	one := base + "/" + l.ID.String()
	var ex []uuid.UUID
	for i := range n {
		items := lab(t, f.do("POST", one+"/exercises", fmt.Sprintf(`{"title":"Ex %d","body_md":""}`, i+1), f.w.ProfA)).Items
		ex = append(ex, items[len(items)-1].ID)
	}
	return one, l.ID, ex
}

func progressOf(p labs.Progress) string {
	return fmt.Sprintf("students %d exercises %d started %d finished %d in_progress %d not_started %d",
		p.Students, p.Exercises, p.Started, p.Finished, p.InProgress, p.NotStarted)
}

// TestLabStats (UX10-T01s): the list's progress and grade, the grid's stats
// (started, finished, in progress, nothing yet; per exercise the answers,
// those with several versions, the hardest) through the states; a removed
// member and a pending one not counted; who reads them; an archived class
// read.
func TestLabStats(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBSTATAA")
	one, lid, ex := f.newStatsLab(t, class, `{"title":"TP3","kind":"normal","session_id":null}`, 3)
	_, draftID, _ := f.newStatsLab(t, class, `{"title":"Brouillon","kind":"normal","session_id":null}`, 1)
	amal, _ := f.liveMember(t, class, nil)
	badr, _ := f.liveMember(t, class, nil)
	_, _ = f.liveMember(t, class, nil) // answers nothing
	gone, goneID := f.liveMember(t, class, nil)
	f.student(t, class, "pending")

	// A draft: no progress in the list; the grid's stats count the rows.
	list := f.labList(t, class, w.ProfA)
	if list[lid].Progress != nil || list[draftID].Progress != nil || list[lid].Grade != nil {
		t.Errorf("drafts: %+v %+v", list[lid], list[draftID])
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	// Open, nobody started.
	list = f.labList(t, class, w.ProfA)
	if p := list[lid].Progress; p == nil || progressOf(*p) != "students 4 exercises 3 started 0 finished 0 in_progress 0 not_started 4" {
		t.Errorf("open, nothing yet: %+v", p)
	}
	g := f.grid(t, one, w.ProfA)
	if g.Stats.Hardest != nil || len(g.Stats.PerExercise) != 3 || g.Stats.Started != 0 {
		t.Errorf("no answer: %+v", g.Stats)
	}

	// Amal answers all three, Badr the first one twice, the member who
	// leaves the first one.
	for _, e := range ex {
		answer(t, f, amal, class, lid, e, 0, "a")
	}
	answer(t, f, badr, class, lid, ex[0], 0, "b1")
	answer(t, f, badr, class, lid, ex[0], 1, "b2")
	answer(t, f, gone, class, lid, ex[0], 0, "g")
	list = f.labList(t, class, w.ProfA)
	if p := list[lid].Progress; p == nil || progressOf(*p) != "students 4 exercises 3 started 3 finished 1 in_progress 2 not_started 1" {
		t.Errorf("answered: %+v", p)
	}
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, goneID)
	list = f.labList(t, class, w.ProfA)
	want := "students 3 exercises 3 started 2 finished 1 in_progress 1 not_started 1"
	if p := list[lid].Progress; p == nil || progressOf(*p) != want {
		t.Errorf("a removed member: %+v", p)
	}
	g = f.grid(t, one, w.ProfA)
	if progressOf(g.Stats.Progress) != want {
		t.Errorf("the grid's progress: %s, the list's %s", progressOf(g.Stats.Progress), want)
	}
	var got []string
	for _, x := range g.Stats.PerExercise {
		got = append(got, fmt.Sprintf("%v %d %d %v", x.Open, x.Answers, x.Revised, x.MedianSeconds))
	}
	if !slices.Equal(got, []string{"true 2 1 <nil>", "true 1 0 <nil>", "true 1 0 <nil>"}) {
		t.Errorf("per exercise: %v", got)
	}
	// The fewest answers, the earliest on a tie.
	if g.Stats.Hardest == nil || *g.Stats.Hardest != ex[1] {
		t.Errorf("hardest: %v, want %v", g.Stats.Hardest, ex[1])
	}
	// The removed member's answer still shows in the grid's cells.
	if len(g.Submissions) != 5 {
		t.Errorf("cells: %d", len(g.Submissions))
	}
	// Everyone listed answers the second: still a signal (2, 2, 1).
	answer(t, f, badr, class, lid, ex[1], 0, "b")
	g = f.grid(t, one, w.ProfA)
	if g.Stats.Hardest == nil || *g.Stats.Hardest != ex[2] {
		t.Errorf("hardest after: %v, want %v", g.Stats.Hardest, ex[2])
	}
	// Every exercise with the same count: no signal.
	answer(t, f, badr, class, lid, ex[2], 0, "b")
	g = f.grid(t, one, w.ProfA)
	if g.Stats.Hardest != nil || g.Stats.Finished != 2 || g.Stats.InProgress != 0 {
		t.Errorf("all equal: %+v", g.Stats)
	}

	// The grade in the list.
	if rec := f.do("PUT", one+"/grade", `{"category_id":null}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("grade: %d %s", rec.Code, rec.Body)
	}
	list = f.labList(t, class, w.ProfA)
	if gr := list[lid].Grade; gr == nil || gr.PublishedAt != nil || gr.ColumnID == uuid.Nil {
		t.Errorf("graded: %+v", gr)
	}

	// Another class's lab (of the same owner) under this class: 404.
	otherClass, _, _, _ := f.class(t, "LBSTATEE")
	_, otherLab, _ := f.newStatsLab(t, otherClass, `{"title":"Ailleurs","kind":"normal","session_id":null}`, 1)
	if rec := f.do("GET", "/app/classes/"+class.String()+"/labs/"+otherLab.String()+"/submissions", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("another class's lab under this class: %d", rec.Code)
	}
	if _, ok := f.labList(t, class, w.ProfA)[otherLab]; ok {
		t.Error("another class's lab in the list")
	}

	// Who reads them.
	path := "/app/classes/" + class.String() + "/labs"
	for name, c := range map[string]*http.Cookie{"colleague": f.colleague(t), "another org": w.ProfB} {
		for _, p := range []string{path, one + "/submissions"} {
			if rec := f.do("GET", p, "", c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s: %d", name, p, rec.Code)
			}
		}
	}
	for name, c := range map[string]*http.Cookie{"student": amal, "admin": w.AdminC} {
		for _, p := range []string{path, one + "/submissions"} {
			if rec := f.do("GET", p, "", c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, p, rec.Code)
			}
		}
	}
	w.EnsureImpersonation(t)
	if p := f.labList(t, class, w.ImpersonatingA)[lid].Progress; p == nil || p.Finished != 2 {
		t.Errorf("an impersonation reads: %+v", p)
	}
	// An archived class is read.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if p := f.labList(t, class, w.ProfA)[lid].Progress; p == nil || p.Finished != 2 {
		t.Errorf("archived: %+v", p)
	}
	if g := f.grid(t, one, w.ProfA); g.Stats.Finished != 2 {
		t.Errorf("archived grid: %+v", g.Stats)
	}
}

// TestLiveLabStats (UX10-T01s): a live lab counts its released exercises
// only; the median time from each exercise's start (its release, or when
// the students first saw the lab, when later) to the first save, with an
// even count and none; a session's group: its members only, in the list and
// the grid.
func TestLiveLabStats(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, session, _ := f.class(t, "LBSTATBB")
	one, lid, ex := f.newStatsLab(t, class, fmt.Sprintf(`{"title":"Direct","kind":"live","session_id":%q}`, session), 3)
	for _, e := range ex[:2] {
		if rec := f.do("POST", one+"/exercises/"+e.String()+"/release", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("release: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	var cs []*http.Cookie
	var ms []uuid.UUID
	for range 4 {
		c, m := f.liveMember(t, class, nil)
		f.record(t, class, session, m, "present", "qr")
		cs, ms = append(cs, c), append(ms, m)
	}
	for i := range 3 {
		answer(t, f, cs[i], class, lid, ex[0], 0, "x")
	}
	answer(t, f, cs[0], class, lid, ex[1], 0, "y")
	answer(t, f, cs[1], class, lid, ex[1], 0, "y")
	// The instants: ex 1 released at t0, seen by the students at t0 + 100 s
	// (later: its start); ex 2 released at t0 + 200 s.
	t0 := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	f.exec(t, `UPDATE labs SET opened_notified_at = $2 WHERE id = $1`, lid, t0.Add(100*time.Second))
	f.exec(t, `UPDATE lab_exercises SET released_at = $2 WHERE id = $1`, ex[0], t0)
	f.exec(t, `UPDATE lab_exercises SET released_at = $2 WHERE id = $1`, ex[1], t0.Add(200*time.Second))
	at := func(m, e uuid.UUID, d time.Duration) {
		f.exec(t, `UPDATE lab_submissions SET created_at = $3 WHERE member_id = $1 AND exercise_id = $2`, m, e, t0.Add(d))
	}
	// Ex 1: 60, 120 and 600 s after its start: 120. Ex 2: 30 and 91 s: 60
	// (the mean of the two, rounded down).
	at(ms[0], ex[0], 160*time.Second)
	at(ms[1], ex[0], 700*time.Second)
	at(ms[2], ex[0], 220*time.Second)
	at(ms[0], ex[1], 230*time.Second)
	at(ms[1], ex[1], 291*time.Second)
	g := f.grid(t, one, w.ProfA)
	var got []string
	for _, x := range g.Stats.PerExercise {
		m := "null"
		if x.MedianSeconds != nil {
			m = fmt.Sprint(*x.MedianSeconds)
		}
		got = append(got, fmt.Sprintf("%v %d %s", x.Open, x.Answers, m))
	}
	if !slices.Equal(got, []string{"true 3 120", "true 2 60", "false 0 null"}) {
		t.Errorf("per exercise: %v", got)
	}
	want := "students 4 exercises 2 started 3 finished 2 in_progress 1 not_started 1"
	if progressOf(g.Stats.Progress) != want {
		t.Errorf("progress: %s", progressOf(g.Stats.Progress))
	}
	if p := f.labList(t, class, w.ProfA)[lid].Progress; p == nil || progressOf(*p) != want {
		t.Errorf("the list: %+v", p)
	}
	// The unreleased one is not the hardest; ex 2 has fewer answers.
	if g.Stats.Hardest == nil || *g.Stats.Hardest != ex[1] {
		t.Errorf("hardest: %v", g.Stats.Hardest)
	}
	// A save before its start (a clock skew) counts as 0.
	at(ms[1], ex[1], 150*time.Second)
	if m := f.grid(t, one, w.ProfA).Stats.PerExercise[1].MedianSeconds; m == nil || *m != 15 {
		t.Errorf("clamped: %v", m)
	}
	// Released at the third: counted, nobody answered it yet.
	f.do("POST", one+"/exercises/"+ex[2].String()+"/release", "", w.ProfA)
	if p := f.labList(t, class, w.ProfA)[lid].Progress; p == nil || p.Exercises != 3 || p.Finished != 0 || p.InProgress != 3 {
		t.Errorf("a third released: %+v", p)
	}

	// A session with a group: the group's members only.
	td1, td2 := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $3, $4, 'td', 'TD1'), ($2, $3, $4, 'td', 'TD2')`, td1, td2, w.A.Org.ID, class)
	gs := uuid.New()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'open', now(), now() + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, gs, w.A.Org.ID, class, td1, w.A.Professor.ID)
	gone, gid, gex := f.newStatsLab(t, class, fmt.Sprintf(`{"title":"TD1","kind":"live","session_id":%q}`, gs), 1)
	f.do("POST", gone+"/exercises/"+gex[0].String()+"/release", "", w.ProfA)
	f.do("POST", gone+"/open", "", w.ProfA)
	in, inID := f.liveMember(t, class, &td1)
	_, _ = f.liveMember(t, class, &td1)
	_, _ = f.liveMember(t, class, &td2)
	f.record(t, class, gs, inID, "present", "qr")
	answer(t, f, in, class, gid, gex[0], 0, "z")
	// A member who answers, then leaves the session's group.
	leaver, leaverID := f.liveMember(t, class, &td1)
	f.record(t, class, gs, leaverID, "present", "qr")
	answer(t, f, leaver, class, gid, gex[0], 0, "l")
	before := "students 3 exercises 1 started 2 finished 2 in_progress 0 not_started 1"
	if p := f.labList(t, class, w.ProfA)[gid].Progress; p == nil || progressOf(*p) != before {
		t.Errorf("a group's lab before the move: %+v", p)
	}
	f.exec(t, `UPDATE member_groups SET group_id = $2 WHERE member_id = $1`, leaverID, td2)
	want = "students 2 exercises 1 started 1 finished 1 in_progress 0 not_started 1"
	if p := f.labList(t, class, w.ProfA)[gid].Progress; p == nil || progressOf(*p) != want {
		t.Errorf("a group's lab in the list: %+v", p)
	}
	if g := f.grid(t, gone, w.ProfA); progressOf(g.Stats.Progress) != want || g.Stats.Hardest != nil {
		t.Errorf("a group's grid: %+v", g.Stats)
	}
	if g := f.grid(t, gone, w.ProfA); len(g.Submissions) != 2 || g.Stats.PerExercise[0].Answers != 1 {
		t.Errorf("the leaver's cell listed, not counted: %d %+v", len(g.Submissions), g.Stats.PerExercise)
	}
}

// TestLabDrafting (UX10-T01s): a student writing an answer they could save
// is pushed to the lab's channel (ids and the instant only) and listed by
// the grid until DraftingFor passes or the answer is saved; at most one
// per DraftingEvery; refused where a save is (a closed lab, an unreleased
// exercise, absent, another class's lab, a professor).
func TestLabDrafting(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, session, _ := f.class(t, "LBSTATCC")
	other, _, _, _ := f.class(t, "LBSTATDD")
	one, lid, ex := f.newStatsLab(t, class, `{"title":"TP","kind":"normal","session_id":null}`, 2)
	f.do("POST", one+"/open", "", w.ProfA)
	amal, amalID := f.liveMember(t, class, nil)
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatalf("watch: %q", code)
	}
	// A colleague watching their own lab's channel.
	colID, colC := f.colleagueWithID(t)
	colClass := f.classOf(t, colID, "LBSTATFF")
	colPath := "/app/classes/" + colClass.String() + "/labs"
	rec := f.do("POST", colPath, `{"title":"Le sien","kind":"normal","session_id":null}`, colC)
	if rec.Code != http.StatusCreated {
		t.Fatalf("colleague's lab: %d %s", rec.Code, rec.Body)
	}
	col := f.socket(t, srv, colC)
	if code := col.send(labs.GridWatch, map[string]any{"lab_id": lab(t, rec).ID}); code != "" {
		t.Fatalf("colleague watch: %q", code)
	}
	st := f.socket(t, srv, amal)
	msg := map[string]any{"class_id": class, "lab_id": lid, "exercise_id": ex[0]}
	if code := st.send(labs.DraftingMessage, msg); code != "" {
		t.Fatalf("drafting: %q", code)
	}
	m := prof.pushed()
	if m.Type != labs.DraftingMessage || !slices.Equal(keys(t, m), []string{"exercise_id", "lab_id", "member_id", "until"}) {
		t.Errorf("pushed: %s %s", m.Type, m.Data)
	}
	var d labs.Drafting
	_ = json.Unmarshal(m.Data, &d)
	if d.MemberID != amalID || d.ExerciseID != ex[0] || d.LabID != lid || time.Until(d.Until) < 30*time.Second {
		t.Errorf("payload: %+v", d)
	}
	// Nothing on the colleague's own lab channel (quiet closes that socket).
	col.quiet(300 * time.Millisecond)
	g := f.grid(t, one, w.ProfA)
	if len(g.Drafting) != 1 || g.Drafting[0].MemberID != amalID || g.Drafting[0].ExerciseID != ex[0] {
		t.Errorf("grid drafting: %+v", g.Drafting)
	}
	// Again at once: acked, dropped, nothing pushed (the next push is the
	// other exercise's, which has its own slot).
	if code := st.send(labs.DraftingMessage, msg); code != "" {
		t.Errorf("again: %q", code)
	}
	if code := st.send(labs.DraftingMessage, map[string]any{"class_id": class, "lab_id": lid, "exercise_id": ex[1]}); code != "" {
		t.Errorf("ex 2: %q", code)
	}
	m = prof.pushed()
	_ = json.Unmarshal(m.Data, &d)
	if m.Type != labs.DraftingMessage || d.ExerciseID != ex[1] {
		t.Errorf("ex 2 pushed: %s %s", m.Type, m.Data)
	}
	// The save ends the first one (its push follows), the second holds.
	answer(t, f, amal, class, lid, ex[0], 0, "a")
	if m := prof.pushed(); m.Type != labs.SubmissionUpdated {
		t.Errorf("save pushed: %s", m.Type)
	}
	g = f.grid(t, one, w.ProfA)
	if len(g.Drafting) != 1 || g.Drafting[0].ExerciseID != ex[1] {
		t.Errorf("after the save: %+v", g.Drafting)
	}
	// Past DraftingFor (the service's clock): gone.
	f.svc.WithClock(func() time.Time { return time.Now().Add(labs.DraftingFor + time.Second) })
	if g := f.grid(t, one, w.ProfA); len(g.Drafting) != 0 {
		t.Errorf("lapsed: %+v", g.Drafting)
	}
	f.svc.WithClock(time.Now)

	// Refusals (each a fresh connection: a refusal gives its slot back).
	if code := f.socket(t, srv, amal).send(labs.DraftingMessage, map[string]any{"lab_id": lid}); code != "bad_message" {
		t.Errorf("no ids: %q", code)
	}
	if code := f.socket(t, srv, w.ProfA).send(labs.DraftingMessage, msg); code != "forbidden" {
		t.Errorf("a professor: %q", code)
	}
	if code := f.socket(t, srv, amal).send(labs.DraftingMessage, map[string]any{"class_id": other, "lab_id": lid, "exercise_id": ex[0]}); code != "not_found" {
		t.Errorf("through another class: %q", code)
	}
	outsider, _ := f.liveMember(t, other, nil)
	if code := f.socket(t, srv, outsider).send(labs.DraftingMessage, map[string]any{"class_id": other, "lab_id": lid, "exercise_id": ex[0]}); code != "not_found" {
		t.Errorf("another class's student: %q", code)
	}
	// A live lab: an unreleased exercise, an absent student.
	live, liveID, lex := f.newStatsLab(t, class, fmt.Sprintf(`{"title":"Direct","kind":"live","session_id":%q}`, session), 2)
	f.do("POST", live+"/exercises/"+lex[0].String()+"/release", "", w.ProfA)
	f.do("POST", live+"/open", "", w.ProfA)
	f.record(t, class, session, amalID, "present", "qr")
	absent, absentID := f.liveMember(t, class, nil)
	f.record(t, class, session, absentID, "absent", "manual")
	if code := f.socket(t, srv, amal).send(labs.DraftingMessage, map[string]any{"class_id": class, "lab_id": liveID, "exercise_id": lex[1]}); code != "not_found" {
		t.Errorf("unreleased: %q", code)
	}
	if code := f.socket(t, srv, absent).send(labs.DraftingMessage, map[string]any{"class_id": class, "lab_id": liveID, "exercise_id": lex[0]}); code != "not_present" {
		t.Errorf("absent: %q", code)
	}
	if code := f.socket(t, srv, amal).send(labs.DraftingMessage, map[string]any{"class_id": class, "lab_id": liveID, "exercise_id": lex[0]}); code != "" {
		t.Errorf("present: %q", code)
	}
	if g := f.grid(t, live, w.ProfA); len(g.Drafting) != 1 || g.Drafting[0].ExerciseID != lex[0] {
		t.Errorf("live drafting: %+v", g.Drafting)
	}
	// The closed lab: lab_closed; an archived class: class_read_only.
	f.do("POST", one+"/close", "", w.ProfA)
	if code := f.socket(t, srv, amal).send(labs.DraftingMessage, msg); code != "lab_closed" {
		t.Errorf("closed: %q", code)
	}
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if code := f.socket(t, srv, amal).send(labs.DraftingMessage, map[string]any{"class_id": class, "lab_id": liveID, "exercise_id": lex[0]}); code != "class_read_only" {
		t.Errorf("archived: %q", code)
	}
}

// colleagueWithID signs in another professor of org A and returns their id
// and cookie.
func (f fixture) colleagueWithID(t *testing.T) (uuid.UUID, *http.Cookie) {
	t.Helper()
	id, token := uuid.New(), "colleague-session-token-"+uuid.NewString()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, id, id.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.w.A.Org.ID, id)
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, id, token, f.w.A.Org.ID)
	return id, &http.Cookie{Name: auth.CookieName, Value: token}
}

// classOf makes a class of org A owned by owner (the org's semester exists).
func (f fixture) classOf(t *testing.T, owner uuid.UUID, code string) uuid.UUID {
	t.Helper()
	course, class := db.NewID(), db.NewID()
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'C', 'fr')`, course, owner)
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, default_session_minutes, default_late_after_minutes, qr_step_seconds, grade_release)
		SELECT $1, $2, $3, id, $4, 'P', $5, 120, 10, 20, 'manual' FROM semesters WHERE org_id = $2 LIMIT 1`, class, f.w.A.Org.ID, course, owner, code)
	return class
}
