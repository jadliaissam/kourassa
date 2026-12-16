package surveys

// The public link's in-process guards (unit): the signed form token (the
// minimum fill time, the expiry, the one-use nonce given back on failure),
// the proof-of-work and the device hash.

import (
	"crypto/sha256"
	"errors"
	"math/bits"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

func errCodeOf(err error) string {
	var he *httpx.Error
	if errors.As(err, &he) {
		return he.Code
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

func TestFormToken(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	g := newPublicGuard(Config{}.withDefaults())
	g.now = func() time.Time { return now }
	survey, other := uuid.New(), uuid.New()
	tok := g.formToken(survey)

	if _, err := g.checkForm(tok, survey); errCodeOf(err) != "too_fast" {
		t.Errorf("at once: %v", err)
	}
	now = now.Add(3 * time.Second)
	if _, err := g.checkForm(tok, other); errCodeOf(err) != "invalid_form_token" {
		t.Errorf("another survey: %v", err)
	}
	// Each changes the token, whatever its first and last characters are.
	first, last := "A", "AA"
	if tok[0] == 'A' {
		first = "B"
	}
	if tok[len(tok)-2:] == "AA" {
		last = "BB"
	}
	for _, bad := range []string{"", "x", tok + "x", first + tok[1:], tok[:len(tok)-2] + last} {
		if _, err := g.checkForm(bad, survey); errCodeOf(err) != "invalid_form_token" {
			t.Errorf("token %q: %v", bad, err)
		}
	}
	release, err := g.checkForm(tok, survey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := g.checkForm(tok, survey); errCodeOf(err) != "form_token_used" {
		t.Errorf("used twice: %v", err)
	}
	release() // a failed submit gives it back
	if _, err := g.checkForm(tok, survey); err != nil {
		t.Errorf("given back: %v", err)
	}

	late := g.formToken(survey)
	now = now.Add(formTTL + time.Second)
	if _, err := g.checkForm(late, survey); errCodeOf(err) != "invalid_form_token" {
		t.Errorf("expired: %v", err)
	}
	// Another process's secret does not verify.
	g2 := newPublicGuard(Config{}.withDefaults())
	g2.now = g.now
	fresh := g2.formToken(survey)
	now = now.Add(time.Minute)
	if _, err := g.checkForm(fresh, survey); errCodeOf(err) != "invalid_form_token" {
		t.Errorf("foreign secret: %v", err)
	}
}

func TestProofOfWork(t *testing.T) {
	tok := "form-token"
	if !powOK(tok, "", 0) {
		t.Error("no work asked")
	}
	found := ""
	for i := range 1 << 20 {
		n := strconv.Itoa(i)
		sum := sha256.Sum256([]byte(tok + ":" + n))
		if sum[0] == 0 && sum[1] < 0x10 { // 12 zero bits
			found = n
			break
		}
	}
	if found == "" {
		t.Fatal("no nonce found")
	}
	lz := func(s string) int {
		sum := sha256.Sum256([]byte(s))
		n := 0
		for _, b := range sum {
			if b == 0 {
				n += 8
				continue
			}
			n += bits.LeadingZeros8(b)
			break
		}
		return n
	}
	z := lz(tok + ":" + found)
	if z < 12 || !powOK(tok, found, 12) || !powOK(tok, found, z) {
		t.Errorf("nonce %s (%d bits) refused", found, z)
	}
	if powOK(tok, found, z+1) {
		t.Errorf("%d bits accepted for a %d-bit nonce", z+1, z)
	}
	if o := lz("other-token:" + found); powOK("other-token", found, o+1) {
		t.Error("the nonce is not bound to its token")
	}
	for _, bad := range []string{"", "a b", "x:y", string(make([]byte, 65))} {
		if powOK(tok, bad, 1) {
			t.Errorf("nonce %q accepted", bad)
		}
	}
}

func TestDeviceHash(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	if string(deviceHash(a, "dev")) == string(deviceHash(b, "dev")) {
		t.Error("one device hashes alike in two surveys")
	}
	if len(deviceHash(a, "dev")) != 32 {
		t.Error("not SHA-256")
	}
}

func TestNewToken(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		tok := newToken()
		if len(tok) != 32 || !tokenRe.MatchString(tok) || seen[tok] {
			t.Fatalf("token %q", tok)
		}
		seen[tok] = true
	}
}
