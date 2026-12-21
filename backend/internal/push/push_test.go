package push_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/jobs"
	"github.com/jadliaissam/kourassa/backend/internal/notify"
	"github.com/jadliaissam/kourassa/backend/internal/push"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

var ctx = context.Background()

type fakeSender struct {
	mu   sync.Mutex
	sent []string
	bad  map[string]bool
}

func (f *fakeSender) Send(_ context.Context, token string, data map[string]string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bad[token] {
		return push.ErrTokenInvalid
	}
	f.sent = append(f.sent, token+":"+data["kind"])
	return nil
}

type fixture struct {
	h      http.Handler
	owner  *pgxpool.Pool
	api    *pgxpool.Pool
	w      *authztest.World
	svc    *push.Service
	sender *fakeSender
}

func newFixture(t *testing.T, mut ...func(*config.Config)) *fixture {
	t.Helper()
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	for _, m := range mut {
		m(&cfg)
	}
	authn := auth.New(cfg, api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, authn)
	f := &fixture{h: mux, owner: owner, api: api, w: authztest.NewWorld(t, authn, owner), sender: &fakeSender{bad: map[string]bool{}}}
	f.svc = push.New(cfg, api, f.sender)
	f.svc.Routes(reg)
	return f
}

func (f *fixture) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := f.owner.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f *fixture) put(c *http.Cookie, body string) int {
	return authztest.Request(f.h, "PUT", "/app/me/push-device", body, c).Code
}

