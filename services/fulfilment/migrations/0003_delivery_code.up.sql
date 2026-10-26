-- The handover code the customer reads out to the rider at the door.
-- Empty for deliveries created before this migration (no code is checked).
ALTER TABLE deliveries ADD COLUMN delivery_code TEXT NOT NULL DEFAULT '';
