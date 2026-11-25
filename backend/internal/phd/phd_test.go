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
	"github.com/jadliaissam/kourassa/backend/internal/notify/notifytest"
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
	return newFixtureWithClock(t, time.Now)
}

func newFixtureWithClock(t *testing.T, clk func() time.Time) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	reg.Handle("POST /app/me/active-org", authz.Professor, svc.HandleSwitchOrg)
	phd.New(api).WithClock(clk).Routes(reg)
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

func decodeStage(t *testing.T, rec *httptest.ResponseRecorder) phd.Stage {
	t.Helper()
	var env struct {
		Stage phd.Stage `json:"stage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode stage: %v (%s)", err, rec.Body.String())
	}
	return env.Stage
}

func decodeStages(t *testing.T, rec *httptest.ResponseRecorder) []phd.Stage {
	t.Helper()
	var env struct {
		Stages []phd.Stage `json:"stages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode stages: %v (%s)", err, rec.Body.String())
	}
	return env.Stages
}

func (f *fixture) stageAudits(t *testing.T, orgID, phdID uuid.UUID, action string) []string {
	t.Helper()
	rows, err := f.owner.Query(context.Background(), `SELECT meta::text FROM audit_log WHERE org_id = $1 AND target_id = $2 AND action = $3 ORDER BY at, id`, orgID, phdID, action)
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
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPhdStagesCRUDValidationAndLifecycle(t *testing.T) {
	now := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	f := newFixtureWithClock(t, func() time.Time { return now })
	ctx := context.Background()

	stID, stC := f.student(t, f.world.A.Org.ID, "Stage Student", "active", "STG1")
	rec := f.createPhd(t, f.world.ProfA, stID, "Distributed Thesis")
	base := "/app/phd/" + rec.ID.String() + "/stages"
	meBase := "/app/me/phd/" + rec.ID.String() + "/stages"

	// Empty list initially for professor and student.
	if got := decodeStages(t, f.do("GET", base, "", f.world.ProfA)); len(got) != 0 {
		t.Fatalf("expected empty stages initially, got %+v", got)
	}
	if got := decodeStages(t, f.do("GET", meBase, "", stC)); len(got) != 0 {
		t.Fatalf("expected empty student stages initially, got %+v", got)
	}

	// Create validation checks.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"empty title", `{"title":"   "}`, "invalid_title"},
		{"long title", fmt.Sprintf(`{"title":%q}`, strings.Repeat("a", 201)), "invalid_title"},
		{"control char title", `{"title":"Bad\nTitle"}`, "invalid_title"},
		{"bidi char title", "{\"title\":\"Bad\u202eTitle\"}", "invalid_title"},
		{"long description", fmt.Sprintf(`{"title":"Ok","description_md":%q}`, strings.Repeat("x", 10001)), "invalid_description"},
		{"control char description", `{"title":"Ok","description_md":"bad\u0000md"}`, "invalid_description"},
		{"bad due_on timestamp", `{"title":"Ok","due_on":"2026-12-01T10:00:00Z"}`, "invalid_due_on"},
		{"bad due_on text", `{"title":"Ok","due_on":"not-a-date"}`, "invalid_due_on"},
		{"bad due_on calendar", `{"title":"Ok","due_on":"2026-13-01"}`, "invalid_due_on"},
		{"unknown field", `{"title":"Ok","extra":1}`, "bad_request"},
	} {
		resp := f.do("POST", base, tc.body, f.world.ProfA)
		assertCode(t, resp, http.StatusBadRequest, tc.code)
	}

	// Create stages 0, 1 (blank due_on), 2.
	r0 := f.do("POST", base, `{"title":"  Literature Review  ","description_md":"  Line 1\r\nLine 2\t!  ","due_on":"2026-03-01"}`, f.world.ProfA)
	assertCode(t, r0, http.StatusCreated, "")
	s0 := decodeStage(t, r0)
	if s0.Title != "Literature Review" || s0.DescriptionMD != "Line 1\nLine 2\t!" ||
		s0.Position != 0 || s0.Status != "todo" || s0.CompletedAt != nil ||
		s0.CreatedBy != f.world.A.Professor.ID || s0.DueOn == nil || *s0.DueOn != "2026-03-01" {
		t.Fatalf("unexpected s0: %+v", s0)
	}

	r1 := f.do("POST", base, `{"title":"Prototype","due_on":""}`, f.world.ProfA)
	assertCode(t, r1, http.StatusCreated, "")
	s1 := decodeStage(t, r1)
	if s1.Position != 1 || s1.DueOn != nil {
		t.Fatalf("unexpected s1: %+v", s1)
	}

	r2 := f.do("POST", base, `{"title":"Defense"}`, f.world.ProfA)
	assertCode(t, r2, http.StatusCreated, "")
	s2 := decodeStage(t, r2)
	if s2.Position != 2 {
		t.Fatalf("unexpected s2: %+v", s2)
	}

	// Patch validation checks.
	for _, tc := range []struct {
		name, body, code string
	}{
		{"null title", `{"title":null}`, "invalid_title"},
		{"null description", `{"description_md":null}`, "invalid_description"},
		{"null status", `{"status":null}`, "invalid_status"},
		{"bad status", `{"status":"archived"}`, "invalid_status"},
		{"bad due_on", `{"due_on":"bad"}`, "invalid_due_on"},
	} {
		assertCode(t, f.do("PATCH", base+"/"+s0.ID.String(), tc.body, f.world.ProfA), http.StatusBadRequest, tc.code)
	}

	// Move todo -> in_progress (completed_at stays nil).
	rInProg := f.do("PATCH", base+"/"+s0.ID.String(), `{"status":"in_progress"}`, f.world.ProfA)
	assertCode(t, rInProg, http.StatusOK, "")
	if st := decodeStage(t, rInProg); st.Status != "in_progress" || st.CompletedAt != nil {
		t.Fatalf("expected in_progress with nil completed_at: %+v", st)
	}

	// Move in_progress -> done (sets completed_at = now).
	rDone := f.do("PATCH", base+"/"+s0.ID.String(), `{"status":"done"}`, f.world.ProfA)
	assertCode(t, rDone, http.StatusOK, "")
	s0Done := decodeStage(t, rDone)
	if s0Done.Status != "done" || s0Done.CompletedAt == nil || !s0Done.CompletedAt.Equal(now) {
		t.Fatalf("expected completed_at=%v, got %+v", now, s0Done)
	}

	// Editing title while done preserves original completed_at.
	now = now.Add(2 * time.Hour)
	rRename := f.do("PATCH", base+"/"+s0.ID.String(), `{"title":"Lit Review v2"}`, f.world.ProfA)
	assertCode(t, rRename, http.StatusOK, "")
	s0Renamed := decodeStage(t, rRename)
	if s0Renamed.Title != "Lit Review v2" || s0Renamed.CompletedAt == nil || !s0Renamed.CompletedAt.Equal(s0Done.CompletedAt.UTC()) {
		t.Fatalf("expected completed_at preserved, got %+v", s0Renamed)
	}

	// Reopening and null-clearing due_on clears both completed_at and due_on.
	rReopen := f.do("PATCH", base+"/"+s0.ID.String(), `{"status":"in_progress","due_on":null}`, f.world.ProfA)
	assertCode(t, rReopen, http.StatusOK, "")
	s0Reopen := decodeStage(t, rReopen)
	if s0Reopen.Status != "in_progress" || s0Reopen.CompletedAt != nil || s0Reopen.DueOn != nil {
		t.Fatalf("expected completed_at and due_on cleared, got %+v", s0Reopen)
	}

	// No-op PATCH writes nothing (updated_at unchanged, no audit entry).
	auditsBefore := len(f.stageAudits(t, f.world.A.Org.ID, rec.ID, "phd.stage_updated"))
	rNoop := f.do("PATCH", base+"/"+s0.ID.String(), `{"title":"Lit Review v2","status":"in_progress","due_on":null}`, f.world.ProfA)
	assertCode(t, rNoop, http.StatusOK, "")
	if !decodeStage(t, rNoop).UpdatedAt.Equal(s0Reopen.UpdatedAt) ||
		len(f.stageAudits(t, f.world.A.Org.ID, rec.ID, "phd.stage_updated")) != auditsBefore {
		t.Fatalf("no-op patch wrote unexpectedly")
	}

	// Reorder validation errors.
	for _, body := range []string{
		`{"ids":[]}`,
		fmt.Sprintf(`{"ids":[%q,%q]}`, s0.ID, s1.ID),
		fmt.Sprintf(`{"ids":[%q,%q,%q]}`, s0.ID, s0.ID, s1.ID),
		fmt.Sprintf(`{"ids":[%q,%q,%q]}`, s0.ID, s1.ID, uuid.New()),
	} {
		assertCode(t, f.do("PUT", base+"/reorder", body, f.world.ProfA), http.StatusBadRequest, "invalid_order")
	}

	// Valid reorder: [s2, s0, s1].
	rReord := f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, s2.ID, s0.ID, s1.ID), f.world.ProfA)
	assertCode(t, rReord, http.StatusOK, "")
	gotReord := decodeStages(t, rReord)
	if len(gotReord) != 3 || gotReord[0].ID != s2.ID || gotReord[0].Position != 0 ||
		gotReord[1].ID != s0.ID || gotReord[1].Position != 1 ||
		gotReord[2].ID != s1.ID || gotReord[2].Position != 2 {
		t.Fatalf("unexpected reorder result: %+v", gotReord)
	}

	// No-op reorder writes no audit entry.
	reordersBefore := len(f.stageAudits(t, f.world.A.Org.ID, rec.ID, "phd.stages_reordered"))
	assertCode(t, f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q,%q,%q]}`, s2.ID, s0.ID, s1.ID), f.world.ProfA), http.StatusOK, "")
	if len(f.stageAudits(t, f.world.A.Org.ID, rec.ID, "phd.stages_reordered")) != reordersBefore {
		t.Fatalf("no-op reorder wrote audit entry")
	}

	// Delete middle stage (s0 at position 1) compacts positions (s1 becomes position 1).
	assertCode(t, f.do("DELETE", base+"/"+s0.ID.String(), "", f.world.ProfA), http.StatusNoContent, "")
	assertCode(t, f.do("DELETE", base+"/"+s0.ID.String(), "", f.world.ProfA), http.StatusNotFound, "not_found")
	afterDel := decodeStages(t, f.do("GET", base, "", f.world.ProfA))
	if len(afterDel) != 2 || afterDel[0].ID != s2.ID || afterDel[0].Position != 0 ||
		afterDel[1].ID != s1.ID || afterDel[1].Position != 1 {
		t.Fatalf("expected compacted stages after delete, got %+v", afterDel)
	}

	// Audit entries contain IDs/codes/field names only (no title or description text).
	for _, action := range []string{"phd.stage_created", "phd.stage_updated", "phd.stages_reordered", "phd.stage_deleted"} {
		entries := f.stageAudits(t, f.world.A.Org.ID, rec.ID, action)
		if len(entries) == 0 {
			t.Fatalf("expected audit entries for %s", action)
		}
		for _, meta := range entries {
			if strings.Contains(meta, "Literature") || strings.Contains(meta, "Lit Review") || strings.Contains(meta, "Line 1") {
				t.Fatalf("%s leaked free text in audit meta: %s", action, meta)
			}
		}
	}

	// Deleting the PhD record cascades phd_stages.
	assertCode(t, f.do("DELETE", "/app/phd/"+rec.ID.String(), "", f.world.ProfA), http.StatusNoContent, "")
	var left int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM phd_stages WHERE phd_id = $1`, rec.ID).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("expected 0 stages after PhD delete cascade, got %d", left)
	}
}

