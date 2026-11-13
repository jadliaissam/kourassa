package classes_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

type details struct {
	Member struct {
		MemberID           uuid.UUID `json:"member_id"`
		Name               string
		Email              string
		InstitutionalID    *string `json:"institutional_id"`
		InstitutionalIDOK  bool    `json:"institutional_id_confirmed"`
		InstitutionalEmail *string `json:"institutional_email"`
		RosterMatched      bool    `json:"roster_matched"`
		Groups             []struct{ Name string }
	}
	Attendance struct {
		Rate    *float64
		Groups  []classes.GroupRate
		Records []classes.MemberRecord
	}
	Participation struct{ Plus, Minus, Net int }
	Note          *struct{ Body string }
}

// TestMemberDetails (M1-T20): identity, attendance with rates (closed
// sessions), participation totals and the private note; the note and the
// marks never reach the student (acceptance).
func TestMemberDetails(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	newClass := func(title string) uuid.UUID {
		return f.create(t, w.ProfA, body(title, f.course(t, w.ProfA, "Algo"), f.semA, "")).ID
	}
	class := newClass("L3")
	td1 := f.group(t, w.ProfA, class, "td", "TD1")
	tp1 := f.group(t, w.ProfA, class, "tp", "TD1") // the same name, another kind
	st := w.StudentA
	member := f.member(t, w.A.Org.ID, class, st.ID)
	ex := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.owner.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	ex(`INSERT INTO member_groups (member_id, group_id, class_id, org_id, kind) VALUES ($1, $2, $3, $4, 'td')`, member, td1.ID, class, w.A.Org.ID)
	ex(`INSERT INTO student_profiles (account_id, org_id, institutional_id, institutional_id_confirmed_at, institutional_email, institutional_email_verified_at)
		VALUES ($1, $2, 'R130045', now(), 'amina@uni.test', now())`, st.ID, w.A.Org.ID)
	session := func(status string, group *uuid.UUID, at time.Time) uuid.UUID {
		id := db.NewID()
		closed := any(nil)
		if status == "closed" {
			closed = at.Add(time.Hour)
		}
		ex(`INSERT INTO attendance_sessions (id, org_id, class_id, group_id, status, opened_at, ends_at, late_after_minutes, secret, created_by, closed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 10, decode(repeat('00', 32), 'hex'), $8, $9)`, id, w.A.Org.ID, class, group, status, at, at.Add(2*time.Hour), w.A.Professor.ID, closed)
		return id
	}
	record := func(session uuid.UUID, status, source string) {
		ex(`INSERT INTO attendance_records (session_id, member_id, class_id, org_id, status, source, correction_reason) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			session, member, class, w.A.Org.ID, status, source, map[bool]any{true: "Certificat", false: nil}[status == "excused"])
	}
	base := time.Now().Add(-72 * time.Hour)
	s1 := session("closed", &td1.ID, base)
	record(s1, "present", "qr")
	s2 := session("closed", nil, base.Add(24*time.Hour))
	record(s2, "absent", "auto_close")
	s3 := session("closed", &td1.ID, base.Add(48*time.Hour))
	record(s3, "excused", "manual")
	s5 := session("closed", &tp1.ID, base.Add(60*time.Hour))
	record(s5, "absent", "auto_close")
	s4 := session("open", &td1.ID, time.Now())
	record(s4, "present", "code")
	note := "secret-note-" + uuid.NewString()[:8]
	ex(`INSERT INTO participation_marks (id, org_id, class_id, member_id, value, tag, note, created_by) VALUES ($1, $2, $3, $4, 1, 'answer', $5, $6), ($7, $2, $3, $4, 1, NULL, NULL, $6), ($8, $2, $3, $4, -1, 'phone', NULL, $6)`,
		db.NewID(), w.A.Org.ID, class, member, "mark-"+note, w.A.Professor.ID, db.NewID(), db.NewID())

	path := "/app/classes/" + class.String() + "/members/" + member.String()
	d := decode[details](t, f.do("GET", path, "", w.ProfA))
	if d.Member.Name != "Student A" || *d.Member.InstitutionalID != "R130045" || !d.Member.InstitutionalIDOK || *d.Member.InstitutionalEmail != "amina@uni.test" ||
		d.Member.RosterMatched || len(d.Member.Groups) != 1 || d.Member.Groups[0].Name != "TD1" {
		t.Errorf("member: %+v", d.Member)
	}
	// Closed sessions: present (TD1), absent (whole class), excused (left
	// out); the open one does not count yet.
	// present (TD1), absent (whole class), excused (left out), absent (TP)
	// and the open one: 1 came of 3.
	if len(d.Attendance.Records) != 5 || d.Attendance.Records[0].SessionID != s4 || *d.Attendance.Rate != 0.333 {
		t.Errorf("attendance: %+v", d.Attendance)
	}
	// Per group, with the whole class's sessions (M1-T19); two groups named
	// alike stay apart.
	rates := map[uuid.UUID]*float64{}
	for _, g := range d.Attendance.Groups {
		rates[g.GroupID] = g.Rate
	}
	if len(rates) != 2 || *rates[td1.ID] != 0.5 || *rates[tp1.ID] != 0 {
		t.Errorf("group rates: %+v", d.Attendance.Groups)
	}
	if d.Participation.Plus != 2 || d.Participation.Minus != 1 || d.Participation.Net != 1 || d.Note != nil {
		t.Errorf("participation and note: %+v %+v", d.Participation, d.Note)
	}

	// The note: saved trimmed, read back, too long refused, empty deletes.
	if rec := f.do("PUT", path+"/note", `{"body":"  `+note+`  "}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("note: %d %s", rec.Code, rec.Body)
	}
	if d := decode[details](t, f.do("GET", path, "", w.ProfA)); d.Note == nil || d.Note.Body != note {
		t.Errorf("note read back: %+v", d.Note)
	}
	if rec := f.do("PUT", path+"/note", `{"body":"`+strings.Repeat("é", 2001)+`"}`, w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_note" {
		t.Errorf("long note: %d %s", rec.Code, rec.Body)
	}
	// Audited (M3-T19d): the member's id, never the text.
	if rec := f.do("PUT", path+"/note", `{"body":""}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("clear note: %d %s", rec.Code, rec.Body)
	}
	set, cleared := f.audits(t, "class.member_note_set"), f.audits(t, "class.member_note_cleared")
	if len(set) != 1 || len(cleared) != 1 || strings.Contains(set[0], note) || !strings.Contains(set[0], `"member"`) {
		t.Errorf("note audits: %v %v", set, cleared)
	}
	if rec := f.do("PUT", path+"/note", `{"body":"`+note+`"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("note again: %d %s", rec.Code, rec.Body)
	}

	// Acceptance: the student's routes never carry the note or the marks.
	for _, p := range []string{"/app/me/classes", "/app/me/classes/" + class.String()} {
		rec := f.do("GET", p, "", w.StudentAC)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), note) || strings.Contains(rec.Body.String(), "participation") {
			t.Errorf("student %s: %d %s", p, rec.Code, rec.Body)
		}
	}
	for _, r := range []struct{ method, path, body string }{{"GET", path, ""}, {"PUT", path + "/note", `{"body":"x"}`}} {
		if rec := f.do(r.method, r.path, r.body, w.StudentAC); rec.Code != http.StatusForbidden {
			t.Errorf("student %s: %d", r.method, rec.Code)
		}
	}

	// Access.
	if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d", rec.Code)
	}
	prof2, err := dbq.New(f.owner).CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleProfessor, Email: "p2@details.test", DisplayName: "P2"})
	if err != nil {
		t.Fatal(err)
	}
	ex(`INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, w.A.Org.ID, prof2.ID)
	s2c, _, err := f.authn.StartSession(ctx, prof2, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	p2 := &http.Cookie{Name: auth.CookieName, Value: s2c.Token}
	for _, r := range []struct{ method, path, body string }{{"GET", path, ""}, {"PUT", path + "/note", `{"body":"x"}`}} {
		if rec := f.do(r.method, r.path, r.body, p2); rec.Code != http.StatusNotFound {
			t.Errorf("same-org professor %s: %d", r.method, rec.Code)
		}
	}
	if rec := f.do("GET", "/app/classes/"+class.String()+"/members/"+uuid.NewString(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("unknown member: %d", rec.Code)
	}
	other := newClass("Other")
	if rec := f.do("GET", "/app/classes/"+other.String()+"/members/"+member.String(), "", w.ProfA); rec.Code != http.StatusNotFound {
		t.Errorf("member through another class: %d", rec.Code)
	}
	if rec := f.do("GET", path, "", w.ImpersonatingA); rec.Code != http.StatusOK {
		t.Errorf("impersonation read: %d", rec.Code)
	}
	if rec := f.do("PUT", path+"/note", `{"body":"x"}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation write: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", path+"/note", `{"body":""}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("delete note: %d", rec.Code)
	}
	if d := decode[details](t, f.do("GET", path, "", w.ProfA)); d.Note != nil {
		t.Errorf("deleted note: %+v", d.Note)
	}
}
