package search_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/search"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h       http.Handler
	owner   *pgxpool.Pool
	api     *pgxpool.Pool
	world   *authztest.World
	authn   *auth.Service
	counter *testdb.QueryCounter
	semA    uuid.UUID
	semB    uuid.UUID
	n       int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	counted, counter := testdb.Counting(t, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	search.New(counted).Routes(reg)
	w := authztest.NewWorld(t, authn, owner)
	f := &fixture{h: mux, owner: owner, api: api, world: w, authn: authn, counter: counter}
	ctx := context.Background()
	q := dbq.New(owner)
	for i, org := range []uuid.UUID{w.A.Org.ID, w.B.Org.ID} {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "2025-2026", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			f.semA = sem.ID
		} else {
			f.semB = sem.ID
		}
	}
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
}

// code8 is a fresh join code.
func (f *fixture) code8() string {
	f.n++
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	s := make([]byte, 8)
	for i, n := 0, f.n; i < 8; i, n = i+1, n/len(alphabet) {
		s[i] = alphabet[n%len(alphabet)]
	}
	return string(s)
}

// course makes a course of owner with one section; item adds an item to it.
type course struct{ id, section uuid.UUID }

func (f *fixture) course(t *testing.T, owner uuid.UUID, title string) course {
	t.Helper()
	c := course{db.NewID(), db.NewID()}
	f.exec(t, `INSERT INTO courses (id, owner_id, title, language) VALUES ($1, $2, $3, 'fr')`, c.id, owner, title)
	f.exec(t, `INSERT INTO course_sections (id, course_id, owner_id, title, position) VALUES ($1, $2, $3, 'Chapitre 1', 0)`, c.section, c.id, owner)
	return c
}

func (f *fixture) item(t *testing.T, owner uuid.UUID, c course, kind, title string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	url, file := "NULL", "NULL"
	switch kind {
	case "link":
		url = `'https://example.test/x'`
	case "video":
		url = `'https://www.youtube-nocookie.com/embed/abcdefghijk'`
	case "file":
		fid := db.NewID()
		f.exec(t, `INSERT INTO files (id, owner_kind, owner_id, purpose, object_key, name, mime, size) VALUES ($1, 'professor', $2, 'course_file', $3, $4, 'application/pdf', 10)`,
			fid, owner, "k/"+fid.String(), title)
		f.exec(t, `INSERT INTO course_files (course_id, owner_id, file_id) VALUES ($1, $2, $3)`, c.id, owner, fid)
		file = "'" + fid.String() + "'"
	}
	f.exec(t, fmt.Sprintf(`INSERT INTO course_items (id, course_id, owner_id, section_id, kind, title, url, file_id, position) VALUES ($1, $2, $3, $4, $5, $6, %s, %s, 0)`, url, file),
		id, c.id, owner, c.section, kind, title)
	return id
}

// class makes a class of owner in org; created is its age in minutes (older
// is larger), so the order of equal matches is the recency's.
func (f *fixture) class(t *testing.T, org, owner uuid.UUID, c course, title string, ageMin int) uuid.UUID {
	t.Helper()
	sem := f.semA
	if org == f.world.B.Org.ID {
		sem = f.semB
	}
	id := db.NewID()
	f.exec(t, `INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now() - make_interval(mins => $8))`, id, org, c.id, sem, owner, title, f.code8(), ageMin)
	return id
}

func (f *fixture) archive(t *testing.T, class uuid.UUID) {
	t.Helper()
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '30 days' WHERE id = $1`, class)
}

// student adds a student account of org to class with the member status;
// apogee "" for none. It returns the member and the account.
func (f *fixture) student(t *testing.T, org, class uuid.UUID, name, email, apogee, status string) (member, account uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: email, DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	m, err := q.CreateClassMember(ctx, dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class, AccountID: acct.ID, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	if apogee != "" {
		f.exec(t, `INSERT INTO student_profiles (account_id, org_id, institutional_id) VALUES ($1, $2, $3)`, acct.ID, org, apogee)
	}
	return m.ID, acct.ID
}

func (f *fixture) enroll(t *testing.T, org, class, account uuid.UUID, status string) uuid.UUID {
	t.Helper()
	m, err := dbq.New(f.owner).CreateClassMember(context.Background(), dbq.CreateClassMemberParams{ID: db.NewID(), OrgID: org, ClassID: class, AccountID: account, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

func (f *fixture) quiz(t *testing.T, org, class uuid.UUID, title string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title) VALUES ($1, $2, $3, 'quiz', $4)`, id, org, class, title)
	return id
}

func (f *fixture) assignment(t *testing.T, org, class uuid.UUID, title string) uuid.UUID {
	t.Helper()
	return f.assignmentIn(t, org, class, title, "open")
}

// assignmentIn is an assignment in state ("draft" or "open"), as the open
// route leaves it: the assignments row holds the state, the assessment's
// stays draft.
func (f *fixture) assignmentIn(t *testing.T, org, class uuid.UUID, title, state string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', $4, 20, now() + interval '7 days')`, id, org, class, title)
	f.exec(t, `INSERT INTO assignments (assessment_id, org_id, class_id, state) VALUES ($1, $2, $3, $4)`, id, org, class, state)
	return id
}

