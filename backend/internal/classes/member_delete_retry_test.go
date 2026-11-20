package classes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/httpx"
)

// TestRetryOnDeadlock (M10-T07c1): a deadlock (40P01, however wrapped) is retried, up to
// deleteAttempts tries in all, then 409 member_busy; any other result is
// returned at once.
func TestRetryOnDeadlock(t *testing.T) {
	deadlock := fmt.Errorf("tx: %w", &pgconn.PgError{Code: "40P01"})
	var slept []int
	sleep := func(_ context.Context, attempt int) error { slept = append(slept, attempt); return nil }
	ctx := context.Background()

	calls := 0
	err := retryOnDeadlock(ctx, sleep, func() error {
		calls++
		if calls < 3 {
			return deadlock
		}
		return nil
	})
	if err != nil || calls != 3 || fmt.Sprint(slept) != "[1 2]" {
		t.Errorf("two deadlocks then success: %v, %d calls, slept %v", err, calls, slept)
	}

	calls, slept = 0, nil
	err = retryOnDeadlock(ctx, sleep, func() error { calls++; return deadlock })
	var he *httpx.Error
	if !errors.As(err, &he) || he.Status != http.StatusConflict || he.Code != "member_busy" || calls != deleteAttempts || len(slept) != deleteAttempts-1 {
		t.Errorf("always deadlocked: %v, %d calls, slept %v", err, calls, slept)
	}

	for _, other := range []error{&pgconn.PgError{Code: "40001"}, httpx.Forbidden("reauth_required"), errors.New("boom")} {
		calls = 0
		if err := retryOnDeadlock(ctx, sleep, func() error { calls++; return other }); err != other || calls != 1 {
			t.Errorf("%v: retried (%d calls) or changed: %v", other, calls, err)
		}
	}

	// A cancelled request stops waiting.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	calls = 0
	if err := retryOnDeadlock(cctx, deleteBackoff, func() error { calls++; return deadlock }); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("cancelled: %v, %d calls", err, calls)
	}
}
