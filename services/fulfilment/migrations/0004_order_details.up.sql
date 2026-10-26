-- What the store and the rider need from the order: when it was placed (the
-- SLA clock), how it is paid (cash to collect), the tip, delivery
-- instructions and door details.
ALTER TABLE pick_tasks
    ADD COLUMN placed_at        TIMESTAMPTZ,
    ADD COLUMN payment_method   TEXT   NOT NULL DEFAULT 'online' CHECK (payment_method IN ('online', 'cod')),
    ADD COLUMN total_paise      BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN tip_paise        BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN instructions     TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN delivery_note    TEXT   NOT NULL DEFAULT '',
    ADD COLUMN address_house    TEXT   NOT NULL DEFAULT '',
    ADD COLUMN address_floor    TEXT   NOT NULL DEFAULT '',
    ADD COLUMN address_landmark TEXT   NOT NULL DEFAULT '',
    ADD COLUMN receiver_phone   TEXT   NOT NULL DEFAULT '';
UPDATE pick_tasks SET placed_at = created_at;
ALTER TABLE pick_items ADD COLUMN unit_price_paise BIGINT NOT NULL DEFAULT 0;
ALTER TABLE deliveries ADD COLUMN cash_collected_paise BIGINT;
