package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/surveys"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// A flood of the public routes is refused cheaply (503 rate_limited with a
// Retry-After) by the per-process gates, while a signed-in request and the
// health checks are still served (SG-T02h).
func TestPublicFloodLeavesSignedInAppServed(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	cfg := config.Default()
	cfg.SurveyPublicRatePerSec, cfg.SurveyPublicBurst = 1, 3
	cfg.AuthRatePerSec, cfg.AuthBurst = 1, 3
	svc := auth.New(cfg, api)
	world := authztest.NewWorld(t, svc, owner)
	h := New(cfg, api, Services{Auth: svc, Surveys: surveys.New(api, surveys.Config{ReadPerIPMin: 10000, MissPerIPMin: 10000})})

	token := strings.Repeat("a", 40)
	flood := func(method, path, body string) (refused int) {
		for range 30 {
			rec := authztest.Request(h, method, path, body, nil)
			if rec.Code == http.StatusServiceUnavailable {
				refused++
				var code string
				if b := rec.Body.String(); strings.Contains(b, `"rate_limited"`) {
					code = "rate_limited"
				}
				if code != "rate_limited" || rec.Header().Get("Retry-After") == "" {
					t.Fatalf("%s %s refusal: %s Retry-After=%q", method, path, rec.Body, rec.Header().Get("Retry-After"))
				}
			}
		}
		return refused
	}
	if n := flood("GET", "/public/surveys/"+token, ""); n < 20 {
		t.Errorf("survey flood: %d of 30 refused, want most", n)
	}
	if n := flood("POST", "/app/auth/login", `{"email":"x@example.test","password":"wrong password!"}`); n < 20 {
		t.Errorf("login flood: %d of 30 refused, want most", n)
	}
	// The sign-in gate is apart: the other public routes still answer.
	if rec := authztest.Request(h, "GET", "/public/auth/providers", "", nil); rec.Code != http.StatusOK {
		t.Errorf("providers during the sign-in flood: %d", rec.Code)
	}
	if rec := authztest.Request(h, "GET", "/app/me", "", world.ProfA); rec.Code != http.StatusOK {
		t.Errorf("signed-in request during the flood: %d %s", rec.Code, rec.Body)
	}
	if rec := authztest.Request(h, "GET", "/healthz", "", nil); rec.Code != http.StatusOK {
		t.Errorf("healthz during the flood: %d", rec.Code)
	}
	if rec := authztest.Request(h, "POST", "/app/auth/logout", "", world.ProfB); rec.Code != http.StatusNoContent {
		t.Errorf("logout during the flood: %d", rec.Code)
	}
}
