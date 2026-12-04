package calendar_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/calendar"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	nt "github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

const ohPath = "/app/office-hours"

func decodeOH(t *testing.T, body []byte) calendar.OfficeHour {
	t.Helper()
	var b struct {
		OfficeHour calendar.OfficeHour `json:"office_hour"`
	}
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatal(err)
	}
	return b.OfficeHour
}

func (f fixture) listOH(t *testing.T, c *http.Cookie) []calendar.OfficeHour {
	t.Helper()
	rec := authztest.Request(f.h, "GET", ohPath, "", c)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var b struct {
		OfficeHours []calendar.OfficeHour `json:"office_hours"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b.OfficeHours
}

func body(v map[string]any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (f fixture) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestOfficeHours (UX12-T02s): a professor creates, lists, replaces and
// deletes their office hours; bad inputs are 400 invalid_office_hour and a
// class that is not theirs (a colleague's, another org's, archived) 400
// unknown_class with nothing written; a colleague, another org's professor
// see 404; a student and the admin 403; an impersonation reads, never
// writes; each write is audited with ids only.
func TestOfficeHours(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	k1 := f.class(t, org, prof, "PHKLASAA")
	k2 := f.class(t, org, prof, "PHKLASBB")
	archived := f.class(t, org, prof, "PHARCHVV")
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, archived)
	colleague := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, colleague, colleague.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, colleague)
	colleagueC := f.session(t, colleague, org)
	kc := f.class(t, org, colleague, "PHCLLEGG")
	kb := f.class(t, w.B.Org.ID, w.B.Professor.ID, "PHRGBBBB")

	valid := map[string]any{"room": "  Bureau B12  ", "date": "2027-01-04", "start_time": "14:00", "end_time": "16:30", "weekly": false, "class_ids": []string{k1.String()}}
	with := func(k string, v any) string {
		m := map[string]any{}
		for a, b := range valid {
			m[a] = b
		}
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
		return body(m)
	}

	// Bad inputs.
	for name, b := range map[string]string{
		"empty room":      with("room", "   "),
		"long room":       with("room", strings.Repeat("é", 121)),
		"room two lines":  with("room", "B12\nB13"),
		"bad date":        with("date", "2027-02-30"),
		"year 1999":       with("date", "1999-12-31"),
		"bad start":       with("start_time", "9:00"),
		"end before":      with("end_time", "13:59"),
		"end equal":       with("end_time", "14:00"),
		"end 24:00":       with("end_time", "24:00"),
		"until one-off":   with("until", "2027-02-01"),
		"until malformed": body(map[string]any{"room": "B", "date": "2027-01-04", "start_time": "14:00", "end_time": "15:00", "weekly": true, "until": "02/01/2027"}),
		"until before":    body(map[string]any{"room": "B", "date": "2027-01-04", "start_time": "14:00", "end_time": "15:00", "weekly": true, "until": "2027-01-03"}),
	} {
		rec := authztest.Request(f.h, "POST", ohPath, b, w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_office_hour" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := authztest.Request(f.h, "POST", ohPath, with("extra", 1), w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", rec.Code)
	}
	// A class not theirs: nothing written.
	for name, k := range map[string]uuid.UUID{"colleague's": kc, "org B's": kb, "archived": archived, "unknown": db.NewID()} {
		rec := authztest.Request(f.h, "POST", ohPath, with("class_ids", []string{k1.String(), k.String()}), w.ProfA)
		if rec.Code != http.StatusBadRequest || errCode(rec) != "unknown_class" {
			t.Errorf("%s class: %d %s", name, rec.Code, rec.Body)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM office_hours`); n != 0 {
		t.Fatalf("%d rows after refusals", n)
	}

	// Create (a class twice counts once).
	rec := authztest.Request(f.h, "POST", ohPath, with("class_ids", []string{k1.String(), k1.String()}), w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	oh := decodeOH(t, rec.Body.Bytes())
	if oh.Room != "Bureau B12" || oh.Date != "2027-01-04" || oh.StartTime != "14:00" || oh.EndTime != "16:30" || oh.Weekly || oh.Until != nil ||
		len(oh.ClassIDs) != 1 || oh.ClassIDs[0] != k1 {
		t.Errorf("created: %+v", oh)
	}
	if got := f.listOH(t, w.ProfA); len(got) != 1 || got[0].ID != oh.ID {
		t.Errorf("list: %+v", got)
	}
	// Audited with ids only (never the room).
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'office_hour.created' AND target_id = $1 AND org_id = $2 AND actor_id = $3
		AND meta->'class_ids' = $4::jsonb AND meta::text NOT LIKE '%B12%'`, oh.ID, org, prof, `["`+k1.String()+`"]`); n != 1 {
		t.Errorf("create audit: %d", n)
	}

	// Replace: weekly until a day, two classes.
	put := body(map[string]any{"room": "B13", "date": "2027-01-05", "start_time": "09:15", "end_time": "10:00", "weekly": true, "until": "2027-03-30",
		"class_ids": []string{k2.String(), k1.String()}})
	rec = authztest.Request(f.h, "PUT", ohPath+"/"+oh.ID.String(), put, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	if got := decodeOH(t, rec.Body.Bytes()); got.Room != "B13" || !got.Weekly || got.Until == nil || *got.Until != "2027-03-30" || len(got.ClassIDs) != 2 || got.StartTime != "09:15" {
		t.Errorf("replaced: %+v", got)
	}
	// A refused replace leaves it whole.
	if rec := authztest.Request(f.h, "PUT", ohPath+"/"+oh.ID.String(), with("class_ids", []string{kc.String()}), w.ProfA); rec.Code != http.StatusBadRequest {
		t.Errorf("put colleague's class: %d", rec.Code)
	}
	if got := f.listOH(t, w.ProfA); len(got) != 1 || got[0].Room != "B13" || len(got[0].ClassIDs) != 2 {
		t.Errorf("after refused put: %+v", got)
	}
	// An archived class leaves the list (and the calendars).
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, k2)
	if got := f.listOH(t, w.ProfA); len(got[0].ClassIDs) != 1 || got[0].ClassIDs[0] != k1 {
		t.Errorf("archived class listed: %+v", got[0].ClassIDs)
	}
	f.exec(t, `UPDATE classes SET archived_at = NULL WHERE id = $1`, k2)

	// Others: a colleague and org B's professor see nothing and change nothing.
	for name, c := range map[string]*http.Cookie{"colleague": colleagueC, "org B": w.ProfB} {
		if got := f.listOH(t, c); len(got) != 0 {
			t.Errorf("%s lists %+v", name, got)
		}
		if rec := authztest.Request(f.h, "PUT", ohPath+"/"+oh.ID.String(), with("class_ids", []string{}), c); rec.Code != http.StatusNotFound {
			t.Errorf("%s put: %d", name, rec.Code)
		}
		if rec := authztest.Request(f.h, "DELETE", ohPath+"/"+oh.ID.String(), "", c); rec.Code != http.StatusNotFound {
			t.Errorf("%s delete: %d", name, rec.Code)
		}
	}
	// A student, the admin: 403; signed out 401; an impersonation reads only.
	for name, c := range map[string]*http.Cookie{"student": w.StudentAC, "admin": w.AdminC} {
		for _, m := range []string{"GET", "POST"} {
			if rec := authztest.Request(f.h, m, ohPath, with("room", "X"), c); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", name, m, rec.Code)
			}
		}
	}
	if rec := authztest.Request(f.h, "GET", ohPath, "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: %d", rec.Code)
	}
	w.EnsureImpersonation(t)
	if got := f.listOH(t, w.ImpersonatingA); len(got) != 1 {
		t.Errorf("impersonation reads: %+v", got)
	}
	for _, m := range []string{"POST", "PUT", "DELETE"} {
		path := ohPath
		if m != "POST" {
			path += "/" + oh.ID.String()
		}
		if rec := authztest.Request(f.h, m, path, put, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
			t.Errorf("impersonation %s: %d %s", m, rec.Code, rec.Body)
		}
	}
	if rec := authztest.Request(f.h, "PUT", ohPath+"/not-a-uuid", put, w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("bad id: %d", rec.Code)
	}

	// Delete: the classes go with it; audited; then 404.
	rec = authztest.Request(f.h, "DELETE", ohPath+"/"+oh.ID.String(), "", w.ProfA)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM office_hour_classes WHERE office_hour_id = $1`, oh.ID); n != 0 {
		t.Errorf("classes left: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('office_hour.updated', 'office_hour.deleted') AND target_id = $1`, oh.ID); n != 2 {
		t.Errorf("update and delete audits: %d", n)
	}
	if rec := authztest.Request(f.h, "DELETE", ohPath+"/"+oh.ID.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("delete again: %d", rec.Code)
	}
}

// TestOfficeHoursLimit: past MaxOfficeHours in one org, 409.
func TestOfficeHoursLimit(t *testing.T) {
	f := newFixture(t)
	org, prof := f.w.A.Org.ID, f.w.A.Professor.ID
	f.exec(t, `INSERT INTO office_hours (id, org_id, owner_id, room, first_on, start_minute, end_minute)
		SELECT gen_random_uuid(), $1, $2, 'B', '2027-01-04', 600, 660 FROM generate_series(1, $3::int)`, org, prof, calendar.MaxOfficeHours)
	b := body(map[string]any{"room": "B", "date": "2027-01-04", "start_time": "10:00", "end_time": "11:00", "weekly": false, "class_ids": []string{}})
	if rec := authztest.Request(f.h, "POST", ohPath, b, f.w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "too_many_office_hours" {
		t.Errorf("past the limit: %d %s", rec.Code, rec.Body)
	}
	// Another org's count is its own.
	if rec := authztest.Request(f.h, "POST", ohPath, b, f.w.ProfB); rec.Code != http.StatusCreated {
		t.Errorf("org B: %d %s", rec.Code, rec.Body)
	}
}

func (f fixture) createOH(t *testing.T, c *http.Cookie, v map[string]any) uuid.UUID {
	t.Helper()
	rec := authztest.Request(f.h, "POST", ohPath, body(v), c)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	return decodeOH(t, rec.Body.Bytes()).ID
}

func ohItems(items []calendar.Item, id uuid.UUID) []calendar.Item {
	var out []calendar.Item
	for _, x := range items {
		if x.ID == id {
			out = append(out, x)
		}
	}
	return out
}

// TestOfficeHoursInCalendar (UX12-T02s): a weekly office hour shown to two
// classes appears every week in the window, at its wall-clock time in the
// org's zone (Honolulu), in the professor's calendar with both classes and
// in each active student's with their own classes only; a student of
// another class, a pending member, a colleague and another org see nothing;
// an archived class stops showing it; a one-off with no class is the
// professor's only.
func TestOfficeHoursInCalendar(t *testing.T) {
	f := newFixture(t)
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	k1 := f.class(t, org, prof, "PHCALAAA")
	k2 := f.class(t, org, prof, "PHCALBBB")
	k3 := f.class(t, org, prof, "PHCALCCC")
	amal, _ := nt.Student(t, f.owner, org, k1, "active", "active")
	badr, _ := nt.Student(t, f.owner, org, k1, "active", "active")
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, db.NewID(), org, k2, badr)
	other, _ := nt.Student(t, f.owner, org, k3, "active", "active")
	pending, _ := nt.Student(t, f.owner, org, k1, "pending", "active")

	// Mondays 14:00-16:00 in Honolulu (00:00-02:00 UTC the next day) from
	// 4 January 2027 to 25 January included; a one-off with no class.
	weekly := f.createOH(t, w.ProfA, map[string]any{"room": "B12", "date": "2027-01-04", "start_time": "14:00", "end_time": "16:00", "weekly": true,
		"until": "2027-01-25", "class_ids": []string{k1.String(), k2.String()}})
	alone := f.createOH(t, w.ProfA, map[string]any{"room": "B14", "date": "2027-01-06", "start_time": "08:00", "end_time": "09:00", "weekly": false, "class_ids": []string{}})
	hnl, _ := time.LoadLocation("Pacific/Honolulu")
	from, to := time.Date(2027, 1, 1, 0, 0, 0, 0, hnl), time.Date(2027, 2, 15, 0, 0, 0, 0, hnl)
	mondays := []time.Time{
		time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 1, 19, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC),
	}
	check := func(who string, items []calendar.Item, classes ...uuid.UUID) {
		t.Helper()
		got := ohItems(items, weekly)
		if len(got) != len(mondays) {
			t.Fatalf("%s: %d occurrences %+v", who, len(got), got)
		}
		for i, x := range got {
			if x.Kind != calendar.OfficeHourKind || !x.Start.Equal(mondays[i]) || x.End == nil || !x.End.Equal(mondays[i].Add(2*time.Hour)) ||
				x.ClassID != nil || x.ClassTitle != "" || x.Title != "" || x.TimeZone != "Pacific/Honolulu" || x.OfficeHour == nil ||
				x.OfficeHour.Room != "B12" || !x.OfficeHour.Weekly || len(x.OfficeHour.Classes) != len(classes) {
				t.Fatalf("%s [%d]: %+v %+v", who, i, x, x.OfficeHour)
			}
			for j, c := range classes {
				if x.OfficeHour.Classes[j].ID != c {
					t.Errorf("%s: classes %+v", who, x.OfficeHour.Classes)
				}
			}
		}
	}

	rec, got := f.read(t, "/app/calendar", from, to, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("professor: %d %s", rec.Code, rec.Body)
	}
	check("professor", got.Items, k1, k2)
	if a := ohItems(got.Items, alone); len(a) != 1 || a[0].OfficeHour.Weekly || len(a[0].OfficeHour.Classes) != 0 || !a[0].Start.Equal(time.Date(2027, 1, 6, 18, 0, 0, 0, time.UTC)) {
		t.Errorf("professor's one-off: %+v", a)
	}
	// The JSON: class_id null, the office_hour object; absent on the others.
	if !strings.Contains(rec.Body.String(), `"class_id":null`) || !strings.Contains(rec.Body.String(), `"office_hour":{"room":"B12","weekly":true,"classes":[{"id":"`+k1.String()) {
		t.Errorf("json: %s", rec.Body)
	}
	_, got = f.read(t, "/app/me/calendar", from, to, f.session(t, amal, org))
	check("amal", got.Items, k1)
	if len(ohItems(got.Items, alone)) != 0 {
		t.Error("amal sees the class-less one-off")
	}
	_, got = f.read(t, "/app/me/calendar", from, to, f.session(t, badr, org))
	check("badr (both classes)", got.Items, k1, k2)
	for name, acct := range map[string]uuid.UUID{"other class": other, "pending": pending} {
		if _, got := f.read(t, "/app/me/calendar", from, to, f.session(t, acct, org)); len(got.Items) != 0 {
			t.Errorf("%s: %+v", name, got.Items)
		}
	}
	colleague := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, colleague, colleague.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, colleague)
	if _, got := f.read(t, "/app/calendar", from, to, f.session(t, colleague, org)); len(got.Items) != 0 {
		t.Errorf("colleague: %+v", got.Items)
	}
	if _, got := f.read(t, "/app/calendar", from, to, w.ProfB); len(got.Items) != 0 {
		t.Errorf("org B: %+v", got.Items)
	}
	// A window inside the series: its occurrences only.
	if _, got := f.read(t, "/app/calendar", time.Date(2027, 1, 12, 0, 30, 0, 0, time.UTC), time.Date(2027, 1, 19, 0, 0, 0, 0, time.UTC), w.ProfA); len(got.Items) != 1 ||
		!got.Items[0].Start.Equal(mondays[1]) {
		t.Errorf("narrow window: %+v", got.Items)
	}
	// k1 archived: Badr keeps it through k2, Amal loses it, the professor
	// keeps it with k2 only. A class whose owner changed shows it no more.
	f.exec(t, `UPDATE classes SET archived_at = now() WHERE id = $1`, k1)
	_, got = f.read(t, "/app/me/calendar", from, to, f.session(t, badr, org))
	check("badr after archive", got.Items, k2)
	if _, got := f.read(t, "/app/me/calendar", from, to, f.session(t, amal, org)); len(got.Items) != 0 {
		t.Errorf("amal after archive: %+v", got.Items)
	}
	_, got = f.read(t, "/app/calendar", from, to, w.ProfA)
	check("professor after archive", got.Items, k2)
	f.exec(t, `UPDATE classes SET owner_id = $1 WHERE id = $2`, colleague, k2)
	if _, got := f.read(t, "/app/me/calendar", from, to, f.session(t, badr, org)); len(got.Items) != 0 {
		t.Errorf("badr after k2 changed owner: %+v", got.Items)
	}
}

