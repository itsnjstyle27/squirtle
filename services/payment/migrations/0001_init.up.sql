-- One intent per order. State changes are conditional updates
-- (WHERE status = 'REQUIRES_PAYMENT'), so a cancelled intent can never
-- become paid and a paid one can never be cancelled.
CREATE TABLE payment_intents (
    id                UUID PRIMARY KEY,
    order_id          UUID        NOT NULL UNIQUE,
    user_id           UUID        NOT NULL,
    amount_paise      BIGINT      NOT NULL CHECK (amount_paise > 0),
    status            TEXT        NOT NULL CHECK (status IN ('REQUIRES_PAYMENT', 'SUCCEEDED', 'FAILED', 'CANCELLED')),
    failure_reason    TEXT,
    psp_reference     TEXT,
    simulated_outcome TEXT,
    -- The database enforces "never refund more than was captured".
    refunded_paise    BIGINT      NOT NULL DEFAULT 0 CHECK (refunded_paise >= 0 AND refunded_paise <= amount_paise),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX payment_intents_user_idx ON payment_intents (user_id, created_at DESC);

-- Idempotent by refund id (the saga sends "<order_id>:<purpose>").
CREATE TABLE refunds (
    id           TEXT PRIMARY KEY,
    intent_id    UUID        NOT NULL REFERENCES payment_intents (id),
    amount_paise BIGINT      NOT NULL CHECK (amount_paise > 0),
    reason       TEXT        NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Webhook deduplication: providers retry, so the same event may arrive many times.
CREATE TABLE psp_webhook_events (
    event_id    TEXT PRIMARY KEY,
    intent_id   UUID        NOT NULL,
    type        TEXT        NOT NULL,
    applied     BOOLEAN     NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- From pkg/outbox/schema.sql
CREATE TABLE outbox (
    id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id      UUID        NOT NULL UNIQUE,
    topic         TEXT        NOT NULL,
    partition_key TEXT        NOT NULL,
    event_type    TEXT        NOT NULL,
    payload       JSONB       NOT NULL,
    headers       JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    published_at  TIMESTAMPTZ,
    attempts      INT         NOT NULL DEFAULT 0,
    last_error    TEXT
);
CREATE INDEX outbox_unpublished_idx ON outbox (id) WHERE published_at IS NULL;

-- From pkg/idempotency/schema.sql
CREATE TABLE idempotency_keys (
    scope            TEXT        NOT NULL,
    key              TEXT        NOT NULL,
    fingerprint      TEXT        NOT NULL,
    status           TEXT        NOT NULL CHECK (status IN ('in_progress', 'completed')),
    response_code    INT,
    response_headers JSONB,
    response_body    BYTEA,
    locked_until     TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, key)
);
CREATE INDEX idempotency_keys_created_at_idx ON idempotency_keys (created_at);
