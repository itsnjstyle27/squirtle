-- The bill must always add up. A coupon discounts either the items or the
-- delivery fee (free delivery), so the item part is stored on its own.
ALTER TABLE orders ADD COLUMN item_discount_paise BIGINT NOT NULL DEFAULT 0 CHECK (item_discount_paise >= 0);
ALTER TABLE orders DROP CONSTRAINT orders_total_consistent;
ALTER TABLE orders ADD CONSTRAINT orders_total_consistent CHECK (
    total_paise = subtotal_paise - item_discount_paise + delivery_fee_paise + handling_fee_paise
                + small_cart_fee_paise + late_night_fee_paise + tip_paise);
