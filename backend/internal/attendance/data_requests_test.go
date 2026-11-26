package attendance_test

// Staff requests for a student's data (DR-T01s): the professor's requests,
// the admin's decisions, the admin's export and deletion. Spec:
// docs/specs/data-rights.md "Staff requests (DR-T01s)".

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/datarights"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

type drAnswer struct {
	Request  datarights.AdminRequest   `json:"request"`
	Requests []datarights.AdminRequest `json:"requests"`
	Next     string                    `json:"next"`
}

// drStudent creates a student account of org (no membership) with a
// password, and signs her in.
func (f fixture) drStudent(t *testing.T, org uuid.UUID, name, password string) (uuid.UUID, string, *http.Cookie) {
	t.Helper()
	ctx := context.Background()
	q := dbq.New(f.owner)
	email := strings.ToLower(name) + "-" + uuid.NewString()[:8] + "@etu.test"
	acct, err := q.CreateAccount(ctx, dbq.CreateAccountParams{ID: db.NewID(), Kind: db.RoleStudent, OrgID: &org, Email: email, DisplayName: name})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := f.authn.HashPassword(ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET password_hash = $2, locale = 'fr' WHERE id = $1`, acct.ID, hash); err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(ctx, acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return acct.ID, email, &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

func (f fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) ask(student uuid.UUID, kind, reason string, c *http.Cookie) *httptest.ResponseRecorder {
	return f.do("POST", "/app/data-requests", fmt.Sprintf(`{"student_id":%q,"kind":%q,"reason":%q}`, student, kind, reason), c)
}

func (f fixture) reauthAdmin(t *testing.T) {
	t.Helper()
	f.exec(t, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1 AND impersonator_id IS NULL`, f.world.Admin.ID)
}

func adminPath(org uuid.UUID, rest string) string { return "/app/admin/orgs/" + org.String() + rest }

