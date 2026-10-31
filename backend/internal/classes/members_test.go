package classes_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// members adds n active student members to the class (joining comes in
// M1-T05) and returns their member ids, in name order.
func (f fixture) members(t *testing.T, org, class uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	ids := make([]uuid.UUID, n)
	for i := range n {
		acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org,
			Email: fmt.Sprintf("s%03d-%s@test", i, class), DisplayName: fmt.Sprintf("Student %03d", i)})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = f.member(t, org, class, acct.ID)
	}
	return ids
}

func (f fixture) member(t *testing.T, org, class, account uuid.UUID) uuid.UUID {
	t.Helper()
	id := db.NewID()
	if _, err := f.owner.Exec(context.Background(), `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`,
		id, org, class, account); err != nil {
		t.Fatal(err)
	}
	return id
}

type groupOne struct {
	Group classes.Group `json:"group"`
}

type memberPage struct {
	Members []classes.Member `json:"members"`
	Next    string           `json:"next"`
}

func (f fixture) group(t *testing.T, c *http.Cookie, class uuid.UUID, kind, name string) classes.Group {
	t.Helper()
	rec := f.do("POST", "/app/classes/"+class.String()+"/groups", fmt.Sprintf(`{"kind":%q,"name":%q}`, kind, name), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("group: %d %s", rec.Code, rec.Body)
	}
	return decode[groupOne](t, rec).Group
}

func idsJSON(ids []uuid.UUID) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

func TestGroupsJourney(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	base := "/app/classes/" + c.ID.String()

	td1 := f.group(t, w.ProfA, c.ID, "td", "TD1")
	f.group(t, w.ProfA, c.ID, "tp", "TD1") // the same name in another kind
	if rec := f.do("POST", base+"/groups", `{"kind":"td","name":" TD1 "}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "group_exists" {
		t.Errorf("duplicate: %d %s", rec.Code, rec.Body)
	}
	for _, b := range []string{`{"kind":"x","name":"A"}`, `{"kind":"td","name":""}`, `{"kind":"td","name":"` + strings.Repeat("a", 51) + `"}`} {
		if rec := f.do("POST", base+"/groups", b, w.ProfA); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", b, rec.Code)
		}
	}
	td2 := f.group(t, w.ProfA, c.ID, "td", "TD2")
	if rec := f.do("PUT", base+"/groups/"+td2.ID.String(), `{"name":"TD1"}`, w.ProfA); rec.Code != http.StatusConflict {
		t.Errorf("rename onto a taken name: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", base+"/groups/"+td2.ID.String(), `{"name":"TD 2"}`, w.ProfA); rec.Code != http.StatusOK || decode[groupOne](t, rec).Group.Name != "TD 2" {
		t.Errorf("rename: %d %s", rec.Code, rec.Body)
	}

	ids := f.members(t, w.A.Org.ID, c.ID, 3)
	if rec := f.do("POST", base+"/members/move", fmt.Sprintf(`{"member_ids":%s,"group_id":%q}`, idsJSON(ids[:2]), td1.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}
	groups := decode[struct{ Groups []classes.Group }](t, f.do("GET", base+"/groups", "", w.ProfA)).Groups
	if len(groups) != 3 || groups[1].ID != td1.ID || groups[1].Members != 2 {
		t.Errorf("groups %+v", groups)
	}
	un := decode[memberPage](t, f.do("GET", base+"/members?group=unassigned", "", w.ProfA)).Members
	if len(un) != 1 || un[0].ID != ids[2] {
		t.Errorf("unassigned %+v", un)
	}
	in := decode[memberPage](t, f.do("GET", base+"/members?group="+td1.ID.String(), "", w.ProfA)).Members
	if len(in) != 2 || len(in[0].Groups) != 1 || in[0].Groups[0].Name != "TD1" {
		t.Errorf("in TD1 %+v", in)
	}
	// Moving to TD2 leaves TD1 (one group per kind).
	if rec := f.do("POST", base+"/members/move", fmt.Sprintf(`{"member_ids":%s,"group_id":%q}`, idsJSON(ids[:1]), td2.ID), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("move to TD2: %d %s", rec.Code, rec.Body)
	}
	all := decode[memberPage](t, f.do("GET", base+"/members", "", w.ProfA)).Members
	if len(all) != 3 || len(all[0].Groups) != 1 || all[0].Groups[0].ID != td2.ID {
		t.Errorf("after the second move %+v", all)
	}
	// Leaving the td group.
	if rec := f.do("POST", base+"/members/move", fmt.Sprintf(`{"member_ids":%s,"kind":"td"}`, idsJSON(ids[:1])), w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("unassign: %d %s", rec.Code, rec.Body)
	}
	// Deleting a group keeps its members in the class.
	if rec := f.do("DELETE", base+"/groups/"+td1.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if un := decode[memberPage](t, f.do("GET", base+"/members?group=unassigned", "", w.ProfA)).Members; len(un) != 3 {
		t.Errorf("after delete, unassigned %d", len(un))
	}
	for _, a := range []string{"class.group_created", "class.group_renamed", "class.group_deleted", "class.members_moved"} {
		if len(f.audits(t, a)) == 0 {
			t.Errorf("no %s audit", a)
		}
	}
}

// Bulk move of 50 members is one request and one transaction (M1-T03): all of
// them move, one audit row; one stranger id moves none.
func TestBulkMove(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	other := f.create(t, w.ProfA, body("M1", f.course(t, w.ProfA, "BD"), f.semA, ""))
	base := "/app/classes/" + c.ID.String()
	ids := f.members(t, w.A.Org.ID, c.ID, 50)
	td := f.group(t, w.ProfA, c.ID, "td", "TD2")
	stranger := f.members(t, w.A.Org.ID, other.ID, 1)[0]

	bad := append(append([]uuid.UUID{}, ids...), stranger)
	if rec := f.do("POST", base+"/members/move", fmt.Sprintf(`{"member_ids":%s,"group_id":%q}`, idsJSON(bad), td.ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_members" {
		t.Fatalf("with a stranger: %d %s", rec.Code, rec.Body)
	}
	if n := countIn(t, f, td.ID); n != 0 {
		t.Fatalf("a rejected move moved %d", n)
	}
	otherGroup := f.group(t, w.ProfA, other.ID, "td", "X")
	if rec := f.do("POST", base+"/members/move", fmt.Sprintf(`{"member_ids":%s,"group_id":%q}`, idsJSON(ids), otherGroup.ID), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_group" {
		t.Errorf("another class's group: %d %s", rec.Code, rec.Body)
	}

	before := len(f.audits(t, "class.members_moved"))
	rec := f.do("POST", base+"/members/move", fmt.Sprintf(`{"member_ids":%s,"group_id":%q}`, idsJSON(ids), td.ID), w.ProfA)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"moved":50`) {
		t.Fatalf("bulk: %d %s", rec.Code, rec.Body)
	}
	if n := countIn(t, f, td.ID); n != 50 {
		t.Errorf("%d in the group, want 50", n)
	}
	if got := f.audits(t, "class.members_moved"); len(got) != before+1 || !strings.Contains(got[len(got)-1], `"count": 50`) {
		t.Errorf("audits %v", got)
	}
	// Pages of 50 by name; the cursor continues.
	p := decode[memberPage](t, f.do("GET", base+"/members?limit=30", "", w.ProfA))
	if len(p.Members) != 30 || p.Next == "" {
		t.Fatalf("first page %d %q", len(p.Members), p.Next)
	}
	p2 := decode[memberPage](t, f.do("GET", base+"/members?limit=30&cursor="+p.Next, "", w.ProfA))
	if len(p2.Members) != 20 || p2.Next != "" || p2.Members[0].DisplayName != "Student 030" {
		t.Errorf("second page %d %q %+v", len(p2.Members), p2.Next, p2.Members[0])
	}
}

