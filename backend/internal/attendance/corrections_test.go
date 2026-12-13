package attendance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

func (f fixture) correct(class, session, member uuid.UUID, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("PUT", sessionsPath(class)+"/"+session.String()+"/records/"+member.String(), body, c)
}

// TestCorrections (M1-T17 acceptance): a correction after the close works,
// with its reason, audited with the status it replaced; before the close a
// student without a record gets one, which the close keeps.
func TestCorrections(t *testing.T) {
	f := newFixture(t)
	w := f.world
	srv := httptest.NewServer(f.h)
	t.Cleanup(srv.Close)
	class, td1, _ := f.class(t, 0, 0)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t,
		f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, w.ProfA)).Group.ID
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	came, cameID := f.student(t, class, td1, "active")
	_, sickID := f.student(t, class, td1, "active")
	_, goneID := f.student(t, class, td1, "active")
	_, otherID := f.student(t, class, td2, "active")
	if rec := f.checkIn(came, x.ID, "code", f.code(t, class, x.ID).Code.Code); rec.Code != http.StatusOK {
		t.Fatalf("check-in: %d", rec.Code)
	}
	roster := f.socket(t, srv, w.ProfA)
	askRoster(t, roster, x.ID)

	// Before the close: the sick student is excused (a record is created),
	// pushed to the live roster.
	rec := f.correct(class, x.ID, sickID, `{"status":"excused","reason":" Certificat médical "}`, w.ProfA)
	if rec.Code != http.StatusOK {
		t.Fatalf("excuse: %d %s", rec.Code, rec.Body)
	}
	if r := rosterRow(t, nextWithin(t, roster, attendance.RosterUpdate, time.Second)); r.MemberID != sickID || *r.Status != "excused" || *r.Source != "manual" {
		t.Errorf("push: %+v", r)
	}

	// Close: the excused record stays; the third student is absent.
	if rec := f.do("POST", sessionsPath(class)+"/"+x.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	if r := f.records(t, x.ID); r["excused/manual"] != 1 || r["absent/auto_close"] != 1 || r["present/code"] != 1 {
		t.Errorf("records after close: %v", r)
	}
	// After the close: the absent student came late after all.
	if rec := f.correct(class, x.ID, goneID, `{"status":"late","reason":"Arrivé après la fermeture"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("correction after close: %d %s", rec.Code, rec.Body)
	}
	var status, reason, source string
	var by *uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT status, correction_reason, source, corrected_by FROM attendance_records WHERE session_id = $1 AND member_id = $2`,
		x.ID, goneID).Scan(&status, &reason, &source, &by); err != nil || status != "late" || reason != "Arrivé après la fermeture" || source != "auto_close" || by == nil || *by != w.A.Professor.ID {
		t.Errorf("corrected record: %s %q %s %v %v", status, reason, source, by, err)
	}
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT meta::text FROM audit_log WHERE action = 'attendance.record_corrected' AND meta->>'member' = $1`, goneID.String()).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(meta), &m)
	// IDs and statuses only: the reason (maybe health data) stays on the record.
	if _, has := m["reason"]; m["from"] != "absent" || m["to"] != "late" || has {
		t.Errorf("audit: %s", meta)
	}
	if n := f.audits(t, "attendance.record_corrected"); n != 2 {
		t.Errorf("audits: %d", n)
	}
	// The student who checked in can be corrected too.
	if rec := f.correct(class, x.ID, cameID, `{"status":"absent","reason":"Parti à la pause"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("correct a check-in: %d", rec.Code)
	}

	// Refusals.
	for name, tc := range map[string]struct {
		member uuid.UUID
		body   string
		code   int
		err    string
	}{
		"no reason":    {goneID, `{"status":"present","reason":"  "}`, 400, "invalid_reason"},
		"long reason":  {goneID, fmt.Sprintf(`{"status":"present","reason":%q}`, strings.Repeat("é", 501)), 400, "invalid_reason"},
		"bad status":   {goneID, `{"status":"here","reason":"x"}`, 400, "invalid_status"},
		"other group":  {otherID, `{"status":"present","reason":"x"}`, 400, "invalid_member"},
		"not in class": {uuid.New(), `{"status":"present","reason":"x"}`, 400, "invalid_member"},
	} {
		if rec := f.correct(class, x.ID, tc.member, tc.body, w.ProfA); rec.Code != tc.code || errCode(rec) != tc.err {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := f.correct(class, x.ID, goneID, `{"status":"present","reason":"x"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.correct(class, x.ID, goneID, `{"status":"present","reason":"x"}`, w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d", rec.Code)
	}
	p2 := f.otherProfessor(t)
	if rec := f.correct(class, x.ID, goneID, `{"status":"present","reason":"x"}`, p2); rec.Code != http.StatusNotFound {
		t.Errorf("same-org professor: %d", rec.Code)
	}
	if rec := f.do("GET", sessionsPath(class)+"/"+x.ID.String()+"/flags", "", p2); rec.Code != http.StatusNotFound {
		t.Errorf("same-org professor flags: %d", rec.Code)
	}
	if rec := f.correct(class, x.ID, goneID, `{"status":"present","reason":"x"}`, came); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	planned := f.start(t, class, fmt.Sprintf(`{"group_id":%q,"planned_for":%q}`, td1, f.clock.now().Add(72*time.Hour).UTC().Format("2006-01-02T15:04")))
	if rec := f.correct(class, planned.ID, goneID, `{"status":"present","reason":"x"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "session_not_open" {
		t.Errorf("planned: %d %s", rec.Code, rec.Body)
	}
	// An archived class refuses.
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET archived_at = now() WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	if rec := f.correct(class, x.ID, goneID, `{"status":"present","reason":"x"}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "class_read_only" {
		t.Errorf("archived: %d %s", rec.Code, rec.Body)
	}
}

func note(id int, ip, device string, at time.Time) dbq.SessionCheckInNotesRow {
	t := at
	r := dbq.SessionCheckInNotesRow{MemberID: uuid.NewSHA1(uuid.Nil, []byte{byte(id)}), DisplayName: fmt.Sprint("S", id), CheckedInAt: &t}
	if ip != "" {
		a := netip.MustParseAddr(ip)
		r.Ip = &a
	}
	if device != "" {
		r.Device = []byte(device)
	}
	return r
}

func flagNames(flags []attendance.Flag) map[string]string {
	got := map[string]string{}
	for _, f := range flags {
		var names []string
		for _, m := range f.Members {
			names = append(names, m.Name)
		}
		got[f.Kind] += fmt.Sprint(names)
	}
	return got
}

func TestFlagRules(t *testing.T) {
	t0 := time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC)
	campus := "10.0.0.1"
	rows := []dbq.SessionCheckInNotesRow{
		note(1, campus, "dev-a", t0), note(2, campus, "dev-b", t0.Add(time.Second)),
		note(3, campus, "dev-a", t0.Add(2*time.Second)), // the same browser as 1
		note(4, campus, "dev-c", t0.Add(3*time.Second)), note(5, campus, "dev-d", t0.Add(4*time.Second)),
		note(6, "203.0.113.9", "dev-e", t0.Add(5*time.Second)), note(7, "203.0.113.9", "dev-f", t0.Add(6*time.Second)),
		note(8, "203.0.113.9", "dev-g", t0.Add(30*time.Minute)), // another network, and late
		note(9, campus, "", t0.Add(7*time.Second)),              // no device id: never grouped
	}
	got := flagNames(attendance.Flags(rows))
	if got["same_device"] != "[S1 S3]" || got["other_network"] != "[S6 S7 S8]" || got["late_outlier"] != "[S8]" || len(got) != 3 {
		t.Errorf("flags: %v", got)
	}
	if b, _ := json.Marshal(attendance.Flags(rows)); strings.Contains(string(b), "203.0.113.9") || strings.Contains(string(b), "dev-a") {
		t.Errorf("flags carry networks or devices: %s", b)
	}
	// Mobile data: no network is the room's (none has half), so none stands out.
	mixed := []dbq.SessionCheckInNotesRow{
		note(1, "100.64.0.1", "", t0), note(2, "100.64.0.1", "", t0), note(3, "100.64.0.1", "", t0),
		note(4, "100.64.9.9", "", t0), note(5, "100.64.9.9", "", t0), note(6, "100.64.9.9", "", t0),
		note(7, "10.0.0.1", "", t0), note(8, "10.0.0.2", "", t0),
	}
	if got := flagNames(attendance.Flags(mixed)); len(got) != 0 {
		t.Errorf("mobile data: %v", got)
	}
	// IPv6 privacy addresses of one network count as one network.
	v6 := []dbq.SessionCheckInNotesRow{
		note(1, campus, "", t0), note(2, campus, "", t0), note(3, campus, "", t0), note(4, campus, "", t0),
		note(5, "2001:db8:1:2::a", "", t0), note(6, "2001:db8:1:2::b", "", t0), note(7, "2001:db8:1:2:abcd::1", "", t0),
	}
	if got := flagNames(attendance.Flags(v6)); got["other_network"] != "[S5 S6 S7]" {
		t.Errorf("ipv6 /64: %v", got)
	}
	// Few check-ins: no outlier; nothing at all: no flag.
	if f := attendance.Flags(rows[:3]); len(f) != 1 || f[0].Kind != "same_device" {
		t.Errorf("small session: %+v", f)
	}
	if f := attendance.Flags(nil); len(f) != 0 {
		t.Errorf("empty: %+v", f)
	}
}

// TestFlagsNeverBlock (M1-T17 acceptance): three students on one phone all
// check in; the professor sees them flagged.
func TestFlagsNeverBlock(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	x := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	// Three students sign in in turn on one phone (one device id); a fourth
	// sends a malformed id: all check in.
	for i, device := range []string{"phone-device-0001", "phone-device-0001", "phone-device-0001", "bad id!"} {
		st, _ := f.namedStudent(t, class, td1, "active", fmt.Sprint("Copain ", i))
		body := fmt.Sprintf(`{"session_id":%q,"code":%q,"device":%q}`, x.ID, f.code(t, class, x.ID).Code.Code, device)
		if rec := authztest.Request(f.h, "POST", "/app/attendance/check-in", body, st); rec.Code != http.StatusOK {
			t.Fatalf("check-in %d on a shared phone: %d %s", i, rec.Code, rec.Body)
		}
	}
	var stored int
	if err := f.owner.QueryRow(context.Background(), `SELECT count(DISTINCT check_in_device) FROM attendance_records WHERE session_id = $1 AND length(check_in_device) = 32`, x.ID).Scan(&stored); err != nil || stored != 1 {
		t.Errorf("device hashes stored: %d %v", stored, err)
	}
	path := sessionsPath(class) + "/" + x.ID.String() + "/flags"
	rec := f.do("GET", path, "", w.ProfA)
	body := decode[struct {
		Flags   []attendance.Flag
		Session attendance.Session
	}](t, rec)
	got := body.Flags
	if rec.Code != http.StatusOK || len(got) != 1 || got[0].Kind != "same_device" || len(got[0].Members) != 3 ||
		body.Session.ID != x.ID || body.Session.Status != x.Status {
		t.Errorf("flags: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d", rec.Code)
	}
	if rec := f.do("GET", path, "", w.StudentAC); rec.Code != http.StatusForbidden {
		t.Errorf("student: %d", rec.Code)
	}
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation reads: %d", rec.Code)
	}
}

// otherProfessor is a second professor of org A, signed in.
func (f fixture) otherProfessor(t *testing.T) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	p, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: uuid.NewString() + "@prof.test", DisplayName: "Prof Two"})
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
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}
