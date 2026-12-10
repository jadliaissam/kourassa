package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHashVerify(t *testing.T) {
	h := NewHasher(2)
	ctx := context.Background()
	hash, err := h.Hash(ctx, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, fmt.Sprintf("$argon2id$v=19$m=%d,t=2,p=1$", argonMemoryKiB)) {
		t.Fatalf("hash %q", hash)
	}
	if hash2, _ := h.Hash(ctx, "correct horse battery"); hash2 == hash {
		t.Error("two hashes of one password are equal: the salt is not random")
	}
	for pw, want := range map[string]bool{"correct horse battery": true, "correct horse batterY": false, "": false} {
		got, err := h.Verify(ctx, pw, hash)
		if err != nil || got != want {
			t.Errorf("Verify(%q) = %v, %v; want %v", pw, got, err, want)
		}
	}
}

func TestVerifyMalformed(t *testing.T) {
	h := NewHasher(1)
	for _, enc := range []string{
		"", "plain", "$argon2i$v=19$m=65536,t=2,p=1$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5",
		"$argon2id$v=19$m=65536,t=2,p=1$c2FsdHNhbHQ",                              // missing key
		"$argon2id$v=19$m=999999999,t=2,p=1$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5", // memory beyond the cap
		"$argon2id$v=19$m=65536,t=999,p=1$c2FsdHNhbHQ$a2V5a2V5a2V5a2V5a2V5a2V5",
	} {
		if ok, err := h.Verify(context.Background(), "x", enc); ok || !errors.Is(err, errBadHash) {
			t.Errorf("Verify(%q) = %v, %v; want errBadHash", enc, ok, err)
		}
	}
}

// At most `concurrency` hashes run at once; a caller waits for a slot until its
// context ends.
func TestHasherBoundsConcurrency(t *testing.T) {
	h := NewHasher(1)
	release, err := h.acquire(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := h.Hash(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Hash while the only slot is taken: %v, want deadline exceeded", err)
	}
	release()
	if _, err := h.Hash(context.Background(), "x"); err != nil {
		t.Fatalf("Hash after release: %v", err)
	}
}

func TestVerifyDummyAlwaysFails(t *testing.T) {
	if err := NewHasher(1).VerifyDummy(context.Background(), "anything"); err != nil {
		t.Fatal(err)
	}
}

func TestValidatePassword(t *testing.T) {
	for pw, ok := range map[string]bool{"": false, "123456789": false, "1234567890": true, strings.Repeat("a", 256): true, strings.Repeat("a", 257): false} {
		if err := ValidatePassword(pw); (err == nil) != ok {
			t.Errorf("ValidatePassword(len %d) = %v, want ok=%v", len(pw), err, ok)
		}
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("event %d refused", i)
		}
		now = now.Add(10 * time.Second)
	}
	// 30 s in: the first event leaves the window at +60 s.
	ok, retry := l.Allow("a")
	if ok || retry != 30*time.Second {
		t.Fatalf("4th event: ok=%v retry=%s, want refused, 30s", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Error("another key is limited by a's events")
	}
	now = now.Add(31 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Error("still refused after the oldest event left the window")
	}
	now = now.Add(3 * time.Minute)
	l.Allow("c") // triggers the idle-key sweep
	if n := len(l.hits); n != 1 {
		t.Errorf("%d keys kept after idling, want only c", n)
	}
}

func TestDefaultParameters(t *testing.T) {
	if defaultArgonMemoryKiB != 19*1024 || argonTime != 2 || argonThreads != 1 {
		t.Fatal("argon2id parameters changed; update the docs and re-check the VPS memory budget")
	}
}

func TestNeedsRehash(t *testing.T) {
	h := NewHasher(1)
	ctx := context.Background()
	cur, err := h.Hash(ctx, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if NeedsRehash(cur) {
		t.Error("a hash made with the current parameters needs no rehash")
	}
	old := argonMemoryKiB
	argonMemoryKiB = old * 2
	heavier, err := h.Hash(ctx, "correct horse battery")
	argonMemoryKiB = old
	if err != nil {
		t.Fatal(err)
	}
	if !NeedsRehash(heavier) {
		t.Error("a hash with other parameters must be replaced")
	}
	if NeedsRehash("garbage") {
		t.Error("a malformed hash is left to the login path, not rehashed")
	}
	if ok, err := h.Verify(ctx, "correct horse battery", heavier); err != nil || !ok {
		t.Errorf("an old hash must still verify: %v, %v", ok, err)
	}
}
