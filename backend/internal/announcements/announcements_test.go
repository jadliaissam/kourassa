package announcements_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/announcements"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/mailer"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

const zone = "Africa/Casablanca"

type fixture struct {
	h     http.Handler
	api   *pgxpool.Pool
	owner *pgxpool.Pool
	w     *authztest.World
	svc   *announcements.Service
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	svc := announcements.New(api)
	reg := authz.NewRegistry(mux, authn)
	svc.Routes(reg)
	// The class's groups (a group with announcements is not deleted).
	classes.New(api).Routes(reg)
	if _, err := owner.Exec(context.Background(), `UPDATE orgs SET timezone = $1`, zone); err != nil {
		t.Fatal(err)
	}
	return fixture{h: mux, api: api, owner: owner, w: authztest.NewWorld(t, authn, owner), svc: svc}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

// class makes a class of org A's professor titled "L3".
func (f fixture) class(t *testing.T, code string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	var semID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT id FROM semesters WHERE org_id = $1 LIMIT 1`, org).Scan(&semID); err != nil {
		start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
		y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: org, Label: "Y", StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
		if err != nil {
			t.Fatal(err)
		}
		sem, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: org, YearID: y.ID, Label: "S1", StartsOn: start, EndsOn: start.AddDate(0, 4, 0)})
		if err != nil {
			t.Fatal(err)
		}
		semID = sem.ID
	}
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: prof, Title: "BD", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	cl, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: org, CourseID: course.ID, SemesterID: semID, OwnerID: prof,
		Title: "L3", JoinCode: code, DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return cl.ID
}

// session signs account in (org A) and returns its cookie.
func (f fixture) session(t *testing.T, account uuid.UUID) *http.Cookie {
	t.Helper()
	token := "announcement-session-" + uuid.NewString()
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`,
		account, token, f.w.A.Org.ID)
	return &http.Cookie{Name: auth.CookieName, Value: token}
}

// colleague signs in another professor of org A and returns their cookie.
func (f fixture) colleague(t *testing.T) *http.Cookie {
	t.Helper()
	id := uuid.New()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, id, id.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.w.A.Org.ID, id)
	return f.session(t, id)
}

// group puts members in a new TD group of class named name.
func (f fixture) group(t *testing.T, class uuid.UUID, name string, members ...uuid.UUID) uuid.UUID {
	t.Helper()
	g := db.NewID()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $2, $3, 'td', $4)`, g, f.w.A.Org.ID, class, name)
	for _, m := range members {
		f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, m, g, class, f.w.A.Org.ID)
	}
	return g
}

func wall(t *testing.T, d time.Duration) string {
	t.Helper()
	return wallIn(t, zone, d)
}

func wallIn(t *testing.T, name string, d time.Duration) string {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return time.Now().Add(d).In(loc).Format("2006-01-02T15:04")
}

func one(t *testing.T, rec *httptest.ResponseRecorder) announcements.View {
	t.Helper()
	var v struct{ Announcement announcements.View }
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %d %s: %v", rec.Code, rec.Body, err)
	}
	return v.Announcement
}

type page[T any] struct {
	Announcements []T
	Next          string
}

func list[T any](t *testing.T, rec *httptest.ResponseRecorder) page[T] {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var p page[T]
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func ids[T any](items []T, id func(T) uuid.UUID) []uuid.UUID {
	out := make([]uuid.UUID, len(items))
	for i, x := range items {
		out[i] = id(x)
	}
	return out
}

func (f fixture) audits(t *testing.T, action string, target uuid.UUID) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM audit_log WHERE action = $1 AND target_id = $2 AND org_id IS NOT NULL`, action, target)
}

func (f fixture) classEvents(t *testing.T, class uuid.UUID, typ string) int {
	t.Helper()
	return f.count(t, `SELECT count(*) FROM events WHERE topic = $1 AND type = $2`, "class:"+class.String(), typ)
}

// students is a class with two TD groups: amal (TD1) and badr (TD2) are
// active, with sessions; a pending member, a removed one and a disabled
// account are not told anything.
type students struct {
	class, td1, td2           uuid.UUID
	amal, badr                uuid.UUID
	amalC, badrC              *http.Cookie
	pending, removed, disable uuid.UUID
}

func (f fixture) students(t *testing.T, code string) students {
	t.Helper()
	org := f.w.A.Org.ID
	var s students
	s.class = f.class(t, code)
	var am, bm uuid.UUID
	s.amal, am = nt.Student(t, f.owner, org, s.class, "active", "active")
	s.badr, bm = nt.Student(t, f.owner, org, s.class, "active", "active")
	s.pending, _ = nt.Student(t, f.owner, org, s.class, "pending", "active")
	var rm uuid.UUID
	s.removed, rm = nt.Student(t, f.owner, org, s.class, "removed", "active")
	s.disable, _ = nt.Student(t, f.owner, org, s.class, "active", "disabled")
	s.td1 = f.group(t, s.class, "TD1", am, rm)
	s.td2 = f.group(t, s.class, "TD2", bm)
	s.amalC, s.badrC = f.session(t, s.amal), f.session(t, s.badr)
	return s
}

