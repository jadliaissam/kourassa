package students_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/students"
)

func (f *fixture) auditCount(t *testing.T, action string) int {
	return f.count(t, `SELECT count(*) FROM audit_log WHERE action = $1`, action)
}

func (f *fixture) auditMeta(t *testing.T, action string) string {
	t.Helper()
	var m string
	if err := f.owner.QueryRow(t.Context(), `SELECT meta::text FROM audit_log WHERE action = $1 ORDER BY at DESC LIMIT 1`, action).Scan(&m); err != nil {
		t.Fatal(err)
	}
	return m
}

func body(m []uuid.UUID, extra string) string {
	if extra != "" {
		extra = "," + extra
	}
	return fmt.Sprintf(`{"member_ids":%s%s}`, ids(m...), extra)
}

func TestBulkGroup(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	rec := f.post(c.class, "group", body([]uuid.UUID{c.ana, c.driss, c.farid, c.pending}, fmt.Sprintf(`"group_id":%q`, c.td2)), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"moved":4`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM member_groups WHERE group_id = $1`, c.td2); n != 4 {
		t.Errorf("td2 has %d", n)
	}
	// Ana left TD1 (one group per kind) and kept her TP.
	if n := f.count(t, `SELECT count(*) FROM member_groups WHERE member_id = $1`, c.ana); n != 2 {
		t.Errorf("ana in %d groups", n)
	}
	if f.auditCount(t, "class.members_moved") != 1 || !strings.Contains(f.auditMeta(t, "class.members_moved"), c.ana.String()) {
		t.Errorf("audit %s", f.auditMeta(t, "class.members_moved"))
	}
	// Idempotent.
	if rec := f.post(c.class, "group", body([]uuid.UUID{c.ana}, fmt.Sprintf(`"group_id":%q`, c.td2)), f.world.ProfA); rec.Code != 200 {
		t.Errorf("repeat %d", rec.Code)
	}
	before := f.count(t, `SELECT count(*) FROM member_groups`)
	other := f.class(t)
	og := f.group(t, other, "td", "Ailleurs")
	stranger := f.member(t, other, "Etranger", "active")
	for name, b := range map[string]string{
		"a removed member":    body([]uuid.UUID{c.ana, c.removed}, fmt.Sprintf(`"group_id":%q`, c.td1)),
		"another class's one": body([]uuid.UUID{c.ana, stranger}, fmt.Sprintf(`"group_id":%q`, c.td1)),
		"unknown id":          body([]uuid.UUID{c.ana, uuid.New()}, fmt.Sprintf(`"group_id":%q`, c.td1)),
		"another class group": body([]uuid.UUID{c.ana}, fmt.Sprintf(`"group_id":%q`, og)),
		"no group":            body([]uuid.UUID{c.ana}, ""),
		"empty":               `{"member_ids":[]}`,
		"nil id":              body([]uuid.UUID{uuid.Nil}, fmt.Sprintf(`"group_id":%q`, c.td1)),
		"unknown field":       body([]uuid.UUID{c.ana}, fmt.Sprintf(`"group_id":%q,"x":1`, c.td1)),
	} {
		if rec := f.post(c.class, "group", b, f.world.ProfA); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.count(t, `SELECT count(*) FROM member_groups`) != before {
		t.Errorf("a refused request changed groups")
	}
}

func TestBulkLimit(t *testing.T) {
	f := newFixture(t)
	class := f.class(t)
	g := f.group(t, class, "td", "TD1")
	var ms []uuid.UUID
	for i := range students.MaxBulk + 1 {
		ms = append(ms, f.member(t, class, fmt.Sprintf("E%03d", i), "active"))
	}
	b := func(m []uuid.UUID) string { return body(m, fmt.Sprintf(`"group_id":%q`, g)) }
	if rec := f.post(class, "group", b(ms), f.world.ProfA); rec.Code != 400 {
		t.Errorf("201 ids: %d", rec.Code)
	}
	// The limit counts the entries sent, repeats included; 200 are fine, a repeat inside them counts once.
	if rec := f.post(class, "group", b(append(append([]uuid.UUID{}, ms[:students.MaxBulk]...), ms[0])), f.world.ProfA); rec.Code != 400 {
		t.Errorf("201 entries with a repeat: %d", rec.Code)
	}
	if rec := f.post(class, "group", b(ms[:students.MaxBulk]), f.world.ProfA); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"moved":200`) {
		t.Errorf("200 distinct: %d %s", rec.Code, rec.Body)
	}
	if rec := f.post(class, "group", b(append([]uuid.UUID{ms[0]}, ms[:students.MaxBulk-1]...)), f.world.ProfA); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"moved":199`) {
		t.Errorf("200 entries, 199 distinct: %d %s", rec.Code, rec.Body)
	}
	// A message is bounded lower (100): the send holds the class's lock.
	msg := func(m []uuid.UUID) string { return body(m, `"client_id":"lim","body":"x"`) }
	if rec := f.post(class, "message", msg(ms[:students.MaxMessage+1]), f.world.ProfA); rec.Code != 400 {
		t.Errorf("101 recipients: %d", rec.Code)
	}
	if rec := f.post(class, "message", msg(ms[:students.MaxMessage]), f.world.ProfA); rec.Code != 201 || !strings.Contains(rec.Body.String(), `"sent":100`) {
		t.Errorf("100 recipients: %d %s", rec.Code, rec.Body)
	}
	for _, a := range []string{"points", "mute", "remove", "message"} {
		extra := map[string]string{"points": `"client_id":"k","value":1`, "mute": `"muted":true`, "remove": "", "message": `"client_id":"k","body":"x"`}[a]
		if rec := f.post(class, a, body(ms, extra), f.world.ProfA); rec.Code != 400 {
			t.Errorf("%s with 201 ids: %d", a, rec.Code)
		}
	}
}

