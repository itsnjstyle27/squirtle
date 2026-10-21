-- Which user and store an order belongs to, learned from order events, so
-- events that lack user_id (fulfilment's) can still reach the right customer.
CREATE TABLE order_index (
    order_id   UUID PRIMARY KEY,
    user_id    UUID        NOT NULL,
    store_id   TEXT        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Every notification pushed to a customer, kept so a reconnecting client
-- can replay what it missed (SSE Last-Event-ID). Rider GPS pings are not
-- stored; they are only useful live.
CREATE TABLE notifications (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id    UUID,
    store_id   TEXT,
    order_id   UUID,
    type       TEXT        NOT NULL,
    payload    JSONB       NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX notifications_user_idx ON notifications (user_id, id);
CREATE INDEX notifications_created_idx ON notifications (created_at);

-- Messages any consumer gave up on (from dlq.events), for the ops console.
CREATE TABLE dead_letters (
    id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    consumer_group     TEXT        NOT NULL,
    original_topic     TEXT        NOT NULL,
    original_partition INT         NOT NULL,
    original_offset    BIGINT      NOT NULL,
    event_type         TEXT,
    event_id           TEXT,
    error              TEXT        NOT NULL,
    attempts           INT         NOT NULL DEFAULT 0,
    failed_at          TIMESTAMPTZ,
    message_key        TEXT,
    message_value      TEXT        NOT NULL,
    trace_id           TEXT,
    received_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (consumer_group, original_topic, original_partition, original_offset)
);

-- From pkg/inbox/schema.sql
CREATE TABLE processed_events (
    consumer     TEXT        NOT NULL,
    event_id     UUID        NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);
CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);