func TestPhdStagesLimitNotificationsAndAccess(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	stID, stC := f.student(t, f.world.A.Org.ID, "Stage Student", "active", "S1")
	_, otherStC := f.student(t, f.world.A.Org.ID, "Other Student", "active", "S2")
	_, otherOrgStC := f.student(t, f.world.B.Org.ID, "Other Org Student", "active", "SB")
	co1, co1C := f.professor(t, f.world.A.Org.ID, "Co One", "active", "active")
	coDisabled, _ := f.professor(t, f.world.A.Org.ID, "Co Disabled", "active", "active")
	_, colleagueC := f.professor(t, f.world.A.Org.ID, "Colleague", "active", "active")

	rec := f.createPhd(t, f.world.ProfA, stID, "Quantum ML")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, co1), f.world.ProfA), http.StatusCreated, "")
	assertCode(t, f.do("POST", "/app/phd/"+rec.ID.String()+"/cosupervisors", fmt.Sprintf(`{"professor_id":%q}`, coDisabled), f.world.ProfA), http.StatusCreated, "")
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, f.world.A.Org.ID, coDisabled); err != nil {
		t.Fatal(err)
	}

	base := "/app/phd/" + rec.ID.String() + "/stages"
	meBase := "/app/me/phd/" + rec.ID.String() + "/stages"

	// 1. Stage creation notifies active student + active co-supervisor (not disabled co-supervisor or actor).
	rCreate := f.do("POST", base, `{"title":"Kickoff","due_on":"2026-04-01"}`, f.world.ProfA)
	assertCode(t, rCreate, http.StatusCreated, "")
	st0 := decodeStage(t, rCreate)

	for _, acc := range []uuid.UUID{stID, co1} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.PhdStage)
		if len(ps) != 1 || notifytest.Told(t, f.owner, acc, notify.PhdStage) != 1 {
			t.Fatalf("account %s stage created notifications: payloads=%v told=%d", acc, ps, notifytest.Told(t, f.owner, acc, notify.PhdStage))
		}
		notifytest.Keys(t, ps[0], "phd", "phd_title", "stage", "stage_title", "event")
		if ps[0]["phd"] != rec.ID.String() || ps[0]["stage"] != st0.ID.String() || ps[0]["event"] != "created" {
			t.Fatalf("unexpected created payload: %+v", ps[0])
		}
	}
	for _, acc := range []uuid.UUID{f.world.A.Professor.ID, coDisabled} {
		if n := len(notifytest.Payloads(t, f.owner, acc, notify.PhdStage)); n != 0 {
			t.Fatalf("unexpected stage notification for %s: %d", acc, n)
		}
	}

	// 2. Non-completion edits (title, description, due_on, in_progress) emit no bell notifications.
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"title":"Kickoff v2","description_md":"Updated","due_on":"2026-05-01","status":"in_progress"}`, f.world.ProfA), http.StatusOK, "")
	if n := notifytest.Count(t, f.owner, notify.PhdStage); n != 2 {
		t.Fatalf("non-completion edits notified %d total rows, want 2", n)
	}

	// 3. Stage completion notifies active student + active co-supervisor with event="completed".
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"status":"done"}`, f.world.ProfA), http.StatusOK, "")
	for _, acc := range []uuid.UUID{stID, co1} {
		ps := notifytest.Payloads(t, f.owner, acc, notify.PhdStage)
		if len(ps) != 2 || notifytest.Told(t, f.owner, acc, notify.PhdStage) != 2 {
			t.Fatalf("account %s stage completed notifications: payloads=%v told=%d", acc, ps, notifytest.Told(t, f.owner, acc, notify.PhdStage))
		}
		notifytest.Keys(t, ps[1], "phd", "phd_title", "stage", "stage_title", "event")
		if ps[1]["event"] != "completed" {
			t.Fatalf("unexpected completed payload: %+v", ps[1])
		}
	}

	// Editing while done, reopening, and reordering emit no additional notifications.
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"title":"Kickoff Final"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"status":"todo"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q]}`, st0.ID), f.world.ProfA), http.StatusOK, "")
	if n := notifytest.Count(t, f.owner, notify.PhdStage); n != 4 {
		t.Fatalf("unexpected total stage notifications: %d want 4", n)
	}

	// Bell-only: zero email jobs queued.
	var emailJobs int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'send_email'`).Scan(&emailJobs); err != nil || emailJobs != 0 {
		t.Fatalf("expected 0 email jobs, got %d (err=%v)", emailJobs, err)
	}

	// Co-supervisor can GET, gets 403 forbidden on all mutations (including invalid payloads).
	assertCode(t, f.do("GET", base, "", co1C), http.StatusOK, "")
	assertCode(t, f.do("POST", base, `{"title":"Co"}`, co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"status":"done"}`, co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q]}`, st0.ID), co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("DELETE", base+"/"+st0.ID.String(), "", co1C), http.StatusForbidden, "forbidden")

	// Linked student can GET, other students / colleague / other org / role mismatches refused.
	assertCode(t, f.do("GET", meBase, "", stC), http.StatusOK, "")
	assertCode(t, f.do("GET", meBase, "", otherStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", meBase, "", otherOrgStC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", base, `{"title":"x"}`, colleagueC), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", f.world.ProfB), http.StatusNotFound, "not_found")
	assertCode(t, f.do("GET", base, "", stC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", base, "", f.world.AdminC), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", meBase, "", f.world.ProfA), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("GET", meBase, "", f.world.AdminC), http.StatusForbidden, "forbidden")

	// Supervisor switched active org -> 404.
	if _, err := f.owner.Exec(ctx, `INSERT INTO org_memberships (org_id, professor_id) VALUES ($1, $2)`, f.world.B.Org.ID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, f.world.B.Org.ID), f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("GET", base, "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", base, `{"title":"x"}`, f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", "/app/me/active-org", fmt.Sprintf(`{"org_id":%q}`, f.world.A.Org.ID), f.world.ProfA), http.StatusOK, "")

	// Cross-PhD stage IDOR -> 404.
	rec2 := f.createPhd(t, f.world.ProfA, stID, "Second Thesis")
	assertCode(t, f.do("PATCH", "/app/phd/"+rec2.ID.String()+"/stages/"+st0.ID.String(), `{"title":"Hijack"}`, f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("DELETE", "/app/phd/"+rec2.ID.String()+"/stages/"+st0.ID.String(), "", f.world.ProfA), http.StatusNotFound, "not_found")

	// Impersonation: GET allowed, writes refused 403 read_only_impersonation.
	f.world.EnsureImpersonation(t)
	assertCode(t, f.do("GET", base, "", f.world.ImpersonatingA), http.StatusOK, "")
	assertCode(t, f.do("POST", base, `{"title":"Blocked"}`, f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"status":"done"}`, f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q]}`, st0.ID), f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)
	assertCode(t, f.do("DELETE", base+"/"+st0.ID.String(), "", f.world.ImpersonatingA), http.StatusForbidden, authz.CodeReadOnlyImpersonation)

	// Archived PhD: reads work, supervisor writes -> 409 phd_archived, co-supervisor still 403 forbidden.
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"archived"}`, f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("GET", base, "", f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("GET", meBase, "", stC), http.StatusOK, "")
	assertCode(t, f.do("POST", base, `{"title":"Blocked"}`, co1C), http.StatusForbidden, "forbidden")
	assertCode(t, f.do("POST", base, `{"title":"Blocked"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"status":"done"}`, f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q]}`, st0.ID), f.world.ProfA), http.StatusConflict, "phd_archived")
	assertCode(t, f.do("DELETE", base+"/"+st0.ID.String(), "", f.world.ProfA), http.StatusConflict, "phd_archived")

	// Unarchive, then test 100-stage cap (409 stage_limit) and slot freeing on delete.
	assertCode(t, f.do("PATCH", "/app/phd/"+rec.ID.String(), `{"state":"active"}`, f.world.ProfA), http.StatusOK, "")
	if _, err := f.owner.Exec(ctx, `
		INSERT INTO phd_stages (id, org_id, phd_id, title, position, created_by)
		SELECT gen_random_uuid(), $1, $2, 'Stage ' || g, g, $3
		FROM generate_series(1, 98) g`,
		f.world.A.Org.ID, rec.ID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	r100 := f.do("POST", base, `{"title":"Stage 100"}`, f.world.ProfA)
	assertCode(t, r100, http.StatusCreated, "")
	s100 := decodeStage(t, r100)
	if s100.Position != 99 {
		t.Fatalf("100th stage position=%d want 99", s100.Position)
	}
	assertCode(t, f.do("POST", base, `{"title":"Over Cap"}`, f.world.ProfA), http.StatusConflict, "stage_limit")
	assertCode(t, f.do("DELETE", base+"/"+s100.ID.String(), "", f.world.ProfA), http.StatusNoContent, "")
	assertCode(t, f.do("POST", base, `{"title":"Replacement"}`, f.world.ProfA), http.StatusCreated, "")

	// Archived org refuses all supervisor writes with 409 org_archived.
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = now() WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("GET", base, "", f.world.ProfA), http.StatusOK, "")
	assertCode(t, f.do("POST", base, `{"title":"Org Archived"}`, f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("PATCH", base+"/"+st0.ID.String(), `{"title":"Org Archived"}`, f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("PUT", base+"/reorder", fmt.Sprintf(`{"ids":[%q]}`, st0.ID), f.world.ProfA), http.StatusConflict, "org_archived")
	assertCode(t, f.do("DELETE", base+"/"+st0.ID.String(), "", f.world.ProfA), http.StatusConflict, "org_archived")

	// Inactive org membership refuses professor reads and writes with 404.
	if _, err := f.owner.Exec(ctx, `UPDATE orgs SET archived_at = NULL WHERE id = $1`, f.world.A.Org.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE org_memberships SET status = 'disabled' WHERE org_id = $1 AND professor_id = $2`, f.world.A.Org.ID, f.world.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.do("GET", base, "", f.world.ProfA), http.StatusNotFound, "not_found")
	assertCode(t, f.do("POST", base, `{"title":"Inactive"}`, f.world.ProfA), http.StatusNotFound, "not_found")
}
