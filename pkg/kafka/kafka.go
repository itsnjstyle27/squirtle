// Package kafka wraps franz-go with Squirtle's conventions: OpenTelemetry
// hooks on every client, envelope decoding, retries with jittered backoff and
// a dead-letter topic for messages that keep failing.
package kafka

import (
	"fmt"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/plugin/kotel"
)

// Topic names. One topic per producing domain; partition keys are order_id
// for order/payment/fulfilment events and store_id for inventory events.
const (
	TopicOrder      = "order.events"
	TopicInventory  = "inventory.events"
	TopicPayment    = "payment.events"
	TopicFulfilment = "fulfilment.events"
	// TopicDLQ collects messages any consumer gave up on. Headers say which
	// consumer group, original topic/partition/offset and the last error.
	TopicDLQ = "dlq.events"
)

// Config is the connection configuration shared by producers and consumers.
type Config struct {
	Brokers  []string
	ClientID string
}

// NewClient returns a franz-go client with tracing and metrics hooks. With the
// default options it is an idempotent producer with acks=all, so retries
// inside the client never duplicate or reorder records within a partition.
func NewClient(cfg Config, opts ...kgo.Opt) (*kgo.Client, error) {
	return newClient(cfg, kotel.NewTracer(), opts...)
}

func newClient(cfg Config, tracer *kotel.Tracer, opts ...kgo.Opt) (*kgo.Client, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("kafka: no brokers configured")
	}
	k := kotel.NewKotel(kotel.WithTracer(tracer), kotel.WithMeter(kotel.NewMeter()))
	base := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.ClientID(cfg.ClientID),
		kgo.WithHooks(k.Hooks()...),
	}
	cl, err := kgo.NewClient(append(base, opts...)...)
	if err != nil {
		return nil, fmt.Errorf("kafka: new client: %w", err)
	}
	return cl, nil
}