// column is a manual gradebook column that is not an assignment.
func (f *fixture) column(t *testing.T, org, class uuid.UUID, title string) {
	t.Helper()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, max_points, closes_at) VALUES ($1, $2, $3, 'manual', $4, 20, now())`, db.NewID(), org, class, title)
}

func (f *fixture) lab(t *testing.T, org, class uuid.UUID, title string) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO labs (id, org_id, class_id, kind, title, state) VALUES ($1, $2, $3, 'normal', $4, 'open')`, id, org, class, title)
	return id
}

// quizIn is a published quiz whose window runs from opens to closes hours from now.
func (f *fixture) quizIn(t *testing.T, org, class uuid.UUID, title string, opens, closes int) uuid.UUID {
	t.Helper()
	id := db.NewID()
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title, state, opens_at, closes_at, published_at)
		VALUES ($1, $2, $3, 'quiz', $4, 'scheduled', now() + make_interval(hours => $5), now() + make_interval(hours => $6), now())`, id, org, class, title, opens, closes)
	return id
}

// prof2 is a second active professor of org A, with a session.
func (f *fixture) prof2(t *testing.T) (dbq.Account, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	p, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "prof2@world-a.test", DisplayName: "Prof Two"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.AddOrgMembership(ctx, dbq.AddOrgMembershipParams{OrgID: f.world.A.Org.ID, ProfessorID: p.ID}); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, p, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return p, &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

func (f *fixture) get(org uuid.UUID, q string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, "GET", "/app/orgs/"+org.String()+"/search?q="+url.QueryEscape(q), "", c)
}

type hit struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Title           string    `json:"title"`
	Kind            string    `json:"kind"`
	State           string    `json:"state"`
	Email           string    `json:"email"`
	InstitutionalID *string   `json:"institutional_id"`
	ClassID         uuid.UUID `json:"class_id"`
	ClassTitle      string    `json:"class_title"`
	ClassArchived   bool      `json:"class_archived"`
	Archived        bool      `json:"archived"`
	CourseID        uuid.UUID `json:"course_id"`
	CourseTitle     *string   `json:"course_title"`
	SectionID       uuid.UUID `json:"section_id"`
	SectionTitle    string    `json:"section_title"`
}

type result struct {
	Q           string `json:"q"`
	Students    []hit  `json:"students"`
	Assignments []hit  `json:"assignments"`
	Quizzes     []hit  `json:"quizzes"`
	Labs        []hit  `json:"labs"`
	Materials   []hit  `json:"materials"`
	Classes     []hit  `json:"classes"`
}

func (r result) total() int {
	return len(r.Students) + len(r.Assignments) + len(r.Quizzes) + len(r.Labs) + len(r.Materials) + len(r.Classes)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %q: %v", rec.Code, rec.Body.String(), err)
	}
	return v
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// ok searches org A as professor A and returns the result.
func (f *fixture) ok(t *testing.T, q string) result {
	t.Helper()
	rec := f.get(f.world.A.Org.ID, q, f.world.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("search %q: %d %s", q, rec.Code, rec.Body.String())
	}
	return decode[result](t, rec)
}

func titles(hs []hit) []string {
	var out []string
	for _, h := range hs {
		out = append(out, h.Title)
	}
	return out
}

func eq(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

// base seeds professor A's course and class in org A.
func (f *fixture) base(t *testing.T) (course, uuid.UUID) {
	t.Helper()
	crs := f.course(t, f.world.A.Professor.ID, "Cours Photonique")
	return crs, f.class(t, f.world.A.Org.ID, f.world.A.Professor.ID, crs, "Photonique L3", 0)
}

func TestEachKind(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs, class := f.base(t)
	member, _ := f.student(t, a, class, "Amina Photon", "amina.benali@univ.test", "P123456789", "active")
	asg := f.assignment(t, a, class, "Devoir photonique")
	qz := f.quiz(t, a, class, "Quiz photonique")
	lab := f.lab(t, a, class, "TP photonique")
	item := f.item(t, p, crs, "page", "Photonique, chapitre 1")
	f.column(t, a, class, "Colonne photonique manuelle")

	r := f.ok(t, "photon")
	if r.Q != "photon" {
		t.Errorf("q = %q", r.Q)
	}
	if len(r.Students) != 1 || r.Students[0].ID != member || r.Students[0].Name != "Amina Photon" || r.Students[0].Email != "amina.benali@univ.test" ||
		r.Students[0].InstitutionalID == nil || *r.Students[0].InstitutionalID != "P123456789" || r.Students[0].ClassID != class || r.Students[0].ClassTitle != "Photonique L3" || r.Students[0].ClassArchived {
		t.Errorf("students = %+v", r.Students)
	}
	if len(r.Assignments) != 1 || r.Assignments[0].ID != asg || r.Assignments[0].ClassID != class || r.Assignments[0].State != "open" {
		t.Errorf("assignments = %+v (the open one in state open; a plain manual column is not one)", r.Assignments)
	}
	if len(r.Quizzes) != 1 || r.Quizzes[0].ID != qz || r.Quizzes[0].State != "draft" || r.Quizzes[0].ClassTitle != "Photonique L3" {
		t.Errorf("quizzes = %+v", r.Quizzes)
	}
	if len(r.Labs) != 1 || r.Labs[0].ID != lab || r.Labs[0].Kind != "normal" || r.Labs[0].State != "open" {
		t.Errorf("labs = %+v", r.Labs)
	}
	if len(r.Materials) != 1 || r.Materials[0].ID != item || r.Materials[0].Kind != "page" || r.Materials[0].CourseID != crs.id || r.Materials[0].SectionID != crs.section ||
		r.Materials[0].SectionTitle != "Chapitre 1" || r.Materials[0].CourseTitle == nil || *r.Materials[0].CourseTitle != "Cours Photonique" {
		t.Errorf("materials = %+v", r.Materials)
	}
	if len(r.Classes) != 1 || r.Classes[0].ID != class || r.Classes[0].Archived || r.Classes[0].CourseTitle == nil || *r.Classes[0].CourseTitle != "Cours Photonique" {
		t.Errorf("classes = %+v", r.Classes)
	}

	// States are the lists' own: a draft assignment, a quiz by its window.
	f.assignmentIn(t, a, class, "Brouillon photonique", "draft")
	f.quizIn(t, a, class, "Quiz photonique ouvert", -1, 1)
	f.quizIn(t, a, class, "Quiz photonique futur", 1, 2)
	f.quizIn(t, a, class, "Quiz photonique passé", -2, -1)
	r = f.ok(t, "photonique")
	states := map[string]string{}
	for _, h := range slices.Concat(r.Assignments, r.Quizzes) {
		states[h.Title] = h.State
	}
	for title, want := range map[string]string{"Devoir photonique": "open", "Brouillon photonique": "draft", "Quiz photonique": "draft",
		"Quiz photonique ouvert": "open", "Quiz photonique futur": "scheduled", "Quiz photonique passé": "closed"} {
		if states[title] != want {
			t.Errorf("state of %q = %q, want %q (%v)", title, states[title], want, states)
		}
	}

	// A link item is found as such; no match: empty arrays, never null.
	f.item(t, p, crs, "link", "Lien optique externe")
	if l := f.ok(t, "optique").Materials; len(l) != 1 || l[0].Kind != "link" {
		t.Errorf("link = %+v", l)
	}
	// A video is found; a file item (its title may be the file's name) is not.
	f.item(t, p, crs, "video", "Vidéo cohérence")
	f.item(t, p, crs, "file", "cohérence-cours.pdf")
	if l := f.ok(t, "cohérence").Materials; len(l) != 1 || l[0].Kind != "video" {
		t.Errorf("video / file = %+v", l)
	}
	rec := f.get(a, "zzzzzz", f.world.ProfA)
	for _, k := range []string{"students", "assignments", "quizzes", "labs", "materials", "classes"} {
		if !strings.Contains(rec.Body.String(), `"`+k+`":[]`) {
			t.Errorf("%s is not []: %s", k, rec.Body.String())
		}
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
}

func TestStudentColumns(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	_, class := f.base(t)
	m1, _ := f.student(t, a, class, "Karim Alaoui", "k.alaoui@univ.test", "D987654321", "active")
	m2, _ := f.student(t, a, class, "Salma Idrissi", "salma@univ.test", "", "active")
	f.student(t, a, class, "Youssef Tazi", "youssef@univ.test", "E111222333", "active")

	for _, tc := range []struct {
		q    string
		want []uuid.UUID
	}{
		{"alaoui", []uuid.UUID{m1}},   // name, word prefix
		{"d9876", []uuid.UUID{m1}},    // Apogée, lower case
		{"D98765", []uuid.UUID{m1}},   // Apogée
		{"k.alaoui", []uuid.UUID{m1}}, // email
		{"idrissi", []uuid.UUID{m2}},
		{"SALMA@", []uuid.UUID{m2}},
		{"  salma  ", []uuid.UUID{m2}}, // trimmed
		{"Salma Id", []uuid.UUID{m2}},  // two words
	} {
		var got []uuid.UUID
		for _, s := range f.ok(t, tc.q).Students {
			got = append(got, s.ID)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("q %q: students %v, want %v", tc.q, got, tc.want)
		}
	}
	if s := f.ok(t, "salma").Students; len(s) != 1 || s[0].InstitutionalID != nil {
		t.Errorf("no Apogée: %+v", s)
	}
}

func TestRanking(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs := f.course(t, p, "C")
	// Oldest first in creation, but the match order is the tier's, then the newest.
	f.class(t, a, p, crs, "Magnétooptique", 50)           // substring
	f.class(t, a, p, crs, "Introduction à l'optique", 40) // word prefix (older)
	f.class(t, a, p, crs, "Cours d'optique", 10)          // word prefix (newer)
	f.class(t, a, p, crs, "Optique quantique", 60)        // prefix (oldest)
	eq(t, "classes", titles(f.ok(t, "optique").Classes), []string{"Optique quantique", "Cours d'optique", "Introduction à l'optique", "Magnétooptique"})

	// Students: prefix of the name, then of a word (by name), then inside.
	_, class := f.base(t)
	f.student(t, a, class, "Zahra Benali", "z1@univ.test", "", "active")
	f.student(t, a, class, "Ali Benalibou", "z2@univ.test", "", "active")
	f.student(t, a, class, "Benali Omar", "z3@univ.test", "", "active")
	f.student(t, a, class, "Ibn Benaliaa", "z4@univ.test", "", "active")
	f.student(t, a, class, "Zbenali Kamal", "z5@univ.test", "", "active")
	var names []string
	for _, s := range f.ok(t, "benali").Students {
		names = append(names, s.Name)
	}
	eq(t, "students", names, []string{"Benali Omar", "Ali Benalibou", "Ibn Benaliaa", "Zahra Benali", "Zbenali Kamal"})
}

func TestFolding(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs := f.course(t, p, "C")
	f.class(t, a, p, crs, "Éléments d'Électronique", 3)
	f.class(t, a, p, crs, "مُقَدِّمَةٌ في البرمجة", 2)
	f.class(t, a, p, crs, "Cœur de réseau", 1)
	for _, q := range []string{"électro", "ELECTRO", "eLéCtRo", "électro" /* NFD */, "ÉLÉM"} {
		if got := titles(f.ok(t, q).Classes); len(got) != 1 || got[0] != "Éléments d'Électronique" {
			t.Errorf("q %q: %q", q, got)
		}
	}
	for _, q := range []string{"مقدمة", "مُقَدِّمَةٌ", "البرمجة"} {
		if got := titles(f.ok(t, q).Classes); len(got) != 1 || got[0] != "مُقَدِّمَةٌ في البرمجة" {
			t.Errorf("q %q: %q", q, got)
		}
	}
	if got := titles(f.ok(t, "coeur").Classes); len(got) != 1 {
		t.Errorf("ligature: %q", got)
	}
	// Zero-width characters in the query or in a title do not matter.
	f.class(t, a, p, crs, "Ré\u200bseau\u200f sécurisé", 0)
	for _, q := range []string{"reseau", "res\u200beau", "\ufeffsécur"} {
		if got := titles(f.ok(t, q).Classes); len(got) == 0 {
			t.Errorf("q %q finds nothing", q)
		}
	}
	// A query that folds to under 3 characters is too short, as typed.
	for _, q := range []string{"\u064b\u064b\u064b", "ـــــ", "\u200b\u200b\u200b", "ab\u200b", "a\u064bb\u0640"} {
		rec := f.get(a, q, f.world.ProfA)
		if rec.Code != 400 || errCode(rec) != "q_too_short" {
			t.Errorf("q %q: %d %s", q, rec.Code, rec.Body.String())
		}
	}
}

func TestLikeMetacharactersAreLiteral(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs := f.course(t, p, "C")
	for i, title := range []string{"100% sûr", "100x sûr", "a_b_c", "axbxc", `back\slash`, `backXslash`, "plain text"} {
		f.class(t, a, p, crs, title, i)
	}
	for _, tc := range []struct{ q, want string }{
		{"100%", "100% sûr"},
		{"a_b", "a_b_c"},
		{`k\sl`, `back\slash`},
		{"%%%", ""},
		{"___", ""},
		{`\\\`, ""},
	} {
		got := titles(f.ok(t, tc.q).Classes)
		if tc.want == "" && len(got) != 0 || tc.want != "" && !slices.Equal(got, []string{tc.want}) {
			t.Errorf("q %q: %q, want %q", tc.q, got, tc.want)
		}
	}
}

func TestLimitsAndQueryLength(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs := f.course(t, p, "C")
	var newest string
	for i := range 8 {
		f.class(t, a, p, crs, fmt.Sprintf("Groupe %d", i), 100-i)
		newest = fmt.Sprintf("Groupe %d", i)
	}
	got := titles(f.ok(t, "groupe").Classes)
	if len(got) != search.PerKind || got[0] != newest {
		t.Errorf("classes = %q (5 of 8, newest first)", got)
	}
	// 3 code points suffice, even multi-byte ones.
	if rec := f.get(a, "ééé", f.world.ProfA); rec.Code != 200 {
		t.Errorf("3 code points: %d", rec.Code)
	}
	for _, tc := range []struct {
		raw  string
		code int
		err  string
	}{
		{"ab", 400, "q_too_short"},
		{"éé", 400, "q_too_short"},
		{"   ab   ", 400, "q_too_short"},
		{"", 400, "q_too_short"},
		{strings.Repeat("a", 100), 200, ""},
		{strings.Repeat("é", 100), 200, ""},
		{strings.Repeat("a", 101), 400, "q_too_long"},
		{strings.Repeat("é", 101), 400, "q_too_long"},
	} {
		rec := f.get(a, tc.raw, f.world.ProfA)
		if rec.Code != tc.code || errCode(rec) != tc.err {
			t.Errorf("q %q: %d %q, want %d %q", tc.raw, rec.Code, errCode(rec), tc.code, tc.err)
		}
	}
	// Without q at all, a NUL byte, and bytes that are not UTF-8.
	base := "/app/orgs/" + a.String() + "/search"
	for path, want := range map[string]string{base: "q_too_short", base + "?q=ab%00cd": "invalid_q", base + "?q=ab%ffcd": "invalid_q"} {
		rec := authztest.Request(f.h, "GET", path, "", f.world.ProfA)
		if rec.Code != 400 || errCode(rec) != want {
			t.Errorf("%s: %d %q, want 400 %q", path, rec.Code, errCode(rec), want)
		}
	}
}

func TestStudentMembershipAndAccountStatus(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	_, class := f.base(t)
	for _, st := range []string{"active", "pending", "removed", "rejected"} {
		f.student(t, a, class, "Statut "+st, st+"@univ.test", "", st)
	}
	_, gone := f.student(t, a, class, "Statut disabled", "disabled@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, gone)
	_, del := f.student(t, a, class, "Statut deleting", "deleting@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET status = 'pending_deletion' WHERE id = $1`, del)

	var names []string
	for _, s := range f.ok(t, "statut").Students {
		names = append(names, s.Name)
	}
	eq(t, "students", names, []string{"Statut active"})
}

