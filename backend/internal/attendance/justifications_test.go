package attendance_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/attendance"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
)

// TestJustifications (M1-T21 acceptance): a student justifies only their
// own absent or late records; the professor approves (the record becomes
// excused, audited, the student emailed) or rejects (emailed; a new one may
// follow).
func TestJustifications(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	td2 := decode[struct{ Group struct{ ID uuid.UUID } }](t,
		f.do("POST", "/app/classes/"+class.String()+"/groups", `{"kind":"td","name":"TD2"}`, w.ProfA)).Group.ID
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	badr, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	// Both turned their absence emails on (off by default, M7-T01d3);
	// Badr turns his off before the last decision.
	absenceEmails := func(on bool, members ...uuid.UUID) {
		t.Helper()
		if _, err := f.owner.Exec(context.Background(), `INSERT INTO notification_prefs (account_id, category, email)
			SELECT account_id, 'absence', $2 FROM class_members WHERE id = ANY($1)
			ON CONFLICT (account_id, category) DO UPDATE SET email = $2`, members, on); err != nil {
			t.Fatal(err)
		}
	}
	absenceEmails(true, aminaID, badrID)
	// The class lets its students be emailed about absences (off by
	// default, M7-T01d4); TestJustificationClassSwitch covers the default.
	if _, err := f.owner.Exec(context.Background(), `UPDATE classes SET email_absence = true WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	base := f.clock.now()
	closeIt := func(id uuid.UUID) {
		if rec := f.do("POST", sessionsPath(class)+"/"+id.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("close: %d", rec.Code)
		}
	}
	// s1: both absent. s2: Amina present. s3: TD2's (neither has a record).
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	closeIt(s1.ID)
	f.clock.set(base.Add(time.Hour))
	s2 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	f.checkIn(amina, s2.ID, "code", f.code(t, class, s2.ID).Code.Code)
	closeIt(s2.ID)
	s3 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td2))
	closeIt(s3.ID)

	mine := "/app/me/classes/" + class.String() + "/justifications"
	justify := func(c *http.Cookie, session uuid.UUID, body string) (int, string) {
		rec := f.do("POST", mine, fmt.Sprintf(`{"session_id":%q%s}`, session, body), c)
		return rec.Code, errCode(rec)
	}
	list := decode[struct{ Records []attendance.MyJustifiable }](t, f.do("GET", mine, "", amina)).Records
	if len(list) != 1 || list[0].SessionID != s1.ID || list[0].Status != "absent" || list[0].Justification != nil {
		t.Fatalf("Amina's justifiable records: %+v", list)
	}
	if code, e := justify(amina, s1.ID, `,"note":" Malade, certificat à suivre "`); code != http.StatusCreated {
		t.Fatalf("justify: %d %s", code, e)
	}
	for name, tc := range map[string]struct {
		c       *http.Cookie
		session uuid.UUID
		body    string
		code    int
		err     string
	}{
		"twice":             {amina, s1.ID, `,"note":"encore"`, 409, "justification_pending"},
		"a present record":  {amina, s2.ID, `,"note":"x"`, 409, "not_justifiable"},
		"no record (TD2's)": {amina, s3.ID, `,"note":"x"`, 404, "not_found"},
		"empty":             {amina, s1.ID, `,"note":"   "`, 400, "empty_justification"},
		"a file not theirs": {amina, s1.ID, `,"file_id":"` + uuid.NewString() + `"`, 503, "files_not_configured"},
		"a professor":       {w.ProfA, s1.ID, `,"note":"x"`, 403, "forbidden"},
		"too long":          {badr, s1.ID, `,"note":"` + strings.Repeat("é", 1001) + `"`, 400, "invalid_note"},
	} {
		if code, e := justify(tc.c, tc.session, tc.body); code != tc.code || (tc.err != "" && e != tc.err) {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}

	// The professor's list: Amina's, pending.
	path := "/app/classes/" + class.String() + "/justifications"
	js := decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path, "", w.ProfA)).Justifications
	if len(js) != 1 || js[0].MemberID != aminaID || js[0].Status != "pending" || *js[0].Note != "Malade, certificat à suivre" || js[0].RecordStatus != "absent" {
		t.Fatalf("professor's list: %+v", js)
	}
	jid := js[0].ID
	// An impersonating admin sees that it exists, not the note (health data).
	ij := decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path, "", w.ImpersonatingA)).Justifications
	if len(ij) != 1 || ij[0].Note != nil || ij[0].FileURL != nil {
		t.Errorf("impersonated list: %+v", ij)
	}
	if rec := f.do("POST", path+"/"+jid.String()+"/approve", `{}`, w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/"+jid.String()+"/approve", `{}`, f.otherProfessor(t)); rec.Code != http.StatusNotFound {
		t.Errorf("same-org professor: %d", rec.Code)
	}
	if rec := f.do("POST", path+"/"+jid.String()+"/approve", `{}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	var status, reason string
	if err := f.owner.QueryRow(context.Background(), `SELECT status, correction_reason FROM attendance_records WHERE session_id = $1 AND member_id = $2`, s1.ID, aminaID).
		Scan(&status, &reason); err != nil || status != "excused" || reason != "Justificatif accepté" {
		t.Errorf("approved record: %s %q %v", status, reason, err)
	}
	// By session (the session's page): s1 holds Amina's, decided; s2 none.
	if js := decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path+"?session_id="+s1.ID.String(), "", w.ProfA)).Justifications; len(js) != 1 || js[0].Status != "approved" {
		t.Errorf("s1's justifications: %+v", js)
	}
	if js := decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path+"?session_id="+s2.ID.String(), "", w.ProfA)).Justifications; len(js) != 0 {
		t.Errorf("s2's justifications: %+v", js)
	}
	if rec := f.do("GET", path+"?session_id=x", "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_session" {
		t.Errorf("a bad session id: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "attendance.justification_approved"); n != 1 {
		t.Errorf("audit: %d", n)
	}
	if rec := f.do("POST", path+"/"+jid.String()+"/reject", `{}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "justification_decided" {
		t.Errorf("decide twice: %d %s", rec.Code, rec.Body)
	}

	// Badr: rejected with a note (record stays absent), then a new one.
	if code, e := justify(badr, s1.ID, `,"note":"Panne de bus"`); code != http.StatusCreated {
		t.Fatalf("Badr: %d %s", code, e)
	}
	js = decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path+"?status=pending", "", w.ProfA)).Justifications
	if len(js) != 1 || js[0].MemberID != badrID {
		t.Fatalf("pending: %+v", js)
	}
	if rec := f.do("POST", path+"/"+js[0].ID.String()+"/reject", `{"note":"Pas de justificatif officiel"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body)
	}
	if n := f.audits(t, "attendance.justification_rejected"); n != 1 {
		t.Errorf("rejection audits: %d", n)
	}
	if err := f.owner.QueryRow(context.Background(), `SELECT status FROM attendance_records WHERE session_id = $1 AND member_id = $2`, s1.ID, badrID).Scan(&status); err != nil || status != "absent" {
		t.Errorf("rejected record: %s %v", status, err)
	}
	bl := decode[struct{ Records []attendance.MyJustifiable }](t, f.do("GET", mine, "", badr)).Records
	// Badr missed s1 and s2 (newest first); s1 carries the rejection.
	if len(bl) != 2 || bl[1].SessionID != s1.ID || bl[1].Justification == nil || bl[1].Justification.Status != "rejected" ||
		*bl[1].Justification.DecisionNote != "Pas de justificatif officiel" || bl[0].Justification != nil {
		t.Errorf("Badr's list after the rejection: %+v", bl)
	}
	if code, e := justify(badr, s1.ID, `,"note":"Attestation de la RATP"`); code != http.StatusCreated {
		t.Errorf("a new one after a rejection: %d %s", code, e)
	}
	// The professor marks Badr present meanwhile: approving would overwrite
	// it (409); rejecting is still possible.
	js = decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path+"?status=pending", "", w.ProfA)).Justifications
	if len(js) != 1 {
		t.Fatalf("pending again: %+v", js)
	}
	if rec := f.correct(class, s1.ID, badrID, `{"status":"present","reason":"Erreur de saisie"}`, w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("correct: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", path+"/"+js[0].ID.String()+"/approve", `{}`, w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "not_justifiable" {
		t.Errorf("approve a corrected record: %d %s", rec.Code, rec.Body)
	}
	absenceEmails(false, badrID)
	if rec := f.do("POST", path+"/"+js[0].ID.String()+"/reject", `{}`, w.ProfA); rec.Code != http.StatusOK {
		t.Errorf("reject a corrected record: %d %s", rec.Code, rec.Body)
	}
	// A read-only class takes no new justification (Badr's s2 absence);
	// each reset gives writes back.
	ctx := context.Background()
	for _, tc := range []struct{ set, reset string }{
		{`UPDATE classes SET archived_at = now() WHERE id = $1`, `UPDATE classes SET archived_at = NULL WHERE id = $1`},
		{`UPDATE orgs SET archived_at = now() WHERE id = (SELECT org_id FROM classes WHERE id = $1)`,
			`UPDATE orgs SET archived_at = NULL WHERE id = (SELECT org_id FROM classes WHERE id = $1)`},
		{`UPDATE accounts SET status = 'disabled' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE accounts SET status = 'active' WHERE id = (SELECT owner_id FROM classes WHERE id = $1)`},
		{`UPDATE org_memberships SET status = 'disabled' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`,
			`UPDATE org_memberships SET status = 'active' WHERE professor_id = (SELECT owner_id FROM classes WHERE id = $1)`},
	} {
		if _, err := f.owner.Exec(ctx, tc.set, class); err != nil {
			t.Fatal(err)
		}
		if code, e := justify(badr, s2.ID, `,"note":"x"`); code != http.StatusConflict || e != "class_read_only" {
			t.Errorf("%s: %d %s", tc.set, code, e)
		}
		if _, err := f.owner.Exec(ctx, tc.reset, class); err != nil {
			t.Fatal(err)
		}
	}
	if code, e := justify(badr, s2.ID, `,"note":"Rendez-vous médical"`); code != http.StatusCreated {
		t.Errorf("after the resets: %d %s", code, e)
	}
	// The emails: approved to Amina, rejected (with the note) to Badr; not
	// the last rejection (Badr's switch off by then).
	var mails []string
	rows, err := f.owner.Query(context.Background(), `SELECT payload->>'template' || ':' || coalesce(payload->'data'->>'note', '') FROM jobs WHERE kind = 'send_email' AND payload->>'template' LIKE 'justification_%' ORDER BY created_at`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var m string
		_ = rows.Scan(&m)
		mails = append(mails, m)
	}
	if fmt.Sprint(mails) != "[justification_approved: justification_rejected:Pas de justificatif officiel]" {
		t.Errorf("emails: %v", mails)
	}

	// Access: Badr reads only his own; another org; a student on the professor's list.
	if strings.Contains(f.do("GET", mine, "", badr).Body.String(), aminaID.String()) {
		t.Error("Badr sees Amina's")
	}
	if rec := f.do("GET", path, "", w.ProfB); rec.Code != http.StatusNotFound {
		t.Errorf("other org: %d", rec.Code)
	}
	if rec := f.do("GET", path, "", amina); rec.Code != http.StatusForbidden {
		t.Errorf("student on the professor's list: %d", rec.Code)
	}
}

// TestJustificationClassSwitch (M7-T01d4): a justification decision is
// emailed only when the class's absence switch and the student's own are
// on (both off by default); the decision itself is unchanged.
func TestJustificationClassSwitch(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, td1, _ := f.class(t, 0, 0)
	amina, aminaID := f.namedStudent(t, class, td1, "active", "Amina")
	badr, badrID := f.namedStudent(t, class, td1, "active", "Badr")
	ctx := context.Background()
	if _, err := f.owner.Exec(ctx, `INSERT INTO notification_prefs (account_id, category, email)
		SELECT account_id, 'absence', true FROM class_members WHERE id = $1`, aminaID); err != nil {
		t.Fatal(err)
	}
	s1 := f.start(t, class, fmt.Sprintf(`{"group_id":%q}`, td1))
	if rec := f.do("POST", sessionsPath(class)+"/"+s1.ID.String()+"/close", "", w.ProfA); rec.Code != http.StatusOK {
		t.Fatalf("close: %d", rec.Code)
	}
	mine := "/app/me/classes/" + class.String() + "/justifications"
	path := "/app/classes/" + class.String() + "/justifications"
	pending := func(c *http.Cookie) uuid.UUID {
		t.Helper()
		if rec := f.do("POST", mine, fmt.Sprintf(`{"session_id":%q,"note":"Malade"}`, s1.ID), c); rec.Code != http.StatusCreated {
			t.Fatalf("justify: %d %s", rec.Code, rec.Body)
		}
		js := decode[struct{ Justifications []attendance.Justification }](t, f.do("GET", path+"?status=pending", "", w.ProfA)).Justifications
		if len(js) != 1 {
			t.Fatalf("pending: %+v", js)
		}
		return js[0].ID
	}
	decide := func(id uuid.UUID, op string) {
		t.Helper()
		if rec := f.do("POST", path+"/"+id.String()+"/"+op, `{}`, w.ProfA); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", op, rec.Code, rec.Body)
		}
	}
	mails := func() int {
		t.Helper()
		var n int
		if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'send_email' AND payload->>'template' LIKE 'justification_%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// The class's switch off, Amina's on: rejected, no email.
	decide(pending(amina), "reject")
	if n := mails(); n != 0 {
		t.Errorf("class off, student on: %d emails", n)
	}
	// The class's switch on, Badr's off: approved (excused), no email.
	if _, err := f.owner.Exec(ctx, `UPDATE classes SET email_absence = true WHERE id = $1`, class); err != nil {
		t.Fatal(err)
	}
	decide(pending(badr), "approve")
	if n := mails(); n != 0 {
		t.Errorf("class on, student off: %d emails", n)
	}
	var status string
	if err := f.owner.QueryRow(ctx, `SELECT status FROM attendance_records WHERE session_id = $1 AND member_id = $2`, s1.ID, badrID).Scan(&status); err != nil || status != "excused" {
		t.Errorf("Badr's record: %s %v", status, err)
	}
	// Both on: Amina's new one approved, one email.
	decide(pending(amina), "approve")
	if n := mails(); n != 1 {
		t.Errorf("both on: %d emails", n)
	}
}