// TestAnnouncementPublication (M7-T02a): published at once, the class's
// active students are told once (bell, event), never the professor, a
// pending or removed member or a disabled account; a group's announcement
// reaches only that group's active students; students read theirs, newest
// first; an edit is marked and tells no one again; a delete hides it.
func TestAnnouncementPublication(t *testing.T) {
	f := newFixture(t)
	w := f.w
	s := f.students(t, "ANNPUBLA")
	base := "/app/classes/" + s.class.String() + "/announcements"
	mine := "/app/me/classes/" + s.class.String() + "/announcements"
	kind := notify.AnnouncementPublished

	rec := f.do("POST", base, `{"title":"Examen","body_md":"Le **lundi**."}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	all := one(t, rec)
	if all.State != announcements.Published || all.PublishedAt == nil || all.Group != nil || all.EditedAt != nil || all.BodyMD != "Le **lundi**." {
		t.Errorf("created: %+v", all)
	}
	for _, acc := range []uuid.UUID{s.amal, s.badr} {
		if n, e := len(nt.Payloads(t, f.owner, acc, kind)), nt.Told(t, f.owner, acc, kind); n != 1 || e != 1 {
			t.Errorf("student %s: %d notifications, %d events", acc, n, e)
		}
	}
	p := nt.Payloads(t, f.owner, s.amal, kind)[0]
	nt.Keys(t, p, "class", "class_title", "announcement", "announcement_title")
	if p["announcement"] != all.ID.String() || p["announcement_title"] != "Examen" || p["class"] != s.class.String() || p["class_title"] != "L3" {
		t.Errorf("payload: %v", p)
	}
	for _, acc := range []uuid.UUID{s.pending, s.removed, s.disable, w.A.Professor.ID} {
		if n := len(nt.Payloads(t, f.owner, acc, kind)); n != 0 {
			t.Errorf("not told %s: %d", acc, n)
		}
	}
	if n := f.classEvents(t, s.class, announcements.EventPublished); n != 1 {
		t.Errorf("class events: %d", n)
	}
	if n := f.audits(t, "announcement.created", all.ID); n != 1 {
		t.Errorf("audit created: %d", n)
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'announcement.created' AND target_id = $1`, all.ID).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(meta, "lundi") || strings.Contains(meta, "Examen") {
		t.Errorf("the audit holds the text: %s", meta)
	}

	// A group's announcement: TD1's active students only (the removed
	// member of TD1 is not told).
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"TD1 déplacé","body_md":"Salle 4","group_id":%q}`, s.td1), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create TD1: %d %s", rec.Code, rec.Body)
	}
	td := one(t, rec)
	if td.Group == nil || td.Group.ID != s.td1 || td.Group.Kind != "td" {
		t.Errorf("group: %+v", td.Group)
	}
	if n := len(nt.Payloads(t, f.owner, s.amal, kind)); n != 2 {
		t.Errorf("amal (TD1): %d", n)
	}
	for _, acc := range []uuid.UUID{s.badr, s.removed, s.pending, s.disable, w.A.Professor.ID} {
		if n := len(nt.Payloads(t, f.owner, acc, kind)); n > 1 || (n == 1 && acc != s.badr) {
			t.Errorf("out of TD1 %s: %d", acc, n)
		}
	}
	if n := nt.Count(t, f.owner, kind); n != 3 {
		t.Errorf("notifications in all: %d, want 2 + 1", n)
	}

	// The students' lists: newest first; TD2 does not see TD1's.
	byID := func(m announcements.Mine) uuid.UUID { return m.ID }
	if got := ids(list[announcements.Mine](t, f.do("GET", mine, "", s.amalC)).Announcements, byID); len(got) != 2 || got[0] != td.ID || got[1] != all.ID {
		t.Errorf("amal reads %v", got)
	}
	if got := ids(list[announcements.Mine](t, f.do("GET", mine, "", s.badrC)).Announcements, byID); len(got) != 1 || got[0] != all.ID {
		t.Errorf("badr reads %v", got)
	}

	// An edit after publication: marked edited, no new notification, the
	// tabs told; the group and the date stay.
	edit := fmt.Sprintf(`{"title":"Examen (salle 2)","body_md":"Le **mardi**.","group_id":null,"publish_at":""}`)
	rec = f.do("PUT", base+"/"+all.ID.String(), edit, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}
	if e := one(t, rec); e.EditedAt == nil || e.Title != "Examen (salle 2)" || !e.PublishAt.Equal(all.PublishAt) || !e.PublishedAt.Equal(*all.PublishedAt) {
		t.Errorf("edited: %+v", e)
	}
	if n := nt.Count(t, f.owner, kind); n != 3 {
		t.Errorf("an edit notified: %d", n)
	}
	if n := nt.Told(t, f.owner, s.badr, kind); n != 1 {
		t.Errorf("an edit told badr: %d", n)
	}
	if n := f.classEvents(t, s.class, announcements.EventUpdated); n != 1 {
		t.Errorf("updated events: %d", n)
	}
	if n := f.audits(t, "announcement.updated", all.ID); n != 1 {
		t.Errorf("audit updated: %d", n)
	}
	got := list[announcements.Mine](t, f.do("GET", mine, "", s.badrC)).Announcements
	if len(got) != 1 || got[0].EditedAt == nil || got[0].BodyMD != "Le **mardi**." {
		t.Errorf("badr reads the edit: %+v", got)
	}
	// The same again: nothing written.
	if rec := f.do("PUT", base+"/"+all.ID.String(), edit, w.ProfA); rec.Code != http.StatusOK || f.audits(t, "announcement.updated", all.ID) != 1 {
		t.Errorf("unchanged edit: %d, audits %d", rec.Code, f.audits(t, "announcement.updated", all.ID))
	}
	// A published one keeps its group and date.
	for _, b := range []string{
		fmt.Sprintf(`{"title":"x","body_md":"","group_id":%q,"publish_at":""}`, s.td2),
		fmt.Sprintf(`{"title":"x","body_md":"","group_id":null,"publish_at":%q}`, wall(t, 2*time.Hour)),
	} {
		if rec := f.do("PUT", base+"/"+all.ID.String(), b, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "announcement_published" {
			t.Errorf("published, %s: %d %s", b, rec.Code, rec.Body)
		}
	}

	// A delete: gone from the students and the professor's list; no
	// notification; the tabs told; audited.
	if rec := f.do("DELETE", base+"/"+td.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", base+"/"+td.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("deleted again: %d", rec.Code)
	}
	if rec := f.do("PUT", base+"/"+td.ID.String(), edit, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("a deleted one edited: %d", rec.Code)
	}
	if got := ids(list[announcements.Mine](t, f.do("GET", mine, "", s.amalC)).Announcements, byID); len(got) != 1 || got[0] != all.ID {
		t.Errorf("amal after the delete: %v", got)
	}
	byView := func(v announcements.View) uuid.UUID { return v.ID }
	if got := ids(list[announcements.View](t, f.do("GET", base, "", w.ProfA)).Announcements, byView); len(got) != 1 || got[0] != all.ID {
		t.Errorf("the professor after the delete: %v", got)
	}
	if n := nt.Count(t, f.owner, kind); n != 3 {
		t.Errorf("a delete notified: %d", n)
	}
	if n := f.classEvents(t, s.class, announcements.EventDeleted); n != 1 {
		t.Errorf("deleted events: %d", n)
	}
	if n := f.audits(t, "announcement.deleted", td.ID); n != 1 {
		t.Errorf("audit deleted: %d", n)
	}
}

// TestAnnouncementScheduled (M7-T02a): a scheduled announcement is
// invisible and tells nothing before its time; the sweeper publishes it
// once (run again: nothing); a deleted one is never published; a past date
// is refused; a scheduled one set to "now" is published at once.
func TestAnnouncementScheduled(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	s := f.students(t, "ANNSCHED")
	base := "/app/classes/" + s.class.String() + "/announcements"
	mine := "/app/me/classes/" + s.class.String() + "/announcements"
	kind := notify.AnnouncementPublished
	sweep := func() {
		t.Helper()
		if err := f.svc.PublishDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	reads := func(c *http.Cookie) int {
		t.Helper()
		return len(list[announcements.Mine](t, f.do("GET", mine, "", c)).Announcements)
	}

	at := wall(t, 2*time.Hour)
	rec := f.do("POST", base, fmt.Sprintf(`{"title":"Rappel","body_md":"","group_id":%q,"publish_at":%q}`, s.td2, at), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	later := one(t, rec)
	if later.State != announcements.Scheduled || later.PublishedAt != nil {
		t.Errorf("scheduled: %+v", later)
	}
	sweep()
	if n := nt.Count(t, f.owner, kind); n != 0 || reads(s.badrC) != 0 {
		t.Errorf("before its time: %d notifications, badr reads %d", n, reads(s.badrC))
	}
	if n := f.classEvents(t, s.class, announcements.EventPublished); n != 0 {
		t.Errorf("before its time, class events: %d", n)
	}
	// Edited while scheduled: not marked edited, still scheduled.
	rec = f.do("PUT", base+"/"+later.ID.String(), fmt.Sprintf(`{"title":"Rappel TD2","body_md":"Demain","group_id":%q,"publish_at":%q}`, s.td2, at), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("edit scheduled: %d %s", rec.Code, rec.Body)
	}
	if e := one(t, rec); e.EditedAt != nil || e.State != announcements.Scheduled || e.Title != "Rappel TD2" {
		t.Errorf("edited while scheduled: %+v", e)
	}
	// Its time comes: the sweeper publishes it once, to TD2 only.
	f.exec(t, `UPDATE announcements SET publish_at = now() - interval '1 minute' WHERE id = $1`, later.ID)
	if n := nt.Count(t, f.owner, kind); n != 0 || reads(s.badrC) != 0 {
		t.Errorf("due, before the sweeper: %d notifications, badr reads %d", n, reads(s.badrC))
	}
	sweep()
	sweep()
	if n, e := len(nt.Payloads(t, f.owner, s.badr, kind)), nt.Told(t, f.owner, s.badr, kind); n != 1 || e != 1 {
		t.Errorf("badr: %d notifications, %d events", n, e)
	}
	if n := nt.Count(t, f.owner, kind); n != 1 {
		t.Errorf("notifications: %d (TD2's badr only)", n)
	}
	if n := f.classEvents(t, s.class, announcements.EventPublished); n != 1 {
		t.Errorf("class events: %d", n)
	}
	if reads(s.badrC) != 1 || reads(s.amalC) != 0 {
		t.Errorf("after the sweeper: badr %d, amal %d", reads(s.badrC), reads(s.amalC))
	}
	var title string
	if err := f.owner.QueryRow(ctx, `SELECT payload->>'announcement_title' FROM notifications WHERE kind = $1`, kind).Scan(&title); err != nil || title != "Rappel TD2" {
		t.Errorf("the sweeper's payload: %q %v", title, err)
	}

	// Scheduled, then deleted: never published.
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"Annulé","body_md":"","publish_at":%q}`, wall(t, time.Hour)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	gone := one(t, rec)
	if rec := f.do("DELETE", base+"/"+gone.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	f.exec(t, `UPDATE announcements SET publish_at = now() - interval '1 minute' WHERE id = $1`, gone.ID)
	sweep()
	if n := nt.Count(t, f.owner, kind); n != 1 {
		t.Errorf("a deleted one published: %d", n)
	}
	if n := f.classEvents(t, s.class, announcements.EventDeleted); n != 0 {
		t.Errorf("a scheduled one's delete told the class: %d", n)
	}

	// A date in the past is refused; a bad one too.
	for b, code := range map[string]string{
		fmt.Sprintf(`{"title":"x","body_md":"","publish_at":%q}`, wall(t, -2*time.Hour)): "publish_at_past",
		`{"title":"x","body_md":"","publish_at":"demain"}`:                               "invalid_publish_at",
	} {
		if rec := f.do("POST", base, b, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s", b, rec.Code, rec.Body)
		}
	}

	// Scheduled, then set to now: published at once.
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"Bientôt","body_md":"","publish_at":%q}`, wall(t, 3*time.Hour)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	soon := one(t, rec)
	rec = f.do("PUT", base+"/"+soon.ID.String(), `{"title":"Bientôt","body_md":"","publish_at":""}`, w.ProfA)
	if rec.Code != http.StatusOK || one(t, rec).State != announcements.Published {
		t.Fatalf("now: %d %s", rec.Code, rec.Body)
	}
	if n := nt.Count(t, f.owner, kind); n != 3 {
		t.Errorf("published now to amal and badr: %d, want 1 + 2", n)
	}
	// An archived class's due announcement waits until it is unarchived.
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"Archivé","body_md":"","publish_at":%q}`, wall(t, time.Hour)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	arch := one(t, rec)
	f.exec(t, `UPDATE announcements SET publish_at = now() - interval '1 minute' WHERE id = $1`, arch.ID)
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, s.class)
	sweep()
	if n := nt.Count(t, f.owner, kind); n != 3 {
		t.Errorf("published in an archived class: %d", n)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, s.class)
	sweep()
	if n := nt.Count(t, f.owner, kind); n != 5 {
		t.Errorf("unarchived: %d, want 3 + 2", n)
	}
}