func TestStudentOfTwoClassesOnceArchivedLast(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs := f.course(t, p, "C")
	old := f.class(t, a, p, crs, "Ancienne", 100)
	cur := f.class(t, a, p, crs, "Courante", 1)
	m1, acct := f.student(t, a, old, "Nadia Doublon", "nadia@univ.test", "", "active")
	m2 := f.enroll(t, a, cur, acct, "active")
	f.archive(t, old)

	s := f.ok(t, "doublon").Students
	if len(s) != 1 || s[0].ID != m2 || s[0].ClassID != cur || s[0].ClassArchived {
		t.Errorf("two classes: %+v (the current one, once)", s)
	}
	f.archive(t, cur)
	if s = f.ok(t, "doublon").Students; len(s) != 1 || !s[0].ClassArchived {
		t.Errorf("both archived: %+v", s)
	}
	_ = m1

	// Archived classes and their works stay searchable, flagged.
	f.quiz(t, a, old, "Quiz ancien")
	r := f.ok(t, "ancien")
	if len(r.Quizzes) != 1 || !r.Quizzes[0].ClassArchived {
		t.Errorf("quiz of an archived class: %+v", r.Quizzes)
	}
	if c := f.ok(t, "ancienne").Classes; len(c) != 1 || !c[0].Archived {
		t.Errorf("archived class: %+v", c)
	}
}