// TestOfficeHoursFeed (UX12-T02s): the iCal feed holds each occurrence with
// its own UID, the room as LOCATION, busy for the professor and free for
// the student.
func TestOfficeHoursFeed(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	authn := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	now := time.Now().UTC().Truncate(time.Minute)
	calendar.New(api).WithClock(func() time.Time { return now }).
		WithFeed(calendar.FeedConfig{BaseURL: "https://kourassa.test"}).Routes(authz.NewRegistry(mux, authn))
	f := fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), now: now}
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	f.exec(t, `UPDATE orgs SET timezone = 'Europe/Paris' WHERE id = $1`, org)
	k := f.class(t, org, prof, "PHFEEDAA")
	f.exec(t, `UPDATE classes SET title = 'Bases, données' WHERE id = $1`, k)
	amal, _ := nt.Student(t, owner, org, k, "active", "active")
	paris, _ := time.LoadLocation("Europe/Paris")
	first := now.In(paris).AddDate(0, 0, 1)
	id := f.createOH(t, w.ProfA, map[string]any{"room": "Salle 3; aile B", "date": first.Format("2006-01-02"), "start_time": "10:00", "end_time": "11:00",
		"weekly": true, "until": first.AddDate(0, 0, 7).Format("2006-01-02"), "class_ids": []string{k.String()}})
	occ := []time.Time{
		time.Date(first.Year(), first.Month(), first.Day(), 10, 0, 0, 0, paris).UTC(),
		time.Date(first.Year(), first.Month(), first.Day()+7, 10, 0, 0, 0, paris).UTC(),
	}

	read := func(c *http.Cookie) string {
		t.Helper()
		rec := authztest.Request(f.h, "POST", feedPath, "", c)
		if rec.Code != http.StatusOK {
			t.Fatalf("feed: %d %s", rec.Code, rec.Body)
		}
		out := authztest.Request(f.h, "GET", path(t, decodeFeed(t, rec).URL), "", nil)
		if out.Code != http.StatusOK {
			t.Fatalf("ics: %d", out.Code)
		}
		return strings.ReplaceAll(out.Body.String(), "\r\n ", "")
	}
	event := func(ics, uid string) string {
		i := strings.Index(ics, "UID:"+uid+"\r\n")
		if i < 0 {
			t.Fatalf("no %s in %s", uid, ics)
		}
		return ics[i : i+strings.Index(ics[i:], "END:VEVENT")]
	}
	for _, c := range []struct {
		who    string
		cookie *http.Cookie
		url    string
		transp string
	}{
		{"professor", w.ProfA, "https://kourassa.test/workspace/" + org.String() + "/calendar", "TRANSP:OPAQUE"},
		{"student", f.session(t, amal, org), "https://kourassa.test/home/calendar", "TRANSP:TRANSPARENT"},
	} {
		ics := read(c.cookie)
		for _, o := range occ {
			e := event(ics, "office_hour-"+id.String()+"-"+o.Format("20060102T150405Z")+"@kourassa")
			for _, want := range []string{"DTSTART:" + o.Format("20060102T150405Z"), "DTEND:" + o.Add(time.Hour).Format("20060102T150405Z"),
				`SUMMARY:Permanence · Salle 3\; aile B`, `LOCATION:Salle 3\; aile B`, `DESCRIPTION:Bases\, données`, "URL:" + c.url, c.transp} {
				if !strings.Contains(e, want+"\r\n") {
					t.Errorf("%s: no %q in %s", c.who, want, e)
				}
			}
		}
		if n := strings.Count(ics, "UID:office_hour-"); n != 2 {
			t.Errorf("%s: %d office hour events", c.who, n)
		}
	}
}

