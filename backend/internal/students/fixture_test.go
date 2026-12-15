package students_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/chat"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/students"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

type fixture struct {
	h       http.Handler
	owner   *pgxpool.Pool
	api     *pgxpool.Pool
	world   *authztest.World
	authn   *auth.Service
	counter *testdb.QueryCounter
	chat    *chat.Service
	sem     uuid.UUID
	now     time.Time
	n       int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	counted, counter := testdb.Counting(t, api)
	f := &fixture{owner: owner, api: api, authn: authn, counter: counter, now: time.Now().UTC().Truncate(time.Second)}
	f.chat = chat.New(counted, chat.Config{})
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	students.New(counted, f.chat).WithClock(func() time.Time { return f.now }).Routes(reg)
	f.h = mux
	f.world = authztest.NewWorld(t, authn, owner)
	ctx := context.Background()
	q := dbq.New(owner)
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: f.world.A.Org.ID, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		t.Fatal(err)
	}
	sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: f.world.A.Org.ID, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
	if err != nil {
		t.Fatal(err)
	}
	f.sem = sem.ID
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

func (f *fixture) code8() string {
	f.n++
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	s := make([]byte, 8)
	for i, n := 0, f.n; i < 8; i, n = i+1, n/len(alphabet) {
		s[i] = alphabet[n%len(alphabet)]
	}
	return string(s)
}

func (f *fixture) ago(h float64) time.Time { return f.now.Add(-time.Duration(h * float64(time.Hour))) }

// class makes a class of professor A in org A (DMs on).
func (f *fixture) class(t *testing.T) uuid.UUID {
	t.Helper()
	return f.classOf(t, f.world.A.Org.ID, f.world.A.Professor.ID)
}

func (f *fixture) classOf(t *testing.T, org, owner uuid.UUID) uuid.UUID {
	t.Helper()
	crs := db.NewID()
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, 'Cours', 'fr')`, crs, owner)
	id := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, chat_dm_enabled) VALUES ($1, $2, $3, $4, $5, 'L3 Algo', $6, true)`,
		id, org, crs, f.sem, owner, f.code8())
	return id
}

// member adds a student of org A with the member status and returns the member.
func (f *fixture) member(t *testing.T, class uuid.UUID, name, status string) uuid.UUID {
	t.Helper()
	org := f.world.A.Org.ID
	acct, err := dbq.New(f.owner).CreateAccount(context.Background(), dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org,
		Email: uuid.NewString() + "@etu.test", DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	m, err := dbq.New(f.owner).CreateClassMember(context.Background(), dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class, AccountID: acct.ID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

func (f *fixture) accountOf(t *testing.T, member uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT account_id FROM class_members WHERE id = $1`, member).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (f *fixture) group(t *testing.T, class uuid.UUID, kind, name string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, id, f.world.A.Org.ID, class, kind, name)
	return id
}

func (f *fixture) join(t *testing.T, class, group, member uuid.UUID, kind string) {
	t.Helper()
	f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, $5)`, member, group, class, f.world.A.Org.ID, kind)
}

// closed adds a closed session of the class n hours ago.
func (f *fixture) closed(t *testing.T, class uuid.UUID, hoursAgo float64) uuid.UUID {
	t.Helper()
	id := db.NewID()
	at := f.ago(hoursAgo)
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
		VALUES ($1, $2, $3, 'closed', $4, $5, 10, decode(repeat('ab', 32), 'hex'), $6, $5)`, id, f.world.A.Org.ID, class, at, at.Add(2*time.Hour), f.world.A.Professor.ID)
	return id
}

// sessions makes n closed sessions of the class, oldest first.
func (f *fixture) sessions(t *testing.T, class uuid.UUID, n int) []uuid.UUID {
	t.Helper()
	var ids []uuid.UUID
	for i := range n {
		ids = append(ids, f.closed(t, class, float64(48*(n-i)+10)))
	}
	return ids
}

// records writes the member's records, one letter (p, l, a, e, - for none) per session.
func (f *fixture) records(t *testing.T, class uuid.UUID, sessions []uuid.UUID, member uuid.UUID, letters string) {
	t.Helper()
	names := map[rune]string{'p': "present", 'l': "late", 'a': "absent", 'e': "excused"}
	for i, l := range letters {
		if l == '-' {
			continue
		}
		f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, $5, 'manual')`,
			sessions[i], member, class, f.world.A.Org.ID, names[l])
	}
}

func (f *fixture) marks(t *testing.T, class, member uuid.UUID, plus, minus int) {
	t.Helper()
	for range plus {
		f.exec(t, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES ($1, $2, $3, $4, 1, $5)`, db.NewID(), f.world.A.Org.ID, class, member, f.world.A.Professor.ID)
	}
	for range minus {
		f.exec(t, `INSERT INTO participation_marks (id, org_id, class_id, member_id, value, created_by) VALUES ($1, $2, $3, $4, -1, $5)`, db.NewID(), f.world.A.Org.ID, class, member, f.world.A.Professor.ID)
	}
}

// category makes a grade category and returns its id.
func (f *fixture) category(t *testing.T, class uuid.UUID, name string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO grade_categories (id, org_id, class_id, name, weight, position) VALUES ($1, $2, $3, $4, 1, 0)`, id, f.world.A.Org.ID, class, name)
	return id
}

// column makes a manual graded column (on 20) in the category.
func (f *fixture) column(t *testing.T, class, cat uuid.UUID, title string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, category_id, grades_final_at) VALUES ($1, $2, $3, 'manual', $4, 20, $5, now())`, id, f.world.A.Org.ID, class, title, cat)
	return id
}

func (f *fixture) grade(t *testing.T, class, col, member uuid.UUID, value float64) {
	t.Helper()
	f.exec(t, `INSERT INTO grades (assessment_id, member_id, org_id, class_id, value, updated_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		col, member, f.world.A.Org.ID, class, value, f.world.A.Professor.ID)
}

func (f *fixture) get(class any, query string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, "GET", fmt.Sprintf("/app/classes/%v/students%s", class, query), "", c)
}

func (f *fixture) post(class any, action, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, "POST", fmt.Sprintf("/app/classes/%v/students/bulk/%s", class, action), body, c)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

// list reads the class's list as its owner with the query.
func (f *fixture) list(t *testing.T, class uuid.UUID, query string) students.List {
	t.Helper()
	rec := f.get(class, query, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("list %q: %d %s", query, rec.Code, rec.Body.String())
	}
	return decode[students.List](t, rec)
}

func (f *fixture) classRow(t *testing.T, class uuid.UUID) dbq.Class {
	t.Helper()
	c, err := dbq.New(f.owner).GetClass(context.Background(), dbq.GetClassParams{ID: class, OrgID: f.world.A.Org.ID, OwnerID: f.world.A.Professor.ID})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	return n
}

func ids(xs ...uuid.UUID) string {
	b, _ := json.Marshal(xs)
	return string(b)
}

func byID(l students.List, id uuid.UUID) *students.Student {
	for i := range l.Students {
		if l.Students[i].ID == id {
			return &l.Students[i]
		}
	}
	return nil
}

func near(a *float64, want float64) bool { return a != nil && *a > want-0.0001 && *a < want+0.0001 }

type httptestRecorder = httptest.ResponseRecorder

func request(h http.Handler, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(h, method, path, body, c)
}

// otherProfessor is a second professor of org A (not the owner), signed in.
func (f *fixture) otherProfessor(t *testing.T) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	p2, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: uuid.NewString() + "@world-a.test", DisplayName: "Prof Two"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbq.New(f.owner).AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: f.world.A.Org.ID, ProfessorID: p2.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, p2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}
