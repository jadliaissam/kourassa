package realtime_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jadliaissam/kourassa/backend/internal/db"
	"github.com/jadliaissam/kourassa/backend/internal/db/dbq"
	"github.com/jadliaissam/kourassa/backend/internal/realtime"
	"github.com/jadliaissam/kourassa/backend/internal/testdb"
)

// TestEmitEachConcurrent (M2-T10a): transactions writing one event on each
// of the same topics, concurrently, never deadlock (40P01) and leave each
// topic's seqs without a gap. The SQL is fed the topics in opposite orders
// (InsertEventEach directly), so the lock order comes from its ORDER BY, the
// Postgres behaviour EmitEach relies on; EmitEach itself runs alongside.
func TestEmitEachConcurrent(t *testing.T) {
	_, api := testdb.NewAPI(t)
	ctx := context.Background()
	topics := make([]string, 30)
	for i := range topics {
		topics[i] = "class:" + uuid.NewString()
	}
	desc := slices.Clone(topics)
	slices.Sort(desc)
	slices.Reverse(desc)
	const rounds = 60
	write := func(order []string) func(q *dbq.Queries) error {
		return func(q *dbq.Queries) error {
			ids := make([]uuid.UUID, len(order))
			for i := range ids {
				ids[i] = db.NewID()
			}
			rows, err := q.InsertEventEach(ctx, dbq.InsertEventEachParams{Type: "t", Payload: []byte(`{}`), Topics: order, Ids: ids})
			if err == nil && len(rows) != len(order) {
				err = fmt.Errorf("%d rows for %d topics", len(rows), len(order))
			}
			if err == nil {
				err = q.AddEventTopics(ctx, order)
			}
			return err
		}
	}
	workers := []func(q *dbq.Queries) error{
		write(topics), // unsorted (random uuids)
		write(desc),
		func(q *dbq.Queries) error { return realtime.EmitEach(ctx, q, topics, "t", nil) },
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(workers)*rounds)
	for _, run := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range rounds {
				errs <- db.InTx(ctx, api, db.Scope{}, func(tx pgx.Tx) error { return run(dbq.New(tx)) })
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "40P01" {
			t.Fatalf("deadlock: %v", err)
		} else if err != nil {
			t.Fatal(err)
		}
	}
	want := len(workers) * rounds
	for _, topic := range topics {
		var n, lo, hi int
		if err := api.QueryRow(ctx, `SELECT count(*), min(seq), max(seq) FROM events WHERE topic = $1`, topic).Scan(&n, &lo, &hi); err != nil {
			t.Fatal(err)
		}
		if n != want || lo != 1 || hi != want {
			t.Fatalf("%s: %d events, seqs %d..%d, want %d events 1..%d", topic, n, lo, hi, want, want)
		}
	}
}