func (f fixture) requestState(t *testing.T, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := f.owner.QueryRow(context.Background(), `SELECT state FROM student_data_requests WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// scopedCount counts the requests a scope sees (RLS).
func (f fixture) scopedCount(t *testing.T, s db.Scope) int {
	t.Helper()
	var n int
	s.ReadOnly = true
	if err := db.InTx(context.Background(), f.api, s, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT count(*) FROM student_data_requests`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	return n
}

// auditMeta is every meta of action's rows, as text.
func (f fixture) auditMeta(t *testing.T, action string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT coalesce(meta::text, '') FROM audit_log WHERE action = $1 ORDER BY at, id`, action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// TestDataRequests: who may ask for whom, one open per student and kind,
// the lists, withdraw, reject, RLS, IDOR across professors and orgs,
// impersonation, audit.
func TestDataRequests(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	prof := w.A.Professor.ID
	class, _, _ := f.class(t, 0, 0)
	_, memberID := f.namedStudent(t, class, uuid.Nil, "active", "Class Student")
	classStudent := f.accountOf(t, memberID)
	_, pendingID := f.namedStudent(t, class, uuid.Nil, "pending", "Pending Student")
	pending := f.accountOf(t, pendingID)
	projStudent, _, _ := f.drStudent(t, w.A.Org.ID, "Proj", "motdepasse-proj")
	phdStudent, _, _ := f.drStudent(t, w.A.Org.ID, "Phd", "motdepasse-phd")
	stranger, _, _ := f.drStudent(t, w.A.Org.ID, "Stranger", "motdepasse-x")
	foreign, _, _ := f.drStudent(t, w.B.Org.ID, "Foreign", "motdepasse-y")
	project := uuid.New()
	f.exec(t, `INSERT INTO projects (id, org_id, supervisor_id, title, kind) VALUES ($1, $2, $3, 'PFE', 'pfe')`, project, w.A.Org.ID, prof)
	f.exec(t, `INSERT INTO project_students (project_id, org_id, account_id) VALUES ($1, $2, $3)`, project, w.A.Org.ID, projStudent)
	f.exec(t, `INSERT INTO phd_records (id, org_id, supervisor_id, student_id, title, enrollment_year) VALUES ($1, $2, $3, $4, 'Thèse', 2025)`,
		uuid.New(), w.A.Org.ID, prof, phdStudent)
	two := f.otherProfessor(t)
	var twoID uuid.UUID
	if err := f.owner.QueryRow(ctx, `SELECT account_id FROM sessions WHERE token_hash = sha256($1::bytea)`, two.Value).Scan(&twoID); err != nil {
		t.Fatal(err)
	}

	created := map[string]uuid.UUID{}
	for _, c := range []struct {
		name    string
		student uuid.UUID
		kind    string
	}{{"class export", classStudent, "export"}, {"class deletion", classStudent, "deletion"}, {"project export", projStudent, "export"}, {"phd deletion", phdStudent, "deletion"}} {
		rec := f.ask(c.student, c.kind, "  Demande du conseil REASON-SECRET\nligne 2  ", w.ProfA)
		if rec.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		var b struct{ Request datarights.Request }
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatal(err)
		}
		if b.Request.State != "open" || b.Request.Kind != c.kind || b.Request.Student.ID != c.student || b.Request.Reason != "Demande du conseil REASON-SECRET\nligne 2" {
			t.Errorf("%s: %+v", c.name, b.Request)
		}
		created[c.name] = b.Request.ID
	}
	refused := []struct {
		name    string
		student string
		kind    string
		reason  string
		c       *http.Cookie
		status  int
		code    string
	}{
		{"open again", classStudent.String(), "export", "encore", w.ProfA, http.StatusConflict, "request_open"},
		{"another professor, same student", classStudent.String(), "export", "x", two, http.StatusNotFound, "not_found"},
		{"a pending member", pending.String(), "export", "x", w.ProfA, http.StatusNotFound, "not_found"},
		{"no relation", stranger.String(), "export", "x", w.ProfA, http.StatusNotFound, "not_found"},
		{"another org's student", foreign.String(), "export", "x", w.ProfA, http.StatusNotFound, "not_found"},
		{"professor B for A's student", classStudent.String(), "export", "x", w.ProfB, http.StatusNotFound, "not_found"},
		{"a professor's id", prof.String(), "export", "x", w.ProfA, http.StatusNotFound, "not_found"},
		{"malformed id", "nope", "export", "x", w.ProfA, http.StatusNotFound, "not_found"},
		{"bad kind", classStudent.String(), "purge", "x", w.ProfA, http.StatusBadRequest, "invalid_kind"},
		{"empty reason", classStudent.String(), "export", "   ", w.ProfA, http.StatusBadRequest, "invalid_reason"},
		{"long reason", classStudent.String(), "export", strings.Repeat("é", 501), w.ProfA, http.StatusBadRequest, "invalid_reason"},
		{"control character", classStudent.String(), "export", "a\x07b", w.ProfA, http.StatusBadRequest, "invalid_reason"},
		{"impersonation", projStudent.String(), "deletion", "x", w.ImpersonatingA, http.StatusForbidden, "read_only_impersonation"},
		{"a student", classStudent.String(), "export", "x", w.StudentAC, http.StatusForbidden, "forbidden"},
		{"the admin", classStudent.String(), "export", "x", w.AdminC, http.StatusForbidden, "forbidden"},
	}
	for _, c := range refused {
		w.EnsureImpersonation(t)
		body, _ := json.Marshal(map[string]string{"student_id": c.student, "kind": c.kind, "reason": c.reason})
		rec := f.do("POST", "/app/data-requests", string(body), c.c)
		if rec.Code != c.status || errCode(rec) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, c.code)
		}
	}
	// A disabled account of theirs.
	_, disabledID := f.namedStudent(t, class, uuid.Nil, "active", "Disabled")
	disabled := f.accountOf(t, disabledID)
	f.exec(t, `UPDATE accounts SET status = 'disabled' WHERE id = $1`, disabled)
	if rec := f.ask(disabled, "export", "x", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "account_not_active" {
		t.Errorf("disabled: %d %s", rec.Code, rec.Body)
	}

	// The professor's list: newest first, paged, filtered by student.
	list := func(q string, c *http.Cookie) drAnswer {
		t.Helper()
		rec := f.do("GET", "/app/data-requests"+q, "", c)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", q, rec.Code, rec.Body)
		}
		return decode[drAnswer](t, rec)
	}
	all := list("", w.ProfA)
	if len(all.Requests) != 4 || all.Next != "" || all.Requests[0].ID != created["phd deletion"] {
		t.Fatalf("list: %+v", all)
	}
	if strings.Contains(fmt.Sprint(f.do("GET", "/app/data-requests", "", w.ProfA).Body), "requester") {
		t.Error("the professor's list names who decided or asked")
	}
	p1 := list("?limit=3", w.ProfA)
	p2 := list("?limit=3&before="+p1.Next, w.ProfA)
	if len(p1.Requests) != 3 || p1.Next == "" || len(p2.Requests) != 1 || p2.Next != "" || p2.Requests[0].ID != created["class export"] {
		t.Errorf("pages: %d %q %d %q", len(p1.Requests), p1.Next, len(p2.Requests), p2.Next)
	}
	if got := list("?student="+classStudent.String(), w.ProfA); len(got.Requests) != 2 {
		t.Errorf("by student: %d", len(got.Requests))
	}
	if got := list("", two); len(got.Requests) != 0 {
		t.Errorf("another professor sees %d", len(got.Requests))
	}
	if got := list("", w.ProfB); len(got.Requests) != 0 {
		t.Errorf("professor B sees %d", len(got.Requests))
	}
	w.EnsureImpersonation(t)
	if got := list("", w.ImpersonatingA); len(got.Requests) != 4 {
		t.Errorf("an impersonation reads %d", len(got.Requests))
	}
	for q, code := range map[string]string{"?limit=0": "bad_limit", "?limit=51": "bad_limit", "?before=x": "bad_cursor", "?student=x": "bad_student"} {
		if rec := f.do("GET", "/app/data-requests"+q, "", w.ProfA); rec.Code != http.StatusBadRequest || errCode(rec) != code {
			t.Errorf("%s: %d %s", q, rec.Code, rec.Body)
		}
	}

	// RLS: a professor's scope sees their own rows only; a student's none; the admin's the org's.
	for name, c := range map[string]struct {
		s    db.Scope
		want int
	}{
		"professor A":     {db.Scope{OrgID: w.A.Org.ID, AccountID: prof, Role: db.RoleProfessor}, 4},
		"another prof":    {db.Scope{OrgID: w.A.Org.ID, AccountID: twoID, Role: db.RoleProfessor}, 0},
		"a student":       {db.Scope{OrgID: w.A.Org.ID, AccountID: classStudent, Role: db.RoleStudent}, 0},
		"the admin":       {db.Scope{OrgID: w.A.Org.ID, AccountID: w.Admin.ID, Role: db.RolePlatformAdmin}, 4},
		"the admin, in B": {db.Scope{OrgID: w.B.Org.ID, AccountID: w.Admin.ID, Role: db.RolePlatformAdmin}, 0},
		"no role":         {db.Scope{OrgID: w.A.Org.ID}, 0},
	} {
		if n := f.scopedCount(t, c.s); n != c.want {
			t.Errorf("RLS %s: %d, want %d", name, n, c.want)
		}
	}
	// A professor's scope cannot insert a row for someone else.
	err := db.InTx(ctx, f.api, db.Scope{OrgID: w.A.Org.ID, AccountID: twoID, Role: db.RoleProfessor}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO student_data_requests (id, org_id, student_id, requested_by, kind, reason) VALUES ($1, $2, $3, $4, 'export', 'x')`,
			uuid.New(), w.A.Org.ID, stranger, prof)
		return err
	})
	if err == nil {
		t.Error("a professor inserted a request in another's name")
	}

	// IDOR: another professor of the org, another org's professor, the
	// admin through another org's path.
	victim := created["class export"]
	authztest.RunIDOR(t, f.h, two, []authztest.IDORCase{
		{Name: "withdraw another's", Method: "POST", Path: "/app/data-requests/" + victim.String() + "/withdraw", Leak: "REASON-SECRET"},
	})
	authztest.RunIDOR(t, f.h, w.ProfB, []authztest.IDORCase{
		{Name: "withdraw another org's", Method: "POST", Path: "/app/data-requests/" + victim.String() + "/withdraw", Leak: "REASON-SECRET"},
	})
	authztest.RunIDOR(t, f.h, w.AdminC, []authztest.IDORCase{
		{Name: "reject through B", Method: "POST", Path: adminPath(w.B.Org.ID, "/data-requests/"+victim.String()+"/reject"), Body: `{}`, Leak: "REASON-SECRET"},
		{Name: "student through B", Method: "GET", Path: adminPath(w.B.Org.ID, "/students/"+classStudent.String()+"/data-rights"), Leak: "Class Student"},
		{Name: "export through B", Method: "POST", Path: adminPath(w.B.Org.ID, "/students/"+classStudent.String()+"/export"), Leak: "Class Student"},
		{Name: "deletion through B", Method: "POST", Path: adminPath(w.B.Org.ID, "/students/"+classStudent.String()+"/deletion")},
		{Name: "cancel through B", Method: "DELETE", Path: adminPath(w.B.Org.ID, "/students/"+classStudent.String()+"/deletion")},
		{Name: "a professor as student", Method: "GET", Path: adminPath(w.A.Org.ID, "/students/"+prof.String()+"/data-rights")},
		{Name: "unknown org", Method: "GET", Path: adminPath(uuid.New(), "/data-requests")},
	})
	if got := f.requestState(t, victim); got != "open" {
		t.Errorf("after the IDOR attempts: %s", got)
	}

	// Withdraw.
	phd := created["phd deletion"]
	w.EnsureImpersonation(t)
	if rec := f.do("POST", "/app/data-requests/"+phd.String()+"/withdraw", "", w.ImpersonatingA); rec.Code != http.StatusForbidden || errCode(rec) != "read_only_impersonation" {
		t.Errorf("impersonation withdraws: %d %s", rec.Code, rec.Body)
	}
	rec := f.do("POST", "/app/data-requests/"+phd.String()+"/withdraw", "", w.ProfA)
	if rec.Code != http.StatusOK || decode[drAnswer](t, rec).Request.State != "withdrawn" {
		t.Errorf("withdraw: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", "/app/data-requests/"+phd.String()+"/withdraw", "", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "request_closed" {
		t.Errorf("withdraw twice: %d %s", rec.Code, rec.Body)
	}
	// Once withdrawn, a new one may be asked.
	if rec := f.ask(phdStudent, "deletion", "again", w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("ask after a withdrawal: %d %s", rec.Code, rec.Body)
	}

	// The admin's list.
	alist := func(org uuid.UUID, q string) drAnswer {
		t.Helper()
		rec := f.do("GET", adminPath(org, "/data-requests"+q), "", w.AdminC)
		if rec.Code != http.StatusOK {
			t.Fatalf("admin list %s: %d %s", q, rec.Code, rec.Body)
		}
		return decode[drAnswer](t, rec)
	}
	if got := alist(w.A.Org.ID, ""); len(got.Requests) != 5 || got.Requests[1].Requester.ID != prof || got.Requests[1].Student.Email == "" {
		t.Errorf("admin list: %+v", got.Requests)
	}
	if got := alist(w.A.Org.ID, "?state=open"); len(got.Requests) != 4 {
		t.Errorf("open: %d", len(got.Requests))
	}
	if got := alist(w.A.Org.ID, "?state=withdrawn&limit=1"); len(got.Requests) != 1 || got.Next != "" {
		t.Errorf("withdrawn: %+v", got)
	}
	if got := alist(w.B.Org.ID, ""); len(got.Requests) != 0 {
		t.Errorf("org B lists %d", len(got.Requests))
	}
	if rec := f.do("GET", adminPath(w.A.Org.ID, "/data-requests?state=done"), "", w.AdminC); rec.Code != http.StatusBadRequest || errCode(rec) != "bad_state" {
		t.Errorf("bad state: %d", rec.Code)
	}

	// Reject, with a note for the professor.
	proj := created["project export"]
	if rec := f.do("POST", adminPath(w.A.Org.ID, "/data-requests/"+proj.String()+"/reject"), `{"note":"a\u0000b"}`, w.AdminC); rec.Code != http.StatusBadRequest || errCode(rec) != "invalid_note" {
		t.Errorf("bad note: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("POST", adminPath(w.A.Org.ID, "/data-requests/"+proj.String()+"/reject"), `{"note":" Pas nécessaire NOTE-SECRET "}`, w.AdminC)
	if rec.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body)
	}
	if r := decode[drAnswer](t, rec).Request; r.State != "rejected" || r.DecisionNote == nil || *r.DecisionNote != "Pas nécessaire NOTE-SECRET" || r.DecidedAt == nil {
		t.Errorf("rejected: %+v", r)
	}
	if rec := f.do("POST", adminPath(w.A.Org.ID, "/data-requests/"+proj.String()+"/reject"), "", w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "request_closed" {
		t.Errorf("reject twice: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("POST", adminPath(w.A.Org.ID, "/data-requests/"+phd.String()+"/reject"), "", w.AdminC); rec.Code != http.StatusConflict {
		t.Errorf("reject a withdrawn one: %d %s", rec.Code, rec.Body)
	}
	bells := f.bells(t, prof, "data_request.decided")
	if len(bells) != 1 || bells[0]["request"] != proj.String() || bells[0]["state"] != "rejected" || bells[0]["kind"] != "export" || len(bells[0]) != 3 {
		t.Errorf("bell: %v", bells)
	}
	if got := list("?student="+projStudent.String(), w.ProfA); len(got.Requests) != 1 || got.Requests[0].DecisionNote == nil || got.Requests[0].State != "rejected" {
		t.Errorf("the professor sees the note: %+v", got.Requests)
	}

	// The admin's view of a student.
	rec = f.do("GET", adminPath(w.A.Org.ID, "/students/"+classStudent.String()+"/data-rights"), "", w.AdminC)
	var dr struct {
		Student  datarights.StudentDataRights `json:"student"`
		Requests []datarights.AdminRequest    `json:"requests"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &dr) != nil || dr.Student.Status != "active" || dr.Student.DeletionAt != nil || len(dr.Requests) != 2 {
		t.Errorf("data-rights: %d %s", rec.Code, rec.Body)
	}

	// Audit: ids and codes only.
	for action, n := range map[string]int{"student.data_request_created": 5, "student.data_request_withdrawn": 1, "student.data_request_rejected": 1} {
		metas := f.auditMeta(t, action)
		if len(metas) != n {
			t.Errorf("%s: %d rows, want %d", action, len(metas), n)
		}
		for _, m := range metas {
			if strings.Contains(m, "SECRET") || strings.Contains(m, "Student") {
				t.Errorf("%s meta holds text: %s", action, m)
			}
		}
	}
	if f.auditsIn(t, "student.data_request_created", w.A.Org.ID) != 5 {
		t.Error("created rows not in the org")
	}
}

// exportJSON reads data.json of an export zip, without generated_at.
func exportJSON(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	body := rec.Body.Bytes()
	z, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatalf("zip: %v (%d %s)", err, rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, zf := range z.File {
		if zf.Name != "data.json" {
			continue
		}
		r, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "generated_at")
		return m
	}
	t.Fatal("no data.json")
	return nil
}

// TestStaffExport: the admin downloads the same file as the student's own,
// after a re-authentication; the request is approved and audited.
func TestStaffExport(t *testing.T) {
	f := newFixture(t)
	w := f.world
	class, _, _ := f.class(t, 0, 0)
	her, memberID := f.namedStudent(t, class, uuid.Nil, "active", "Export Student")
	acct := f.accountOf(t, memberID)
	f.exec(t, `UPDATE class_members SET joined_at = now() WHERE id = $1`, memberID)
	rec := f.ask(acct, "export", "Le conseil REASON-SECRET", w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	req := decode[drAnswer](t, rec).Request.ID
	path := adminPath(w.A.Org.ID, "/students/"+acct.String()+"/export")

	if rec := f.do("POST", path, "", w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Errorf("without a re-authentication: %d %s", rec.Code, rec.Body)
	}
	if f.requestState(t, req) != "open" || f.audits(t, "student.data_exported") != 0 {
		t.Error("a refused export wrote")
	}
	for name, c := range map[string]*http.Cookie{"professor": w.ProfA, "student": her} {
		if rec := f.do("POST", path, "", c); rec.Code != http.StatusForbidden || errCode(rec) != "forbidden" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	w.EnsureImpersonation(t)
	if rec := f.do("POST", path, "", w.ImpersonatingA); rec.Code != http.StatusForbidden {
		t.Errorf("impersonation: %d %s", rec.Code, rec.Body)
	}

	own := f.do("GET", "/app/me/export", "", her)
	if own.Code != http.StatusOK {
		t.Fatalf("her export: %d", own.Code)
	}
	f.reauthAdmin(t)
	rec = f.do("POST", path, "", w.AdminC)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), `attachment; filename="kourassa-export-`) {
		t.Fatalf("admin export: %d %v", rec.Code, rec.Header())
	}
	mine, theirs := exportJSON(t, own), exportJSON(t, rec)
	if !reflect.DeepEqual(mine, theirs) {
		t.Errorf("the admin's file differs from hers:\n%v\n%v", mine, theirs)
	}
	// Decoded entries (the zip is deflated): data.json and every CSV.
	raw := rec.Body.Bytes()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	csvs := 0
	for _, zf := range z.File {
		r, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		if strings.HasSuffix(zf.Name, ".csv") {
			csvs++
		}
		if strings.Contains(string(b), "REASON-SECRET") {
			t.Errorf("the reason is in %s", zf.Name)
		}
	}
	if csvs < 4 {
		t.Errorf("only %d CSV entries read", csvs)
	}
	if f.requestState(t, req) != "approved" {
		t.Errorf("request: %s", f.requestState(t, req))
	}
	if b := f.bells(t, w.A.Professor.ID, "data_request.decided"); len(b) != 1 || b[0]["state"] != "approved" {
		t.Errorf("bell: %v", b)
	}
	var actor uuid.UUID
	var meta string
	if err := f.owner.QueryRow(context.Background(), `SELECT actor_id, meta::text FROM audit_log WHERE action = 'student.data_exported' AND target_id = $1 AND actor_id <> $1`, acct).Scan(&actor, &meta); err != nil || actor != w.Admin.ID || !strings.Contains(meta, `"by": "admin"`) {
		t.Errorf("audit: %v %s %v", actor, meta, err)
	}
	if f.audits(t, "student.data_request_approved") != 1 {
		t.Error("approval not audited")
	}
	// Spent: a second download needs a new re-authentication.
	if rec := f.do("POST", path, "", w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Errorf("second download: %d", rec.Code)
	}
	// A direct export with no request works too.
	f.reauthAdmin(t)
	if rec := f.do("POST", path, "", w.AdminC); rec.Code != http.StatusOK {
		t.Errorf("direct export: %d", rec.Code)
	}
	if rec := f.do("POST", adminPath(w.A.Org.ID, "/students/"+uuid.NewString()+"/export"), "", w.AdminC); rec.Code != http.StatusNotFound {
		t.Errorf("unknown student: %d", rec.Code)
	}
}

// TestStaffDeletion: the admin schedules a deletion (7 days, cancellable by
// the admin only), the overlap with the student's own, and the purge.
func TestStaffDeletion(t *testing.T) {
	f := newFixture(t)
	w := f.world
	ctx := context.Background()
	class, _, _ := f.class(t, 0, 0)
	const password = "motdepasse-salma"
	acct, email, her := f.drStudent(t, w.A.Org.ID, "Salma", password)
	member := uuid.New()
	f.exec(t, `INSERT INTO class_members (id, org_id, class_id, account_id, status) VALUES ($1, $2, $3, $4, 'active')`, member, w.A.Org.ID, class, acct)
	rec := f.ask(acct, "deletion", "Doublon REASON-SECRET", w.ProfA)
	if rec.Code != http.StatusCreated {
		t.Fatalf("ask: %d %s", rec.Code, rec.Body)
	}
	req := decode[drAnswer](t, rec).Request.ID
	path := adminPath(w.A.Org.ID, "/students/"+acct.String()+"/deletion")
	account := func() (status string, source *string, at *time.Time) {
		t.Helper()
		if err := f.owner.QueryRow(ctx, `SELECT status, deletion_source, deletion_requested_at FROM accounts WHERE id = $1`, acct).Scan(&status, &source, &at); err != nil {
			t.Fatal(err)
		}
		return
	}
	mails := func(template string) []string {
		t.Helper()
		rows, err := f.owner.Query(ctx, `SELECT payload::text FROM jobs WHERE payload->>'template' = $1 AND payload->>'to' = $2`, template, email)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				t.Fatal(err)
			}
			out = append(out, p)
		}
		return out
	}

	// The definers refuse any other caller.
	for name, s := range map[string]db.Scope{
		"a professor":      {OrgID: w.A.Org.ID, AccountID: w.A.Professor.ID, Role: db.RoleProfessor},
		"the admin in B":   {OrgID: w.B.Org.ID, AccountID: w.Admin.ID, Role: db.RolePlatformAdmin},
		"the student self": {OrgID: w.A.Org.ID, AccountID: acct, Role: db.RoleStudent},
	} {
		for _, fn := range []string{"app_schedule_staff_deletion", "app_cancel_staff_deletion"} {
			err := db.InTx(ctx, f.api, s, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, `SELECT `+fn+`($1, $2)`, w.A.Org.ID, acct)
				return err
			})
			if err == nil {
				t.Errorf("%s as %s: allowed", fn, name)
			}
		}
	}

	if rec := f.do("POST", path, "", w.AdminC); rec.Code != http.StatusForbidden || errCode(rec) != "reauth_required" {
		t.Errorf("without a re-authentication: %d %s", rec.Code, rec.Body)
	}
	if st, _, _ := account(); st != "active" {
		t.Fatalf("a refused deletion froze the account: %s", st)
	}
	// A reset link she already had: the scheduling spends it.
	f.exec(t, `INSERT INTO password_resets (id, account_id, token_hash, expires_at) VALUES ($1, $2, sha256('tok-early'::bytea), now() + interval '30 minutes')`, uuid.New(), acct)
	f.reauthAdmin(t)
	rec = f.do("POST", path, "", w.AdminC)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body)
	}
	var sched struct {
		DeletionAt time.Time `json:"deletion_at"`
		Previous   string    `json:"previous"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sched)
	st, src, at := account()
	if st != "pending_deletion" || src == nil || *src != "staff" || at == nil || sched.Previous != "active" || !sched.DeletionAt.Equal(at.Add(datarights.Grace)) {
		t.Fatalf("scheduled: %s %v %v %+v", st, src, at, sched)
	}
	if rec := f.do("GET", "/app/me/classes", "", her); rec.Code != http.StatusUnauthorized {
		t.Errorf("her session still works: %d", rec.Code)
	}
	var unspent int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM password_resets WHERE account_id = $1 AND used_at IS NULL`, acct).Scan(&unspent)
	if unspent != 0 {
		t.Errorf("her earlier reset link is still open: %d", unspent)
	}
	if f.requestState(t, req) != "approved" {
		t.Errorf("request: %s", f.requestState(t, req))
	}
	if b := f.bells(t, w.A.Professor.ID, "data_request.decided"); len(b) != 1 || b[0]["state"] != "approved" || b[0]["kind"] != "deletion" {
		t.Errorf("bell: %v", b)
	}
	if m := mails("account_deletion_scheduled"); len(m) != 1 || strings.Contains(m[0], "SECRET") || !strings.Contains(m[0], `"locale": "fr"`) || !strings.Contains(m[0], w.A.Org.Name) {
		t.Errorf("email: %v", m)
	}
	if len(mails("account_deletion_requested")) != 0 {
		t.Error("the student's own email was sent")
	}
	if f.audits(t, "student.deletion_scheduled") != 1 || f.audits(t, "student.data_request_approved") != 1 {
		t.Error("not audited")
	}
	f.reauthAdmin(t)
	if rec := f.do("POST", path, "", w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "deletion_scheduled" {
		t.Errorf("twice: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE sessions SET reauthenticated_at = NULL WHERE account_id = $1`, w.Admin.ID)

	// She cannot sign in, and neither a login nor a reset cancels it.
	if _, _, err := f.authn.Login(ctx, email, password, uuid.Nil, auth.Client{}); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("login during a staff deletion: %v", err)
	}
	var failed int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'auth.login_failed' AND target_id = $1 AND meta->>'reason' = 'deletion_scheduled'`, acct).Scan(&failed)
	if failed != 1 {
		t.Errorf("login failure audit: %d", failed)
	}
	pub := http.NewServeMux()
	preg := authz.NewRegistry(pub, f.authn)
	preg.Handle("POST /public/password/forgot", authz.Public, f.authn.HandleForgot)
	preg.Handle("POST /public/password/reset", authz.Public, f.authn.HandleReset)
	if rec := authztest.Request(pub, "POST", "/public/password/forgot", fmt.Sprintf(`{"email":%q}`, email), nil); rec.Code != http.StatusAccepted {
		t.Errorf("forgot: %d", rec.Code)
	}
	var links int
	_ = f.owner.QueryRow(ctx, `SELECT count(*) FROM password_resets WHERE account_id = $1 AND used_at IS NULL`, acct).Scan(&links)
	if links != 0 {
		t.Errorf("a reset link was sent: %d", links)
	}
	f.exec(t, `INSERT INTO password_resets (id, account_id, token_hash, expires_at) VALUES ($1, $2, sha256('tok-salma'::bytea), now() + interval '30 minutes')`, uuid.New(), acct)
	if rec := authztest.Request(pub, "POST", "/public/password/reset", `{"token":"tok-salma","password":"nouveau-motdepasse-1"}`, nil); rec.Code != http.StatusNotFound || errCode(rec) != "reset_not_found" {
		t.Errorf("reset with an earlier link: %d %s", rec.Code, rec.Body)
	}
	if st, src, _ := account(); st != "pending_deletion" || src == nil {
		t.Errorf("cancelled by the student: %s %v", st, src)
	}
	// A professor cannot ask for a deletion of a frozen account; an export yes.
	if rec := f.ask(acct, "deletion", "x", w.ProfA); rec.Code != http.StatusConflict || errCode(rec) != "deletion_pending" {
		t.Errorf("deletion of a frozen account: %d %s", rec.Code, rec.Body)
	}
	if rec := f.ask(acct, "export", "x", w.ProfA); rec.Code != http.StatusCreated {
		t.Errorf("export of a frozen account: %d %s", rec.Code, rec.Body)
	}
	rec = f.do("GET", adminPath(w.A.Org.ID, "/students/"+acct.String()+"/data-rights"), "", w.AdminC)
	var dr struct {
		Student datarights.StudentDataRights `json:"student"`
	}
	if json.Unmarshal(rec.Body.Bytes(), &dr) != nil || dr.Student.DeletionBy == nil || *dr.Student.DeletionBy != "staff" || dr.Student.DeletionAt == nil {
		t.Errorf("data-rights: %s", rec.Body)
	}

	// Only the admin cancels; no re-authentication needed.
	if rec := f.do("DELETE", path, "", w.ProfA); rec.Code != http.StatusForbidden {
		t.Errorf("a professor cancels: %d", rec.Code)
	}
	type cancelled struct {
		Status     string  `json:"status"`
		DeletionBy *string `json:"deletion_by"`
	}
	rec = f.do("DELETE", path, "", w.AdminC)
	if c := decode[cancelled](t, rec); rec.Code != http.StatusOK || c.Status != "active" || c.DeletionBy != nil {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}
	if st, src, at := account(); st != "active" || src != nil || at != nil {
		t.Errorf("after the cancel: %s %v %v", st, src, at)
	}
	if f.requestState(t, req) != "cancelled" {
		t.Errorf("request: %s", f.requestState(t, req))
	}
	if b := f.bells(t, w.A.Professor.ID, "data_request.decided"); len(b) != 2 || b[1]["state"] != "cancelled" {
		t.Errorf("bells: %v", b)
	}
	if m := mails("account_deletion_cancelled"); len(m) != 1 || strings.Contains(m[0], "SECRET") || strings.Contains(m[0], `"date"`) {
		t.Errorf("cancel email: %v", m)
	}
	var by string
	_ = f.owner.QueryRow(ctx, `SELECT meta->>'by' FROM audit_log WHERE action = 'student.deletion_cancelled' AND target_id = $1`, acct).Scan(&by)
	if by != "admin" {
		t.Errorf("cancel audit: %q", by)
	}
	if rec := f.do("DELETE", path, "", w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "no_deletion" {
		t.Errorf("cancel twice: %d %s", rec.Code, rec.Body)
	}

	// Overlap: her own deletion pending, then the staff takes it over.
	sess, _, err := f.authn.Login(ctx, email, password, uuid.Nil, auth.Client{})
	if err != nil {
		t.Fatalf("login after the cancel: %v", err)
	}
	her = &http.Cookie{Name: auth.CookieName, Value: sess.Token}
	f.exec(t, `UPDATE sessions SET reauthenticated_at = now() WHERE account_id = $1`, acct)
	if rec := f.do("POST", "/app/me/deletion", fmt.Sprintf(`{"confirm":%q}`, email), her); rec.Code != http.StatusAccepted {
		t.Fatalf("her own deletion: %d %s", rec.Code, rec.Body)
	}
	_, _, own := account()
	if rec := f.do("DELETE", path, "", w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "not_staff_deletion" {
		t.Errorf("cancel her own: %d %s", rec.Code, rec.Body)
	}
	f.reauthAdmin(t)
	rec = f.do("POST", path, "", w.AdminC)
	_ = json.Unmarshal(rec.Body.Bytes(), &sched)
	st, src, at = account()
	if rec.Code != http.StatusAccepted || sched.Previous != "self" || st != "pending_deletion" || src == nil || *src != "staff_over_self" || at == nil || !at.Equal(*own) {
		t.Fatalf("takeover: %d %s; %s %v %v (own %v)", rec.Code, rec.Body, st, src, at, own)
	}
	if _, _, err := f.authn.Login(ctx, email, password, uuid.Nil, auth.Client{}); err == nil {
		t.Error("a login cancelled the taken-over deletion")
	}
	// The admin withdraws the takeover: her own deletion is pending again,
	// on its date, and signing in cancels it as before.
	rec = f.do("DELETE", path, "", w.AdminC)
	if c := decode[cancelled](t, rec); rec.Code != http.StatusOK || c.Status != "pending_deletion" || c.DeletionBy == nil || *c.DeletionBy != "student" {
		t.Fatalf("withdraw the takeover: %d %s", rec.Code, rec.Body)
	}
	if st, src, at := account(); st != "pending_deletion" || src != nil || at == nil || !at.Equal(*own) {
		t.Errorf("after the withdrawal: %s %v %v (own %v)", st, src, at, own)
	}
	if m := mails("account_deletion_cancelled"); len(m) != 2 || !strings.Contains(m[1], `"date"`) {
		t.Errorf("withdrawal email: %v", m)
	}
	var restored string
	_ = f.owner.QueryRow(ctx, `SELECT meta->>'restored' FROM audit_log WHERE action = 'student.deletion_cancelled' AND target_id = $1 AND meta ? 'restored'`, acct).Scan(&restored)
	if restored != "self" {
		t.Errorf("withdrawal audit: %q", restored)
	}
	if _, _, err := f.authn.Login(ctx, email, password, uuid.Nil, auth.Client{}); err != nil {
		t.Fatalf("her login after the withdrawal: %v", err)
	}
	if st, _, _ := account(); st != "active" {
		t.Errorf("her login did not cancel her own deletion: %s", st)
	}
	f.reauthAdmin(t)
	if rec := f.do("POST", path, "", w.AdminC); rec.Code != http.StatusAccepted {
		t.Fatalf("schedule again: %d %s", rec.Code, rec.Body)
	}

	// Past the 7 days the admin can no longer cancel; the sweeper purges it
	// and the requests about her go with her.
	f.exec(t, `UPDATE accounts SET deletion_requested_at = now() - interval '7 days 2 minutes' WHERE id = $1`, acct)
	if rec := f.do("DELETE", path, "", w.AdminC); rec.Code != http.StatusConflict || errCode(rec) != "deletion_due" {
		t.Errorf("late cancel: %d %s", rec.Code, rec.Body)
	}
	if err := datarights.New(f.api, datarights.Config{Store: &deletedStore{}}).PurgeDue(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE id = $1`, acct).Scan(&left); err != nil || left != 0 {
		t.Fatalf("not purged: %d %v", left, err)
	}
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM student_data_requests WHERE student_id = $1`, acct).Scan(&left); err != nil || left != 0 {
		t.Errorf("her requests stay: %d %v", left, err)
	}
	if f.audits(t, "student.deleted") != 1 {
		t.Error("purge not audited")
	}

	// The source never outlives the frozen status, whoever changes it.
	other, _, _ := f.drStudent(t, w.A.Org.ID, "Other", "motdepasse-other")
	f.reauthAdmin(t)
	if rec := f.do("POST", adminPath(w.A.Org.ID, "/students/"+other.String()+"/deletion"), "", w.AdminC); rec.Code != http.StatusAccepted {
		t.Fatalf("schedule other: %d %s", rec.Code, rec.Body)
	}
	f.exec(t, `UPDATE accounts SET status = 'active', deletion_requested_at = NULL WHERE id = $1`, other)
	var source *string
	if err := f.owner.QueryRow(ctx, `SELECT deletion_source FROM accounts WHERE id = $1`, other).Scan(&source); err != nil || source != nil {
		t.Errorf("deletion_source kept after the status changed: %v %v", source, err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE accounts SET deletion_source = 'staff' WHERE id = $1`, other); err == nil {
		t.Error("deletion_source set on an active account")
	}
}
