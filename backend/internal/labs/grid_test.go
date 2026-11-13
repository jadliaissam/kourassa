package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/labs"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
)

// conn is a test socket.
type conn struct {
	t  *testing.T
	ws *websocket.Conn
}

func (f fixture) socket(t *testing.T, srv *httptest.Server, c *http.Cookie) conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/app/ws?v=1", &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {c.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return conn{t: t, ws: ws}
}

func (c conn) next(d time.Duration) (realtime.Envelope, bool) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_, raw, err := c.ws.Read(ctx)
	if err != nil {
		return realtime.Envelope{}, false
	}
	var m realtime.Envelope
	if err := json.Unmarshal(raw, &m); err != nil {
		c.t.Fatal(err)
	}
	return m, true
}

// send sends a client message and returns its ack's error code ("" when ok).
func (c conn) send(typ string, data any) string {
	c.t.Helper()
	id := uuid.NewString()
	b, _ := json.Marshal(map[string]any{"id": id, "type": typ, "data": data})
	if err := c.ws.Write(context.Background(), websocket.MessageText, b); err != nil {
		c.t.Fatal(err)
	}
	for {
		m, ok := c.next(5 * time.Second)
		if !ok {
			c.t.Fatalf("no ack for %s", typ)
		}
		if m.Type == "ack" && m.ID == id {
			if m.Error != nil {
				return m.Error.Code
			}
			return ""
		}
	}
}

// pushed waits for the next event of the grid's channel.
func (c conn) pushed() realtime.Envelope {
	c.t.Helper()
	for {
		m, ok := c.next(5 * time.Second)
		if !ok {
			c.t.Fatal("nothing pushed")
		}
		if m.Topic != "" && strings.HasPrefix(m.Topic, "lab:") {
			return m
		}
	}
}

// quiet fails if a lab: event arrives within d.
func (c conn) quiet(d time.Duration) {
	c.t.Helper()
	deadline := time.Now().Add(d)
	for {
		m, ok := c.next(time.Until(deadline))
		if !ok {
			return
		}
		if strings.HasPrefix(m.Topic, "lab:") {
			c.t.Errorf("pushed: %s %s %s", m.Topic, m.Type, m.Data)
			return
		}
	}
}

// keys returns an event's payload fields (ids only).
func keys(t *testing.T, m realtime.Envelope) []string {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(m.Data, &v); err != nil {
		t.Fatal(err)
	}
	return slices.Sorted(maps.Keys(v))
}

type gridList struct {
	Students    []labs.GridStudent       `json:"students"`
	Submissions []labs.SubmissionSummary `json:"submissions"`
	Extensions  []labs.GridExtension     `json:"extensions"`
}

