-- Idempotent consumer bookkeeping. Copy this into the migrations of every
-- service that consumes events.
CREATE TABLE processed_events (
    consumer     TEXT        NOT NULL, -- consumer name, e.g. "order.payment-events"
    event_id     UUID        NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);

CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);
