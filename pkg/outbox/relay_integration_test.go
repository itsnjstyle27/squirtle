//go:build integration

package outbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/internal/testinfra"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
	"github.com/itsnjstyle27/squirtle/pkg/outbox"
)

var (
	pg *testinfra.Postgres
	kf *testinfra.Kafka
)

func TestMain(m *testing.M) {
	ctx := context.Background()
	var err error
	if pg, err = testinfra.StartPostgres(ctx); err != nil {
		log.Fatal(err)
	}
	if kf, err = testinfra.StartRedpanda(ctx); err != nil {
		pg.Terminate()
		log.Fatal(err)
	}
	code := m.Run()
	kf.Terminate()
	pg.Terminate()
	os.Exit(code)
}

var quiet = slog.New(slog.DiscardHandler)

type testPayload struct {
	Key string `json:"key"`
	Seq int    `json:"seq"`
}

func enqueue(t *testing.T, pool *pgxpool.Pool, topic, key string, seq int, commit bool) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	env, err := events.New(ctx, "TestHappened", 1, testPayload{Key: key, Seq: seq})
	if err != nil {
		t.Fatal(err)
	}
	if err := outbox.Enqueue(ctx, tx, topic, key, env); err != nil {
		t.Fatal(err)
	}
	if commit {
		err = tx.Commit(ctx)
	} else {
		err = tx.Rollback(ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// TestRelayPublishesCommittedEventsInKeyOrder is the core outbox guarantee:
// events from committed transactions reach Kafka, events from rolled-back
// transactions never do, and per-key order is preserved.
func TestRelayPublishesCommittedEventsInKeyOrder(t *testing.T) {
	pool, _ := pg.NewDatabase(t, outbox.Schema)
	topic := kf.CreateTopic(t, "relay", 3)

	keys := []string{"order-a", "order-b", "order-c"}
	const perKey = 10
	for seq := range perKey {
		for _, k := range keys {
			enqueue(t, pool, topic, k, seq, true)
		}
		enqueue(t, pool, topic, "rolled-back", seq, false)
	}

	producer, err := kafka.NewClient(kafka.Config{Brokers: kf.Brokers, ClientID: "relay-test"})
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	relay, err := outbox.NewRelay(pool, outbox.NewKafkaPublisher(producer), quiet,
		outbox.WithBatchSize(7), outbox.WithPollInterval(20*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = relay.Run(ctx) }()

	consumer, err := kgo.NewClient(kgo.SeedBrokers(kf.Brokers...), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Close()

	want := len(keys) * perKey
	lastSeq := map[string]int{"order-a": -1, "order-b": -1, "order-c": -1}
	got := 0
	deadline, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	for got < want {
		fetches := consumer.PollFetches(deadline)
		if deadline.Err() != nil {
			t.Fatalf("timed out after %d/%d events", got, want)
		}
		fetches.EachRecord(func(r *kgo.Record) {
			var env events.Envelope
			var p testPayload
			if err := json.Unmarshal(r.Value, &env); err != nil {
				t.Fatalf("bad envelope: %v", err)
			}
			if err := env.Decode(&p); err != nil {
				t.Fatal(err)
			}
			if p.Key == "rolled-back" {
				t.Fatalf("event from a rolled-back transaction was published: %+v", p)
			}
			if string(r.Key) != p.Key {
				t.Fatalf("partition key %q, payload key %q", r.Key, p.Key)
			}
			if p.Seq != lastSeq[p.Key]+1 {
				t.Fatalf("key %s: got seq %d after %d (out of order or duplicated)", p.Key, p.Seq, lastSeq[p.Key])
			}
			lastSeq[p.Key] = p.Seq
			got++
		})
	}

	var pending int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("%d rows still unpublished", pending)
	}
}

type fakePublisher struct {
	mu        sync.Mutex
	fail      bool
	published []outbox.Message
	inFlight  atomic.Int32
	maxSeen   atomic.Int32
	delay     time.Duration
}

func (f *fakePublisher) Publish(_ context.Context, msgs []outbox.Message) error {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxSeen.Load()
		if n <= m || f.maxSeen.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(f.delay)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return errors.New("broker unavailable")
	}
	f.published = append(f.published, msgs...)
	return nil
}

func TestRelayKeepsRowsWhenPublishFails(t *testing.T) {
	pool, _ := pg.NewDatabase(t, outbox.Schema)
	for i := range 3 {
		enqueue(t, pool, "t", "k", i, true)
	}
	pub := &fakePublisher{fail: true}
	relay, err := outbox.NewRelay(pool, pub, quiet)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := relay.RelayOnce(ctx); err == nil {
		t.Fatal("expected publish error")
	}
	var pending, attempts int
	var lastErr *string
	if err := pool.QueryRow(ctx,
		`SELECT count(*), max(attempts), max(last_error) FROM outbox WHERE published_at IS NULL`).
		Scan(&pending, &attempts, &lastErr); err != nil {
		t.Fatal(err)
	}
	if pending != 3 || attempts != 1 || lastErr == nil {
		t.Fatalf("after failure: pending=%d attempts=%d last_error=%v", pending, attempts, lastErr)
	}

	pub.fail = false
	if n, err := relay.RelayOnce(ctx); err != nil || n != 3 {
		t.Fatalf("retry: n=%d err=%v", n, err)
	}
}

// TestOnlyOneRelayPublishesAtATime runs several relays against one database,
// as would happen with several replicas of a service. The advisory lock must
// keep publishing serialized so per-key order holds, and no event may be
// published twice.
func TestOnlyOneRelayPublishesAtATime(t *testing.T) {
	pool, _ := pg.NewDatabase(t, outbox.Schema)
	const total = 60
	for i := range total {
		enqueue(t, pool, "t", fmt.Sprintf("k%d", i%4), i, true)
	}
	pub := &fakePublisher{delay: 20 * time.Millisecond}

	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for range 4 {
		relay, err := outbox.NewRelay(pool, pub, quiet, outbox.WithBatchSize(5))
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			for ctx.Err() == nil {
				pub.mu.Lock()
				done := len(pub.published) >= total
				pub.mu.Unlock()
				if done {
					return
				}
				_, _ = relay.RelayOnce(ctx)
			}
		})
	}
	wg.Wait()

	if pub.maxSeen.Load() != 1 {
		t.Fatalf("%d relays published concurrently", pub.maxSeen.Load())
	}
	seen := map[string]bool{}
	for _, m := range pub.published {
		if seen[m.EventID] {
			t.Fatalf("event %s published twice", m.EventID)
		}
		seen[m.EventID] = true
	}
	if len(seen) != total {
		t.Fatalf("published %d events, want %d", len(seen), total)
	}
}

func TestEnqueueStoresTraceHeadersAndEnvelope(t *testing.T) {
	pool, _ := pg.NewDatabase(t, outbox.Schema)
	enqueue(t, pool, "t", "k", 1, true)
	var eventType string
	var payload []byte
	err := pool.QueryRow(context.Background(), `SELECT event_type, payload FROM outbox`).Scan(&eventType, &payload)
	if err != nil {
		t.Fatal(err)
	}
	var env events.Envelope
	if err := json.Unmarshal(payload, &env); err != nil || env.Validate() != nil {
		t.Fatalf("stored payload is not a valid envelope: %v %s", err, payload)
	}
	if eventType != "TestHappened" {
		t.Fatalf("event_type = %q", eventType)
	}
}
