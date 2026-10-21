// Package events defines the envelope every Squirtle event travels in.
//
// The envelope is the contract between services; the payload belongs to the
// producing service and is described by a versioned JSON Schema in
// /contracts/events. Consumers dispatch on (event_type, version) and must
// ignore event types they do not know.
package events

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/itsnjstyle27/squirtle/pkg/correlation"
)

// Envelope wraps an event payload. Its JSON form is what goes on Kafka.
type Envelope struct {
	// EventID is unique per event and is the deduplication key for consumers.
	EventID string `json:"event_id"`
	// EventType is the PascalCase event name, e.g. "OrderCreated".
	EventType string `json:"event_type"`
	// Version is the payload schema version; bump it on breaking changes.
	Version int `json:"version"`
	// OccurredAt is when the business fact happened (UTC), not when it was published.
	OccurredAt time.Time `json:"occurred_at"`
	// CorrelationID ties the event to the user action that caused it.
	CorrelationID string `json:"correlation_id"`
	// Payload is the event body, owned by the producer.
	Payload json.RawMessage `json:"payload"`
}

// New builds an envelope with a fresh time-ordered ID, the current time and
// the correlation ID from ctx.
func New(ctx context.Context, eventType string, version int, payload any) (Envelope, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Envelope{}, fmt.Errorf("event id: %w", err)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("marshal %s payload: %w", eventType, err)
	}
	cid := correlation.FromContext(ctx)
	if cid == "" {
		cid = id.String()
	}
	env := Envelope{
		EventID:       id.String(),
		EventType:     eventType,
		Version:       version,
		OccurredAt:    time.Now().UTC(),
		CorrelationID: cid,
		Payload:       body,
	}
	return env, env.Validate()
}

// Decode unmarshals the payload into v.
func (e Envelope) Decode(v any) error {
	if err := json.Unmarshal(e.Payload, v); err != nil {
		return fmt.Errorf("decode %s v%d payload: %w", e.EventType, e.Version, err)
	}
	return nil
}

// Validate checks the envelope fields, not the payload.
func (e Envelope) Validate() error {
	var errs []error
	if _, err := uuid.Parse(e.EventID); err != nil {
		errs = append(errs, fmt.Errorf("event_id %q is not a UUID", e.EventID))
	}
	if e.EventType == "" {
		errs = append(errs, errors.New("event_type is required"))
	}
	if e.Version < 1 {
		errs = append(errs, errors.New("version must be >= 1"))
	}
	if e.OccurredAt.IsZero() {
		errs = append(errs, errors.New("occurred_at is required"))
	}
	if len(e.Payload) == 0 || !json.Valid(e.Payload) {
		errs = append(errs, errors.New("payload must be valid JSON"))
	}
	return errors.Join(errs...)
}
