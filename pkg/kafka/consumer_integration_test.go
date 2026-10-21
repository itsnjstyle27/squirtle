//go:build integration

package kafka_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/itsnjstyle27/squirtle/pkg/events"
	"github.com/itsnjstyle27/squirtle/pkg/internal/testinfra"
	"github.com/itsnjstyle27/squirtle/pkg/kafka"
)

var kf *testinfra.Kafka

func TestMain(m *testing.M) {
	var err error
	if kf, err = testinfra.StartRedpanda(context.Background()); err != nil {
		log.Fatal(err)
	}
	code := m.Run()
	kf.Terminate()
	os.Exit(code)
}

var quiet = slog.New(slog.DiscardHandler)

func conn() kafka.Config { return kafka.Config{Brokers: kf.Brokers, ClientID: "test"} }

func produce(t *testing.T, topic, key string, values ...[]byte) {
	t.Helper()
	cl, err := kafka.NewClient(conn())
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	for _, v := range values {
		if err := cl.ProduceSync(context.Background(), &kgo.Record{Topic: topic, Key: []byte(key), Value: v}).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
}

func envelope(t *testing.T, eventType string, seq int) []byte {
	t.Helper()
	env, err := events.New(context.Background(), eventType, 1, map[string]int{"seq": seq})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(env)
	return b
}

// run starts a consumer and returns a stop function that waits for it to exit.
func run(t *testing.T, cfg kafka.ConsumerConfig, h kafka.Handler) (stop func()) {
	t.Helper()
	c, err := kafka.NewConsumer(conn(), cfg, h, quiet)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Run(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func readAll(t *testing.T, topic string, want int) []*kgo.Record {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(kf.Brokers...), kgo.ConsumeTopics(topic),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var out []*kgo.Record
	for len(out) < want {
		f := cl.PollFetches(ctx)
		if ctx.Err() != nil {
			t.Fatalf("got %d/%d records from %s", len(out), want, topic)
		}
		out = append(out, f.Records()...)
	}
	return out
}

func TestTransientFailureIsRetried(t *testing.T) {
	topic := kf.CreateTopic(t, "retry", 1)
	dlq := kf.CreateTopic(t, "retry-dlq", 1)
	produce(t, topic, "k", envelope(t, "Flaky", 1))

	var mu sync.Mutex
	calls := 0
	stop := run(t, kafka.ConsumerConfig{
		Group: "g-" + topic, Topics: []string{topic}, DLQTopic: dlq,
		BaseBackoff: 10 * time.Millisecond, MaxBackoff: 50 * time.Millisecond,
	}, func(context.Context, kafka.Message) error {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if calls < 3 {
			return errors.New("dependency briefly down")
		}
		return nil
	})
	defer stop()

	waitFor(t, "third attempt", func() bool { mu.Lock(); defer mu.Unlock(); return calls == 3 })
}

func TestPoisonMessagesAreDeadLettered(t *testing.T) {
	topic := kf.CreateTopic(t, "poison", 1)
	dlq := kf.CreateTopic(t, "poison-dlq", 1)
	produce(t, topic, "k", []byte("not json"), envelope(t, "Rejected", 1), envelope(t, "Fine", 2))

	var mu sync.Mutex
	var handled []string
	stop := run(t, kafka.ConsumerConfig{
		Group: "g-" + topic, Topics: []string{topic}, DLQTopic: dlq, MaxAttempts: 3,
		BaseBackoff: 10 * time.Millisecond,
	}, func(_ context.Context, m kafka.Message) error {
		mu.Lock()
		defer mu.Unlock()
		handled = append(handled, m.Envelope.EventType)
		if m.Envelope.EventType == "Rejected" {
			return kafka.Permanent(errors.New("unknown store"))
		}
		return nil
	})
	defer stop()

	dead := readAll(t, dlq, 2)
	header := func(r *kgo.Record, k string) string {
		for _, h := range r.Headers {
			if h.Key == k {
				return string(h.Value)
			}
		}
		return ""
	}
	for _, r := range dead {
		if header(r, "dlq.consumer_group") != "g-"+topic || header(r, "dlq.original_topic") != topic || header(r, "dlq.error") == "" {
			t.Fatalf("missing DLQ headers: %+v", r.Headers)
		}
	}
	if header(dead[1], "dlq.attempts") != "1" {
		t.Fatalf("permanent errors must not be retried, attempts = %s", header(dead[1], "dlq.attempts"))
	}
	waitFor(t, "the healthy message after the poison ones", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(handled) == 2 && handled[1] == "Fine"
	})
}

// TestOffsetsAreCommitted restarts a consumer group and checks it resumes
// after the last processed message instead of reprocessing everything.
func TestOffsetsAreCommitted(t *testing.T) {
	topic := kf.CreateTopic(t, "commit", 2)
	group := "g-" + topic
	for i := range 5 {
		produce(t, topic, fmt.Sprintf("k%d", i), envelope(t, "First", i))
	}

	var mu sync.Mutex
	var seen []string
	handler := func(_ context.Context, m kafka.Message) error {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, m.Envelope.EventType)
		return nil
	}
	cfg := kafka.ConsumerConfig{Group: group, Topics: []string{topic}}

	stop := run(t, cfg, handler)
	waitFor(t, "first batch", func() bool { mu.Lock(); defer mu.Unlock(); return len(seen) == 5 })
	stop()

	produce(t, topic, "k9", envelope(t, "Second", 9))
	stop = run(t, cfg, handler)
	defer stop()
	waitFor(t, "second batch", func() bool { mu.Lock(); defer mu.Unlock(); return len(seen) >= 6 })
	time.Sleep(500 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 6 || seen[5] != "Second" {
		t.Fatalf("after restart the group reprocessed messages: %v", seen)
	}
}

func TestPerKeyOrderIsPreserved(t *testing.T) {
	topic := kf.CreateTopic(t, "order", 3)
	const n = 50
	values := make([][]byte, n)
	for i := range n {
		values[i] = envelope(t, "Step", i)
	}
	produce(t, topic, "order-1", values...)

	var mu sync.Mutex
	var seqs []int
	stop := run(t, kafka.ConsumerConfig{Group: "g-" + topic, Topics: []string{topic}},
		func(_ context.Context, m kafka.Message) error {
			var p struct{ Seq int }
			if err := m.Envelope.Decode(&p); err != nil {
				return kafka.Permanent(err)
			}
			mu.Lock()
			defer mu.Unlock()
			seqs = append(seqs, p.Seq)
			return nil
		})
	defer stop()

	waitFor(t, "all messages", func() bool { mu.Lock(); defer mu.Unlock(); return len(seqs) == n })
	for i, s := range seqs {
		if s != i {
			t.Fatalf("out of order at %d: %v", i, seqs)
		}
	}
}
