package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/plugin/kotel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/itsnjstyle27/squirtle/pkg/backoff"
	"github.com/itsnjstyle27/squirtle/pkg/correlation"
	"github.com/itsnjstyle27/squirtle/pkg/events"
)

// Message is what a Handler receives: the decoded envelope plus the raw record.
type Message struct {
	Envelope events.Envelope
	Record   *kgo.Record
}

// Handler processes one message. Returning nil commits it. Returning an error
// retries it with backoff; wrap the error with Permanent to skip retries and
// dead-letter it straight away. Handlers must be idempotent (see inbox).
type Handler func(ctx context.Context, msg Message) error

type permanentError struct{ err error }

func (e permanentError) Error() string { return "permanent: " + e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent marks err as not worth retrying (malformed payload, unknown
// reference, business rule that will never pass).
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

// IsPermanent reports whether err was wrapped with Permanent.
func IsPermanent(err error) bool {
	var p permanentError
	return errors.As(err, &p)
}

// ConsumerConfig configures a consumer group member.
type ConsumerConfig struct {
	Group  string
	Topics []string
	// DLQTopic receives messages that fail MaxAttempts times. Empty means
	// retry forever, which stalls the partition until the handler succeeds.
	DLQTopic    string
	MaxAttempts int           // default 5
	BaseBackoff time.Duration // default 200ms
	MaxBackoff  time.Duration // default 5s
	// Raw skips envelope decoding: the handler gets the record as is (with a
	// zero Envelope). Used to read the DLQ, whose messages may be garbage.
	Raw bool
}

// Consumer reads a set of topics as one consumer group member and processes
// records sequentially, which preserves per-partition (per-key) ordering.
//
// Offsets are committed only for records whose handler finished (success or
// dead-lettered). A crash in the middle of a batch redelivers the unfinished
// records, never skips them: at-least-once.
type Consumer struct {
	cl       *kgo.Client
	tracer   *kotel.Tracer
	cfg      ConsumerConfig
	handler  Handler
	log      *slog.Logger
	outcomes metric.Int64Counter
	duration metric.Float64Histogram
}

// NewConsumer joins cfg.Group on the given topics.
func NewConsumer(conn Config, cfg ConsumerConfig, h Handler, log *slog.Logger) (*Consumer, error) {
	if cfg.Group == "" || len(cfg.Topics) == 0 {
		return nil, errors.New("kafka: consumer needs a group and at least one topic")
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 5
	}
	if cfg.BaseBackoff <= 0 {
		cfg.BaseBackoff = 200 * time.Millisecond
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = 5 * time.Second
	}

	c := &Consumer{cfg: cfg, handler: h, log: log.With(slog.String("consumer_group", cfg.Group))}
	c.tracer = kotel.NewTracer(kotel.ConsumerGroup(cfg.Group))
	cl, err := newClient(conn, c.tracer,
		kgo.ConsumerGroup(cfg.Group),
		kgo.ConsumeTopics(cfg.Topics...),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.AutoCommitMarks(),
		kgo.BlockRebalanceOnPoll(),
		kgo.OnPartitionsRevoked(func(ctx context.Context, cl *kgo.Client, _ map[string][]int32) {
			if err := cl.CommitMarkedOffsets(ctx); err != nil {
				c.log.WarnContext(ctx, "commit on revoke failed", slog.Any("error", err))
			}
		}),
	)
	if err != nil {
		return nil, err
	}
	c.cl = cl

	meter := otel.Meter("github.com/itsnjstyle27/squirtle/pkg/kafka")
	if c.outcomes, err = meter.Int64Counter("messaging.consumer.outcomes",
		metric.WithDescription("Consumed messages by outcome (ok, retry, dead_lettered)"),
		metric.WithUnit("{message}")); err != nil {
		return nil, err
	}
	if c.duration, err = meter.Float64Histogram("messaging.consumer.handler.duration",
		metric.WithDescription("Handler time per message, including retries"), metric.WithUnit("s")); err != nil {
		return nil, err
	}
	return c, nil
}

// Run polls and processes until ctx is cancelled, then commits what finished
// and leaves the group.
func (c *Consumer) Run(ctx context.Context) error {
	c.log.InfoContext(ctx, "consumer started", slog.Any("topics", c.cfg.Topics))
	defer c.close()

	for {
		fetches := c.cl.PollRecords(ctx, 256)
		if fetches.IsClientClosed() || ctx.Err() != nil {
			return nil
		}
		fetches.EachError(func(topic string, p int32, err error) {
			c.log.WarnContext(ctx, "fetch error", slog.String("topic", topic),
				slog.Int("partition", int(p)), slog.Any("error", err))
		})

		stopped := false
		fetches.EachRecord(func(rec *kgo.Record) {
			if stopped {
				return
			}
			if err := c.process(ctx, rec); err != nil {
				stopped = true // shutting down mid-batch; leave the rest uncommitted
				return
			}
			c.cl.MarkCommitRecords(rec)
		})
		if err := c.cl.CommitMarkedOffsets(ctx); err != nil && ctx.Err() == nil {
			c.log.WarnContext(ctx, "commit failed", slog.Any("error", err))
		}
		c.cl.AllowRebalance()
		if stopped {
			return nil
		}
	}
}

func (c *Consumer) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.cl.CommitMarkedOffsets(ctx); err != nil {
		c.log.Warn("final commit failed", slog.Any("error", err))
	}
	// With BlockRebalanceOnPoll, leaving the group waits for AllowRebalance;
	// a poll interrupted by shutdown never reached it, so Close would hang.
	c.cl.AllowRebalance()
	c.cl.Close()
	c.log.Info("consumer stopped")
}

// process handles one record. It returns an error only when ctx is cancelled
// before the record is finished; that record must not be committed.
func (c *Consumer) process(ctx context.Context, rec *kgo.Record) error {
	start := time.Now()
	pctx, span := c.tracer.WithProcessSpan(rec)
	defer span.End()

	var env events.Envelope
	if c.cfg.Raw {
		return c.retry(ctx, pctx, span, rec, env, start)
	}
	if err := json.Unmarshal(rec.Value, &env); err != nil {
		return c.deadLetter(ctx, pctx, rec, "", Permanent(fmt.Errorf("decode envelope: %w", err)), 1, start)
	}
	if err := env.Validate(); err != nil {
		return c.deadLetter(ctx, pctx, rec, env.EventType, Permanent(fmt.Errorf("invalid envelope: %w", err)), 1, start)
	}
	if env.CorrelationID != "" {
		pctx = correlation.WithID(pctx, env.CorrelationID)
	}
	span.SetAttributes(
		attribute.String("messaging.message.id", env.EventID),
		attribute.String("squirtle.event_type", env.EventType),
	)
	return c.retry(ctx, pctx, span, rec, env, start)
}

// retry runs the handler until it succeeds, is dead-lettered, or ctx ends.
func (c *Consumer) retry(ctx, pctx context.Context, span trace.Span, rec *kgo.Record, env events.Envelope, start time.Time) error {
	for attempt := 1; ; attempt++ {
		err := c.handler(pctx, Message{Envelope: env, Record: rec})
		if err == nil {
			c.record(pctx, env.EventType, "ok", start)
			return nil
		}
		dlqEnabled := c.cfg.DLQTopic != ""
		if dlqEnabled && (IsPermanent(err) || attempt >= c.cfg.MaxAttempts) {
			return c.deadLetter(ctx, pctx, rec, env.EventType, err, attempt, start)
		}

		wait := c.backoff(attempt)
		c.outcomes.Add(pctx, 1, metric.WithAttributes(
			attribute.String("consumer_group", c.cfg.Group),
			attribute.String("event_type", env.EventType),
			attribute.String("outcome", "retry")))
		c.log.WarnContext(pctx, "handler failed, retrying",
			slog.String("event_type", env.EventType), slog.String("event_id", env.EventID),
			slog.Int("attempt", attempt), slog.Duration("retry_in", wait), slog.Any("error", err))
		select {
		case <-ctx.Done():
			span.SetStatus(codes.Error, "shutdown before success")
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// deadLetter publishes rec to the DLQ topic with diagnostic headers. It keeps
// retrying the publish until it succeeds or ctx is cancelled: losing a
// message is worse than stalling.
func (c *Consumer) deadLetter(ctx, pctx context.Context, rec *kgo.Record, eventType string, cause error, attempts int, start time.Time) error {
	span := trace.SpanFromContext(pctx)
	span.RecordError(cause)
	span.SetStatus(codes.Error, cause.Error())

	if c.cfg.DLQTopic == "" {
		// No DLQ: a malformed record would block the partition forever, so log
		// loudly and skip it. Only envelope errors reach this path.
		c.log.ErrorContext(pctx, "dropping undecodable message (no DLQ configured)",
			slog.String("topic", rec.Topic), slog.Int64("offset", rec.Offset), slog.Any("error", cause))
		c.record(pctx, eventType, "dropped", start)
		return nil
	}

	headers := append([]kgo.RecordHeader(nil), rec.Headers...)
	headers = append(headers,
		kgo.RecordHeader{Key: "dlq.consumer_group", Value: []byte(c.cfg.Group)},
		kgo.RecordHeader{Key: "dlq.original_topic", Value: []byte(rec.Topic)},
		kgo.RecordHeader{Key: "dlq.original_partition", Value: []byte(strconv.Itoa(int(rec.Partition)))},
		kgo.RecordHeader{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(rec.Offset, 10))},
		kgo.RecordHeader{Key: "dlq.attempts", Value: []byte(strconv.Itoa(attempts))},
		kgo.RecordHeader{Key: "dlq.error", Value: []byte(truncate(cause.Error(), 1000))},
		kgo.RecordHeader{Key: "dlq.failed_at", Value: []byte(time.Now().UTC().Format(time.RFC3339Nano))},
	)
	dlq := &kgo.Record{Topic: c.cfg.DLQTopic, Key: rec.Key, Value: rec.Value, Headers: headers, Context: pctx}

	for attempt := 1; ; attempt++ {
		err := c.cl.ProduceSync(ctx, dlq).FirstErr()
		if err == nil {
			break
		}
		c.log.ErrorContext(pctx, "dead-letter publish failed", slog.Int("attempt", attempt), slog.Any("error", err))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.backoff(attempt)):
		}
	}
	c.log.ErrorContext(pctx, "message dead-lettered",
		slog.String("event_type", eventType), slog.String("topic", rec.Topic),
		slog.Int64("offset", rec.Offset), slog.Int("attempts", attempts), slog.Any("error", cause))
	c.record(pctx, eventType, "dead_lettered", start)
	return nil
}

func (c *Consumer) record(ctx context.Context, eventType, outcome string, start time.Time) {
	attrs := metric.WithAttributes(
		attribute.String("consumer_group", c.cfg.Group),
		attribute.String("event_type", eventType),
		attribute.String("outcome", outcome))
	c.outcomes.Add(ctx, 1, attrs)
	c.duration.Record(ctx, time.Since(start).Seconds(), attrs)
}

func (c *Consumer) backoff(attempt int) time.Duration {
	return backoff.Jittered(attempt, c.cfg.BaseBackoff, c.cfg.MaxBackoff)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
