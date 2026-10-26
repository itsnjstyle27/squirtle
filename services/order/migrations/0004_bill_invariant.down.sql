ALTER TABLE orders DROP CONSTRAINT orders_total_consistent;
ALTER TABLE orders DROP COLUMN item_discount_paise;
ALTER TABLE orders ADD CONSTRAINT orders_total_consistent CHECK (total_paise = subtotal_paise + delivery_fee_paise);