func countIn(t *testing.T, f fixture, group uuid.UUID) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(*) FROM member_groups WHERE group_id = $1`, group).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMembersAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	base := "/app/classes/" + c.ID.String()
	td := f.group(t, w.ProfA, c.ID, "td", "TD-secret")
	m := f.member(t, w.A.Org.ID, c.ID, w.StudentA.ID)
	move := fmt.Sprintf(`{"member_ids":[%q],"group_id":%q}`, m, td.ID)

	cases := []authztest.IDORCase{
		{Name: "groups", Method: "GET", Path: base + "/groups", Leak: "TD-secret"},
		{Name: "create group", Method: "POST", Path: base + "/groups", Body: `{"kind":"td","name":"x"}`},
		{Name: "rename group", Method: "PUT", Path: base + "/groups/" + td.ID.String(), Body: `{"name":"x"}`},
		{Name: "delete group", Method: "DELETE", Path: base + "/groups/" + td.ID.String()},
		{Name: "members", Method: "GET", Path: base + "/members", Leak: "Student A"},
		{Name: "move", Method: "POST", Path: base + "/members/move", Body: move},
		{Name: "remove", Method: "POST", Path: base + "/members/" + m.String() + "/remove"},
	}
	authztest.RunIDOR(t, f.h, w.ProfB, cases)
	authztest.RunIDOR(t, f.h, w.StudentAC, cases)
	authztest.RunIDOR(t, f.h, w.AdminC, cases)
	if countIn(t, f, td.ID) != 0 {
		t.Error("an attacker moved a member")
	}

	// A group or member of the professor's other class, through this class.
	other := f.create(t, w.ProfA, body("M1", f.course(t, w.ProfA, "BD"), f.semA, ""))
	og := f.group(t, w.ProfA, other.ID, "td", "O")
	om := f.members(t, w.A.Org.ID, other.ID, 1)[0]
	if rec := f.do("DELETE", base+"/groups/"+og.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("other class's group: %d", rec.Code)
	}
	if rec := f.do("POST", base+"/members/"+om.String()+"/remove", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("other class's member: %d", rec.Code)
	}

	w.EnsureImpersonation(t)
	if rec := f.do("GET", base+"/members", "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation list: %d", rec.Code)
	}
	if rec := f.do("POST", base+"/members/move", move, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation move: %d %s", rec.Code, rec.Body)
	}
}

// Removal revokes the class: topic live (M1-T03): the removed student's open
// socket gets membership.changed, then a subscribed without the class, and
// the class's events stop reaching it.
func TestRemovalRevokesTopicLive(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.CookieSecure = false
	authn := auth.New(cfg, api)
	hub := realtime.New(api, authn, classes.Topics(api), realtime.Options{})
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	reg.Handle("GET /app/ws", authz.Self, hub.Serve)
	srv := httptest.NewServer(mux)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		hub.Listen(ctx, func(ctx context.Context) (*pgx.Conn, error) {
			return pgx.ConnectConfig(ctx, api.Config().ConnConfig.Copy())
		})
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		sctx, scancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer scancel()
		hub.Shutdown(sctx)
		srv.Close()
	})

	f := newFixtureWith(t, owner, api, authn)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	m := f.member(t, w.A.Org.ID, c.ID, w.StudentA.ID)
	topic := classes.ClassTopic(c.ID)

	ws := dial(t, srv.URL, w.StudentAC)
	if e := readWS(t, ws); e.Type != "subscribed" || !strings.Contains(string(e.Data), topic) {
		t.Fatalf("first %+v %s", e, e.Data)
	}
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/"+m.String()+"/remove", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if e := readWS(t, ws); e.Type != classes.MembershipChanged {
		t.Fatalf("got %+v, want %s", e, classes.MembershipChanged)
	}
	if e := readWS(t, ws); e.Type != "subscribed" || strings.Contains(string(e.Data), topic) {
		t.Fatalf("after removal %+v %s", e, e.Data)
	}
	if n := hub.Publish(topic, "test.ping", nil); n != 0 {
		t.Errorf("the class topic still reaches %d connections", n)
	}
	// Removing again changes nothing and emits nothing.
	if rec := f.do("POST", "/app/classes/"+c.ID.String()+"/members/"+m.String()+"/remove", "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("second remove: %d", rec.Code)
	}
	if got := decode[memberPage](t, f.do("GET", "/app/classes/"+c.ID.String()+"/members?status=removed", "", w.ProfA)).Members; len(got) != 1 {
		t.Errorf("removed list %+v", got)
	}
	if len(f.audits(t, "class.member_removed")) != 1 {
		t.Error("want one member_removed audit")
	}
}

type wsEnv struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func dial(t *testing.T, url string, c *http.Cookie) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/app/ws?v=1",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {c.String()}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	return ws
}

func readWS(t *testing.T, ws *websocket.Conn) wsEnv {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, b, err := ws.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var e wsEnv
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

// The cursor follows Postgres's lower(), so accented capitals page without
// skipping or repeating anyone.
func TestMemberPagesWithAccents(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.create(t, w.ProfA, body("L3", f.course(t, w.ProfA, "Algo"), f.semA, ""))
	q := dbq.New(f.owner)
	names := []string{"Émilie", "emma", "Éric", "zoé", "Ünal", "ali"}
	for i, n := range names {
		acct, err := q.CreateAccount(context.Background(), dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &w.A.Org.ID,
			Email: fmt.Sprintf("acc%d@test", i), DisplayName: n})
		if err != nil {
			t.Fatal(err)
		}
		f.member(t, w.A.Org.ID, c.ID, acct.ID)
	}
	seen := map[uuid.UUID]bool{}
	cursor := ""
	for range len(names) + 1 {
		p := decode[memberPage](t, f.do("GET", "/app/classes/"+c.ID.String()+"/members?limit=1&cursor="+cursor, "", w.ProfA))
		for _, m := range p.Members {
			if seen[m.ID] {
				t.Fatalf("%s repeated", m.DisplayName)
			}
			seen[m.ID] = true
		}
		if cursor = p.Next; cursor == "" {
			break
		}
	}
	if len(seen) != len(names) {
		t.Errorf("paged %d of %d members", len(seen), len(names))
	}
}
