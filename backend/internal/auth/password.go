// Package auth is password login, server-side sessions and the session
// middleware. Sessions are rows in `sessions` keyed by the SHA-256 of a random
// token that lives only in an httpOnly cookie.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// argon2id parameters for new hashes (OWASP minimum: m = 19 MiB, t = 2, p = 1).
// Older, heavier hashes (64 MiB) are replaced at the next sign-in (upgradeHash).
// Verify reads the parameters from the stored hash, so they can be raised
// later without invalidating existing passwords.
const (
	defaultArgonMemoryKiB = 19 * 1024
	argonTime             = 2
	argonThreads          = 1
	argonSaltLen          = 16
	argonKeyLen           = 32

	// Limits on parameters read from a stored hash, so a corrupt row cannot
	// make a login allocate gigabytes.
	maxArgonMemoryKiB = 256 * 1024
	maxArgonTime      = 10
	maxArgonThreads   = 8
)

// argonMemoryKiB is a variable only so tests can make hashing cheap.
var argonMemoryKiB uint32 = defaultArgonMemoryKiB

// Password length bounds for new passwords (the login endpoint only caps the
// length, so old passwords keep working if the minimum is raised).
const (
	MinPasswordLen = 10
	MaxPasswordLen = 256
)

// ValidatePassword checks a new password against the length bounds (in bytes).
func ValidatePassword(pw string) error {
	if len(pw) < MinPasswordLen {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLen)
	}
	if len(pw) > MaxPasswordLen {
		return fmt.Errorf("password must be at most %d characters", MaxPasswordLen)
	}
	return nil
}

// Hasher computes and verifies argon2id hashes with at most `concurrency`
// computations at once (19 MiB each, 64 MiB for an older hash until its
// upgrade), so a burst of logins cannot exhaust memory on the small VPS:
// extra callers wait for a slot, at most maxWait (then 503 rate_limited,
// SG-T02h), or until their context ends.
type Hasher struct {
	slots   chan struct{}
	maxWait time.Duration

	dummy string // a valid hash of a throwaway password, for VerifyDummy
}

// NewHasher returns a Hasher that runs at most concurrency hashes at once.
func NewHasher(concurrency int) *Hasher {
	h := &Hasher{slots: make(chan struct{}, max(concurrency, 1))}
	// Computed up front, so no login pays for it (a timing signal).
	d, err := h.Hash(context.Background(), "dummy password for timing")
	if err != nil {
		panic("auth: cannot compute the dummy hash: " + err.Error()) // crypto/rand failed
	}
	h.dummy = d
	return h
}

// DefaultHashWait bounds the wait for a hash slot when none is set.
const DefaultHashWait = 5 * time.Second

// WithMaxWait sets the longest wait for a slot (d <= 0: DefaultHashWait).
func (h *Hasher) WithMaxWait(d time.Duration) *Hasher {
	if d <= 0 {
		d = DefaultHashWait
	}
	h.maxWait = d
	return h
}

func (h *Hasher) acquire(ctx context.Context) (release func(), err error) {
	select {
	case h.slots <- struct{}{}:
		return func() { <-h.slots }, nil
	default:
	}
	wait := h.maxWait
	if wait <= 0 {
		wait = DefaultHashWait
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case h.slots <- struct{}{}:
		return func() { <-h.slots }, nil
	case <-t.C:
		return nil, httpx.Overloaded(time.Second)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Hash returns the PHC-encoded argon2id hash of password with a random salt.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	release, err := h.acquire(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		argonMemoryKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// Verify reports whether password matches the encoded hash. A malformed hash
// is an error (not a mismatch).
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (bool, error) {
	p, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	release, err := h.acquire(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	key := argon2.IDKey([]byte(password), p.salt, p.time, p.memory, p.threads, uint32(len(p.key)))
	return subtle.ConstantTimeCompare(key, p.key) == 1, nil
}

// NeedsRehash reports whether a stored hash uses other parameters than the
// current ones, so a successful sign-in can replace it.
func NeedsRehash(encoded string) bool {
	p, err := parseHash(encoded)
	return err == nil && (p.memory != argonMemoryKiB || p.time != argonTime || uint32(p.threads) != argonThreads)
}

// VerifyDummy spends the same time as a real verification and always reports a
// mismatch. Login calls it for unknown or password-less accounts, so response
// time does not reveal which emails exist.
func (h *Hasher) VerifyDummy(ctx context.Context, password string) error {
	_, err := h.Verify(ctx, password, h.dummy)
	return err
}

type hashParams struct {
	memory, time uint32
	threads      uint8
	salt, key    []byte
}

var errBadHash = errors.New("malformed argon2id hash")

func parseHash(encoded string) (p hashParams, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return p, errBadHash
	}
	var version int
	if n, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || n != 1 || version != argon2.Version {
		return p, errBadHash
	}
	var threads uint32
	if n, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.memory, &p.time, &threads); err != nil || n != 3 {
		return p, errBadHash
	}
	if p.memory < 8 || p.memory > maxArgonMemoryKiB || p.time < 1 || p.time > maxArgonTime || threads < 1 || threads > maxArgonThreads {
		return p, errBadHash
	}
	p.threads = uint8(threads)
	if p.salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil || len(p.salt) < 8 {
		return p, errBadHash
	}
	if p.key, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil || len(p.key) < 16 {
		return p, errBadHash
	}
	return p, nil
}
