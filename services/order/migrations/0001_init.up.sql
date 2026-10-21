CREATE TABLE orders (
    id                     UUID PRIMARY KEY,
    user_id                UUID             NOT NULL,
    customer_name          TEXT             NOT NULL DEFAULT '',
    store_id               TEXT             NOT NULL,
    store_name             TEXT             NOT NULL,
    store_lat              DOUBLE PRECISION NOT NULL,
    store_lng              DOUBLE PRECISION NOT NULL,
    address_label          TEXT             NOT NULL,
    address_line           TEXT             NOT NULL,
    address_lat            DOUBLE PRECISION NOT NULL,
    address_lng            DOUBLE PRECISION NOT NULL,
    status                 TEXT             NOT NULL,
    subtotal_paise         BIGINT           NOT NULL CHECK (subtotal_paise > 0),
    delivery_fee_paise     BIGINT           NOT NULL CHECK (delivery_fee_paise >= 0),
    total_paise            BIGINT           NOT NULL,
    -- What payment confirmed as refunded, and what the saga has asked for.
    refunded_paise         BIGINT           NOT NULL DEFAULT 0,
    refund_requested_paise BIGINT           NOT NULL DEFAULT 0,
    payment_intent_id      UUID,
    payment_due_at         TIMESTAMPTZ,
    eta_minutes            INT              NOT NULL DEFAULT 10,
    rider_id               TEXT,
    rider_name             TEXT,
    rider_phone            TEXT,
    cancel_reason          TEXT,
    idempotency_key        TEXT,
    trace_id               TEXT,
    version                INT              NOT NULL DEFAULT 0,
    created_at             TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at             TIMESTAMPTZ      NOT NULL DEFAULT now(),
    CONSTRAINT orders_total_consistent CHECK (total_paise = subtotal_paise + delivery_fee_paise),
    CONSTRAINT orders_refund_within_total CHECK (refund_requested_paise <= total_paise AND refunded_paise <= total_paise),
    -- Belt and braces next to the Idempotency-Key middleware: one order per key.
    CONSTRAINT orders_idempotency_unique UNIQUE (user_id, idempotency_key)
);
CREATE INDEX orders_user_idx ON orders (user_id, created_at DESC);
CREATE INDEX orders_status_idx ON orders (status, updated_at);
CREATE INDEX orders_store_status_idx ON orders (store_id, status);
CREATE INDEX orders_payment_due_idx ON orders (payment_due_at) WHERE status = 'PAYMENT_PENDING';

CREATE TABLE order_items (
    order_id         UUID   NOT NULL REFERENCES orders (id),
    product_id       TEXT   NOT NULL,
    name             TEXT   NOT NULL,
    unit             TEXT   NOT NULL,
    emoji            TEXT   NOT NULL,
    unit_price_paise BIGINT NOT NULL CHECK (unit_price_paise > 0),
    qty              INT    NOT NULL CHECK (qty > 0),
    picked_qty       INT CHECK (picked_qty >= 0 AND picked_qty <= qty),
    PRIMARY KEY (order_id, product_id)
);

CREATE TABLE order_status_history (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id    UUID        NOT NULL REFERENCES orders (id),
    from_status TEXT,
    to_status   TEXT        NOT NULL,
    reason      TEXT        NOT NULL,
    at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX order_status_history_order_idx ON order_status_history (order_id, id);

-- The saga's command log. Every call the orchestrator makes to another
-- service is written here in the same transaction as the state change that
-- requires it, then executed (and retried) by the task runner. A crash can
-- delay a compensation, never lose it.
CREATE TABLE saga_tasks (
    id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id        UUID        NOT NULL REFERENCES orders (id),
    kind            TEXT        NOT NULL,
    dedupe_key      TEXT        NOT NULL DEFAULT '',
    payload         JSONB       NOT NULL DEFAULT '{}'::jsonb,
    status          TEXT        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'done')),
    attempts        INT         NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    locked_until    TIMESTAMPTZ,
    last_error      TEXT,
    trace_headers   JSONB       NOT NULL DEFAULT '{}'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id, kind, dedupe_key)
);
CREATE INDEX saga_tasks_due_idx ON saga_tasks (next_attempt_at) WHERE status = 'pending';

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

-- From pkg/inbox/schema.sql
CREATE TABLE processed_events (
    consumer     TEXT        NOT NULL,
    event_id     UUID        NOT NULL,
    processed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (consumer, event_id)
);
CREATE INDEX processed_events_processed_at_idx ON processed_events (processed_at);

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