func TestBulkPoints(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	rec := f.post(c.class, "points", body([]uuid.UUID{c.ana, c.farid}, `"client_id":"p1","value":-1,"tag":"phone","note":"  téléphone  "`), f.world.ProfA)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"awarded":2`) || !strings.Contains(rec.Body.String(), `"already":0`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM participation_marks WHERE class_id = $1 AND value = -1 AND tag = 'phone' AND note = 'téléphone' AND created_by = $2`, c.class, f.world.A.Professor.ID); n != 2 {
		t.Errorf("%d marks", n)
	}
	if l := f.list(t, c.class, "?limit=100"); byID(l, c.ana).Marks.Net != 2-1 || byID(l, c.farid).Marks.Net != -1 {
		t.Errorf("totals ana %+v farid %+v", byID(l, c.ana).Marks, byID(l, c.farid).Marks)
	}
	if f.auditCount(t, "participation.marks_added_bulk") != 1 || strings.Contains(f.auditMeta(t, "participation.marks_added_bulk"), "téléphone") {
		t.Errorf("audit %s", f.auditMeta(t, "participation.marks_added_bulk"))
	}
	marks := f.count(t, `SELECT count(*) FROM participation_marks`)

	// A replay (a retry, a double click) stores nothing, audits nothing, answers 200.
	rec = f.post(c.class, "points", body([]uuid.UUID{c.ana, c.farid}, `"client_id":"p1","value":-1,"tag":"phone"`), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"awarded":0`) || !strings.Contains(rec.Body.String(), `"already":2`) ||
		f.count(t, `SELECT count(*) FROM participation_marks`) != marks || f.auditCount(t, "participation.marks_added_bulk") != 1 {
		t.Errorf("replay %d %s", rec.Code, rec.Body)
	}
	// A replay with a new member: only that member's mark is made, and audited alone.
	rec = f.post(c.class, "points", body([]uuid.UUID{c.ana, c.driss}, `"client_id":"p1","value":-1`), f.world.ProfA)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"awarded":1`) || !strings.Contains(rec.Body.String(), `"already":1`) ||
		f.count(t, `SELECT count(*) FROM participation_marks`) != marks+1 {
		t.Errorf("partial replay %d %s", rec.Code, rec.Body)
	}
	if m := f.auditMeta(t, "participation.marks_added_bulk"); strings.Contains(m, c.ana.String()) || !strings.Contains(m, c.driss.String()) {
		t.Errorf("audit of the partial replay: %s", m)
	}
	// Another key is a new request.
	if rec := f.post(c.class, "points", body([]uuid.UUID{c.ana}, `"client_id":"p2","value":1`), f.world.ProfA); rec.Code != 201 {
		t.Errorf("new key %d %s", rec.Code, rec.Body)
	}
	marks = f.count(t, `SELECT count(*) FROM participation_marks`)
	for name, b := range map[string]string{
		"no client_id":     body([]uuid.UUID{c.ana}, `"value":1`),
		"a bad client_id":  body([]uuid.UUID{c.ana}, `"client_id":"a b","value":1`),
		"value 0":          body([]uuid.UUID{c.ana}, `"client_id":"x","value":0`),
		"value 2":          body([]uuid.UUID{c.ana}, `"client_id":"x","value":2`),
		"no value":         body([]uuid.UUID{c.ana}, `"client_id":"x"`),
		"a plus tag on -1": body([]uuid.UUID{c.ana}, `"client_id":"x","value":-1,"tag":"answer"`),
		"a long note":      body([]uuid.UUID{c.ana}, `"client_id":"x","value":1,"note":"`+strings.Repeat("a", 201)+`"`),
		"a pending member": body([]uuid.UUID{c.ana, c.pending}, `"client_id":"x","value":1`),
		"a removed member": body([]uuid.UUID{c.ana, c.removed}, `"client_id":"x","value":1`),
	} {
		if rec := f.post(c.class, "points", b, f.world.ProfA); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.count(t, `SELECT count(*) FROM participation_marks`) != marks {
		t.Errorf("a refused request wrote marks")
	}
}

