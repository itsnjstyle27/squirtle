package outbox

import (
	"context"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// KafkaPublisher publishes outbox messages with franz-go. Use a client built
// by kafka.NewClient so the kotel hooks create a "publish" span.
type KafkaPublisher struct{ cl *kgo.Client }

// NewKafkaPublisher wraps a franz-go client.
func NewKafkaPublisher(cl *kgo.Client) *KafkaPublisher { return &KafkaPublisher{cl: cl} }

// Publish produces every message and waits for all acknowledgements. Each
// record's context carries the trace context saved at Enqueue time, so the
// publish span (and the consumer spans after it) join the original trace.
func (p *KafkaPublisher) Publish(ctx context.Context, msgs []Message) error {
	prop := otel.GetTextMapPropagator()
	recs := make([]*kgo.Record, 0, len(msgs))
	for _, m := range msgs {
		recs = append(recs, &kgo.Record{
			Topic: m.Topic,
			Key:   []byte(m.Key),
			Value: m.Payload,
			Headers: []kgo.RecordHeader{
				{Key: "event_id", Value: []byte(m.EventID)},
				{Key: "event_type", Value: []byte(m.EventType)},
				{Key: "content-type", Value: []byte("application/json")},
			},
			Context: prop.Extract(ctx, propagation.MapCarrier(m.Headers)),
		})
	}
	return p.cl.ProduceSync(ctx, recs...).FirstErr()
}