// TestLabGrid (M4-T04 acceptance): the grid's rows (the class's active
// students; a live lab's group only) and cells over REST; only the class's
// owner attaches to the lab's channel (a colleague, another org, a student
// and the admin are refused); a save and a release are pushed after their
// commit, ids only; another lab (another class's too) never pushes here;
// a state change is pushed; nothing after the leave.
func TestLabGrid(t *testing.T) {
	f := newFixture(t)
	w := f.w
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, _, _, _ := f.class(t, "LBGRDXAA")
	other, _, _, _ := f.class(t, "LBGRDXBB")
	newLab := func(class uuid.UUID, body string) (string, uuid.UUID, uuid.UUID) {
		t.Helper()
		base := "/app/classes/" + class.String() + "/labs"
		rec := f.do("POST", base, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		l := lab(t, rec)
		one := base + "/" + l.ID.String()
		ex := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":""}`, w.ProfA)).Items[0].ID
		return one, l.ID, ex
	}
	put := func(c *http.Cookie, class, lid, eid uuid.UUID, rev int, text string) int {
		t.Helper()
		rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lid.String()+"/exercises/"+eid.String()+"/submission",
			fmt.Sprintf(`{"rev":%d,"text_md":%q,"file_ids":[]}`, rev, text), c)
		return rec.Code
	}

	normal, nid, nex := newLab(class, `{"title":"À rendre","kind":"normal","session_id":null}`)
	f.do("POST", normal+"/open", "", w.ProfA)
	elsewhere, oid, oex := newLab(other, `{"title":"Ailleurs","kind":"normal","session_id":null}`)
	f.do("POST", elsewhere+"/open", "", w.ProfA)
	amal, amalID := f.liveMember(t, class, nil)
	badr, _ := f.liveMember(t, class, nil)
	outsider, _ := f.liveMember(t, other, nil)

	// The grid over REST: the class's two students, no answer yet.
	var g gridList
	rec := f.do("GET", normal+"/submissions", "", w.ProfA)
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	if rec.Code != http.StatusOK || len(g.Students) != 2 || len(g.Submissions) != 0 {
		t.Fatalf("grid: %d %s", rec.Code, rec.Body)
	}

	// Who attaches: the owner only.
	msg := map[string]any{"lab_id": nid}
	for name, c := range map[string]*http.Cookie{"colleague": f.colleague(t), "another org": w.ProfB} {
		if code := f.socket(t, srv, c).send(labs.GridWatch, msg); code != "not_found" {
			t.Errorf("%s watches: %q", name, code)
		}
	}
	for name, c := range map[string]*http.Cookie{"student": amal, "admin": w.AdminC} {
		if code := f.socket(t, srv, c).send(labs.GridWatch, msg); code != "forbidden" {
			t.Errorf("%s watches: %q", name, code)
		}
	}
	prof := f.socket(t, srv, w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": uuid.New()}); code != "not_found" {
		t.Errorf("an unknown lab: %q", code)
	}
	if code := prof.send(labs.GridWatch, map[string]any{}); code != "bad_message" {
		t.Errorf("no lab: %q", code)
	}
	if code := prof.send(labs.GridWatch, msg); code != "" {
		t.Fatalf("watch: %q", code)
	}
	// An impersonation of the owner reads, so it watches too.
	w.EnsureImpersonation(t)
	imp := f.socket(t, srv, w.ImpersonatingA)
	if code := imp.send(labs.GridWatch, msg); code != "" {
		t.Fatalf("an impersonation watches: %q", code)
	}

	// A save: pushed after its commit, ids and the revision only.
	if code := put(amal, class, nid, nex, 0, "réponse"); code != http.StatusOK {
		t.Fatalf("save: %d", code)
	}
	m := prof.pushed()
	var sub labs.Submission
	_ = json.Unmarshal(m.Data, &sub)
	if m.Topic != labs.Topic(nid) || m.Type != labs.SubmissionUpdated || sub.LabID != nid || sub.ExerciseID != nex || sub.MemberID != amalID || sub.Rev != 1 || sub.SubmissionID == uuid.Nil {
		t.Fatalf("save pushed: %s %s %s", m.Topic, m.Type, m.Data)
	}
	if got := keys(t, m); !slices.Equal(got, []string{"exercise_id", "lab_id", "member_id", "rev", "submission_id"}) {
		t.Errorf("payload: %v", got)
	}
	if m := imp.pushed(); m.Type != labs.SubmissionUpdated || m.Topic != labs.Topic(nid) {
		t.Errorf("the impersonation's push: %s %s", m.Topic, m.Type)
	}
	// The same answer again (no revision), another class's lab and another
	// lab of the class: nothing here; the next push is Badr's.
	put(amal, class, nid, nex, 1, "réponse")
	if code := put(outsider, other, oid, oex, 0, "ailleurs"); code != http.StatusOK {
		t.Fatalf("save elsewhere: %d", code)
	}
	put(badr, class, nid, nex, 0, "moi")
	m = prof.pushed()
	_ = json.Unmarshal(m.Data, &sub)
	if m.Type != labs.SubmissionUpdated || sub.MemberID == amalID || sub.Rev != 1 {
		t.Errorf("next push: %s %s", m.Type, m.Data)
	}
	put(amal, class, nid, nex, 1, "réponse 2")
	_ = json.Unmarshal(prof.pushed().Data, &sub)
	if sub.MemberID != amalID || sub.Rev != 2 {
		t.Errorf("second revision: %+v", sub)
	}
	// A stale save (another device saved meanwhile) is refused: nothing
	// pushed (the next push read is the release below; a read's timeout
	// would close the socket, so quiet comes last).
	if code := put(amal, class, nid, nex, 1, "vieux brouillon"); code != http.StatusConflict {
		t.Errorf("stale save: %d", code)
	}
	// The grid read again holds what was pushed.
	rec = f.do("GET", normal+"/submissions", "", w.ProfA)
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	if len(g.Submissions) != 2 {
		t.Errorf("grid after the saves: %s", rec.Body)
	}

	// A live lab of a group's session: its rows are the group's members;
	// the channel follows the lab watched last (one slot).
	td := uuid.New()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', 'TD1')`, td, w.A.Org.ID, class)
	group := uuid.New()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'open', now(), now() + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, group, w.A.Org.ID, class, td, w.A.Professor.ID)
	live, lid, lex := newLab(class, fmt.Sprintf(`{"title":"Direct","kind":"live","session_id":%q}`, group))
	_, inID := f.liveMember(t, class, &td)
	rec = f.do("GET", live+"/submissions", "", w.ProfA)
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	if len(g.Students) != 1 || g.Students[0].MemberID != inID {
		t.Errorf("a group's live lab rows: %s", rec.Body)
	}
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatalf("watch the live lab: %q", code)
	}
	f.do("POST", live+"/exercises/"+lex.String()+"/release", "", w.ProfA)
	m = prof.pushed()
	var rel labs.Released
	_ = json.Unmarshal(m.Data, &rel)
	if m.Topic != labs.Topic(lid) || m.Type != labs.ExerciseReleased || rel.LabID != lid || rel.ExerciseID != lex {
		t.Errorf("release pushed: %s %s %s", m.Topic, m.Type, m.Data)
	}
	if got := keys(t, m); !slices.Equal(got, []string{"exercise_id", "lab_id"}) {
		t.Errorf("release payload: %v", got)
	}
	// Released again: nothing; the lab watched before: nothing; the opening is pushed.
	f.do("POST", live+"/exercises/"+lex.String()+"/release", "", w.ProfA)
	put(amal, class, nid, nex, 2, "réponse 3")
	f.do("POST", live+"/open", "", w.ProfA)
	m = prof.pushed()
	var st labs.State
	_ = json.Unmarshal(m.Data, &st)
	if m.Type != labs.StateChanged || st.LabID != lid || st.State != labs.Open {
		t.Errorf("open pushed: %s %s", m.Type, m.Data)
	}

	// The sweeper's due close is pushed too.
	if code := prof.send(labs.GridWatch, msg); code != "" {
		t.Fatal(code)
	}
	f.exec(t, `UPDATE labs SET closes_at = now() - interval '1 minute' WHERE id = $1`, nid)
	if err := f.svc.CloseDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	m = prof.pushed()
	_ = json.Unmarshal(m.Data, &st)
	if m.Type != labs.StateChanged || st.LabID != nid || st.State != labs.Closed {
		t.Errorf("due close pushed: %s %s", m.Type, m.Data)
	}
	// A save to the closed lab is refused: nothing pushed (the next push
	// read is the close below).
	if code := put(badr, class, nid, nex, 1, "trop tard"); code != http.StatusConflict {
		t.Errorf("save to a closed lab: %d", code)
	}

	// The professor's close is pushed.
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": lid}); code != "" {
		t.Fatal(code)
	}
	if rec := f.do("POST", live+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rec.Code, rec.Body)
	}
	m = prof.pushed()
	_ = json.Unmarshal(m.Data, &st)
	if m.Type != labs.StateChanged || st.LabID != lid || st.State != labs.Closed {
		t.Errorf("close pushed: %s %s", m.Type, m.Data)
	}

	// After the leave, nothing more (a save, a close).
	third, tid, tex := newLab(class, `{"title":"Troisième","kind":"normal","session_id":null}`)
	f.do("POST", third+"/open", "", w.ProfA)
	if code := prof.send(labs.GridWatch, map[string]any{"lab_id": tid}); code != "" {
		t.Fatal(code)
	}
	if code := prof.send(labs.GridLeave, map[string]any{}); code != "" {
		t.Fatal(code)
	}
	if code := put(amal, class, tid, tex, 0, "après"); code != http.StatusOK {
		t.Fatalf("save after the leave: %d", code)
	}
	f.do("POST", third+"/close", "", w.ProfA)
	prof.quiet(300 * time.Millisecond)
}