func TestBulkMute(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	// Hamid is muted already (no end), Farid's mute expired, Ana is free.
	until := f.now.Add(48 * time.Hour).Format(time.RFC3339)
	rec := f.post(c.class, "mute", body([]uuid.UUID{c.ana, c.hamid, c.farid}, `"muted":true`), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"changed":2`) || !strings.Contains(rec.Body.String(), `"unchanged":1`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var hamidAt time.Time
	if err := f.owner.QueryRow(t.Context(), `SELECT chat_muted_at FROM class_members WHERE id = $1`, c.hamid).Scan(&hamidAt); err != nil || hamidAt.After(f.ago(4)) {
		t.Errorf("hamid's mute kept its time: %v %v", hamidAt, err)
	}
	if f.count(t, `SELECT count(*) FROM class_members WHERE class_id = $1 AND chat_muted_at IS NOT NULL AND chat_muted_until IS NULL`, c.class) != 3 {
		t.Errorf("three muted without an end")
	}
	if f.auditCount(t, "chat.members_muted") != 1 || !strings.Contains(f.auditMeta(t, "chat.members_muted"), c.ana.String()) || strings.Contains(f.auditMeta(t, "chat.members_muted"), c.hamid.String()) {
		t.Errorf("audit (changed members only): %s", f.auditMeta(t, "chat.members_muted"))
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = 'chat.mute' AND topic = $1`, "user:"+f.accountOf(t, c.ana).String()); n != 1 {
		t.Errorf("ana told %d times", n)
	}
	// A new end: keeps the time, takes the end.
	rec = f.post(c.class, "mute", body([]uuid.UUID{c.hamid, c.ana}, `"muted":true,"until":"`+until+`"`), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"changed":2`) {
		t.Fatalf("until: %d %s", rec.Code, rec.Body)
	}
	if f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_until IS NOT NULL AND chat_muted_at < $2`, c.hamid, f.ago(4)) != 1 {
		t.Errorf("hamid keeps his time and takes the end")
	}
	// Unmute: the muted ones change, the free one does not.
	rec = f.post(c.class, "mute", body([]uuid.UUID{c.hamid, c.ana, c.driss}, `"muted":false`), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"changed":2`) || !strings.Contains(rec.Body.String(), `"unchanged":1`) {
		t.Fatalf("unmute: %d %s", rec.Code, rec.Body)
	}
	if f.count(t, `SELECT count(*) FROM class_members WHERE class_id = $1 AND chat_muted_at IS NOT NULL AND id <> $2`, c.class, c.farid) != 0 {
		t.Errorf("unmute left a mute")
	}
	if f.auditCount(t, "chat.members_unmuted") != 1 {
		t.Errorf("unmute audit")
	}
	// Refusals: nothing changes.
	for name, b := range map[string]string{
		"no muted":       body([]uuid.UUID{c.ana}, ``),
		"a past end":     body([]uuid.UUID{c.ana}, `"muted":true,"until":"`+f.ago(1).Format(time.RFC3339)+`"`),
		"too far":        body([]uuid.UUID{c.ana}, `"muted":true,"until":"`+f.now.Add(400*24*time.Hour).Format(time.RFC3339)+`"`),
		"end on unmute":  body([]uuid.UUID{c.ana}, `"muted":false,"until":"`+until+`"`),
		"pending":        body([]uuid.UUID{c.ana, c.pending}, `"muted":true`),
		"disabled":       body([]uuid.UUID{c.ana, c.gina}, `"muted":true`),
		"removed member": body([]uuid.UUID{c.ana, c.removed}, `"muted":true`),
	} {
		if rec := f.post(c.class, "mute", b, f.world.ProfA); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND chat_muted_at IS NOT NULL`, c.ana) != 0 {
		t.Errorf("a refused request muted ana")
	}
}

