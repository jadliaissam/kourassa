package contact_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/auth"
	"github.com/jadliaissam/kourassa/backend/internal/authz"
	"github.com/jadliaissam/kourassa/backend/internal/authz/authztest"
	"github.com/jadliaissam/kourassa/backend/internal/config"
	"github.com/jadliaissam/kourassa/backend/internal/contact"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

func TestMain(m *testing.M) { testdb.Main(m) }

// TestContact (M1-T25): a valid message is emailed to each active platform
// admin; invalid fields are refused; a filled honeypot is answered 202 and
// dropped; the 4th message in an hour from one IP is refused (429).
func TestContact(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	mux := http.NewServeMux()
	reg := authz.NewRegistry(mux, svc)
	contact.New(api, contact.Config{PerHour: 3, TrustProxyHeaders: true}).Routes(reg)
	authztest.NewWorld(t, svc, owner) // the platform admin
	ctx := context.Background()
	send := func(ip, body string) (int, string) {
		rec := authztest.Request(mux, "POST", "/public/contact", body, nil, "X-Real-IP", ip)
		code := ""
		if i := strings.Index(rec.Body.String(), `"code":"`); i >= 0 {
			code = strings.SplitN(rec.Body.String()[i+8:], `"`, 2)[0]
		}
		return rec.Code, code
	}
	msg := func(name, email, role, message, website string) string {
		return fmt.Sprintf(`{"name":%q,"email":%q,"role":%q,"message":%q,"website":%q}`, name, email, role, message, website)
	}
	ip := 0
	ok := msg(" Nadia Prof ", "nadia@univ.test", "professor", "Bonjour,\nje voudrais essayer Kourassa.", "")
	for name, tc := range map[string]struct {
		body, code string
	}{
		"no name":       {msg(" ", "a@b.test", "student", "x", ""), "invalid_name"},
		"control chars": {msg("Na‮dia", "a@b.test", "student", "x", ""), "invalid_name"},
		"bad email":     {msg("Nadia", "nope", "student", "x", ""), "invalid_email"},
		"bad role":      {msg("Nadia", "a@b.test", "admin", "x", ""), "invalid_role"},
		"no message":    {msg("Nadia", "a@b.test", "student", "  ", ""), "invalid_message"},
		"too long":      {msg("Nadia", "a@b.test", "student", strings.Repeat("é", 2001), ""), "invalid_message"},
	} {
		ip++
		if code, e := send(fmt.Sprintf("203.0.113.%d", ip), tc.body); code != http.StatusBadRequest || e != tc.code {
			t.Errorf("%s: %d %s", name, code, e)
		}
	}
	if code, e := send("198.51.100.2", ok); code != http.StatusAccepted {
		t.Fatalf("send: %d %s", code, e)
	}
	// The honeypot: 202, nothing sent.
	if code, _ := send("198.51.100.3", msg("Bot", "bot@spam.test", "other", "buy now", "http://spam.test")); code != http.StatusAccepted {
		t.Errorf("honeypot: %d", code)
	}
	var to, name, message string
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE payload->>'template' = 'contact'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("contact emails: %d %v", n, err)
	}
	if err := owner.QueryRow(ctx, `SELECT payload->>'to', payload->'data'->>'name', payload->'data'->>'message' FROM jobs WHERE payload->>'template' = 'contact'`).
		Scan(&to, &name, &message); err != nil || to != "admin@world.test" || name != "Nadia Prof" || message != "Bonjour,\nje voudrais essayer Kourassa." {
		t.Errorf("email: %s %q %q %v", to, name, message, err)
	}
	// The rate: 3 per IP per hour (the refused ones above counted too).
	for i := 0; i < 2; i++ {
		send("198.51.100.2", ok)
	}
	if code, _ := send("198.51.100.2", ok); code != http.StatusTooManyRequests {
		t.Errorf("4th from one IP: %d", code)
	}
}

// TestContactDailyCap (owner, Round 102): at most CONTACT_MAX_PER_DAY emails
// a day, all visitors together; counted in the database, so a restart (a
// new service) does not reset it; the honeypot does not count.
func TestContactDailyCap(t *testing.T) {
	owner, api := testdb.NewAPI(t)
	svc := auth.New(config.Default(), api)
	authztest.NewWorld(t, svc, owner) // one platform admin: one email per message
	newMux := func() *http.ServeMux {
		mux := http.NewServeMux()
		contact.New(api, contact.Config{PerHour: 100, MaxPerDay: 2, TrustProxyHeaders: true}).Routes(authz.NewRegistry(mux, svc))
		return mux
	}
	mux := newMux()
	ip := 0
	send := func(m *http.ServeMux, website string) int {
		ip++
		body := fmt.Sprintf(`{"name":"Nadia","email":"nadia@univ.test","role":"professor","message":"Bonjour","website":%q}`, website)
		return authztest.Request(m, "POST", "/public/contact", body, nil, "X-Real-IP", fmt.Sprintf("203.0.113.%d", ip)).Code
	}
	if send(mux, "") != http.StatusAccepted || send(mux, "http://spam.test") != http.StatusAccepted || send(mux, "") != http.StatusAccepted {
		t.Fatal("the first two messages (and a robot's)")
	}
	rec := authztest.Request(newMux(), "POST", "/public/contact", `{"name":"Nadia","email":"nadia@univ.test","role":"professor","message":"Bonjour","website":""}`, nil, "X-Real-IP", "198.51.100.77")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "contact_daily_limit") {
		t.Errorf("the third, after a restart: %d %s", rec.Code, rec.Body)
	}
	var n int
	if err := owner.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE payload->>'template' = 'contact'`).Scan(&n); err != nil || n != 2 {
		t.Errorf("emails queued: %d %v", n, err)
	}
}
