package labs_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/labs"
)

// liveMember signs up a student of org A, an active member of class (in
// group when not nil); it returns their cookie and member id.
func (f fixture) liveMember(t *testing.T, class uuid.UUID, group *uuid.UUID) (*http.Cookie, uuid.UUID) {
	t.Helper()
	id, member, token := uuid.New(), uuid.New(), "student-session-token-"+uuid.NewString()
	org := f.w.A.Org.ID
	f.exec(t, `INSERT INTO accounts (id, kind, org_id, email, display_name) VALUES ($1, 'student', $2, $3, 'Étudiant')`, id, org, id.String()+"@etu.test")
	f.exec(t, `INSERT INTO sessions (id, account_id, token_hash, expires_at, active_org_id) VALUES (gen_random_uuid(), $1, sha256($2::bytea), now() + interval '1 hour', $3)`, id, token, org)
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, org, class, id)
	if group != nil {
		f.exec(t, `INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, member, *group, class, org)
	}
	return &http.Cookie{Name: auth.CookieName, Value: token}, member
}

// record writes a member's attendance record in a session.
func (f fixture) record(t *testing.T, class, session, member uuid.UUID, status, source string) {
	t.Helper()
	f.exec(t, `INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source) VALUES ($1, $2, $3, $4, $5, $6)`,
		session, member, class, f.w.A.Org.ID, status, source)
}

func (f fixture) labState(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var state string
	if err := f.owner.QueryRow(context.Background(), `SELECT state FROM labs WHERE id = $1`, id).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func myLab(t *testing.T, f fixture, class, id uuid.UUID, c *http.Cookie) (int, labs.MyLab) {
	t.Helper()
	rec := f.do("GET", "/app/me/classes/"+class.String()+"/labs/"+id.String(), "", c)
	var v struct{ Lab labs.MyLab }
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	return rec.Code, v.Lab
}

// TestLiveLabs (M4-T03 acceptance): a live lab shows once its session has
// opened (to the session's group); its exercises show one by one as the
// professor releases them (never before: list count, lab page, files,
// saves); only a student checked in, marked present or late answers (a
// correction to present lets them in); the session's close, by the
// professor or the sweeper, closes the lab in its transaction.
func TestLiveLabs(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	ctx := context.Background()
	class, planned, open, _ := f.class(t, "LBRTDRTA")
	base := "/app/classes/" + class.String() + "/labs"
	sessions := "/app/classes/" + class.String() + "/attendance/sessions/"
	create := func(body string) labs.Lab {
		t.Helper()
		rec := f.do("POST", base, body, w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
		return lab(t, rec)
	}
	put := func(c *http.Cookie, lid, eid uuid.UUID, rev int) (int, string) {
		t.Helper()
		rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+lid.String()+"/exercises/"+eid.String()+"/submission",
			fmt.Sprintf(`{"rev":%d,"text_md":"réponse %d","file_ids":[]}`, rev, rev), c)
		return rec.Code, errCode(rec)
	}

	// The sweeper's close: a live lab of the open session closes with it.
	swept := create(fmt.Sprintf(`{"title":"Direct balayé","kind":"live","session_id":%q}`, open))
	sweptOne := base + "/" + swept.ID.String()
	sweptEx := lab(t, f.do("POST", sweptOne+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	f.do("POST", sweptOne+"/exercises/"+sweptEx.String()+"/release", "", w.ProfA)
	if rec := f.do("POST", sweptOne+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open the swept lab: %d %s", rec.Code, rec.Body)
	}
	early, earlyID := f.liveMember(t, class, nil)
	f.record(t, class, open, earlyID, "present", "qr")
	if code, ecode := put(early, swept.ID, sweptEx, 0); code != http.StatusOK {
		t.Fatalf("a present student before the sweep: %d %s", code, ecode)
	}
	f.exec(t, `UPDATE attendance_sessions SET ends_at = now() - interval '1 minute' WHERE id = $1`, open)
	if err := f.att.CloseDue(ctx); err != nil {
		t.Fatal(err)
	}
	if s := f.labState(t, swept.ID); s != "closed" {
		t.Errorf("the sweeper's close left the lab %s", s)
	}
	if code, ecode := put(early, swept.ID, sweptEx, 1); code != http.StatusConflict || ecode != "lab_closed" {
		t.Errorf("a save after the sweep: %d %s", code, ecode)
	}
	var reason string
	if err := f.owner.QueryRow(ctx, `SELECT meta->>'reason' FROM audit_log WHERE action = 'lab.closed' AND target_id = $1 AND actor_id IS NULL`, swept.ID).Scan(&reason); err != nil || reason != "session" {
		t.Errorf("the sweep's lab.closed audit: %q %v", reason, err)
	}

	// A live lab opened while its session is planned: students do not see
	// it until the session opens.
	l := create(fmt.Sprintf(`{"title":"TP en direct","kind":"live","session_id":%q}`, planned))
	one := base + "/" + l.ID.String()
	ex1 := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 1","body_md":"Premier"}`, w.ProfA)).Items[0].ID
	ex2 := lab(t, f.do("POST", one+"/exercises", `{"title":"Ex 2","body_md":"Secret"}`, w.ProfA)).Items[1].ID
	hidden := f.upload(t, w.ProfA, "ex2.pdf", true)
	f.do("PUT", one+"/exercises/"+ex2.String()+"/file", fmt.Sprintf(`{"file_id":%q}`, hidden), w.ProfA)
	if rec := f.do("POST", one+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open while the session is planned: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("POST", one+"/exercises/"+ex1.String()+"/release", "", w.ProfA)
	if got := lab(t, rec); rec.Code != http.StatusOK || got.Items[0].ReleasedAt == nil || got.Items[1].ReleasedAt != nil {
		t.Fatalf("release: %d %s", rec.Code, rec.Body)
	}
	present, presentID := f.liveMember(t, class, nil)
	late, lateID := f.liveMember(t, class, nil)
	absent, absentID := f.liveMember(t, class, nil)
	excused, excusedID := f.liveMember(t, class, nil)
	none, _ := f.liveMember(t, class, nil)
	corrected, correctedID := f.liveMember(t, class, nil)
	if got := myLabs(t, f, class, present); len(got) != 1 || got[0].ID != swept.ID {
		t.Errorf("a live lab of a planned session listed (only the swept one shows): %+v", got)
	}
	if code, _ := myLab(t, f, class, l.ID, present); code != http.StatusNotFound {
		t.Errorf("a live lab of a planned session read: %d", code)
	}
	if code, ecode := put(present, l.ID, ex1, 0); code != http.StatusNotFound {
		t.Errorf("a save before the session opens: %d %s", code, ecode)
	}
	if rec := f.do("POST", sessions+planned.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open the session: %d %s", rec.Code, rec.Body)
	}
	f.record(t, class, planned, presentID, "present", "qr")
	f.record(t, class, planned, lateID, "late", "code")
	f.record(t, class, planned, absentID, "absent", "manual")
	f.record(t, class, planned, excusedID, "excused", "manual")
	f.record(t, class, planned, correctedID, "absent", "manual")

	// Only the released exercise: the list's count, the page, the files.
	if got := myLabs(t, f, class, present); len(got) != 2 || got[0].ID != l.ID || got[0].Kind != "live" || got[0].Exercises != 1 {
		t.Errorf("the list: %+v", got)
	}
	code, v := myLab(t, f, class, l.ID, present)
	if code != http.StatusOK || v.Kind != "live" || v.Present == nil || !*v.Present || len(v.Exercises) != 1 || v.Exercises[0].ID != ex1 {
		t.Errorf("the lab page: %d %+v", code, v)
	}
	if _, v := myLab(t, f, class, l.ID, absent); v.Present == nil || *v.Present {
		t.Errorf("an absent student's present: %v", v.Present)
	}
	if rec := f.do("GET", "/app/files/"+hidden.String(), "", present); rec.Code != http.StatusNotFound {
		t.Errorf("an unreleased exercise's file: %d", rec.Code)
	}
	if code, ecode := put(present, l.ID, ex2, 0); code != http.StatusNotFound || ecode != "not_found" {
		t.Errorf("a save to an unreleased exercise: %d %s", code, ecode)
	}

	// Presence: present and late answer; absent, excused and no record do not.
	for name, c := range map[string]*http.Cookie{"present": present, "late": late} {
		if code, ecode := put(c, l.ID, ex1, 0); code != http.StatusOK {
			t.Errorf("%s: %d %s", name, code, ecode)
		}
	}
	for name, c := range map[string]*http.Cookie{"absent": absent, "excused": excused, "no record": none, "absent before the correction": corrected} {
		if code, ecode := put(c, l.ID, ex1, 0); code != http.StatusForbidden || ecode != "not_present" {
			t.Errorf("%s: %d %s", name, code, ecode)
		}
	}
	// Marked present by a correction: they answer.
	if rec := f.do("PUT", sessions+planned.String()+"/records/"+correctedID.String(), `{"status":"present","reason":"Arrivé sans scanner"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("correction: %d %s", rec.Code, rec.Body)
	}
	if code, ecode := put(corrected, l.ID, ex1, 0); code != http.StatusOK {
		t.Errorf("after the correction: %d %s", code, ecode)
	}

	// The release's rules: once (no second audit), the owner only, a live lab only.
	if rec := f.do("POST", one+"/exercises/"+ex1.String()+"/release", "", w.ProfA); rec.Code != http.StatusOK || f.audits(t, "lab.exercise_released") != 2 {
		t.Errorf("released again: %d, %d audits", rec.Code, f.audits(t, "lab.exercise_released"))
	}
	if rec := f.do("POST", one+"/exercises/"+uuid.NewString()+"/release", "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown exercise: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/exercises/"+ex2.String()+"/release", "", f.colleague(t)); rec.Code != http.StatusNotFound {
		t.Errorf("a colleague releases: %d", rec.Code)
	}
	if rec := f.do("POST", one+"/exercises/"+ex2.String()+"/release", "", present); rec.Code != http.StatusForbidden {
		t.Errorf("a student releases: %d", rec.Code)
	}
	normal := create(`{"title":"À rendre","kind":"normal"}`)
	nex := lab(t, f.do("POST", base+"/"+normal.ID.String()+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	if rec := f.do("POST", base+"/"+normal.ID.String()+"/exercises/"+nex.String()+"/release", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_live" {
		t.Errorf("a normal lab's exercise: %d %s", rec.Code, errCode(rec))
	}
	if n := f.audits(t, "lab.exercise_released"); n != 2 {
		t.Errorf("release audits: %d", n)
	}
	// Released, the second exercise shows with its file and takes answers.
	if rec := f.do("POST", one+"/exercises/"+ex2.String()+"/release", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("release ex 2: %d %s", rec.Code, rec.Body)
	}
	if _, v := myLab(t, f, class, l.ID, present); len(v.Exercises) != 2 || v.Exercises[1].File == nil {
		t.Errorf("after the second release: %+v", v.Exercises)
	}
	if rec := f.do("GET", "/app/files/"+hidden.String(), "", present); rec.Code != http.StatusFound {
		t.Errorf("a released exercise's file: %d", rec.Code)
	}
	if code, ecode := put(present, l.ID, ex2, 0); code != http.StatusOK {
		t.Errorf("a save to the released exercise: %d %s", code, ecode)
	}

	// The professor closes the session: the lab closes with it, audited;
	// nothing is taken after, and nothing is released.
	if rec := f.do("POST", sessions+planned.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close the session: %d %s", rec.Code, rec.Body)
	}
	if s := f.labState(t, l.ID); s != "closed" {
		t.Errorf("the session's close left the lab %s", s)
	}
	if err := f.owner.QueryRow(ctx, `SELECT meta->>'reason' FROM audit_log WHERE action = 'lab.closed' AND target_id = $1 AND actor_id IS NULL`, l.ID).Scan(&reason); err != nil || reason != "session" {
		t.Errorf("the close's lab.closed audit: %q %v", reason, err)
	}
	if code, ecode := put(present, l.ID, ex1, 1); code != http.StatusConflict || ecode != "lab_closed" {
		t.Errorf("a save after the close: %d %s", code, ecode)
	}
	if code, v := myLab(t, f, class, l.ID, present); code != http.StatusOK || v.State != "closed" {
		t.Errorf("the closed lab stays readable: %d %s", code, v.State)
	}
	if rec := f.do("POST", one+"/exercises/"+ex1.String()+"/release", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "lab_closed" {
		t.Errorf("a release on a closed lab: %d %s", rec.Code, errCode(rec))
	}
	if n := f.audits(t, "lab.closed"); n != 2 {
		t.Errorf("lab.closed audits: %d", n)
	}
}

// TestLiveLabGroup (M4-T03): a live lab of a group's session shows only to
// that group's members.
func TestLiveLabGroup(t *testing.T) {
	f := filesFixture(t)
	w := f.w
	class, _, _, _ := f.class(t, "LBRTDGRP")
	td1, td2 := uuid.New(), uuid.New()
	f.exec(t, `INSERT INTO class_groups (id, org_id, class_id, kind, name) VALUES ($1, $3, $4, 'td', 'TD1'), ($2, $3, $4, 'td', 'TD2')`, td1, td2, w.A.Org.ID, class)
	session := uuid.New()
	f.exec(t, `INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by)
		VALUES ($1, $2, $3, $4, 'open', now(), now() + interval '2 hours', 10, decode(repeat('ab', 32), 'hex'), $5)`, session, w.A.Org.ID, class, td1, w.A.Professor.ID)
	base := "/app/classes/" + class.String() + "/labs"
	l := lab(t, f.do("POST", base, fmt.Sprintf(`{"title":"TD1 en direct","kind":"live","session_id":%q}`, session), w.ProfA))
	ex := lab(t, f.do("POST", base+"/"+l.ID.String()+"/exercises", `{"title":"Ex","body_md":""}`, w.ProfA)).Items[0].ID
	f.do("POST", base+"/"+l.ID.String()+"/exercises/"+ex.String()+"/release", "", w.ProfA)
	if rec := f.do("POST", base+"/"+l.ID.String()+"/open", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("open: %d %s", rec.Code, rec.Body)
	}
	in, inID := f.liveMember(t, class, &td1)
	out, outID := f.liveMember(t, class, &td2)
	// Even with a record (a correction's), another group's student does not see the lab.
	noGroup, _ := f.liveMember(t, class, nil)
	f.record(t, class, session, inID, "present", "qr")
	f.record(t, class, session, outID, "present", "manual")
	if got := myLabs(t, f, class, in); len(got) != 1 {
		t.Errorf("the group's member: %+v", got)
	}
	if code, v := myLab(t, f, class, l.ID, in); code != http.StatusOK || v.Present == nil || !*v.Present {
		t.Errorf("the group's member reads: %d %+v", code, v)
	}
	for name, c := range map[string]*http.Cookie{"another group": out, "no group": noGroup} {
		if got := myLabs(t, f, class, c); len(got) != 0 {
			t.Errorf("%s lists: %+v", name, got)
		}
		if code, _ := myLab(t, f, class, l.ID, c); code != http.StatusNotFound {
			t.Errorf("%s reads: %d", name, code)
		}
		rec := f.do("PUT", "/app/me/classes/"+class.String()+"/labs/"+l.ID.String()+"/exercises/"+ex.String()+"/submission", `{"rev":0,"text_md":"x","file_ids":[]}`, c)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s saves: %d", name, rec.Code)
		}
	}
}
