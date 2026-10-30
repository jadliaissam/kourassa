// Package jobs is the background job queue: a Postgres table claimed with
// FOR UPDATE SKIP LOCKED (migration 00005, docs/specs/jobs.md).
//
// Enqueue writes through any dbq.DBTX, so a service enqueues inside its own
// transaction and the job exists only if that transaction commits (the
// transactional outbox). A Worker claims due jobs, runs the handler registered
// for the job's kind and retries failures with exponential backoff and jitter.
// Delivery is at least once: a handler must tolerate running twice (a worker
// that dies after the side effect but before it records the result).
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
)

const (
	// DefaultMaxAttempts is how many times a job runs before it is marked dead.
	DefaultMaxAttempts = 8
	// MaxPayloadBytes bounds a payload. Jobs carry ids and small values, not
	// documents.
	MaxPayloadBytes = 64 << 10
)

// Job is what a Handler receives.
type Job struct {
	ID          uuid.UUID
	Kind        string
	Payload     json.RawMessage // a JSON object
	Attempt     int             // 1 on the first run
	MaxAttempts int
}

// Handler runs one job. A nil return completes (deletes) it; an error retries
// it later, or kills it when the error is Permanent or attempts ran out. The
// context ends when the lease would expire, or soon after shutdown begins.
type Handler func(ctx context.Context, j Job) error

type permanent struct{ err error }

func (p permanent) Error() string { return p.err.Error() }
func (p permanent) Unwrap() error { return p.err }

// Permanent marks err as not worth retrying (a payload that can never be
// processed): the job is marked dead at once.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanent{err}
}

// IsPermanent reports whether err was wrapped by Permanent.
func IsPermanent(err error) bool {
	var p permanent
	return errors.As(err, &p)
}

var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

type enqueueOpts struct {
	runAt       time.Time
	maxAttempts int
}

// EnqueueOption adjusts Enqueue.
type EnqueueOption func(*enqueueOpts)

// RunAt delays the job until t (default: now).
func RunAt(t time.Time) EnqueueOption { return func(o *enqueueOpts) { o.runAt = t } }

// MaxAttempts overrides DefaultMaxAttempts (1..100).
func MaxAttempts(n int) EnqueueOption { return func(o *enqueueOpts) { o.maxAttempts = n } }

// Enqueue inserts a job of the given kind through q and returns its id. Pass
// the pgx.Tx of the transaction that makes the change the job follows up on
// (inside db.InTx); the job then commits or rolls back with it. payload is
// marshalled to a JSON object (nil is {}).
func Enqueue(ctx context.Context, q dbq.DBTX, kind string, payload any, opts ...EnqueueOption) (uuid.UUID, error) {
	o := enqueueOpts{runAt: time.Now(), maxAttempts: DefaultMaxAttempts}
	for _, opt := range opts {
		opt(&o)
	}
	if !kindPattern.MatchString(kind) {
		return uuid.Nil, fmt.Errorf("jobs: invalid kind %q", kind)
	}
	if o.maxAttempts < 1 || o.maxAttempts > 100 {
		return uuid.Nil, fmt.Errorf("jobs: max attempts %d out of range 1..100", o.maxAttempts)
	}
	if payload == nil {
		payload = struct{}{}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("jobs: payload: %w", err)
	}
	if len(body) == 0 || body[0] != '{' {
		return uuid.Nil, errors.New("jobs: payload must be a JSON object")
	}
	if len(body) > MaxPayloadBytes {
		return uuid.Nil, fmt.Errorf("jobs: payload is %d bytes, max %d", len(body), MaxPayloadBytes)
	}
	id := db.NewID()
	err = dbq.New(q).EnqueueJob(ctx, dbq.EnqueueJobParams{
		ID: id, Kind: kind, Payload: body, RunAt: o.runAt, MaxAttempts: int32(o.maxAttempts),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("jobs: enqueue %s: %w", kind, err)
	}
	return id, nil
}
