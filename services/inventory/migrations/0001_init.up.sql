CREATE TABLE stores (
    id         TEXT PRIMARY KEY,
    name       TEXT             NOT NULL,
    address    TEXT             NOT NULL,
    lat        DOUBLE PRECISION NOT NULL,
    lng        DOUBLE PRECISION NOT NULL,
    radius_m   INT              NOT NULL CHECK (radius_m > 0),
    active     BOOLEAN          NOT NULL DEFAULT true
);

-- available = on_hand - reserved. The constraints are the last line of
-- defence: even a buggy query cannot oversell or make reserved negative.
CREATE TABLE stock (
    store_id   TEXT        NOT NULL REFERENCES stores (id),
    product_id TEXT        NOT NULL,
    on_hand    INT         NOT NULL DEFAULT 0,
    reserved   INT         NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (store_id, product_id),
    CONSTRAINT stock_non_negative CHECK (on_hand >= 0 AND reserved >= 0),
    CONSTRAINT stock_reserved_within_on_hand CHECK (reserved <= on_hand)
);

-- A hold per order. Lifecycle: ACTIVE -> CONVERTED (packed) | RELEASED.
-- expires_at is cleared when the order is paid (ConfirmHold).
CREATE TABLE reservations (
    id             UUID PRIMARY KEY,
    order_id       UUID        NOT NULL UNIQUE,
    store_id       TEXT        NOT NULL REFERENCES stores (id),
    status         TEXT        NOT NULL CHECK (status IN ('ACTIVE', 'CONVERTED', 'RELEASED')),
    expires_at     TIMESTAMPTZ,
    release_reason TEXT,
    trace_id       TEXT,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    confirmed_at   TIMESTAMPTZ,
    closed_at      TIMESTAMPTZ,
    CONSTRAINT reservation_closed_consistent CHECK ((status = 'ACTIVE') = (closed_at IS NULL))
);
CREATE INDEX reservations_expiry_idx ON reservations (expires_at) WHERE status = 'ACTIVE';
CREATE INDEX reservations_store_status_idx ON reservations (store_id, status, created_at DESC);

CREATE TABLE reservation_items (
    reservation_id UUID NOT NULL REFERENCES reservations (id),
    product_id     TEXT NOT NULL,
    qty            INT  NOT NULL CHECK (qty > 0),
    PRIMARY KEY (reservation_id, product_id)
);

-- Audit trail of manual adjustments and picker write-offs.
CREATE TABLE stock_adjustments (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    store_id   TEXT        NOT NULL,
    product_id TEXT        NOT NULL,
    delta      INT         NOT NULL,
    reason     TEXT        NOT NULL,
    actor      TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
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
