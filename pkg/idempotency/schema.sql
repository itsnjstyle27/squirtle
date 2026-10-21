-- Idempotency-Key storage. Copy this into the migrations of every service
-- that mounts the idempotency middleware.
CREATE TABLE idempotency_keys (
    scope            TEXT        NOT NULL, -- caller identity (user id)
    key              TEXT        NOT NULL,
    fingerprint      TEXT        NOT NULL, -- sha256(method, path, body)
    status           TEXT        NOT NULL CHECK (status IN ('in_progress', 'completed')),
    response_code    INT,
    response_headers JSONB,
    response_body    BYTEA,
    locked_until     TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, key)
);

CREATE INDEX idempotency_keys_created_at_idx ON idempotency_keys (created_at);
