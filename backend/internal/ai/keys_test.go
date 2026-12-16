package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/ai/keyring"
	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/classes"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

var ctx = context.Background()

func TestMain(m *testing.M) { testdb.Main(m) }

const (
	ring1 = "1:AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	ring2 = "2:AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI="
)

func mustRing(t *testing.T, s string) *keyring.Keyring {
	t.Helper()
	r, err := keyring.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

type fixture struct {
	h     http.Handler
	reg   *authz.Registry
	owner *pgxpool.Pool
	svc   *Service
	w     *authztest.World
	as    *auth.Service
}

func newFixture(t *testing.T, ring *keyring.Keyring) fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	as := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, as)
	svc := New(api, ring)
	svc.Routes(reg)
	return fixture{h: mux, reg: reg, owner: owner, svc: svc, w: authztest.NewWorld(t, as, owner), as: as}
}

func (f fixture) do(method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	return authztest.Request(f.h, method, path, body, c)
}

func errCode(rec *httptest.ResponseRecorder) string {
	var b struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &b)
	return b.Error.Code
}

func keysOf(t *testing.T, rec *httptest.ResponseRecorder) []KeyView {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var b struct{ Keys []KeyView }
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	return b.Keys
}

// auditText is every audit row's action and meta, for leak checks.
func auditText(t *testing.T, f fixture) string {
	t.Helper()
	rows, err := f.owner.Query(ctx, `SELECT action || ' ' || meta::text FROM audit_log ORDER BY at, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		sb.WriteString(s + "\n")
	}
	return sb.String()
}

func TestUnavailableWithoutKeyring(t *testing.T) {
	f := newFixture(t, nil)
	w := f.w
	for _, c := range []struct {
		method, path, body string
		who                *http.Cookie
	}{
		{"GET", "/app/ai/keys", "", w.ProfA},
		{"PUT", "/app/ai/keys/openai", `{"key":"sk-12345678","model":"gpt-x"}`, w.ProfA},
		{"GET", "/app/admin/orgs/" + w.A.Org.ID.String() + "/ai/keys", "", w.AdminC},
		{"POST", "/app/admin/orgs/" + w.A.Org.ID.String() + "/ai/keys/openai/test", "", w.AdminC},
		{"GET", "/app/admin/ai/requests/" + uuid.NewString(), "", w.AdminC},
		{"PUT", "/app/admin/orgs/" + w.A.Org.ID.String() + "/ai/classes/" + uuid.NewString(), `{"org_key_enabled":true}`, w.AdminC},
	} {
		rec := f.do(c.method, c.path, c.body, c.who)
		if rec.Code != http.StatusServiceUnavailable || errCode(rec) != "ai_unavailable" {
			t.Fatalf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
		}
	}
}

func TestProfessorKeys(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	const secret = "sk-proj-SECRETvalue1234wxyz"

	if got := keysOf(t, f.do("GET", "/app/ai/keys", "", w.ProfA)); len(got) != 0 {
		t.Fatalf("empty: %+v", got)
	}
	// Without a key: required on the first save.
	if rec := f.do("PUT", "/app/ai/keys/openai", `{"model":"gpt-4o-mini"}`, w.ProfA); rec.Code != 400 || errCode(rec) != "key_required" {
		t.Fatalf("no key: %d %s", rec.Code, rec.Body)
	}
	// Bad inputs, and the error never echoes the key.
	for _, body := range []string{
		`{"key":"sk with space 123","model":"m"}`,
		`{"key":"short","model":"m"}`,
		`{"key":"` + secret + `","model":""}`,
		`{"key":"` + secret + `","model":"bad model"}`,
		`{"key":"` + secret + `","model":"m","label":"` + strings.Repeat("x", 61) + `"}`,
		`{"key":"` + secret + `","model":"m","base_url":"http://api.example.com/v1"}`,
		`{"key":"` + secret + `","model":"m","base_url":"https://u:p@api.example.com/v1"}`,
		`{"key":"` + secret + `","model":"m","base_url":"https://api.example.com/v1?x=1"}`,
		`{"key":"` + secret + `","model":"m","base_url":"https://api.example.com:99999/v1"}`,
		`{"key":"` + secret + `","model":"m","base_url":"https://a/` + strings.Repeat("é", 140) + `"}`,
	} {
		rec := f.do("PUT", "/app/ai/keys/openai", body, w.ProfA)
		if rec.Code != 400 {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "SECRET") || strings.Contains(rec.Body.String(), "space 123") {
			t.Fatalf("error echoes the key: %s", rec.Body)
		}
	}
	if rec := f.do("PUT", "/app/ai/keys/anthropic", `{"key":"`+secret+`","model":"claude-x","base_url":"https://example.com"}`, w.ProfA); rec.Code != 400 || errCode(rec) != "invalid_base_url" {
		t.Fatalf("base url on anthropic: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/ai/keys/mistral", `{"key":"`+secret+`","model":"m"}`, w.ProfA); rec.Code != 404 {
		t.Fatalf("unknown provider: %d", rec.Code)
	}

	// Save: the answer shows last4 only.
	rec := f.do("PUT", "/app/ai/keys/openai", `{"key":"  `+secret+`  ","label":"Perso","model":"gpt-4o-mini","base_url":"https://llm.example.com/v1/"}`, w.ProfA)
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "SECRET") {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	var v KeyView
	_ = json.Unmarshal(rec.Body.Bytes(), &v)
	if v.Last4 != "wxyz" || v.Label != "Perso" || v.BaseURL == nil || *v.BaseURL != "https://llm.example.com/v1" {
		t.Fatalf("view %+v", v)
	}
	// Stored sealed: neither the key nor a part of it in clear.
	var row dbq.ProfessorAiKey
	q := dbq.New(f.owner)
	row, err := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "openai"})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(row.Ciphertext, []byte("SECRET")) || row.KeyVersion != 1 {
		t.Fatalf("stored %+v", row)
	}
	plain, err := f.svc.openProfessorKey(row)
	if err != nil || string(plain) != secret {
		t.Fatalf("open: %q %v", plain, err)
	}

	// Change the label and model without the key: kept.
	rec = f.do("PUT", "/app/ai/keys/openai", `{"label":"Cours","model":"gpt-4.1","base_url":"https://llm.example.com/v1"}`, w.ProfA)
	if rec.Code != 200 {
		t.Fatalf("relabel: %d %s", rec.Code, rec.Body)
	}
	row2, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "openai"})
	if row2.ID != row.ID || !bytes.Equal(row2.Ciphertext, row.Ciphertext) || row2.Model != "gpt-4.1" || row2.Label != "Cours" {
		t.Fatalf("relabel stored %+v", row2)
	}
	// A new destination without the key: refused (the stored key never
	// follows a changed base URL).
	for _, body := range []string{
		`{"model":"gpt-4.1","base_url":"https://evil.example.com/v1"}`,
		`{"model":"gpt-4.1"}`,
	} {
		if rec := f.do("PUT", "/app/ai/keys/openai", body, w.ProfA); rec.Code != 400 || errCode(rec) != "key_required" {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	// Replace the key: new nonce, same row.
	rec = f.do("PUT", "/app/ai/keys/openai", `{"key":"sk-other-key-0000","model":"gpt-4.1"}`, w.ProfA)
	if rec.Code != 200 {
		t.Fatalf("replace: %d %s", rec.Code, rec.Body)
	}
	row3, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "openai"})
	if row3.ID != row.ID || bytes.Equal(row3.Nonce, row.Nonce) || row3.Last4 != "0000" || row3.BaseUrl != nil {
		t.Fatalf("replace stored %+v", row3)
	}

	// Another professor sees nothing and deletes nothing.
	if got := keysOf(t, f.do("GET", "/app/ai/keys", "", w.ProfB)); len(got) != 0 {
		t.Fatalf("B sees %+v", got)
	}
	if rec := f.do("DELETE", "/app/ai/keys/openai", "", w.ProfB); rec.Code != 404 {
		t.Fatalf("B delete: %d", rec.Code)
	}
	// Impersonation: no read, no write.
	w.EnsureImpersonation(t)
	if rec := f.do("GET", "/app/ai/keys", "", w.ImpersonatingA); rec.Code != 404 {
		t.Fatalf("impersonation read: %d %s", rec.Code, rec.Body)
	}
	if rec := f.do("PUT", "/app/ai/keys/gemini", `{"key":"`+secret+`","model":"gemini-x"}`, w.ImpersonatingA); rec.Code != 403 || errCode(rec) != authz.CodeReadOnlyImpersonation {
		t.Fatalf("impersonation write: %d %s", rec.Code, rec.Body)
	}
	// Students have no AI keys.
	if rec := f.do("GET", "/app/ai/keys", "", w.StudentAC); rec.Code != 403 {
		t.Fatalf("student: %d", rec.Code)
	}

	if got := keysOf(t, f.do("GET", "/app/ai/keys", "", w.ProfA)); len(got) != 1 || got[0].Provider != "openai" {
		t.Fatalf("A's list %+v", got)
	}
	if rec := f.do("DELETE", "/app/ai/keys/openai", "", w.ProfA); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := f.do("DELETE", "/app/ai/keys/openai", "", w.ProfA); rec.Code != 404 {
		t.Fatalf("delete again: %d", rec.Code)
	}

	// Audit: set (x3) and deleted, with no key, no last4.
	a := auditText(t, f)
	if strings.Count(a, "ai.key_set") != 3 || strings.Count(a, "ai.key_deleted") != 1 {
		t.Fatalf("audit:\n%s", a)
	}
	for _, leak := range []string{"SECRET", "wxyz", "0000", "sk-"} {
		if strings.Contains(a, leak) {
			t.Fatalf("audit leaks %q:\n%s", leak, a)
		}
	}
}

// A ciphertext moved to another row (another owner) does not open there.
func TestSwappedCiphertextFails(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	for _, c := range []*http.Cookie{w.ProfA, w.ProfB} {
		if rec := f.do("PUT", "/app/ai/keys/openai", `{"key":"sk-key-of-someone","model":"gpt-x"}`, c); rec.Code != 200 {
			t.Fatalf("save: %d %s", rec.Code, rec.Body)
		}
	}
	// Owner RLS without any filter: B's scope sees only B's row.
	if err := db.InTx(ctx, f.svc.pool, w.B.Scope(), func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM professor_ai_keys`).Scan(&n); err != nil || n != 1 {
			return fmt.Errorf("B sees %d rows (%v)", n, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.owner.Exec(ctx, `UPDATE professor_ai_keys b SET ciphertext = a.ciphertext, nonce = a.nonce
		FROM professor_ai_keys a WHERE a.owner_id = $1 AND b.owner_id = $2 AND a.provider = b.provider`, w.A.Professor.ID, w.B.Professor.ID); err != nil {
		t.Fatal(err)
	}
	q := dbq.New(f.owner)
	b, err := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.B.Professor.ID, Provider: "openai"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.openProfessorKey(b); !errors.Is(err, keyring.ErrOpen) {
		t.Fatalf("swapped row opened: %v", err)
	}
	a, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "openai"})
	if _, err := f.svc.openProfessorKey(a); err != nil {
		t.Fatalf("A's own: %v", err)
	}
}

