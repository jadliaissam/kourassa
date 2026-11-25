package phd_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/phd"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

type fixture struct {
	h     http.Handler
	owner *pgxpool.Pool
	api   *pgxpool.Pool
	world *authztest.World
	authn *auth.Service
	seq   int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)
	phd.New(api).Routes(reg)
	w := authztest.NewWorld(t, svc, owner)
	return &fixture{
		h:     mux,
		owner: owner,
		api:   api,
		world: w,
		authn: svc,
	}
}

func (f *fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func (f *fixture) login(t *testing.T, accountID uuid.UUID) *http.Cookie {
	t.Helper()
	acct, err := dbq.New(f.owner).GetAccount(context.Background(), accountID)
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := f.authn.StartSession(context.Background(), acct, auth.Client{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.CookieName, Value: sess.Token}
}

func (f *fixture) student(t *testing.T, org uuid.UUID, name, status, instID string) (uuid.UUID, *http.Cookie) {
	t.Helper()
	f.seq++
	id := db.NewID()
	email := fmt.Sprintf("phd-stud%d@test", f.seq)
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO accounts (id, kind, org_id, email, display_name, status, email_verified_at, deletion_requested_at)
		VALUES ($1, 'student', $2, $3, $4, $5, now(), CASE WHEN $5 = 'pending_deletion' THEN now() END)`,
		id, org, email, name, status); err != nil {
		t.Fatal(err)
	}
	if instID != "" {
		if _, err := f.owner.Exec(context.Background(), `
			INSERT INTO student_profiles (account_id, org_id, institutional_id) VALUES ($1, $2, $3)`,
			id, org, instID); err != nil {
			t.Fatal(err)
		}
	}
	if status != "active" {
		return id, nil
	}
	return id, f.login(t, id)
}

func (f *fixture) professor(t *testing.T, org uuid.UUID, name, accStatus, memStatus string) (uuid.UUID, *http.Cookie) {
	t.Helper()
	f.seq++
	id := db.NewID()
	email := fmt.Sprintf("phd-prof%d@test", f.seq)
	if _, err := f.owner.Exec(context.Background(), `
		INSERT INTO accounts (id, kind, email, display_name, status, email_verified_at)
		VALUES ($1, 'professor', $2, $3, $4, now())`,
		id, email, name, accStatus); err != nil {
		t.Fatal(err)
	}
	if memStatus != "" {
		if _, err := f.owner.Exec(context.Background(), `
			INSERT INTO org_memberships (org_id, professor_id, status) VALUES ($1, $2, $3)`,
			org, id, memStatus); err != nil {
			t.Fatal(err)
		}
	}
	if accStatus != "active" || memStatus != "active" {
		return id, nil
	}
	return id, f.login(t, id)
}

func decodeCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var errResp struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode error %d (%s): %v", rec.Code, rec.Body.String(), err)
	}
	return errResp.Error.Code
}

func assertCode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status=%d want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
	}
	if wantCode != "" {
		if got := decodeCode(t, rec); got != wantCode {
			t.Fatalf("error=%q want %q; body=%s", got, wantCode, rec.Body.String())
		}
	}
}

func decodePhd(t *testing.T, rec *httptest.ResponseRecorder) phd.View {
	t.Helper()
	var out struct {
		PhD phd.View `json:"phd"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode phd: %v (%s)", err, rec.Body.String())
	}
	return out.PhD
}

func (f *fixture) createPhd(t *testing.T, c *http.Cookie, studentID uuid.UUID, title string) phd.View {
	t.Helper()
	body := fmt.Sprintf(`{"student_id":%q,"title":%q,"enrollment_year":2025}`, studentID, title)
	rec := f.do("POST", "/app/phd", body, c)
	assertCode(t, rec, http.StatusCreated, "")
	return decodePhd(t, rec)
}

func TestPhdCRUDValidationAndLifecycle(t *testing.T) {
	f := newFixture(t)
	s1, s1C := f.student(t, f.world.A.Org.ID, "Alice PhD", "active", "PHD001")
	sOther, _ := f.student(t, f.world.B.Org.ID, "Bob Other", "active", "PHD002")
	sDisabled, _ := f.student(t, f.world.A.Org.ID, "Disabled", "disabled", "")

	// Validation checks.
	assertCode(t, f.do("POST", "/app/phd", fmt.Sprintf(`{"student_id":%q,"title":"   ","enrollment_year":2025}`, s1), f.world.ProfA), http.StatusBadRequest, "invalid_title")
	assertCode(t, f.do("POST", "/app/phd", fmt.Sprintf(`{"student_id":%q,"title":"Valid","enrollment_year":1980}`, s1), f.world.ProfA), http.StatusBadRequest, "invalid_enrollment_year")
	assertCode(t, f.do("POST", "/app/phd", fmt.Sprintf(`{"student_id":%q,"title":"Valid","enrollment_year":2025,"started_on":"2025-10-01","defended_on":"2025-09-01"}`, s1), f.world.ProfA), http.StatusBadRequest, "invalid_dates")
	assertCode(t, f.do("POST", "/app/phd", fmt.Sprintf(`{"student_id":%q,"title":"Valid","enrollment_year":2025}`, sOther), f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", "/app/phd", fmt.Sprintf(`{"student_id":%q,"title":"Valid","enrollment_year":2025}`, sDisabled), f.world.ProfA), http.StatusConflict, "student_not_active")

	// Create.
	rec := f.do("POST", "/app/phd", fmt.Sprintf(`{
		"student_id":%q,
		"title":"  Distributed Consensus  ",
		"abstract_md":"Line 1\r\nLine 2",
		"laboratory":"LRI",
		"specialty":"Distributed Systems",
		"enrollment_year":2025,
		"started_on":"2025-10-01"
	}`, s1), f.world.ProfA)
	assertCode(t, rec, http.StatusCreated, "")
	created := decodePhd(t, rec)
	if created.Title != "Distributed Consensus" || created.AbstractMD != "Line 1\nLine 2" || created.Role != "supervisor" || created.State != "active" {
		t.Fatalf("unexpected created view: %+v", created)
	}
	if created.Student.Email == "" || created.Student.InstitutionalID == nil || *created.Student.InstitutionalID != "PHD001" {
		t.Fatalf("expected private student info for supervisor: %+v", created.Student)
	}

	// No-op PATCH writes nothing.
	beforeUpdated := created.UpdatedAt
	rec = f.do("PATCH", "/app/phd/"+created.ID.String(), `{"title":"Distributed Consensus"}`, f.world.ProfA)
	assertCode(t, rec, http.StatusOK, "")
	if got := decodePhd(t, rec); !got.UpdatedAt.Equal(beforeUpdated) {
		t.Fatalf("no-op patch changed updated_at")
	}

	// Partial PATCH + null-clearing.
	rec = f.do("PATCH", "/app/phd/"+created.ID.String(), `{"laboratory":null,"state":"defended","defended_on":"2028-06-15"}`, f.world.ProfA)
	assertCode(t, rec, http.StatusOK, "")
	patched := decodePhd(t, rec)
	if patched.Laboratory != "" || patched.State != "defended" || patched.DefendedOn == nil || *patched.DefendedOn != "2028-06-15" {
		t.Fatalf("unexpected patched view: %+v", patched)
	}

	// Archive, refuse edits/deletes, allow unarchive-only PATCH.
	assertCode(t, f.do("PATCH", "/app/phd/"+created.ID.String(), `{"state":"archived"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("PATCH", "/app/phd/"+created.ID.String(), `{"title":"New"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", "/app/phd/"+created.ID.String(), `{"state":"active","title":"New"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("DELETE", "/app/phd/"+created.ID.String(), ``, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", "/app/phd/"+created.ID.String(), `{"state":"active"}`, f.world.ProfA), http.StatusOK, "")

	// Student reads.
	rec = f.do("GET", "/app/me/phd", ``, s1C)
	assertCode(t, rec, http.StatusOK, "")
	var myList struct {
		PhDs []phd.View `json:"phds"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &myList); err != nil || len(myList.PhDs) != 1 {
		t.Fatalf("unexpected student list: err=%v body=%s", err, rec.Body.String())
	}
	if myList.PhDs[0].Student.Email != "" {
		t.Fatalf("student view should omit private email")
	}

	// Delete active record.
	assertCode(t, f.do("DELETE", "/app/phd/"+created.ID.String(), ``, f.world.ProfA), http.StatusNoContent, "")
	assertCode(t, f.do("GET", "/app/phd/"+created.ID.String(), ``, f.world.ProfA), http.StatusNotFound, "not_found")

	// Verify audit entries exist.
	var actions []string
	rows, err := f.owner.Query(context.Background(), `SELECT action FROM audit_log WHERE org_id = $1 AND target_id = $2 ORDER BY at`, f.world.A.Org.ID, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var act string
		if err := rows.Scan(&act); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, act)
	}
	for _, want := range []string{"phd.created", "phd.updated", "phd.deleted"} {
		if !slices.Contains(actions, want) {
			t.Fatalf("missing audit action %s in %v", want, actions)
		}
	}
}

func TestPhdCosupervisorsAndComments(t *testing.T) {
	f := newFixture(t)
	s1, s1C := f.student(t, f.world.A.Org.ID, "Student One", "active", "S1")
	_, s2C := f.student(t, f.world.A.Org.ID, "Student Two", "active", "S2")
	co1, co1C := f.professor(t, f.world.A.Org.ID, "Co One", "active", "active")
	co2, _ := f.professor(t, f.world.A.Org.ID, "Co Two", "active", "active")
	co3, _ := f.professor(t, f.world.A.Org.ID, "Co Three", "active", "active")
	co4, _ := f.professor(t, f.world.A.Org.ID, "Co Four", "active", "active")
	_, unlinkedC := f.professor(t, f.world.A.Org.ID, "Unlinked Prof", "active", "active")
	profInactive, _ := f.professor(t, f.world.A.Org.ID, "Inactive Prof", "active", "disabled")
	profOtherOrg, _ := f.professor(t, f.world.B.Org.ID, "Other Org Prof", "active", "active")

	rec := f.createPhd(t, f.world.ProfA, s1, "Quantum ML")

	// Search professors & students.
	sr := f.do("GET", "/app/phd/professors?q=Co", ``, f.world.ProfA)
	assertCode(t, sr, http.StatusOK, "")
	if !strings.Contains(sr.Body.String(), "Co One") || strings.Contains(sr.Body.String(), "Other Org Prof") {
		t.Fatalf("unexpected professor search: %s", sr.Body.String())
	}
	ss := f.do("GET", "/app/phd/students?q=Student+One", ``, f.world.ProfA)
	assertCode(t, ss, http.StatusOK, "")
	if !strings.Contains(ss.Body.String(), "Student One") {
		t.Fatalf("unexpected student search: %s", ss.Body.String())
	}
	assertCode(t, f.do("GET", "/app/phd/professors?q=a", ``, f.world.ProfA), http.StatusBadRequest, "invalid_query")

	// Self, inactive, other-org, duplicate, max-3 co-supervisor checks.
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, f.world.A.Professor.ID), f.world.ProfA), http.StatusBadRequest, "cannot_cosupervise_self")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, profInactive), f.world.ProfA), http.StatusConflict, "professor_not_active")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, profOtherOrg), f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co1), f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co1), f.world.ProfA), http.StatusConflict, "already_linked")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co2), f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co3), f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co4), f.world.ProfA), http.StatusConflict, "too_many_cosupervisors")

	// Co-supervisor can view and list, gets 403 on mutations.
	coGet := f.do("GET", "/app/phd/"+rec.ID.String(), ``, co1C)
	assertCode(t, coGet, http.StatusOK, "")
	coView := decodePhd(t, coGet)
	if coView.Role != "cosupervisor" || !coView.ReadOnly {
		t.Fatalf("expected cosupervisor read_only view, got %+v", coView)
	}
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"title":"Hijack"}`, co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String(), ``, co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co4), co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String()+"/cosupervisors/"+co2.String(), ``, co1C), http.StatusForbidden, "forbidden")

	// Unlinked colleague and other student get 404.
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String(), ``, unlinkedC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String(), ``, f.world.ProfB), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", "/app/me/phd/"+rec.ID.String(), ``, s2C), http.StatusNotFound, "not_found")

	// Student view omits co-supervisor emails.
	stGet := f.do("GET", "/app/me/phd/"+rec.ID.String(), ``, s1C)
	assertCode(t, stGet, http.StatusOK, "")
	stView := decodePhd(t, stGet)
	if len(stView.Cosupervisors) != 3 || stView.Cosupervisors[0].Email != "" {
		t.Fatalf("student view should omit cosupervisor emails: %+v", stView.Cosupervisors)
	}

	// Comments: co-supervisor posts -> notifies student, supervisor, co2, co3 (not co1).
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"   "}`, co1C), http.StatusBadRequest, "invalid_body")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"Good start","target_kind":"bad"}`, co1C), http.StatusBadRequest, "invalid_target_kind")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"Good start","target_kind":"record"}`, co1C), http.StatusCreated, "")

	// Student posts -> notifies supervisor + co1..co3 (not student).
	assertCode(t, f.do("POST", "/app/me/phd/"+rec.ID.String()+"/comments", `{"body_md":"Thank you!"}`, s1C), http.StatusCreated, "")

	// List comments newest first.
	cl := f.do("GET", "/app/me/phd/"+rec.ID.String()+"/comments?limit=1", ``, s1C)
	assertCode(t, cl, http.StatusOK, "")
	var page1 struct {
		Comments []phd.Comment `json:"comments"`
		Next     string        `json:"next"`
	}
	if err := json.Unmarshal(cl.Body.Bytes(), &page1); err != nil || len(page1.Comments) != 1 || page1.Next == "" {
		t.Fatalf("unexpected comment page 1: err=%v body=%s", err, cl.Body.String())
	}
	if page1.Comments[0].BodyMD != "Thank you!" {
		t.Fatalf("expected newest comment first, got %+v", page1.Comments[0])
	}

	// Verify bell notifications.
	var nCount int
	if err := f.owner.QueryRow(context.Background(), `
		SELECT count(*) FROM notifications WHERE org_id = $1 AND kind = $2`, f.world.A.Org.ID, notify.PhdComment).Scan(&nCount); err != nil {
		t.Fatal(err)
	}
	// co1 comment -> 4 recipients (s1, sup, co2, co3); s1 comment -> 4 recipients (sup, co1, co2, co3) = 8.
	if nCount != 8 {
		t.Fatalf("notifications=%d want 8", nCount)
	}

	// Impersonation write refused.
	f.world.EnsureImpersonation(t)
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"imp"}`, f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("GET", "/app/phd/"+rec.ID.String(), ``, f.world.ImpersonatingA), http.StatusOK, "")

	// Remove co-supervisor.
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String()+"/cosupervisors/"+co3.String(), ``, f.world.ProfA), http.StatusNoContent, "")
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String()+"/cosupervisors/"+co3.String(), ``, f.world.ProfA), http.StatusNotFound, "not_found")

	// Archived org refuses writes.
	if _, err := f.owner.Exec(context.Background(), `UPDATE orgs SET archived_at = now() WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/comments", `{"body_md":"x"}`, f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("POST", "/app/me/phd/"+rec.ID.String()+"/comments", `{"body_md":"x"}`, s1C), http.StatusConflict, "org_archived")
}

func TestPhdStudentMergeAndPurge(t *testing.T) {
	f := newFixture(t)
	sKeep, sKeepC := f.student(t, f.world.A.Org.ID, "Keep Student", "active", "K1")
	sAbsorb, sAbsorbC := f.student(t, f.world.A.Org.ID, "Absorb Student", "active", "A1")
	sPurge, sPurgeC := f.student(t, f.world.A.Org.ID, "Purge Student", "active", "P1")

	recMerge := f.createPhd(t, f.world.ProfA, sAbsorb, "Merge Thesis")
	assertCode(t, f.do("POST", "/app/me/phd/"+recMerge.ID.String()+"/comments", `{"body_md":"From absorbed"}`, sAbsorbC), http.StatusCreated, "")

	recPurge := f.createPhd(t, f.world.ProfA, sPurge, "Purge Thesis")
	assertCode(t, f.do("POST", "/app/me/phd/"+recPurge.ID.String()+"/comments", `{"body_md":"From purged"}`, sPurgeC), http.StatusCreated, "")

	// Merge sAbsorb into sKeep.
	var mergeRes json.RawMessage
	if err := f.owner.QueryRow(context.Background(), `SELECT app_merge_students($1, $2, $3, $4)`,
		f.world.A.Org.ID, sKeep, sAbsorb, f.world.Admin.ID).Scan(&mergeRes); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("GET", "/app/me/phd/"+recMerge.ID.String(), ``, sKeepC), http.StatusOK, "")

	// Purge sPurge (past 7-day grace).
	if _, err := f.owner.Exec(context.Background(), `
		UPDATE accounts SET status = 'pending_deletion', deletion_requested_at = now() - interval '8 days' WHERE id = $1`, sPurge); err != nil {
		t.Fatal(err)
	}
	var tomb uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT app_purge_student($1)`, sPurge).Scan(&tomb); err != nil {
		t.Fatal(err)
	}
	var gotStudent uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT student_id FROM phd_records WHERE id = $1`, recPurge.ID).Scan(&gotStudent); err != nil {
		t.Fatal(err)
	}
	if gotStudent != tomb {
		t.Fatalf("purged phd student_id=%s want tombstone %s", gotStudent, tomb)
	}
	var gotAuthor uuid.UUID
	if err := f.owner.QueryRow(context.Background(), `SELECT author_id FROM phd_comments WHERE phd_id = $1`, recPurge.ID).Scan(&gotAuthor); err != nil {
		t.Fatal(err)
	}
	if gotAuthor != tomb {
		t.Fatalf("purged comment author_id=%s want tombstone %s", gotAuthor, tomb)
	}
	_ = time.Second
}