func TestAnotherProfessorOfTheSameOrg(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	p2, c2 := f.prof2(t)
	mine, theirs := f.course(t, p, "Mon cours"), f.course(t, p2.ID, "Leur cours")
	mc, tc := f.class(t, a, p, mine, "Optique mienne", 1), f.class(t, a, p2.ID, theirs, "Optique autre", 1)
	f.student(t, a, mc, "Eleve Optique Mien", "mine@univ.test", "", "active")
	f.student(t, a, tc, "Eleve Optique Autre", "theirs@univ.test", "APOGEE2", "active")
	f.assignment(t, a, mc, "Devoir optique mien")
	f.assignment(t, a, tc, "Devoir optique autre")
	f.quiz(t, a, mc, "Quiz optique mien")
	f.quiz(t, a, tc, "Quiz optique autre")
	f.lab(t, a, mc, "TP optique mien")
	f.lab(t, a, tc, "TP optique autre")
	f.item(t, p, mine, "page", "Page optique mienne")
	f.item(t, p2.ID, theirs, "page", "Page optique autre")

	check := func(who string, c *http.Cookie, own string) {
		t.Helper()
		rec := f.get(a, "optique", c)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", who, rec.Code, rec.Body.String())
		}
		r := decode[result](t, rec)
		if r.total() != 6 {
			t.Errorf("%s: %d hits, want 6: %s", who, r.total(), rec.Body.String())
		}
		for _, h := range slices.Concat(r.Students, r.Assignments, r.Quizzes, r.Labs, r.Materials, r.Classes) {
			if !strings.Contains(strings.ToLower(h.Title+h.Name), own) {
				t.Errorf("%s sees %+v", who, h)
			}
		}
	}
	check("professor A", f.world.ProfA, "mien")
	check("professor 2", c2, "utre")
	// Their Apogée is not found by me.
	if s := f.ok(t, "apogee2").Students; len(s) != 0 {
		t.Errorf("another professor's student by Apogée: %+v", s)
	}
}

