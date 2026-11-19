package reports

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jadliaissam/kourassa/backend/internal/authz"
)

// capture sends the log of the test to a buffer.
func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func serve(s *Service) http.Handler {
	mux := http.NewServeMux()
	s.Routes(authz.NewRegistry(mux, nil))
	return mux
}

func post(h http.Handler, ip, contentType, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/public/reports", strings.NewReader(body))
	r.RemoteAddr = ip + ":1234"
	r.Header.Set("Content-Type", contentType)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

const ttReport = `[{"type":"csp-violation","age":10,"url":"https://kourassa.test/classes/1?token=secret#x","user_agent":"Chrome/140",
 "body":{"documentURL":"https://kourassa.test/classes/1?token=secret","blockedURL":"trusted-types-sink","effectiveDirective":"require-trusted-types-for",
 "disposition":"enforce","sourceFile":"https://kourassa.test/assets/WordBagAnswer.js?v=1","lineNumber":12,"columnNumber":4,
 "sample":"Element innerHTML|<p>Ahmed's private answer</p>"}}]`

// A Reporting API batch is logged as a summary: the page and files without
// query or fragment, the directive, the sink's name, never the sample's text.
func TestReportIsLoggedAsASummary(t *testing.T) {
	logs := capture(t)
	h := serve(New(Config{}))
	if rec := post(h, "192.0.2.1", "application/reports+json", ttReport); rec.Code != http.StatusNoContent {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	out := logs.String()
	for _, want := range []string{`msg="browser report"`, "type=csp-violation", "url=https://kourassa.test/classes/1 ", "effectiveDirective=require-trusted-types-for",
		`sink="Element innerHTML"`, "sourceFile=https://kourassa.test/assets/WordBagAnswer.js ", "lineNumber=12", "disposition=enforce", "user_agent=Chrome/140"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	for _, leak := range []string{"secret", "Ahmed", "private answer", "#x"} {
		if strings.Contains(out, leak) {
			t.Errorf("log leaks %q:\n%s", leak, out)
		}
	}
}

// The report-uri format (application/csp-report) is read too; its sample
// is not a Trusted Types one, so it is dropped.
func TestLegacyCSPReport(t *testing.T) {
	logs := capture(t)
	h := serve(New(Config{}))
	body := `{"csp-report":{"document-uri":"https://kourassa.test/login?next=/x","violated-directive":"script-src-elem","blocked-uri":"https://evil.example/x.js?q=1","script-sample":"alert(document.cookie)"}}`
	if rec := post(h, "192.0.2.1", "application/csp-report", body); rec.Code != http.StatusNoContent {
		t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	out := logs.String()
	for _, want := range []string{"url=https://kourassa.test/login ", "effectiveDirective=script-src-elem", "blockedURL=https://evil.example/x.js "} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "alert") || strings.Contains(out, "next=") {
		t.Errorf("log leaks the sample or the query:\n%s", out)
	}
}

// Bounded: a body over 64 KiB, another media type and bad JSON are refused;
// at most ten reports of a batch are logged; REPORT_RATE_PER_MIN per IP.
func TestReportsAreBounded(t *testing.T) {
	logs := capture(t)
	h := serve(New(Config{PerMin: 3}))
	if rec := post(h, "192.0.2.1", "application/reports+json", "["+strings.Repeat(" ", 70<<10)+"]"); rec.Code != http.StatusBadRequest {
		t.Errorf("70 KiB: %d", rec.Code)
	}
	if rec := post(h, "192.0.2.1", "text/plain", "[]"); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: %d", rec.Code)
	}
	if rec := post(h, "192.0.2.2", "application/reports+json", "{nope"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: %d", rec.Code)
	}
	batch := "[" + strings.TrimSuffix(strings.Repeat(`{"type":"csp-violation","url":"https://kourassa.test/","body":{"effectiveDirective":"img-src"}},`, 15), ",") + "]"
	if rec := post(h, "192.0.2.2", "application/reports+json", batch); rec.Code != http.StatusNoContent {
		t.Errorf("batch: %d %s", rec.Code, rec.Body)
	}
	if n := strings.Count(logs.String(), `msg="browser report"`); n != 10 {
		t.Errorf("logged %d reports of 15, want 10", n)
	}
	if !strings.Contains(logs.String(), "dropped=5") {
		t.Errorf("no dropped count:\n%s", logs)
	}
	// 192.0.2.1 spends its third, then is refused.
	if rec := post(h, "192.0.2.1", "application/reports+json", "[]"); rec.Code != http.StatusNoContent {
		t.Errorf("third from one IP: %d", rec.Code)
	}
	rec := post(h, "192.0.2.1", "application/reports+json", "[]")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("fourth from one IP: %d %v", rec.Code, rec.Header())
	}
	if rec := post(h, "192.0.2.3", "application/reports+json", "[]"); rec.Code != http.StatusNoContent {
		t.Errorf("another IP: %d", rec.Code)
	}
}

// A report from another site is refused like any cross-site write (the
// registry's Origin check); the page's own origin is accepted.
func TestReportOrigin(t *testing.T) {
	capture(t)
	h := serve(New(Config{}))
	if rec := post(h, "192.0.2.1", "application/reports+json", "[]", "Origin", "https://evil.example"); rec.Code != http.StatusForbidden {
		t.Errorf("cross-site: %d", rec.Code)
	}
	if rec := post(h, "192.0.2.1", "application/reports+json", "[]", "Origin", "http://example.com"); rec.Code != http.StatusNoContent {
		t.Errorf("same origin: %d %s", rec.Code, rec.Body)
	}
	// An opaque origin: accepted on this log-only route.
	if rec := post(h, "192.0.2.1", "application/reports+json", ttReport, "Origin", "null"); rec.Code != http.StatusNoContent {
		t.Errorf("Origin: null: %d %s", rec.Code, rec.Body)
	}
}

// Only CSP reports are logged: deprecation, intervention and crash reports
// (Reporting-Endpoints names no default endpoint) are dropped unlogged.
func TestOtherReportTypesAreDropped(t *testing.T) {
	logs := capture(t)
	h := serve(New(Config{}))
	body := `[{"type":"deprecation","url":"https://kourassa.test/","body":{"id":"X"}},{"type":"crash","url":"https://kourassa.test/","body":{"reason":"oom"}},{"type":"intervention","url":"https://kourassa.test/","body":{"id":"Y"}}]`
	if rec := post(h, "192.0.2.1", "application/reports+json", body); rec.Code != http.StatusNoContent {
		t.Fatalf("other types: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(logs.String(), "browser report") {
		t.Errorf("other types logged:\n%s", logs)
	}
}