// TestAnnouncementAccess (M7-T02a): another org's professor and a colleague
// get 404; a student 403 on the professor's routes; a student who is not
// an active member of the class 404; impersonation reads and never writes;
// an archived class reads and refuses writes; a group of another class is
// refused; the lists page by keyset.
func TestAnnouncementAccess(t *testing.T) {
	f := newFixture(t)
	w := f.w
	s := f.students(t, "ANNACCES")
	base := "/app/classes/" + s.class.String() + "/announcements"
	mine := "/app/me/classes/" + s.class.String() + "/announcements"
	rec := f.do("POST", base, `{"title":"Bienvenue","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	a := base + "/" + one(t, rec).ID.String()
	body := `{"title":"x","body_md":""}`
	colleague := f.colleague(t)
	for name, c := range map[string]*http.Cookie{"another org's professor": w.ProfB, "a colleague": colleague} {
		for _, r := range [][3]string{{"GET", base, ""}, {"POST", base, body}, {"PUT", a, body}, {"DELETE", a, ""}} {
			if rec := f.do(r[0], r[1], r[2], c); rec.Code != http.StatusNotFound {
				t.Errorf("%s %s %s: %d %s", name, r[0], r[1], rec.Code, rec.Body)
			}
		}
	}
	for _, r := range [][3]string{{"GET", base, ""}, {"POST", base, body}, {"PUT", a, body}, {"DELETE", a, ""}} {
		if rec := f.do(r[0], r[1], r[2], s.amalC); rec.Code != http.StatusForbidden {
			t.Errorf("a student %s %s: %d", r[0], r[1], rec.Code)
		}
	}
	// A student of org A who is not in the class, a pending member, a
	// removed one: 404.
	for name, c := range map[string]*http.Cookie{"not a member": w.StudentAC, "pending": f.session(t, s.pending), "removed": f.session(t, s.removed)} {
		if rec := f.do("GET", mine, "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s reads: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.do("GET", "/app/me/classes/"+f.class(t, "ANNXTHER").String()+"/announcements", "", s.amalC); rec.Code != http.StatusNotFound {
		t.Errorf("another class: %d", rec.Code)
	}
	if rec := f.do("GET", mine, "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("the professor on the student's route: %d", rec.Code)
	}
	// The announcement under another class of the same professor: 404.
	other := f.class(t, "ANNXTHR2")
	otherBase := "/app/classes/" + other.String() + "/announcements"
	if rec := f.do("PUT", otherBase+"/"+strings.TrimPrefix(a, base+"/"), body, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("under another class: %d", rec.Code)
	}
	// A group of another class.
	foreign := f.group(t, other, "TD1")
	if rec := f.do("POST", base, fmt.Sprintf(`{"title":"x","body_md":"","group_id":%q}`, foreign), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_group" {
		t.Errorf("another class's group: %d %s", rec.Code, rec.Body)
	}
	for b, code := range map[string]string{
		`{"title":"","body_md":""}`:                                                 "invalid_title",
		fmt.Sprintf(`{"title":%q,"body_md":""}`, strings.Repeat("é", 201)):          "invalid_title",
		fmt.Sprintf(`{"title":"x","body_md":%q}`, strings.Repeat("a", 20001)):       "invalid_body",
		fmt.Sprintf(`{"title":"x","body_md":"","group_id":%q}`, uuid.NewString()):   "invalid_group",
		fmt.Sprintf(`{"title":"%s","body_md":""}`, strings.Repeat("a", 3)+`\u0007`): "invalid_title",
	} {
		if rec := f.do("POST", base, b, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%.60s: %d %s", b, rec.Code, rec.Body)
		}
	}
	// Impersonation reads, never writes.
	if rec := f.do("GET", base, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation reads: %d", rec.Code)
	}
	for _, r := range [][3]string{{"POST", base, body}, {"PUT", a, body}, {"DELETE", a, ""}} {
		if rec := f.do(r[0], r[1], r[2], w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
			t.Errorf("impersonation %s: %d %s", r[0], rec.Code, rec.Body)
		}
	}
	// Paging: 3 more, read by 2.
	for i := range 3 {
		if rec := f.do("POST", base, fmt.Sprintf(`{"title":"N%d","body_md":""}`, i), w.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("create %d: %d", i, rec.Code)
		}
	}
	p1 := list[announcements.View](t, f.do("GET", base+"?limit=2", "", w.ProfA))
	p2 := list[announcements.View](t, f.do("GET", base+"?limit=2&before="+p1.Next, "", w.ProfA))
	if len(p1.Announcements) != 2 || p1.Next == "" || len(p2.Announcements) != 2 || p2.Next != "" ||
		p1.Announcements[0].Title != "N2" || p2.Announcements[1].Title != "Bienvenue" {
		t.Errorf("professor pages: %+v / %+v", p1, p2)
	}
	m1 := list[announcements.Mine](t, f.do("GET", mine+"?limit=3", "", s.badrC))
	m2 := list[announcements.Mine](t, f.do("GET", mine+"?limit=3&before="+m1.Next, "", s.badrC))
	if len(m1.Announcements) != 3 || len(m2.Announcements) != 1 || m2.Next != "" || m2.Announcements[0].Title != "Bienvenue" {
		t.Errorf("student pages: %+v / %+v", m1, m2)
	}
	for _, q := range []string{"?limit=0", "?limit=51", "?limit=x"} {
		if rec := f.do("GET", base+q, "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "bad_limit" {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	if rec := f.do("GET", mine+"?before=nope", "", s.badrC); rec.Code != http.StatusBadRequest || errCode(rec) != "bad_cursor" {
		t.Errorf("bad cursor: %d", rec.Code)
	}
	// An archived class: reads, refuses writes.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, s.class)
	if rec := f.do("GET", base, "", w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("archived reads: %d", rec.Code)
	}
	if rec := f.do("GET", mine, "", s.badrC); rec.Code != http.StatusOK {
		t.Errorf("archived, the student reads: %d", rec.Code)
	}
	for _, r := range [][3]string{{"POST", base, body}, {"PUT", a, body}, {"DELETE", a, ""}} {
		if rec := f.do(r[0], r[1], r[2], w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
			t.Errorf("archived %s: %d %s", r[0], rec.Code, rec.Body)
		}
	}
}

// TestAnnouncementEmail (M7-T02a, rule 12): a student is emailed only when
// the class's announcements switch and their own are both on; the bell
// always.
func TestAnnouncementEmail(t *testing.T) {
	f := newFixture(t)
	w := f.w
	s := f.students(t, "ANNEMAJL")
	base := "/app/classes/" + s.class.String() + "/announcements"
	emails := func() []string {
		t.Helper()
		rows, err := f.owner.Query(context.Background(), `SELECT payload->>'to' FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'notification' ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var to string
			if err := rows.Scan(&to); err != nil {
				t.Fatal(err)
			}
			out = append(out, to)
		}
		return out
	}
	post := func(title string) {
		t.Helper()
		if rec := f.do("POST", base, fmt.Sprintf(`{"title":%q,"body_md":"secret body"}`, title), w.ProfA); rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
	}
	// Class off, amal on: none.
	nt.EmailOn(t, f.owner, notify.CatAnnouncements, s.amal)
	post("Un")
	if got := emails(); len(got) != 0 {
		t.Errorf("class off: %v", got)
	}
	// Class on: amal (on) only, not badr (off).
	nt.ClassEmail(t, f.owner, s.class, true, notify.CatAnnouncements)
	post("Deux")
	got := emails()
	if len(got) != 1 || got[0] != s.amal.String()+"@n.test" {
		t.Errorf("class on: %v", got)
	}
	var data string
	if err := f.owner.QueryRow(context.Background(), `SELECT payload->'data'::text FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'notification'`).Scan(&data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(data, `"item": "Deux"`) || !strings.Contains(data, `"kind": "announcement.published"`) || strings.Contains(data, "secret") ||
		!strings.Contains(data, "/home/classes/"+s.class.String()) {
		t.Errorf("email data: %s", data)
	}
	// It renders in both languages with the announcement's sentence.
	var m map[string]string
	if err := json.Unmarshal([]byte(data), &m); err != nil {
		t.Fatal(err)
	}
	for loc, want := range map[string]string{"fr": "Nouvelle annonce", "ar": "إعلان جديد"} {
		r, err := mailer.Render("notification", loc, m)
		if err != nil || !strings.Contains(r.Text, want) || !strings.Contains(r.Text, "Deux") || !strings.Contains(r.Subject, want) || strings.Contains(r.Text, "<no value>") {
			t.Errorf("%s: %v %+v", loc, err, r)
		}
	}
	// The bell got all of them, both students, every time.
	if n := nt.Count(t, f.owner, notify.AnnouncementPublished); n != 4 {
		t.Errorf("bell: %d", n)
	}
}