// seedClass creates a class of tn's professor (owner pool, RLS bypassed).
func seedClass(t *testing.T, owner *pgxpool.Pool, tn testdb.Tenant, title string) dbq.Class {
	t.Helper()
	q := dbq.New(owner)
	course, err := q.CreateCourse(ctx, dbq.CreateCourseParams{ID: db.NewID(), OwnerID: tn.Professor.ID, Title: "Algo", Language: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 9, 1, 0, 0, 0, 0, time.UTC)
	y, err := q.CreateAcademicYear(ctx, dbq.CreateAcademicYearParams{ID: db.NewID(), OrgID: tn.Org.ID, Label: "2025-2026 " + title, StartsOn: start, EndsOn: start.AddDate(1, 0, -1)})
	if err != nil {
		// One year per org is enough; the next class reuses it.
		var id uuid.UUID
		if err := owner.QueryRow(ctx, `SELECT id FROM academic_years WHERE org_id = $1 LIMIT 1`, tn.Org.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		y.ID, y.StartsOn = id, start
	}
	var sem uuid.UUID
	err = owner.QueryRow(ctx, `SELECT id FROM semesters WHERE year_id = $1 LIMIT 1`, y.ID).Scan(&sem)
	if err != nil {
		s, err := q.CreateSemester(ctx, dbq.CreateSemesterParams{ID: db.NewID(), OrgID: tn.Org.ID, YearID: y.ID, Label: "S1", StartsOn: y.StartsOn, EndsOn: y.StartsOn.AddDate(0, 3, 0)})
		if err != nil {
			t.Fatal(err)
		}
		sem = s.ID
	}
	code, err := classes.NewJoinCode()
	if err != nil {
		t.Fatal(err)
	}
	c, err := q.CreateClass(ctx, dbq.CreateClassParams{ID: db.NewID(), OrgID: tn.Org.ID, CourseID: course.ID, SemesterID: sem,
		OwnerID: tn.Professor.ID, Title: title, JoinCode: code, JoinEnabled: true, ProjectorShowNames: true,
		DefaultSessionMinutes: 120, DefaultLateAfterMinutes: 10, QrStepSeconds: 20, GradeRelease: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOrgKeysAndClassSwitch(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	base := "/app/admin/orgs/" + w.A.Org.ID.String() + "/ai"

	if rec := f.do("PUT", base+"/keys/anthropic", `{"key":"sk-ant-orgkey-9876","label":"Faculté","model":"claude-x"}`, w.AdminC); rec.Code != 200 || strings.Contains(rec.Body.String(), "orgkey") {
		t.Fatalf("org save: %d %s", rec.Code, rec.Body)
	}
	if got := keysOf(t, f.do("GET", base+"/keys", "", w.AdminC)); len(got) != 1 || got[0].Last4 != "9876" {
		t.Fatalf("org list %+v", got)
	}
	// The other org has none; an unknown org is 404.
	if got := keysOf(t, f.do("GET", "/app/admin/orgs/"+w.B.Org.ID.String()+"/ai/keys", "", w.AdminC)); len(got) != 0 {
		t.Fatalf("B's org %+v", got)
	}
	if rec := f.do("GET", "/app/admin/orgs/"+uuid.NewString()+"/ai/keys", "", w.AdminC); rec.Code != 404 {
		t.Fatalf("unknown org: %d", rec.Code)
	}
	// Opens with the org's binding.
	k, err := dbq.New(f.owner).GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: w.A.Org.ID, Provider: "anthropic"})
	if err != nil {
		t.Fatal(err)
	}
	if p, err := f.svc.openOrgKey(k); err != nil || string(p) != "sk-ant-orgkey-9876" || k.CreatedBy == nil || *k.CreatedBy != w.Admin.ID {
		t.Fatalf("open org key: %q %v", p, err)
	}
	// Professors never reach the admin routes (the registry: 403).
	if rec := f.do("GET", base+"/keys", "", w.ProfA); rec.Code != 403 {
		t.Fatalf("prof on admin: %d", rec.Code)
	}

	// Class switches.
	c1 := seedClass(t, f.owner, w.A, "B-Réseaux")
	c2 := seedClass(t, f.owner, w.A, "A-Algo")
	other := seedClass(t, f.owner, w.B, "Other org")
	rec := f.do("GET", base+"/classes", "", w.AdminC)
	var lst struct {
		Classes []ClassView
		Next    *struct {
			AfterTitle string `json:"after_title"`
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &lst); err != nil || rec.Code != 200 {
		t.Fatalf("classes: %d %s", rec.Code, rec.Body)
	}
	if len(lst.Classes) != 2 || lst.Classes[0].ID != c2.ID || lst.Classes[1].ID != c1.ID || lst.Classes[0].OrgKeyEnabled || lst.Next != nil {
		t.Fatalf("classes %+v", lst)
	}
	if lst.Classes[0].OwnerName == "" {
		t.Fatalf("owner name missing %+v", lst.Classes[0])
	}
	// Keyset: after the first.
	rec = f.do("GET", base+"/classes?after_title="+urlq(c2.Title)+"&after_id="+c2.ID.String(), "", w.AdminC)
	if !strings.Contains(rec.Body.String(), c1.ID.String()) || strings.Contains(rec.Body.String(), c2.ID.String()) {
		t.Fatalf("page 2: %s", rec.Body)
	}
	if rec := f.do("GET", base+"/classes?after_title=x", "", w.AdminC); rec.Code != 400 {
		t.Fatalf("half cursor: %d", rec.Code)
	}

	if rec := f.do("PUT", base+"/classes/"+c1.ID.String(), `{"org_key_enabled":true}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("switch on: %d %s", rec.Code, rec.Body)
	}
	// Same value again: no second audit row.
	if rec := f.do("PUT", base+"/classes/"+c1.ID.String(), `{"org_key_enabled":true}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("switch again: %d %s", rec.Code, rec.Body)
	}
	var on bool
	if err := f.owner.QueryRow(ctx, `SELECT ai_org_key_enabled FROM classes WHERE id = $1`, c1.ID).Scan(&on); err != nil || !on {
		t.Fatalf("stored %v %v", on, err)
	}
	// A class of another org, through this org's URL: 404 (RLS and the filter).
	if rec := f.do("PUT", base+"/classes/"+other.ID.String(), `{"org_key_enabled":true}`, w.AdminC); rec.Code != 404 {
		t.Fatalf("other org's class: %d", rec.Code)
	}
	if rec := f.do("PUT", base+"/classes/"+c1.ID.String(), `{}`, w.AdminC); rec.Code != 400 {
		t.Fatalf("empty body: %d", rec.Code)
	}

	if rec := f.do("DELETE", base+"/keys/anthropic", "", w.AdminC); rec.Code != 204 {
		t.Fatalf("org delete: %d", rec.Code)
	}
	a := auditText(t, f)
	if strings.Count(a, "class.ai_org_key_changed") != 1 || strings.Count(a, "ai.key_set") != 1 || strings.Count(a, "ai.key_deleted") != 1 || strings.Contains(a, "orgkey") || strings.Contains(a, "9876") {
		t.Fatalf("audit:\n%s", a)
	}
}

func urlq(s string) string { return url.QueryEscape(s) }

func TestRekey(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	if rec := f.do("PUT", "/app/ai/keys/gemini", `{"key":"gm-prof-key-1111","model":"gemini-x"}`, w.ProfA); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := f.do("PUT", "/app/admin/orgs/"+w.A.Org.ID.String()+"/ai/keys/openai", `{"key":"sk-org-key-2222","model":"gpt-x"}`, w.AdminC); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	both := mustRing(t, ring1+","+ring2)
	n, err := Rekey(ctx, f.owner, both)
	if err != nil || n != 2 {
		t.Fatalf("rekey: %d %v", n, err)
	}
	if n, err := Rekey(ctx, f.owner, both); err != nil || n != 0 {
		t.Fatalf("rekey again: %d %v", n, err)
	}
	// Only the new version is needed now.
	only2 := &Service{ring: mustRing(t, ring2)}
	q := dbq.New(f.owner)
	pk, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "gemini"})
	ok, _ := q.GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: w.A.Org.ID, Provider: "openai"})
	if p, err := only2.openProfessorKey(pk); err != nil || string(p) != "gm-prof-key-1111" || pk.KeyVersion != 2 {
		t.Fatalf("prof after rekey: %q %v", p, err)
	}
	if p, err := only2.openOrgKey(ok); err != nil || string(p) != "sk-org-key-2222" || ok.KeyVersion != 2 {
		t.Fatalf("org after rekey: %q %v", p, err)
	}
	// A keyring missing the rows' version stops without touching them.
	if _, err := Rekey(ctx, f.owner, mustRing(t, "3:AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM=")); !errors.Is(err, keyring.ErrUnknownVersion) {
		t.Fatalf("missing version: %v", err)
	}
	pk2, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "gemini"})
	if !bytes.Equal(pk2.Ciphertext, pk.Ciphertext) || !bytes.Equal(pk2.Nonce, pk.Nonce) || pk2.KeyVersion != 2 {
		t.Fatalf("row changed: %+v", pk2)
	}
}

