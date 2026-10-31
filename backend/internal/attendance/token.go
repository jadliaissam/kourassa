package attendance

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// The check-in credentials (M1-T11) all derive from the session's secret:
//   - the token, in the QR deep link /c/<session>#t=<token>: 16 base64url
//     characters (96 bits), unguessable;
//   - the code, typed from the projector: 6 characters of codeAlphabet;
//   - the ticket, issued for a valid token before login and redeemed after
//     it: <issued unix>.<mac>, bound to the session.
// Token and code change every step (the class's qr_step_seconds, 20 s by
// default) and the previous step's are still accepted (one-step grace), so
// one lives at most two steps.

const (
	// codeAlphabet has no 0/O, 1/I/L: what a student reads off a projector.
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	codeLen      = 6
	tokenBytes   = 12
	// TicketTTL is how long a pre-login ticket waits for the student's login.
	TicketTTL = 3 * time.Minute
)

func mac(secret []byte, purpose string, session uuid.UUID, n int64) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(purpose))
	m.Write(session[:])
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(n))
	m.Write(b[:])
	return m.Sum(nil)
}

func step(at time.Time, stepSeconds int32) int64 { return at.Unix() / int64(stepSeconds) }

func tokenAt(secret []byte, session uuid.UUID, n int64) string {
	return base64.RawURLEncoding.EncodeToString(mac(secret, "token", session, n)[:tokenBytes])
}

func codeAt(secret []byte, session uuid.UUID, n int64) string {
	v := binary.BigEndian.Uint64(mac(secret, "code", session, n))
	var b [codeLen]byte
	for i := range b {
		b[i] = codeAlphabet[v%uint64(len(codeAlphabet))]
		v /= uint64(len(codeAlphabet))
	}
	return string(b[:])
}

// Code is what the projector shows for a session at a moment.
type Code struct {
	Token string `json:"token"`
	Code  string `json:"code"`
	// ValidUntil is the end of the current step: the projector refreshes then
	// (the grace keeps the old one valid for one more step).
	ValidUntil  time.Time `json:"valid_until"`
	StepSeconds int32     `json:"step_seconds"`
}

// CurrentCode is the session's token and code at now.
func CurrentCode(secret []byte, session uuid.UUID, stepSeconds int32, now time.Time) Code {
	n := step(now, stepSeconds)
	return Code{Token: tokenAt(secret, session, n), Code: codeAt(secret, session, n),
		ValidUntil: time.Unix((n+1)*int64(stepSeconds), 0).UTC(), StepSeconds: stepSeconds}
}

// validAt reports whether want, made by gen, is the current or the
// previous step's at now. The comparison is constant-time.
func validAt(gen func([]byte, uuid.UUID, int64) string, secret []byte, session uuid.UUID, stepSeconds int32, now time.Time, want string) bool {
	n := step(now, stepSeconds)
	ok := false
	for _, k := range []int64{n, n - 1} {
		if hmac.Equal([]byte(gen(secret, session, k)), []byte(want)) {
			ok = true
		}
	}
	return ok
}

// ValidToken reports whether token is the session's QR token at now.
func ValidToken(secret []byte, session uuid.UUID, stepSeconds int32, now time.Time, token string) bool {
	return len(token) == base64.RawURLEncoding.EncodedLen(tokenBytes) && validAt(tokenAt, secret, session, stepSeconds, now, token)
}

// NormalizeCode is a typed code as compared: upper case, without the
// spaces and dashes a student may type.
func NormalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '-' {
			return -1
		}
		return r
	}, strings.ToUpper(code))
}

// ValidCode reports whether code (as typed) is the session's code at now.
func ValidCode(secret []byte, session uuid.UUID, stepSeconds int32, now time.Time, code string) bool {
	code = NormalizeCode(code)
	return len(code) == codeLen && validAt(codeAt, secret, session, stepSeconds, now, code)
}

// NewTicket is the pre-login ticket for a token scanned at issued.
func NewTicket(secret []byte, session uuid.UUID, issued time.Time) string {
	u := issued.Unix()
	return strconv.FormatInt(u, 10) + "." + base64.RawURLEncoding.EncodeToString(mac(secret, "ticket", session, u))
}

// ParseTicket checks a ticket's signature and age and returns when its token
// was scanned. expired is true for a genuine ticket past TicketTTL.
func ParseTicket(secret []byte, session uuid.UUID, now time.Time, ticket string) (issued time.Time, ok, expired bool) {
	ts, sig, found := strings.Cut(ticket, ".")
	if !found {
		return time.Time{}, false, false
	}
	u, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return time.Time{}, false, false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, mac(secret, "ticket", session, u)) {
		return time.Time{}, false, false
	}
	issued = time.Unix(u, 0).UTC()
	// This server issued it on its own clock: a future scan time is not ours.
	if now.Sub(issued) > TicketTTL || issued.After(now) {
		return issued, false, true
	}
	return issued, true, false
}