// TestAnnouncementReviewFixes (M7-T02a review): a group with a live
// announcement is not deleted (it is once the announcement is); the
// publication's claim refuses an archived class (the sweeper's look-up and
// an archive racing); a stored date sent back unchanged is kept, even past,
// on a scheduled and on a published announcement.
func TestAnnouncementReviewFixes(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	s := f.students(t, "ANNREVWA")
	base := "/app/classes/" + s.class.String() + "/announcements"
	kind := notify.AnnouncementPublished

	// 1. A group with an announcement.
	rec := f.do("POST", base, fmt.Sprintf(`{"title":"TD2","body_md":"","group_id":%q,"publish_at":%q}`, s.td2, wall(t, time.Hour)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	td2 := one(t, rec)
	group := "/app/classes/" + s.class.String() + "/groups/" + s.td2.String()
	if rec := f.do("DELETE", group, "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "group_has_announcements" {
		t.Errorf("a group with an announcement deleted: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("DELETE", base+"/"+td2.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete the announcement: %d", rec.Code)
	}
	if rec := f.do("DELETE", group, "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Errorf("the group after its announcement's delete: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM announcements WHERE id = $1`, td2.ID); n != 0 {
		t.Errorf("the deleted announcement stayed after its group: %d", n)
	}

	// 2. Due, then its class archived before the claim: not published.
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"Course","body_md":"","publish_at":%q}`, wall(t, time.Hour)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	race := one(t, rec)
	f.exec(t, `UPDATE announcements SET publish_at = now() - interval '1 minute' WHERE id = $1`, race.ID)
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '1 year' WHERE id = $1`, s.class)
	if ok, err := announcements.PublishNow(ctx, f.api, w.A.Org.ID, race.ID, time.Now()); err != nil || ok {
		t.Errorf("claimed in an archived class: %v %v", ok, err)
	}
	if n := f.count(t, `SELECT count(*) FROM announcements WHERE id = $1 AND published_at IS NOT NULL`, race.ID); n != 0 || nt.Count(t, f.owner, kind) != 0 {
		t.Errorf("published in an archived class: %d, %d notifications", n, nt.Count(t, f.owner, kind))
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL, purge_at = NULL WHERE id = $1`, s.class)
	if rec := f.do("DELETE", base+"/"+race.ID.String(), "", w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}

	// 3. A scheduled one whose (minute) date passed before the sweeper ran,
	// saved with that date: the date is kept, not listed as changed, and it
	// is published at once.
	rec = f.do("POST", base, fmt.Sprintf(`{"title":"Ancien","body_md":"","publish_at":%q}`, wall(t, time.Hour)), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	old := one(t, rec)
	f.exec(t, `UPDATE announcements SET publish_at = date_trunc('minute', now()) - interval '2 minutes' WHERE id = $1`, old.ID)
	var stored time.Time
	if err := f.owner.QueryRow(ctx, `SELECT publish_at FROM announcements WHERE id = $1`, old.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(zone)
	same := stored.In(loc).Format("2006-01-02T15:04")
	rec = f.do("PUT", base+"/"+old.ID.String(), fmt.Sprintf(`{"title":"Ancien (modifié)","body_md":"","publish_at":%q}`, same), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("the unchanged past date: %d %s", rec.Code, rec.Body)
	}
	if v := one(t, rec); !v.PublishAt.Equal(stored) || v.State != announcements.Published || v.EditedAt != nil {
		t.Errorf("kept and published: %+v (stored %v)", v, stored)
	}
	var changed string
	if err := f.owner.QueryRow(ctx, `SELECT meta->>'changed' FROM audit_log WHERE action = 'announcement.updated' AND target_id = $1`, old.ID).Scan(&changed); err != nil || changed != `["title"]` {
		t.Errorf("audit changed: %s %v", changed, err)
	}
	if n := nt.Count(t, f.owner, kind); n != 2 {
		t.Errorf("published to amal and badr: %d", n)
	}
	// Published: the same date sent back is no change of date (a form
	// opened before the publication still saves its text).
	rec = f.do("PUT", base+"/"+old.ID.String(), fmt.Sprintf(`{"title":"Ancien (modifié)","body_md":"Texte","publish_at":%q}`, same), w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("published, the same date: %d %s", rec.Code, rec.Body)
	}
	if v := one(t, rec); !v.PublishAt.Equal(stored) || v.EditedAt == nil || v.BodyMD != "Texte" {
		t.Errorf("published, edited: %+v", v)
	}
	if n := nt.Count(t, f.owner, kind); n != 2 {
		t.Errorf("an edit notified: %d", n)
	}
	// An immediately published one (a date with seconds): its own minute too.
	rec = f.do("POST", base, `{"title":"Maintenant","body_md":""}`, w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	now := one(t, rec)
	rec = f.do("PUT", base+"/"+now.ID.String(), fmt.Sprintf(`{"title":"Maintenant !","body_md":"","publish_at":%q}`, now.PublishAt.In(loc).Format("2006-01-02T15:04")), w.ProfA)
	if rec.Code != http.StatusOK || !one(t, rec).PublishAt.Equal(now.PublishAt) {
		t.Errorf("published now, its own minute: %d %s", rec.Code, rec.Body)
	}
}

// TestAnnouncementTimeZone (M7-T02a review): publish_at is read in the
// org's zone. Honolulu is UTC-10 (no DST): read as UTC, a date two hours
// ahead there would be eight hours past.
func TestAnnouncementTimeZone(t *testing.T) {
	f := newFixture(t)
	w := f.w
	const hnl = "Pacific/Honolulu"
	f.exec(t, `UPDATE orgs SET timezone = $1`, hnl)
	class := f.class(t, "ANNZXNEA")
	base := "/app/classes/" + class.String() + "/announcements"
	at := wallIn(t, hnl, 2*time.Hour)
	rec := f.do("POST", base, fmt.Sprintf(`{"title":"Hawaï","body_md":"","publish_at":%q}`, at), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	loc, err := time.LoadLocation(hnl)
	if err != nil {
		t.Fatal(err)
	}
	want, err := time.ParseInLocation("2006-01-02T15:04", at, loc)
	if err != nil {
		t.Fatal(err)
	}
	v := one(t, rec)
	var stored time.Time
	if err := f.owner.QueryRow(context.Background(), `SELECT publish_at FROM announcements WHERE id = $1`, v.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !stored.Equal(want) || v.State != announcements.Scheduled {
		t.Errorf("stored %v (%s), want %v", stored, v.State, want)
	}
	// Two hours ago there is past, though ahead of UTC's wall clock.
	if rec := f.do("POST", base, fmt.Sprintf(`{"title":"x","body_md":"","publish_at":%q}`, wallIn(t, hnl, -2*time.Hour)), w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "publish_at_past" {
		t.Errorf("past in Honolulu: %d %s", rec.Code, rec.Body)
	}
}

// TestAnnouncementSweeperNotices (M7-T02a review): the sweeper's
// publication emails the students whose class switch and own switch are
// on (none with the class off); one published over 24 hours after its date
// is shown (the list, the class's event) but notifies no one.
func TestAnnouncementSweeperNotices(t *testing.T) {
	f := newFixture(t)
	w := f.w
	ctx := context.Background()
	s := f.students(t, "ANNSWEEP")
	base := "/app/classes/" + s.class.String() + "/announcements"
	mine := "/app/me/classes/" + s.class.String() + "/announcements"
	kind := notify.AnnouncementPublished
	emails := func() int {
		t.Helper()
		return f.count(t, `SELECT count(*) FROM jobs WHERE kind = 'send_email' AND payload->>'template' = 'notification'`)
	}
	scheduled := func(title, due string) uuid.UUID {
		t.Helper()
		rec := f.do("POST", base, fmt.Sprintf(`{"title":%q,"body_md":"","publish_at":%q}`, title, wall(t, time.Hour)), w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		id := one(t, rec).ID
		f.exec(t, `UPDATE announcements SET publish_at = now() - $2::interval WHERE id = $1`, id, due)
		return id
	}
	sweep := func() {
		t.Helper()
		if err := f.svc.PublishDue(ctx); err != nil {
			t.Fatal(err)
		}
	}
	reset := func() {
		t.Helper()
		f.exec(t, `DELETE FROM notifications`)
		f.exec(t, `DELETE FROM jobs`)
	}
	nt.EmailOn(t, f.owner, notify.CatAnnouncements, s.amal)
	// Class off: the bell, no email.
	scheduled("Off", "1 minute")
	sweep()
	if n, e := nt.Count(t, f.owner, kind), emails(); n != 2 || e != 0 {
		t.Errorf("class off: %d notifications, %d emails", n, e)
	}
	// Class on: amal's email (badr's switch is off), through the sweeper.
	nt.ClassEmail(t, f.owner, s.class, true, notify.CatAnnouncements)
	reset()
	scheduled("On", "1 minute")
	sweep()
	if n, e := nt.Count(t, f.owner, kind), emails(); n != 2 || e != 1 {
		t.Errorf("class on: %d notifications, %d emails", n, e)
	}
	// Stale (over 24 hours late): shown and told to the tabs, no bell, no email.
	reset()
	before := f.classEvents(t, s.class, announcements.EventPublished)
	stale := scheduled("Vieux", "25 hours")
	sweep()
	if n, e := nt.Count(t, f.owner, kind), emails(); n != 0 || e != 0 {
		t.Errorf("stale: %d notifications, %d emails", n, e)
	}
	if n := nt.Told(t, f.owner, s.amal, kind); n != 2 {
		t.Errorf("stale, notification.created events: %d, want the two earlier only", n)
	}
	if n := f.classEvents(t, s.class, announcements.EventPublished); n != before+1 {
		t.Errorf("stale, class events: %d, want %d", n, before+1)
	}
	got := list[announcements.Mine](t, f.do("GET", mine, "", s.amalC)).Announcements
	if len(got) == 0 || got[len(got)-1].ID != stale {
		t.Errorf("stale, amal reads %+v", got)
	}
}