func TestBulkRemove(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	f.claim(t, c.class, "Ana", &c.ana)
	rec := f.post(c.class, "remove", body([]uuid.UUID{c.ana, c.pending, c.removed, c.chaima}, ""), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"removed":3`) || !strings.Contains(rec.Body.String(), `"unchanged":1`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if n := f.count(t, `SELECT count(*) FROM class_members WHERE class_id = $1 AND status = 'removed'`, c.class); n != 4 {
		t.Errorf("%d removed", n)
	}
	// Groups and the claim are gone; the history stays.
	if f.count(t, `SELECT count(*) FROM member_groups WHERE member_id IN ($1, $2)`, c.ana, c.chaima) != 0 {
		t.Errorf("groups kept")
	}
	if f.count(t, `SELECT count(*) FROM roster_entries WHERE claimed_by IS NOT NULL`) != 0 {
		t.Errorf("claim kept")
	}
	if f.count(t, `SELECT count(*) FROM attendance_records WHERE member_id = $1`, c.ana) == 0 || f.count(t, `SELECT count(*) FROM participation_marks WHERE member_id = $1`, c.ana) == 0 {
		t.Errorf("history lost")
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = 'membership.changed' AND topic = $1`, "user:"+f.accountOf(t, c.ana).String()); n != 1 {
		t.Errorf("ana told %d times", n)
	}
	m := f.auditMeta(t, "class.members_removed_bulk")
	if f.auditCount(t, "class.members_removed_bulk") != 1 || !strings.Contains(m, c.ana.String()) || strings.Contains(m, c.removed.String()) || strings.Contains(m, f.accountOf(t, c.ana).String()) {
		t.Errorf("audit %s", m)
	}
	if l := f.list(t, c.class, "?limit=100"); l.Total != 5 || byID(l, c.ana) != nil {
		t.Errorf("list after removal: %d", l.Total)
	}
	// All removed already: nothing written, nothing audited.
	if rec := f.post(c.class, "remove", body([]uuid.UUID{c.ana}, ""), f.world.ProfA); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"removed":0`) || f.auditCount(t, "class.members_removed_bulk") != 1 {
		t.Errorf("repeat: %d %s", rec.Code, rec.Body)
	}
	// A stranger fails everything.
	other := f.class(t)
	stranger := f.member(t, other, "Etranger", "active")
	if rec := f.post(c.class, "remove", body([]uuid.UUID{c.driss, stranger}, ""), f.world.ProfA); rec.Code != 400 {
		t.Errorf("stranger %d", rec.Code)
	}
	if f.count(t, `SELECT count(*) FROM class_members WHERE id IN ($1, $2) AND status = 'active'`, c.driss, stranger) != 2 {
		t.Errorf("a refused request removed")
	}
}

func (f *fixture) dmCount(t *testing.T, class uuid.UUID) int {
	return f.count(t, `SELECT count(*) FROM chat_messages m JOIN chat_channels ch ON ch.id = m.channel_id WHERE ch.kind = 'dm' AND ch.class_id = $1`, class)
}

func TestBulkMessage(t *testing.T) {
	f := newFixture(t)
	c := f.cohort(t)
	sel := []uuid.UUID{c.ana, c.hamid, c.driss}
	req := func(key string, m []uuid.UUID) string {
		return body(m, fmt.Sprintf(`"client_id":%q,"body":"  Rendez-vous demain  "`, key))
	}
	rec := f.post(c.class, "message", req("k1", sel), f.world.ProfA)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"sent":3`) || !strings.Contains(rec.Body.String(), `"skipped":[]`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	// One DM message each, from the professor, trimmed, in each student's DM (a muted student too).
	if f.dmCount(t, c.class) != 3 || f.count(t, `SELECT count(*) FROM chat_messages WHERE body = 'Rendez-vous demain' AND sender_id = $1`, f.world.A.Professor.ID) != 3 {
		t.Errorf("messages %d", f.dmCount(t, c.class))
	}
	if f.count(t, `SELECT count(*) FROM chat_channels WHERE kind = 'dm' AND class_id = $1 AND last_message_id IS NOT NULL`, c.class) != 3 {
		t.Errorf("channels' last message")
	}
	if n := f.count(t, `SELECT count(*) FROM events WHERE type = 'chat.message' AND topic = $1`, "user:"+f.accountOf(t, c.ana).String()); n != 1 {
		t.Errorf("ana told %d times", n)
	}
	m := f.auditMeta(t, "chat.dm_bulk_sent")
	if strings.Contains(m, "Rendez-vous") || strings.Contains(m, c.driss.String()) == false || !strings.Contains(m, c.ana.String()) || strings.Contains(m, f.accountOf(t, c.ana).String()) {
		t.Errorf("audit %s", m)
	}
	// A replay stores nothing twice, is a 200 and gives the use back.
	rec = f.post(c.class, "message", req("k1", sel), f.world.ProfA)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"sent":0`) || !strings.Contains(rec.Body.String(), `"already":3`) || f.dmCount(t, c.class) != 3 {
		t.Errorf("replay %d %s", rec.Code, rec.Body)
	}
	// A partly new selection: the old ones are already, the new one is sent.
	rec = f.post(c.class, "message", req("k1", []uuid.UUID{c.ana, c.chaima}), f.world.ProfA)
	if rec.Code != 201 || !strings.Contains(rec.Body.String(), `"sent":1`) || !strings.Contains(rec.Body.String(), `"already":1`) {
		t.Errorf("partial replay %d %s", rec.Code, rec.Body)
	}
	if m := f.auditMeta(t, "chat.dm_bulk_sent"); strings.Contains(m, c.ana.String()) || !strings.Contains(m, c.chaima.String()) {
		t.Errorf("audit lists only who was sent to now: %s", m)
	}
	// Unavailable students are skipped and reported, the others get it.
	f.exec(t, `UPDATE class_members SET status = 'removed' WHERE id = $1`, c.driss)
	rec = f.post(c.class, "message", req("k2", []uuid.UUID{c.ana, c.driss, c.gina, c.pending}), f.world.ProfA)
	r := decode[students.MessageResult](t, rec)
	reasons := map[uuid.UUID]string{}
	for _, s := range r.Skipped {
		reasons[s.MemberID] = s.Reason
	}
	if rec.Code != 201 || r.Sent != 1 || len(r.Skipped) != 3 || reasons[c.driss] != "not_active" || reasons[c.gina] != "account_disabled" || reasons[c.pending] != "not_active" {
		t.Errorf("skips %d %+v", rec.Code, r)
	}
	// Nobody can receive it: 409 and nothing stored.
	before := f.dmCount(t, c.class)
	if rec := f.post(c.class, "message", req("k3", []uuid.UUID{c.driss, c.gina}), f.world.ProfA); rec.Code != 409 || !strings.Contains(rec.Body.String(), "no_recipients") || f.dmCount(t, c.class) != before {
		t.Errorf("no recipients: %d %s", rec.Code, rec.Body)
	}
	// Malformed and stranger selections: nothing sent.
	other := f.class(t)
	stranger := f.member(t, other, "Etranger", "active")
	for name, b := range map[string]string{
		"a stranger":   req("k4", []uuid.UUID{c.ana, stranger}),
		"no body":      body(sel, `"client_id":"k5","body":"  "`),
		"long body":    body(sel, `"client_id":"k6","body":"`+strings.Repeat("a", 2001)+`"`),
		"no client_id": body(sel, `"body":"x"`),
		"bad client":   body(sel, `"client_id":"a b","body":"x"`),
		"empty":        `{"client_id":"k7","body":"x","member_ids":[]}`,
	} {
		if rec := f.post(c.class, "message", b, f.world.ProfA); rec.Code != 400 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if f.dmCount(t, c.class) != before {
		t.Errorf("a refused request sent")
	}
	// DMs off: 403, nothing stored.
	f.exec(t, `UPDATE classes SET chat_dm_enabled = false WHERE id = $1`, c.class)
	if rec := f.post(c.class, "message", req("k8", sel), f.world.ProfA); rec.Code != 403 || !strings.Contains(rec.Body.String(), "chat_disabled") || f.dmCount(t, c.class) != before {
		t.Errorf("dms off: %d %s", rec.Code, rec.Body)
	}
}

func TestBulkMessageRateLimit(t *testing.T) {
	f := newFixture(t)
	class := f.class(t)
	m := f.member(t, class, "A", "active")
	send := func(key string) *httptest.ResponseRecorder {
		return f.post(class, "message", body([]uuid.UUID{m}, fmt.Sprintf(`"client_id":%q,"body":"x"`, key)), f.world.ProfA)
	}
	// A replay stores nothing and gives its use back: six sends of one key cost one use.
	for i := range 6 {
		if rec := send("same"); (i == 0 && rec.Code != 201) || (i > 0 && rec.Code != 200) {
			t.Fatalf("replay %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	// So four more new keys fit in the budget of five, the fifth does not.
	for i := range 4 {
		if rec := send(fmt.Sprintf("r%d", i)); rec.Code != 201 {
			t.Fatalf("send %d: %d %s", i, rec.Code, rec.Body)
		}
	}
	rec := send("r9")
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Errorf("sixth use: %d %v", rec.Code, rec.Header())
	}
	if f.dmCount(t, class) != 5 {
		t.Errorf("messages %d, want 5 (one per new key)", f.dmCount(t, class))
	}
}

// A bulk DM takes its topics in the order the events use: it neither
// deadlocks with transactions that emit to overlapping topics in sorted order
// (EmitEach, other bulk sends) nor loses an event.
func TestBulkMessageConcurrentEmit(t *testing.T) {
	f := newFixture(t)
	class := f.class(t)
	var ms []uuid.UUID
	var topics []string
	for i := range 20 {
		m := f.member(t, class, fmt.Sprintf("C%02d", i), "active")
		ms = append(ms, m)
		topics = append(topics, "user:"+f.accountOf(t, m).String())
	}
	topics = append(topics, "user:"+f.world.A.Professor.ID.String())
	const rounds = 15
	ctx := context.Background()
	actor := auth.Actor{AccountID: f.world.A.Professor.ID, Kind: db.RoleProfessor, ActiveOrgID: f.world.A.Org.ID}
	var wg sync.WaitGroup
	errs := make(chan string, 3*rounds)
	// The chat's bulk DM itself (the route's limiter would answer 429 to most
	// of these): the owner's sends of one text to the same 20 students.
	for w := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				err := db.InTx(ctx, f.api, actor.Scope(), func(tx pgx.Tx) error {
					q := dbq.New(tx)
					c, err := classes.Locked(ctx, q, actor, class)
					if err != nil {
						return err
					}
					ts, err := q.StudentsBulkTargets(ctx, dbq.StudentsBulkTargetsParams{OrgID: c.OrgID, ClassID: c.ID, Ids: ms})
					if err != nil {
						return err
					}
					res, err := f.chat.BulkDM(ctx, q, actor, c, ts, fmt.Sprintf("w%d-%d", w, i), "x")
					if err == nil && res.Sent != len(ms) {
						err = fmt.Errorf("sent %d of %d", res.Sent, len(ms))
					}
					return err
				})
				if err != nil {
					errs <- "bulk: " + err.Error()
				}
			}
		}()
	}
	// Another multi-topic emitter over the same topics, sorted as EmitEach sorts.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range rounds * 3 {
			err := db.InTx(ctx, f.api, db.Scope{}, func(tx pgx.Tx) error {
				return realtime.EmitEach(ctx, dbq.New(tx), topics, "test.noise", nil)
			})
			if err != nil {
				errs <- "emit: " + err.Error()
			}
		}
	}()
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

// 100 recipients in one request: all stored, in a bounded time.
func TestBulkMessageMany(t *testing.T) {
	f := newFixture(t)
	class := f.class(t)
	var ms []uuid.UUID
	for i := range students.MaxMessage {
		ms = append(ms, f.member(t, class, fmt.Sprintf("E%03d", i), "active"))
	}
	t0 := time.Now()
	rec := f.post(class, "message", body(ms, `"client_id":"big","body":"Bonjour"`), f.world.ProfA)
	d := time.Since(t0)
	if rec.Code != 201 || f.dmCount(t, class) != students.MaxMessage {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	t.Logf("100 recipients: %v", d)
	if d > 10*time.Second {
		t.Errorf("took %v", d)
	}
}

// Who may call: the owner only; reads and writes under a read-only class.
func TestStudentsAccess(t *testing.T) {
	f := newFixture(t)
	w := f.world
	c := f.cohort(t)
	sel := body([]uuid.UUID{c.ana}, "")
	calls := []struct{ method, path, body string }{
		{"GET", "", ""},
		{"POST", "/bulk/group", body([]uuid.UUID{c.ana}, fmt.Sprintf(`"group_id":%q`, c.td1))},
		{"POST", "/bulk/points", body([]uuid.UUID{c.ana}, `"client_id":"a","value":1`)},
		{"POST", "/bulk/mute", body([]uuid.UUID{c.ana}, `"muted":true`)},
		{"POST", "/bulk/remove", sel},
		{"POST", "/bulk/message", body([]uuid.UUID{c.ana}, `"client_id":"a","body":"x"`)},
	}
	path := func(p string) string { return fmt.Sprintf("/app/classes/%s/students%s", c.class, p) }
	for _, call := range calls {
		for _, tc := range []struct {
			who  string
			c    *http.Cookie
			want []int
		}{
			{"anonymous", nil, []int{401}},
			{"another org's professor", w.ProfB, []int{404}},
			{"a student", w.StudentAC, []int{403}},
			{"the platform admin", w.AdminC, []int{403}},
		} {
			rec := authztest.Request(f.h, call.method, path(call.path), call.body, tc.c)
			if rec.Code != tc.want[0] || strings.Contains(rec.Body.String(), "L3 Algo") || strings.Contains(rec.Body.String(), "Chaima") {
				t.Errorf("%s %s as %s: %d %s", call.method, call.path, tc.who, rec.Code, rec.Body)
			}
		}
		// Another professor of the same org: not the owner.
		p2 := f.otherProfessor(t)
		if rec := authztest.Request(f.h, call.method, path(call.path), call.body, p2); rec.Code != 404 {
			t.Errorf("%s %s as a colleague: %d", call.method, call.path, rec.Code)
		}
		// Impersonation reads, never writes.
		rec := authztest.Request(f.h, call.method, path(call.path), call.body, w.ImpersonatingA)
		if call.method == "GET" && rec.Code != 200 || call.method == "POST" && rec.Code != 403 {
			t.Errorf("%s %s impersonated: %d %s", call.method, call.path, rec.Code, rec.Body)
		}
	}
	// Nothing changed by any refusal.
	if f.count(t, `SELECT count(*) FROM class_members WHERE id = $1 AND status = 'active' AND chat_muted_at IS NULL`, c.ana) != 1 || f.dmCount(t, c.class) != 0 || f.count(t, `SELECT count(*) FROM participation_marks WHERE member_id = $1`, c.ana) != 4 {
		t.Errorf("a refused call changed data")
	}
	authztest.RunIDOR(t, f.h, w.ProfB, []authztest.IDORCase{
		{Name: "list", Method: "GET", Path: path(""), Leak: "Chaima"},
		{Name: "remove", Method: "POST", Path: path("/bulk/remove"), Body: sel, Leak: "Chaima"},
	})
	// Unknown and malformed classes.
	for _, id := range []string{uuid.NewString(), "x"} {
		if rec := f.get(id, "", w.ProfA); rec.Code != 404 {
			t.Errorf("class %q: %d", id, rec.Code)
		}
		if rec := f.post(id, "remove", sel, w.ProfA); rec.Code != 404 {
			t.Errorf("class %q: %d", id, rec.Code)
		}
	}
	// A read-only (archived) class reads, refuses every write.
	f.exec(t, `UPDATE classes SET archived_at = now(), purge_at = now() + interval '30 days' WHERE id = $1`, c.class)
	if rec := f.get(c.class, "", w.ProfA); rec.Code != 200 {
		t.Errorf("archived read %d", rec.Code)
	}
	for _, call := range calls[1:] {
		if rec := authztest.Request(f.h, call.method, path(call.path), call.body, w.ProfA); rec.Code != 409 || !strings.Contains(rec.Body.String(), "class_read_only") {
			t.Errorf("archived %s: %d %s", call.path, rec.Code, rec.Body)
		}
	}
	if f.count(t, `SELECT count(*) FROM audit_log WHERE action LIKE '%bulk%' OR action IN ('class.members_moved', 'chat.members_muted')`) != 0 {
		t.Errorf("refusals were audited")
	}
	_ = db.NewID
}