func TestRegistry(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	if n := authztest.CheckRegistry(t, f.h, f.w, f.reg.Routes()); n != 33 {
		t.Fatalf("checked %d routes", n)
	}
}

// The key moved between providers, tables or orgs does not open.
func TestSwappedAcrossBindings(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	put := func(path string, c *http.Cookie) {
		t.Helper()
		if rec := f.do("PUT", path, `{"key":"sk-binding-test-key","model":"m"}`, c); rec.Code != 200 {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	put("/app/ai/keys/openai", w.ProfA)
	put("/app/ai/keys/gemini", w.ProfA)
	put("/app/admin/orgs/"+w.A.Org.ID.String()+"/ai/keys/openai", w.AdminC)
	put("/app/admin/orgs/"+w.B.Org.ID.String()+"/ai/keys/openai", w.AdminC)
	q := dbq.New(f.owner)
	pOpen, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "openai"})
	pGem, _ := q.GetProfessorAIKey(ctx, dbq.GetProfessorAIKeyParams{OwnerID: w.A.Professor.ID, Provider: "gemini"})
	oA, _ := q.GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: w.A.Org.ID, Provider: "openai"})
	oB, _ := q.GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: w.B.Org.ID, Provider: "openai"})

	// Another provider of the same professor.
	g := pGem
	g.Ciphertext, g.Nonce, g.KeyVersion = pOpen.Ciphertext, pOpen.Nonce, pOpen.KeyVersion
	if _, err := f.svc.openProfessorKey(g); !errors.Is(err, keyring.ErrOpen) {
		t.Fatalf("across providers: %v", err)
	}
	// Professor row into the org table.
	o := oA
	o.Ciphertext, o.Nonce = pOpen.Ciphertext, pOpen.Nonce
	if _, err := f.svc.openOrgKey(o); !errors.Is(err, keyring.ErrOpen) {
		t.Fatalf("professor to org: %v", err)
	}
	// Org A's key into org B's row.
	b := oB
	b.Ciphertext, b.Nonce = oA.Ciphertext, oA.Nonce
	if _, err := f.svc.openOrgKey(b); !errors.Is(err, keyring.ErrOpen) {
		t.Fatalf("org A to org B: %v", err)
	}
	// created_by is the first saver; a label-only save keeps it.
	if rec := f.do("PUT", "/app/admin/orgs/"+w.A.Org.ID.String()+"/ai/keys/openai", `{"model":"m2"}`, w.AdminC); rec.Code != 200 {
		t.Fatalf("relabel: %d %s", rec.Code, rec.Body)
	}
	oA2, _ := q.GetOrgAIKey(ctx, dbq.GetOrgAIKeyParams{OrgID: w.A.Org.ID, Provider: "openai"})
	if oA2.CreatedBy == nil || *oA2.CreatedBy != w.Admin.ID || oA2.Model != "m2" || !bytes.Equal(oA2.Ciphertext, oA.Ciphertext) {
		t.Fatalf("org relabel %+v", oA2)
	}
}

