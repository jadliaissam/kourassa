package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// typed waits for the next event of type typ on any topic.
func (c conn) typed(typ string) realtime.Envelope {
	c.t.Helper()
	for {
		m, ok := c.next(5 * time.Second)
		if !ok {
			c.t.Fatalf("no %s pushed", typ)
		}
		if m.Type == typ {
			return m
		}
	}
}

// noType fails if an event of type typ arrives within d.
func (c conn) noType(typ string, d time.Duration) {
	c.t.Helper()
	deadline := time.Now().Add(d)
	for {
		m, ok := c.next(time.Until(deadline))
		if !ok {
			return
		}
		if m.Type == typ {
			c.t.Errorf("pushed: %s %s %s", m.Topic, m.Type, m.Data)
			return
		}
	}
}

type roomRead struct {
	Room                 int                `json:"room"`
	Help                 []labs.HelpRequest `json:"help"`
	Inactive             []labs.Inactive    `json:"inactive"`
	InactiveAfterSeconds int                `json:"inactive_after_seconds"`
	AutoRelease          *labs.AutoRelease  `json:"auto_release"`
	Message              *labs.RoomMessage  `json:"message"`
}

func (f fixture) room(t *testing.T, one string) roomRead {
	t.Helper()
	rec := f.do("GET", one+"/room", "", f.w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("room: %d %s", rec.Code, rec.Body)
	}
	var v roomRead
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// liveRoomLab creates a live lab of session with n exercises, the first
// released, and opens it.
func (f fixture) liveRoomLab(t *testing.T, class, session uuid.UUID, n int) (string, uuid.UUID, []uuid.UUID) {
	t.Helper()
	one, lid, ex := f.newStatsLab(t, class, fmt.Sprintf(`{"title":"Direct","kind":"live","session_id":%q}`, session), n)
	if rec := f.do("POST", one+"/exercises/"+ex[0].String()+"/release", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("release: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/open", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	return one, lid, ex
}

// present signs up a member of class present in session.
func (f fixture) present(t *testing.T, class, session uuid.UUID) (*http.Cookie, uuid.UUID) {
	t.Helper()
	c, id := f.liveMember(t, class, nil)
	f.record(t, class, session, id, "present", "qr")
	return c, id
}

func myHelpPath(class, lid uuid.UUID) string {
	return "/app/me/classes/" + class.String() + "/labs/" + lid.String() + "/help"
}

func helpOf(t *testing.T, rec *httptest.ResponseRecorder) labs.HelpRequest {
	t.Helper()
	var v struct{ Help labs.HelpRequest }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Help
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestLabHelp (UX10-T02s): a student of the room asks for help (pushed to
// the staff channel and their own user: topic, audited without the note),
// the queue and their view show it; the rules and limits; "Je viens" once
// (two at once audited once), the close, the withdrawal; who may; a lab's
// close closes the pending requests.
func TestLabHelp(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, session, _ := f.class(t, "LBHELPAA")
	one, lid, ex := f.liveRoomLab(t, class, session, 3)
	amal, amalID := f.present(t, class, session)
	help := myHelpPath(class, lid)
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatalf("watch: %q", code)
	}
	st := f.socket(t, srv, amal)

	// Asked: 201, the note trimmed; pushed (ids only) on both channels.
	rec := f.do("POST", help, fmt.Sprintf(`{"exercise_id":%q,"note":"  l’index n’est pas utilisé  "}`, ex[0]), amal)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	var mine struct{ Help labs.MyHelp }
	_ = json.Unmarshal(rec.Body.Bytes(), &mine)
	if mine.Help.Note != "l’index n’est pas utilisé" || mine.Help.State != labs.HelpOpen || mine.Help.ExerciseID == nil || *mine.Help.ExerciseID != ex[0] {
		t.Errorf("asked: %+v", mine.Help)
	}
	hid := mine.Help.ID
	m := prof.pushed()
	if m.Type != labs.HelpUpdated || !slices.Equal(keys(t, m), []string{"exercise_id", "help_id", "lab_id", "member_id", "state"}) {
		t.Errorf("staff push: %s %s", m.Type, m.Data)
	}
	if m := st.typed(labs.HelpUpdated); !strings.HasPrefix(m.Topic, "user:") || !slices.Equal(keys(t, m), []string{"help_id", "lab_id", "state"}) {
		t.Errorf("student push: %s %s", m.Topic, m.Data)
	}
	if f.audits(t, "lab.help_requested") != 1 || f.count(t, `SELECT count(*) FROM audit_log WHERE meta::text LIKE '%index%'`) != 0 {
		t.Errorf("audit")
	}
	if r := f.room(t, one); len(r.Help) != 1 || r.Help[0].ID != hid || r.Help[0].MemberID != amalID || r.Help[0].Name != "Étudiant" || r.Help[0].Note == "" || r.Room != 1 {
		t.Errorf("queue: %+v", r)
	}
	if _, l := myLab(t, f, class, lid, amal); l.Help == nil || l.Help.ID != hid {
		t.Errorf("the student's view: %+v", l.Help)
	}
	// One pending at a time.
	if rec := f.do("POST", help, `{}`, amal); rec.Code != http.StatusConflict || errCode(rec) != "help_pending" {
		t.Errorf("again: %d %s", rec.Code, rec.Body)
	}

	// "Je viens": taken, pushed to the student; again by the owner: the same, not audited again.
	take := one + "/help/" + hid.String() + "/take"
	rec = f.do("POST", take, "", w.ProfA)
	if h := helpOf(t, rec); rec.Code != http.StatusOK || h.State != labs.HelpTaken || h.TakenBy == nil || *h.TakenBy != w.A.Professor.ID || h.TakenAt == nil {
		t.Errorf("take: %d %s", rec.Code, rec.Body)
	}
	if m := st.typed(labs.HelpUpdated); !strings.Contains(string(m.Data), `"taken"`) {
		t.Errorf("taken push: %s", m.Data)
	}
	if rec := f.do("POST", take, "", w.ProfA); rec.Code != http.StatusOK || helpOf(t, rec).State != labs.HelpTaken || f.audits(t, "lab.help_taken") != 1 {
		t.Errorf("take again: %d %s", rec.Code, rec.Body)
	}
	// Two takes at once: both answered, one audited.
	bilal, _ := f.present(t, class, session)
	rec = f.do("POST", help, `{}`, bilal)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bilal: %d %s", rec.Code, rec.Body)
	}
	bid := helpOf(t, rec).ID
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Go(func() { codes[i] = f.do("POST", one+"/help/"+bid.String()+"/take", "", w.ProfA).Code })
	}
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK || f.audits(t, "lab.help_taken") != 2 {
		t.Errorf("two takes: %v, %d audited", codes, f.audits(t, "lab.help_taken"))
	}
	// The close, again, and a take of the closed one.
	cl := one + "/help/" + hid.String() + "/close"
	if rec := f.do("POST", cl, "", w.ProfA); rec.Code != http.StatusOK || helpOf(t, rec).State != labs.HelpClosed {
		t.Errorf("close: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", cl, "", w.ProfA); rec.Code != http.StatusOK || f.audits(t, "lab.help_closed") != 1 {
		t.Errorf("close again: %d", rec.Code)
	}
	if rec := f.do("POST", take, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "help_closed" {
		t.Errorf("take closed: %d %s", rec.Code, rec.Body)
	}
	if f.count(t, `SELECT count(*) FROM lab_help_requests WHERE id = $1 AND closed_reason = 'resolved'`, hid) != 1 {
		t.Error("resolved")
	}
	if _, l := myLab(t, f, class, lid, amal); l.Help != nil {
		t.Errorf("closed still shown: %+v", l.Help)
	}
	// The rate: 30 s after the previous request; then a withdrawal.
	if rec := f.do("POST", help, `{}`, amal); rec.Code != http.StatusTooManyRequests || errCode(rec) != "rate_limited" {
		t.Errorf("rate: %d %s", rec.Code, rec.Body)
	}
	f.svc.WithClock(func() time.Time { return time.Now().Add(labs.HelpEvery + time.Second) })
	if rec := f.do("POST", help, `{}`, amal); rec.Code != http.StatusCreated {
		t.Errorf("after the wait: %d %s", rec.Code, rec.Body)
	}
	f.svc.WithClock(time.Now)
	if rec := f.do("DELETE", help, "", amal); rec.Code != http.StatusOK || f.audits(t, "lab.help_withdrawn") != 1 {
		t.Errorf("withdraw: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", help, "", amal); rec.Code != http.StatusNotFound {
		t.Errorf("nothing to withdraw: %d", rec.Code)
	}

	// The note's bounds; an exercise unreleased or another lab's.
	carl, carlID := f.present(t, class, session)
	for _, body := range []string{fmt.Sprintf(`{"note":%q}`, strings.Repeat("é", 281)), `{"note":"a\nb"}`, `{"note":"a\u0007"}`} {
		if rec := f.do("POST", help, body, carl); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_note" {
			t.Errorf("note %s: %d %s", body, rec.Code, rec.Body)
		}
	}
	_, _, otherEx := f.newStatsLab(t, class, `{"title":"Autre","kind":"normal","session_id":null}`, 1)
	for _, e := range []uuid.UUID{ex[1], otherEx[0]} {
		if rec := f.do("POST", help, fmt.Sprintf(`{"exercise_id":%q}`, e), carl); rec.Code != http.StatusNotFound {
			t.Errorf("exercise %s: %d %s", e, rec.Code, rec.Body)
		}
	}
	if rec := f.do("POST", help, fmt.Sprintf(`{"note":%q}`, strings.Repeat("é", 280)), carl); rec.Code != http.StatusCreated {
		t.Errorf("280 characters: %d %s", rec.Code, rec.Body)
	}
	// The limit: 20 requests per student and lab.
	f.exec(t, `UPDATE lab_help_requests SET state = 'closed', closed_at = now(), closed_reason = 'withdrawn' WHERE member_id = $1`, carlID)
	f.exec(t, `INSERT INTO lab_help_requests (id, org_id, class_id, lab_id, member_id, state, closed_at, closed_reason, created_at)
		SELECT gen_random_uuid(), $1, $2, $3, $4, 'closed', now(), 'resolved', now() - interval '1 hour' FROM generate_series(1, 19)`, w.A.Org.ID, class, lid, carlID)
	if rec := f.do("POST", help, `{}`, carl); rec.Code != http.StatusConflict || errCode(rec) != "help_limit" {
		t.Errorf("limit: %d %s", rec.Code, rec.Body)
	}
	// Two requests at once: one stored.
	dina, dinaID := f.present(t, class, session)
	codes = make([]int, 4)
	for i := range codes {
		wg.Go(func() { codes[i] = f.do("POST", help, `{}`, dina).Code })
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{http.StatusCreated, http.StatusConflict, http.StatusConflict, http.StatusConflict}) ||
		f.count(t, `SELECT count(*) FROM lab_help_requests WHERE member_id = $1`, dinaID) != 1 {
		t.Errorf("at once: %v", codes)
	}

	// Who asks: not an absent student, not a professor, not in a normal lab.
	absent, absentID := f.liveMember(t, class, nil)
	f.record(t, class, session, absentID, "absent", "manual")
	if rec := f.do("POST", help, `{}`, absent); rec.Code != http.StatusForbidden || errCode(rec) != "not_present" {
		t.Errorf("absent: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", help, `{}`, w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("a professor: %d", rec.Code)
	}
	normal, nid, _ := f.newStatsLab(t, class, `{"title":"Normal","kind":"normal","session_id":null}`, 1)
	f.do("POST", normal+"/open", "", w.ProfA)
	if rec := f.do("POST", myHelpPath(class, nid), `{}`, amal); rec.Code != http.StatusConflict || errCode(rec) != "not_live" {
		t.Errorf("a normal lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", normal+"/room", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_live" {
		t.Errorf("a normal lab's room: %d %s", rec.Code, rec.Body)
	}
	outsider, _ := f.liveMember(t, f.classOf(t, w.A.Professor.ID, "LBHELPAB"), nil)
	if rec := f.do("POST", help, `{}`, outsider); rec.Code != http.StatusNotFound {
		t.Errorf("another class's student: %d", rec.Code)
	}

	// Access to the queue and its actions.
	colleague := f.colleague(t)
	for name, c := range map[string]*http.Cookie{"a colleague": colleague, "another org": w.ProfB} {
		if rec := f.do("GET", one+"/room", "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads: %d", name, rec.Code)
		}
		if rec := f.do("POST", one+"/help/"+bid.String()+"/close", "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s closes: %d", name, rec.Code)
		}
	}
	for name, c := range map[string]*http.Cookie{"a student": w.StudentAC, "the admin": w.AdminC} {
		if rec := f.do("GET", one+"/room", "", c); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
	if rec := f.do("POST", one+"/help/"+uuid.NewString()+"/take", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("GET", one+"/room", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("an impersonation reads: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/help/"+bid.String()+"/take", "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("an impersonation takes: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/help/"+bid.String()+"/close", "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("an impersonation closes: %d", rec.Code)
	}

	// The lab's close closes the pending ones (Bilal's taken, Dina's open).
	if n := f.count(t, `SELECT count(*) FROM lab_help_requests WHERE lab_id = $1 AND state <> 'closed'`, lid); n != 2 {
		t.Fatalf("pending before the close: %d", n)
	}
	if rec := f.do("POST", one+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close the lab: %d", rec.Code)
	}
	// A reopened student still cannot ask for help on a closed live lab.
	f.exec(t, `INSERT INTO lab_extensions (lab_id, member_id, org_id, class_id, until, granted_by) VALUES ($1, $2, $3, $4, now() + interval '1 hour', $5)`,
		lid, dinaID, w.A.Org.ID, class, w.A.Professor.ID)
	if rec := f.do("POST", help, `{}`, dina); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("reopened on closed live lab: %d %s", rec.Code, rec.Body)
	}
	// Archived class refuses help requests even on an open lab.
	openLab, _, _ := f.newStatsLab(t, class, fmt.Sprintf(`{"title":"OpenArchive","kind":"live","session_id":%q}`, session), 1)
	f.do("POST", openLab+"/open", "", w.ProfA)
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, class)
	if rec := f.do("POST", myHelpPath(class, uuid.MustParse(strings.TrimPrefix(openLab, "/app/classes/"+class.String()+"/labs/"))), `{}`, dina); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived class: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, class)
	if n := f.count(t, `SELECT count(*) FROM lab_help_requests WHERE lab_id = $1 AND state <> 'closed'`, lid); n != 0 ||
		f.count(t, `SELECT count(*) FROM lab_help_requests WHERE lab_id = $1 AND closed_reason = 'lab_closed'`, lid) != 2 {
		t.Errorf("after the close: %d pending", n)
	}
	if rec := f.do("POST", help, `{}`, dina); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("a closed lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/help/"+bid.String()+"/take", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "help_closed" {
		t.Errorf("take in a closed lab: %d %s", rec.Code, rec.Body)
	}
	// An archived class: read only.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("DELETE", help, "", dina); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived withdraw: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", one+"/room", "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived room: %d", rec.Code)
	}
}

// TestLabHelpCascades (UX10-T02s): a member's deletion takes their
// requests (the foreign key's cascade), the lab's too.
func TestLabHelpCascades(t *testing.T) {
	f := newFixture(t)
	class, _, session, _ := f.class(t, "LBHELPCC")
	_, lid, _ := f.liveRoomLab(t, class, session, 1)
	amal, amalID := f.present(t, class, session)
	if rec := f.do("POST", myHelpPath(class, lid), `{}`, amal); rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM attendance_records WHERE member_id = $1`, amalID)
	f.exec(t, `DELETE FROM class_members WHERE id = $1`, amalID)
	if n := f.count(t, `SELECT count(*) FROM lab_help_requests WHERE lab_id = $1`, lid); n != 0 {
		t.Errorf("after the member's deletion: %d", n)
	}
	bilal, _ := f.present(t, class, session)
	if rec := f.do("POST", myHelpPath(class, lid), `{}`, bilal); rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `DELETE FROM lab_submissions WHERE lab_id = $1`, lid)
	f.exec(t, `DELETE FROM labs WHERE id = $1`, lid)
	if n := f.count(t, `SELECT count(*) FROM lab_help_requests WHERE lab_id = $1`, lid); n != 0 {
		t.Errorf("after the lab's deletion: %d", n)
	}
}

// TestLabHelpSessionClose (UX10-T02s, MinIO: the attendance fixture): the
// professor's close of the session closes its live lab's pending requests
// in its transaction.
func TestLabHelpSessionClose(t *testing.T) {
	f := filesFixture(t)
	class, _, session, _ := f.class(t, "LBHELPSC")
	_, lid, _ := f.liveRoomLab(t, class, session, 1)
	amal, _ := f.present(t, class, session)
	if rec := f.do("POST", myHelpPath(class, lid), `{}`, amal); rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/classes/"+class.String()+"/attendance/sessions/"+session.String()+"/close", "", f.w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close the session: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM lab_help_requests WHERE lab_id = $1 AND state = 'closed' AND closed_reason = 'lab_closed'`, lid); n != 1 {
		t.Errorf("after the session's close: %d closed", n)
	}
}

func (f fixture) released(t *testing.T, ex uuid.UUID) bool {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM lab_exercises WHERE id = $1 AND released_at IS NOT NULL`, ex) == 1
}

// autoAudits counts the server's releases of lab (no actor, auto).
func (f fixture) autoAudits(t *testing.T, lab uuid.UUID) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'lab.exercise_released' AND target_id = $1 AND actor_id IS NULL AND meta->>'auto' = 'true'`, lab)
}

// TestLabAutoRelease (UX10-T02s): the threshold set and refused; the next
// exercise released by the server exactly at the threshold of the room
// (removed and absent students in neither number), once, one step at a
// time, after a first answer only, or when set while already reached.
func TestLabAutoRelease(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, session, _ := f.class(t, "LBAUT2AA")
	one, lid, ex := f.liveRoomLab(t, class, session, 4)
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatalf("watch: %q", code)
	}
	students := make([]*http.Cookie, 5)
	ids := make([]uuid.UUID, 5)
	for i := range students {
		students[i], ids[i] = f.present(t, class, session)
	}
	// Outside the room: a removed member, an absent one (their answers,
	// written directly, never count).
	_, goneID := f.present(t, class, session)
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, goneID)
	_, absentID := f.liveMember(t, class, nil)
	f.record(t, class, session, absentID, "absent", "manual")
	for _, m := range []uuid.UUID{goneID, absentID} {
		f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, 1, 'x')`,
			w.A.Org.ID, class, lid, ex[0], m)
	}

	// Set: refused out of range, for a normal lab; set once (audited once).
	for _, body := range []string{`{"percent":0}`, `{"percent":101}`} {
		if rec := f.do("PUT", one+"/auto-release", body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_percent" {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	normal, _, _ := f.newStatsLab(t, class, `{"title":"Normal","kind":"normal","session_id":null}`, 1)
	if rec := f.do("PUT", normal+"/auto-release", `{"percent":50}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_live" {
		t.Errorf("a normal lab: %d %s", rec.Code, rec.Body)
	}
	for range 2 {
		rec := f.do("PUT", one+"/auto-release", `{"percent":60}`, w.ProfA)
		if l := lab(t, rec); rec.Code != http.StatusOK || l.AutoReleasePercent == nil || *l.AutoReleasePercent != 60 {
			t.Errorf("set: %d %s", rec.Code, rec.Body)
		}
	}
	if f.audits(t, "lab.auto_release_set") != 1 {
		t.Errorf("set audited %d", f.audits(t, "lab.auto_release_set"))
	}
	if r := f.room(t, one); r.Room != 5 || r.AutoRelease == nil || r.AutoRelease.Percent != 60 || r.AutoRelease.NextExerciseID == nil ||
		*r.AutoRelease.NextExerciseID != ex[1] || *r.AutoRelease.PreviousExerciseID != ex[0] || r.AutoRelease.Answered != 0 || r.AutoRelease.Room != 5 {
		t.Errorf("room: %+v %+v", r, r.AutoRelease)
	}

	// 60 % of 5: 3 answers. Two: not yet.
	answer(t, f, students[0], class, lid, ex[0], 0, "a")
	answer(t, f, students[1], class, lid, ex[0], 0, "a")
	if f.released(t, ex[1]) {
		t.Fatal("released below the threshold")
	}
	// A second version is not a new answer.
	answer(t, f, students[0], class, lid, ex[0], 1, "b")
	if f.released(t, ex[1]) {
		t.Fatal("released on a revision")
	}
	// The third: exactly 60 %: released, audited with no actor, pushed.
	answer(t, f, students[2], class, lid, ex[0], 0, "a")
	if !f.released(t, ex[1]) || f.autoAudits(t, lid) != 1 {
		t.Fatalf("not released at the threshold (%d audits)", f.autoAudits(t, lid))
	}
	for {
		m := prof.pushed()
		if m.Type == labs.ExerciseReleased {
			var r labs.Released
			_ = json.Unmarshal(m.Data, &r)
			if r.ExerciseID != ex[1] {
				t.Errorf("pushed: %s", m.Data)
			}
			break
		}
	}
	if f.released(t, ex[2]) {
		t.Fatal("two steps at once")
	}
	// The next one waits for its own share: one answer to ex 2 is 20 %.
	answer(t, f, students[0], class, lid, ex[1], 0, "a")
	if f.released(t, ex[2]) {
		t.Fatal("released at 20 %")
	}
	// The share reached without a first answer through the API (written
	// directly): a later revision does not check; the next first answer does.
	for _, m := range ids[1:3] {
		f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, 1, 'x')`,
			w.A.Org.ID, class, lid, ex[1], m)
	}
	answer(t, f, students[0], class, lid, ex[1], 1, "b")
	if f.released(t, ex[2]) {
		t.Fatal("released on a revision")
	}
	answer(t, f, students[3], class, lid, ex[1], 0, "a")
	if !f.released(t, ex[2]) || f.autoAudits(t, lid) != 2 {
		t.Fatalf("ex 3 not released (%d audits)", f.autoAudits(t, lid))
	}
	// Turned off, then set while already reached: released at once.
	if rec := f.do("PUT", one+"/auto-release", `{"percent":null}`, w.ProfA); rec.Code != http.StatusOK || lab(t, rec).AutoReleasePercent != nil {
		t.Errorf("off: %d %s", rec.Code, rec.Body)
	}
	for _, m := range ids {
		f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, 1, 'x')`,
			w.A.Org.ID, class, lid, ex[2], m)
	}
	if rec := f.do("PUT", one+"/auto-release", `{"percent":100}`, w.ProfA); rec.Code != http.StatusOK || !f.released(t, ex[3]) || f.autoAudits(t, lid) != 3 {
		t.Errorf("set when reached: %d, released %v", rec.Code, f.released(t, ex[3]))
	}
	if r := f.room(t, one); r.AutoRelease == nil || r.AutoRelease.NextExerciseID != nil {
		t.Errorf("none left: %+v", r.AutoRelease)
	}

	// No step without a released previous exercise.
	two, lid2, ex2 := f.newStatsLab(t, class, fmt.Sprintf(`{"title":"Rien","kind":"live","session_id":%q}`, session), 2)
	f.do("POST", two+"/open", "", w.ProfA)
	if rec := f.do("PUT", two+"/auto-release", `{"percent":1}`, w.ProfA); rec.Code != http.StatusOK || f.released(t, ex2[0]) || f.released(t, ex2[1]) || f.autoAudits(t, lid2) != 0 {
		t.Errorf("nothing released: %d", rec.Code)
	}

	// First answers at once: released once.
	three, lid3, ex3 := f.liveRoomLab(t, class, session, 2)
	if rec := f.do("PUT", three+"/auto-release", `{"percent":50}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("set: %d", rec.Code)
	}
	var wg sync.WaitGroup
	for _, c := range students {
		wg.Go(func() {
			f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lid3.String()+"/exercises/"+ex3[0].String()+"/submission", `{"rev":0,"text_md":"x","file_ids":[]}`, c)
		})
	}
	wg.Wait()
	if !f.released(t, ex3[1]) || f.autoAudits(t, lid3) != 1 {
		t.Errorf("at once: released %v, %d audits", f.released(t, ex3[1]), f.autoAudits(t, lid3))
	}

	// A closed lab, an archived class.
	f.do("POST", one+"/close", "", w.ProfA)
	if rec := f.do("PUT", one+"/auto-release", `{"percent":50}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("closed: %d %s", rec.Code, rec.Body)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("PUT", two+"/auto-release", `{"percent":50}`, w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("an impersonation: %d", rec.Code)
	}
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, class)
	if rec := f.do("PUT", two+"/auto-release", `{"percent":50}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

// TestLabInactivity (UX10-T02s): the room's students idle past 10 min are
// listed with their last activity; a save, a drafting signal and a help
// request are activity; one who finished, absent students and a closed lab
// list nobody.
func TestLabInactivity(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, session, _ := f.class(t, "LB2DLEAA")
	one, lid, ex := f.liveRoomLab(t, class, session, 2)
	if rec := f.do("POST", one+"/exercises/"+ex[1].String()+"/release", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	// Everybody checked in 20 minutes ago; the lab seen then.
	f.exec(t, `UPDATE labs SET opened_notified_at = now() - interval '20 minutes' WHERE id = $1`, lid)
	member := func() (*http.Cookie, uuid.UUID) {
		c, id := f.liveMember(t, class, nil)
		f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source, checked_in_at, created_at)
			VALUES ($1, $2, $3, $4, 'present', 'qr', now() - interval '20 minutes', now() - interval '20 minutes')`, session, id, class, w.A.Org.ID)
		return c, id
	}
	_, idleID := member()
	saver, saverID := member()
	drafter, drafterID := member()
	helper, helperID := member()
	_, oldID := member()
	_, doneID := member()
	_, absentID := f.liveMember(t, class, nil)
	f.record(t, class, session, absentID, "absent", "manual")
	sub := func(m, e uuid.UUID, ago string) {
		f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md, created_at, updated_at)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, 1, 'x', now() - $6::interval, now() - $6::interval)`, w.A.Org.ID, class, lid, e, m, ago)
	}
	sub(oldID, ex[0], "15 minutes")
	sub(doneID, ex[0], "15 minutes")
	sub(doneID, ex[1], "15 minutes")
	answer(t, f, saver, class, lid, ex[0], 0, "a")
	if code := f.socket(t, srv, drafter).send(labs.DraftingMessage, map[string]any{"class_id": class, "lab_id": lid, "exercise_id": ex[0]}); code != "" {
		t.Fatalf("drafting: %q", code)
	}
	if rec := f.do("POST", myHelpPath(class, lid), `{}`, helper); rec.Code != http.StatusCreated {
		t.Fatalf("help: %d", rec.Code)
	}
	r := f.room(t, one)
	got := map[uuid.UUID]time.Time{}
	for _, x := range r.Inactive {
		got[x.MemberID] = x.Since
	}
	if r.InactiveAfterSeconds != 600 || r.Room != 6 || len(got) != 2 {
		t.Errorf("inactive: %+v (room %d)", r.Inactive, r.Room)
	}
	if s, ok := got[idleID]; !ok || time.Since(s) < 19*time.Minute {
		t.Errorf("idle: %v %v", s, ok)
	}
	if s, ok := got[oldID]; !ok || time.Since(s) > 16*time.Minute || time.Since(s) < 14*time.Minute {
		t.Errorf("an old save: %v %v", s, ok)
	}
	for name, id := range map[string]uuid.UUID{"saver": saverID, "drafter": drafterID, "helper": helperID, "done": doneID, "absent": absentID} {
		if _, ok := got[id]; ok {
			t.Errorf("%s listed", name)
		}
	}
	// Ten minutes on, the drafter and the saver are idle too (the helper's request too).
	f.svc.WithClock(func() time.Time { return time.Now().Add(InactiveAfterForTest) })
	if r := f.room(t, one); len(r.Inactive) != 5 {
		t.Errorf("later: %+v", r.Inactive)
	}
	f.svc.WithClock(time.Now)
	f.do("POST", one+"/close", "", w.ProfA)
	if r := f.room(t, one); len(r.Inactive) != 0 {
		t.Errorf("closed: %+v", r.Inactive)
	}
}

// InactiveAfterForTest is a little more than InactiveAfter.
const InactiveAfterForTest = labs.InactiveAfter + time.Minute

// TestLabRoomMessage (UX10-T02s): the message is pushed to the lab's
// students (not another class's) and its staff channel, held for the
// students' view and the room read, lapses; the rate, the bounds and who
// may send.
func TestLabRoomMessage(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, session, _ := f.class(t, "LBMSGAAA")
	one, lid, _ := f.liveRoomLab(t, class, session, 1)
	amal, _ := f.present(t, class, session)
	absent, absentID := f.liveMember(t, class, nil)
	f.record(t, class, session, absentID, "absent", "manual")
	outsider, _ := f.liveMember(t, f.classOf(t, w.A.Professor.ID, "LBMSGAAB"), nil)
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatalf("watch: %q", code)
	}
	sa, sb, so := f.socket(t, srv, amal), f.socket(t, srv, absent), f.socket(t, srv, outsider)
	rec := f.do("POST", one+"/message", `{"text":"  Pause de 5 min\r\nReprise à 15 h  "}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("send: %d %s", rec.Code, rec.Body)
	}
	want := "Pause de 5 min\nReprise à 15 h"
	for name, c := range map[string]conn{"present": sa, "absent": sb} {
		m := c.typed(labs.RoomMessageType)
		var p labs.RoomPush
		_ = json.Unmarshal(m.Data, &p)
		if !strings.HasPrefix(m.Topic, "user:") || p.Text != want || p.LabID != lid || p.ClassID != class {
			t.Errorf("%s: %s %s", name, m.Topic, m.Data)
		}
	}
	if m := prof.pushed(); m.Type != labs.RoomMessageType {
		t.Errorf("staff: %s", m.Type)
	}
	so.noType(labs.RoomMessageType, 300*time.Millisecond)
	if _, l := myLab(t, f, class, lid, amal); l.RoomMessage == nil || l.RoomMessage.Text != want {
		t.Errorf("the student's view: %+v", l.RoomMessage)
	}
	if r := f.room(t, one); r.Message == nil || r.Message.Text != want {
		t.Errorf("the room: %+v", r.Message)
	}
	if f.audits(t, "lab.room_message_sent") != 1 || f.count(t, `SELECT count(*) FROM audit_log WHERE meta::text LIKE '%Pause%'`) != 0 {
		t.Error("audit")
	}
	// The rate: 10 s per lab.
	if rec := f.do("POST", one+"/message", `{"text":"Encore"}`, w.ProfA); rec.Code != http.StatusTooManyRequests || errCode(rec) != "rate_limited" {
		t.Errorf("rate: %d %s", rec.Code, rec.Body)
	}
	f.svc.WithClock(func() time.Time { return time.Now().Add(labs.MessageEvery + time.Second) })
	if rec := f.do("POST", one+"/message", `{"text":"Encore"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("after the wait: %d %s", rec.Code, rec.Body)
	}
	// Lapsed after 30 min.
	f.svc.WithClock(func() time.Time { return time.Now().Add(labs.MessageFor + time.Minute) })
	if _, l := myLab(t, f, class, lid, amal); l.RoomMessage != nil {
		t.Errorf("lapsed: %+v", l.RoomMessage)
	}
	f.svc.WithClock(time.Now)
	// Bounds; who sends.
	for _, body := range []string{`{"text":"   "}`, fmt.Sprintf(`{"text":%q}`, strings.Repeat("a", 501)), `{"text":"a\u0007"}`} {
		if rec := f.do("POST", one+"/message", body, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_text" {
			t.Errorf("%.20s: %d %s", body, rec.Code, rec.Body)
		}
	}
	normal, _, _ := f.newStatsLab(t, class, `{"title":"Normal","kind":"normal","session_id":null}`, 1)
	f.do("POST", normal+"/open", "", w.ProfA)
	if rec := f.do("POST", normal+"/message", `{"text":"x"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_live" {
		t.Errorf("a normal lab: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", one+"/message", `{"text":"x"}`, f.colleague(t)); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/message", `{"text":"x"}`, w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("a student: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", one+"/message", `{"text":"x"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("an impersonation: %d", rec.Code)
	}
	f.do("POST", one+"/close", "", w.ProfA)
	if rec := f.do("POST", one+"/message", `{"text":"x"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("closed: %d %s", rec.Code, rec.Body)
	}
}

// TestLabProjection (UX10-T02s): the projector's read counts over the
// room, names no one, hides an unreleased title, counts the waiting
// requests.
func TestLabProjection(t *testing.T) {
	f := newFixture(t)
	w := f.w
	class, _, session, _ := f.class(t, "LBPR2JAA")
	one, lid, ex := f.liveRoomLab(t, class, session, 2)
	a, _ := f.present(t, class, session)
	b, _ := f.present(t, class, session)
	f.present(t, class, session)
	_, absentID := f.liveMember(t, class, nil)
	f.record(t, class, session, absentID, "absent", "manual")
	f.exec(t, `INSERT INTO lab_submissions (id, org_id, class_id, lab_id, exercise_id, member_id, rev, text_md) VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, 1, 'x')`,
		w.A.Org.ID, class, lid, ex[0], absentID)
	answer(t, f, a, class, lid, ex[0], 0, "a")
	answer(t, f, b, class, lid, ex[0], 0, "a")
	f.do("POST", myHelpPath(class, lid), `{"note":"NOTE-SECRETE"}`, a)
	rec := f.do("POST", myHelpPath(class, lid), `{}`, b)
	f.do("POST", one+"/help/"+helpOf(t, rec).ID.String()+"/take", "", w.ProfA)
	rec = f.do("GET", one+"/projection", "", w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("projection: %d %s", rec.Code, rec.Body)
	}
	var p struct {
		Room        int                      `json:"room"`
		Exercises   []labs.ProjectedExercise `json:"exercises"`
		HelpWaiting int                      `json:"help_waiting"`
		Title       string                   `json:"title"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Room != 3 || p.HelpWaiting != 1 || len(p.Exercises) != 2 || p.Exercises[0].Answered != 2 || p.Exercises[0].Title == nil ||
		*p.Exercises[0].Title != "Ex 1" || p.Exercises[1].Title != nil || p.Exercises[1].ReleasedAt != nil || p.Title != "Direct" {
		t.Errorf("projection: %s", rec.Body)
	}
	for _, leak := range []string{"Étudiant", "NOTE-SECRETE", "Ex 2", "member_id"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("%q in the projection", leak)
		}
	}
	if rec := f.do("GET", one+"/projection", "", f.colleague(t)); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague: %d", rec.Code)
	}
	normal, _, _ := f.newStatsLab(t, class, `{"title":"Normal","kind":"normal","session_id":null}`, 1)
	if rec := f.do("GET", normal+"/projection", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_live" {
		t.Errorf("a normal lab: %d", rec.Code)
	}
}
