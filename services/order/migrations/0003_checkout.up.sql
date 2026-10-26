-- Blinkit-style checkout: full bill, coupon, tip, payment method, delivery
-- instructions, door details, rating and post-delivery issues.
ALTER TABLE orders
    ADD COLUMN mrp_total_paise       BIGINT   NOT NULL DEFAULT 0,
    ADD COLUMN handling_fee_paise    BIGINT   NOT NULL DEFAULT 0,
    ADD COLUMN small_cart_fee_paise  BIGINT   NOT NULL DEFAULT 0,
    ADD COLUMN late_night_fee_paise  BIGINT   NOT NULL DEFAULT 0,
    ADD COLUMN coupon_code           TEXT,
    ADD COLUMN coupon_discount_paise BIGINT   NOT NULL DEFAULT 0,
    ADD COLUMN tip_paise             BIGINT   NOT NULL DEFAULT 0 CHECK (tip_paise >= 0),
    ADD COLUMN payment_method        TEXT     NOT NULL DEFAULT 'online' CHECK (payment_method IN ('online', 'cod')),
    ADD COLUMN instructions          TEXT[]   NOT NULL DEFAULT '{}',
    ADD COLUMN delivery_note         TEXT     NOT NULL DEFAULT '',
    ADD COLUMN address_house         TEXT     NOT NULL DEFAULT '',
    ADD COLUMN address_floor         TEXT     NOT NULL DEFAULT '',
    ADD COLUMN address_landmark      TEXT     NOT NULL DEFAULT '',
    ADD COLUMN receiver_name         TEXT     NOT NULL DEFAULT '',
    ADD COLUMN receiver_phone        TEXT     NOT NULL DEFAULT '',
    ADD COLUMN rating                SMALLINT CHECK (rating BETWEEN 1 AND 5),
    ADD COLUMN rider_rating          SMALLINT CHECK (rider_rating BETWEEN 1 AND 5),
    ADD COLUMN rating_comment        TEXT     NOT NULL DEFAULT '',
    ADD COLUMN rated_at              TIMESTAMPTZ;

-- Orders placed before this migration recorded no MRP.
UPDATE orders SET mrp_total_paise = subtotal_paise;

-- Problems reported after delivery. One report per product per order; each
-- online-paid report is refunded through the saga (refund id "<order>:issue-<product>").
CREATE TABLE order_issues (
    id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id     UUID        NOT NULL REFERENCES orders (id),
    product_id   TEXT        NOT NULL,
    qty          INT         NOT NULL CHECK (qty > 0),
    kind         TEXT        NOT NULL CHECK (kind IN ('missing', 'damaged', 'wrong_item', 'expired')),
    note         TEXT        NOT NULL DEFAULT '',
    refund_paise BIGINT      NOT NULL CHECK (refund_paise >= 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (order_id, product_id)
);
