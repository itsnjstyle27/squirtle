-- Fulfilment's own copy of each confirmed order (built from OrderConfirmed),
-- so it never needs to call the order service.
CREATE TABLE pick_tasks (
    order_id      UUID PRIMARY KEY,
    user_id       UUID             NOT NULL,
    store_id      TEXT             NOT NULL,
    store_name    TEXT             NOT NULL,
    store_lat     DOUBLE PRECISION NOT NULL,
    store_lng     DOUBLE PRECISION NOT NULL,
    customer_name TEXT             NOT NULL DEFAULT '',
    address_label TEXT             NOT NULL,
    address_line  TEXT             NOT NULL,
    address_lat   DOUBLE PRECISION NOT NULL,
    address_lng   DOUBLE PRECISION NOT NULL,
    status        TEXT             NOT NULL CHECK (status IN ('QUEUED', 'PICKING', 'PICKED', 'PACKED', 'CANCELLED')),
    eta_minutes   INT              NOT NULL DEFAULT 10,
    created_at    TIMESTAMPTZ      NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ      NOT NULL DEFAULT now(),
    picked_at     TIMESTAMPTZ,
    packed_at     TIMESTAMPTZ
);
CREATE INDEX pick_tasks_store_status_idx ON pick_tasks (store_id, status, created_at);

CREATE TABLE pick_items (
    order_id   UUID NOT NULL REFERENCES pick_tasks (order_id),
    product_id TEXT NOT NULL,
    name       TEXT NOT NULL,
    unit       TEXT NOT NULL DEFAULT '',
    emoji      TEXT NOT NULL DEFAULT '',
    qty        INT  NOT NULL CHECK (qty > 0),
    picked_qty INT CHECK (picked_qty >= 0 AND picked_qty <= qty),
    PRIMARY KEY (order_id, product_id)
);

-- The rider pool. A rider holds at most one order: status and
-- current_order_id must agree, and leases are taken with compare-and-set on
-- version.
CREATE TABLE riders (
    id               TEXT PRIMARY KEY,
    store_id         TEXT             NOT NULL,
    name             TEXT             NOT NULL,
    phone            TEXT             NOT NULL,
    status           TEXT             NOT NULL DEFAULT 'AVAILABLE' CHECK (status IN ('AVAILABLE', 'ASSIGNED', 'DELIVERING', 'OFFLINE')),
    current_order_id UUID,
    lat              DOUBLE PRECISION NOT NULL,
    lng              DOUBLE PRECISION NOT NULL,
    home_lat         DOUBLE PRECISION NOT NULL,
    home_lng         DOUBLE PRECISION NOT NULL,
    version          INT              NOT NULL DEFAULT 0,
    updated_at       TIMESTAMPTZ      NOT NULL DEFAULT now(),
    CONSTRAINT rider_lease_consistent CHECK ((status IN ('ASSIGNED', 'DELIVERING')) = (current_order_id IS NOT NULL))
);
CREATE INDEX riders_store_status_idx ON riders (store_id, status);

CREATE TABLE deliveries (
    order_id     UUID PRIMARY KEY REFERENCES pick_tasks (order_id),
    rider_id     TEXT             NOT NULL REFERENCES riders (id),
    status       TEXT             NOT NULL CHECK (status IN ('ASSIGNED', 'OUT_FOR_DELIVERY', 'DELIVERED', 'CANCELLED')),
    from_lat     DOUBLE PRECISION NOT NULL,
    from_lng     DOUBLE PRECISION NOT NULL,
    to_lat       DOUBLE PRECISION NOT NULL,
    to_lng       DOUBLE PRECISION NOT NULL,
    duration_s   INT              NOT NULL DEFAULT 0,
    assigned_at  TIMESTAMPTZ      NOT NULL DEFAULT now(),
    started_at   TIMESTAMPTZ,
    delivered_at TIMESTAMPTZ
);
-- The database itself guarantees a rider is never on two active deliveries,
-- whatever the application code does.
CREATE UNIQUE INDEX deliveries_one_active_per_rider ON deliveries (rider_id) WHERE status IN ('ASSIGNED', 'OUT_FOR_DELIVERY');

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
