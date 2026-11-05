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
