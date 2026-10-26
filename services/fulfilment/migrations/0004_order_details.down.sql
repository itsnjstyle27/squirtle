ALTER TABLE deliveries DROP COLUMN cash_collected_paise;
ALTER TABLE pick_items DROP COLUMN unit_price_paise;
ALTER TABLE pick_tasks DROP COLUMN placed_at, DROP COLUMN payment_method, DROP COLUMN total_paise,
    DROP COLUMN tip_paise, DROP COLUMN instructions, DROP COLUMN delivery_note, DROP COLUMN address_house,
    DROP COLUMN address_floor, DROP COLUMN address_landmark, DROP COLUMN receiver_phone;