func TestAnotherOrg(t *testing.T) {
	f := newFixture(t)
	w := f.world
	a, b, p, pb := w.A.Org.ID, w.B.Org.ID, w.A.Professor.ID, w.B.Professor.ID
	crsA, crsB := f.course(t, p, "Cours A"), f.course(t, pb, "Cours B")
	ca, cb := f.class(t, a, p, crsA, "Chimie A", 1), f.class(t, b, pb, crsB, "Chimie B", 1)
	f.student(t, a, ca, "Eleve Chimie A", "a@univ.test", "", "active")
	f.student(t, b, cb, "Eleve Chimie B", "b@univ.test", "", "active")
	f.quiz(t, b, cb, "Quiz chimie B")
	f.item(t, pb, crsB, "page", "Page chimie B")
	// Professor A also teaches in org B: a class there is not found from org A.
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, b, p)
	f.class(t, b, p, crsA, "Chimie de A dans B", 1)

	// Their routes: the other org's id is 404, whoever asks.
	for _, tc := range []struct {
		name string
		org  uuid.UUID
		c    *http.Cookie
	}{{"B's professor on A", a, w.ProfB}, {"A's professor on B", b, w.ProfA}} {
		rec := f.get(tc.org, "chimie", tc.c)
		if rec.Code != 404 || errCode(rec) != "not_found" {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	if rec := authztest.Request(f.h, "GET", "/app/orgs/not-a-uuid/search?q=chimie", "", w.ProfA); rec.Code != 404 {
		t.Errorf("bad org id: %d", rec.Code)
	}
	// Through their own org each sees only their own.
	ra := decode[result](t, f.get(a, "chimie", w.ProfA))
	if got := titles(ra.Classes); !slices.Equal(got, []string{"Chimie A"}) || len(ra.Students) != 1 || ra.Students[0].Name != "Eleve Chimie A" || len(ra.Quizzes)+len(ra.Materials) != 0 {
		t.Errorf("A sees %+v", ra)
	}
	rb := decode[result](t, f.get(b, "chimie", w.ProfB))
	if got := titles(rb.Classes); !slices.Equal(got, []string{"Chimie B"}) || len(rb.Students) != 1 || rb.Students[0].Name != "Eleve Chimie B" || len(rb.Quizzes) != 1 || len(rb.Materials) != 1 {
		t.Errorf("B sees %+v", rb)
	}
	// The scope is the transaction's own: with the same account in both orgs
	// and a session on org B, the org A path stays 404.
	var sessB *http.Cookie
	{
		sess, _, err := f.authn.StartSession(context.Background(), w.A.Professor, auth.Client{})
		if err != nil {
			t.Fatal(err)
		}
		sessB = &http.Cookie{Name: auth.CookieName, Value: sess.Token}
		f.exec(t, `UPDATE sessions SET active_org_id = $2 WHERE token_hash = sha256($1::bytea)`, sess.Token, b)
	}
	if rec := f.get(a, "chimie", sessB); rec.Code != 404 {
		t.Errorf("session on B reads A: %d", rec.Code)
	}
	if r := decode[result](t, f.get(b, "chimie", sessB)); len(r.Classes) != 1 || r.Classes[0].Title != "Chimie de A dans B" || len(r.Students) != 0 {
		t.Errorf("A's professor in B: %+v", r)
	}
}

func TestCallers(t *testing.T) {
	f := newFixture(t)
	w := f.world
	a := w.A.Org.ID
	_, class := f.base(t)
	f.student(t, a, class, "Amina Photon", "amina@univ.test", "", "active")
	path := "/app/orgs/" + a.String() + "/search?q=photon"
	for _, tc := range []struct {
		name string
		c    *http.Cookie
		want int
	}{{"anonymous", nil, 401}, {"student of the org", w.StudentAC, 403}, {"platform admin", w.AdminC, 403}, {"professor", w.ProfA, 200}, {"impersonating the professor", w.ImpersonatingA, 200}} {
		if rec := authztest.Request(f.h, "GET", path, "", tc.c); rec.Code != tc.want {
			t.Errorf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	imp := decode[result](t, authztest.Request(f.h, "GET", path, "", w.ImpersonatingA))
	if len(imp.Students) != 1 || len(imp.Classes) != 1 {
		t.Errorf("impersonated read: %+v", imp)
	}
	// A POST is not a route.
	if rec := authztest.Request(f.h, "POST", path, "{}", w.ProfA); rec.Code != 405 && rec.Code != 404 {
		t.Errorf("POST: %d", rec.Code)
	}
}

func TestSharedCoursesAreNotMine(t *testing.T) {
	f := newFixture(t)
	p := f.world.A.Professor.ID
	p2, c2 := f.prof2(t)
	shared := f.course(t, p2.ID, "Cours partagé")
	f.item(t, p2.ID, shared, "page", "Page partagée avec moi")
	mine := f.course(t, p, "Mon cours")
	f.item(t, p, mine, "page", "Page partagée par moi")
	f.exec(t, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, 'edit', $2)`, shared.id, p2.ID, p)
	f.exec(t, `INSERT INTO course_collaborators (course_id, owner_id, professor_id, role, created_by) VALUES ($1, $2, $3, 'read', $2)`, mine.id, p, p2.ID)

	// Both can read the other's items through RLS (the collaborator policy),
	// proved here with the same scope the search runs in; the search still
	// answers only their own.
	for _, tc := range []struct{ who, owner uuid.UUID }{{p, p2.ID}, {p2.ID, p}} {
		var n int
		err := db.InTx(context.Background(), f.api, db.Scope{OrgID: f.world.A.Org.ID, AccountID: tc.who, Role: db.RoleProfessor, ReadOnly: true}, func(tx pgx.Tx) error {
			return tx.QueryRow(context.Background(), `SELECT count(*) FROM course_items WHERE owner_id = $1`, tc.owner).Scan(&n)
		})
		if err != nil || n != 1 {
			t.Fatalf("collaborator %s reads %d of the owner's items through RLS (%v), want 1", tc.who, n, err)
		}
	}
	got := titles(f.ok(t, "partagée").Materials)
	eq(t, "mine", got, []string{"Page partagée par moi"})
	r := decode[result](t, f.get(f.world.A.Org.ID, "partagée", c2))
	eq(t, "theirs", titles(r.Materials), []string{"Page partagée avec moi"})
}

func TestNoPrivateContent(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	_, class := f.base(t)
	member, _ := f.student(t, a, class, "Amina Photon", "amina@univ.test", "", "active")
	f.exec(t, `UPDATE class_members SET professor_note = 'SECRETNOTE photon' WHERE id = $1`, member)
	f.exec(t, `INSERT INTO member_notes (member_id, org_id, class_id, body, updated_by) VALUES ($1, $2, $3, 'PRIVATEBODY photon', $4)`, member, a, class, f.world.A.Professor.ID)
	rec := f.get(a, "photon", f.world.ProfA)
	body := rec.Body.String()
	if strings.Contains(body, "SECRETNOTE") || strings.Contains(body, "PRIVATEBODY") {
		t.Errorf("a note is searched or returned: %s", body)
	}
	if r := decode[result](t, rec); len(r.Students) != 1 {
		t.Errorf("student: %+v", r.Students)
	}
	if r := f.ok(t, "secretnote"); r.total() != 0 {
		t.Errorf("notes are searched: %+v", r)
	}
	var raw map[string][]map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &raw)
	allowed := map[string]bool{"id": true, "name": true, "alt_name": true, "email": true, "institutional_id": true, "class_id": true, "class_title": true, "class_archived": true, "title": true, "state": true, "kind": true, "archived": true, "course_title": true, "course_id": true, "section_id": true, "section_title": true}
	for kind, hs := range raw {
		for _, h := range hs {
			for k := range h {
				if !allowed[k] {
					t.Errorf("%s hit has the field %q", kind, k)
				}
			}
		}
	}
}

// Large data: the statements and the time do not grow with the data.
func TestLargeClass(t *testing.T) {
	f := newFixture(t)
	a, p := f.world.A.Org.ID, f.world.A.Professor.ID
	crs, class := f.base(t)
	f.student(t, a, class, "Amina Photon", "amina@univ.test", "", "active")
	statements := func() int64 {
		before := f.counter.Count()
		if rec := f.get(a, "nom", f.world.ProfA); rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		return f.counter.Count() - before
	}
	small := statements()

	for _, sql := range []string{
		`INSERT INTO accounts (id, kind, org_id, email, display_name) SELECT gen_random_uuid(), 'student', $1, 'e' || g || '@univ.test', 'Nom Prénom ' || g FROM generate_series(1, 300) g WHERE $2::uuid IS NOT NULL`,
		`INSERT INTO class_members (id, org_id, class_id, account_id, status) SELECT gen_random_uuid(), $1, $2, id, 'active' FROM accounts WHERE org_id = $1 AND display_name LIKE 'Nom Prénom %'`,
		`INSERT INTO student_profiles (account_id, org_id, institutional_id) SELECT id, $1, 'A' || lpad((row_number() OVER ())::text, 9, '0') FROM accounts WHERE org_id = $1 AND display_name LIKE 'Nom Prénom %' AND $2::uuid IS NOT NULL`,
		`INSERT INTO classes (id, org_id, course_id, semester_id, owner_id, title, join_code)
		   SELECT gen_random_uuid(), $1, $3, (SELECT semester_id FROM classes WHERE id = $2), $4, 'Nom de classe ' || g, 'ZZZZZZ' || substr('ABCDEFGHJK', g / 10 + 1, 1) || substr('ABCDEFGHJK', g % 10 + 1, 1) FROM generate_series(1, 40) g`,
	} {
		args := []any{a, class}
		if strings.Contains(sql, "$3") {
			args = append(args, crs.id, p)
		}
		f.exec(t, sql, args...)
	}
	f.exec(t, `INSERT INTO assessments (id, org_id, class_id, kind, title) SELECT gen_random_uuid(), $1, $2, 'quiz', 'Quiz nom ' || g FROM generate_series(1, 200) g`, a, class)
	f.exec(t, `ANALYZE`)

	large := statements()
	if large != small {
		t.Errorf("statements: %d on little data, %d on a 300-member class", small, large)
	}
	var times []time.Duration
	for range 7 {
		start := time.Now()
		rec := f.get(a, "nom", f.world.ProfA)
		times = append(times, time.Since(start))
		if r := decode[result](t, rec); rec.Code != 200 || len(r.Students) != search.PerKind || len(r.Quizzes) != search.PerKind || len(r.Classes) != search.PerKind {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
	}
	slices.Sort(times)
	t.Logf("GET search, 301 students, 200 quizzes, 41 classes: median %v, min %v, max %v", times[len(times)/2], times[0], times[len(times)-1])
	if times[len(times)/2] > time.Second {
		t.Errorf("median %v over 1 s", times[len(times)/2])
	}
}

// TestBothNameVersions (N-T03s, docs/plans/NAMES.md decisions 8 and 9): an
// Arabic query in the French interface finds the Arabic name, and the reverse;
// hamza and ة/ه variants match each other; the better rank of the two
// versions orders the hits; alt_name is the version not shown.
func TestBothNameVersions(t *testing.T) {
	f := newFixture(t)
	a := f.world.A.Org.ID
	_, class := f.base(t)
	m1, a1 := f.student(t, a, class, "Ahmed Bennani", "ahmed@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = 'أحمد بناني' WHERE id = $1`, a1)
	m2, a2 := f.student(t, a, class, "Fatima Zahra", "fz@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = 'فاطمة الزهراء' WHERE id = $1`, a2)
	m3, _ := f.student(t, a, class, "Latin Only", "lo@univ.test", "", "active")

	type alt struct {
		ID      uuid.UUID `json:"id"`
		Name    string    `json:"name"`
		AltName *string   `json:"alt_name"`
	}
	search := func(q, lang string) []alt {
		t.Helper()
		path := "/app/orgs/" + a.String() + "/search?q=" + url.QueryEscape(q)
		if lang != "" {
			path += "&lang=" + lang
		}
		rec := authztest.Request(f.h, "GET", path, "", f.world.ProfA)
		if rec.Code != http.StatusOK {
			t.Fatalf("q %q: %d %s", q, rec.Code, rec.Body.String())
		}
		return decode[struct {
			Students []alt `json:"students"`
		}](t, rec).Students
	}
	for _, tc := range []struct {
		q, lang string
		want    uuid.UUID
		name    string
		alt     *string
	}{
		{"أحمد", "fr", m1, "Ahmed Bennani", ptr("أحمد بناني")}, // Arabic query, French interface
		{"احمد", "fr", m1, "Ahmed Bennani", ptr("أحمد بناني")}, // hamza variant
		{"إحمد", "fr", m1, "Ahmed Bennani", ptr("أحمد بناني")},
		{"فاطمه", "fr", m2, "Fatima Zahra", ptr("فاطمة الزهراء")}, // ه for ة
		{"الزهراء", "fr", m2, "Fatima Zahra", ptr("فاطمة الزهراء")},
		{"bennani", "ar", m1, "أحمد بناني", ptr("Ahmed Bennani")}, // Latin query, Arabic interface
		{"latin only", "ar", m3, "Latin Only", nil},
	} {
		got := search(tc.q, tc.lang)
		if len(got) != 1 || got[0].ID != tc.want || got[0].Name != tc.name {
			t.Errorf("q %q (%s): %+v, want %v %q", tc.q, tc.lang, got, tc.want, tc.name)
			continue
		}
		if (got[0].AltName == nil) != (tc.alt == nil) || (tc.alt != nil && *got[0].AltName != *tc.alt) {
			t.Errorf("q %q (%s): alt_name %v, want %v", tc.q, tc.lang, got[0].AltName, tc.alt)
		}
	}
	// The better rank of the two versions: a prefix of the Arabic name ranks
	// before a word prefix of another's Latin name.
	_, a4 := f.student(t, a, class, "Omar Fatimi", "of@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = 'عمر فاطمي' WHERE id = $1`, a4)
	m5, a5 := f.student(t, a, class, "Zineb Kadiri", "zk@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = 'فاطمي زينب' WHERE id = $1`, a5)
	if got := search("فاطمي", "fr"); len(got) != 2 || got[0].ID != m5 {
		t.Errorf("rank by the better version: %+v", got)
	}
	// One person with a rank on both versions: a word prefix of the Latin
	// name (1) and a prefix of the Arabic name (0). The least (0) puts Zaid
	// before Omar (a word prefix only, 1), though Omar sorts first by name.
	m6, a6 := f.student(t, a, class, "Zaid 7770", "zd@univ.test", "", "active")
	f.exec(t, `UPDATE accounts SET display_name_ar = '7771 زيد' WHERE id = $1`, a6)
	m7, _ := f.student(t, a, class, "Omar 7772", "om@univ.test", "", "active")
	if got := search("777", "fr"); len(got) != 2 || got[0].ID != m6 || got[1].ID != m7 {
		t.Errorf("least of both ranks: %+v", got)
	}
}

func ptr(s string) *string { return &s }