// A label-only save racing a deletion waits for it and never brings the
// deleted key back (the save locks the row it keeps the key of).
func TestSaveDoesNotResurrectDeletedKey(t *testing.T) {
	f := newFixture(t, mustRing(t, ring1))
	w := f.w
	if rec := f.do("PUT", "/app/ai/keys/openai", `{"key":"sk-to-be-deleted-1","model":"m"}`, w.ProfA); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	tx, err := f.owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM professor_ai_keys WHERE owner_id = $1`, w.A.Professor.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder)
	go func() { done <- f.do("PUT", "/app/ai/keys/openai", `{"label":"x","model":"m"}`, w.ProfA) }()
	select {
	case rec := <-done:
		t.Fatalf("the save did not wait for the deletion: %d %s", rec.Code, rec.Body)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	rec := <-done
	if rec.Code != 400 || errCode(rec) != "key_required" {
		t.Fatalf("after the deletion: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM professor_ai_keys WHERE owner_id = $1`, w.A.Professor.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("resurrected: %d %v", n, err)
	}
}

// TestBaseURLInsecureLocal: plain http is accepted on save only in
// insecure-local mode (AI_ALLOW_INSECURE_LOCAL) and only to a loopback host,
// as the netguard client calls it (M9-T02c, the local fake provider).
func TestBaseURLInsecureLocal(t *testing.T) {
	local := []string{"http://127.0.0.1:8099/v1", "http://localhost/v1", "http://[::1]:8099/v1", "http://fake.localhost/v1"}
	for _, u := range local {
		if _, err := cleanBaseURL(u, false); err == nil {
			t.Errorf("%s accepted without insecure-local", u)
		}
		got, err := cleanBaseURL(u, true)
		if err != nil || got != u {
			t.Errorf("%s with insecure-local: %q %v", u, got, err)
		}
	}
	for _, u := range []string{"http://10.0.0.1/v1", "http://api.example.com/v1", "http://127.0.0.1.nip.io/v1", "http://169.254.169.254/v1", "ftp://127.0.0.1/v1", "http://u:p@127.0.0.1/v1"} {
		if _, err := cleanBaseURL(u, true); err == nil {
			t.Errorf("%s accepted with insecure-local", u)
		}
	}
	if _, err := cleanBaseURL("https://api.example.com/v1", true); err != nil {
		t.Errorf("https refused with insecure-local: %v", err)
	}
}
