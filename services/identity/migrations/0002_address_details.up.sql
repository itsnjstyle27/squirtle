-- Blinkit-style address details: what the rider needs at the door.
ALTER TABLE addresses
    ADD COLUMN house          TEXT        NOT NULL DEFAULT '',
    ADD COLUMN floor          TEXT        NOT NULL DEFAULT '',
    ADD COLUMN landmark       TEXT        NOT NULL DEFAULT '',
    ADD COLUMN receiver_name  TEXT        NOT NULL DEFAULT '',
    ADD COLUMN receiver_phone TEXT        NOT NULL DEFAULT '',
    ADD COLUMN updated_at     TIMESTAMPTZ NOT NULL DEFAULT now();