// TestOfficeHoursRLS (UX12-T02s): as the application role, in the same org,
// a colleague neither updates, deletes nor links another's office hour, nor
// links another's class to their own; a student creates none; another org
// reads none.
func TestOfficeHoursRLS(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	w := f.w
	org, prof := w.A.Org.ID, w.A.Professor.ID
	k := f.class(t, org, prof, "PHRLSAAA")
	id := f.createOH(t, w.ProfA, map[string]any{"room": "B12", "date": "2027-01-04", "start_time": "14:00", "end_time": "16:00", "weekly": false, "class_ids": []string{}})
	colleague := db.NewID()
	f.exec(t, `INSERT INTO accounts (id, kind, email, display_name) VALUES ($1, 'professor', $2, 'Collègue')`, colleague, colleague.String()+"@prof.test")
	f.exec(t, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, org, colleague)
	own := db.NewID()
	f.exec(t, `INSERT INTO office_hours (id, org_id, owner_id, room, first_on, start_minute, end_minute) VALUES ($1, $2, $3, 'C', '2027-01-04', 600, 660)`, own, org, colleague)
	student, _ := nt.Student(t, f.owner, org, k, "active", "active")

	as := func(scope db.Scope, sql string, args ...any) (int64, error) {
		var n int64
		err := db.InTx(ctx, f.api, scope, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	coll := db.Scope{OrgID: org, AccountID: colleague, Role: db.RoleProfessor}
	if n, err := as(coll, `UPDATE office_hours SET room = 'X' WHERE id = $1`, id); n != 0 || err != nil {
		t.Errorf("colleague update: %d %v", n, err)
	}
	if n, err := as(coll, `DELETE FROM office_hours WHERE id = $1`, id); n != 0 || err != nil {
		t.Errorf("colleague delete: %d %v", n, err)
	}
	if _, err := as(coll, `INSERT INTO office_hours (id, org_id, owner_id, room, first_on, start_minute, end_minute) VALUES ($1, $2, $3, 'X', '2027-01-04', 600, 660)`, db.NewID(), org, prof); err == nil {
		t.Error("colleague inserted one for the owner")
	}
	if _, err := as(coll, `INSERT INTO office_hour_classes (office_hour_id, class_id, org_id) VALUES ($1, $2, $3)`, id, k, org); err == nil {
		t.Error("colleague linked a class to another's office hour")
	}
	if _, err := as(coll, `INSERT INTO office_hour_classes (office_hour_id, class_id, org_id) VALUES ($1, $2, $3)`, own, k, org); err == nil {
		t.Error("colleague linked another's class to their own office hour")
	}
	st := db.Scope{OrgID: org, AccountID: student, Role: db.RoleStudent}
	if _, err := as(st, `INSERT INTO office_hours (id, org_id, owner_id, room, first_on, start_minute, end_minute) VALUES ($1, $2, $3, 'X', '2027-01-04', 600, 660)`, db.NewID(), org, student); err == nil {
		t.Error("a student created an office hour")
	}
	// The owner may; another org sees nothing.
	mine := db.Scope{OrgID: org, AccountID: prof, Role: db.RoleProfessor}
	if n, err := as(mine, `INSERT INTO office_hour_classes (office_hour_id, class_id, org_id) VALUES ($1, $2, $3)`, id, k, org); n != 1 || err != nil {
		t.Errorf("owner links: %d %v", n, err)
	}
	if n, err := as(mine, `UPDATE office_hours SET room = 'Y' WHERE id = $1`, id); n != 1 || err != nil {
		t.Errorf("owner update: %d %v", n, err)
	}
	b := db.Scope{OrgID: w.B.Org.ID, AccountID: w.B.Professor.ID, Role: db.RoleProfessor}
	var seen int
	if err := db.InTx(ctx, f.api, b, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM office_hours) + (SELECT count(*) FROM office_hour_classes)`).Scan(&seen)
	}); err != nil || seen != 0 {
		t.Errorf("org B sees %d (%v)", seen, err)
	}
	if n, err := as(b, `DELETE FROM office_hours WHERE id = $1`, id); n != 0 || err != nil {
		t.Errorf("org B delete: %d %v", n, err)
	}
}
