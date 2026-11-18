package realtime

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// TestThrottle: once per interval per key and connection; a forgotten key
// passes at once; stale keys are pruned once the map holds 64.
func TestThrottle(t *testing.T) {
	now := time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)
	h := &Hub{now: func() time.Time { return now }}
	c := &conn{hub: h}
	ctx := context.WithValue(context.Background(), connKey{}, granted{c: c})
	every := 3 * time.Second

	if !Throttle(ctx, "a", every) || Throttle(ctx, "a", every) {
		t.Fatal("first passes, the second at once does not")
	}
	if !Throttle(ctx, "b", every) {
		t.Error("another key has its own budget")
	}
	Unthrottle(ctx, "b")
	if !Throttle(ctx, "b", every) {
		t.Error("a forgotten key passes at once")
	}
	now = now.Add(every)
	if !Throttle(ctx, "a", every) {
		t.Error("after the interval it passes again")
	}
	// Another connection is apart.
	c2 := &conn{hub: h}
	if !Throttle(context.WithValue(context.Background(), connKey{}, granted{c: c2}), "a", every) {
		t.Error("another connection has its own budget")
	}
	// Outside a client message: allowed.
	if !Throttle(context.Background(), "a", every) {
		t.Error("outside a client message")
	}

	// Pruning: 64 keys, then later one more drops the stale ones.
	for i := range 64 {
		Throttle(ctx, fmt.Sprint("k", i), every)
	}
	if n := len(c.last); n < 64 {
		t.Fatalf("keys: %d", n)
	}
	now = now.Add(every)
	Throttle(ctx, "fresh", every)
	if n := len(c.last); n != 1 {
		t.Errorf("after pruning: %d keys, want the fresh one", n)
	}
}
