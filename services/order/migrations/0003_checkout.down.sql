DROP TABLE order_issues;
ALTER TABLE orders
    DROP COLUMN mrp_total_paise, DROP COLUMN handling_fee_paise, DROP COLUMN small_cart_fee_paise,
    DROP COLUMN late_night_fee_paise, DROP COLUMN coupon_code, DROP COLUMN coupon_discount_paise,
    DROP COLUMN tip_paise, DROP COLUMN payment_method, DROP COLUMN instructions, DROP COLUMN delivery_note,
    DROP COLUMN address_house, DROP COLUMN address_floor, DROP COLUMN address_landmark,
    DROP COLUMN receiver_name, DROP COLUMN receiver_phone, DROP COLUMN rating, DROP COLUMN rider_rating,
    DROP COLUMN rating_comment, DROP COLUMN rated_at;