func TestDeviceRoutes(t *testing.T) {
	f := newFixture(t)
	if code := f.put(f.w.StudentAC, `{"token":"tok-1","platform":"android","app_version":"0.2.0","locale":"ar"}`); code != http.StatusNoContent {
		t.Fatalf("register: %d", code)
	}
	if n := f.count(t, `SELECT count(*) FROM push_devices WHERE token = 'tok-1' AND account_id = $1 AND locale = 'ar'`, f.w.StudentA.ID); n != 1 {
		t.Errorf("device rows %d", n)
	}
	// The token moves to the account that registers it last.
	if code := f.put(f.w.ProfA, `{"token":"tok-1"}`); code != http.StatusNoContent {
		t.Fatalf("re-register: %d", code)
	}
	if n := f.count(t, `SELECT count(*) FROM push_devices WHERE token = 'tok-1' AND account_id = $1`, f.w.A.Professor.ID); n != 1 {
		t.Errorf("moved: %d", n)
	}
	// Another account cannot remove it.
	if rec := authztest.Request(f.h, "DELETE", "/app/me/push-device", `{"token":"tok-1"}`, f.w.StudentAC); rec.Code != http.StatusNoContent {
		t.Fatalf("delete other: %d", rec.Code)
	}
	if n := f.count(t, `SELECT count(*) FROM push_devices`); n != 1 {
		t.Errorf("removed by another account")
	}
	if rec := authztest.Request(f.h, "DELETE", "/app/me/push-device", `{"token":"tok-1"}`, f.w.ProfA); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", rec.Code)
	}
	if n := f.count(t, `SELECT count(*) FROM push_devices`); n != 0 {
		t.Errorf("not removed")
	}
	for _, body := range []string{`{"token":""}`, `{"token":"a b"}`, `{"token":"x","platform":"ios"}`} {
		if code := f.put(f.w.ProfA, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	// Without a session: 401; under impersonation: refused.
	if code := f.put(nil, `{"token":"t"}`); code != http.StatusUnauthorized {
		t.Errorf("anonymous: %d", code)
	}
	f.w.EnsureImpersonation(t)
	if code := f.put(f.w.ImpersonatingA, `{"token":"t"}`); code != http.StatusForbidden {
		t.Errorf("impersonation: %d", code)
	}
	// At most MaxDevices per account.
	for i := range push.MaxDevices + 2 {
		f.put(f.w.ProfA, `{"token":"t`+strings.Repeat("x", i+1)+`"}`)
	}
	if n := f.count(t, `SELECT count(*) FROM push_devices WHERE account_id = $1`, f.w.A.Professor.ID); n != push.MaxDevices {
		t.Errorf("devices kept: %d", n)
	}
}

func TestAndroidSettings(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.AndroidMinVersion = "1.2.3" })
	rec := authztest.Request(f.h, "GET", "/public/app/android", "", nil)
	var b struct {
		MinVersion  string `json:"min_version"`
		DownloadURL string `json:"download_url"`
		Push        bool   `json:"push"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil || b.MinVersion != "1.2.3" || !strings.HasSuffix(b.DownloadURL, "/kourassa.apk") || !b.Push {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestAssetLinks(t *testing.T) {
	if code := authztest.Request(newFixture(t).h, "GET", "/.well-known/assetlinks.json", "", nil).Code; code != http.StatusNotFound {
		t.Errorf("unset: %d, want 404", code)
	}
	fp := strings.TrimSuffix(strings.Repeat("AB:", 32), ":")
	rec := authztest.Request(newFixture(t, func(c *config.Config) { c.AndroidCertSHA256 = []string{fp} }).h, "GET", "/.well-known/assetlinks.json", "", nil)
	var b []struct {
		Relation []string `json:"relation"`
		Target   struct {
			Namespace string   `json:"namespace"`
			Package   string   `json:"package_name"`
			Certs     []string `json:"sha256_cert_fingerprints"`
		} `json:"target"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil || len(b) != 1 ||
		b[0].Target.Package != "online.kourassa.app" || b[0].Target.Namespace != "android_app" || len(b[0].Target.Certs) != 1 || b[0].Target.Certs[0] != fp {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestTellQueuesAndJobPushes(t *testing.T) {
	f := newFixture(t)
	student, prof := f.w.StudentA.ID, f.w.A.Professor.ID
	f.put(f.w.StudentAC, `{"token":"good"}`)
	f.put(f.w.ProfA, `{"token":"stale"}`)
	f.sender.bad["stale"] = true

	tell := func(recipients []uuid.UUID, kind string) {
		t.Helper()
		err := db.InTx(ctx, f.api, db.Scope{OrgID: f.w.A.Org.ID}, func(tx pgx.Tx) error {
			return notify.Tell(ctx, dbq.New(tx), recipients, kind)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// A recipient without a device queues nothing.
	tell([]uuid.UUID{f.w.B.Professor.ID}, "join.approved")
	if n := f.count(t, `SELECT count(*) FROM jobs WHERE kind = 'push.notify'`); n != 0 {
		t.Fatalf("jobs for no device: %d", n)
	}
	tell([]uuid.UUID{student, prof, f.w.B.Professor.ID}, "grades.published")
	var payload []byte
	if err := f.owner.QueryRow(ctx, `SELECT payload FROM jobs WHERE kind = 'push.notify'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Handler()(ctx, jobs.Job{Kind: push.KindNotify, Payload: payload}); err != nil {
		t.Fatal(err)
	}
	if len(f.sender.sent) != 1 || f.sender.sent[0] != "good:grades.published" {
		t.Errorf("sent %v", f.sender.sent)
	}
	if n := f.count(t, `SELECT count(*) FROM push_devices WHERE token = 'stale'`); n != 0 {
		t.Errorf("invalid token kept")
	}
}

func TestPushKinds(t *testing.T) {
	f := newFixture(t, func(c *config.Config) { c.PushKinds = []string{"grades.published"} })
	if !f.svc.Pushed("grades.published") || f.svc.Pushed("join.approved") {
		t.Error("PUSH_KINDS list")
	}
	none := newFixture(t, func(c *config.Config) { c.PushKinds = []string{"none"} })
	if none.svc.Pushed("grades.published") {
		t.Error("PUSH_KINDS none")
	}
}
